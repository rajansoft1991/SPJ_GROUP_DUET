package reports

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// View 10 Consolidated (Duet D2.1, corrected by Rajan's review of 27 December 2026): several
// companies of one group, chosen branches and lines of business, for reports only. Each company is
// read with the user's own rights there; a figure the user may not see, or that cannot be split by
// line of business, is marked "not included" and never counted as zero. Receivable and payable are
// as on the end date through the historical ageing (a later receipt does not change them). The
// screen and the CSV take the same filter snapshot; the CSV needs Download on each figure it
// includes and is audited in each company.

// UseEngine gives the handler the permission engine, which the group-wide consolidated report uses
// to read each company with the user's rights there.
func (h *Handler) UseEngine(e *authz.Engine) { h.engine = e }

// GroupRoutes mounts the consolidated report inside /g/{groupID}.
func (h *Handler) GroupRoutes(r chi.Router) {
	r.Get("/reports/consolidated", h.consolidated)
	r.With(authz.ProtectDownload).Get("/reports/consolidated/export", h.exportConsolidated)
}

type consCompany struct {
	ID       uuid.UUID   `json:"id"`
	Branches []uuid.UUID `json:"branchIds"`
}

type consSnapshot struct {
	From      string        `json:"from"`
	To        string        `json:"to"`
	Types     []uuid.UUID   `json:"typeIds"`
	Companies []consCompany `json:"companies"`
	Key       string        `json:"key"` // the same filters always give the same key
}

// consSide is one figure of one company: included with its amount, or not included and why.
type consSide struct {
	Included bool    `json:"included"`
	Amount   *string `json:"amount"`
	Reason   string  `json:"reason,omitempty"`
}

type consLine struct {
	CompanyID  uuid.UUID   `json:"companyId"`
	Code       string      `json:"code"`
	Name       string      `json:"name"`
	BranchIDs  []uuid.UUID `json:"branchIds"`
	Sales      consSide    `json:"sales"`
	Purchase   consSide    `json:"purchase"`
	Receivable consSide    `json:"receivable"`
	Payable    consSide    `json:"payable"`
}

type consTotal struct {
	Amount  string `json:"amount"`  // of the included figures only
	Missing int    `json:"missing"` // companies whose figure is not included
}

const (
	whyNoRight   = "Not included: you cannot open this report here."
	whyNoBranch  = "Not included: a chosen branch is outside your rights for this report."
	whyNotSplit  = "Not included: receivable and payable are not split by line of business."
	whyNoExport  = "Not included: you cannot download this report here."
	maxConsLines = 50
)

func parseIDs(s string) ([]uuid.UUID, bool) {
	var out []uuid.UUID
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		id, err := uuid.Parse(part)
		if err != nil {
			return nil, false
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, true
}

// readSnapshot reads ?from=&to=&types=a,b&c=<company>:<branch>,<branch>&c=... .
func readSnapshot(r *http.Request) (consSnapshot, map[string]string) {
	v := r.URL.Query()
	bad := map[string]string{}
	s := consSnapshot{From: v.Get("from"), To: v.Get("to"), Types: []uuid.UUID{}, Companies: []consCompany{}}
	from, e1 := time.Parse(tax.DateLayout, s.From)
	to, e2 := time.Parse(tax.DateLayout, s.To)
	switch {
	case e1 != nil || e2 != nil:
		bad["to"] = "Choose both dates."
	case from.After(to):
		bad["from"] = "The start comes after the end."
	case to.After(tax.Today()):
		bad["to"] = "The end cannot be after today."
	case to.Before(time.Date(2008, 1, 1, 0, 0, 0, 0, time.UTC)):
		bad["to"] = "Use a date on or after 1 January 2008."
	}
	types, ok := parseIDs(v.Get("types"))
	if !ok {
		bad["types"] = "Choose lines of business from the list."
	}
	slices.SortFunc(types, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	s.Types = append(s.Types, types...)
	for _, c := range v["c"] {
		id, rest, _ := strings.Cut(c, ":")
		cid, err := uuid.Parse(id)
		branches, ok := parseIDs(rest)
		if err != nil || !ok {
			bad["companies"] = "Choose companies and branches from the list."
			continue
		}
		slices.SortFunc(branches, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		if branches == nil {
			branches = []uuid.UUID{}
		}
		s.Companies = append(s.Companies, consCompany{ID: cid, Branches: branches})
	}
	if len(s.Companies) == 0 {
		bad["companies"] = "Choose at least one company."
	}
	if len(s.Companies) > maxConsLines {
		bad["companies"] = "Choose at most 50 companies."
	}
	h := sha256.New()
	h.Write([]byte(s.From + "|" + s.To + "|"))
	for _, t := range s.Types {
		h.Write([]byte(t.String() + ","))
	}
	for _, c := range s.Companies {
		h.Write([]byte("|" + c.ID.String() + ":"))
		for _, b := range c.Branches {
			h.Write([]byte(b.String() + ","))
		}
	}
	s.Key = hex.EncodeToString(h.Sum(nil))[:16]
	return s, bad
}

// consolidate works out one company's line with the user's rights there, for View or Download.
func (h *Handler) consolidate(r *http.Request, p *auth.Principal, c consCompany, s consSnapshot, a authz.Action) (consLine, *req, error) {
	line := consLine{CompanyID: c.ID, BranchIDs: c.Branches}
	ps, err := h.engine.Load(r.Context(), p, c.ID)
	if err != nil {
		return line, nil, err
	}
	q := &req{ctx: r.Context(), r: r, p: p, perms: ps, company: c.ID}
	line.Code, line.Name = ps.Company.Code, ps.Company.Name
	from, _ := time.Parse(tax.DateLayout, s.From)
	to, _ := time.Parse(tax.DateLayout, s.To)
	why := whyNoRight
	if a == authz.Download {
		why = whyNoExport
	}
	// Each listed branch is read on its own; no branch means every branch the user may see.
	scopes := []*uuid.UUID{nil}
	if len(c.Branches) > 0 {
		scopes = nil
		for i := range c.Branches {
			scopes = append(scopes, &c.Branches[i])
		}
	}
	// branchesOK refuses a chosen branch outside the right: row-level security would quietly show
	// it as nothing, and nothing is not zero.
	branchesOK := func(resource string) bool {
		all, ids := ps.Branches(resource, a)
		for _, b := range c.Branches {
			if !all && !slices.Contains(ids, b) {
				return false
			}
		}
		return true
	}
	side := func(resource string, sum func(tx pgx.Tx, b *uuid.UUID) (int64, error)) (consSide, error) {
		if !branchesOK(resource) {
			if all, ids := ps.Branches(resource, a); !all && len(ids) == 0 {
				return consSide{Reason: why}, nil
			}
			return consSide{Reason: whyNoBranch}, nil
		}
		var total int64
		err := h.tx(q, resource, a, func(tx pgx.Tx) error {
			for _, b := range scopes {
				if b != nil {
					var mine bool
					if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id = $1 AND company_id = $2)`, *b, c.ID).Scan(&mine); err != nil {
						return err
					}
					if !mine {
						return errNoAccess
					}
				}
				v, err := sum(tx, b)
				if err != nil {
					return err
				}
				total += v
			}
			return nil
		})
		if errors.Is(err, errNoAccess) {
			return consSide{Reason: why}, nil
		}
		if err != nil {
			return consSide{}, err
		}
		amt := tax.FormatFixed(total, 2)
		return consSide{Included: true, Amount: &amt}, nil
	}
	docs := func(k docKind) func(tx pgx.Tx, b *uuid.UUID) (int64, error) {
		return func(tx pgx.Tx, b *uuid.UUID) (int64, error) {
			out, err := loadSummary(q, tx, k, summaryQuery{from: from, to: to, groupBy: "type", branch: b})
			if err != nil {
				return 0, err
			}
			if len(s.Types) == 0 {
				return signedMoney(out.Total), nil
			}
			var v int64
			for _, row := range out.Rows {
				if id, err := uuid.Parse(row.Key); err == nil && slices.Contains(s.Types, id) {
					v += signedMoney(row.Total)
				}
			}
			return v, nil
		}
	}
	due := func(k dueKind) func(tx pgx.Tx, b *uuid.UUID) (int64, error) {
		return func(tx pgx.Tx, b *uuid.UUID) (int64, error) {
			out, err := loadDue(q, tx, k, dueQuery{asOf: to, bounds: defaultBuckets, buckets: bucketsOf(defaultBuckets), branch: b})
			if err != nil {
				return 0, err
			}
			if out.AsOf != s.To { // the historical ageing must answer for the asked date
				return 0, errors.New("ageing answered for another date")
			}
			return signedMoney(out.Totals.Total), nil
		}
	}
	if line.Sales, err = side(resSales, docs(salesDocs)); err != nil {
		return line, q, err
	}
	if line.Purchase, err = side(resPurchase, docs(purchaseDocs)); err != nil {
		return line, q, err
	}
	if len(s.Types) > 0 {
		line.Receivable, line.Payable = consSide{Reason: whyNotSplit}, consSide{Reason: whyNotSplit}
		return line, q, nil
	}
	if line.Receivable, err = side(resSales, due(receivableAgeing)); err != nil {
		return line, q, err
	}
	line.Payable, err = side(resPurchase, due(payableAgeing))
	return line, q, err
}

// runConsolidated reads every chosen company of the group, or refuses a company outside it.
func (h *Handler) runConsolidated(w http.ResponseWriter, r *http.Request, a authz.Action) (consSnapshot, []consLine, []*req, map[string]consTotal, bool) {
	scope := authz.ScopeFrom(r.Context())
	if h.engine == nil || scope == nil || scope.Group == uuid.Nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return consSnapshot{}, nil, nil, nil, false
	}
	s, bad := readSnapshot(r)
	for _, c := range s.Companies {
		if !slices.Contains(scope.Companies, c.ID) {
			bad["companies"] = "Choose companies of this group that you can open."
		}
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return s, nil, nil, nil, false
	}
	p := auth.FromContext(r.Context())
	lines := make([]consLine, 0, len(s.Companies))
	reqs := make([]*req, 0, len(s.Companies))
	totals := map[string]consTotal{}
	sums := map[string]int64{}
	for _, c := range s.Companies {
		line, q, err := h.consolidate(r, p, c, s, a)
		if err != nil {
			httpx.Internal(w, r, err)
			return s, nil, nil, nil, false
		}
		for name, sd := range map[string]consSide{"sales": line.Sales, "purchase": line.Purchase, "receivable": line.Receivable, "payable": line.Payable} {
			t := totals[name]
			if sd.Included {
				sums[name] += signedMoney(*sd.Amount)
			} else {
				t.Missing++
			}
			totals[name] = t
		}
		lines = append(lines, line)
		reqs = append(reqs, q)
	}
	for name, t := range totals {
		t.Amount = tax.FormatFixed(sums[name], 2)
		totals[name] = t
	}
	return s, lines, reqs, totals, true
}

func (h *Handler) consolidated(w http.ResponseWriter, r *http.Request) {
	s, lines, _, totals, ok := h.runConsolidated(w, r, authz.View)
	if !ok {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"snapshot": s, "lines": lines, "totals": totals})
}

func (h *Handler) exportConsolidated(w http.ResponseWriter, r *http.Request) {
	s, lines, reqs, totals, ok := h.runConsolidated(w, r, authz.Download)
	if !ok {
		return
	}
	if key := r.URL.Query().Get("key"); key != "" && key != s.Key {
		httpx.Fail(w, http.StatusConflict, "filters_changed", "The filters changed since the report was shown. Show the report again, then download it.")
		return
	}
	buf, cw := newCSV()
	types := "Every line of business"
	if len(s.Types) > 0 {
		types = strconv.Itoa(len(s.Types)) + " lines of business chosen"
	}
	_ = cw.Write([]string{"Consolidated report", "From " + s.From + " to " + s.To, types, "Filters " + s.Key})
	_ = cw.Write([]string{"Company", "Branches", "Sales", "Purchases", "Receivable as on " + s.To, "Payable as on " + s.To, "Notes"})
	cell := func(sd consSide) string {
		if !sd.Included {
			return "Not included"
		}
		return *sd.Amount
	}
	for _, l := range lines {
		notes := []string{}
		for _, sd := range []consSide{l.Sales, l.Purchase, l.Receivable, l.Payable} {
			if !sd.Included && !slices.Contains(notes, sd.Reason) {
				notes = append(notes, sd.Reason)
			}
		}
		branches := "Every branch you may see"
		if len(l.BranchIDs) > 0 {
			branches = strconv.Itoa(len(l.BranchIDs)) + " chosen"
		}
		_ = cw.Write([]string{tax.SafeCell(l.Name + " (" + l.Code + ")"), branches, cell(l.Sales), cell(l.Purchase), cell(l.Receivable), cell(l.Payable), tax.SafeCell(strings.Join(notes, " "))})
	}
	total := func(name string) string {
		t := totals[name]
		if t.Missing > 0 {
			return t.Amount + " (" + strconv.Itoa(t.Missing) + " not included)"
		}
		return t.Amount
	}
	_ = cw.Write([]string{"Total of included figures", "", total("sales"), total("purchase"), total("receivable"), total("payable"), ""})
	cw.Flush()
	if err := cw.Error(); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	// One audit row in each company read, naming what was included there.
	for i, q := range reqs {
		l := lines[i]
		audit.Write(q.ctx, h.pool, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "reports.exported", Entity: "report",
			IP: httpx.ClientIP(r), UserAgent: r.UserAgent(), Details: map[string]any{"report": "Consolidated report", "period": s.From + " to " + s.To,
				"filters": s.Key, "branches": len(l.BranchIDs), "types": len(s.Types),
				"included": map[string]bool{"sales": l.Sales.Included, "purchase": l.Purchase.Included, "receivable": l.Receivable.Included, "payable": l.Payable.Included}}})
	}
	sendCSV(w, "consolidated-"+s.From+"-to-"+s.To+".csv", buf.Bytes())
}

// signedMoney reads a money figure that may be negative (notes only) into paise.
func signedMoney(v string) int64 {
	neg := strings.HasPrefix(v, "-")
	n, _ := tax.ParseFixed(strings.TrimPrefix(v, "-"), 2)
	if neg {
		return -n
	}
	return n
}

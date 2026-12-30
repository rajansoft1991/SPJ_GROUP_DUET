package masters

// T40 (MASTER-03): effective-dated GST and TDS references of the group (MR-TAX-02, MR-TAX-03,
// MR-TAX-04). Anyone with View on tax references reads them and their history; only a super admin
// who holds Create or Edit on tax references changes them. A saved rule is only ended or
// withdrawn, never rewritten, and no change may reach a closed financial year or a filed GST
// period of any company of the group. Posted documents keep their own rates.

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/audit"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
	"spjerp/internal/taxref"
)

// TaxRule is one dated tax reference as the screen shows it.
type TaxRule struct {
	ID            uuid.UUID  `json:"id"`
	Kind          string     `json:"kind"`
	Code          string     `json:"code"`
	EntryID       *uuid.UUID `json:"entryId"`
	EntryName     *string    `json:"entryName"`
	Rate          string     `json:"rate"`
	Threshold     *string    `json:"threshold"`
	EffectiveFrom string     `json:"effectiveFrom"`
	EffectiveTo   *string    `json:"effectiveTo"`
	Source        string     `json:"source"`
	Status        string     `json:"status"`
	Version       int        `json:"version"`
	CreatedBy     *string    `json:"createdBy"`
	CreatedAt     time.Time  `json:"createdAt"`
	from          time.Time
	to            *time.Time
}

func (h *Handler) taxRuleRoutes(r chi.Router) {
	r.Route("/tax-rules", func(r chi.Router) {
		r.Use(need(ResTaxReference))
		r.Get("/", h.listTaxRules)
		r.Get("/resolve", h.resolveTaxRule)
		r.Post("/", h.createTaxRule)
		r.Put("/{ruleID}", h.updateTaxRule)
		r.Get("/{ruleID}/history", h.taxRuleHistory)
	})
}

const taxRuleSelect = `SELECT t.id, t.kind, t.code, t.entry_id, e.name, t.rate::text, t.threshold, t.effective_from, t.effective_to,
	t.source, t.status, t.version, u.full_name, t.created_at
  FROM tax_reference_rules t
  LEFT JOIN reference_entries e ON e.group_id = t.group_id AND e.id = t.entry_id
  LEFT JOIN users u ON u.id = t.created_by`

func scanTaxRule(row pgx.Row) (TaxRule, error) {
	var t TaxRule
	err := row.Scan(&t.ID, &t.Kind, &t.Code, &t.EntryID, &t.EntryName, &t.Rate, &t.Threshold, &t.from, &t.to,
		&t.Source, &t.Status, &t.Version, &t.CreatedBy, &t.CreatedAt)
	t.EffectiveFrom = t.from.Format(DateLayout)
	if t.to != nil {
		s := t.to.Format(DateLayout)
		t.EffectiveTo = &s
	}
	return t, err
}

func getTaxRule(q *req, tx pgx.Tx, id uuid.UUID, lock bool) (TaxRule, error) {
	s := taxRuleSelect + ` WHERE t.id = $1 AND t.group_id = $2`
	if lock {
		s += ` FOR UPDATE OF t`
	}
	t, err := scanTaxRule(tx.QueryRow(q.ctx, s, id, q.group))
	if errors.Is(err, pgx.ErrNoRows) {
		return t, &httpx.Problem{Status: http.StatusNotFound, Code: "not_found", Message: "This tax reference was not found."}
	}
	return t, err
}

func (q *req) mayChangeTaxRules(a authz.Action) bool {
	return q.perms.SuperAdmin && q.perms.Can(ResTaxReference, a)
}

func (q *req) auditTaxRule(tx pgx.Tx, action string, id uuid.UUID, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "master.tax_rule_" + action,
		Entity: "tax_reference_rule", EntityID: id.String(), IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

func (h *Handler) listTaxRules(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	kind := r.URL.Query().Get("kind")
	var list []TaxRule
	err := h.tx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, taxRuleSelect+` WHERE t.group_id = $1 AND ($2 = '' OR t.kind = $2)
			ORDER BY t.status, t.kind, t.code, t.effective_from DESC LIMIT 500`, q.group, kind)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (TaxRule, error) { return scanTaxRule(r) })
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if list == nil {
		list = []TaxRule{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"rules": list, "gstRates": tax.Rates(), "tdsSections": taxref.TDSCodes,
		"can": map[string]bool{"create": q.mayChangeTaxRules(authz.Create), "edit": q.mayChangeTaxRules(authz.Edit)}})
}

// resolveTaxRule answers which dated reference applies on a date.
func (h *Handler) resolveTaxRule(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	kind, code := v.Get("kind"), strings.TrimSpace(v.Get("code"))
	d, err := time.Parse(DateLayout, v.Get("date"))
	if err != nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"date": "Enter a date."})
		return
	}
	var bps int64
	switch kind {
	case taxref.GSTRate:
		if bps, err = tax.ParseFixed(code, tax.ScalePct); err != nil || !tax.ValidRate(bps) {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"code": "Choose a GST slab."})
			return
		}
		code = tax.FormatFixed(bps, tax.ScalePct)
	case taxref.GSTHSN:
	case taxref.TDSSection:
		c, ok := taxref.TDSCode(code)
		if !ok {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"code": "Choose a TDS section of the payment screen."})
			return
		}
		code = c
	default:
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"kind": "Choose the kind of reference."})
		return
	}
	var book taxref.Book
	err = h.tx(q, func(tx pgx.Tx) error {
		book, err = taxref.LoadGroup(q.ctx, tx, q.group)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	var rule *taxref.Rule
	out := map[string]any{"kind": kind, "code": code, "date": d.Format(DateLayout)}
	switch kind {
	case taxref.GSTRate:
		rule, err = book.Find(kind, code, d)
		p := book.SlabProblem(bps, d)
		out["available"], out["problem"] = p == "", p
	case taxref.GSTHSN:
		rule, err = book.HSN(code, d)
	case taxref.TDSSection:
		rule, err = book.TDS(code, d)
	}
	if err != nil {
		httpx.Fail(w, http.StatusConflict, "ambiguous_tax_reference", err.Error())
		return
	}
	out["rule"] = rule
	httpx.JSON(w, http.StatusOK, out)
}

// closedPeriod refuses a change whose affected days reach a closed year or a filed GST period of
// any company of the group. to nil is open-ended.
func closedPeriod(q *req, tx pgx.Tx, kind string, from time.Time, to *time.Time) error {
	rows, err := tx.Query(q.ctx, `SELECT id FROM companies WHERE group_id = $1`, q.group)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	if err := db.SetCompanyIDs(q.ctx, tx, ids); err != nil {
		return err
	}
	defer db.SetCompanyIDs(q.ctx, tx, q.companies) //nolint:errcheck
	var company string
	var through time.Time
	err = tx.QueryRow(q.ctx, `SELECT c.short_name, max(f.end_date) FROM fiscal_closings f JOIN companies c ON c.id = f.company_id
		WHERE c.group_id = $1 AND f.reopened_at IS NULL AND f.end_date >= $2 GROUP BY c.short_name ORDER BY 2 DESC LIMIT 1`, q.group, from).Scan(&company, &through)
	if err == nil {
		return fieldErrors{"effectiveFrom": fmt.Sprintf("%s has closed its books up to %s. A tax reference cannot change that period.", company, through.Format(DateLayout))}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if kind == taxref.TDSSection {
		return nil
	}
	err = tx.QueryRow(q.ctx, `SELECT c.short_name, g.period_end FROM gst_filings g JOIN companies c ON c.id = g.company_id
		WHERE c.group_id = $1 AND g.period_end >= $2 AND ($3::date IS NULL OR g.period_start <= $3) ORDER BY g.period_end DESC LIMIT 1`, q.group, from, to).Scan(&company, &through)
	if err == nil {
		return fieldErrors{"effectiveFrom": fmt.Sprintf("%s has filed GST up to %s. A tax reference cannot change that period.", company, through.Format(DateLayout))}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// reach is the end of the days a rule decides. The first window of a GST slab also decides every
// later day outside a window.
func reach(q *req, tx pgx.Tx, kind, code string, id uuid.UUID, from time.Time, to *time.Time) (*time.Time, error) {
	if kind != taxref.GSTRate {
		return to, nil
	}
	var earlier bool
	err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM tax_reference_rules WHERE group_id = $1 AND kind = $2 AND code = $3
		AND status = 'active' AND id <> $4 AND effective_from < $5)`, q.group, kind, code, id, from).Scan(&earlier)
	if err != nil || earlier {
		return to, err
	}
	return nil, nil
}

func taxRuleErr(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.ConstraintName == "tax_reference_rules_overlap" {
		return fieldErrors{"effectiveFrom": "These dates overlap another active reference for the same code. End the other one first."}
	}
	return err
}

func lockTaxRules(q *req, tx pgx.Tx) error {
	_, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('tax_reference_rules:' || $1::text, 0))`, q.group)
	return err
}

func optDate(s *string, field string, f fieldErrors) *time.Time {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	d, err := time.Parse(DateLayout, strings.TrimSpace(*s))
	if err != nil {
		f[field] = "Enter a date."
		return nil
	}
	return &d
}

func (h *Handler) createTaxRule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind          string  `json:"kind"`
		Code          string  `json:"code"`
		Rate          tax.Dec `json:"rate"`
		Threshold     *string `json:"threshold"`
		EffectiveFrom string  `json:"effectiveFrom"`
		EffectiveTo   *string `json:"effectiveTo"`
		Source        string  `json:"source"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if !q.mayChangeTaxRules(authz.Create) {
		reply(w, r, forbidden("Only a super admin with the right to add tax references adds a dated tax reference."))
		return
	}
	f := fieldErrors{}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	bps, err := tax.ParseFixed(string(in.Rate), tax.ScalePct)
	threshold := optText(in.Threshold, 120, "threshold", f)
	start := tax.GSTStart
	cat := ""
	switch in.Kind {
	case taxref.GSTRate, taxref.GSTHSN:
		if err != nil || !tax.ValidRate(bps) {
			f["rate"] = "Choose one of the GST slabs."
		}
		if threshold != nil {
			f["threshold"] = "Only a TDS section has a threshold."
		}
		if in.Kind == taxref.GSTRate {
			code = tax.FormatFixed(bps, tax.ScalePct)
		} else {
			cat = "hsn_sac"
		}
	case taxref.TDSSection:
		start, cat = tax.BooksStart, "tds_section"
		c, ok := taxref.TDSCode(code)
		if !ok {
			f["code"] = "Choose a TDS section of the payment screen."
		}
		code = c
		if err != nil || bps <= 0 || bps > 3000 {
			f["rate"] = "Use a rate above 0 and up to 30%."
		}
	default:
		f["kind"] = "Choose the kind of reference."
	}
	from, ferr := time.Parse(DateLayout, strings.TrimSpace(in.EffectiveFrom))
	switch {
	case ferr != nil:
		f["effectiveFrom"] = "Enter the first day the reference applies."
	case from.Before(start):
		f["effectiveFrom"] = "Use a date from " + start.Format(DateLayout) + "."
	}
	to := optDate(in.EffectiveTo, "effectiveTo", f)
	if to != nil && ferr == nil && to.Before(from) {
		f["effectiveTo"] = "The last day cannot be before the first."
	}
	source := cleanName(in.Source)
	if n := utf8.RuneCountInString(source); n < 3 || n > 200 {
		f["source"] = "Name the approved source, such as the notification number, in 3 to 200 characters."
	}
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	rate := tax.FormatFixed(bps, tax.ScalePct)
	var out TaxRule
	err = h.tx(q, func(tx pgx.Tx) error {
		if err := lockTaxRules(q, tx); err != nil {
			return err
		}
		var entry *uuid.UUID
		if cat != "" {
			var id uuid.UUID
			err := tx.QueryRow(q.ctx, `SELECT id FROM reference_entries WHERE group_id = $1 AND catalogue = $2 AND code = upper($3)
				AND is_active AND deleted_at IS NULL`, q.group, cat, code).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldErrors{"code": fmt.Sprintf("Add %s to the reference list and keep it active first.", strings.ToUpper(code))}
			}
			if err != nil {
				return err
			}
			entry = &id
		}
		id := uuid.New()
		end, err := reach(q, tx, in.Kind, code, id, from, to)
		if err != nil {
			return err
		}
		if err := closedPeriod(q, tx, in.Kind, from, end); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO tax_reference_rules (id, group_id, kind, code, entry_id, rate, threshold, effective_from, effective_to, source, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9, $10, $11)`, id, q.group, in.Kind, code, entry, rate, threshold, from, to, source, q.p.UserID); err != nil {
			return taxRuleErr(err)
		}
		if out, err = getTaxRule(q, tx, id, false); err != nil {
			return err
		}
		q.auditTaxRule(tx, "created", id, map[string]any{"kind": in.Kind, "code": code, "rate": rate, "threshold": threshold,
			"effectiveFrom": out.EffectiveFrom, "effectiveTo": out.EffectiveTo, "source": source})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

type taxRuleConflict struct{ now TaxRule }

func (taxRuleConflict) Error() string { return "conflict" }

func (h *Handler) updateTaxRule(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "ruleID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This tax reference was not found.")
		return
	}
	var in struct {
		EffectiveTo *string `json:"effectiveTo"`
		Withdraw    bool    `json:"withdraw"`
		Reason      string  `json:"reason"`
		Version     *int    `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if !q.mayChangeTaxRules(authz.Edit) {
		reply(w, r, forbidden("Only a super admin with the right to edit tax references changes a dated tax reference."))
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the tax reference again and repeat the change.")
		return
	}
	f := fieldErrors{}
	reason := cleanName(in.Reason)
	if n := utf8.RuneCountInString(reason); n < 3 || n > 200 {
		f["reason"] = "Say why, in 3 to 200 characters."
	}
	to := optDate(in.EffectiveTo, "effectiveTo", f)
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	var out TaxRule
	err = h.tx(q, func(tx pgx.Tx) error {
		if err := lockTaxRules(q, tx); err != nil {
			return err
		}
		t, err := getTaxRule(q, tx, id, true)
		if err != nil {
			return err
		}
		if t.Version != *in.Version {
			return taxRuleConflict{now: t}
		}
		if t.Status != "active" {
			return fieldErrors{"status": "This tax reference is withdrawn."}
		}
		details := map[string]any{"kind": t.Kind, "code": t.Code, "reason": reason}
		action := "ended"
		if in.Withdraw {
			action = "withdrawn"
			end, err := reach(q, tx, t.Kind, t.Code, t.ID, t.from, t.to)
			if err != nil {
				return err
			}
			if err := closedPeriod(q, tx, t.Kind, t.from, end); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `UPDATE tax_reference_rules SET status = 'withdrawn', version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`, id, q.p.UserID); err != nil {
				return err
			}
		} else {
			if to != nil && to.Before(t.from) {
				return fieldErrors{"effectiveTo": "The last day cannot be before the first."}
			}
			if (to == nil && t.to == nil) || (to != nil && t.to != nil && to.Equal(*t.to)) {
				return fieldErrors{"effectiveTo": "Choose a different last day."}
			}
			lo, hi := t.to, to
			if lo == nil || (hi != nil && hi.Before(*lo)) {
				lo, hi = hi, lo
			}
			if err := closedPeriod(q, tx, t.Kind, lo.AddDate(0, 0, 1), hi); err != nil {
				var fe fieldErrors
				if errors.As(err, &fe) {
					return fieldErrors{"effectiveTo": fe["effectiveFrom"]}
				}
				return err
			}
			if _, err := tx.Exec(q.ctx, `UPDATE tax_reference_rules SET effective_to = $2, version = version + 1, updated_by = $3, updated_at = now() WHERE id = $1`, id, to, q.p.UserID); err != nil {
				return taxRuleErr(err)
			}
			details["from"] = t.EffectiveTo
		}
		if out, err = getTaxRule(q, tx, id, false); err != nil {
			return err
		}
		if !in.Withdraw {
			details["to"] = out.EffectiveTo
		}
		q.auditTaxRule(tx, action, id, details)
		return nil
	})
	var tc taxRuleConflict
	if errors.As(err, &tc) {
		httpx.FailDetails(w, http.StatusConflict, "changed_meanwhile", "Someone else changed this tax reference after you opened it. Check how it is now.", tc.now)
		return
	}
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) taxRuleHistory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "ruleID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This tax reference was not found.")
		return
	}
	q := begin(r)
	var list []historyRow
	err = h.tx(q, func(tx pgx.Tx) error {
		if _, err := getTaxRule(q, tx, id, false); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT l.at, l.action, l.details, u.full_name, c.short_name
			  FROM audit_log l
			  LEFT JOIN users u     ON u.id = l.user_id
			  LEFT JOIN companies c ON c.id = l.company_id
			 WHERE l.entity = 'tax_reference_rule' AND l.entity_id = $1 AND l.action LIKE 'master.tax\_rule\_%'
			   AND l.company_id IN (SELECT id FROM companies WHERE group_id = $2)
			 ORDER BY l.id DESC LIMIT 100`, id.String(), q.group)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (historyRow, error) {
			var x historyRow
			err := r.Scan(&x.At, &x.Action, &x.Details, &x.UserName, &x.Company)
			return x, err
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if list == nil {
		list = []historyRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"history": list})
}

package finance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/exportcap"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/listcols"
	"spjerp/internal/tax"
)

type journalLineView struct {
	LineNo    int     `json:"lineNo"`
	Account   ref     `json:"account"`
	SystemKey *string `json:"systemKey"`
	PartyType string  `json:"partyType,omitempty"`
	Party     *ref    `json:"party"`
	Branch    ref     `json:"branch"`
	Debit     string  `json:"debit"`
	Credit    string  `json:"credit"`
	Narration string  `json:"narration"`
}

type journalView struct {
	ID            uuid.UUID         `json:"id"`
	Source        string            `json:"source"`
	SourceLabel   string            `json:"sourceLabel"`
	VoucherType   string            `json:"voucherType"`
	SourceID      *uuid.UUID        `json:"sourceId"`
	Number        *string           `json:"number"`
	Status        string            `json:"status"`
	Branch        ref               `json:"branch"`
	ToBranch      *ref              `json:"toBranch"`
	Date          string            `json:"date"`
	Narration     string            `json:"narration"`
	Reference     string            `json:"reference"`
	Total         string            `json:"total"`
	Lines         []journalLineView `json:"lines"`
	Debit         string            `json:"debit"`  // of the lines the caller can see
	Credit        string            `json:"credit"` // of the lines the caller can see
	Partial       bool              `json:"partial"`
	CompanyCommon bool              `json:"companyCommon"`
	ReversalOf    *ref              `json:"reversalOf"`
	ReversedBy    *ref              `json:"reversedBy"`
	RefundOf      *ref              `json:"refundOf"` // the advance a refund pays back (DUET-FIX 03)
	PrintCount    int               `json:"printCount"`
	Version       int               `json:"version"`
	CreatedBy     string            `json:"createdBy"`
	CreatedAt     time.Time         `json:"createdAt"`
	UpdatedBy     *string           `json:"updatedBy"`
	UpdatedAt     *time.Time        `json:"updatedAt"`
	PostedBy      *string           `json:"postedBy"`
	PostedAt      *time.Time        `json:"postedAt"`
	CancelledBy   *string           `json:"cancelledBy"`
	CancelledAt   *time.Time        `json:"cancelledAt"`
	CancelReason  *string           `json:"cancelReason"`
	Can           map[string]bool   `json:"can"`
}

func (h *Handler) loadJournal(q *req, tx pgx.Tx, id uuid.UUID) (*journalView, error) {
	v := &journalView{}
	var toID, revOf *uuid.UUID
	var toCode, toName, revOfNo *string
	var refundID *uuid.UUID
	var refundNo string
	err := tx.QueryRow(q.ctx, `
		SELECT x.id, x.source, x.source_id, x.entry_no, x.status, COALESCE(b.id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(b.code, 'CO'), COALESCE(b.name, 'Company common'), tb.id, tb.code, tb.name,
		       to_char(x.entry_date, 'YYYY-MM-DD'), x.narration, COALESCE(x.reference, ''), x.total::text,
		       x.reversal_of, o.entry_no, x.print_count, x.version, cu.full_name, x.created_at, uu.full_name, x.updated_at,
		       pu.full_name, x.posted_at, xu.full_name, x.cancelled_at, x.cancel_reason, x.company_common, x.voucher_type,
		       rp.id, COALESCE(rp.payment_no, '')
		  FROM journal_entries x
		  LEFT JOIN payments rp    ON rp.id = x.refund_payment_id
		  LEFT JOIN branches b     ON b.id = x.branch_id
		  LEFT JOIN branches tb    ON tb.id = x.to_branch_id
		  LEFT JOIN journal_entries o ON o.id = x.reversal_of
		  JOIN users cu            ON cu.id = x.created_by
		  LEFT JOIN users uu       ON uu.id = x.updated_by
		  LEFT JOIN users pu       ON pu.id = x.posted_by
		  LEFT JOIN users xu       ON xu.id = x.cancelled_by
		 WHERE x.id = $1 AND x.deleted_at IS NULL`, id).
		Scan(&v.ID, &v.Source, &v.SourceID, &v.Number, &v.Status, &v.Branch.ID, &v.Branch.Code, &v.Branch.Name, &toID, &toCode, &toName,
			&v.Date, &v.Narration, &v.Reference, &v.Total, &revOf, &revOfNo, &v.PrintCount, &v.Version, &v.CreatedBy, &v.CreatedAt,
			&v.UpdatedBy, &v.UpdatedAt, &v.PostedBy, &v.PostedAt, &v.CancelledBy, &v.CancelledAt, &v.CancelReason, &v.CompanyCommon, &v.VoucherType,
			&refundID, &refundNo)
	if err != nil {
		return nil, err
	}
	if refundID != nil {
		v.RefundOf = &ref{ID: *refundID, Name: refundNo}
	}
	v.SourceLabel = sourceLabel(v.Source)
	switch v.VoucherType {
	case voucherCT:
		v.SourceLabel = sourceLabel(sourceContra)
	case voucherRF:
		v.SourceLabel = sourceLabel(sourceRefund)
	}
	if toID != nil {
		v.ToBranch = &ref{ID: *toID, Code: *toCode, Name: *toName}
	}
	if revOf != nil {
		v.ReversalOf = &ref{ID: *revOf}
		if revOfNo != nil {
			v.ReversalOf.Name = *revOfNo
		}
	}
	var revID uuid.UUID
	if err := tx.QueryRow(q.ctx, `SELECT id FROM journal_entries WHERE reversal_of = $1`, id).Scan(&revID); err == nil {
		v.ReversedBy = &ref{ID: revID}
	}
	rows, err := tx.Query(q.ctx, `
		SELECT l.line_no, a.id, a.code, a.name, a.system_key, l.party_type, l.party_id, COALESCE(c.name, s.name, ''),
		       COALESCE(b.id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(b.code, 'CO'), COALESCE(b.name, 'Company common'), l.debit::text, l.credit::text, COALESCE(l.narration, ''),
		       (l.debit * 100)::bigint, (l.credit * 100)::bigint
		  FROM journal_lines l
		  JOIN accounts a ON a.id = l.account_id
		  LEFT JOIN branches b ON b.id = l.branch_id
		  LEFT JOIN customers c ON l.party_type = 'customer' AND c.id = l.party_id
		  LEFT JOIN suppliers s ON l.party_type = 'supplier' AND s.id = l.party_id
		 WHERE l.entry_id = $1 ORDER BY l.line_no`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var drT, crT int64
	v.Lines = []journalLineView{}
	for rows.Next() {
		var l journalLineView
		var partyType *string
		var partyID *uuid.UUID
		var partyName string
		var dr, cr int64
		if err := rows.Scan(&l.LineNo, &l.Account.ID, &l.Account.Code, &l.Account.Name, &l.SystemKey, &partyType, &partyID, &partyName,
			&l.Branch.ID, &l.Branch.Code, &l.Branch.Name, &l.Debit, &l.Credit, &l.Narration, &dr, &cr); err != nil {
			return nil, err
		}
		if l.SystemKey != nil {
			l.PartyType = ledger.PartyType(*l.SystemKey)
		}
		if partyID != nil {
			l.Party = &ref{ID: *partyID, Name: partyName}
			if partyType != nil {
				l.PartyType = *partyType
			}
			if l.Narration == partyName {
				l.Narration = ""
			}
		}
		drT += dr
		crT += cr
		v.Lines = append(v.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	v.Debit, v.Credit = tax.Money(drT), tax.Money(crT)
	v.Partial = tax.Money(drT) != v.Total // a branch-limited user sees one end of a transfer only
	manual := v.Source == ledger.SourceManual && v.ReversalOf == nil
	at := func(a authz.Action) bool { return q.perms.CanAt(resJournal, a, v.Branch.ID) }
	draft, posted := v.Status == "draft", v.Status == "posted"
	srcRes := v.Source // the resource of the document that posted it: the same code, but for closings
	switch srcRes {
	case ledger.SourceClosing:
		srcRes = resPeriod
	case ledger.SourceTransferReceipt:
		srcRes = ledger.SourceTransfer
	}
	v.Can = map[string]bool{
		"edit": manual && draft && at(authz.Edit), "delete": manual && draft && at(authz.Delete),
		"approve": manual && draft && at(authz.Approve), "cancel": manual && posted && at(authz.Delete),
		"print":  at(authz.Print) || (v.ToBranch != nil && q.perms.CanAt(resJournal, authz.Print, v.ToBranch.ID)),
		"ledger": anywhere(q.scope, resAccount, authz.Read),
		"source": v.SourceID != nil && (q.perms.CanAt(srcRes, authz.Read, v.Branch.ID) ||
			v.ToBranch != nil && q.perms.CanAt(srcRes, authz.Read, v.ToBranch.ID)),
	}
	return v, nil
}

func (h *Handler) getJournal(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "entryID")
	if !ok {
		return
	}
	q := begin(r)
	var v *journalView
	err := h.tx(q, resJournal, authz.Read, func(tx pgx.Tx) (err error) {
		v, err = h.loadJournal(q, tx, id)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// printJournal returns what the printed journal voucher shows.
func (h *Handler) printJournal(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "entryID")
	if !ok {
		return
	}
	q := begin(r)
	var v *journalView
	var company struct {
		LegalName string          `json:"legalName"`
		GSTIN     string          `json:"gstin"`
		Address   json.RawMessage `json:"address"`
	}
	err := h.tx(q, resJournal, authz.Print, func(tx pgx.Tx) (err error) {
		if v, err = h.loadJournal(q, tx, id); err != nil {
			return err
		}
		if !v.Can["print"] {
			return forbidden("You cannot print journal entries at " + v.Branch.Name + ".")
		}
		return tx.QueryRow(q.ctx, `
			SELECT c.legal_name, COALESCE(c.tax_id, ''),
			       COALESCE((SELECT h.address FROM branches h WHERE h.company_id = c.id AND h.kind = 'head_office' AND h.is_active LIMIT 1), '{}')
			  FROM companies c WHERE c.id = $1`, q.company).Scan(&company.LegalName, &company.GSTIN, &company.Address)
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"entry": v, "company": company})
}

// recordJournalPrint counts a printed copy of a posted entry, just before the browser prints it.
func (h *Handler) recordJournalPrint(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "entryID")
	if !ok {
		return
	}
	q := begin(r)
	var copyNo int
	err := h.tx(q, resJournal, authz.Print, func(tx pgx.Tx) error {
		s, err := h.lockEntry(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resJournal, authz.Print, s.branch) && (s.to == nil || !q.perms.CanAt(resJournal, authz.Print, *s.to)) {
			return forbidden("You cannot print journal entries at " + s.branchNm + ".")
		}
		if s.status != "posted" {
			return nil // drafts and cancelled entries print marked as such, uncounted
		}
		if err := tx.QueryRow(q.ctx, `UPDATE journal_entries SET print_count = print_count + 1 WHERE id = $1 RETURNING print_count`,
			id).Scan(&copyNo); err != nil {
			return err
		}
		q.audit(tx, "finance.journal_printed", "journal_entry", id.String(), map[string]any{"number": *s.number, "copy": copyNo})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"printCount": copyNo})
}

// ---- List ----

type journalFilter struct {
	status, source, search, from, to string
	branch                           *uuid.UUID
}

func (h *Handler) readJournalFilter(r *http.Request, q *req) (journalFilter, map[string]string) {
	v := r.URL.Query()
	f := journalFilter{status: v.Get("status"), source: v.Get("source"), search: strings.TrimSpace(v.Get("q")), from: v.Get("from"), to: v.Get("to")}
	bad := map[string]string{}
	switch f.status {
	case "", "draft", "posted", "cancelled":
	default:
		bad["status"] = "Unknown status."
	}
	if _, ok := sourceLabelOK(f.source); !ok && f.source != "" {
		bad["source"] = "Unknown type."
	}
	for k, dt := range map[string]string{"from": f.from, "to": f.to} {
		if dt != "" {
			if _, err := time.Parse(tax.DateLayout, dt); err != nil {
				bad[k] = "Use a date like 2026-04-01."
			}
		}
	}
	if httpx.CharCount(f.search) > 80 {
		f.search = httpx.ClipChars(f.search, 80)
	}
	branch, err := h.branchFilter(q)
	if err = noteBadBranch(bad, err); err != nil {
		bad["branch"] = "The branch filter could not be checked."
	}
	f.branch = branch
	return f, bad
}

// journalWhere: $1 source, $2 search, $3 from, $4 to, $5 branch (either end).
const journalWhere = `x.deleted_at IS NULL
	AND ($1 = '' OR (x.source = $1 AND ($1 <> 'manual' OR x.voucher_type = 'JV')) OR ($1 = 'contra' AND x.source = 'manual' AND x.voucher_type = 'CT') OR ($1 = 'refund' AND x.source = 'manual' AND x.voucher_type = 'RF'))
	AND ($2 = '' OR x.entry_no ILIKE '%' || $2 || '%' OR x.narration ILIKE '%' || $2 || '%' OR x.reference ILIKE '%' || $2 || '%'
	     OR EXISTS (SELECT 1 FROM voucher_number_rewrites r WHERE r.company_id = x.company_id AND r.new_no = x.entry_no AND r.old_no ILIKE '%' || $2 || '%'))
	AND ($3 = '' OR x.entry_date >= $3::date)
	AND ($4 = '' OR x.entry_date <= $4::date)
	AND ($5::uuid IS NULL OR x.branch_id = $5 OR x.to_branch_id = $5)`

func (f journalFilter) args() []any { return []any{f.source, f.search, f.from, f.to, f.branch} }

type journalRow struct {
	ID        uuid.UUID  `json:"id"`
	Number    *string    `json:"number"`
	Status    string     `json:"status"`
	Date      string     `json:"date"`
	Source    string     `json:"source"`
	SourceID  *uuid.UUID `json:"sourceId"`
	Branch    ref        `json:"branch"`
	ToBranch  *ref       `json:"toBranch"`
	Narration string     `json:"narration"`
	Reference string     `json:"reference"`
	Total     string     `json:"total"`
	Reversal  bool       `json:"reversal"`
	CreatedBy string     `json:"createdBy"`
	// VoucherType is JV or CT for a manual entry (CONTRA-01); JV for every posting.
	VoucherType string `json:"voucherType"`
	// DUET-FIX 11: when it was made and who last changed it (nil when never changed). No quantity.
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedBy *string    `json:"updatedBy"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

var journalSorts = map[string]string{
	"date": "x.entry_date, x.created_at", "-date": "x.entry_date DESC, x.created_at DESC",
	"number": "x.entry_no NULLS LAST, x.created_at", "-number": "x.entry_no DESC NULLS LAST, x.created_at DESC",
	"amount": "x.total, x.entry_date DESC", "-amount": "x.total DESC, x.entry_date DESC",
}

func sourceList() []map[string]string {
	out := []map[string]string{}
	for _, s := range []string{ledger.SourceManual, ledger.SourceSales, ledger.SourcePurchase, ledger.SourceAdjustment, ledger.SourceTransfer,
		sourceContra, sourceRefund, ledger.SourcePayment, ledger.SourceCreditNote, ledger.SourceDebitNote, ledger.SourceReceipt, ledger.SourcePayroll, ledger.SourceProduction, ledger.SourcePOSSale, ledger.SourcePOSSession, ledger.SourceClosing, ledger.SourceAllocation} {
		out = append(out, map[string]string{"value": s, "label": sourceLabel(s)})
	}
	// Sources of the plug-in business modules compiled into this build.
	for _, s := range ledger.PluginSources() {
		l, _ := ledger.SourceLabel(s)
		out = append(out, map[string]string{"value": s, "label": l})
	}
	return out
}

func (h *Handler) listJournals(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := h.readJournalFilter(r, q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	order, ok := journalSorts[r.URL.Query().Get("sort")]
	if !ok {
		order = journalSorts["-date"]
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 25)
	var list []journalRow
	counts := map[string]int{"all": 0, "draft": 0, "posted": 0, "cancelled": 0}
	var total int
	err := h.tx(q, resJournal, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT x.status, count(*) FROM journal_entries x WHERE `+journalWhere+` GROUP BY x.status`, f.args()...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s string
			var n int
			if err := rows.Scan(&s, &n); err != nil {
				rows.Close()
				return err
			}
			counts[s] = n
			counts["all"] += n
		}
		rows.Close()
		total = counts["all"]
		if f.status != "" {
			total = counts[f.status]
		}
		rows, err = tx.Query(q.ctx, `
			SELECT x.id, x.entry_no, x.status, to_char(x.entry_date, 'YYYY-MM-DD'), x.source, x.source_id,
			       COALESCE(b.id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(b.code, 'CO'), COALESCE(b.name, 'Company common'), tb.id, tb.code, tb.name, x.narration, COALESCE(x.reference, ''), x.total::text,
			       x.reversal_of IS NOT NULL, u.full_name, x.voucher_type, x.created_at, uu.full_name, x.updated_at
			  FROM journal_entries x
			  LEFT JOIN branches b ON b.id = x.branch_id
			  LEFT JOIN branches tb ON tb.id = x.to_branch_id
			  JOIN users u ON u.id = x.created_by
			  LEFT JOIN users uu ON uu.id = x.updated_by
			 WHERE `+journalWhere+` AND ($6 = '' OR x.status = $6)
			 ORDER BY `+order+` LIMIT `+strconv.Itoa(size)+` OFFSET `+strconv.Itoa((page-1)*size), append(f.args(), f.status)...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (journalRow, error) {
			var x journalRow
			var toID *uuid.UUID
			var toCode, toName *string
			err := row.Scan(&x.ID, &x.Number, &x.Status, &x.Date, &x.Source, &x.SourceID, &x.Branch.ID, &x.Branch.Code, &x.Branch.Name,
				&toID, &toCode, &toName, &x.Narration, &x.Reference, &x.Total, &x.Reversal, &x.CreatedBy, &x.VoucherType, &x.CreatedAt, &x.UpdatedBy, &x.UpdatedAt)
			if toID != nil {
				x.ToBranch = &ref{ID: *toID, Code: *toCode, Name: *toName}
			}
			return x, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	branches, err := h.visibleBranches(q, resJournal, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": list, "total": total, "page": page, "pageSize": size, "counts": counts, "sources": sourceList(),
		"branches": branches, "today": tax.Today().Format(tax.DateLayout),
		"can": map[string]bool{"create": anywhere(q.scope, resJournal, authz.Create), "download": anywhere(q.scope, resJournal, authz.Download),
			"import": anywhere(q.scope, resJournal, authz.Create) && anywhere(q.scope, resJournal, authz.Import)},
	})
}

// exportJournals writes the lines of the filtered entries as CSV, one row per line.
func (h *Handler) exportJournals(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := h.readJournalFilter(r, q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	_ = cw.Write([]string{"Date", "Number", "Type", "Status", "Branch", "Narration", "Account code", "Account", "Party", "Debit", "Credit", "Line note",
		"Created by", "Created at", "Updated by", "Updated at"})
	n := 0
	err := h.tx(q, resJournal, authz.Download, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT to_char(x.entry_date, 'YYYY-MM-DD'), COALESCE(x.entry_no, ''), CASE x.voucher_type WHEN 'CT' THEN 'contra' WHEN 'RF' THEN 'refund' ELSE x.source END, x.status, x.reversal_of IS NOT NULL, COALESCE(lb.name, 'Company common'),
			       x.narration, a.code, a.name, COALESCE(c.name, s.name, ''), l.debit::text, l.credit::text, COALESCE(l.narration, ''),
			       `+listcols.Audit("x")+`
			  FROM journal_entries x
			  JOIN users cu ON cu.id = x.created_by LEFT JOIN users uu ON uu.id = x.updated_by
			  JOIN journal_lines l ON l.entry_id = x.id
			  JOIN accounts a ON a.id = l.account_id
			  LEFT JOIN branches lb ON lb.id = l.branch_id
			  LEFT JOIN customers c ON l.party_type = 'customer' AND c.id = l.party_id
			  LEFT JOIN suppliers s ON l.party_type = 'supplier' AND s.id = l.party_id
			 WHERE `+journalWhere+` AND ($6 = '' OR x.status = $6)
			 ORDER BY x.entry_date, x.created_at, l.line_no LIMIT `+strconv.Itoa(exportLimit+1), append(f.args(), f.status)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var date, num, source, status, branch, narr, code, name, party, dr, cr, note string
			made := make([]string, 4)
			var reversal bool
			if err := rows.Scan(&date, &num, &source, &status, &reversal, &branch, &narr, &code, &name, &party, &dr, &cr, &note,
				&made[0], &made[1], &made[2], &made[3]); err != nil {
				return err
			}
			label := map[string]string{"draft": "Draft", "posted": "Posted", "cancelled": "Cancelled"}[status]
			if reversal {
				label = "Reversal"
			}
			if note == party {
				note = ""
			}
			_ = cw.Write(append([]string{date, num, sourceLabel(source), label, branch, tax.SafeCell(narr), tax.SafeCell(code), tax.SafeCell(name),
				tax.SafeCell(party), blankZero(dr), blankZero(cr), tax.SafeCell(note)}, safeCells(made)...))
			n++
			if n > exportLimit {
				return exportcap.ErrTooLarge
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		q.audit(tx, "finance.journals_exported", "journal_entry", "", map[string]any{"rows": n})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	sendCSV(w, fmt.Sprintf("journal-entries-%s.csv", tax.Today().Format("20060102")), buf.Bytes())
}

// ---- Form support ----

func (h *Handler) journalOptions(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	type branchOpt struct {
		ID        uuid.UUID `json:"id"`
		Code      string    `json:"code"`
		Name      string    `json:"name"`
		CanCreate bool      `json:"canCreate"`
		CanEdit   bool      `json:"canEdit"`
	}
	all, err := h.companyBranches(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	branches := []branchOpt{}
	for _, b := range all {
		if !b.Active {
			continue
		}
		o := branchOpt{ID: b.ID, Code: b.Code, Name: b.Name,
			CanCreate: q.perms.CanAt(resJournal, authz.Create, b.ID), CanEdit: q.perms.CanAt(resJournal, authz.Edit, b.ID)}
		if o.CanCreate || o.CanEdit {
			branches = append(branches, o)
		}
	}
	type accountOpt struct {
		ID        uuid.UUID `json:"id"`
		Code      string    `json:"code"`
		Name      string    `json:"name"`
		Group     string    `json:"group"`
		GroupName string    `json:"groupName"`
		Nature    string    `json:"nature"`
		PartyType string    `json:"partyType,omitempty"`
		Postable  bool      `json:"postable"` // false for Stock in hand
	}
	var accounts []accountOpt
	err = h.companyTx(q, func(tx pgx.Tx) error {
		if err := ensureChart(q, tx); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT id, code, name, group_code, nature, COALESCE(system_key, '') FROM accounts WHERE is_active ORDER BY code`)
		if err != nil {
			return err
		}
		accounts, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (accountOpt, error) {
			var a accountOpt
			var key string
			err := r.Scan(&a.ID, &a.Code, &a.Name, &a.Group, &a.Nature, &key)
			g, _ := ledger.GroupOf(a.Group)
			a.GroupName, a.PartyType, a.Postable = g.Name, ledger.PartyType(key), key != ledger.KeyInventory
			return a, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	var headOffice *branchInfo
	var ho branchInfo
	if err := h.pool.QueryRow(q.ctx, `SELECT id, code, name, is_active FROM branches WHERE company_id = $1 AND kind = 'head_office' AND is_active`, q.company).
		Scan(&ho.ID, &ho.Code, &ho.Name, &ho.Active); err == nil {
		headOffice = &ho
	}
	companyWide, _ := q.perms.Branches(resJournal, authz.Create)
	httpx.JSON(w, http.StatusOK, map[string]any{"branches": branches, "accounts": accounts, "today": tax.Today().Format(tax.DateLayout),
		"headOffice": headOffice, "companyWide": companyWide})
}

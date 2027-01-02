package finance

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// account is a row of the chart with its totals over a period. Balance is debits less credits.
type account struct {
	ID            uuid.UUID  `json:"id"`
	Code          string     `json:"code"`
	Name          string     `json:"name"`
	Group         string     `json:"group"`
	GroupName     string     `json:"groupName"`
	Nature        string     `json:"nature"`
	SystemKey     *string    `json:"systemKey"`
	PartyType     string     `json:"partyType,omitempty"`
	Active        bool       `json:"active"`
	Description   string     `json:"description"`
	Debit         string     `json:"debit"`
	Credit        string     `json:"credit"`
	Balance       string     `json:"balance"`
	Moved         bool       `json:"moved"`
	OwnerBranchID *uuid.UUID `json:"ownerBranchId,omitempty"`
	CreatedBy     string     `json:"createdBy"`
	UpdatedBy     *string    `json:"updatedBy"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     *time.Time `json:"updatedAt"`
	dr, cr        int64
	created       time.Time
}

func (a *account) net() int64 { return a.dr - a.cr }

func (h *Handler) fillBankOwners(q *req, tx pgx.Tx, list []account) error {
	rows, err := tx.Query(q.ctx, `SELECT id, owner_branch_id FROM accounts WHERE group_code = 'cash_bank' AND owner_branch_id IS NOT NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	owners := map[uuid.UUID]uuid.UUID{}
	for rows.Next() {
		var id, br uuid.UUID
		if err := rows.Scan(&id, &br); err != nil {
			return err
		}
		owners[id] = br
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range list {
		if br, ok := owners[list[i].ID]; ok {
			id := br
			list[i].OwnerBranchID = &id
		}
	}
	return nil
}

func ist() *time.Location {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 5*3600+30*60)
	}
	return loc
}

func accountInListDates(a account, from, to string) bool {
	day := a.created.In(ist()).Format("2006-01-02")
	return (from == "" || day >= from) && (to == "" || day <= to)
}

// loadAccounts reads the chart with each account's debits and credits from `from` (nil: the
// beginning) to `to`, at one branch or at every branch the transaction may see. A period (from
// set) leaves year-end closings out, so a profit and loss shows the year's income and expenses;
// a balance as of a date includes them.
func loadAccounts(q *req, tx pgx.Tx, from *time.Time, to time.Time, branch *uuid.UUID) ([]account, error) {
	rows, err := tx.Query(q.ctx, `
		WITH bal AS (
		  SELECT l.account_id, sum(l.debit) AS dr, sum(l.credit) AS cr
		    FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		   WHERE e.status <> 'draft' AND e.deleted_at IS NULL
		     AND ($1::date IS NULL OR (e.entry_date >= $1 AND e.source <> 'finance.closing')) AND e.entry_date <= $2
		     AND ($3::uuid IS NULL OR l.branch_id = $3)
		   GROUP BY l.account_id)
		SELECT a.id, a.code, a.name, a.group_code, a.nature, a.system_key, a.is_active, COALESCE(a.description, ''),
		       (COALESCE(bal.dr, 0) * 100)::bigint, (COALESCE(bal.cr, 0) * 100)::bigint, bal.account_id IS NOT NULL, a.created_at,
		       COALESCE(cu.full_name, ''), uu.full_name, a.updated_at
		  FROM accounts a LEFT JOIN bal ON bal.account_id = a.id
		  LEFT JOIN users cu ON cu.id = a.created_by
		  LEFT JOIN users uu ON uu.id = a.updated_by
		 ORDER BY a.code`, from, to, branch)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (account, error) {
		var a account
		err := r.Scan(&a.ID, &a.Code, &a.Name, &a.Group, &a.Nature, &a.SystemKey, &a.Active, &a.Description, &a.dr, &a.cr, &a.Moved, &a.created, &a.CreatedBy, &a.UpdatedBy, &a.UpdatedAt)
		a.CreatedAt = a.created
		g, _ := ledger.GroupOf(a.Group)
		a.GroupName = g.Name
		if a.SystemKey != nil {
			a.PartyType = ledger.PartyType(*a.SystemKey)
		}
		a.Debit, a.Credit, a.Balance = tax.Money(a.dr), tax.Money(a.cr), tax.Money(a.dr-a.cr)
		return a, err
	})
}

// ensureChart gives a company its standard chart. A group ledger may already have linked one
// account, so the chart is filled even when the company is not empty.
func ensureChart(q *req, tx pgx.Tx) error {
	return ledger.EnsureChart(q.ctx, tx, q.company)
}

func (h *Handler) listAccounts(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	bad := map[string]string{}
	asOf := dateParam(r, "asOf", tax.Today(), bad)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	status := r.URL.Query().Get("status")
	from, to := httpx.ListDates(r)
	branch, err := h.branchFilter(q)
	if err = noteBadBranch(bad, err); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var list []account
	if err := h.companyTx(q, func(tx pgx.Tx) error { return ensureChart(q, tx) }); err != nil {
		fail(w, r, err)
		return
	}
	err = h.tx(q, resAccount, authz.View, func(tx pgx.Tx) error {
		all, err := loadAccounts(q, tx, nil, asOf, branch)
		if err != nil {
			return err
		}
		list = []account{}
		for _, a := range all {
			if search != "" && !strings.Contains(strings.ToLower(a.Name), search) && !strings.HasPrefix(strings.ToLower(a.Code), search) {
				continue
			}
			if (status == "active" && !a.Active) || (status == "inactive" && a.Active) {
				continue
			}
			if !accountInListDates(a, from, to) {
				continue
			}
			list = append(list, a)
		}
		return h.fillBankOwners(q, tx, list)
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	branches, err := h.visibleBranches(q, resAccount, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"accounts": list, "groups": ledger.Groups, "branches": branches, "branch": branch,
		"asOf": asOf.Format(tax.DateLayout), "today": tax.Today().Format(tax.DateLayout),
		"can": map[string]bool{
			"create": anywhere(q.scope, resAccount, authz.Create), "edit": anywhere(q.scope, resAccount, authz.Edit),
			"download": anywhere(q.scope, resAccount, authz.Download), "ledger": anywhere(q.scope, resAccount, authz.Read),
		},
	})
}

var codePattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,10}$`)

type accountInput struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Group       string `json:"group"`
	Description string `json:"description"`
	Active      *bool  `json:"active"`
}

func (in *accountInput) check() map[string]string {
	f := map[string]string{}
	in.Code, in.Name, in.Description = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if !codePattern.MatchString(in.Code) {
		f["code"] = "Use 1 to 10 letters, digits or hyphens."
	}
	if httpx.CharCount(in.Name) < 2 || httpx.CharCount(in.Name) > 80 {
		f["name"] = "Enter a name of 2 to 80 characters."
	}
	if _, ok := ledger.GroupOf(in.Group); !ok {
		f["group"] = "Choose a group."
	}
	if httpx.CharCount(in.Description) > 200 {
		f["description"] = "Keep it under 200 characters."
	}
	return f
}

func duplicateCode(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "code")
}

func (h *Handler) createAccount(w http.ResponseWriter, r *http.Request) {
	var in accountInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if f := in.check(); len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This account needs a safe request identity. Reload the page and try again.",
		})
		return
	}
	key := &k
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	g, _ := ledger.GroupOf(in.Group)
	status := http.StatusCreated
	err = h.companyTx(q, func(tx pgx.Tx) error {
		held, err := idem.HoldReq(q.ctx, tx, q.company, key, r, httpx.Raw(r))
		if err != nil {
			return err
		}
		if held {
			replay, err := idem.Load(q.ctx, tx, q.company, *key)
			if err != nil {
				return err
			}
			if replay == "" {
				return errors.New("the earlier account left no answer")
			}
			parsed, err := uuid.Parse(replay)
			if err != nil {
				return err
			}
			id, status = parsed, http.StatusOK
			return nil
		}
		if err := ensureChart(q, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO accounts (id, company_id, code, name, group_code, nature, description, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8)`,
			id, q.company, in.Code, in.Name, in.Group, g.Nature, in.Description, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "finance.account_created", "account", id.String(), map[string]any{"code": in.Code, "name": in.Name, "group": g.Name})
		return idem.Save(q.ctx, tx, q.company, *key, id.String())
	})
	if duplicateCode(err) {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"code": "Another account has this code."})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id})
}

func (h *Handler) updateAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "accountID")
	if !ok {
		return
	}
	// The code field is read as sent: left out, null or a string (CR1-2).
	var sent struct {
		accountInput
		Code codes.Sent `json:"code"`
	}
	if !httpx.Decode(w, r, &sent) {
		return
	}
	in := sent.accountInput
	in.Code = sent.Code.Value
	f := in.check()
	delete(f, "code") // a code is never re-checked on edit; it is locked
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	g, _ := ledger.GroupOf(in.Group)
	err := h.companyTx(q, func(tx pgx.Tx) error {
		var code, name, group, description string
		var key *string
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT code, name, group_code, system_key, is_active, COALESCE(description, '') FROM accounts WHERE id = $1 FOR UPDATE`, id).
			Scan(&code, &name, &group, &key, &active, &description); err != nil {
			return err
		}
		newActive := active
		if in.Active != nil {
			newActive = *in.Active
		}
		// A code is locked once created (CODE-LOCK-01): the edit may only repeat it.
		if !sent.Code.Keeps(code) {
			return invalid(map[string]string{"code": codes.MsgLocked})
		}
		in.Code = code
		if key != nil {
			f := map[string]string{}
			if in.Group != group {
				f["group"] = "Postings use this account, so its group is fixed."
			}
			if !newActive {
				f["active"] = "Postings use this account, so it cannot be closed."
			}
			if len(f) > 0 {
				return invalid(f)
			}
		}
		if name == in.Name && group == in.Group && description == in.Description && active == newActive {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE accounts SET code = $2, name = $3, group_code = $4, nature = $5, description = NULLIF($6, ''), is_active = $7,
			       updated_by = $8, updated_at = now() WHERE id = $1`,
			id, in.Code, in.Name, in.Group, g.Nature, in.Description, newActive, q.p.UserID); err != nil {
			return err
		}
		details := map[string]any{"code": code, "name": in.Name}
		if name != in.Name {
			details["nameChange"] = map[string]string{"from": name, "to": in.Name}
		}
		if group != in.Group {
			old, _ := ledger.GroupOf(group)
			details["groupChange"] = map[string]string{"from": old.Name, "to": g.Name}
		}
		if active != newActive {
			details["active"] = newActive
		}
		q.audit(tx, "finance.account_updated", "account", id.String(), details)
		return nil
	})
	if duplicateCode(err) {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"code": "Another account has this code."})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) exportAccounts(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	bad := map[string]string{}
	asOf := dateParam(r, "asOf", tax.Today(), bad)
	from, to := httpx.ListDates(r)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	branch, err := h.branchFilter(q)
	if err = noteBadBranch(bad, err); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // byte order mark, so Excel reads the file as UTF-8
	cw := tax.NewCSVWriter(&buf)
	_ = cw.Write([]string{"Balances as of " + asOf.Format(tax.DateLayout)})
	_ = cw.Write([]string{"Code", "Account", "Group", "Nature", "Debit balance", "Credit balance", "Status"})
	err = h.tx(q, resAccount, authz.Download, func(tx pgx.Tx) error {
		list, err := loadAccounts(q, tx, nil, asOf, branch)
		if err != nil {
			return err
		}
		kept := list[:0]
		for _, a := range list {
			if accountInListDates(a, from, to) {
				kept = append(kept, a)
			}
		}
		list = kept
		for _, a := range list {
			drB, crB := split(a.net())
			status := "Active"
			if !a.Active {
				status = "Closed"
			}
			_ = cw.Write([]string{tax.SafeCell(a.Code), tax.SafeCell(a.Name), a.GroupName, a.Nature, drB, crB, status})
		}
		q.audit(tx, "finance.accounts_exported", "account", "", map[string]any{"rows": len(list), "asOf": asOf.Format(tax.DateLayout)})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	sendCSV(w, fmt.Sprintf("chart-of-accounts-%s.csv", asOf.Format("20060102")), buf.Bytes())
}

// split writes a signed balance as debit or credit text; the other side is empty.
func split(net int64) (string, string) {
	switch {
	case net > 0:
		return tax.Money(net), ""
	case net < 0:
		return "", tax.Money(-net)
	}
	return "", ""
}

var sourceLabels = map[string]string{
	ledger.SourceManual: "Journal voucher", ledger.SourceSales: "Sales invoice", ledger.SourcePurchase: "Purchase bill",
	ledger.SourceAdjustment: "Stock adjustment", ledger.SourceTransfer: "Stock transfer", ledger.SourceTransferReceipt: "Stock transfer received",
	ledger.SourcePayment: "Payment or receipt", ledger.SourceClosing: "Year-end closing",
	ledger.SourceCreditNote: "Credit note", ledger.SourceDebitNote: "Debit note", ledger.SourceReceipt: "Goods receipt",
	ledger.SourcePayroll: "Payroll run", ledger.SourceProduction: "Production order",
	ledger.SourcePOSSale: "Counter sale", ledger.SourcePOSSession: "Cash session",
	ledger.SourceAllocation: "Expense allocation",
	sourceContra:            "Contra",
	sourceRefund:            "Refund",
}

// sourceLabel names a journal source: the ledger's own, or one a plug-in business module registered.
func sourceLabel(s string) string {
	l, ok := sourceLabelOK(s)
	if !ok && s != "" {
		// Duet D3 (demo): a voucher a business module posted, read by a build that does not carry
		// that module (Common only, or after a remove): still listed, under a plain label.
		return "Business module entry (" + s + ")"
	}
	return l
}

func sourceLabelOK(s string) (string, bool) {
	if l, ok := sourceLabels[s]; ok {
		return l, true
	}
	return ledger.SourceLabel(s)
}

// sourceContra and sourceRefund are not posting sources: they name a manual entry marked CT (a
// contra) or RF (a refund) in labels and in the journal list's type filter, where "manual" then
// means journal vouchers only.
const (
	sourceContra = "contra"
	sourceRefund = "refund"
)

// ---- Account ledger ----

type ledgerRow struct {
	Date      string     `json:"date"`
	EntryID   uuid.UUID  `json:"entryId"`
	Number    *string    `json:"number"`
	Source    string     `json:"source"`
	SourceID  *uuid.UUID `json:"sourceId"`
	Narration string     `json:"narration"`
	Note      string     `json:"note"`
	Party     *ref       `json:"party"`
	Branch    ref        `json:"branch"`
	Debit     string     `json:"debit"`
	Credit    string     `json:"credit"`
	Balance   string     `json:"balance"`
	Reversal  bool       `json:"reversal"`
	Status    string     `json:"status"`
}

type ledgerData struct {
	Account   account     `json:"account"`
	From      string      `json:"from"`
	To        string      `json:"to"`
	Party     *ref        `json:"party"`
	Opening   string      `json:"opening"`
	Debit     string      `json:"debit"`
	Credit    string      `json:"credit"`
	Closing   string      `json:"closing"`
	Rows      []ledgerRow `json:"rows"`
	Truncated bool        `json:"truncated"`
}

const ledgerLimit = 2000

func (h *Handler) readLedger(q *req, tx pgx.Tx, id uuid.UUID, from, to time.Time, branch, party *uuid.UUID) (*ledgerData, error) {
	d := &ledgerData{From: from.Format(tax.DateLayout), To: to.Format(tax.DateLayout), Rows: []ledgerRow{}}
	a := &d.Account
	if err := tx.QueryRow(q.ctx, `SELECT id, code, name, group_code, nature, system_key, is_active, COALESCE(description, '') FROM accounts WHERE id = $1`, id).
		Scan(&a.ID, &a.Code, &a.Name, &a.Group, &a.Nature, &a.SystemKey, &a.Active, &a.Description); err != nil {
		return nil, err
	}
	g, _ := ledger.GroupOf(a.Group)
	a.GroupName = g.Name
	if a.SystemKey != nil {
		a.PartyType = ledger.PartyType(*a.SystemKey)
	}
	if party != nil && a.PartyType != "" {
		var name string
		table := map[string]string{"customer": "customers", "supplier": "suppliers"}[a.PartyType]
		if err := tx.QueryRow(q.ctx, `SELECT name FROM `+table+` WHERE id = $1`, *party).Scan(&name); err == nil {
			d.Party = &ref{ID: *party, Name: name}
		}
	}
	if d.Party == nil {
		party = nil
	}
	const where = `l.account_id = $1 AND e.status <> 'draft' AND e.deleted_at IS NULL
		AND ($2::uuid IS NULL OR l.branch_id = $2) AND ($3::uuid IS NULL OR l.party_id = $3)`
	var opening int64
	if err := tx.QueryRow(q.ctx, `
		SELECT (COALESCE(sum(l.debit - l.credit), 0) * 100)::bigint
		  FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		 WHERE `+where+` AND e.entry_date < $4`, id, branch, party, from).Scan(&opening); err != nil {
		return nil, err
	}
	rows, err := tx.Query(q.ctx, `
		SELECT to_char(e.entry_date, 'YYYY-MM-DD'), e.id, e.entry_no, CASE e.voucher_type WHEN 'CT' THEN 'contra' WHEN 'RF' THEN 'refund' ELSE e.source END, e.source_id, e.narration, COALESCE(l.narration, ''),
		       l.party_id, COALESCE(c.name, s.name, ''), COALESCE(b.id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(b.code, 'CO'), COALESCE(b.name, 'Company common'),
		       (l.debit * 100)::bigint, (l.credit * 100)::bigint, e.reversal_of IS NOT NULL, e.status
		  FROM journal_lines l
		  JOIN journal_entries e ON e.id = l.entry_id
		  LEFT JOIN branches b ON b.id = l.branch_id
		  LEFT JOIN customers c ON l.party_type = 'customer' AND c.id = l.party_id
		  LEFT JOIN suppliers s ON l.party_type = 'supplier' AND s.id = l.party_id
		 WHERE `+where+` AND e.entry_date BETWEEN $4 AND $5
		 ORDER BY e.entry_date, e.posted_at, e.created_at, l.line_no
		 LIMIT `+fmt.Sprint(ledgerLimit+1), id, branch, party, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	balance := opening
	var debits, credits int64
	for rows.Next() {
		var x ledgerRow
		var partyID *uuid.UUID
		var partyName string
		var dr, cr int64
		if err := rows.Scan(&x.Date, &x.EntryID, &x.Number, &x.Source, &x.SourceID, &x.Narration, &x.Note, &partyID, &partyName,
			&x.Branch.ID, &x.Branch.Code, &x.Branch.Name, &dr, &cr, &x.Reversal, &x.Status); err != nil {
			return nil, err
		}
		if len(d.Rows) == ledgerLimit {
			d.Truncated = true
			break
		}
		if partyID != nil {
			x.Party = &ref{ID: *partyID, Name: partyName}
			if x.Note == partyName {
				x.Note = ""
			}
		}
		balance += dr - cr
		debits += dr
		credits += cr
		x.Debit, x.Credit, x.Balance = tax.Money(dr), tax.Money(cr), tax.Money(balance)
		d.Rows = append(d.Rows, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	d.Opening, d.Debit, d.Credit, d.Closing = tax.Money(opening), tax.Money(debits), tax.Money(credits), tax.Money(balance)
	return d, nil
}

// ledgerQuery reads the period, branch and party of a ledger request. The period defaults to the
// financial year so far.
func (h *Handler) ledgerQuery(q *req, r *http.Request) (from, to time.Time, branch, party *uuid.UUID, bad map[string]string, err error) {
	bad = map[string]string{}
	to = dateParam(r, "to", tax.Today(), bad)
	start, err := h.fyStart(q, to)
	if err != nil {
		return
	}
	from = dateParam(r, "from", start, bad)
	if from.After(to) {
		bad["from"] = "The start comes after the end."
	}
	var branchErr error
	branch, branchErr = h.branchFilter(q)
	if branchErr = noteBadBranch(bad, branchErr); branchErr != nil {
		err = branchErr
		return
	}
	if id, e := uuid.Parse(r.URL.Query().Get("party")); e == nil {
		party = &id
	}
	return
}

func (h *Handler) accountLedger(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "accountID")
	if !ok {
		return
	}
	q := begin(r)
	from, to, branch, party, bad, err := h.ledgerQuery(q, r)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var d *ledgerData
	err = h.tx(q, resAccount, authz.Read, func(tx pgx.Tx) (err error) {
		d, err = h.readLedger(q, tx, id, from, to, branch, party)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	branches, err := h.visibleBranches(q, resAccount, authz.Read)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"ledger": d, "branches": branches, "branch": branch, "today": tax.Today().Format(tax.DateLayout),
		"can": map[string]bool{"download": anywhere(q.scope, resAccount, authz.Download), "journal": anywhere(q.scope, resJournal, authz.Read)},
	})
}

func (h *Handler) exportLedger(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "accountID")
	if !ok {
		return
	}
	q := begin(r)
	from, to, branch, party, bad, err := h.ledgerQuery(q, r)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	var d *ledgerData
	err = h.tx(q, resAccount, authz.Download, func(tx pgx.Tx) (err error) {
		if d, err = h.readLedger(q, tx, id, from, to, branch, party); err != nil {
			return err
		}
		details := map[string]any{"account": d.Account.Code + " " + d.Account.Name, "from": d.From, "to": d.To, "rows": len(d.Rows)}
		if d.Party != nil {
			details["party"] = d.Party.Name
		}
		q.audit(tx, "finance.ledger_exported", "account", id.String(), details)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	title := d.Account.Code + " " + d.Account.Name
	if d.Party != nil {
		title += ", " + d.Party.Name
	}
	_ = cw.Write([]string{tax.SafeCell(title), "From " + d.From + " to " + d.To})
	_ = cw.Write([]string{"Date", "Number", "Type", "Narration", "Party", "Branch", "Debit", "Credit", "Balance"})
	_ = cw.Write([]string{d.From, "", "", "Opening balance", "", "", "", "", d.Opening})
	for _, x := range d.Rows {
		num := ""
		if x.Number != nil {
			num = *x.Number
		}
		partyName := ""
		if x.Party != nil {
			partyName = x.Party.Name
		}
		narration := x.Narration
		if x.Note != "" {
			narration += " (" + x.Note + ")"
		}
		_ = cw.Write([]string{x.Date, num, sourceLabel(x.Source), tax.SafeCell(narration), tax.SafeCell(partyName), x.Branch.Name,
			blankZero(x.Debit), blankZero(x.Credit), x.Balance})
	}
	_ = cw.Write([]string{d.To, "", "", "Closing balance", "", "", d.Debit, d.Credit, d.Closing})
	cw.Flush()
	sendCSV(w, fmt.Sprintf("ledger-%s-%s.csv", d.Account.Code, to.Format("20060102")), buf.Bytes())
}

func blankZero(s string) string {
	if s == "0.00" {
		return ""
	}
	return s
}

// lookupParties finds customers or suppliers by name, code or GSTIN, for journal lines on the
// receivables and payables accounts and for the ledger's party filter.
func (h *Handler) lookupParties(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	table := map[string]string{"customer": "customers", "supplier": "suppliers"}[r.URL.Query().Get("type")]
	if table == "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", map[string]string{"type": "Use customer or supplier."})
		return
	}
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	type party struct {
		ID     uuid.UUID `json:"id"`
		Code   string    `json:"code"`
		Name   string    `json:"name"`
		GSTIN  string    `json:"gstin"`
		Active bool      `json:"active"`
	}
	var list []party
	err := h.companyTx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT id, code, name, COALESCE(gstin, ''), is_active FROM `+table+`
			 WHERE $1 = '' OR name ILIKE '%' || $1 || '%' OR code ILIKE $1 || '%' OR gstin ILIKE $1 || '%' OR party_alias_matches(party_id, company_id, $1)
			 ORDER BY is_active DESC, name LIMIT 20`, search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[party])
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
}

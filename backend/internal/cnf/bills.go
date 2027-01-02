package cnf

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// Fee bills: our handling fee to a principal for a period, one approved GST sales invoice through the
// shared invoice series and ledger engine. Receipts are billed at the agreement's receipt fee a tonne
// and lifting certificates (what the principal recognises as gone) at its dispatch fee, each at the
// agreement in force on its own date. Each receipt and certificate is billed once: the bill marks them.
// An entry dated in an earlier, already billed period (entered late) is not lost: the next bill takes
// every unbilled entry up to its last day, and the preview counts the late ones.

type feeLine struct {
	Kind      string    `json:"kind"` // receipt or dispatch
	Agreement uuid.UUID `json:"-"`
	item      uuid.UUID
	ValidFrom string `json:"agreementFrom"`
	Quantity  string `json:"quantity"`
	Entries   int    `json:"entries"`
	Earlier   int    `json:"earlier"` // entries dated before the period, entered late and not yet billed
	Rate      string `json:"rate"`
	Amount    string `json:"amount"`
	qty, rate int64
}

var errPreviewChanged = errors.New("cnf bill: preview changed")

type billReq struct {
	branch, principal uuid.UUID
	from, to          time.Time
}

func readBillReq(get func(string) string) (billReq, fieldErrors) {
	f := fieldErrors{}
	var b billReq
	b.branch = parseID(get("branchId"), f, "branchId", "Choose the branch.")
	b.principal = parseID(get("principalId"), f, "principalId", "Choose the principal.")
	var err error
	if b.from, err = time.Parse("2006-01-02", get("periodFrom")); err != nil {
		f["periodFrom"] = "Give the first day of the period."
	}
	if b.to, err = time.Parse("2006-01-02", get("periodTo")); err != nil {
		f["periodTo"] = "Give the last day of the period."
	} else if b.to.After(today()) {
		f["periodTo"] = "The period cannot end in the future."
	} else if b.to.Before(b.from) {
		f["periodTo"] = "Give a day on or after the first day."
	}
	return b, f
}

const feeEntries = `WITH e AS (
	SELECT 'receipt' AS kind, x.id, x.receipt_date AS day, x.quantity FROM cnf_receipts x
	 WHERE x.branch_id = $1 AND x.principal_id = $2 AND x.cancelled_at IS NULL AND x.bill_id IS NULL AND x.receipt_date <= $4 AND $3::date IS NOT NULL
	   AND ($5::uuid[] IS NULL OR x.id = ANY($5))
	UNION ALL
	SELECT 'dispatch', l.id, l.lc_date, l.quantity FROM cnf_liftings l JOIN cnf_gate_passes gp ON gp.id = l.gate_pass_id JOIN cnf_orders o ON o.id = gp.order_id
	 WHERE l.branch_id = $1 AND o.principal_id = $2 AND l.cancelled_at IS NULL AND l.bill_id IS NULL AND l.lc_date <= $4
	   AND ($6::uuid[] IS NULL OR l.id = ANY($6))
), ea AS (
	SELECT e.*, a.id AS agreement, a.item_id, a.valid_from, CASE e.kind WHEN 'receipt' THEN a.receipt_rate ELSE a.dispatch_rate END AS rate
	  FROM e LEFT JOIN LATERAL (SELECT * FROM cnf_agreements WHERE branch_id = $1 AND principal_id = $2 AND valid_from <= e.day ORDER BY valid_from DESC LIMIT 1) a ON true
)`

// billEntries locks the unbilled, live receipts and lifting certificates a bill would take, so no
// other session can cancel or bill them until this bill commits; entries saved after this point wait
// for the next bill. Both lists are never nil: an empty list selects nothing.
func billEntries(q *req, tx pgx.Tx, b billReq) (receipts, liftings []uuid.UUID, err error) {
	receipts, liftings = []uuid.UUID{}, []uuid.UUID{}
	rows, err := tx.Query(q.ctx, `SELECT x.id FROM cnf_receipts x
		WHERE x.branch_id = $1 AND x.principal_id = $2 AND x.cancelled_at IS NULL AND x.bill_id IS NULL AND x.receipt_date <= $3
		ORDER BY x.id FOR UPDATE`, b.branch, b.principal, b.to)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		receipts = append(receipts, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = tx.Query(q.ctx, `SELECT l.id FROM cnf_liftings l JOIN cnf_gate_passes gp ON gp.id = l.gate_pass_id JOIN cnf_orders o ON o.id = gp.order_id
		WHERE l.branch_id = $1 AND o.principal_id = $2 AND l.cancelled_at IS NULL AND l.bill_id IS NULL AND l.lc_date <= $3
		ORDER BY l.id FOR UPDATE OF l`, b.branch, b.principal, b.to)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, nil, err
		}
		liftings = append(liftings, id)
	}
	return receipts, liftings, rows.Err()
}

// CNF-05, CNF-07, CNF-08: the exact source set a bill would take, each entry with its number, date,
// quantity, agreement, item and fee, and the principal's customer, read in ONE statement. The fee
// lines, the total, the token and (on post) the invoice are all worked out from this one dataset, so
// a change committed between two reads can never give lines from one state and a token from another.
type feeSource struct {
	Kind          string `json:"kind"`
	ID            string `json:"id"`
	No            string `json:"no"`
	Date          string `json:"date"`
	Quantity      string `json:"quantity"`
	Rate          string `json:"rate"`
	Agreement     string `json:"agreement"`
	AgreementFrom string `json:"agreementFrom"`
	Item          string `json:"item"`
	rateP         int64
	qty           int64
	day           time.Time
	agreement     *uuid.UUID
	item          uuid.UUID
	customer      string
	principal     string
}

// AfterFeeRead, when set (tests only), runs right after the fee dataset is read: it is where a
// second read used to be, so a barrier test can commit a change exactly there (CNF-08).
var AfterFeeRead func()

func feeDataset(q *req, tx pgx.Tx, b billReq, receipts, liftings []uuid.UUID) ([]feeSource, error) {
	rows, err := tx.Query(q.ctx, feeEntries+` SELECT ea.kind, ea.id::text, COALESCE(CASE ea.kind WHEN 'receipt' THEN (SELECT receipt_no FROM cnf_receipts WHERE id = ea.id) ELSE (SELECT doc_no FROM cnf_liftings WHERE id = ea.id) END, ''),
		ea.day, trim_scale(ea.quantity)::text, (ea.quantity * 1000)::bigint, COALESCE((ea.rate * 100)::bigint, 0), ea.agreement, COALESCE(ea.item_id, '00000000-0000-0000-0000-000000000000'::uuid),
		COALESCE(to_char(ea.valid_from, 'YYYY-MM-DD'), ''), COALESCE(p.customer_id::text, ''), COALESCE(p.name, '')
		FROM ea LEFT JOIN cnf_principals p ON p.id = $2 ORDER BY ea.kind, ea.id`, b.branch, b.principal, b.from, b.to, receipts, liftings)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []feeSource{}
	for rows.Next() {
		var x feeSource
		if err := rows.Scan(&x.Kind, &x.ID, &x.No, &x.day, &x.Quantity, &x.qty, &x.rateP, &x.agreement, &x.item, &x.AgreementFrom, &x.customer, &x.principal); err != nil {
			return nil, err
		}
		x.Date, x.Rate, x.Item = x.day.Format("2006-01-02"), money(x.rateP), x.item.String()
		if x.agreement != nil {
			x.Agreement = x.agreement.String()
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if AfterFeeRead != nil {
		AfterFeeRead()
	}
	return out, nil
}

// feeLinesOf groups the dataset by fee (kind, agreement, item, agreement date, rate), as the bill
// prices it; an entry no agreement covers refuses the bill.
func feeLinesOf(b billReq, src []feeSource) ([]feeLine, error) {
	var first *time.Time
	for _, x := range src {
		if x.agreement == nil && (first == nil || x.day.Before(*first)) {
			d := x.day
			first = &d
		}
	}
	if first != nil {
		return nil, problem(http.StatusConflict, "no_agreement", "No fee agreement with this principal covers "+dmy(*first)+"; add one in Warehouse masters first.")
	}
	type key struct {
		kind, from      string
		agreement, item uuid.UUID
		rate            int64
	}
	idx := map[key]int{}
	var out []feeLine
	for _, x := range src {
		k := key{x.Kind, x.AgreementFrom, *x.agreement, x.item, x.rateP}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, feeLine{Kind: x.Kind, Agreement: *x.agreement, item: x.item, ValidFrom: x.AgreementFrom, rate: x.rateP})
		}
		out[i].qty += x.qty
		out[i].Entries++
		if x.day.Before(b.from) {
			out[i].Earlier++
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ValidFrom != out[j].ValidFrom {
			return out[i].ValidFrom < out[j].ValidFrom
		}
		return out[i].Kind > out[j].Kind
	})
	for i := range out {
		out[i].Quantity, out[i].Rate = q3(out[i].qty), money(out[i].rate)
		out[i].Amount = money(tax.MulDiv(out[i].qty, out[i].rate, 1, 1000))
	}
	return out, nil
}

// sourceToken fingerprints the period, the principal's customer and every source with its number,
// date, quantity, agreement, item and fee: a renamed LC, a switched agreement or customer, or a
// changed fee all change it (CNF-08).
func sourceToken(b billReq, src []feeSource) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%s|%s\n", b.branch, b.principal, b.from.Format("2006-01-02"), b.to.Format("2006-01-02"))
	for _, x := range src {
		fmt.Fprintf(h, "%s|%s|%s|%s|%s|%d|%s|%s|%s|%s\n", x.Kind, x.ID, x.No, x.Date, x.Quantity, x.rateP, x.Agreement, x.AgreementFrom, x.Item, x.customer)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// previewOf answers what the preview screen shows: the fee lines, the total before GST, the token,
// whether anything can be invoiced, the no-charge entries a bill would link (CNF-07) and every
// source, so a changed preview can be explained entry by entry (CNF-09).
func previewOf(lines []feeLine, src []feeSource, token string) map[string]any {
	if lines == nil {
		lines = []feeLine{}
	}
	var total int64
	postable := false
	for _, l := range lines {
		total += tax.MulDiv(l.qty, l.rate, 1, 1000)
		postable = postable || l.rate > 0
	}
	zero := []feeSource{}
	for _, x := range src {
		if x.rateP == 0 {
			zero = append(zero, x)
		}
	}
	return map[string]any{"lines": lines, "taxable": money(total), "token": token, "postable": postable, "zeroSources": zero, "sources": src}
}

func (h *Handler) previewBill(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	b, f := readBillReq(func(k string) string { return qs.Get(k) })
	q := begin(r)
	if len(f) == 0 && !q.branchAllowed(ResBill, authz.View, b.branch) {
		f["branchId"] = "Choose a branch where you may see fee bills."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var lines []feeLine
	var src []feeSource
	err := h.tx(q, ResBill, authz.View, func(tx pgx.Tx) error {
		var err error
		if src, err = feeDataset(q, tx, b, nil, nil); err != nil {
			return err
		}
		lines, err = feeLinesOf(b, src)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, previewOf(lines, src, sourceToken(b, src)))
}

func (h *Handler) createBill(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, PrincipalID, PeriodFrom, PeriodTo, PreviewToken, RequestKey string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	m := map[string]string{"branchId": in.BranchID, "principalId": in.PrincipalID, "periodFrom": in.PeriodFrom, "periodTo": in.PeriodTo}
	b, f := readBillReq(func(k string) string { return m[k] })
	q := begin(r)
	if len(f) == 0 && !q.branchAllowed(ResBill, authz.Approve, b.branch) {
		f["branchId"] = "Choose a branch where you may approve fee bills."
	}
	if len(f) == 0 && in.PreviewToken == "" {
		f["previewToken"] = "Open the preview of this bill and post from it."
	}
	// CNF-10: the request's own identity. Sent again after an unanswered Post, it returns the bill that
	// request made, or posts once; the status lookup finds it by the same key.
	var reqKey *uuid.UUID
	if s := strings.TrimSpace(in.RequestKey); s != "" {
		if k, err := uuid.Parse(s); err != nil {
			f["requestKey"] = "The request identity is not valid."
		} else {
			reqKey = &k
		}
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var out struct {
		ID        uuid.UUID `json:"id"`
		InvoiceID uuid.UUID `json:"invoiceId"`
		InvoiceNo string    `json:"invoiceNo"`
		Total     string    `json:"total"`
		// CNF-13: the invoice's status as it stands now (posted, or cancelled after it was posted).
		Status string `json:"invoiceStatus"`
	}
	var stale map[string]any
	replay := false
	err := h.tx(q, ResBill, authz.Approve, func(tx pgx.Tx) error {
		// One bill at a time per branch and principal, so two clicks cannot bill the same entries.
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('cnf-bill:' || $1::text || ':' || $2::text, 0))`, b.branch, b.principal); err != nil {
			return err
		}
		if reqKey != nil {
			found, err := billByRequest(q, tx, *reqKey, b)
			if err != nil {
				return err
			}
			if found != nil {
				// CNF-13: the same request is the same preview; another preview under this key is a conflict.
				if found.hash != "" && found.hash != payloadHash(b, in.PreviewToken) {
					return problem(http.StatusConflict, "request_conflict", "This request already posted a bill from another preview. Reload the preview; nothing more was posted.")
				}
				out.ID, out.InvoiceID, out.InvoiceNo, out.Total, out.Status = found.ID, found.InvoiceID, found.InvoiceNo, found.Total, found.Status
				replay = true
				return nil
			}
		}
		var pname string
		if err := tx.QueryRow(q.ctx, `SELECT name FROM cnf_principals WHERE id = $1 FOR SHARE`, b.principal).Scan(&pname); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldErrors{"principalId": "Choose the principal."}
			}
			return err
		}
		receipts, liftings, err := billEntries(q, tx, b)
		if err != nil {
			return err
		}
		// The agreements priced are held too, so no fee changes between the check and the invoice.
		if _, err := tx.Exec(q.ctx, `SELECT 1 FROM cnf_agreements WHERE branch_id = $1 AND principal_id = $2 FOR SHARE`, b.branch, b.principal); err != nil {
			return err
		}
		// CNF-05, CNF-08: under the locks, one dataset gives the check and the invoice; the bill is
		// exactly what was reviewed, or nothing is posted.
		src, err := feeDataset(q, tx, b, receipts, liftings)
		if err != nil {
			return err
		}
		lines, err := feeLinesOf(b, src)
		if err != nil {
			return err
		}
		if token := sourceToken(b, src); token != in.PreviewToken {
			stale = previewOf(lines, src, token)
			return errPreviewChanged
		}
		var customer uuid.UUID
		if len(src) > 0 {
			if customer, err = uuid.Parse(src[0].customer); err != nil {
				return fieldErrors{"principalId": "This principal has no customer to invoice."}
			}
		}
		var billable []feeLine
		var rq, dq int64
		for _, l := range lines {
			if l.Kind == "receipt" {
				rq += l.qty
			} else {
				dq += l.qty
			}
			if l.rate > 0 {
				billable = append(billable, l)
			}
		}
		if len(billable) == 0 {
			return problem(http.StatusConflict, "nothing_to_bill", "Nothing of "+pname+" is left to bill from "+dmy(b.from)+" to "+dmy(b.to)+".")
		}
		out.ID = uuid.Must(uuid.NewV7())
		inv, no, total, err := postFee(q, tx, out.ID, b, customer, billable)
		if err != nil {
			return postErr(err)
		}
		out.InvoiceID, out.InvoiceNo, out.Total = inv, no, total
		var taxable int64
		for _, l := range billable {
			taxable += tax.MulDiv(l.qty, l.rate, 1, 1000)
		}
		out.Status = "posted"
		if _, err := tx.Exec(q.ctx, `INSERT INTO cnf_bills (id, company_id, branch_id, principal_id, period_from, period_to, receipt_mt, dispatch_mt, amount, invoice_id, created_by, request_key, preview_token, payload_hash)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, $10, $11, $12, $13, $14)`,
			out.ID, q.company, b.branch, b.principal, b.from, b.to, q3(rq), q3(dq), money(taxable), inv, q.p.UserID, reqKey, in.PreviewToken, payloadHash(b, in.PreviewToken)); err != nil {
			return err
		}
		// Exactly the entries priced on the invoice (zero-fee ones included, as before) are linked; they
		// are locked, so every one must still be live and unbilled.
		tag, err := tx.Exec(q.ctx, `UPDATE cnf_receipts SET bill_id = $2 WHERE id = ANY($1) AND cancelled_at IS NULL AND bill_id IS NULL`, receipts, out.ID)
		if err != nil {
			return err
		}
		if int(tag.RowsAffected()) != len(receipts) {
			return fmt.Errorf("cnf bill: linked %d of %d receipts", tag.RowsAffected(), len(receipts))
		}
		if tag, err = tx.Exec(q.ctx, `UPDATE cnf_liftings SET bill_id = $2 WHERE id = ANY($1) AND cancelled_at IS NULL AND bill_id IS NULL`, liftings, out.ID); err != nil {
			return err
		}
		if int(tag.RowsAffected()) != len(liftings) {
			return fmt.Errorf("cnf bill: linked %d of %d lifting certificates", tag.RowsAffected(), len(liftings))
		}
		q.audit(tx, "bill_created", "cnf_bill", out.ID.String(), map[string]any{"invoice": no, "total": total, "from": in.PeriodFrom, "to": in.PeriodTo})
		return nil
	})
	if errors.Is(err, errPreviewChanged) {
		// Nothing was posted or linked; the answer carries the preview as it stands now.
		httpx.FailDetails(w, http.StatusConflict, "preview_changed",
			"The bill changed since you reviewed it (an entry was added, cancelled or billed, or a fee changed). Check the new preview and post again; nothing was posted.", stale)
		return
	}
	if err != nil {
		reply(w, r, err)
		return
	}
	if replay {
		httpx.JSON(w, http.StatusOK, out)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

type billFound struct {
	ID        uuid.UUID `json:"id"`
	InvoiceID uuid.UUID `json:"invoiceId"`
	InvoiceNo string    `json:"invoiceNo"`
	Total     string    `json:"total"`
	Status    string    `json:"invoiceStatus"`
	hash      string
}

// payloadHash is the fingerprint of a Post request (CNF-13): what it bills and the preview it was made from.
func payloadHash(b billReq, token string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%s|%s", b.branch, b.principal, b.from.Format("2006-01-02"), b.to.Format("2006-01-02"), token)))
	return fmt.Sprintf("%x", sum)
}

// billByRequest finds the bill a request posted, for this branch, principal and dates only.
func billByRequest(q *req, tx pgx.Tx, key uuid.UUID, b billReq) (*billFound, error) {
	var f billFound
	var branch, principal uuid.UUID
	var from, to time.Time
	err := tx.QueryRow(q.ctx, `SELECT x.id, x.invoice_id, COALESCE(s.invoice_no, ''), s.total::text, s.status, x.branch_id, x.principal_id, x.period_from, x.period_to, COALESCE(x.payload_hash, '')
		FROM cnf_bills x JOIN sales_invoices s ON s.id = x.invoice_id WHERE x.company_id = $1 AND x.request_key = $2`, q.company, key).
		Scan(&f.ID, &f.InvoiceID, &f.InvoiceNo, &f.Total, &f.Status, &branch, &principal, &from, &to, &f.hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if branch != b.branch || principal != b.principal || !from.Equal(b.from) || !to.Equal(b.to) {
		return nil, problem(http.StatusConflict, "request_other_bill", "That request posted a bill for another branch, principal or dates.")
	}
	return &f, nil
}

// billStatus (CNF-10) settles an unanswered Post: it waits for any post of this branch and principal
// still running (the same lock the post takes), then answers whether that request posted a bill, with
// its invoice. "not_posted" is final for the request: the same key sent again posts once.
func (h *Handler) billStatus(w http.ResponseWriter, r *http.Request) {
	key, err := uuid.Parse(chi.URLParam(r, "requestKey"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	b, f := readBillReq(r.URL.Query().Get)
	q := begin(r)
	if len(f) == 0 && !q.branchAllowed(ResBill, authz.View, b.branch) {
		f["branchId"] = "Choose a branch where you may see fee bills."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var out struct {
		Status string     `json:"status"`
		Bill   *billFound `json:"bill,omitempty"`
	}
	err = h.tx(q, ResBill, authz.View, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('cnf-bill:' || $1::text || ':' || $2::text, 0))`, b.branch, b.principal); err != nil {
			return err
		}
		found, err := billByRequest(q, tx, key, b)
		if err != nil {
			return err
		}
		// CNF-13: the invoice's actual status: posted, or posted by that request and cancelled since.
		out.Status, out.Bill = "not_posted", found
		if found != nil {
			out.Status = "posted"
			if found.Status != "posted" {
				out.Status = found.Status
			}
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) listBills(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, ResBill, `SELECT x.id, x.branch_id AS "branchId", p.name AS principal, to_char(x.period_from, 'YYYY-MM-DD') AS "periodFrom", to_char(x.period_to, 'YYYY-MM-DD') AS "periodTo",
		x.receipt_mt::text AS "receiptMt", x.dispatch_mt::text AS "dispatchMt", x.amount::text AS taxable, s.invoice_no AS "invoiceNo", s.total::text AS total, s.status AS "invoiceStatus"
		FROM cnf_bills x JOIN cnf_principals p ON p.id = x.principal_id JOIN sales_invoices s ON s.id = x.invoice_id
		WHERE true /*where*/ ORDER BY x.period_to DESC, x.created_at DESC LIMIT 500`,
		map[string]string{"branch": "x.branch_id", "principal": "x.principal_id", "date": "x.period_to"}, nil)
}

// postFee makes and posts the fee invoice, the way every plug-in bill is made: the branch's sales
// series, the customer's snapshot, GST from the service item, then the stock and ledger engines.
func postFee(q *req, tx pgx.Tx, bill uuid.UUID, b billReq, customer uuid.UUID, fee []feeLine) (uuid.UUID, string, string, error) {
	key := uuid.NewSHA1(uuid.NameSpaceOID, []byte("spjerp.cnf.bill:"+bill.String()))
	day := today()
	var code, name, st, gstin, companyGSTIN string
	var startMonth int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, b.name, COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), c.fiscal_year_start
		FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, b.branch).Scan(&code, &name, &st, &gstin, &companyGSTIN, &startMonth); err != nil {
		return uuid.Nil, "", "", err
	}
	state := tax.BranchTaxState(st, gstin, companyGSTIN)
	if state == "" {
		return uuid.Nil, "", "", problem(http.StatusConflict, "branch_state_missing", "Set the state of "+name+" in Administration › Branches first; its invoices need it.")
	}
	typ, err := opscope.ResolveType(q.ctx, tx, q.perms, ResBill, authz.Approve, b.branch, name, nil, nil, false)
	if err != nil {
		return uuid.Nil, "", "", err
	}
	if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
		return uuid.Nil, "", "", err
	}
	fy := tax.FiscalYear(day, startMonth)
	var c struct {
		code, name, gstin, stateCode, email, phone string
		address                                    json.RawMessage
		active                                     bool
		creditDays                                 int
	}
	if err := tx.QueryRow(q.ctx, `SELECT code, name, COALESCE(gstin, ''), state_code, COALESCE(email, ''), COALESCE(phone, ''),
		COALESCE(address, '{}'), is_active, credit_days FROM customers WHERE id = $1`, customer).
		Scan(&c.code, &c.name, &c.gstin, &c.stateCode, &c.email, &c.phone, &c.address, &c.active, &c.creditDays); err != nil {
		return uuid.Nil, "", "", err
	}
	if !c.active {
		return uuid.Nil, "", "", problem(http.StatusConflict, "party_inactive", c.name+" is marked inactive; the fee cannot be billed to it.")
	}
	snapshot, _ := json.Marshal(map[string]any{"id": customer, "code": c.code, "name": c.name, "gstin": c.gstin,
		"stateCode": c.stateCode, "state": tax.StateName(c.stateCode), "address": c.address, "email": c.email, "phone": c.phone})
	pos := c.stateCode // a service is supplied where the client is
	if pos == "" {
		pos = state
	}
	supply := "intra"
	if pos != state {
		supply = "inter"
	}
	period := dmy(b.from) + " to " + dmy(b.to)
	type line struct {
		item            uuid.UUID
		desc, hsn, unit string
		qty, rate, gst  int64
		l               tax.Line
	}
	var lines []line
	var items []uuid.UUID
	var tl []tax.Line
	for _, f := range fee {
		var x line
		if err := tx.QueryRow(q.ctx, `SELECT id, COALESCE(hsn_code, ''), unit, (gst_rate * 100)::bigint FROM items WHERE id = $1`, f.item).Scan(&x.item, &x.hsn, &x.unit, &x.gst); err != nil {
			return uuid.Nil, "", "", err
		}
		what := "Receipt handling"
		if f.Kind == "dispatch" {
			what = "Dispatch handling (lifting certificates)"
		}
		x.desc = fmt.Sprintf("%s, %d entries, %s", what, f.Entries, period)
		if f.Earlier > 0 {
			x.desc += fmt.Sprintf(" (%d dated earlier, not billed before)", f.Earlier)
		}
		if x.hsn == "" {
			return uuid.Nil, "", "", problem(http.StatusConflict, "sac_missing", "Give the fee's service item its SAC code first.")
		}
		x.qty, x.rate = f.qty, f.rate
		x.l = tax.ComputeLineOn(day, x.qty, x.rate, 0, x.gst, supply == "intra")
		tl = append(tl, x.l)
		items = append(items, x.item)
		lines = append(lines, x)
	}
	var hold *string
	if err := tx.QueryRow(q.ctx, `SELECT billing_hold($1, $2, $3)`, q.company, b.branch, items).Scan(&hold); err != nil {
		return uuid.Nil, "", "", err
	}
	if hold != nil {
		return uuid.Nil, "", "", problem(http.StatusConflict, "billing_held", *hold)
	}
	t := tax.ComputeTotals(tl)
	id := uuid.Must(uuid.NewV7())
	due := day.AddDate(0, 0, c.creditDays)
	notes := "Warehouse (C&F) handling fee for " + period + "."
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
		       place_of_supply, supply_type, reference, notes, subtotal, cgst, sgst, igst, round_off, total, idempotency_key, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13::numeric, $14::numeric, $15::numeric, $16::numeric,
		        $17::numeric, $18::numeric, $19, $20)`,
		id, q.company, b.branch, typ, day, due, customer, snapshot, pos, supply, "C&F fee "+period, notes,
		tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff), tax.Money(t.Total), key, q.p.UserID); err != nil {
		return uuid.Nil, "", "", err
	}
	for n, x := range lines {
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate,
			                                 discount_pct, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9::numeric, 0, $10::numeric, $11::numeric, $12::numeric, $13::numeric, $14::numeric, $15::numeric)`,
			id, n+1, q.company, x.item, x.desc, x.hsn, q3(x.qty), x.unit, tax.Money(x.rate),
			tax.Money(x.l.Taxable), tax.FormatFixed(x.gst, tax.ScalePct), tax.Money(x.l.CGST), tax.Money(x.l.SGST), tax.Money(x.l.IGST), tax.Money(x.l.Total)); err != nil {
			return uuid.Nil, "", "", err
		}
	}
	need, err := stock.InvoiceNeed(q.ctx, tx, id)
	if err != nil {
		return uuid.Nil, "", "", err
	}
	if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{Company: q.company, Branch: b.branch, BranchName: name, TypeID: &typ, On: day}, need); err != nil {
		return uuid.Nil, "", "", err
	}
	if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		q.company, b.branch, ledger.SourceSales, fy); err != nil {
		return uuid.Nil, "", "", err
	}
	var n int
	if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1 WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
		q.company, b.branch, ledger.SourceSales, fy).Scan(&n); err != nil {
		return uuid.Nil, "", "", err
	}
	number, err := codes.IssueNumber(code, "SI", fy, n, day, fmt.Sprintf("%s/%s/%04d", code, fy, n))
	if err != nil {
		return uuid.Nil, "", "", problem(http.StatusConflict, "number_refused", err.Error())
	}
	if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`, id, number, q.p.UserID); err != nil {
		return uuid.Nil, "", "", err
	}
	if err := stock.SalesInvoice(q.ctx, tx, id, q.p.UserID, false); err != nil {
		return uuid.Nil, "", "", err
	}
	if err := stock.PlaceInvoiceMoves(q.ctx, tx, id); err != nil {
		return uuid.Nil, "", "", err
	}
	if err := ledger.SalesInvoice(q.ctx, tx, id, q.p.UserID); err != nil {
		return uuid.Nil, "", "", err
	}
	q.audit(tx, "invoice_posted", "sales_invoice", id.String(), map[string]any{"number": number, "total": tax.Money(t.Total), "customer": c.name})
	return id, number, tax.Money(t.Total), nil
}

// postErr turns a refusal from the shared engines into the module's answer.
func postErr(err error) error {
	var short *stock.ShortError
	var oe *opscope.Error
	var locked *ledger.LockedError
	var year *ledger.YearError
	var closed *ledger.ClosedError
	switch {
	case errors.As(err, &short):
		return problem(http.StatusConflict, "short_stock", short.Msg)
	case errors.As(err, &oe):
		return problem(oe.Status, oe.Code, oe.Message)
	case errors.As(err, &locked):
		return problem(http.StatusConflict, "books_locked", locked.Error())
	case errors.As(err, &year):
		return problem(http.StatusConflict, "year_closed", year.Msg)
	case errors.As(err, &closed):
		return problem(http.StatusConflict, "ledger_closed", closed.Msg)
	}
	return err
}

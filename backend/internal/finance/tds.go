package finance

import (
	"bytes"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Tax deducted at source on payments to suppliers. From 1 April 2026 the Income-tax Act, 2025 puts
// every deduction from a resident in section 393(1); the old section numbers are kept as codes
// here because suppliers, CAs and the challans still use them. The rate is a suggestion that the
// user can change: whether the 1% or 2% contractor rate applies, a lower-deduction certificate, or
// 20% where the supplier gave no PAN are theirs to judge. A payment's amount is what it settles
// with the supplier; the TDS part is kept back and owed to the government (Cr TDS payable), and only
// the rest leaves the bank.

type tdsSection struct {
	Code      string `json:"code"`
	Label     string `json:"label"`
	Reference string `json:"reference"` // where it is in section 393(1) of the 2025 Act
	Rate      string `json:"rate"`      // the usual rate, percent
	Threshold string `json:"threshold"`
}

var tdsSections = []tdsSection{
	{"194C", "Contractors (194C)", "393(1) table item 6(i)", "2.00", "₹30,000 a payment or ₹1,00,000 a year; 1% for an individual or HUF"},
	{"194J_tech", "Technical services (194J)", "393(1) table item 6(iii)(a)", "2.00", "₹50,000 a year"},
	{"194J_prof", "Professional fees (194J)", "393(1) table item 6(iii)(b)", "10.00", "₹50,000 a year"},
	{"194H", "Commission or brokerage (194H)", "393(1) table item 1(ii)", "2.00", "₹20,000 a year"},
	{"194I_plant", "Rent of plant or machinery (194I)", "393(1) table item 2(ii)(a)", "2.00", "₹50,000 a month"},
	{"194I_land", "Rent of land, building or furniture (194I)", "393(1) table item 2(ii)(b)", "10.00", "₹50,000 a month"},
	{"194Q", "Purchase of goods (194Q)", "393(1) table item 8(ii)", "0.10", "₹50,00,000 a year from one seller"},
}

func tdsSectionByCode(code string) (tdsSection, bool) {
	for _, s := range tdsSections {
		if s.Code == code {
			return s, true
		}
	}
	return tdsSection{}, false
}

// tdsOn works out the tax on a base at a rate given in hundredths of a percent, rounded to the
// rupee as the Act asks.
func tdsOn(base, rate int64) int64 {
	v := new(big.Int).Mul(big.NewInt(base), big.NewInt(rate))
	v.Quo(v, big.NewInt(10000)) // paise
	p := v.Int64()
	return (p + 50) / 100 * 100
}

// parseTDS checks a payment's TDS fields. A blank TDS amount is worked out from the base and rate.
func (p *parsedPayment) parseTDS(in *paymentInput, f map[string]string) {
	p.tdsSection = strings.TrimSpace(in.TDSSection)
	if p.tdsSection == "" {
		return
	}
	if p.kind != "payment" && p.kind != "receipt" {
		f["tdsSection"] = "Tax is deducted only on a payment or a receipt."
		return
	}
	if _, ok := tdsSectionByCode(p.tdsSection); !ok {
		f["tdsSection"] = "Choose the kind of payment the tax is deducted on."
		return
	}
	rate, err := tax.ParseFixed(strings.TrimSpace(string(in.TDSRate)), 2)
	switch {
	case err != nil || strings.TrimSpace(string(in.TDSRate)) == "":
		f["tdsRate"] = "Enter the rate in percent, like 2 or 0.1."
	case rate <= 0 || rate > 3000:
		f["tdsRate"] = "Use a rate above 0 and up to 30%."
	}
	base, err := parseAmount(in.TDSBase)
	switch {
	case err != nil:
		f["tdsBase"] = "Enter an amount in rupees, with up to two decimals."
	case base <= 0:
		f["tdsBase"] = "Enter the amount the tax is worked out on, usually the bills' value before GST."
	case base > 1_000_000_000_000_00:
		f["tdsBase"] = "That amount is too large."
	}
	amt, err := parseAmount(in.TDSAmount)
	switch {
	case err != nil:
		f["tdsAmount"] = "Enter an amount in rupees, with up to two decimals."
	case amt < 0:
		f["tdsAmount"] = "Use a positive amount."
	}
	if len(f) > 0 {
		return
	}
	if amt == 0 {
		amt = tdsOn(base, rate)
	}
	switch {
	case amt <= 0:
		f["tdsAmount"] = "The tax works out to nothing. Remove the deduction or check the base and rate."
	case amt > base:
		f["tdsAmount"] = "The tax cannot be more than the amount it is worked out on."
	case p.amount > 0 && amt >= p.amount:
		f["tdsAmount"] = fmt.Sprintf("The tax must be less than the %s settled, since the rest is paid to the supplier.", tax.Rupees(p.amount))
	}
	p.tdsRate, p.tdsBase, p.tdsAmount = rate, base, amt
}

type tdsRow struct {
	PaymentID string `json:"paymentId"`
	Number    string `json:"number"`
	Date      string `json:"date"`
	Branch    string `json:"branch"`
	Supplier  string `json:"supplier"`
	PAN       string `json:"pan"`
	Section   string `json:"section"`
	Label     string `json:"label"`
	Base      string `json:"base"`
	Rate      string `json:"rate"`
	TDS       string `json:"tds"`
	Paid      string `json:"paid"` // what left the bank
	tds       int64
	base      int64
}

type tdsTotal struct {
	Section  string `json:"section"`
	Label    string `json:"label"`
	Payments int    `json:"payments"`
	Base     string `json:"base"`
	TDS      string `json:"tds"`
	NoPAN    int    `json:"noPan"`
}

// tdsRegister lists approved payments with tax deducted between two dates, with totals by section:
// what the challans and the quarterly return (Form 26Q, or its successor) are made from.
func (h *Handler) tdsRegister(q *req, r *http.Request) (map[string]any, error) {
	from, to, bad := tdsPeriod(r)
	if len(bad) > 0 {
		return nil, invalid(bad)
	}
	all, ids := q.perms.Branches(resPayment, authz.Read)
	var rows []tdsRow
	err := h.companyTx(q, func(tx pgx.Tx) error {
		res, err := tx.Query(q.ctx, `
			SELECT p.id::text, COALESCE(p.payment_no, ''), to_char(p.payment_date, 'YYYY-MM-DD'), b.code, p.party_name,
			       CASE WHEN p.party_snapshot IS NULL THEN COALESCE(p.party_pan, s.pan, '') ELSE COALESCE(p.party_pan, '') END, p.tds_section, p.tds_base::text, p.tds_rate::text, p.tds_amount::text,
			       (p.amount - p.tds_amount)::text, (p.tds_amount * 100)::bigint, (p.tds_base * 100)::bigint
			  FROM payments p JOIN branches b ON b.id = p.branch_id LEFT JOIN suppliers s ON p.party_type = 'supplier' AND s.id = p.party_id
			 WHERE p.status = 'posted' AND p.deleted_at IS NULL AND p.tds_amount > 0
			   AND p.payment_date BETWEEN $1 AND $2 AND ($3 OR p.branch_id = ANY($4))
			   AND ($5 = '' OR p.tds_section = $5)
			 ORDER BY p.payment_date, p.payment_no`, from, to, all, ids, r.URL.Query().Get("section"))
		if err != nil {
			return err
		}
		rows, err = pgx.CollectRows(res, func(row pgx.CollectableRow) (tdsRow, error) {
			var t tdsRow
			err := row.Scan(&t.PaymentID, &t.Number, &t.Date, &t.Branch, &t.Supplier, &t.PAN, &t.Section, &t.Base, &t.Rate, &t.TDS, &t.Paid, &t.tds, &t.base)
			return t, err
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	totals := map[string]*tdsTotal{}
	var sum int64
	sums := map[string][2]int64{}
	for i := range rows {
		s, _ := tdsSectionByCode(rows[i].Section)
		rows[i].Label = s.Label
		t := totals[s.Code]
		if t == nil {
			t = &tdsTotal{Section: s.Code, Label: s.Label}
			totals[s.Code] = t
		}
		t.Payments++
		if rows[i].PAN == "" {
			t.NoPAN++
		}
		v := sums[s.Code]
		v[0] += rows[i].base
		v[1] += rows[i].tds
		sums[s.Code] = v
		sum += rows[i].tds
	}
	out := []tdsTotal{}
	for _, s := range tdsSections {
		if t := totals[s.Code]; t != nil {
			t.Base, t.TDS = tax.Money(sums[s.Code][0]), tax.Money(sums[s.Code][1])
			out = append(out, *t)
		}
	}
	if rows == nil {
		rows = []tdsRow{}
	}
	return map[string]any{"from": from.Format(tax.DateLayout), "to": to.Format(tax.DateLayout), "rows": rows, "totals": out,
		"total": tax.Money(sum), "sections": tdsSections, "allBranches": all,
		"can": map[string]bool{"download": anywhere(q.scope, resPayment, authz.Download)}}, nil
}

// tdsPeriod reads from and to, by default the current quarter, the period a TDS return covers.
func tdsPeriod(r *http.Request) (time.Time, time.Time, map[string]string) {
	today := tax.Today()
	qStart := time.Date(today.Year(), time.Month((int(today.Month())-1)/3*3+1), 1, 0, 0, 0, 0, time.UTC)
	from, to := qStart, qStart.AddDate(0, 3, -1)
	bad := map[string]string{}
	if s := r.URL.Query().Get("from"); s != "" {
		if d, err := time.Parse(tax.DateLayout, s); err == nil {
			from = d
		} else {
			bad["from"] = "Use a date like 2026-04-01."
		}
	}
	if s := r.URL.Query().Get("to"); s != "" {
		if d, err := time.Parse(tax.DateLayout, s); err == nil {
			to = d
		} else {
			bad["to"] = "Use a date like 2026-06-30."
		}
	}
	if len(bad) == 0 && to.Before(from) {
		bad["to"] = "The end comes before the start."
	}
	if len(bad) == 0 && to.Sub(from) > 366*24*time.Hour {
		bad["to"] = "Choose at most a year."
	}
	return from, to, bad
}

// refuseBillWithholdingAgain stops a payment deducting tax that the bill already withheld.
func refuseBillWithholdingAgain(q *req, tx pgx.Tx, payment uuid.UUID) error {
	var n int
	if err := tx.QueryRow(q.ctx, `
		SELECT count(*) FROM payment_allocations a
		  JOIN purchase_bills b ON b.id = a.doc_id
		 WHERE a.payment_id = $1 AND a.doc_type = 'purchase.bill' AND b.tds_amount > 0`, payment).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return conflict("tds_already_withheld", "Tax was already withheld when this bill was credited. Do not deduct it again on the payment.")
	}
	return nil
}

func (h *Handler) getTDS(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	out, err := h.tdsRegister(q, r)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) exportTDS(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	out, err := h.tdsRegister(q, r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	body := [][]string{{"Payment", "Date", "Branch", "Supplier", "PAN", "Section", "Amount the tax is on", "Rate %", "TDS", "Paid to supplier"}}
	for _, t := range out["rows"].([]tdsRow) {
		body = append(body, []string{t.Number, t.Date, t.Branch, t.Supplier, t.PAN, t.Label, t.Base, t.Rate, t.TDS, t.Paid})
	}
	body = append(body, []string{})
	for _, t := range out["totals"].([]tdsTotal) {
		body = append(body, []string{"Total " + t.Label, "", "", fmt.Sprintf("%d payments", t.Payments), "", "", t.Base, "", t.TDS, ""})
	}
	_ = cw.WriteAll(body)
	err = h.tx(q, resPayment, authz.Download, func(tx pgx.Tx) error {
		q.audit(tx, "finance.tds_exported", "report", "", map[string]any{"from": out["from"], "to": out["to"]})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	sendCSV(w, fmt.Sprintf("tds-%s-to-%s.csv", out["from"], out["to"]), buf.Bytes())
}

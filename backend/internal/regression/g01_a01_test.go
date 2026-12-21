package regression

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// TestG01_A01_POSRefundKeepsTheSaleTotal covers a ₹25 sale returned one unit at a time.
// Each partial return used to round on its own, so nine refunds of ₹3 paid ₹27 and the last
// unit asked for minus ₹2.
func TestG01_A01_POSRefundKeepsTheSaleTotal(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJR")
	branch := br("SPJR", "AND")
	item := mkItem(t, a, "SPJR", unique("G1"), "8516", "NOS", "2.50", "1.00", "18")
	sup := mkSupplier(t, a, "SPJR", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJR", branch, sup, line{item, "8516", "NOS", "20", "1.00", "18"}))
	ses := a.call("POST", pre+"/pos/sessions", map[string]any{"branchId": branch, "openingCash": "500"}, http.StatusCreated).P("id").S()

	saleID := a.call("POST", pre+"/pos/sales", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses,
		"lines": []map[string]string{{"itemId": item, "qty": "10", "price": "2.50"}},
		"cash":  "25.00", "tendered": "25.00",
	}, http.StatusCreated).P("id").S()
	sale := a.get(pre + "/pos/sales/" + saleID)
	if sale.P("sale.total").S() != "25.00" && sale.P("total").S() != "25.00" {
		t.Fatalf("sale total %s, want 25.00: %s", sale.P("sale.total").S(), clip([]byte(sale.S())))
	}

	// The second one-unit return is ₹2, not another ₹3.
	first := a.call("POST", pre+"/pos/sales/"+saleID+"/returns", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "One unit back",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": "1"}}, "cash": "3.00",
	}, http.StatusCreated)
	if first.P("total").S() != "3.00" {
		t.Fatalf("first return %s, want 3.00", first.P("total").S())
	}
	if st, code := a.status("POST", pre+"/pos/sales/"+saleID+"/returns", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Second unit",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": "1"}}, "cash": "3.00",
	}); st != http.StatusUnprocessableEntity {
		t.Errorf("second return at ₹3: %d %s, want 422", st, code)
	}

	want := []string{"2.00", "3.00", "2.00", "3.00", "2.00", "3.00", "2.00", "3.00", "2.00"}
	for i, cash := range want {
		got := a.call("POST", pre+"/pos/sales/"+saleID+"/returns", map[string]any{
			"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Next unit back",
			"lines": []map[string]any{{"saleLineNo": 1, "qty": "1"}}, "cash": cash,
		}, http.StatusCreated)
		if got.P("total").S() != cash {
			t.Errorf("return %d total %s, want %s", i+2, got.P("total").S(), cash)
		}
	}

	p := dbPool(t)
	var refunded string
	var returns int
	if err := p.QueryRow(context.Background(), `SELECT count(*), COALESCE(sum(total), 0)::text FROM pos_returns WHERE sale_id = $1 AND status = 'posted'`, saleID).Scan(&returns, &refunded); err != nil {
		t.Fatal(err)
	}
	if returns != 10 || refunded != "25.00" {
		t.Errorf("posted returns %d summing %s, want 10 and 25.00", returns, refunded)
	}
	var left string
	if err := p.QueryRow(context.Background(), `SELECT (l.quantity - COALESCE(sum(rl.quantity), 0))::text
		FROM pos_sale_lines l
		LEFT JOIN pos_return_lines rl ON rl.sale_line_no = l.line_no
		LEFT JOIN pos_returns r ON r.id = rl.return_id AND r.status = 'posted'
		WHERE l.sale_id = $1
		GROUP BY l.quantity`, saleID).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != "0.000" && left != "0" {
		t.Errorf("quantity still out %s, want 0", left)
	}
	eqMoney(t, "stock after the whole sale came back", stockOf(t, a, "SPJR", item).P("total").F(), 20)

	var cashIn, cashOut string
	if err := p.QueryRow(context.Background(), `SELECT COALESCE(sum(l.debit), 0)::text, COALESCE(sum(l.credit), 0)::text
		FROM journal_entries e
		JOIN journal_lines l ON l.entry_id = e.id
		JOIN accounts a ON a.id = l.account_id
		WHERE a.code = '1100' AND e.status = 'posted'
		  AND (e.source_id = $1 OR e.source_id IN (SELECT id FROM pos_returns WHERE sale_id = $1))`, saleID).Scan(&cashIn, &cashOut); err != nil {
		t.Fatal(err)
	}
	if cashIn != "25.00" || cashOut != "25.00" {
		t.Errorf("cash ledger debit %s credit %s, want 25.00 and 25.00", cashIn, cashOut)
	}
	var drawer string
	if err := p.QueryRow(context.Background(), `SELECT (s.opening_cash
		+ COALESCE((SELECT sum(cash) FROM pos_sales WHERE session_id = s.id AND status = 'posted'), 0)
		- COALESCE((SELECT sum(cash) FROM pos_returns WHERE session_id = s.id AND status = 'posted'), 0))::text
		FROM pos_sessions s WHERE s.id = $1`, ses).Scan(&drawer); err != nil {
		t.Fatal(err)
	}
	if drawer != "500.00" {
		t.Errorf("drawer after the sale and its returns %s, want opening 500.00", drawer)
	}

	// A sale that was already over-refunded stays as posted and the next return is refused.
	overID := a.call("POST", pre+"/pos/sales", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses,
		"lines": []map[string]string{{"itemId": item, "qty": "10", "price": "2.50"}},
		"cash":  "25.00", "tendered": "25.00",
	}, http.StatusCreated).P("id").S()
	ret := a.call("POST", pre+"/pos/sales/"+overID+"/returns", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "First unit",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": "1"}}, "cash": "3.00",
	}, http.StatusCreated)
	if _, err := p.Exec(context.Background(), `UPDATE pos_returns SET total = 30.00, cash = 30.00 WHERE id = $1`, ret.P("id").S()); err != nil {
		t.Fatal(err)
	}
	st, body := a.do("POST", pre+"/pos/sales/"+overID+"/returns", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "After over-refund",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": "1"}}, "cash": "0.00",
	})
	if st != http.StatusConflict {
		t.Errorf("return after an over-refund: %d %s, want 409", st, clip(body))
	}
	var still string
	var n int
	if err := p.QueryRow(context.Background(), `SELECT count(*), COALESCE(sum(total), 0)::text FROM pos_returns WHERE sale_id = $1 AND status = 'posted'`, overID).Scan(&n, &still); err != nil {
		t.Fatal(err)
	}
	if n != 1 || still != "30.00" {
		t.Errorf("over-refunded sale now has %d returns summing %s, want the original 1 and 30.00 left intact", n, still)
	}
	var flagged int
	if err := p.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'pos.return_over_refunded_refused' AND entity_id = $1`, overID).Scan(&flagged); err != nil {
		t.Fatal(err)
	}
	if flagged < 1 {
		t.Errorf("over-refunded sale was not flagged for reconciliation")
	}
	a.call("POST", pre+"/pos/sessions/"+ses+"/close", map[string]any{"countedCash": "0.00", "notes": "A01 drawer left for the test"}, http.StatusOK)
}

// TestG01_A01_FullRetryConcurrentAndMixed covers a return of the whole sale, a repeated key,
// two last-unit returns at once, a second line with a discount, and a split tender.
func TestG01_A01_FullRetryConcurrentAndMixed(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJR")
	branch := br("SPJR", "AND")
	item := mkItem(t, a, "SPJR", unique("G1"), "8516", "NOS", "2.50", "1.00", "18")
	other := mkItem(t, a, "SPJR", unique("G1"), "8516", "NOS", "1.10", "1.00", "18")
	sup := mkSupplier(t, a, "SPJR", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJR", branch, sup,
		line{item, "8516", "NOS", "40", "1.00", "18"}, line{other, "8516", "NOS", "10", "1.00", "18"}))
	ses := a.call("POST", pre+"/pos/sessions", map[string]any{"branchId": branch, "openingCash": "200"}, http.StatusCreated).P("id").S()
	defer a.call("POST", pre+"/pos/sessions/"+ses+"/close", map[string]any{"countedCash": "0.00", "notes": "A01 extra cases"}, http.StatusOK)

	fullID := a.call("POST", pre+"/pos/sales", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses,
		"lines": []map[string]string{{"itemId": item, "qty": "10", "price": "2.50"}},
		"cash":  "25.00", "tendered": "25.00",
	}, http.StatusCreated).P("id").S()
	key := uuid.NewString()
	body := map[string]any{
		"idempotencyKey": key, "sessionId": ses, "reason": "Whole sale back",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": "10"}}, "cash": "25.00",
	}
	once := a.call("POST", pre+"/pos/sales/"+fullID+"/returns", body, http.StatusCreated)
	again := a.call("POST", pre+"/pos/sales/"+fullID+"/returns", body, http.StatusCreated)
	if once.P("id").S() == "" || once.P("id").S() != again.P("id").S() || once.P("total").S() != "25.00" {
		t.Fatalf("repeated return key: first %s %s, second %s", once.P("id").S(), once.P("total").S(), again.P("id").S())
	}

	p := dbPool(t)
	var n int
	var sum string
	if err := p.QueryRow(context.Background(), `SELECT count(*), COALESCE(sum(total), 0)::text FROM pos_returns WHERE sale_id = $1 AND status = 'posted'`, fullID).Scan(&n, &sum); err != nil {
		t.Fatal(err)
	}
	if n != 1 || sum != "25.00" {
		t.Errorf("full return posted %d rows summing %s, want 1 and 25.00", n, sum)
	}

	// Two lines, the smaller one first, so its own rounding is corrected when the sale is complete.
	// The bill total comes from the server's own refusal, then the sale is posted for that amount.
	splitBody := map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses,
		"lines": []map[string]any{
			{"itemId": item, "qty": "4", "price": "2.50", "discountPct": "10"},
			{"itemId": other, "qty": "3", "price": "1.10"},
		},
		"cash": "0.00", "tendered": "0.00",
	}
	st, raw := a.do("POST", pre+"/pos/sales", splitBody)
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("two-line probe: %d %s", st, clip(raw))
	}
	bill := rupeesIn(string(raw))
	if bill == "" {
		t.Fatalf("two-line probe did not name the bill total: %s", clip(raw))
	}
	splitBody["idempotencyKey"] = uuid.NewString()
	splitBody["cash"] = bill
	splitBody["tendered"] = bill
	splitID := a.call("POST", pre+"/pos/sales", splitBody, http.StatusCreated).P("id").S()
	saleTotal := paise(a.get(pre + "/pos/sales/" + splitID).P("sale.total").S())
	if saleTotal <= 0 {
		t.Fatalf("two-line sale total missing")
	}
	firstLine := paise(a.get(pre + "/pos/sales/" + splitID).P("lines.1.total").S())
	due := (firstLine + 50) / 100 * 100
	a.call("POST", pre+"/pos/sales/"+splitID+"/returns", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Smaller line back",
		"lines": []map[string]any{{"saleLineNo": 2, "qty": "3"}}, "cash": moneyText(due),
	}, http.StatusCreated)
	a.call("POST", pre+"/pos/sales/"+splitID+"/returns", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Discounted line back",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": "4"}}, "cash": moneyText(saleTotal - due),
	}, http.StatusCreated)
	if err := p.QueryRow(context.Background(), `SELECT COALESCE(sum(total), 0)::text FROM pos_returns WHERE sale_id = $1 AND status = 'posted'`, splitID).Scan(&sum); err != nil {
		t.Fatal(err)
	}
	if sum != moneyText(saleTotal) {
		t.Errorf("two-line returns sum %s, want the sale total %s", sum, moneyText(saleTotal))
	}

	mixedID := a.call("POST", pre+"/pos/sales", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses,
		"lines": []map[string]string{{"itemId": item, "qty": "10", "price": "2.50"}},
		"cash":  "10.00", "upi": "15.00", "tendered": "10.00",
	}, http.StatusCreated).P("id").S()
	a.call("POST", pre+"/pos/sales/"+mixedID+"/returns", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Split tender back",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": "10"}}, "cash": "10.00", "upi": "15.00",
	}, http.StatusCreated)
	var cash, upi string
	if err := p.QueryRow(context.Background(), `SELECT cash::text, upi::text FROM pos_returns WHERE sale_id = $1 AND status = 'posted'`, mixedID).Scan(&cash, &upi); err != nil {
		t.Fatal(err)
	}
	if cash != "10.00" || upi != "15.00" {
		t.Errorf("mixed refund cash %s upi %s, want 10.00 and 15.00", cash, upi)
	}

	lastID := a.call("POST", pre+"/pos/sales", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses,
		"lines": []map[string]string{{"itemId": item, "qty": "10", "price": "2.50"}},
		"cash":  "25.00", "tendered": "25.00",
	}, http.StatusCreated).P("id").S()
	for _, cash := range []string{"3.00", "2.00", "3.00", "2.00", "3.00", "2.00", "3.00", "2.00", "3.00"} {
		a.call("POST", pre+"/pos/sales/"+lastID+"/returns", map[string]any{
			"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Unit back",
			"lines": []map[string]any{{"saleLineNo": 1, "qty": "1"}}, "cash": cash,
		}, http.StatusCreated)
	}
	path := pre + "/pos/sales/" + lastID + "/returns"
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = postJSON(a, path, map[string]any{
				"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Last unit",
				"lines": []map[string]any{{"saleLineNo": 1, "qty": "1"}}, "cash": "2.00",
			})
		}(i)
	}
	wg.Wait()
	sort.Ints(codes)
	if codes[0] != http.StatusCreated || (codes[1] != http.StatusUnprocessableEntity && codes[1] != http.StatusConflict) {
		t.Errorf("concurrent last units: %v, want one 201 and one refusal", codes)
	}
	if err := p.QueryRow(context.Background(), `SELECT count(*), COALESCE(sum(total), 0)::text FROM pos_returns WHERE sale_id = $1 AND status = 'posted'`, lastID).Scan(&n, &sum); err != nil {
		t.Fatal(err)
	}
	if n != 10 || sum != "25.00" {
		t.Errorf("after the race, %d returns sum %s, want 10 and 25.00", n, sum)
	}
}

func rupeesIn(s string) string {
	i := strings.Index(s, "₹")
	if i < 0 {
		return ""
	}
	rest := s[i+len("₹"):]
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end < len(rest) && rest[end] == '.' {
		end++
		for n := 0; n < 2 && end < len(rest) && rest[end] >= '0' && rest[end] <= '9'; n++ {
			end++
		}
	}
	return rest[:end]
}

func paise(s string) int64 {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	for len(frac) < 2 {
		frac += "0"
	}
	n := int64(0)
	for _, r := range whole + frac[:2] {
		n = n*10 + int64(r-'0')
	}
	if neg {
		return -n
	}
	return n
}

func moneyText(paise int64) string {
	sign := ""
	if paise < 0 {
		sign = "-"
		paise = -paise
	}
	return fmt.Sprintf("%s%d.%02d", sign, paise/100, paise%100)
}

func postJSON(c *client, path string, body any) int {
	buf, err := json.Marshal(body)
	if err != nil {
		return 0
	}
	req, err := http.NewRequest(http.MethodPost, c.base+path, bytes.NewReader(buf))
	if err != nil {
		return 0
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "regression")
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

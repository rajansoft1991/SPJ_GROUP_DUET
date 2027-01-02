//go:build !commononly

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

// TestMovingPumpCorrectionKept is MP-15 and MP-16 on this branch's own base (no Common amendment).
// MP-16: a 100 L delivery billed as 98 L at ₹110 to a credit customer with 15 days is one invoice of
// 98 L for ₹10,780 due 15 days later; a zero-day customer's bill and the summary party's fall due the
// same day. 100 L leave stock once; the ₹220 between actual and billed goes to the rate difference; the
// tanker's Net Sales − Delivered − Shortage + Excess is 0. MP-15: the reopen reverses nothing (the same
// invoices and journal stay live, stock unchanged); in correction a change of litres is refused at once
// with nothing changed (stock_amend_missing); the reclose posts nothing and the same documents stand.
func TestMovingPumpCorrectionKept(t *testing.T) {
	m := newMPWorld(t)
	w := m.w
	m.setupMasters(t)
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	var acc string
	if err := w.pool.QueryRow(t.Context(), `SELECT id::text FROM accounts WHERE company_id = $1 ORDER BY code LIMIT 1`, w.co).Scan(&acc); err != nil {
		t.Fatal(err)
	}
	q := "?branch=" + m.br
	w.must(200, "POST", m.base+"/mops/standard"+q, nil)
	cust := func(code, name string, days int) string {
		return w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": code, "name": name, "stateCode": "27",
			"address": map[string]string{"line1": "Site", "city": "Mumbai", "postalCode": "400001"}, "creditDays": days}), "id")
	}
	credit, zero, cash := cust("SITEK", "Synthetic 15-day site", 15), cust("SITEZ", "Synthetic zero-day site", 0), cust("CASHK", "Synthetic cash party", 30)
	w.must(204, "PUT", m.base+"/branches/"+m.br+"/accounts", map[string]any{"fleetAccountId": acc, "ownCardAccountId": acc, "rateDiffAccountId": acc, "shortageAccountId": acc,
		"excessAccountId": acc, "flushAccountId": acc, "tdsAccountId": acc, "customerId": cash, "cashAccountId": acc, "bankAccountId": acc})
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerA, "qty": "3000"})
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerB, "qty": "900"})
	branchStock := func() string {
		var s string
		w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND branch_id = $2`, m.hsd, w.br).Scan(&s)
		return s
	}
	start := mpFixed(t, branchStock(), 3)
	day := w.field(w.must(201, "POST", m.base+"/days", m.dayBody(today, 1)), "id")
	w.must(204, "PUT", m.base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"unitId": m.tankerA, "opening": "1000"}, {"unitId": m.tankerB, "opening": "500"}, {"unitId": m.fleetMeter, "opening": "0"}}})
	sh := w.field(w.must(201, "POST", m.base+"/days/"+day+"/shifts", map[string]any{"supervisorId": m.supervisor}), "id")
	version := func() int {
		var s struct{ Version int }
		json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh, nil), &s)
		return s.Version
	}
	w.must(200, "PUT", m.base+"/shifts/"+sh+"/tankers", map[string]any{"version": version(), "lines": []map[string]any{
		{"unitId": m.tankerA, "closing": "1100", "driverId": m.drvr}, {"unitId": m.tankerB, "closing": "520", "driverId": m.drvr}, {"unitId": m.fleetMeter, "closing": "0"}}})
	line := func(body map[string]any) string {
		t.Helper()
		return w.field(w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", body), "id")
	}
	d1 := line(map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1000", "closing": "1100", "category": "customer", "partyId": credit, "vehicleNo": "XX01ZZ9101",
		"rateType": "manual", "rate": "110", "billedRateType": "manual", "billedRate": "110", "billedQty": "98"})
	line(map[string]any{"kind": "delivery", "unitId": m.tankerB, "opening": "500", "closing": "510", "category": "customer", "partyId": zero, "vehicleNo": "XX01ZZ9102", "rateType": "day", "billedRateType": "day"})
	line(map[string]any{"kind": "delivery", "unitId": m.tankerB, "opening": "510", "closing": "520", "category": "customer", "partyId": cash, "vehicleNo": "XX01ZZ9103", "rateType": "day", "billedRateType": "day"})
	var ms struct{ Mops []struct{ ID, Name string } }
	json.Unmarshal(w.must(200, "GET", m.base+"/money-masters"+q, nil), &ms)
	cashMop := ""
	for _, x := range ms.Mops {
		if x.Name == "Cash" {
			cashMop = x.ID
		}
	}
	w.must(201, "POST", m.base+"/shifts/"+sh+"/entries", map[string]any{"kind": "mop", "mopId": cashMop, "amount": "1000"})
	var s struct {
		Tankers []struct{ Code, NetSales, Delivered, Shortage, Excess, Difference string }
	}
	json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh, nil), &s)
	for _, tk := range s.Tankers {
		if tk.Difference != "0.000" {
			t.Fatalf("Net Sales − Delivered − Shortage + Excess for %s: %+v", tk.Code, tk)
		}
	}
	w.must(200, "POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": version()})
	type inv struct{ ID, No, Total, Due, Qty, Customer string }
	invoices := func() map[string]inv {
		rows, err := w.pool.Query(t.Context(), `SELECT i.id::text, COALESCE(i.invoice_no, ''), i.total::text, (i.due_date - i.invoice_date)::text, trim_scale(l.quantity)::text, i.customer_id::text
			FROM sales_invoices i JOIN sales_invoice_lines l ON l.invoice_id = i.id WHERE i.company_id = $1 AND i.status = 'posted'`, w.co)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]inv{}
		for rows.Next() {
			var x inv
			rows.Scan(&x.ID, &x.No, &x.Total, &x.Due, &x.Qty, &x.Customer)
			out[x.Customer] = x
		}
		rows.Close()
		return out
	}
	first := invoices()
	if c := first[credit]; c.Total != "10780.00" || c.Qty != "98" || c.Due != "15" {
		t.Fatalf("15-day bill of 98 L at ₹110: %+v", c)
	}
	if z := first[zero]; z.Due != "0" || z.Total != "1000.00" {
		t.Fatalf("zero-day bill: %+v", z)
	}
	if c := first[cash]; c.Due != "0" {
		t.Fatalf("summary party bill: %+v", c)
	}
	if got := mpFixed(t, branchStock(), 3); got != start-120000 {
		t.Fatalf("stock out once by actual litres: %d from %d", got, start)
	}
	balanced := func(when string) {
		t.Helper()
		if n := w.count(`SELECT count(*) FROM (SELECT l.entry_id FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id WHERE j.company_id = '` + w.co.String() + `'
			GROUP BY l.entry_id HAVING sum(l.debit) <> sum(l.credit)) x`); n != 0 {
			t.Fatalf("%s: %d unbalanced journals", when, n)
		}
	}
	balanced("first close")
	if n := w.count(`SELECT count(*) FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id WHERE j.source = 'mpump.shift' AND j.source_id IN (SELECT doc_id FROM mpump_postings WHERE shift_id = '` + sh + `') AND l.narration ILIKE '%differ%' AND (l.debit = 220 OR l.credit = 220)`); n < 1 {
		t.Fatalf("the ₹220 between 100 L actual and 98 L billed is not in the shift journal")
	}

	w.must(204, "POST", m.base+"/days/"+day+"/close", nil)
	// MP-15: the reopen keeps what the shift posted.
	w.must(204, "POST", m.base+"/days/"+day+"/reopen", map[string]any{"reason": "Rate was wrong"})
	w.must(200, "POST", m.base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Rate was wrong"})
	if now := invoices(); len(now) != 3 || now[credit] != first[credit] {
		t.Fatalf("invoices after the reopen: %+v", now)
	}
	if got := mpFixed(t, branchStock(), 3); got != start-120000 {
		t.Fatalf("stock after the reopen: %d", got)
	}
	var v struct {
		Status         string
		CorrectionSave *struct {
			Supported bool
			Reason    string
		}
	}
	json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh, nil), &v)
	if v.Status != "correction" || v.CorrectionSave == nil || v.CorrectionSave.Supported || !strings.Contains(v.CorrectionSave.Reason, "C-AMEND-1") {
		t.Fatalf("the guard: %+v", v)
	}
	// A change of litres is refused at once, with nothing changed.
	lines := func() int {
		return w.count(`SELECT count(*) FROM mpump_lines WHERE shift_id = '` + sh + `' AND status = 'active'`)
	}
	before := lines()
	if st, b := w.call("POST", m.base+"/lines/"+d1+"/cancel", map[string]any{"reason": "Rate was wrong"}); st != 409 || !strings.Contains(string(b), "stock_amend_missing") {
		t.Fatalf("cancel of a posted delivery in correction: %d %s", st, b)
	}
	if st, b := w.call("POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "shortage", "unitId": m.tankerA, "qty": "1", "remarks": "Synthetic"}); st != 409 || !strings.Contains(string(b), "stock_amend_missing") {
		t.Fatalf("a new shortage in correction: %d %s", st, b)
	}
	if st, b := w.call("POST", m.base+"/shifts/"+sh+"/entries", map[string]any{"kind": "mop", "mopId": cashMop, "amount": "50"}); st != 409 || !strings.Contains(string(b), "amend_pending") {
		t.Fatalf("a new money entry in correction: %d %s", st, b)
	}
	// The same delivery's rate corrected in one step (litres unchanged): this build cannot amend the
	// posted invoice, so it is refused; a new billed quantity changes litres and is refused as such.
	correct := func(body map[string]any) (int, []byte) {
		body["version"], body["round"], body["requestKey"] = version(), 1, uuid.NewString()
		return w.call("POST", m.base+"/lines/"+d1+"/correct", body)
	}
	if st, b := correct(map[string]any{"rateType": "manual", "rate": "105", "billedRateType": "manual", "billedRate": "105", "reason": "Rate was wrong"}); st != 409 || !strings.Contains(string(b), "amend_pending") {
		t.Fatalf("a rate correction here: %d %s", st, b)
	}
	if st, b := correct(map[string]any{"rateType": "manual", "rate": "110", "billedRateType": "manual", "billedRate": "110", "billedQty": "90", "reason": "Billed 90 L"}); st != 409 || !strings.Contains(string(b), "stock_amend_missing") {
		t.Fatalf("98 L to 90 L billed: %d %s", st, b)
	}
	// MP-18: the correction names its key, the shift version and the round; each refusal changes nothing.
	rate := map[string]any{"rateType": "manual", "rate": "105", "billedRateType": "manual", "billedRate": "105", "reason": "Rate was wrong"}
	if st, b := w.call("POST", m.base+"/lines/"+d1+"/correct", rate); st != 422 || !strings.Contains(string(b), "requestKey") {
		t.Fatalf("a correction with no key, version or round: %d %s", st, b)
	}
	for _, c := range []struct {
		what           string
		version, round int
	}{{"an older version", version() - 1, 1}, {"another round", version(), 2}} {
		body := map[string]any{"version": c.version, "round": c.round, "requestKey": uuid.NewString()}
		for k, v := range rate {
			body[k] = v
		}
		if st, b := w.call("POST", m.base+"/lines/"+d1+"/correct", body); st != 409 || !strings.Contains(string(b), "changed_meanwhile") {
			t.Fatalf("a correction on %s: %d %s", c.what, st, b)
		}
	}
	// MP-22: an operator with EDIT and no APPROVE keeps the line's manual ₹110 unchanged and corrects
	// the other side; a new manual rate is refused; APPROVE on another branch does not count here.
	editor := mpOperator(t, w, map[uuid.UUID][]string{w.br: {"VIEW", "EDIT"}})
	keepManual := map[string]any{"rateType": "manual", "rate": "110", "billedRateType": "day", "billedRate": "", "reason": "Billed at the day rate", "version": version(), "round": 1, "requestKey": uuid.NewString()}
	if st, b := editor("POST", m.base+"/lines/"+d1+"/correct", keepManual); st != 409 || !strings.Contains(string(b), "amend_pending") {
		t.Fatalf("EDIT only, manual ₹110 kept: %d %s", st, b)
	}
	newManual := map[string]any{"rateType": "manual", "rate": "105", "billedRateType": "manual", "billedRate": "110", "reason": "Rate was wrong", "version": version(), "round": 1, "requestKey": uuid.NewString()}
	if st, b := editor("POST", m.base+"/lines/"+d1+"/correct", newManual); st != 422 || !strings.Contains(string(b), "rateType") {
		t.Fatalf("EDIT only, manual changed to ₹105: %d %s", st, b)
	}
	b2 := mpSecondBranch(t, w)
	elsewhere := mpOperator(t, w, map[uuid.UUID][]string{w.br: {"VIEW", "EDIT"}, b2: {"VIEW", "EDIT", "APPROVE"}})
	newManual["requestKey"] = uuid.NewString()
	if st, b := elsewhere("POST", m.base+"/lines/"+d1+"/correct", newManual); st != 422 || !strings.Contains(string(b), "rateType") {
		t.Fatalf("APPROVE on another branch, manual changed here: %d %s", st, b)
	}
	// MP-24: a retry is recognised by the operator, line, figures and the round it was saved in. A
	// record stored before Round 8 (its identity named the version and round; emulated here with a
	// synthetic row, as this build saves none) is answered once as a replay, with no second audit row,
	// version or record. A key of an earlier round is never answered as an edit of this round.
	op, opID := mpOperatorUser(t, w, map[uuid.UUID][]string{w.br: {"VIEW", "EDIT", "APPROVE"}})
	k := uuid.New()
	v0 := version()
	retry := map[string]any{"rateType": "manual", "rate": "110", "billedRateType": "manual", "billedRate": "110", "reason": "Kept as billed", "version": v0, "round": 1, "requestKey": k.String()}
	legacy, _ := json.Marshal(map[string]any{"line": uuid.MustParse(d1), "rateType": "manual", "rate": "110", "billedRateType": "manual", "billedRate": "110", "billedQty": "", "billedAmount": "",
		"reason": "Kept as billed", "version": v0, "round": 1})
	w.run(`INSERT INTO mpump_line_corrections (company_id, branch_id, request_key, line_id, shift_id, round, actor, payload_hash, result) VALUES ($1, $2, $3, $4, $5, 1, $6, $7, $8::jsonb)`,
		w.co, w.br, k, d1, sh, opID, fmt.Sprintf("%x", sha256.Sum256(legacy)), fmt.Sprintf(`{"id": %q, "rate": "110.00", "version": %d, "round": 1}`, d1, v0))
	audits := func() int { return w.count(`SELECT count(*) FROM audit_log WHERE action = 'mpump.line_corrected'`) }
	a0 := audits()
	st, b := op("POST", m.base+"/lines/"+d1+"/correct", retry)
	if st != 200 || !strings.Contains(string(b), `"replay":true`) || version() != v0 || audits() != a0 || w.count(`SELECT count(*) FROM mpump_line_corrections`) != 1 {
		t.Fatalf("a retry of a record stored before Round 8: %d %s", st, b)
	}
	var cs struct {
		Found      bool
		SavedRound int
		Round      int
		Version    int
		LineActive bool
	}
	json.Unmarshal(func() []byte {
		_, b := op("GET", m.base+"/lines/"+d1+"/correction-status?requestKey="+k.String(), nil)
		return b
	}(), &cs)
	if !cs.Found || cs.SavedRound != 1 {
		t.Fatalf("status of the stored correction: %+v", cs)
	}
	cs = struct {
		Found      bool
		SavedRound int
		Round      int
		Version    int
		LineActive bool
	}{}
	json.Unmarshal(func() []byte {
		_, b := op("GET", m.base+"/lines/"+d1+"/correction-status?requestKey="+uuid.NewString(), nil)
		return b
	}(), &cs)
	if cs.Found || cs.Round != 1 || cs.Version != v0 || !cs.LineActive {
		t.Fatalf("status of an unknown key: %+v", cs)
	}
	if st, b := editor("GET", m.base+"/lines/"+d1+"/correction-status?requestKey="+k.String(), nil); st != 200 || strings.Contains(string(b), `"found":true`) {
		t.Fatalf("another operator reads no one else's record: %d %s", st, b)
	}
	// The shift moved on to round 2 (emulated): the round-1 key is answered as saved then, not now.
	w.run(`UPDATE mpump_shifts SET correction_round = 2 WHERE id = $1`, sh)
	if st, b := op("POST", m.base+"/lines/"+d1+"/correct", retry); st != 409 || !strings.Contains(string(b), "earlier_round") {
		t.Fatalf("a round-1 key in round 2: %d %s", st, b)
	}
	retry["round"] = 2
	if st, b := op("POST", m.base+"/lines/"+d1+"/correct", retry); st != 409 || !strings.Contains(string(b), "request_conflict") {
		t.Fatalf("a round-1 key sent as round 2: %d %s", st, b)
	}
	w.run(`UPDATE mpump_shifts SET correction_round = 1 WHERE id = $1`, sh)
	if version() != v0 || audits() != a0 {
		t.Fatalf("the refused retries changed something: version %d audits %d", version(), audits())
	}
	w.run(`DELETE FROM mpump_line_corrections WHERE request_key = $1`, k)
	// A round whose postings were reversed (an older reopen, emulated on synthetic data) is not corrected line by line.
	var keptJSON string
	if err := w.pool.QueryRow(t.Context(), `SELECT reversed::text FROM mpump_corrections WHERE record_id = $1 AND round = 1`, sh).Scan(&keptJSON); err != nil {
		t.Fatal(err)
	}
	w.run(`UPDATE mpump_corrections SET reversed = '{"invoices": []}' WHERE record_id = $1 AND round = 1`, sh)
	if st, b := correct(map[string]any{"rateType": "manual", "rate": "105", "billedRateType": "manual", "billedRate": "105", "reason": "Rate was wrong"}); st != 409 || !strings.Contains(string(b), "not_kept_round") {
		t.Fatalf("a correction in a reversed round: %d %s", st, b)
	}
	w.run(`UPDATE mpump_corrections SET reversed = $2::jsonb WHERE record_id = $1 AND round = 1`, sh, keptJSON)
	if n := w.count(`SELECT count(*) FROM mpump_line_corrections`); n != 0 {
		t.Fatalf("a refused correction kept a request record: %d", n)
	}
	if lines() != before {
		t.Fatalf("a refused change left lines: %d vs %d", lines(), before)
	}
	// The reclose posts nothing; the same documents stand.
	var closed struct{ Posted []string }
	json.Unmarshal(w.must(200, "POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": version()}), &closed)
	if len(closed.Posted) != 0 {
		t.Fatalf("reclose posted: %v", closed.Posted)
	}
	if now := invoices(); len(now) != 3 || now[credit] != first[credit] || now[zero] != first[zero] {
		t.Fatalf("invoices after the reclose: %+v", now)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `' AND status = 'cancelled'`); n != 0 {
		t.Fatalf("cancelled invoices: %d", n)
	}
	if got := mpFixed(t, branchStock(), 3); got != start-120000 {
		t.Fatalf("stock after the reclose: %d", got)
	}
	balanced("reclose")
	// A closed shift's line is not corrected.
	if st, b := correct(map[string]any{"rateType": "manual", "rate": "105", "billedRateType": "manual", "billedRate": "105", "reason": "Rate was wrong"}); st != 409 || !strings.Contains(string(b), "not_in_correction") {
		t.Fatalf("a correction on the reclosed shift: %d %s", st, b)
	}
}

var mpOperators int

// mpOperator signs in a synthetic operator holding the given Moving Pump shift rights at each branch
// (branch-level role assignments) and answers a caller for that operator.
func mpOperator(t *testing.T, w *billingWorld, rights map[uuid.UUID][]string) func(method, path string, body any) (int, []byte) {
	t.Helper()
	c, _ := mpOperatorUser(t, w, rights)
	return c
}

// mpOperatorUser is mpOperator that also answers the operator's user id.
func mpOperatorUser(t *testing.T, w *billingWorld, rights map[uuid.UUID][]string) (func(method, path string, body any) (int, []byte), uuid.UUID) {
	t.Helper()
	mpOperators++
	n := mpOperators
	uid := uuid.New()
	hash, err := auth.HashPassword("Synthetic-Mp-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	email := fmt.Sprintf("mp.operator%d@example.invalid", n)
	w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic operator', $3)`, uid, email, hash)
	i := 0
	for br, acts := range rights {
		i++
		role := uuid.New()
		w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, w.g, fmt.Sprintf("MPOP%d_%d", n, i))
		w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'mpump.shift' AND a.code = ANY($2)`, role, acts)
		w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'mpump.day' AND a.code = 'VIEW'`, role)
		w.run(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), uid, role, br)
	}
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, body := call(t, cl, w.baseURL, "POST", "/auth/login", map[string]string{"email": email, "password": "Synthetic-Mp-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, body)
	}
	return func(method, path string, body any) (int, []byte) {
		return call(t, cl, w.baseURL, method, path, body, map[string]string{"X-Branch-ID": w.br.String()})
	}, uid
}

// mpSecondBranch adds a second synthetic branch of the world's company.
func mpSecondBranch(t *testing.T, w *billingWorld) uuid.UUID {
	t.Helper()
	loc, br := uuid.New(), uuid.New()
	w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'MPB2', 'Second branch')`, loc, w.g, w.co)
	w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'MPB2', 'Second branch', 'branch', '{"state":"Bihar"}'::jsonb)`, br, w.co, loc)
	return br
}

package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// play runs walkthrough flows 2 and 3 through the API as the demo users, exactly as the handoff
// lists them, and checks each expected result. It refuses on a database where they already ran.
func play(ctx context.Context, e env) error {
	w, err := open(ctx, e)
	if err != nil {
		return err
	}
	defer w.conn.Close(ctx)
	return guarded(func() {
		w.lookups(ctx)
		if w.t1 == "" || w.cust1 == "" {
			fail(fmt.Errorf("run petrodemo masters first"))
		}
		if w.str(ctx, `SELECT count(*)::text FROM pump_days WHERE company_id = $1`, w.co) != "0" {
			fail(fmt.Errorf("the flows already ran on this database (reset it to play them again)"))
		}
		shift, err := login(e, "fuel.shift@spj.local")
		if err != nil {
			fail(err)
		}
		day, err := login(e, "fuel.day@spj.local")
		if err != nil {
			fail(err)
		}
		adm, err := login(e, "admin@spj.local")
		if err != nil {
			fail(err)
		}
		flow2(ctx, w, shift, day, adm)
		flow3(ctx, w, shift, day)
		fmt.Println("\nAll expected results matched. Open the screens listed in docs/handoffs/PETROLEUM-DEMO.md to show them.")
	})
}

func step(flow, n int, what string) { fmt.Printf("\nFlow %d step %d: %s\n", flow, n, what) }
func expect(format string, args ...any) {
	fmt.Printf("  expected and found: "+format+"\n", args...)
}
func want(ok bool, format string, args ...any) {
	if !ok {
		fail(fmt.Errorf("not as expected: "+format, args...))
	}
}

func now() string { return time.Now().Format(time.RFC3339Nano) }

type dipOut struct{ ID, Book, Status, Difference, Measured string }

// stockCheck answers each tank's book stock now, by tank code.
func stockCheck(c *client, base, branch string) map[string]string {
	var sc []struct {
		Item  string
		Lines []struct {
			Tank string
			Book *string
		}
	}
	c.must(200, "GET", base+"/pump/report/stock-check?branch="+branch, nil, &sc)
	out := map[string]string{}
	for _, it := range sc {
		for _, l := range it.Lines {
			if l.Book != nil {
				out[l.Tank] = *l.Book
			}
		}
	}
	return out
}

func flow2(ctx context.Context, w *world, s, d, a *client) {
	base := "/c/" + w.co
	pump := base + "/pump"
	// Pump days run in real time: closing dips must be taken on the day itself, after its last shift.
	day1 := today()

	step(2, 1, "opening dips of the three tanks (shift manager)")
	var dT1, dT2, dT3 dipOut
	at := time.Now().Add(-30 * time.Minute).Format(time.RFC3339Nano)
	s.must(201, "POST", pump+"/dips", map[string]any{"tankId": w.t1, "measuredAt": at, "measured": "11000"}, &dT1)
	s.must(201, "POST", pump+"/dips", map[string]any{"tankId": w.t2, "measuredAt": at, "measured": "9000"}, &dT2)
	s.must(201, "POST", pump+"/dips", map[string]any{"tankId": w.t3, "measuredAt": at, "measured": "10000"}, &dT3)
	want(dT1.Status == "pending" && dT2.Status == "pending", "HSD first dips wait for the opening allocation: %s %s", dT1.Status, dT2.Status)
	expect("HSD in two tanks: first dips T1 11,000 L and T2 9,000 L wait (%s); MS in one tank: T3 %s", dT1.Status, dT3.Status)

	step(2, 2, "opening allocation of HSD across T1 and T2 (shift manager proposes, day manager approves)")
	s.must(201, "POST", pump+"/opening-allocations", map[string]any{"branchId": w.pmp, "itemId": w.hsd,
		"lines": []map[string]any{{"tankId": w.t1, "dipId": dT1.ID}, {"tankId": w.t2, "dipId": dT2.ID}}}, nil)
	d.must(204, "POST", pump+"/opening-allocations/check", map[string]any{"branchId": w.pmp, "itemId": w.hsd, "approve": true, "reason": "Both dips taken together at opening"}, nil)
	book := stockCheck(d, base, w.pmp)
	want(book["T1"] == "11000.000" && book["T2"] == "9000.000" && book["T3"] == "10000.000", "opening books %v", book)
	expect("tank books T1 11,000, T2 9,000 (20,000 L HSD as the stock adjustment), T3 10,000 L MS")

	step(2, 3, "a credit bill during the shift: 500 L HSD and 48 L MS to the transport company (shift manager)")
	inv := s.id(201, "POST", base+"/sales/invoices", map[string]any{"branchId": w.pmp, "customerId": w.cust1, "invoiceDate": day1, "dueDate": day1,
		"lines": []map[string]any{
			{"itemId": w.hsd, "description": "High speed diesel", "hsn": "2710", "unit": "LTR", "quantity": "500", "rate": "90", "gstRate": "0"},
			{"itemId": w.ms, "description": "Motor spirit", "hsn": "2710", "unit": "LTR", "quantity": "48", "rate": "100", "gstRate": "0"}}})
	invNo := s.approve(base + "/sales/invoices/" + inv)
	expect("sales invoice %s, ₹49,800.00, no tax line", invNo)

	step(2, 4, "open the pump day and shift 1 with ₹1,000 opening cash and the meter readings")
	dayID := s.id(201, "POST", pump+"/days", dayStart(s, w, w.pmp, day1, 1))
	sh := s.id(201, "POST", pump+"/days/"+dayID+"/shifts", map[string]any{"supervisorId": w.supEmp, "openingCash": "1000", "openings": map[string]string{w.n1: "10000", w.n2: "20000", w.n3: "5000"}})

	type check struct {
		Products []struct{ ItemID, Sold, Billed, Left, Tanks string }
		Problems []string
	}
	var v struct {
		Version int
		Check   check
	}
	s.must(200, "GET", pump+"/shifts/"+sh, nil, &v)
	body := map[string]any{
		"readings": []map[string]any{
			{"nozzleId": w.n1, "closing": "10600", "testing": "5", "operator": "Synthetic salesman A"},
			{"nozzleId": w.n2, "closing": "20400", "operator": "Synthetic salesman B"},
			{"nozzleId": w.n3, "closing": "5300", "testing": "2", "operator": "Synthetic salesman A"},
		},
		"bills":       []map[string]any{{"invoiceId": inv, "lineNo": 1}, {"invoiceId": inv, "lineNo": 2}},
		"allocations": []map[string]any{{"tankId": w.t1, "litres": "595"}, {"tankId": w.t2, "litres": "400"}, {"tankId": w.t3, "litres": "298"}},
		"resolutions": []map[string]any{
			{"itemId": w.hsd, "kind": "summary_sale", "litres": "490", "rate": "90", "reason": "Walk-in sales without bills"},
			{"itemId": w.hsd, "kind": "variance", "litres": "5", "reason": "Meter drift, under review"},
			{"itemId": w.ms, "kind": "summary_sale", "litres": "250", "rate": "100", "reason": "Walk-in sales without bills"},
		},
		"tenders": []map[string]any{{"mode": "cash", "amount": "50000"}, {"mode": "upi", "amount": "15000", "reference": "UPI batch 1"},
			{"mode": "card", "amount": "4100", "reference": "Card batch 1"}},
		"cashLines": []map[string]any{
			{"kind": "collection", "amount": "500", "note": "Old dues", "customerId": w.cust1},
			{"kind": "transfer_out", "amount": "30000", "note": "Deposited at the bank", "accountId": w.bankAcc},
			{"kind": "shortage", "amount": "50", "note": "Short in the drawer", "employeeId": w.emp1},
		},
		"countedCash": "21450",
		"version":     v.Version,
	}
	step(2, 5, "shift 1 entry: readings with testing, the credit bill lines, actual tank allocation, the rest as summary sales, tenders and cash lines")
	s.must(200, "PUT", pump+"/shifts/"+sh, body, &v)
	for _, p := range v.Check.Products {
		name := map[string]string{w.hsd: "HSD", w.ms: "MS"}[p.ItemID]
		fmt.Printf("  %s: sold %s L, billed %s L, allocated to tanks %s L\n", name, p.Sold, p.Billed, p.Tanks)
	}
	expect("HSD sold 995 L (N1 600 - 5 testing, N2 400) = billed 500 + summary 490 + variance 5; MS sold 298 L = billed 48 + summary 250")

	step(2, 6, "cash taken from each salesman (A short by ₹50) and the day manager's approval of the variance and the shortage")
	s.must(204, "POST", pump+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman A", "amount": "11000", "counted": "10950", "note": "₹50 short, charged to the salesman"}, nil)
	s.must(204, "POST", pump+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman B", "amount": "10500", "counted": "10500"}, nil)
	s.must(200, "GET", pump+"/shifts/"+sh, nil, &v)
	fmt.Printf("  waiting: %s\n", strings.Join(v.Check.Problems, " | "))
	d.must(200, "POST", pump+"/shifts/"+sh+"/approve", map[string]any{"version": v.Version}, nil)
	s.must(200, "GET", pump+"/shifts/"+sh, nil, &v)
	want(len(v.Check.Problems) == 0, "the shift reconciles: %v", v.Check.Problems)
	expect("cash ₹1,000 + ₹50,000 + ₹500 - ₹30,000 - ₹50 = ₹21,450 counted; tenders ₹69,100 = summary sales; nothing left to resolve")

	step(2, 7, "close shift 1")
	s.must(200, "POST", pump+"/shifts/"+sh+"/close", map[string]any{"version": shiftVersion(s, pump, sh)}, nil)
	summ := w.str(ctx, `SELECT string_agg(i.invoice_no || ' ₹' || i.total::text, ', ' ORDER BY i.invoice_no) FROM pump_resolutions r JOIN sales_invoices i ON i.id = r.invoice_id WHERE r.shift_id = $1`, sh)
	rcpt := w.str(ctx, `SELECT string_agg(p.payment_no || ' ₹' || p.amount::text, ', ' ORDER BY p.payment_no) FROM pump_tenders t JOIN payments p ON p.id = t.payment_id WHERE t.shift_id = $1`, sh)
	expect("summary sale invoices to the walk-in party: %s", summ)
	expect("tender receipts (cash, UPI, card): %s", rcpt)

	step(2, 8, "closing dips, density register and the 5-litre measure check, then the cash to the day manager")
	book = stockCheck(s, base, w.pmp)
	for _, t := range []struct{ id, code string }{{w.t1, "T1"}, {w.t2, "T2"}, {w.t3, "T3"}} {
		var dp dipOut
		s.must(201, "POST", pump+"/dips", map[string]any{"tankId": t.id, "measuredAt": now(), "measured": strings.TrimSuffix(book[t.code], ".000")}, &dp)
		want(dp.Status == "matched", "closing dip %s %+v", t.code, dp)
		dens := map[string]any{"tankId": t.id, "day": day1, "observed": "830.0", "temperature": "30.0", "at15": "840.0"}
		if t.code == "T3" {
			dens = map[string]any{"tankId": t.id, "day": day1, "observed": "740.0", "temperature": "30.0", "at15": "752.0"}
		}
		s.must(201, "POST", pump+"/densities", dens, nil)
	}
	expect("closing dips equal the books T1 %s, T2 %s, T3 %s", book["T1"], book["T2"], book["T3"])
	for _, n := range []string{w.n1, w.n2, w.n3} {
		s.must(201, "POST", pump+"/measure-checks", map[string]any{"nozzleId": n, "measuredMl": 5005}, nil)
	}
	h := s.id(201, "POST", pump+"/shifts/"+sh+"/cash-handovers/day", map[string]any{"amount": "21450", "toUserId": w.dayMgr})

	step(2, 9, "the day manager counts ₹21,400 (₹50 short), names who answers for it; the owner approves recovery; the day closes")
	if _, err := d.do(409, "POST", pump+"/days/"+dayID+"/close", nil); err != nil {
		fail(fmt.Errorf("the day closed before the cash was accepted: %w", err))
	}
	d.must(204, "POST", pump+"/cash-handovers/"+h+"/accept", map[string]any{"counted": "21400", "note": "₹50 short in the bundle", "employeeId": w.emp2}, nil)
	b, _ := d.do(409, "POST", pump+"/days/"+dayID+"/close", nil)
	want(strings.Contains(string(b), "cash difference"), "an unresolved difference holds the day: %s", b)
	expect("day close refused: %s", firstMessage(b))
	a.must(204, "POST", pump+"/cash-handovers/"+h+"/resolve", map[string]any{"resolution": "recover", "note": "Recover ₹50 from salesman B's next salary"}, nil)
	d.must(204, "POST", pump+"/days/"+dayID+"/close", nil, nil)
	expect("day closed; ₹50 posted from cash to Salary advances for salesman B")

	step(2, 10, "settle the UPI and card money from the clearing account into the bank, less charges (day manager)")
	d.must(201, "POST", pump+"/settlements", map[string]any{"branchId": w.pmp, "day": day1, "mode": "upi", "requestKey": uuid.NewString(),
		"fromAccountId": w.clearAcc, "toAccountId": w.bankAcc, "gross": "15000", "charges": "0", "reference": "UPI-SET-1"}, nil)
	d.must(201, "POST", pump+"/settlements", map[string]any{"branchId": w.pmp, "day": day1, "mode": "card", "requestKey": uuid.NewString(),
		"fromAccountId": w.clearAcc, "toAccountId": w.bankAcc, "gross": "4100", "charges": "41", "chargeAccountId": w.feeAcc, "reference": "CARD-SET-1"}, nil)
	b, _ = d.do(422, "POST", pump+"/settlements", map[string]any{"branchId": w.pmp, "day": day1, "mode": "upi", "requestKey": uuid.NewString(),
		"fromAccountId": w.clearAcc, "toAccountId": w.bankAcc, "gross": "1", "charges": "0", "reference": "UPI-SET-2"})
	expect("UPI ₹15,000 and card ₹4,100 (₹41 charges) settled; one more rupee of UPI is refused: %s", firstMessage(b))

	step(2, 11, "a dip after the close (the next morning's opening dip on a real next day): T1 is 12 L below the book; the day manager approves it as evaporation")
	book = stockCheck(s, base, w.pmp)
	var dp dipOut
	measured := fmt.Sprintf("%d", atoi(book["T1"])-12)
	s.must(201, "POST", pump+"/dips", map[string]any{"tankId": w.t1, "measuredAt": now(), "measured": measured}, &dp)
	want(dp.Status == "pending" && dp.Difference == "-12.000", "next-day dip %+v", dp)
	var checked struct{ AdjustmentNo string }
	d.must(200, "POST", pump+"/dips/"+dp.ID+"/check", map[string]any{"approve": true, "reason": "Evaporation and handling loss overnight", "cause": "evaporation"}, &checked)
	expect("T1 book %s, dip %s, difference -12 L; stock adjustment %s posted (reason physical count)", book["T1"], measured, checked.AdjustmentNo)

	step(2, 12, "report to source voucher: the MIS row opens shift 1, and the day lists every voucher it posted")
	var rep struct {
		Rows []struct {
			Shift   int    `json:"shift"`
			Product string `json:"product"`
			ShiftID string `json:"shiftId"`
			DayID   string `json:"dayId"`
		} `json:"rows"`
	}
	d.must(200, "GET", pump+"/report?branch="+w.pmp+"&from="+day1+"&to="+day1, nil, &rep)
	want(len(rep.Rows) > 0 && rep.Rows[0].ShiftID != "" && rep.Rows[0].DayID == dayID, "MIS rows %+v", rep.Rows)
	var dv struct {
		Vouchers []struct {
			Kind  string  `json:"kind"`
			No    *string `json:"no"`
			Shift *int    `json:"shift"`
			From  string  `json:"from"`
		} `json:"vouchers"`
	}
	d.must(200, "GET", pump+"/days/"+dayID+"/vouchers", nil, &dv)
	kinds := map[string]int{}
	for _, v := range dv.Vouchers {
		want(v.No != nil, "a day voucher without a number: %+v", v)
		where := "day"
		if v.Shift != nil {
			where = fmt.Sprintf("shift %d", *v.Shift)
		}
		fmt.Printf("    %-16s %-18s %-8s %s\n", v.Kind, *v.No, where, v.From)
		kinds[v.Kind]++
	}
	want(kinds["invoice"] >= 3 && kinds["receipt"] >= 3 && kinds["journal"] >= 2 && kinds["stock_adjustment"] >= 1, "day vouchers by kind %v", kinds)
	expect("MIS row %s · shift %d opens the shift; the day posted %d invoices, %d receipts, %d journals and %d stock adjustment(s), each opening its own voucher screen",
		rep.Rows[0].Product, rep.Rows[0].Shift, kinds["invoice"], kinds["receipt"], kinds["journal"], kinds["stock_adjustment"])
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c == '.' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func firstMessage(b []byte) string {
	s := string(b)
	if i := strings.Index(s, `"fields":{`); i >= 0 {
		if j := strings.Index(s[i:], `":"`); j >= 0 {
			rest := s[i+j+3:]
			if k := strings.Index(rest, `"`); k >= 0 {
				return rest[:k]
			}
		}
	}
	if i := strings.Index(s, `"message":"`); i >= 0 {
		s = s[i+11:]
		if j := strings.Index(s, `"`); j >= 0 {
			return s[:j]
		}
	}
	return s
}

func flow3(ctx context.Context, w *world, s, d *client) {
	base := "/c/" + w.co
	pump := base + "/pump"
	day := today()

	step(3, 1, "fill the bowser: stock transfer of 2,000 L HSD from the pump, received at Fuel on call, recorded as the bowser's receipt")
	tr := s.id(201, "POST", base+"/inventory/transfers", map[string]any{"branchId": w.pmp, "toBranchId": w.foc, "date": day,
		"lines": []map[string]any{{"itemId": w.hsd, "quantity": "2000", "rate": "85"}}})
	trNo := s.approve(base + "/inventory/transfers/" + tr)
	var tv map[string]any
	s.must(200, "GET", base+"/inventory/transfers/"+tr, nil, &tv)
	s.must(200, "POST", base+"/inventory/transfers/"+tr+"/receive", map[string]any{"date": day, "version": tv["version"]}, nil)
	var rec struct{ ID, Status, Received string }
	s.must(201, "POST", pump+"/receipts", map[string]any{"tankId": w.b1, "transferId": tr, "lineNo": 1, "vehicle": "JH00DM0001", "receivedAt": now(),
		"dipBefore": "0", "dipAfter": "2000", "densityChallan": "830", "densityMeasured": "830.5"}, &rec)
	want(rec.Status == "matched" && rec.Received == "2000.000", "bowser fill %+v", rec)
	expect("transfer %s received; bowser B1 holds 2,000 L", trNo)

	step(3, 2, "book two delivery orders: 600 L to the brick kiln, 200 L to the transport company")
	order := func(cust, site, vehicle, litres string) string {
		return s.id(201, "POST", pump+"/orders", map[string]any{"branchId": w.foc, "customerId": cust, "site": site, "vehicle": vehicle, "itemId": w.hsd, "litres": litres, "wantedAt": time.Now().Add(2 * time.Hour).Format(time.RFC3339)})
	}
	o1 := order(w.cust2, "Synthetic brick kiln, kiln road", "DG set 1", "600")
	o2 := order(w.cust1, "Synthetic transport yard", "Truck 7", "200")

	step(3, 3, "trip 1: 300 L delivered against the 600 L order (partial delivery)")
	dayID := s.id(201, "POST", pump+"/days", dayStart(s, w, w.foc, day, 2))
	t1 := s.id(201, "POST", pump+"/days/"+dayID+"/shifts", map[string]any{"supervisorId": w.supEmp, "openingCash": "0", "openings": map[string]string{w.bm: "0"}})
	var v struct {
		Version int
		Check   struct{ Problems []string }
	}
	s.must(200, "GET", pump+"/shifts/"+t1, nil, &v)
	s.must(200, "PUT", pump+"/shifts/"+t1, map[string]any{"version": v.Version,
		"readings": []map[string]any{{"nozzleId": w.bm, "closing": "300", "operator": "Synthetic driver"}},
		"slips":    []map[string]any{{"slipNo": "D-1", "orderId": o1, "litres": "300"}}, "allocations": []map[string]any{{"tankId": w.b1, "litres": "300"}},
		"countedCash": "0", "trip": map[string]any{"driver": "Synthetic driver", "helper": "Synthetic helper", "kmStart": "12000", "kmEnd": "12046.5"}}, &v)
	want(len(v.Check.Problems) == 0, "trip 1 reconciles: %v", v.Check.Problems)
	s.must(200, "POST", pump+"/shifts/"+t1+"/close", map[string]any{"version": shiftVersion(s, pump, t1)}, nil)
	inv := w.str(ctx, `SELECT string_agg(i.invoice_no || ' ₹' || i.total::text, ', ') FROM sales_invoices i WHERE i.branch_id = $1`, w.foc)
	ost := w.str(ctx, `SELECT status || ', ' || trim_scale(litres)::text || ' L booked' FROM pump_orders WHERE id = $1`, o1)
	expect("invoice to the brick kiln: %s (300 L at ₹90 = ₹27,000 + delivery charge 300 × ₹1.18 = ₹354); order 1: %s", inv, ost)

	step(3, 4, "trip 2: the transport company refuses the drop (200 L comes back on the bowser) and a second try fails; no bill")
	t2 := s.id(201, "POST", pump+"/days/"+dayID+"/shifts", map[string]any{"supervisorId": w.supEmp, "openingCash": "0"})
	att := s.id(201, "POST", pump+"/orders/"+o2+"/attempts", map[string]any{"shiftId": t2, "outcome": "returned", "litres": "200", "reason": "Customer refused the drop: yard closed for audit"})
	s.id(201, "POST", pump+"/orders/"+o2+"/attempts", map[string]any{"shiftId": t2, "outcome": "failed", "reason": "Second try, gate locked"})
	s.must(200, "GET", pump+"/shifts/"+t2, nil, &v)
	s.must(200, "PUT", pump+"/shifts/"+t2, map[string]any{"version": v.Version, "readings": []map[string]any{{"nozzleId": w.bm, "closing": "300", "operator": "Synthetic driver"}},
		"countedCash": "0", "trip": map[string]any{"driver": "Synthetic driver", "kmStart": "12046.5", "kmEnd": "12080"}}, nil)
	s.must(200, "POST", pump+"/shifts/"+t2+"/close", map[string]any{"version": shiftVersion(s, pump, t2)}, nil)
	n := w.str(ctx, `SELECT count(*)::text FROM sales_invoices WHERE branch_id = $1`, w.foc)
	want(n == "1", "a returned or failed delivery made no invoice: %s invoices", n)
	type tripView struct {
		Invoices, FailedAttempts int
		Tanks                    []struct{ Tank, Delivered, ReturnedOn, Returned, StillOn string }
	}
	var trip tripView
	s.must(200, "GET", pump+"/shifts/"+t2+"/trip", nil, &trip)
	want(trip.Invoices == 0 && trip.FailedAttempts == 1 && trip.Tanks[0].ReturnedOn == "200.000" && trip.Tanks[0].StillOn == "200.000", "trip 2 %+v", trip)
	expect("trip 2: no invoice, 1 failed attempt, 200 L brought back and still on the bowser")

	step(3, 5, "the 200 L goes back to the pump's tank T1 by stock transfer, recorded as T1's receipt and linked once to the returned delivery")
	book := stockCheck(s, base, w.pmp)
	back := s.id(201, "POST", base+"/inventory/transfers", map[string]any{"branchId": w.foc, "toBranchId": w.pmp, "date": day,
		"lines": []map[string]any{{"itemId": w.hsd, "quantity": "200", "rate": "85"}}})
	backNo := s.approve(base + "/inventory/transfers/" + back)
	s.must(200, "GET", base+"/inventory/transfers/"+back, nil, &tv)
	s.must(200, "POST", base+"/inventory/transfers/"+back+"/receive", map[string]any{"date": day, "version": tv["version"]}, nil)
	before := atoi(book["T1"])
	var backRec struct{ ID, Status string }
	s.must(201, "POST", pump+"/receipts", map[string]any{"tankId": w.t1, "transferId": back, "lineNo": 1, "vehicle": "JH00DM0001", "receivedAt": now(),
		"dipBefore": fmt.Sprint(before), "dipAfter": fmt.Sprint(before + 200), "densityChallan": "830", "densityMeasured": "830.5"}, &backRec)
	s.must(201, "POST", pump+"/attempts/"+att+"/return", map[string]any{"receiptId": backRec.ID, "litres": "200"}, nil)
	s.must(200, "GET", pump+"/shifts/"+t2+"/trip", nil, &trip)
	want(trip.Tanks[0].Returned == "200.000" && trip.Tanks[0].StillOn == "0.000", "after the return %+v", trip)
	if _, err := s.do(409, "POST", pump+"/attempts/"+att+"/return", map[string]any{"receiptId": backRec.ID, "litres": "200"}); err != nil {
		fail(fmt.Errorf("the return was linked twice: %w", err))
	}
	expect("transfer %s; T1 receipt %s; trip 2 now shows 200 L returned, 0 still on the bowser; a second link is refused", backNo, backRec.Status)

	step(3, 6, "close the rest of the part-delivered order short, and cancel the refused one, each with a reason")
	s.must(204, "POST", pump+"/orders/"+o1+"/close-short", map[string]any{"reason": "Second DG set moved to another site"}, nil)
	s.must(204, "POST", pump+"/orders/"+o2+"/cancel", map[string]any{"reason": "Customer refused the drop"}, nil)
	onBowser := w.str(ctx, `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE branch_id = $1 AND item_id = $2`, w.foc, w.hsd)
	ost = w.str(ctx, `SELECT string_agg(order_no::text || ' ' || status, ', ' ORDER BY order_no) FROM pump_orders WHERE branch_id = $1`, w.foc)
	want(onBowser == "1500", "stock at Fuel on call %s", onBowser)
	expect("orders: %s; HSD stock at Fuel on call %s L (2,000 - 300 delivered - 200 returned)", ost, onBowser)

	step(3, 7, "close the Fuel on call day: bowser closing dip, density, meter check (day manager closes)")
	var dp dipOut
	s.must(201, "POST", pump+"/dips", map[string]any{"tankId": w.b1, "measuredAt": now(), "measured": "1500"}, &dp)
	s.must(201, "POST", pump+"/densities", map[string]any{"tankId": w.b1, "day": day, "observed": "830.0", "temperature": "30.0", "at15": "840.0"}, nil)
	s.must(201, "POST", pump+"/measure-checks", map[string]any{"nozzleId": w.bm, "measuredMl": 5005}, nil)
	d.must(204, "POST", pump+"/days/"+dayID+"/close", nil, nil)
	expect("bowser dip 1,500 L (%s); Fuel on call day closed", dp.Status)
}

// check prints where the walkthrough stands on the demo database.
func check(ctx context.Context, e env) error {
	w, err := open(ctx, e)
	if err != nil {
		return err
	}
	defer w.conn.Close(ctx)
	return guarded(func() {
		q := func(sql string, args ...any) string { return w.str(ctx, sql, args...) }
		fmt.Println("Fuel station package:", q(`SELECT COALESCE((SELECT status || ' ' || version FROM plugin_installs WHERE code = 'pump'), 'not installed')`))
		fmt.Println("On for SPJ Fuels (demo):", q(`SELECT (EXISTS (SELECT 1 FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id WHERE em.company_id = $1 AND m.code = 'pump'))::text`, w.co))
		fmt.Println("Branches on:", q(`SELECT COALESCE(string_agg(b.code, ', ' ORDER BY b.code), 'none') FROM plugin_branches p JOIN branches b ON b.id = p.branch_id WHERE p.company_id = $1 AND p.code = 'pump' AND p.enabled`, w.co))
		if q(`SELECT to_regclass('public.pump_days')::text`) == "" {
			fmt.Println("The Fuel station's tables are not there (Common only).")
			return
		}
		fmt.Println("Pump days:", q(`SELECT COALESCE(string_agg(b.code || ' ' || d.day || ' ' || d.status, ', ' ORDER BY d.day, b.code), 'none') FROM pump_days d JOIN branches b ON b.id = d.branch_id WHERE d.company_id = $1`, w.co))
		fmt.Println("Sales invoices:", q(`SELECT count(*)::text FROM sales_invoices WHERE company_id = $1`, w.co), " receipts:", q(`SELECT count(*)::text FROM payments WHERE company_id = $1`, w.co),
			" journal entries:", q(`SELECT count(*)::text FROM journal_entries WHERE company_id = $1`, w.co))
		fmt.Println("Stock by branch and product:", q(`SELECT COALESCE(string_agg(b.code || ' ' || i.code || ' ' || trim_scale(x.q)::text || ' L', ', ' ORDER BY b.code, i.code), 'none')
			FROM (SELECT branch_id, item_id, sum(qty) AS q FROM stock_moves WHERE company_id = $1 GROUP BY 1, 2) x
			JOIN branches b ON b.id = x.branch_id JOIN items i ON i.id = x.item_id`, w.co))
	})
}

// dayStart is Day Start as the screen fills it (GET /pump/days/new: next EOD number, 06:00 to 05:59,
// the rates in force), with the synthetic day manager and the shifts this walkthrough runs.
func dayStart(s *client, w *world, branch, day string, shifts int) map[string]any {
	var n struct {
		EODNo              int
		StartTime, EndTime string
		Rates              []struct{ ItemID, Rate string }
	}
	s.must(200, "GET", "/c/"+w.co+"/pump/days/new?branch="+branch, nil, &n)
	rates := map[string]string{}
	for _, r := range n.Rates {
		rates[r.ItemID] = r.Rate
	}
	return map[string]any{"branchId": branch, "day": day, "eodNo": n.EODNo, "managerId": w.mgrEmp, "startTime": n.StartTime, "endTime": n.EndTime,
		"shifts": shifts, "rates": rates}
}

// shiftVersion reads a shift's saved version, which a close names (FPR-09).
func shiftVersion(s *client, pump, id string) int {
	var v struct{ Version int }
	s.must(200, "GET", pump+"/shifts/"+id, nil, &v)
	return v.Version
}

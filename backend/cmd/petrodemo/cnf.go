package main

// Warehouse (CNF) walkthrough on the same synthetic demo database (local draft, not pushed; Rajan,
// 29 Dec). A synthetic C&F agent keeps a fertiliser principal's goods in two godowns and sends them to
// the principal's dealers against its sale orders: gate pass (no stock), lifting certificate (book stock
// out), packing slip (physical stock out). The run leaves on purpose one truck with the certificate cut
// and the goods still in the godown, and one truck loaded with no certificate yet, so the reconciliation
// has both kinds to show; then a godown count and the fee bill. Steps:
//
//	petrodemo -env .env.petrodemo cnfstage   the warehouse company SPJW, its branch WHR1 and the in-charge
//	(install Warehouse (CNF), run api -release, switch it on for SPJW and at WHR1)
//	petrodemo -env .env.petrodemo cnfplay    masters, receipts, orders, gate passes, the drift, a count and the bill
//
// Fees and quantities are Duet's demo assumptions (docs/handoffs/CNF-DEMO.md), not real ones.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/auth"
	"spjerp/internal/seed"
)

const (
	cnfCompany = "SPJW"
	cnfBranch  = "WHR1"
)

var cnfRoles = []roleDef{
	{"WH_INCHARGE", "Warehouse in-charge", "Receives principals' goods, issues gate passes, lifting certificates and packing slips, and bills the fee (demo).", []string{
		"cnf.%:*", "sales.%:VIEW,READ,PRINT", "finance.%:VIEW,READ", "inventory.item:VIEW,READ", "reports.%:VIEW,READ,DOWNLOAD"}},
	{"WH_GATE", "Warehouse gate clerk", "Enters the principal's orders and issues gate passes; no stock vouchers (demo).", []string{"cnf.order:VIEW,CREATE", "cnf.setup:VIEW"}},
}

func cnfStage(ctx context.Context, e env) error {
	conn, err := pgx.Connect(ctx, e.db)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	var group uuid.UUID
	if err := conn.QueryRow(ctx, `SELECT group_id FROM demo_installations LIMIT 1`).Scan(&group); err != nil {
		return fmt.Errorf("the Common demo seed is not there (run api -release with SEED_DEMO=true first): %w", err)
	}
	var have bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM companies WHERE group_id = $1 AND code = $2)`, group, cnfCompany).Scan(&have); err != nil {
		return err
	}
	if have {
		fmt.Println("The synthetic warehouse company is already staged; nothing changed.")
		return nil
	}
	hash, err := auth.HashPassword(seed.DemoPassword)
	if err != nil {
		return err
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // committed below
	cat, sub, typ, co, loc, br := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	modules := []string{"admin", "masters", "finance", "sales", "purchase", "inventory", "hr", "payroll", "reports"}
	steps := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'WAREHOUSING_DEMO', 'Warehousing (demo)')`, []any{cat, group}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'CNF_DEMO', 'Clearing and forwarding (demo)')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'CNF_AGENT_DEMO', 'C&F agent (demo)')`, []any{typ, sub}},
		{`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code = ANY($2)`, []any{cat, modules}},
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id)
			VALUES ($1, $2, $3, 'SPJ Warehousing Demo Private Limited', 'SPJ Warehouse (demo)', 'INR', 4, $4)`, []any{co, group, cnfCompany, gstin("20", 7301)}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{co, typ}},
		{`INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
			SELECT gen_random_uuid(), $1, lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0'), make_date(y, 4, 1), make_date(y + 1, 3, 31)
			  FROM generate_series(2025, CASE WHEN extract(month FROM current_date) < 4 THEN extract(year FROM current_date)::int - 1
			       ELSE extract(year FROM current_date)::int END) AS y`, []any{co}},
		{`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, $4, 'Demo C&F warehouse')`, []any{loc, group, co, cnfBranch}},
		{`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Demo C&F warehouse', 'branch', '{"state":"Jharkhand","city":"Synthetic town"}'::jsonb)`, []any{br, co, loc, cnfBranch}},
		{`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, []any{br, co, typ}},
		{`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = ANY($2)`, []any{co, modules}},
	}
	for _, r := range cnfRoles {
		role, uid := uuid.New(), uuid.New()
		email := map[string]string{"WH_INCHARGE": "wh.incharge@spj.local", "WH_GATE": "wh.gate@spj.local"}[r.code]
		steps = append(steps,
			struct {
				q    string
				args []any
			}{`INSERT INTO roles (id, group_id, code, name, description, is_system) VALUES ($1, $2, $3, $4, $5, false)`, []any{role, group, r.code, r.name, r.desc}},
			struct {
				q    string
				args []any
			}{`INSERT INTO users (id, email, full_name, password_hash, is_super_admin, must_change_password) VALUES ($1, $2, $3, $4, false, false)`, []any{uid, email, "Synthetic " + r.name, hash}},
			struct {
				q    string
				args []any
			}{`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, []any{uuid.New(), uid, role, co}})
	}
	for _, s := range steps {
		if _, err := tx.Exec(ctx, s.q, s.args...); err != nil {
			return fmt.Errorf("%w\n%s", err, s.q)
		}
	}
	if err := grantCNFPerms(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Printf("Staged: company %s (SPJ Warehouse (demo)) with branch %s (Demo C&F warehouse), Warehouse (CNF) not installed.\n", cnfCompany, cnfBranch)
	fmt.Println("Users (password as the Common demo users): wh.incharge@spj.local (in-charge), wh.gate@spj.local (gate clerk)")
	return nil
}

func grantCNFPerms(ctx context.Context, tx pgx.Tx) error {
	saved, savedRead := demoRoles, demoReadGrants
	demoRoles = cnfRoles
	demoReadGrants = []roleDef{{code: "AUDITOR", perms: []string{"cnf.%:VIEW"}}}
	defer func() { demoRoles, demoReadGrants = saved, savedRead }()
	return grantRolePerms(ctx, tx)
}

func cnfPlay(ctx context.Context, e env) error {
	conn, err := pgx.Connect(ctx, e.db)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	var co, br string
	if err := conn.QueryRow(ctx, `SELECT c.id::text, b.id::text FROM companies c JOIN branches b ON b.company_id = c.id AND b.code = $2
		WHERE c.code = $1 AND c.group_id IN (SELECT group_id FROM demo_installations)`, cnfCompany, cnfBranch).Scan(&co, &br); err != nil {
		return fmt.Errorf("the synthetic warehouse company is not staged (run petrodemo cnfstage): %w", err)
	}
	var ready bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plugin_installs WHERE code = 'cnf' AND status = 'installed')
		AND EXISTS (SELECT 1 FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id WHERE em.company_id = $1 AND m.code = 'cnf')
		AND EXISTS (SELECT 1 FROM plugin_branches WHERE company_id = $1 AND code = 'cnf' AND enabled)`, co).Scan(&ready); err != nil {
		return err
	}
	if !ready {
		return errors.New("first install Warehouse (CNF), run api -release, and switch it on for SPJ Warehouse (demo) and at WHR1")
	}
	var gateUser string
	if err := conn.QueryRow(ctx, `SELECT id::text FROM users WHERE email = 'wh.gate@spj.local'`).Scan(&gateUser); err != nil {
		return fmt.Errorf("the gate clerk is not staged (run petrodemo cnfstage): %w", err)
	}
	var played bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cnf_receipts WHERE company_id = $1)`, co).Scan(&played); err != nil {
		return err
	}
	if played {
		fmt.Println("The Warehouse walkthrough is already played; nothing changed.")
		return nil
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	if err := grantCNFPerms(ctx, tx); err != nil {
		tx.Rollback(ctx) //nolint:errcheck // failed already
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return guarded(func() {
		adm, err := login(e, "admin@spj.local")
		if err != nil {
			fail(err)
		}
		in, err := login(e, "wh.incharge@spj.local")
		if err != nil {
			fail(err)
		}
		gate, err := login(e, "wh.gate@spj.local")
		if err != nil {
			fail(err)
		}
		base := "/c/" + co
		cb := base + "/cnf"
		d := func(n int) string { return time.Now().In(ist()).AddDate(0, 0, n).Format("2006-01-02") }

		step(1, 1, "Masters: the principal (billed through its party ledger), two godowns, three products, three dealers and the fee")
		addr := map[string]string{"line1": "Synthetic road", "city": "Synthetic town", "postalCode": "825001"}
		cust := adm.id(201, "POST", base+"/sales/customers", map[string]any{"code": "PFERT", "name": "Synthetic Fertilisers Limited", "stateCode": "20",
			"gstin": "20AAACF5678C1Z1", "address": addr, "creditDays": 30})
		fee := adm.id(201, "POST", base+"/inventory/items", map[string]any{"code": "CFFEE", "name": "C&F handling service", "kind": "service", "hsn": "996729",
			"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "18", "reorderLevel": "0"})
		pr := adm.id(201, "POST", cb+"/principals", map[string]any{"code": "SFL", "name": "Synthetic Fertilisers Ltd", "customerId": cust})
		g1 := adm.id(201, "POST", cb+"/godowns", map[string]any{"branchId": br, "code": "G1", "name": "Synthetic godown 1", "capacityMt": "3000"})
		g2 := adm.id(201, "POST", cb+"/godowns", map[string]any{"branchId": br, "code": "G2", "name": "Synthetic godown 2", "capacityMt": "1500"})
		// The gate clerk works godown 1 only; the in-charge (masters right) works both.
		adm.must(204, "PUT", cb+"/godowns/"+g1+"/staff", map[string]any{"userIds": []string{gateUser}}, nil)
		prod := func(code, name, bag string) string {
			return adm.id(201, "POST", cb+"/products", map[string]any{"principalId": pr, "code": code, "name": name, "bagKg": bag})
		}
		urea, dap, mop := prod("UREA45", "Urea 45 kg (synthetic)", "45"), prod("DAP50", "DAP 50 kg (synthetic)", "50"), prod("MOP50", "MOP 50 kg (synthetic)", "50")
		party := func(code, name, place string) string {
			return adm.id(201, "POST", cb+"/parties", map[string]any{"principalId": pr, "code": code, "name": name, "place": place})
		}
		p1, p2, p3 := party("DLR1", "Synthetic Krishi Kendra", "Synthetic town"), party("DLR2", "Synthetic Agro Traders", "Synthetic village"), party("DLR3", "Synthetic Kisan Store", "Synthetic block")
		adm.must(201, "POST", cb+"/agreements", map[string]any{"branchId": br, "principalId": pr, "validFrom": d(-20), "receiptRate": "35", "dispatchRate": "55", "itemId": fee}, nil)
		expect("principal SFL, godowns G1 (gate clerk assigned) and G2, fee Rs 35 a tonne received and Rs 55 a tonne dispatched")

		step(1, 2, "Stock in: what the H&T trucks and the principal's own trucks brought, counted and signed")
		rc := func(g, p, day, qty string, bags int, src string) string {
			var out struct{ ReceiptNo string }
			in.must(201, "POST", cb+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": p, "receiptDate": day, "quantity": qty, "bags": bags,
				"source": src, "receivedBy": "Synthetic in-charge"}, &out)
			return out.ReceiptNo
		}
		rc(g1, urea, d(-10), "450", 10000, "H&T rake 1 (synthetic), challans CH-1 to CH-15")
		rc(g1, dap, d(-9), "300", 6000, "H&T rake 2 (synthetic), challans CH-16 to CH-25")
		rc(g2, mop, d(-8), "100", 2000, "Principal's transfer note STN-SYN-7")
		expect("urea 450 MT and DAP 300 MT in G1, MOP 100 MT in G2: book and physical stock equal")

		step(1, 3, "The principal's sale orders; the gate clerk issues gate passes (no stock moves)")
		order := func(no string, p, prd, qty string) string {
			return gate.id(201, "POST", cb+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": no, "orderDate": d(-7), "partyId": p, "productId": prd, "quantity": qty, "validTill": d(20)})
		}
		o1, o2, o3 := order("SO-SYN-101", p1, urea, "60"), order("SO-SYN-102", p2, urea, "40"), order("SO-SYN-103", p3, dap, "50")
		gp := func(o, g, truck, qty string) string {
			return gate.id(201, "POST", cb+"/gate-passes", map[string]any{"orderId": o, "godownId": g, "gpDate": d(-6), "truckNo": truck, "quantity": qty})
		}
		gpA, gpB := gp(o1, g1, "JH02SY1001", "30"), gp(o1, g1, "JH02SY1002", "30")
		gpC, gpD := gp(o2, g1, "BR26SY2001", "40"), gp(o3, g1, "JH10SY3001", "25")
		if _, err := gate.do(403, "POST", cb+"/gate-passes/"+gpA+"/liftings", map[string]any{"lcDate": d(-5), "quantity": "30"}); err != nil {
			fail(err)
		}
		if _, err := gate.do(422, "POST", cb+"/gate-passes", map[string]any{"orderId": o3, "godownId": g2, "gpDate": d(-6), "truckNo": "X", "quantity": "1"}); err != nil {
			fail(err)
		}
		expect("4 gate passes issued; the gate clerk cannot issue a lifting certificate (no stock right) or a gate pass at G2 (not assigned)")

		step(1, 4, "Lifting certificates and packing slips: two trucks complete, two left drifting on purpose")
		lc := func(g, qty, inv string) {
			in.must(201, "POST", cb+"/gate-passes/"+g+"/liftings", map[string]any{"lcDate": d(-5), "quantity": qty, "invoiceNo": inv}, nil)
		}
		ps := func(g, qty string) {
			in.must(201, "POST", cb+"/gate-passes/"+g+"/packing-slips", map[string]any{"psDate": d(-5), "quantity": qty, "loadedBy": "Synthetic loading gang"}, nil)
		}
		lc(gpA, "30", "SFL-INV-1")
		ps(gpA, "30")
		lc(gpD, "25", "SFL-INV-4")
		ps(gpD, "25")
		lc(gpB, "30", "SFL-INV-2") // certificate cut, goods still lying in G1
		ps(gpC, "40")              // goods loaded and gone, certificate not yet issued
		var rec struct {
			GatePasses []struct{ GpNo, Pending, Difference string }
			Stock      []struct{ Product, Difference, ByGatePasses string }
		}
		in.must(200, "GET", cb+"/reports/reconciliation?branch="+br, nil, &rec)
		want(len(rec.GatePasses) == 2, "two gate passes in the reconciliation, got %+v", rec.GatePasses)
		expect("reconciliation: %s %s pending %s MT, %s %s pending %s MT", rec.GatePasses[0].GpNo, rec.GatePasses[0].Pending, rec.GatePasses[0].Difference,
			rec.GatePasses[1].GpNo, rec.GatePasses[1].Pending, rec.GatePasses[1].Difference)

		step(1, 5, "The limits hold: a certificate past the gate pass, a gate pass past the order")
		if b, err := in.do(422, "POST", cb+"/gate-passes/"+gpB+"/liftings", map[string]any{"lcDate": d(-4), "quantity": "1"}); err != nil {
			fail(err)
		} else {
			expect("refused: %s", firstMessage(b))
		}
		if b, err := gate.do(422, "POST", cb+"/gate-passes", map[string]any{"orderId": o1, "godownId": g1, "gpDate": d(-4), "truckNo": "X", "quantity": "1"}); err != nil {
			fail(err)
		} else {
			expect("refused: %s", firstMessage(b))
		}

		step(1, 6, "A godown count: G2 MOP 0.5 MT short (burst bags), approved with a reason, physical stock only")
		in.must(201, "POST", cb+"/adjustments", map[string]any{"branchId": br, "godownId": g2, "principalId": pr, "productId": mop, "adjDate": d(-3), "side": "physical",
			"kind": "shortage", "quantity": "0.5", "bags": 10, "reason": "10 burst bags found in the synthetic count"}, nil)
		expect("MOP physical 99.500 MT against book 100.000 MT, shown as a count adjustment")

		step(1, 7, "The fee bill for the period: receipts at Rs 35 a tonne, lifting certificates at Rs 55 a tonne, GST 18%")
		var bill struct{ InvoiceNo, Total string }
		in.must(201, "POST", cb+"/bills", map[string]any{"branchId": br, "principalId": pr, "periodFrom": d(-20), "periodTo": d(0)}, &bill)
		expect("fee invoice %s posted, total Rs %s; a second bill for the same days has nothing left to bill", bill.InvoiceNo, bill.Total)

		step(1, 8, "Warehouse Sale Order: three order types, two bag sizes on one order, a charged partial gate pass, then LC, packing slip and delivery challan with different balances")
		cash := adm.id(201, "POST", base+"/finance/accounts", map[string]any{"code": "GPCASH", "name": "Gate pass cash (synthetic)", "group": "cash_bank"})
		adm.must(204, "PUT", cb+"/godowns/"+g1+"/issue-ledgers", map[string]any{"cashAccountId": cash}, nil)
		adm.must(201, "POST", cb+"/gp-rates", map[string]any{"godownId": g1, "productId": urea, "validFrom": d(-20), "rate": "2.50"}, nil)
		tr := adm.id(201, "POST", cb+"/transporters", map[string]any{"branchId": br, "code": "SWT", "name": "Synthetic Warehouse Transport", "mobile": "9123456780"})
		adm.must(201, "POST", cb+"/trucks", map[string]any{"transporterId": tr, "truckNo": "JH02SW1234"}, nil)
		off := adm.id(201, "POST", cb+"/transporters", map[string]any{"branchId": br, "code": "OLD", "name": "Synthetic closed carrier"})
		adm.must(204, "PUT", cb+"/masters/transporters/"+off+"/active", map[string]any{"active": false}, nil)
		typed := func(code, name, typ, state, district, block, fo string) string {
			return adm.id(201, "POST", cb+"/parties", map[string]any{"principalId": pr, "code": code, "name": name, "partyType": typ, "address": "1 Synthetic Road, " + district,
				"email": strings.ToLower(code) + "@example.invalid", "mobile": "9000000101", "state": state, "district": district, "block": block, "foArea": fo})
		}
		firm := typed("RF1", "Synthetic Ranchi Agro Firm", "registered_firm", "Jharkhand", "Ranchi", "Kanke", "Ranchi FO")
		whp := typed("WP1", "Synthetic Daltonganj Warehouse", "warehouse_party", "Jharkhand", "Palamu", "Daltonganj", "Palamu FO")
		typed("WP2", "Synthetic Gaya Warehouse", "warehouse_party", "Bihar", "Gaya", "Bodh Gaya", "Gaya FO")
		dist := typed("DP1", "Synthetic Garhwa Distributor", "distribution_party", "Jharkhand", "Garhwa", "Garhwa", "Palamu FO")
		closed := typed("RF9", "Synthetic Closed Firm", "registered_firm", "Jharkhand", "Ranchi", "Ratu", "Ranchi FO")
		adm.must(204, "PUT", cb+"/masters/parties/"+closed+"/active", map[string]any{"active": false}, nil)
		so := func(typ string, recon bool, no string) string {
			return in.id(201, "POST", cb+"/sale-orders", map[string]any{"branchId": br, "principalId": pr, "godownId": g1, "receivedDate": d(-2), "orderType": typ,
				"reconApplicable": recon, "orderNo": no, "orderDate": d(-3), "invoiceNo": "SFL-CI-" + no, "invoiceDate": d(-3), "partyId": firm})
		}
		do1 := so("delivery_order", true, "DO-SYN-301")
		so("manual_release", false, "MR-SYN-302")
		so("stock_transfer", true, "STO-SYN-303")
		lu := in.id(201, "POST", cb+"/sale-orders/"+do1+"/lines", map[string]any{"productId": urea, "batchDate": d(-2), "godownId": g1, "quantity": "400"})
		in.must(201, "POST", cb+"/sale-orders/"+do1+"/lines", map[string]any{"productId": dap, "batchDate": d(-2), "godownId": g1, "quantity": "100"}, nil)
		tp := map[string]any{"source": "warehouse", "transporterId": tr, "truckMode": "manual", "truckNo": "JH02SW5678", "driverName": "Synthetic driver", "driverMobile": "9876543210",
			"receivedBy": "Synthetic receiver", "receiverMobile": "9876501234"}
		gpS := in.id(201, "POST", cb+"/sale-orders/"+do1+"/gate-passes", map[string]any{"lineId": lu, "docNo": "GP-SYN-301", "gpDate": d(-1), "quantity": "250", "remarks": "First truck",
			"transport": tp, "charge": map[string]any{"issueMode": "cash", "mailReceipt": "20", "ewayReceipt": "30", "discount": "10", "remarks": "Synthetic receipt"}})
		in.must(201, "POST", cb+"/gate-passes/"+gpS+"/liftings", map[string]any{"lcDate": d(0), "unitQuantity": "150", "docNo": "LC-SYN-301", "transport": tp}, nil)
		in.must(201, "POST", cb+"/gate-passes/"+gpS+"/packing-slips", map[string]any{"psDate": d(0), "quantity": "4.5", "bags": 100, "loadedBy": "Synthetic loading gang"}, nil)
		in.must(201, "POST", cb+"/gate-passes/"+gpS+"/challans", map[string]any{"docNo": "DC-SYN-301", "dcDate": d(0), "quantity": "60", "consigneeId": whp, "consignorId": dist,
			"remarks": "Part load", "transport": tp}, nil)
		expect("DO-SYN-301: urea 400 Bag + DAP 100 Bag; GP-SYN-301 250 Bag (charge Rs 665), LC 150 Bag, packing slip 100 Bag, DC 60 Bag; MR-SYN-302 and STO-SYN-303 waiting for lines")

		fmt.Println("\nOpen the screens as wh.incharge@spj.local: Business operations > Warehouse reports > Book vs physical shows the two trucks to finish.")
		fmt.Println("Business operations > Warehousing Sale Order > Sale Order Records: open DO-SYN-301 for its Gate Pass, Lift Certificate, Delivery Challan and Reconciliation.")
	})
}

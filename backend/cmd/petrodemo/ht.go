package main

// Handling & Transporting (H&T) walkthrough on the same synthetic demo database (local demo, not
// pushed; Rajan, 28 Dec). A second synthetic company runs a rake siding: vendors' rakes are unloaded
// Direct (wagon to truck) or Indirect (dumped on the platform, then loaded), trucks carry the goods
// to a warehouse (custody stays with us) or to the vendor's party, and the vendor is billed for the
// service only. Steps:
//
//	petrodemo -env .env.petrodemo htstage   the H&T company SPJH, its branch HTR1 and the H&T supervisor
//	(install H&T, run api -release, switch it on for SPJH and at HTR1)
//	petrodemo -env .env.petrodemo htplay    masters, two vendors' rakes, bills, gang wages and a delivery
//
// Rates and units are Duet's demo assumptions (docs/handoffs/HANDLING-DEMO.md), not real ones.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/auth"
	"spjerp/internal/seed"
)

const (
	htCompany = "SPJH"
	htBranch  = "HTR1"
)

var htRoles = []roleDef{
	{"HT_SUPERVISOR", "H&T supervisor", "Runs rakes, gangs, trucks, custody, bills and wages at a rake siding (demo).", []string{
		"handling.%:*", "sales.%:VIEW,READ,PRINT", "finance.%:VIEW,READ", "inventory.item:VIEW,READ", "reports.%:VIEW,READ,DOWNLOAD"}},
}

func htStage(ctx context.Context, e env) error {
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
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM companies WHERE group_id = $1 AND code = $2)`, group, htCompany).Scan(&have); err != nil {
		return err
	}
	if have {
		fmt.Println("The synthetic H&T company is already staged; nothing changed.")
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
	cat, sub, typ, co, loc, br, role, uid := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	modules := []string{"admin", "masters", "finance", "sales", "purchase", "inventory", "hr", "payroll", "reports"}
	steps := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'LOGISTICS_DEMO', 'Logistics services (demo)')`, []any{cat, group}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'HT_DEMO', 'Handling and transporting (demo)')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'RAKE_HANDLING_DEMO', 'Rake handling (demo)')`, []any{typ, sub}},
		{`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code = ANY($2)`, []any{cat, modules}},
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id)
			VALUES ($1, $2, $3, 'SPJ Handling and Transport Demo Private Limited', 'SPJ H&T (demo)', 'INR', 4, $4)`, []any{co, group, htCompany, gstin("20", 7201)}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{co, typ}},
		{`INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
			SELECT gen_random_uuid(), $1, lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0'), make_date(y, 4, 1), make_date(y + 1, 3, 31)
			  FROM generate_series(2025, CASE WHEN extract(month FROM current_date) < 4 THEN extract(year FROM current_date)::int - 1
			       ELSE extract(year FROM current_date)::int END) AS y`, []any{co}},
		{`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, $4, 'Demo rake siding')`, []any{loc, group, co, htBranch}},
		{`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Demo rake siding', 'branch', '{"state":"Jharkhand","city":"Synthetic town"}'::jsonb)`, []any{br, co, loc, htBranch}},
		{`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, []any{br, co, typ}},
		{`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = ANY($2)`, []any{co, modules}},
		{`INSERT INTO roles (id, group_id, code, name, description, is_system) VALUES ($1, $2, $3, $4, $5, false)`, []any{role, group, htRoles[0].code, htRoles[0].name, htRoles[0].desc}},
		{`INSERT INTO users (id, email, full_name, password_hash, is_super_admin, must_change_password) VALUES ($1, 'ht.supervisor@spj.local', 'Synthetic H&T supervisor', $2, false, false)`, []any{uid, hash}},
		{`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, []any{uuid.New(), uid, role, co}},
	}
	for _, s := range steps {
		if _, err := tx.Exec(ctx, s.q, s.args...); err != nil {
			return fmt.Errorf("%w\n%s", err, s.q)
		}
	}
	if err := grantHTPerms(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Printf("Staged: company %s (SPJ H&T (demo)) with branch %s (Demo rake siding), H&T not installed.\n", htCompany, htBranch)
	fmt.Println("User (password as the Common demo users): ht.supervisor@spj.local (H&T supervisor)")
	return nil
}

func grantHTPerms(ctx context.Context, tx pgx.Tx) error {
	saved, savedRead := demoRoles, demoReadGrants
	demoRoles = htRoles
	// The seed's auditor reads H&T too, in the demo group only.
	demoReadGrants = []roleDef{{code: "AUDITOR", perms: []string{"handling.%:VIEW"}}}
	defer func() { demoRoles, demoReadGrants = saved, savedRead }()
	return grantRolePerms(ctx, tx)
}

func htPlay(ctx context.Context, e env) error {
	conn, err := pgx.Connect(ctx, e.db)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	var co, br string
	if err := conn.QueryRow(ctx, `SELECT c.id::text, b.id::text FROM companies c JOIN branches b ON b.company_id = c.id AND b.code = $2
		WHERE c.code = $1 AND c.group_id IN (SELECT group_id FROM demo_installations)`, htCompany, htBranch).Scan(&co, &br); err != nil {
		return fmt.Errorf("the synthetic H&T company is not staged (run petrodemo htstage): %w", err)
	}
	var ready bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plugin_installs WHERE code = 'handling' AND status = 'installed')
		AND EXISTS (SELECT 1 FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id WHERE em.company_id = $1 AND m.code = 'handling')
		AND EXISTS (SELECT 1 FROM plugin_branches WHERE company_id = $1 AND code = 'handling' AND enabled)`, co).Scan(&ready); err != nil {
		return err
	}
	if !ready {
		return errors.New("first install H&T, run api -release, and switch it on for SPJ H&T (demo) and at HTR1")
	}
	var played bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM handling_jobs WHERE company_id = $1)`, co).Scan(&played); err != nil {
		return err
	}
	if played {
		fmt.Println("The H&T walkthrough is already played; nothing changed.")
		return nil
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	if err := grantHTPerms(ctx, tx); err != nil {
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
		sup, err := login(e, "ht.supervisor@spj.local")
		if err != nil {
			fail(err)
		}
		base := "/c/" + co
		hb := base + "/handling"
		day, yday := today(), yesterday()
		// Common masters: two vendors (customers) and the service items the bill uses.
		addr := map[string]string{"line1": "Synthetic road", "city": "Synthetic town", "postalCode": "825001"}
		vendor := func(code, name, state, gstin string) string {
			return adm.id(201, "POST", base+"/sales/customers", map[string]any{"code": code, "name": name, "stateCode": state, "gstin": gstin, "address": addr, "creditDays": 15})
		}
		v1 := vendor("VFERT", "Synthetic fertiliser company", "20", "20AAACF5678C1Z1")
		v2 := vendor("VCEM", "Synthetic cement company", "10", "10AAACS1234B1ZF")
		svcItem := func(code, name string) string {
			return adm.id(201, "POST", base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": "service", "hsn": "996719",
				"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "18", "reorderLevel": "0"})
		}
		unlItem, trnItem := svcItem("HUNL", "Rake handling service"), svcItem("HTRN", "Goods transport service")
		// Expense items for the bills H&T books itself, and the party ledgers they go to.
		expItem := func(code, name, sac string) string {
			return adm.id(201, "POST", base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": "service", "hsn": sac,
				"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "0", "reorderLevel": "0"})
		}
		labItem, hireItem := expItem("XLAB", "Labour charges (gangs)", "998519"), expItem("XHIRE", "Truck hire", "996791")
		demItem, whfItem := expItem("XDEM", "Railway demurrage", "996719"), expItem("XWHF", "Railway wharfage", "996719")
		party := func(code, name string) string {
			return adm.id(201, "POST", base+"/purchase/suppliers", map[string]any{"code": code, "name": name, "stateCode": "20", "address": addr, "creditDays": 7})
		}
		pG1, pG2, pG3 := party("SGA", "Synthetic sardar A (Gang 1)"), party("SGB", "Synthetic sardar B (Gang 2)"), party("SGC", "Synthetic sardar C (Gang 3)")
		pTr, pOwn, pRly := party("SLT", "Synthetic local transporter"), party("SOWN", "Synthetic truck owner"), party("SRLY", "Synthetic railway (goods shed)")
		// H&T masters.
		svc := func(code, name, kind, item string) string {
			return adm.id(201, "POST", hb+"/services", map[string]any{"code": code, "name": name, "kind": kind, "itemId": item})
		}
		sD, sI, sT := svc("UNL-D", "Direct unloading", "direct", unlItem), svc("UNL-I", "Indirect unloading", "indirect", unlItem), svc("TRN", "Transport", "transport", trnItem)
		storItem := svcItem("HSTO", "Warehousing of goods")
		sStitch, sStor := svc("STITCH", "Bag stitching", "other", unlItem), svc("STOR", "Storage in custody", "storage", storItem)
		// Warehouse services, billed apart from the rake: loading out of the warehouse, and transport from there to the party.
		sWL, sWT := svc("WH-LOAD", "Warehouse loading", "wh_loading", unlItem), svc("WH-TRN", "Warehouse to party transport", "wh_transport", trnItem)
		site := func(code, name, kind string) string {
			body := map[string]any{"branchId": br, "code": code, "name": name, "kind": kind}
			if kind != "rake_point" {
				body["capacityMt"] = "500" // synthetic room, so trucks are not sent beyond it
			}
			return adm.id(201, "POST", hb+"/sites", body)
		}
		// The railway's free time to unload: 9 hours at the goods shed, 7 at the private siding.
		rpt := func(code, name string, free int) string {
			return adm.id(201, "POST", hb+"/sites", map[string]any{"branchId": br, "code": code, "name": name, "kind": "rake_point", "railwayFreeHours": free})
		}
		rp1, rp2 := rpt("RP1", "Synthetic goods shed", 9), rpt("RP2", "Synthetic private siding", 7)
		wh1, gd1 := site("WH1", "Synthetic warehouse", "warehouse"), site("GD1", "Synthetic godown", "godown")
		gt := func(code, name string) string {
			return adm.id(201, "POST", hb+"/gang-types", map[string]any{"code": code, "name": name})
		}
		unload, loadT := gt("UNLOAD", "Unloading gang"), gt("LOADING", "Loading gang")
		gang := func(code, name, typ, leader, party string, n int) string {
			return adm.id(201, "POST", hb+"/gangs", map[string]any{"branchId": br, "code": code, "name": name, "gangTypeId": typ, "leader": leader, "supplierId": party, "headcount": n})
		}
		g1 := gang("G1", "Gang 1", unload, "Synthetic sardar A", pG1, 14)
		g2 := gang("G2", "Gang 2", unload, "Synthetic sardar B", pG2, 12)
		g3 := gang("G3", "Gang 3", loadT, "Synthetic sardar C", pG3, 10)
		lr := func(siteID, typ, op, basis, rate string) {
			adm.must(201, "POST", hb+"/labour-rates", map[string]any{"branchId": br, "siteId": siteID, "gangTypeId": typ, "operation": op, "basis": basis, "rate": rate, "validFrom": yday}, nil)
		}
		// The goods shed pays a tonne; the private siding pays Indirect a bag.
		lr("", unload, "direct", "MT", "40")
		lr("", unload, "indirect", "MT", "65")
		lr(rp2, unload, "indirect", "BAG", "1.50")
		lr("", loadT, "direct", "MT", "35")
		lr("", loadT, "indirect", "MT", "55")
		// Trucks: two of our own; one of the local transporter's at the rake point; one loaded direct from its owner.
		lt := adm.id(201, "POST", hb+"/transporters", map[string]any{"branchId": br, "code": "LT1", "name": "Synthetic local transporter", "phone": "9000000001", "supplierId": pTr,
			"gstMode": "rcm", "pan": "AAAFS1234T", "tdsDeclaredOn": day}) // a GTA under reverse charge; its 194C(6) declaration (synthetic)
		veh := func(no, kind, owner, transporter, party, cap string) string {
			return adm.id(201, "POST", hb+"/vehicles", map[string]any{"branchId": br, "vehicleNo": no, "kind": kind, "owner": owner, "transporterId": transporter, "supplierId": party, "capacity": cap,
				"insuranceUpto": "2027-03-31", "fitnessUpto": "2027-06-30", "permitUpto": "2027-12-31", "pucUpto": "2027-02-28"})
		}
		t1, t2 := veh("JH02AB1001", "own", "", "", "", "30"), veh("JH02AB1002", "own", "", "", "", "30")
		t3, t4 := veh("BR26GA7777", "transporter", "", lt, "", "32"), veh("JH03DR0001", "direct", "Synthetic truck owner", "", pOwn, "32")
		dist := func(from, toSite, place, km string) string {
			return adm.id(201, "POST", hb+"/distances", map[string]any{"branchId": br, "fromSiteId": from, "toSiteId": toSite, "toPlace": place, "km": km})
		}
		r1wh, r1gd, r1town := dist(rp1, wh1, "", "12"), dist(rp1, gd1, "", "6"), dist(rp1, "", "Synthetic market town", "80")
		r2wh := dist(rp2, wh1, "", "18")
		// Truck Rate Master: the local transporter Rs 6,000 a trip to the town; any hired truck Rs 50 a tonne to the warehouse or godown.
		trate := func(route, transporter, basis, rate string) {
			adm.must(201, "POST", hb+"/truck-rates", map[string]any{"branchId": br, "distanceId": route, "transporterId": transporter, "basis": basis, "rate": rate, "validFrom": yday}, nil)
		}
		trate(r1town, lt, "TRIP", "6000")
		trate(r1wh, "", "MT", "50")
		trate(r1gd, "", "MT", "40")
		trate(r2wh, "", "MT", "60")
		// Two vendors, two ways of billing: the fertiliser company pays a tonne and a tonne-km; the
		// cement company pays a bag for unloading and a trip for transport.
		c1 := adm.id(201, "POST", hb+"/contracts", map[string]any{"branchId": br, "customerId": v1, "code": "VFERT-26", "name": "Fertiliser handling 2026-27", "validFrom": yday, "freeHours": 9, "workOrderNo": "WO-SYN-FERT-01",
			"rates": []map[string]any{{"serviceId": sD, "basis": "MT", "clientRate": "120"}, {"serviceId": sI, "basis": "MT", "clientRate": "175"}, {"serviceId": sT, "basis": "MTKM", "clientRate": "3.50"},
				{"serviceId": sStitch, "basis": "NOS", "clientRate": "2"}, {"serviceId": sStor, "basis": "MTDAY", "clientRate": "2.50"},
				{"serviceId": sWL, "basis": "MT", "clientRate": "25"}, {"serviceId": sWT, "basis": "MTKM", "clientRate": "4"}}})
		c2 := adm.id(201, "POST", hb+"/contracts", map[string]any{"branchId": br, "customerId": v2, "code": "VCEM-26", "name": "Cement handling 2026-27", "validFrom": yday, "freeHours": 7, "transportGst": "rcm",
			"rates": []map[string]any{{"serviceId": sD, "basis": "BAG", "clientRate": "3"}, {"serviceId": sI, "basis": "BAG", "clientRate": "4.50"}, {"serviceId": sT, "basis": "TRIP", "clientRate": "1800"}}})
		adm.must(204, "PUT", hb+"/branches/"+br, map[string]any{"labourItemId": labItem, "hireItemId": hireItem, "demurrageItemId": demItem, "wharfageItemId": whfItem, "railwaySupplierId": pRly}, nil)

		// Rake 1: fertiliser at the goods shed. W1 Urea Direct; W2 DAP Indirect.
		placed := time.Now().Add(-10 * time.Hour).UTC().Format(time.RFC3339)
		type rake struct {
			Wagons        []struct{ ID, WagonNo string }
			Amount, Wages string
			Problems      []string
		}
		openRake := func(c, rp, rr string, wagons []map[string]any) (string, rake) {
			id := sup.id(201, "POST", hb+"/jobs", map[string]any{"branchId": br, "contractId": c, "siteId": rp, "rrNo": rr, "placedAt": placed, "wagons": wagons})
			var r rake
			sup.must(200, "GET", hb+"/jobs/"+id, nil, &r)
			return id, r
		}
		j1, r1 := openRake(c1, rp1, "RR-SYN-1001", []map[string]any{{"wagonNo": "BCN-101", "goods": "Urea", "rrQty": "62", "rrBags": 1240}, {"wagonNo": "BCN-102", "goods": "DAP", "rrQty": "60", "rrBags": 1200}})
		un := func(job, wagon, g, op, qty string, bags, damaged int) {
			sup.must(201, "POST", hb+"/jobs/"+job+"/unloads", map[string]any{"wagonId": wagon, "gangId": g, "operation": op, "workDate": day, "quantity": qty, "bags": bags, "damagedBags": damaged}, nil)
		}
		eway := 100000000010
		ld := func(job, src, goods, qty string, bags int, veh, toKind, godown, party, route string) {
			eway++ // every truck carries the vendor's goods value and its own e-way bill
			sup.must(201, "POST", hb+"/jobs/"+job+"/loads", map[string]any{"loadDate": day, "vehicleId": veh, "goods": goods, "source": src, "quantity": qty, "bags": bags,
				"toKind": toKind, "godownId": godown, "party": party, "distanceId": route, "goodsValue": "160000", "ewayBillNo": fmt.Sprint(eway)}, nil)
		}
		un(j1, r1.Wagons[0].ID, g1, "direct", "62", 1240, 4)
		un(j1, r1.Wagons[1].ID, g2, "indirect", "60", 1200, 0)
		sup.must(201, "POST", hb+"/jobs/"+j1+"/loads", map[string]any{"loadDate": day, "vehicleId": t1, "goods": "Urea", "source": "wagon", "quantity": "30", "bags": 600,
			"toKind": "godown", "godownId": wh1, "distanceId": r1wh, "grossWt": "39.800", "tareWt": "9.800", "driver": "Synthetic driver A", "goodsValue": "174000", "ewayBillNo": "100000000001"}, nil)
		sup.must(201, "POST", hb+"/jobs/"+j1+"/loads", map[string]any{"loadDate": day, "vehicleId": t3, "goods": "Urea", "source": "wagon", "quantity": "32", "bags": 640,
			"toKind": "party", "party": "Synthetic dealer, market town", "distanceId": r1town, "goodsValue": "185000", "ewayBillNo": "100000000002", "consigneeGstin": "10AAAPD4321E1ZV"}, nil)
		ld(j1, "platform", "DAP", "30", 600, t2, "godown", gd1, "", r1gd)
		ld(j1, "platform", "DAP", "30", 600, t4, "godown", wh1, "", r1wh)
		sup.must(204, "POST", hb+"/jobs/"+j1+"/release", map[string]any{"releasedAt": time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)}, nil)
		sup.must(201, "POST", hb+"/jobs/"+j1+"/extras", map[string]any{"serviceId": sStitch, "quantity": "40", "note": "Torn bags restitched"}, nil)
		// Signed challans: the direct truck's DAP arrived 0.4 MT (8 bags) short; the rest arrived in full.
		// Until its signed receipt a truck's goods are in transit, not held in the godown.
		var loads1 struct {
			Loads []struct {
				ID, TruckNo, Quantity string
				Bags                  *int
			}
		}
		sup.must(200, "GET", hb+"/jobs/"+j1, nil, &loads1)
		loadOf := map[string]string{}
		for _, l := range loads1.Loads {
			loadOf[l.TruckNo] = l.ID
			got, bags := l.Quantity, l.Bags
			if l.TruckNo == "JH03DR0001" && bags != nil {
				b := *bags - 8
				got, bags = "29.600", &b
			}
			// The local transporter's truck to the town arrived 0.1 MT (2 bags) short too.
			if l.TruckNo == "BR26GA7777" && bags != nil {
				b := *bags - 2
				got, bags = "31.900", &b
			}
			sup.must(204, "PUT", hb+"/jobs/"+j1+"/loads/"+l.ID+"/receipt", map[string]any{"receivedOn": day, "receivedQty": got, "receivedBags": bags,
				"receivedBy": "Synthetic godown keeper", "note": "Signed challan"}, nil)
		}
		sup.must(200, "POST", hb+"/jobs/"+j1+"/close", nil, nil)
		var bill1 struct{ InvoiceNo, Total string }
		sup.must(200, "POST", hb+"/jobs/"+j1+"/bill", nil, &bill1)
		// Demurrage and wharfage paid to the railway for rake 1 (not billed to the vendor).
		rly := func(kind, units, period, rate, circ, mr string) {
			sup.must(201, "POST", hb+"/jobs/"+j1+"/railway-charges", map[string]any{"kind": kind, "chargeDate": day, "units": units, "period": period, "rate": rate,
				"circular": circ, "receiptNo": mr}, nil)
		}
		rly("demurrage", "2", "1", "150", "Synthetic rates circular 1/2026", "MR-SYN-1")
		rly("wharfage", "60", "1", "15", "Synthetic rates circular 1/2026", "MR-SYN-2")
		// A loader hired for the platform: a bill to its owner.
		pJCB := party("SJCB", "Synthetic loader owner")
		jcbItem := expItem("XJCB", "Loader hire", "997319")
		sup.must(201, "POST", hb+"/jobs/"+j1+"/other-expenses", map[string]any{"supplierId": pJCB, "itemId": jcbItem, "expenseDate": day, "description": "JCB loader for the platform",
			"quantity": "4", "rate": "1100"}, nil)
		// Our own trucks' trip costs on rake 1: diesel and toll for JH02AB1001, diesel and the driver's trip pay for JH02AB1002.
		pFuel, pDriver := party("SFUEL", "Synthetic fuel pump"), party("SDRV", "Synthetic driver")
		dslItem, tollItem, drvItem := expItem("XDSL", "Diesel for own trucks", "996601"), expItem("XTOLL", "Toll", "996602"), expItem("XDRV", "Driver trip pay", "998519")
		trip := func(truck, kind, partyID, itemID, desc, qty, rate string) {
			sup.must(201, "POST", hb+"/jobs/"+j1+"/other-expenses", map[string]any{"supplierId": partyID, "itemId": itemID, "expenseDate": day, "description": desc,
				"quantity": qty, "rate": rate, "loadId": loadOf[truck], "costKind": kind}, nil)
		}
		trip("JH02AB1001", "diesel", pFuel, dslItem, "Diesel", "18", "92")
		trip("JH02AB1001", "toll", pFuel, tollItem, "Toll plaza", "1", "120")
		trip("JH02AB1002", "diesel", pFuel, dslItem, "Diesel", "10", "92")
		trip("JH02AB1002", "driver", pDriver, drvItem, "Driver trip pay", "1", "400")
		// Transit shortage claims, with the signed challans as evidence: the direct truck's 0.4 MT DAP (ours to
		// make good to the vendor) and the transporter's 0.1 MT Urea (the vendor's claim, recovered from the transporter).
		claim := func(truck, qty, rate, recovery, evidence string) string {
			return sup.id(201, "POST", hb+"/claims", map[string]any{"branchId": br, "kind": "transit", "loadId": loadOf[truck], "claimDate": day, "quantity": qty,
				"valueRate": rate, "recoveryAmount": recovery, "evidence": evidence})
		}
		cl1 := claim("JH03DR0001", "0.4", "5800", "", "Signed challan: 8 bags short at the godown")
		cl2 := claim("BR26GA7777", "0.1", "5800", "580", "Dealer's signed challan: 2 bags short; transporter LT1 agreed to bear it")
		sup.must(204, "POST", hb+"/claims/"+cl1+"/approve", nil, nil)
		sup.must(204, "POST", hb+"/claims/"+cl2+"/approve", nil, nil)

		// Rake 2: cement at the private siding, inter-state vendor: one wagon Direct, one Indirect;
		// the platform is still being cleared, so it stays open for the walkthrough.
		j2, r2 := openRake(c2, rp2, "RR-SYN-2001", []map[string]any{{"wagonNo": "BCN-201", "goods": "Cement", "rrQty": "64", "rrBags": 1280}, {"wagonNo": "BCN-202", "goods": "Cement", "rrQty": "64", "rrBags": 1280}})
		un(j2, r2.Wagons[0].ID, g1, "direct", "64", 1280, 0)
		un(j2, r2.Wagons[1].ID, g2, "indirect", "64", 1280, 12)
		ld(j2, "wagon", "Cement", "32", 640, t3, "godown", wh1, "", r2wh)
		ld(j2, "wagon", "Cement", "32", 640, t4, "godown", wh1, "", r2wh)
		ld(j2, "platform", "Cement", "25", 500, t1, "godown", wh1, "", r2wh)
		sup.must(200, "GET", hb+"/jobs/"+j2, nil, &r2)

		// A delivery out of the warehouse for the fertiliser company.
		var eb struct {
			Bills []struct{ PurchaseBillNo, Kind, Party, Amount string }
		}
		sup.must(200, "GET", hb+"/expense-bills?branch="+br, nil, &eb)
		issue := sup.id(201, "POST", hb+"/godown-issues", map[string]any{"branchId": br, "godownId": wh1, "customerId": v1, "goods": "Urea", "issueDate": day,
			"quantity": "10", "bags": 200, "truckNo": "JH01ZZ0001", "party": "Synthetic retailer", "vendorOrder": "DO-SYN-55", "goodsValue": "58000", "ewayBillNo": "100000000003",
			"whLoading": true, "whTransport": true, "km": "22"}) // our gang loaded it and our transport carried it 22 km
		// The retailer's signed challan came back: the delivery is closed.
		sup.must(204, "PUT", hb+"/godown-issues/"+issue+"/pod", map[string]any{"podOn": day, "podBy": "Synthetic retailer's clerk"}, nil)
		_ = g3
		fmt.Printf("H&T played for %s at %s:\n", htCompany, htBranch)
		fmt.Printf("  Rake 1 (RR-SYN-1001, fertiliser, goods shed): closed and billed, invoice %s, ₹%s with GST.\n", bill1.InvoiceNo, bill1.Total)
		fmt.Printf("  Rake 2 (RR-SYN-2001, cement, private siding): open, %s on the bill so far; %v\n", r2.Amount, r2.Problems)
		for _, b := range eb.Bills {
			fmt.Printf("  Expense bill %s (%s) to %s: ₹%s, unpaid (pay it in Finance > Payments).\n", b.PurchaseBillNo, b.Kind, b.Party, b.Amount)
		}
		fmt.Println("  Warehouse WH1 delivered 10 MT Urea for the fertiliser company (DO-SYN-55).")
		// Inside custody: 5 MT Urea shifted to the godown, and 0.2 MT DAP found short at the godown check.
		shift := sup.id(201, "POST", hb+"/custody-moves", map[string]any{"branchId": br, "customerId": v1, "goods": "Urea", "kind": "transfer", "moveDate": day,
			"fromGodownId": wh1, "toGodownId": gd1, "quantity": "5", "bags": 100, "truckNo": "JH02AB1001", "reason": "Space for the next rake in the warehouse", "goodsValue": "29000",
			"ewayExempt": "other", "ewayExemptNote": "Synthetic: within the demo's e-way bill limit"})
		sup.must(204, "PUT", hb+"/custody-moves/"+shift+"/receipt", map[string]any{"receivedOn": day, "receivedQty": "5", "receivedBags": 100, "receivedBy": "Synthetic godown keeper"}, nil)
		sup.must(201, "POST", hb+"/custody-moves", map[string]any{"branchId": br, "customerId": v1, "goods": "DAP", "kind": "shortage", "moveDate": day,
			"fromGodownId": gd1, "quantity": "0.2", "bags": 4, "reason": "Physical check: 4 burst bags swept"}, nil)
		var stor struct{ InvoiceNo, MTDays, Amount string }
		sup.must(201, "POST", hb+"/storage-bills", map[string]any{"branchId": br, "customerId": v1, "from": day, "to": day}, &stor)
		fmt.Println("  Rake 2's three trucks to WH1 are in transit (no signed receipt yet): not held, not billed for storage, not deliverable.")
		fmt.Printf("  Storage for today billed to the fertiliser company: %s tonne-days, invoice %s, ₹%s before GST.\n", stor.MTDays, stor.InvoiceNo, stor.Amount)
		// The custody shortage's claim waits in draft for the approver (the walkthrough approves it).
		var moves struct {
			Moves []struct{ ID, Kind string }
		}
		sup.must(200, "GET", hb+"/custody-moves?branch="+br, nil, &moves)
		for _, m := range moves.Moves {
			if m.Kind == "shortage" {
				sup.must(201, "POST", hb+"/claims", map[string]any{"branchId": br, "kind": "custody", "moveId": m.ID, "claimDate": day, "quantity": "0.2", "valueRate": "6200",
					"evidence": "Godown stock check sheet SC-SYN-1"}, nil)
			}
		}
		// Warehouse bills for today's deliveries: loading and transport, each on its own invoice.
		var wb struct {
			Bills []struct{ Name, InvoiceNo, Amount string }
		}
		sup.must(201, "POST", hb+"/warehouse-bills", map[string]any{"branchId": br, "customerId": v1, "from": day, "to": day}, &wb)
		for _, b := range wb.Bills {
			fmt.Printf("  Warehouse bill (%s): invoice %s, ₹%s before GST.\n", b.Name, b.InvoiceNo, b.Amount)
		}
		// Rake 3: a small fertiliser rake for gang 1, so its week has two rake bills.
		j3, r3 := openRake(c1, rp1, "RR-SYN-1002", []map[string]any{{"wagonNo": "BCN-103", "goods": "Urea", "rrQty": "20", "rrBags": 400}})
		un(j3, r3.Wagons[0].ID, g1, "direct", "20", 400, 0)
		ld(j3, "wagon", "Urea", "20", 400, t1, "party", "", "Synthetic dealer, market town", r1town)
		sup.must(204, "POST", hb+"/jobs/"+j3+"/release", map[string]any{"releasedAt": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}, nil)
		sup.must(200, "POST", hb+"/jobs/"+j3+"/close", nil, nil)
		sup.must(200, "POST", hb+"/jobs/"+j3+"/bill", nil, nil)
		// Gang 1's week settled: its two rake bills in one Finance payment from cash.
		var gs struct {
			SupplierID, Due string
			Bills       []struct{ PurchaseBillID, Due string }
		}
		adm.must(200, "GET", hb+"/gang-settlement?branch="+br+"&gang="+g1+"&from="+yday+"&to="+day, nil, &gs)
		var accts struct {
			Accounts []struct{ ID, Code string }
		}
		adm.must(200, "GET", base+"/finance/accounts", nil, &accts)
		cash := ""
		for _, a := range accts.Accounts {
			if a.Code == "1100" {
				cash = a.ID
			}
		}
		var allocs []map[string]any
		for _, b := range gs.Bills {
			allocs = append(allocs, map[string]any{"docId": b.PurchaseBillID, "amount": b.Due})
		}
		pay := adm.id(201, "POST", base+"/finance/payments", map[string]any{"kind": "payment", "branchId": br, "partyId": gs.SupplierID, "accountId": cash, "date": day,
			"amount": gs.Due, "mode": "cash", "reference": "Synthetic weekly settlement", "narration": "Gang 1: wages of two rakes", "allocations": allocs})
		var pdoc struct{ Version int }
		adm.must(200, "GET", base+"/finance/payments/"+pay, nil, &pdoc)
		adm.must(200, "POST", base+"/finance/payments/"+pay+"/approve", map[string]any{"version": pdoc.Version}, nil)
		fmt.Printf("  Gang 1's week: %d rake bills, ₹%s, paid in one payment.\n", len(gs.Bills), gs.Due)
	})
}

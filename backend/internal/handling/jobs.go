package handling

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Rakes: a vendor's rake at a rake point under the vendor's contract. Each wagon carries its own
// goods. Gangs unload wagons Direct (into trucks) or Indirect (onto the platform); trucks are loaded
// from a wagon or from the platform and go to the local warehouse or godown (handed over there on its
// signed receipt) or to the vendor's party.

var ist = time.FixedZone("IST", 5*3600+1800)

var ewayRe = regexp.MustCompile(`^[0-9]{12}$`)

func istDate(t time.Time) time.Time {
	d := t.In(ist)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}

type wagonView struct {
	ID       uuid.UUID `json:"id"`
	WagonNo  string    `json:"wagonNo"`
	Goods    string    `json:"goods"`
	RRQty    string    `json:"rrQty"`
	RRBags   *int      `json:"rrBags"`
	Direct   string    `json:"direct"`   // unloaded into trucks
	Indirect string    `json:"indirect"` // unloaded onto the platform
	Balance  string    `json:"balance"`  // RR quantity less unloaded: left in the wagon (negative: unloaded more than the RR)
}

type unloadView struct {
	ID        uuid.UUID `json:"id"`
	Date      string    `json:"date"`
	WagonID   uuid.UUID `json:"wagonId"`
	WagonNo   string    `json:"wagonNo"`
	Goods     string    `json:"goods"`
	GangID    uuid.UUID `json:"gangId"`
	Gang      string    `json:"gang"`
	Operation string    `json:"operation"`
	Quantity  string    `json:"quantity"`
	Bags      *int      `json:"bags"`
	Damaged   int       `json:"damagedBags"`
	Wages     string    `json:"wages"`
	WageRate  *string   `json:"wageRate"`
	WageBasis *string   `json:"wageBasis"`
	LabourNo  *string   `json:"labourEntryNo"`
}

type loadView struct {
	ID         uuid.UUID  `json:"id"`
	Date       string     `json:"date"`
	TruckNo    string     `json:"truckNo"`
	Goods      string     `json:"goods"`
	Source     string     `json:"source"`
	Quantity   string     `json:"quantity"`
	Bags       *int       `json:"bags"`
	ToKind     string     `json:"toKind"`
	GodownID   *uuid.UUID `json:"godownId"`
	To         string     `json:"to"`
	Transport  bool       `json:"transport"`
	VehicleID  *uuid.UUID `json:"vehicleId"`
	Km         *string    `json:"km"`
	ChallanNo  *string    `json:"challanNo"`
	Hire       *string    `json:"hire"`      // owed to the transporter or truck owner
	HiredFrom  *string    `json:"hiredFrom"` // the local transporter, or the owner of a truck hired direct
	HireNo     *string    `json:"hireEntryNo"`
	HireBasis  *string    `json:"hireBasis"`
	Gross      *string    `json:"grossWt"`
	Tare       *string    `json:"tareWt"`
	Driver     *string    `json:"driver"`
	Eway       *string    `json:"ewayBillNo"`
	RecvOn     *string    `json:"receivedOn"`
	RecvQty    *string    `json:"receivedQty"`
	RecvBags   *int       `json:"receivedBags"`
	RecvNote   *string    `json:"receiptNote"`
	Value      *string    `json:"goodsValue"`
	Consignee  *string    `json:"consigneeGstin"`
	RecvBy     *string    `json:"receivedBy"`
	Exempt     *string    `json:"ewayExempt"`
	ExemptNote *string    `json:"ewayExemptNote"`
	Short      *string    `json:"transitShort"` // loaded less received, once received
}

type extraView struct {
	ID       uuid.UUID `json:"id"`
	Service  string    `json:"service"`
	Quantity string    `json:"quantity"`
	Note     *string   `json:"note"`
}

type expenseView struct {
	ID          uuid.UUID  `json:"id"`
	Date        string     `json:"date"`
	Party       string     `json:"party"`
	Item        string     `json:"item"`
	Description string     `json:"description"`
	Quantity    string     `json:"quantity"`
	Rate        string     `json:"rate"`
	Amount      string     `json:"amount"`
	BillNo      *string    `json:"purchaseBillNo"`
	EntryNo     string     `json:"entryNo"`
	Cancelled   *string    `json:"cancelReason"`
	LoadID      *uuid.UUID `json:"loadId"`   // an own truck's trip cost
	CostKind    *string    `json:"costKind"` // diesel, driver, toll, repair, other
}

// goodsPosition is where one kind of goods of the rake stands (MT).
type goodsPosition struct {
	Goods        string `json:"goods"`
	RRQty        string `json:"rrQty"`
	Direct       string `json:"direct"`
	Indirect     string `json:"indirect"`
	InWagons     string `json:"inWagons"`     // RR less unloaded
	FromWagon    string `json:"fromWagon"`    // loaded into trucks straight from wagons
	FromPlatform string `json:"fromPlatform"` // loaded into trucks from the platform
	OnPlatform   string `json:"onPlatform"`   // dumped and not yet lifted
	DirectOpen   string `json:"directOpen"`   // unloaded Direct but not on a truck
	ToGodown     string `json:"toGodown"`
	ToParty      string `json:"toParty"`
}

type billLine struct {
	Kind     string `json:"kind"`
	Service  string `json:"service"`
	Basis    string `json:"basis"` // MT, BAG, MTKM or TRIP: what Quantity counts
	Quantity string `json:"quantity"`
	Rate     string `json:"rate"`
	Amount   string `json:"amount"` // before GST
	RCM      bool   `json:"rcm"`    // transport under reverse charge: its own bill, no tax charged
	Exempt   bool   `json:"exempt"` // exempt from GST for the vendor's goods (the contract says): no tax
	svc      uuid.UUID
	rate     int64
}

type railwayView struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Date      string    `json:"date"`
	Units     string    `json:"units"`
	Period    string    `json:"period"`
	Rate      string    `json:"rate"`
	Amount    string    `json:"amount"`
	Circular  *string   `json:"circular"`
	Receipt   *string   `json:"receiptNo"`
	BillNo    *string   `json:"purchaseBillNo"`
	EntryNo   string    `json:"entryNo"`
	Cancelled *string   `json:"cancelReason"`
}

type jobView struct {
	ID           uuid.UUID       `json:"id"`
	No           int             `json:"no"`
	BranchID     uuid.UUID       `json:"branchId"`
	ContractID   uuid.UUID       `json:"contractId"`
	Contract     string          `json:"contract"`
	CustomerID   uuid.UUID       `json:"customerId"`
	Customer     string          `json:"customer"`
	CustGSTIN    string          `json:"customerGstin"`
	SiteID       uuid.UUID       `json:"siteId"`
	Site         string          `json:"site"`
	RRNo         string          `json:"rrNo"`
	PlacedAt     time.Time       `json:"placedAt"`
	ReleasedAt   *time.Time      `json:"releasedAt"`
	FreeHours    int             `json:"freeHours"`
	Hours        *string         `json:"hoursAtSiding"`
	LateHours    *string         `json:"lateHours"`
	Status       string          `json:"status"`
	Reason       *string         `json:"cancelReason"`
	ClosedBy     *string         `json:"closedBy"`
	InvoiceID    *uuid.UUID      `json:"invoiceId"`
	InvoiceNo    *string         `json:"invoiceNo"`
	InvoiceTot   *string         `json:"invoiceTotal"`
	TInvoiceID   *uuid.UUID      `json:"transportInvoiceId"`
	TInvoiceNo   *string         `json:"transportInvoiceNo"`
	TInvoiceTt   *string         `json:"transportInvoiceTotal"`
	TransportGST string          `json:"transportGst"`
	TExempt      bool            `json:"transportExempt"`
	HExempt      bool            `json:"handlingExempt"`
	WorkOrder    *string         `json:"workOrderNo"`
	RatesFrozen  bool            `json:"ratesFrozen"` // billed at the contract's rates as at closing
	Railway      []railwayView   `json:"railwayCharges"`
	RailwayAmt   string          `json:"railwayAmount"`
	Extras       []extraView     `json:"extras"`
	Expenses     []expenseView   `json:"otherExpenses"`
	ExpensesAmt  string          `json:"otherExpensesAmount"`
	HireAmt      string          `json:"hire"` // truck hire owed for the rake's trucks
	Damaged      int             `json:"damagedBags"`
	TransitShort string          `json:"transitShort"`
	RlyFreeHours *int            `json:"railwayFreeHours"`
	RlyOverHours *string         `json:"railwayOverHours"` // hours at the siding past the railway's free time: what demurrage is charged on
	Wagons       []wagonView     `json:"wagons"`
	Unloads      []unloadView    `json:"unloads"`
	Loads        []loadView      `json:"loads"`
	Position     []goodsPosition `json:"position"`
	Bill         []billLine      `json:"bill"`
	Amount       string          `json:"amount"` // the bill before GST
	Wages        string          `json:"wages"`
	Problems     []string        `json:"problems"`
	Version      int             `json:"version"`
	Rack         *rackView       `json:"rack"`
}

func q3(v int64) string { return tax.FormatFixed(v, tax.ScaleQty) }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func loadJob(q *req, tx pgx.Tx, id uuid.UUID) (*jobView, error) {
	v := &jobView{Wagons: []wagonView{}, Unloads: []unloadView{}, Loads: []loadView{}, Position: []goodsPosition{}, Bill: []billLine{}, Problems: []string{}, Railway: []railwayView{},
		Extras: []extraView{}, Expenses: []expenseView{}}
	err := tx.QueryRow(q.ctx, `
		SELECT j.id, j.job_no, j.branch_id, j.contract_id, c.code || ' ' || c.name, c.customer_id, cu.name, j.site_id, s.code || ' ' || s.name,
		       j.rr_no, j.placed_at, j.released_at, c.free_hours, j.status, j.cancel_reason, u.full_name, j.invoice_id, i.invoice_no, i.total::text, j.version,
		       j.transport_invoice_id, ti.invoice_no, ti.total::text, c.transport_gst, COALESCE(cu.gstin, ''), c.transport_exempt, c.handling_exempt, c.work_order_no,
		       EXISTS (SELECT 1 FROM handling_job_rates WHERE job_id = j.id)
		  FROM handling_jobs j JOIN handling_contracts c ON c.id = j.contract_id JOIN customers cu ON cu.id = c.customer_id
		  JOIN handling_sites s ON s.id = j.site_id LEFT JOIN users u ON u.id = j.closed_by LEFT JOIN sales_invoices i ON i.id = j.invoice_id
		  LEFT JOIN sales_invoices ti ON ti.id = j.transport_invoice_id
		 WHERE j.id = $1`, id).Scan(&v.ID, &v.No, &v.BranchID, &v.ContractID, &v.Contract, &v.CustomerID, &v.Customer, &v.SiteID, &v.Site,
		&v.RRNo, &v.PlacedAt, &v.ReleasedAt, &v.FreeHours, &v.Status, &v.Reason, &v.ClosedBy, &v.InvoiceID, &v.InvoiceNo, &v.InvoiceTot, &v.Version,
		&v.TInvoiceID, &v.TInvoiceNo, &v.TInvoiceTt, &v.TransportGST, &v.CustGSTIN, &v.TExempt, &v.HExempt, &v.WorkOrder, &v.RatesFrozen)
	if err != nil {
		return nil, err
	}
	if v.ReleasedAt != nil {
		mins := int64(v.ReleasedAt.Sub(v.PlacedAt) / time.Minute)
		h := tax.FormatFixed(tax.MulDiv(mins, 100, 1, 60), 2)
		v.Hours = &h
		if mins > int64(v.FreeHours)*60 {
			l := tax.FormatFixed(tax.MulDiv(mins-int64(v.FreeHours)*60, 100, 1, 60), 2)
			v.LateHours = &l
		}
	}
	// Demurrage is charged on the hours past the railway's free time at this rake point.
	if err := tx.QueryRow(q.ctx, `SELECT railway_free_hours FROM handling_sites WHERE id = $1`, v.SiteID).Scan(&v.RlyFreeHours); err != nil {
		return nil, err
	}
	if v.ReleasedAt != nil && v.RlyFreeHours != nil {
		mins := int64(v.ReleasedAt.Sub(v.PlacedAt)/time.Minute) - int64(*v.RlyFreeHours)*60
		if mins > 0 {
			o := tax.FormatFixed(tax.MulDiv(mins, 100, 1, 60), 2)
			v.RlyOverHours = &o
		}
	}
	// Wagons with what was unloaded from each.
	rows, err := tx.Query(q.ctx, `
		SELECT w.id, w.wagon_no, w.goods, (w.rr_qty * 1000)::bigint, w.rr_bags,
		       COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM handling_unloads WHERE wagon_id = w.id AND operation = 'direct'), 0),
		       COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM handling_unloads WHERE wagon_id = w.id AND operation = 'indirect'), 0)
		  FROM handling_wagons w WHERE w.job_id = $1 ORDER BY w.wagon_no`, id)
	if err != nil {
		return nil, err
	}
	type pos struct{ rr, direct, indirect, fromWagon, fromPlatform, toGodown, toParty int64 }
	byGoods := map[string]*pos{}
	get := func(g string) *pos {
		if byGoods[g] == nil {
			byGoods[g] = &pos{}
		}
		return byGoods[g]
	}
	for rows.Next() {
		var x wagonView
		var rr, d, in int64
		if err := rows.Scan(&x.ID, &x.WagonNo, &x.Goods, &rr, &x.RRBags, &d, &in); err != nil {
			rows.Close()
			return nil, err
		}
		x.RRQty, x.Direct, x.Indirect, x.Balance = q3(rr), q3(d), q3(in), q3(rr-d-in)
		p := get(x.Goods)
		p.rr, p.direct, p.indirect = p.rr+rr, p.direct+d, p.indirect+in
		v.Wagons = append(v.Wagons, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rates, err := jobRates(q, tx, v.ID, v.ContractID)
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(q.ctx, `
		SELECT u.id, u.work_date::text, u.wagon_id, w.wagon_no, w.goods, u.gang_id, g.code || ' ' || g.name, u.operation, (u.quantity * 1000)::bigint, u.bags,
		       lr.rate::text, lr.basis, (`+wageExpr+` * 100)::bigint, lb.entry_no, u.damaged_bags
		  FROM handling_unloads u JOIN handling_wagons w ON w.id = u.wagon_id JOIN handling_gangs g ON g.id = u.gang_id JOIN handling_jobs j ON j.id = u.job_id
		  `+wageRateJoin+`
		  LEFT JOIN handling_labour_bills lb ON lb.id = u.labour_id
		 WHERE u.job_id = $1 ORDER BY u.work_date, w.wagon_no, u.created_at`, id)
	if err != nil {
		return nil, err
	}
	var wages int64
	unrated := 0
	var unloadBags = map[string]int64{} // operation -> bags (x1000)
	var bagsMissing = map[string]bool{}
	for rows.Next() {
		var x unloadView
		var qty int64
		var wg *int64
		if err := rows.Scan(&x.ID, &x.Date, &x.WagonID, &x.WagonNo, &x.Goods, &x.GangID, &x.Gang, &x.Operation, &qty, &x.Bags, &x.WageRate, &x.WageBasis, &wg, &x.LabourNo, &x.Damaged); err != nil {
			rows.Close()
			return nil, err
		}
		x.Quantity = q3(qty)
		v.Damaged += x.Damaged
		if wg == nil {
			unrated++
			x.Wages = "0.00"
		} else {
			x.Wages, wages = tax.Money(*wg), wages+*wg
		}
		if x.Bags == nil {
			bagsMissing[x.Operation] = true
		} else {
			unloadBags[x.Operation] += int64(*x.Bags) * 1000
		}
		v.Unloads = append(v.Unloads, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(q.ctx, `
		SELECT l.id, l.load_date::text, l.truck_no, l.goods, l.source, (l.quantity * 1000)::bigint, l.bags, l.to_kind, l.godown_id,
		       COALESCE(s.code || ' ' || s.name, l.party), l.transport, l.vehicle_id, trim_scale(l.km)::text, (COALESCE(l.km, 0) * 10)::bigint, l.challan_no,
		       l.hire_amount::text, CASE v.kind WHEN 'transporter' THEN t.name WHEN 'direct' THEN COALESCE(v.owner, v.vehicle_no) END, hb.entry_no,
		       l.hire_basis, trim_scale(l.gross_wt)::text, trim_scale(l.tare_wt)::text, l.driver, l.eway_bill_no,
		       l.received_on::text, l.received_qty::text, l.received_bags, l.receipt_note, (COALESCE(l.quantity - l.received_qty, 0) * 1000)::bigint,
		       (COALESCE(l.hire_amount, 0) * 100)::bigint, v.kind, l.goods_value::text, l.consignee_gstin, l.received_by, l.eway_exempt, l.eway_exempt_note
		  FROM handling_loads l LEFT JOIN handling_sites s ON s.id = l.godown_id LEFT JOIN handling_vehicles v ON v.id = l.vehicle_id
		  LEFT JOIN handling_transporters t ON t.id = v.transporter_id LEFT JOIN handling_hire_bills hb ON hb.id = l.hire_id
		 WHERE l.job_id = $1 ORDER BY l.load_date, l.created_at`, id)
	if err != nil {
		return nil, err
	}
	// Transport measured every way a contract may bill it: tonnes, tonne-km, bags and trips (x1000).
	var tMT, tMTKM, tBags, tTrips, short, hireTotal int64
	tBagsMissing := false
	var unreceived []string
	for rows.Next() {
		var x loadView
		var qty, km10, sh, hp int64
		var vkind *string
		if err := rows.Scan(&x.ID, &x.Date, &x.TruckNo, &x.Goods, &x.Source, &qty, &x.Bags, &x.ToKind, &x.GodownID, &x.To, &x.Transport, &x.VehicleID, &x.Km, &km10, &x.ChallanNo, &x.Hire, &x.HiredFrom, &x.HireNo,
			&x.HireBasis, &x.Gross, &x.Tare, &x.Driver, &x.Eway, &x.RecvOn, &x.RecvQty, &x.RecvBags, &x.RecvNote, &sh, &hp, &vkind, &x.Value, &x.Consignee, &x.RecvBy, &x.Exempt, &x.ExemptNote); err != nil {
			rows.Close()
			return nil, err
		}
		x.Quantity = q3(qty)
		hireTotal += hp
		if x.RecvOn != nil {
			s := q3(sh)
			x.Short, short = &s, short+sh
		} else if x.ToKind == "godown" || x.Hire != nil {
			// Goods to the warehouse, and a hired truck's hire, wait on the signed challan.
			unreceived = append(unreceived, x.TruckNo+" ("+deref(x.ChallanNo)+")")
		}
		p := get(x.Goods)
		if x.Source == "wagon" {
			p.fromWagon += qty
		} else {
			p.fromPlatform += qty
		}
		if x.ToKind == "godown" {
			p.toGodown += qty
		} else {
			p.toParty += qty
		}
		if x.Transport {
			tMT += qty
			tMTKM += tax.MulDiv(qty, km10, 1, 10)
			tTrips += 1000
			if x.Bags == nil {
				tBagsMissing = true
			} else {
				tBags += int64(*x.Bags) * 1000
			}
		}
		v.Loads = append(v.Loads, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	v.TransitShort, v.HireAmt = q3(short), tax.Money(hireTotal)
	if v.Status == "open" && len(unreceived) > 0 {
		v.Problems = append(v.Problems, "Enter the receipt (signed challan) of: "+strings.Join(unreceived, ", ")+".")
	}
	goods := make([]string, 0, len(byGoods))
	for g := range byGoods {
		goods = append(goods, g)
	}
	sort.Strings(goods)
	var direct, indirect int64
	for _, g := range goods {
		p := byGoods[g]
		direct, indirect = direct+p.direct, indirect+p.indirect
		gp := goodsPosition{Goods: g, RRQty: q3(p.rr), Direct: q3(p.direct), Indirect: q3(p.indirect), InWagons: q3(p.rr - p.direct - p.indirect),
			FromWagon: q3(p.fromWagon), FromPlatform: q3(p.fromPlatform), OnPlatform: q3(p.indirect - p.fromPlatform), DirectOpen: q3(p.direct - p.fromWagon),
			ToGodown: q3(p.toGodown), ToParty: q3(p.toParty)}
		v.Position = append(v.Position, gp)
		if v.Status == "open" {
			if p.direct != p.fromWagon {
				v.Problems = append(v.Problems, g+": "+q3(p.direct)+" MT unloaded Direct but "+q3(p.fromWagon)+" MT loaded on trucks from the wagons.")
			}
			if p.indirect != p.fromPlatform {
				v.Problems = append(v.Problems, g+": "+q3(p.indirect-p.fromPlatform)+" MT is still on the platform.")
			}
		}
	}
	// The bill: Direct and Indirect unloading and transport at the contract's rates, each counted
	// the way the contract says (tonnes, bags, tonne-km or trips).
	var amt int64
	measure := map[string]map[string]int64{
		"direct":    {"MT": direct, "BAG": unloadBags["direct"]},
		"indirect":  {"MT": indirect, "BAG": unloadBags["indirect"]},
		"transport": {"MT": tMT, "MTKM": tMTKM, "BAG": tBags, "TRIP": tTrips},
	}
	missing := map[string]bool{"direct": bagsMissing["direct"], "indirect": bagsMissing["indirect"], "transport": tBagsMissing}
	for _, kind := range []string{"direct", "indirect", "transport"} {
		if measure[kind]["MT"] == 0 {
			continue
		}
		r, ok := rates[kind]
		if !ok {
			v.Problems = append(v.Problems, "The contract has no "+kindName[kind]+" rate.")
			continue
		}
		if r.basis == "BAG" && missing[kind] {
			v.Problems = append(v.Problems, "The contract bills "+kindName[kind]+" a bag; give the bags on every entry.")
		}
		n := measure[kind][r.basis]
		a := tax.MulDiv(n, r.client, 1, 1000)
		amt += a
		v.Bill = append(v.Bill, billLine{Kind: kind, Service: r.name, Basis: r.basis, Quantity: q3(n), Rate: tax.Money(r.client), Amount: tax.Money(a),
			RCM: kind == "transport" && v.TransportGST == "rcm", Exempt: (kind == "transport" && v.TExempt) || (kind != "transport" && v.HExempt), svc: r.service, rate: r.client})
	}
	// Other services done on the rake, at the contract's rate for each.
	rows, err = tx.Query(q.ctx, `SELECT x.id, s.id, s.name, (x.quantity * 1000)::bigint, x.note, r.basis, (r.client_rate * 100)::bigint
		FROM handling_job_extras x JOIN handling_services s ON s.id = x.service_id JOIN handling_jobs j ON j.id = x.job_id
		LEFT JOIN (`+jobRatesSQL+`) r ON r.service_id = s.id
		WHERE x.job_id = $1 ORDER BY x.created_at`, id, v.ContractID)
	if err != nil {
		return nil, err
	}
	type extraSum struct {
		name  string
		basis string
		rate  int64
		qty   int64
	}
	extras := map[uuid.UUID]*extraSum{}
	var extraOrder []uuid.UUID
	for rows.Next() {
		var x extraView
		var sid uuid.UUID
		var qty int64
		var basis *string
		var rate *int64
		if err := rows.Scan(&x.ID, &sid, &x.Service, &qty, &x.Note, &basis, &rate); err != nil {
			rows.Close()
			return nil, err
		}
		x.Quantity = q3(qty)
		v.Extras = append(v.Extras, x)
		if basis == nil || rate == nil {
			if v.Status == "open" {
				v.Problems = append(v.Problems, "The contract has no rate for "+x.Service+".")
			}
			continue
		}
		if extras[sid] == nil {
			extras[sid] = &extraSum{name: x.Service, basis: *basis, rate: *rate}
			extraOrder = append(extraOrder, sid)
		}
		extras[sid].qty += qty
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, sid := range extraOrder {
		e := extras[sid]
		a := tax.MulDiv(e.qty, e.rate, 1, 1000)
		amt += a
		v.Bill = append(v.Bill, billLine{Kind: "other:" + sid.String(), Service: e.name, Basis: e.basis, Quantity: q3(e.qty), Rate: tax.Money(e.rate), Amount: tax.Money(a), Exempt: v.HExempt, svc: sid, rate: e.rate})
	}
	// Other costs of the rake, each a bill to its party.
	rows, err = tx.Query(q.ctx, `SELECT e.id, e.expense_date::text, sp.code || ' ' || sp.name, i.name, e.description, trim_scale(e.quantity)::text, e.rate::text, e.amount::text,
		p.bill_no, e.entry_no, e.cancel_reason, CASE WHEN e.cancelled_at IS NULL THEN (e.amount * 100)::bigint ELSE 0 END, e.load_id, e.cost_kind
		FROM handling_job_expenses e JOIN suppliers sp ON sp.id = e.supplier_id JOIN items i ON i.id = e.item_id JOIN purchase_bills p ON p.id = e.purchase_bill_id
		WHERE e.job_id = $1 ORDER BY e.expense_date, e.created_at`, id)
	if err != nil {
		return nil, err
	}
	var other int64
	for rows.Next() {
		var x expenseView
		var p int64
		if err := rows.Scan(&x.ID, &x.Date, &x.Party, &x.Item, &x.Description, &x.Quantity, &x.Rate, &x.Amount, &x.BillNo, &x.EntryNo, &x.Cancelled, &p, &x.LoadID, &x.CostKind); err != nil {
			rows.Close()
			return nil, err
		}
		other += p
		v.Expenses = append(v.Expenses, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	v.ExpensesAmt = tax.Money(other)
	if unrated > 0 && v.Status == "open" {
		v.Problems = append(v.Problems, "The Labour Charges Master has no rate for some unloading here (gang type, operation and date).")
	}
	v.Amount, v.Wages = tax.Money(amt), tax.Money(wages)
	// Railway charges paid for the rake (not billed to the vendor).
	rows, err = tx.Query(q.ctx, `SELECT r.id, r.kind, r.charge_date::text, trim_scale(r.units)::text, trim_scale(r.period)::text, r.rate::text, r.amount::text,
		r.circular, r.receipt_no, p.bill_no, r.entry_no, CASE WHEN r.cancelled_at IS NULL THEN (r.amount * 100)::bigint ELSE 0 END, r.cancel_reason
		FROM handling_railway_charges r JOIN purchase_bills p ON p.id = r.purchase_bill_id WHERE r.job_id = $1 ORDER BY r.charge_date, r.created_at`, id)
	if err != nil {
		return nil, err
	}
	var railway int64
	for rows.Next() {
		var x railwayView
		var p int64
		if err := rows.Scan(&x.ID, &x.Kind, &x.Date, &x.Units, &x.Period, &x.Rate, &x.Amount, &x.Circular, &x.Receipt, &x.BillNo, &x.EntryNo, &p, &x.Cancelled); err != nil {
			rows.Close()
			return nil, err
		}
		railway += p
		v.Railway = append(v.Railway, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	v.RailwayAmt = tax.Money(railway)
	if v.Status == "open" {
		if len(v.Wagons) == 0 {
			v.Problems = append(v.Problems, "No wagon is entered yet.")
		}
		for _, w := range v.Wagons {
			if w.Direct == "0.000" && w.Indirect == "0.000" {
				v.Problems = append(v.Problems, "Wagon "+w.WagonNo+" is not unloaded yet.")
			}
		}
		if v.ReleasedAt == nil {
			v.Problems = append(v.Problems, "Enter when the rake was released.")
		}
	}
	if err := loadRack(q, tx, v); err != nil {
		return nil, err
	}
	return v, nil
}

var kindName = map[string]string{"direct": "Direct unloading", "indirect": "Indirect unloading", "transport": "transport"}

type kindRate struct {
	service uuid.UUID
	name    string
	basis   string
	client  int64
}

// wageRateJoin finds, for an unloading u of rake j by gang g, the Labour Charges Master rate in
// force: the rake point's own rate before the branch's, the latest on or before the work date.
const wageRateJoin = `LEFT JOIN LATERAL (
	SELECT lr.rate, lr.basis FROM handling_labour_rates lr
	 WHERE lr.branch_id = j.branch_id AND lr.gang_type_id = g.gang_type_id AND lr.operation = u.operation
	   AND (lr.site_id IS NULL OR lr.site_id = j.site_id) AND lr.valid_from <= u.work_date
	 ORDER BY lr.site_id NULLS LAST, lr.valid_from DESC LIMIT 1) lr ON true`

// wageExpr is what the unloading earns at that rate (null with no rate).
const wageExpr = `round(lr.rate * CASE lr.basis WHEN 'BAG' THEN u.bags ELSE u.quantity END, 2)`

// jobRatesSQL: the rates a rake ($1) is billed at: frozen when it closed, else its contract's ($2).
const jobRatesSQL = `SELECT service_id, basis, client_rate FROM handling_job_rates WHERE job_id = $1
	UNION ALL
	SELECT service_id, basis, client_rate FROM handling_contract_rates WHERE contract_id = $2 AND NOT EXISTS (SELECT 1 FROM handling_job_rates WHERE job_id = $1)`

// jobRates answers the rake's rate for each billed kind (direct, indirect, transport).
func jobRates(q *req, tx pgx.Tx, job, contract uuid.UUID) (map[string]kindRate, error) {
	rows, err := tx.Query(q.ctx, `SELECT s.kind, s.id, s.name, r.basis, (r.client_rate * 100)::bigint
		FROM (`+jobRatesSQL+`) r JOIN handling_services s ON s.id = r.service_id WHERE s.kind IN ('direct', 'indirect', 'transport')`, job, contract)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]kindRate{}
	for rows.Next() {
		var k string
		var x kindRate
		if err := rows.Scan(&k, &x.service, &x.name, &x.basis, &x.client); err != nil {
			return nil, err
		}
		out[k] = x
	}
	return out, rows.Err()
}

func (h *Handler) listJobs(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	status := r.URL.Query().Get("status")
	type row struct {
		ID         uuid.UUID  `json:"id"`
		No         int        `json:"no"`
		RRNo       string     `json:"rrNo"`
		Customer   string     `json:"customer"`
		Site       string     `json:"site"`
		Goods      string     `json:"goods"`
		Wagons     int        `json:"wagons"`
		RRQty      string     `json:"rrQty"`
		Unloaded   string     `json:"unloaded"`
		PlacedAt   time.Time  `json:"placedAt"`
		ReleasedAt *time.Time `json:"releasedAt"`
		Status     string     `json:"status"`
		InvoiceID  *uuid.UUID `json:"invoiceId"`
		InvoiceNo  *string    `json:"invoiceNo"`
		// A closed rake not yet billed: the tax invoice is due within 30 days of the service (Rule 47
		// of the CGST Rules), counted here from closing.
		BillBy *string `json:"billBy"`
		// The Rack Record register (Rajan's Rack Receive).
		RefNo      *string    `json:"refNo"`
		SeqNo      string     `json:"seqNo"`
		CRRNo      *string    `json:"crrNo"`
		CRRDate    *string    `json:"crrDate"`
		Product    *string    `json:"product"` // the one product, or Multiple
		AltQty     *string    `json:"altQuantity"`
		RakeDate   *string    `json:"rakeDate"`
		WagonCount *int       `json:"wagonCount"`
		CreatedBy  *string    `json:"createdBy"`
		CreatedAt  time.Time  `json:"createdAt"`
		UpdatedBy  *string    `json:"updatedBy"`
		UpdatedAt  *time.Time `json:"updatedAt"`
	}
	out := []row{}
	err = h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResJob, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `
			SELECT j.id, j.job_no, j.rr_no, cu.name, s.code, COALESCE((SELECT string_agg(DISTINCT goods, ', ') FROM handling_wagons WHERE job_id = j.id), ''),
			       (SELECT count(*) FROM handling_wagons WHERE job_id = j.id)::int,
			       COALESCE((SELECT trim_scale(sum(rr_qty)) FROM handling_wagons WHERE job_id = j.id), 0)::text,
			       COALESCE((SELECT trim_scale(sum(quantity)) FROM handling_unloads WHERE job_id = j.id), 0)::text,
			       j.placed_at, j.released_at, j.status, j.invoice_id, i.invoice_no,
			       CASE WHEN j.status = 'closed' AND j.invoice_id IS NULL THEN ((j.closed_at AT TIME ZONE 'Asia/Kolkata')::date + 30)::text END,
			       j.ref_no, b.code || '/' || j.job_no || '/' || to_char(COALESCE(j.rake_date, (j.placed_at AT TIME ZONE 'Asia/Kolkata')::date) - interval '3 months', 'YY') || '-' ||
			         to_char(COALESCE(j.rake_date, (j.placed_at AT TIME ZONE 'Asia/Kolkata')::date) + interval '9 months', 'YY'),
			       j.crr_no, j.crr_date::text,
			       (SELECT CASE WHEN count(DISTINCT p.item_id) > 1 THEN 'Multiple' ELSE max(it.name) END FROM handling_rake_products p JOIN items it ON it.id = p.item_id WHERE p.job_id = j.id),
			       (SELECT trim_scale(sum(alt_quantity))::text FROM handling_rake_products WHERE job_id = j.id),
			       j.rake_date::text, j.wagon_count, cb.full_name, j.created_at, ub.full_name, j.updated_at
			  FROM handling_jobs j JOIN handling_contracts c ON c.id = j.contract_id JOIN customers cu ON cu.id = c.customer_id JOIN branches b ON b.id = j.branch_id
			  JOIN handling_sites s ON s.id = j.site_id LEFT JOIN sales_invoices i ON i.id = j.invoice_id
			  LEFT JOIN users cb ON cb.id = j.created_by LEFT JOIN users ub ON ub.id = j.updated_by
			 WHERE j.branch_id = $1 AND ($2 = '' OR j.status = $2)
			 ORDER BY j.job_no DESC LIMIT 200`, branch, status)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.No, &x.RRNo, &x.Customer, &x.Site, &x.Goods, &x.Wagons, &x.RRQty, &x.Unloaded, &x.PlacedAt, &x.ReleasedAt, &x.Status, &x.InvoiceID, &x.InvoiceNo, &x.BillBy,
				&x.RefNo, &x.SeqNo, &x.CRRNo, &x.CRRDate, &x.Product, &x.AltQty, &x.RakeDate, &x.WagonCount, &x.CreatedBy, &x.CreatedAt, &x.UpdatedBy, &x.UpdatedAt)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"jobs": out})
}

type wagonIn struct {
	WagonNo string `json:"wagonNo"`
	Goods   string `json:"goods"`
	RRQty   string `json:"rrQty"`
	RRBags  *int   `json:"rrBags"`
}

func checkWagon(x wagonIn, f fieldErrors, field string) (string, string, int64) {
	no, goods := strings.ToUpper(strings.TrimSpace(x.WagonNo)), strings.TrimSpace(x.Goods)
	if no == "" || len([]rune(no)) > 20 {
		f[field] = "Give each wagon its number (up to 20 characters)."
	}
	if goods == "" || len([]rune(goods)) > 60 {
		f[field] = "Give the goods in each wagon, such as Urea 45 kg bags."
	}
	if x.RRBags != nil && *x.RRBags <= 0 {
		f[field] = "Give the bags as the RR says, or leave them empty."
	}
	return no, goods, parseQty(x.RRQty, f, field)
}

func (h *Handler) openJob(w http.ResponseWriter, r *http.Request) {
	var in struct {
		rackIn
		BranchID, ContractID string
		Wagons               []wagonIn
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	// Receive New Rack sends the whole Rack Details form; an older caller sends the RR and arrival.
	full := len(in.Papers) > 0 || strings.TrimSpace(in.RakeDate) != ""
	var rack rackVals
	if full {
		rack = readRack(in.rackIn, f)
		in.RRNo = *rack.papers[0].rrNo
	}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResJob, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may enter rakes."
	}
	// Rajan's Rack Receive picks the vendor company; the contract in force that day follows from it.
	contract, err := uuid.Parse(in.ContractID)
	customer, cerr := uuid.Parse(in.CustomerID)
	if err != nil && cerr != nil {
		f["customerId"] = "Choose the company whose goods the rake carries."
	}
	site, err := uuid.Parse(in.SiteID)
	if err != nil {
		f["siteId"] = "Choose the rake point."
	}
	rr := strings.TrimSpace(in.RRNo)
	if rr == "" || len([]rune(rr)) > 40 {
		f["rrNo"] = "Give the railway receipt (RR) number."
	}
	if in.PlacedAt.IsZero() || in.PlacedAt.After(time.Now().Add(5*time.Minute)) {
		f["placedAt"] = "Give when the rake was placed at the siding; not in the future."
	}
	type wagon struct {
		no, goods string
		qty       int64
		bags      *int
	}
	var wagons []wagon
	seen := map[string]bool{}
	for _, x := range in.Wagons {
		no, goods, qty := checkWagon(x, f, "wagons")
		if seen[no] {
			f["wagons"] = "Wagon " + no + " is given twice."
		}
		seen[no] = true
		wagons = append(wagons, wagon{no, goods, qty, x.RRBags})
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	var no int
	err = h.tx(q, ResJob, authz.Create, func(tx pgx.Tx) error {
		key, err := once(q, tx, r)
		if err != nil {
			return err
		}
		var cb uuid.UUID
		var from time.Time
		var to *time.Time
		var active bool
		if in.ContractID == "" {
			if contract, err = contractFor(q, tx, branch, customer, istDate(in.PlacedAt)); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, valid_from, valid_to, is_active FROM handling_contracts WHERE id = $1`, contract).Scan(&cb, &from, &to, &active); err != nil || cb != branch || !active {
			return fieldErrors{"contractId": "Choose an active contract of the same branch."}
		}
		d := istDate(in.PlacedAt)
		if d.Before(from) || (to != nil && d.After(*to)) {
			return fieldErrors{"contractId": "The contract's rates do not cover the day the rake was placed."}
		}
		var sb uuid.UUID
		var kind string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind, is_active FROM handling_sites WHERE id = $1`, site).Scan(&sb, &kind, &active); err != nil || sb != branch || !active || kind != "rake_point" {
			return fieldErrors{"siteId": "Choose an active rake point of the same branch."}
		}
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(job_no), 0) + 1 FROM handling_jobs WHERE branch_id = $1`, branch).Scan(&no); err != nil {
			return err
		}
		id = uuid.New()
		ref, err := nextRefNo(q, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_jobs (id, company_id, branch_id, job_no, contract_id, site_id, rr_no, placed_at, created_by, ref_no, rake_date)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, id, q.company, branch, no, contract, site, rr, in.PlacedAt, q.p.UserID, ref, d); err != nil {
			return err
		}
		for _, x := range wagons {
			if _, err := tx.Exec(q.ctx, `INSERT INTO handling_wagons (company_id, job_id, wagon_no, goods, rr_qty, rr_bags) VALUES ($1, $2, $3, $4, $5::numeric, $6)`,
				q.company, id, x.no, x.goods, q3(x.qty), x.bags); err != nil {
				return err
			}
		}
		if full {
			if err := applyRack(q, tx, id, branch, rack); err != nil {
				return err
			}
		}
		if err := keep(q, tx, key, id); err != nil {
			return err
		}
		q.audit(tx, "rake_entered", "handling_job", id.String(), map[string]any{"no": no, "rr": rr, "wagons": len(wagons)})
		return nil
	})
	answer(w, r, err, http.StatusCreated, map[string]any{"id": id, "no": no})
}

func (h *Handler) getJob(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var v *jobView
	err = h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		v, err = loadJob(q, tx, id)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResJob, authz.View, v.BranchID) {
			return errNoAccess
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// lockJob reads a rake for change, checks the user may act at its branch and that it is open.
func lockJob(q *req, tx pgx.Tx, id uuid.UUID, res string, a authz.Action) (branch uuid.UUID, placed time.Time, err error) {
	var status string
	if err = tx.QueryRow(q.ctx, `SELECT branch_id, placed_at, status FROM handling_jobs WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &placed, &status); err != nil {
		return
	}
	if !q.branchAllowed(res, a, branch) {
		err = errNoAccess
		return
	}
	if status != "open" {
		err = problem(http.StatusConflict, "job_not_open", "This rake is "+status+"; its entries can no longer change.")
	}
	return
}

func touch(q *req, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(q.ctx, `UPDATE handling_jobs SET version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`, id, q.p.UserID)
	return err
}

// afterRelease refuses wagon work (unloading, or a truck loaded straight from a wagon) dated after the
// day the rake was released: the wagons have left the siding.
func afterRelease(q *req, tx pgx.Tx, job uuid.UUID, day time.Time, field string) error {
	var released *time.Time
	if err := tx.QueryRow(q.ctx, `SELECT released_at FROM handling_jobs WHERE id = $1`, job).Scan(&released); err != nil {
		return err
	}
	if released != nil && day.After(istDate(*released)) {
		return fieldErrors{field: "The rake was released on " + istDate(*released).Format("02/01/2006") + " and its wagons left; wagon work after that day cannot be entered."}
	}
	return nil
}

// checkDay: a work day from the day the rake was placed to today.
func checkDay(s string, placed time.Time, f fieldErrors, field string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil || d.Before(istDate(placed)) || d.After(istDate(time.Now())) {
		f[field] = "Give a date from the day the rake was placed to today."
	}
	return d
}

func (h *Handler) addWagon(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in wagonIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	no, goods, qty := checkWagon(in, f, "wagonNo")
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var wid uuid.UUID
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_wagons (company_id, job_id, wagon_no, goods, rr_qty, rr_bags) VALUES ($1, $2, $3, $4, $5::numeric, $6) RETURNING id`,
			q.company, id, no, goods, q3(qty), in.RRBags).Scan(&wid); err != nil {
			return err
		}
		q.audit(tx, "wagon_added", "handling_job", id.String(), map[string]any{"wagon": no, "goods": goods, "rrQty": q3(qty)})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": wid})
}

func (h *Handler) addUnload(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		WagonID, GangID, Operation, WorkDate, Quantity string
		Bags, DamagedBags                              *int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	wagon, err := uuid.Parse(in.WagonID)
	if err != nil {
		f["wagonId"] = "Choose the wagon."
	}
	gang, err := uuid.Parse(in.GangID)
	if err != nil {
		f["gangId"] = "Choose the gang that unloaded it."
	}
	if in.Operation != "direct" && in.Operation != "indirect" {
		f["operation"] = "Choose Direct (into trucks) or Indirect (dumped on the platform)."
	}
	qty := parseQty(in.Quantity, f, "quantity")
	if in.Bags != nil && *in.Bags <= 0 {
		f["bags"] = "Give the bags counted, or leave it empty."
	}
	damaged := 0
	if in.DamagedBags != nil {
		damaged = *in.DamagedBags
	}
	if damaged < 0 || (damaged > 0 && in.Bags == nil) || (in.Bags != nil && damaged > *in.Bags) {
		f["damagedBags"] = "Give the torn, wet or burst bags found, no more than the bags counted (and give the bags)."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var uid uuid.UUID
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		branch, placed, err := lockJob(q, tx, id, ResJob, authz.Edit)
		if err != nil {
			return err
		}
		day := checkDay(in.WorkDate, placed, f, "workDate")
		if len(f) > 0 {
			return f
		}
		if err := afterRelease(q, tx, id, day, "workDate"); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_wagons WHERE id = $1 AND job_id = $2)`, wagon, id).Scan(&ok); err != nil || !ok {
			return fieldErrors{"wagonId": "Choose a wagon of this rake."}
		}
		var gb, gtype uuid.UUID
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, is_active, gang_type_id FROM handling_gangs WHERE id = $1`, gang).Scan(&gb, &active, &gtype); err != nil || gb != branch || !active {
			return fieldErrors{"gangId": "Choose an active gang of the same branch."}
		}
		// The gang must have a Labour Charges rate for this work, and bags are needed where the
		// gang or the vendor is paid by the bag.
		var labourBasis, clientBasis *string
		if err := tx.QueryRow(q.ctx, `SELECT
			(SELECT lr.basis FROM handling_labour_rates lr JOIN handling_jobs j ON j.id = $1
			  WHERE lr.branch_id = j.branch_id AND lr.gang_type_id = $2 AND lr.operation = $3 AND (lr.site_id IS NULL OR lr.site_id = j.site_id) AND lr.valid_from <= $4
			  ORDER BY lr.site_id NULLS LAST, lr.valid_from DESC LIMIT 1),
			(SELECT r.basis FROM handling_contract_rates r JOIN handling_services s ON s.id = r.service_id JOIN handling_jobs j ON j.contract_id = r.contract_id
			  WHERE j.id = $1 AND s.kind = $3)`, id, gtype, in.Operation, day).Scan(&labourBasis, &clientBasis); err != nil {
			return err
		}
		if labourBasis == nil {
			return fieldErrors{"gangId": "Set this gang type's " + kindName[in.Operation] + " rate in the Labour Charges Master first."}
		}
		if in.Bags == nil && (*labourBasis == "BAG" || (clientBasis != nil && *clientBasis == "BAG")) {
			return fieldErrors{"bags": "Give the bags: this work is paid by the bag here."}
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_unloads (company_id, job_id, wagon_id, work_date, gang_id, operation, quantity, bags, damaged_bags, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9, $10) RETURNING id`, q.company, id, wagon, day, gang, in.Operation, q3(qty), in.Bags, damaged, q.p.UserID).Scan(&uid); err != nil {
			return err
		}
		q.audit(tx, "wagon_unloaded", "handling_job", id.String(), map[string]any{"unload": uid, "operation": in.Operation, "gang": gang, "quantity": q3(qty)})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": uid})
}

func (h *Handler) addLoad(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		LoadDate, TruckNo, Goods, Source, Quantity, ToKind, GodownID, Party, ChallanNo, VehicleID, DistanceID string
		GrossWt, TareWt, Driver, EwayBillNo, GoodsValue, ConsigneeGstin, EwayExempt, EwayExemptNote           string
		Bags                                                                                                  *int
		Transport                                                                                             *bool
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	truck, goods := strings.ToUpper(strings.TrimSpace(in.TruckNo)), strings.TrimSpace(in.Goods)
	transport := true
	if in.Transport != nil {
		transport = *in.Transport
	}
	var vehicle, distance *uuid.UUID
	if strings.TrimSpace(in.VehicleID) != "" {
		v, err := uuid.Parse(in.VehicleID)
		if err != nil {
			f["vehicleId"] = "Choose the vehicle."
		}
		vehicle = &v
	}
	if strings.TrimSpace(in.DistanceID) != "" {
		d, err := uuid.Parse(in.DistanceID)
		if err != nil {
			f["distanceId"] = "Choose the route from the Distance Master."
		}
		distance = &d
	}
	if transport && vehicle == nil {
		f["vehicleId"] = "Choose the vehicle from the Vehicle Master: this business carries the goods."
	}
	if transport && distance == nil {
		f["distanceId"] = "Choose the route from the Distance Master."
	}
	if vehicle == nil && (truck == "" || len([]rune(truck)) > 20) {
		f["truckNo"] = "Give the truck number."
	}
	if goods == "" {
		f["goods"] = "Choose the goods loaded."
	}
	if in.Source != "wagon" && in.Source != "platform" {
		f["source"] = "Choose from the wagon (Direct) or from the platform."
	}
	qty := parseQty(in.Quantity, f, "quantity")
	var godown *uuid.UUID
	var party *string
	switch in.ToKind {
	case "godown":
		g, err := uuid.Parse(in.GodownID)
		if err != nil {
			f["godownId"] = "Choose the warehouse or godown the truck goes to."
		}
		godown = &g
	case "party":
		party = optText(in.Party)
		if party == nil || len([]rune(*party)) > 80 {
			f["party"] = "Give the vendor's party the truck goes to."
		}
	default:
		f["toKind"] = "Choose where the truck goes: a warehouse or godown, or the vendor's party."
	}
	challan := optText(in.ChallanNo)
	// Weighbridge: gross less tare is the quantity loaded.
	var gross, tare *string
	if strings.TrimSpace(in.GrossWt) != "" || strings.TrimSpace(in.TareWt) != "" {
		g, t := parseQty(in.GrossWt, f, "grossWt"), parseQty(in.TareWt, f, "tareWt")
		if _, bad := f["grossWt"]; !bad && f["tareWt"] == "" && f["quantity"] == "" && g-t != qty {
			f["grossWt"] = "Gross less tare is " + q3(g-t) + " MT; the quantity loaded is " + q3(qty) + " MT."
		}
		gs, ts := q3(g), q3(t)
		gross, tare = &gs, &ts
	}
	driver := optText(in.Driver)
	if driver != nil && len([]rune(*driver)) > 80 {
		f["driver"] = "Give the driver's name, up to 80 characters."
	}
	ew := readEway(in.GoodsValue, in.EwayBillNo, in.EwayExempt, in.EwayExemptNote, f)
	consignee := consigneeGSTIN(in.ConsigneeGstin, f)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var lid uuid.UUID
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		branch, placed, err := lockJob(q, tx, id, ResJob, authz.Edit)
		if err != nil {
			return err
		}
		day := checkDay(in.LoadDate, placed, f, "loadDate")
		if len(f) > 0 {
			return f
		}
		if in.Source == "wagon" {
			if err := afterRelease(q, tx, id, day, "loadDate"); err != nil {
				return err
			}
		}
		if err := checkEway(q, tx, ew, uuid.Nil); err != nil {
			return err
		}
		// A truck to a godown is in transit until the warehouse signs its receipt.
		if godown != nil {
			var gb uuid.UUID
			var kind string
			var active bool
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind, is_active FROM handling_sites WHERE id = $1`, *godown).Scan(&gb, &kind, &active); err != nil || gb != branch || kind == "rake_point" || !active {
				return fieldErrors{"godownId": "Choose an active warehouse or godown of the same branch."}
			}
		}
		var vehicleKind string
		var vehicleTransporter *uuid.UUID
		if vehicle != nil {
			var vb uuid.UUID
			var no string
			var active bool
			var kind string
			var capacity *int64
			var lapsed *string
			if err := tx.QueryRow(q.ctx, `SELECT v.branch_id, v.vehicle_no, v.is_active, v.kind, (v.capacity * 1000)::bigint, v.transporter_id,
				CASE WHEN v.insurance_upto < $2 THEN 'insurance ran out on ' || to_char(v.insurance_upto, 'DD/MM/YYYY')
				     WHEN v.fitness_upto < $2 THEN 'fitness ran out on ' || to_char(v.fitness_upto, 'DD/MM/YYYY')
				     WHEN v.permit_upto < $2 THEN 'permit ran out on ' || to_char(v.permit_upto, 'DD/MM/YYYY')
				     WHEN v.puc_upto < $2 THEN 'PUC ran out on ' || to_char(v.puc_upto, 'DD/MM/YYYY') END
				FROM handling_vehicles v WHERE v.id = $1`, *vehicle, day).
				Scan(&vb, &no, &active, &kind, &capacity, &vehicleTransporter, &lapsed); err != nil || vb != branch || !active {
				return fieldErrors{"vehicleId": "Choose an active vehicle of the same branch."}
			}
			if lapsed != nil && kind != "vendor" {
				return fieldErrors{"vehicleId": "Vehicle " + no + "'s " + *lapsed + "; renew it in the Vehicle Master before loading."}
			}
			if kind == "vendor" && transport {
				return fieldErrors{"transport": "This is the vendor's own vehicle: its carriage is not billed as our transport."}
			}
			if capacity != nil && qty > *capacity {
				return fieldErrors{"quantity": "Vehicle " + no + " carries at most " + q3(*capacity) + " MT."}
			}
			truck = no
			vehicleKind = kind
		}
		var km *string
		if distance != nil {
			// The route starts at this rake's rake point and ends where the truck goes.
			var from uuid.UUID
			var toSite *uuid.UUID
			var toPlace *string
			var k string
			var active bool
			if err := tx.QueryRow(q.ctx, `SELECT d.from_site_id, d.to_site_id, d.to_place, d.km::text, d.is_active FROM handling_distances d WHERE d.id = $1 AND d.branch_id = $2`,
				*distance, branch).Scan(&from, &toSite, &toPlace, &k, &active); err != nil || !active {
				return fieldErrors{"distanceId": "Choose an active route of the same branch."}
			}
			var site uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT site_id FROM handling_jobs WHERE id = $1`, id).Scan(&site); err != nil {
				return err
			}
			if from != site {
				return fieldErrors{"distanceId": "Choose a route that starts at this rake's rake point."}
			}
			if godown != nil && (toSite == nil || *toSite != *godown) {
				return fieldErrors{"distanceId": "Choose the route to that warehouse or godown."}
			}
			if party != nil && toPlace == nil {
				return fieldErrors{"distanceId": "Choose a route to a place, for a truck going to the vendor's party."}
			}
			km = &k
		}
		if transport && in.Bags == nil {
			var basis *string
			if err := tx.QueryRow(q.ctx, `SELECT r.basis FROM handling_contract_rates r JOIN handling_services s ON s.id = r.service_id JOIN handling_jobs j ON j.contract_id = r.contract_id
				WHERE j.id = $1 AND s.kind = 'transport'`, id).Scan(&basis); err != nil && err != pgx.ErrNoRows {
				return err
			}
			if basis != nil && *basis == "BAG" {
				return fieldErrors{"bags": "Give the bags: transport is billed by the bag here."}
			}
		}
		// A truck takes no more than is waiting: Direct goods unloaded and not yet on a truck, or
		// goods lying on the platform.
		var waiting int64
		op := map[string]string{"wagon": "direct", "platform": "indirect"}[in.Source]
		if err := tx.QueryRow(q.ctx, `SELECT
			COALESCE((SELECT (sum(u.quantity) * 1000)::bigint FROM handling_unloads u JOIN handling_wagons w ON w.id = u.wagon_id
			           WHERE u.job_id = $1 AND w.goods = $2 AND u.operation = $3), 0)
			- COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM handling_loads WHERE job_id = $1 AND goods = $2 AND source = $4), 0)`,
			id, goods, op, in.Source).Scan(&waiting); err != nil {
			return err
		}
		if qty > waiting {
			where := "unloaded Direct and not yet on a truck"
			if in.Source == "platform" {
				where = "on the platform"
			}
			return fieldErrors{"quantity": "Only " + q3(max(waiting, 0)) + " MT of " + goods + " is " + where + "."}
		}
		if !transport {
			distance, km = nil, nil
		}
		// A truck from a local transporter or hired direct is owed its hire at the Truck Rate Master
		// rate for the route on the load date: the transporter's own rate before the general one.
		var hire, hireBasis, hireRate *string
		if transport && distance != nil && (vehicleKind == "transporter" || vehicleKind == "direct") {
			var basis string
			var rate int64
			err := tx.QueryRow(q.ctx, `SELECT basis, (rate * 100)::bigint FROM handling_truck_rates
				WHERE distance_id = $1 AND (transporter_id IS NULL OR transporter_id = $2) AND valid_from <= $3
				ORDER BY transporter_id NULLS LAST, valid_from DESC LIMIT 1`, *distance, vehicleTransporter, day).Scan(&basis, &rate)
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldErrors{"distanceId": "Set the Truck Rate Master rate for this route first: this truck's hire comes from it."}
			}
			if err != nil {
				return err
			}
			var n int64
			switch basis {
			case "MT":
				n = qty
			case "BAG":
				if in.Bags == nil {
					return fieldErrors{"bags": "Give the bags: this truck's hire is paid by the bag."}
				}
				n = int64(*in.Bags) * 1000
			case "TRIP":
				n = 1000
			}
			h, r := tax.Money(tax.MulDiv(n, rate, 1, 1000)), tax.Money(rate)
			hire, hireBasis, hireRate = &h, &basis, &r
		}
		// Every truck leaves with a challan: the one given, or the rake's next number.
		if challan == nil {
			var n int
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max((regexp_match(challan_no, '^R[0-9]+/([0-9]+)$'))[1]::int), 0) + 1 FROM handling_loads WHERE job_id = $1`, id).Scan(&n); err != nil {
				return err
			}
			var jobNo int
			if err := tx.QueryRow(q.ctx, `SELECT job_no FROM handling_jobs WHERE id = $1`, id).Scan(&jobNo); err != nil {
				return err
			}
			c := fmt.Sprintf("R%d/%d", jobNo, n)
			challan = &c
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_loads (company_id, job_id, load_date, truck_no, vehicle_id, goods, source, quantity, bags, to_kind, godown_id, party,
			transport, distance_id, km, challan_no, hire_amount, hire_basis, hire_rate, created_by, gross_wt, tare_wt, driver, eway_bill_no, goods_value, consignee_gstin, eway_exempt, eway_exempt_note)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10, $11, $12, $13, $14, $15::numeric, $16, $17::numeric, $18, $19::numeric, $20, $21::numeric, $22::numeric, $23, $24, $25::numeric / 100, $26, $27, $28) RETURNING id`,
			q.company, id, day, truck, vehicle, goods, in.Source, q3(qty), in.Bags, in.ToKind, godown, party, transport, distance, km, challan, hire, hireBasis, hireRate, q.p.UserID,
			gross, tare, driver, ew.number, ew.value, consignee, ew.exempt, ew.note).Scan(&lid); err != nil {
			return err
		}
		q.audit(tx, "truck_loaded", "handling_job", id.String(), map[string]any{"load": lid, "truck": truck, "goods": goods, "source": in.Source, "quantity": q3(qty), "to": in.ToKind})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": lid})
}

// deleteEntry removes an unload or a truck load of an open rake (an unload not yet in a wage bill).
func (h *Handler) deleteEntry(table string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err1 := uuid.Parse(chi.URLParam(r, "jobID"))
		eid, err2 := uuid.Parse(chi.URLParam(r, "entryID"))
		if err1 != nil || err2 != nil {
			reply(w, r, pgx.ErrNoRows)
			return
		}
		q := begin(r)
		var note string
		err := h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
			if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
				return err
			}
			sql := `DELETE FROM handling_loads WHERE id = $1 AND job_id = $2 AND hire_id IS NULL`
			if table == "unloads" {
				sql = `DELETE FROM handling_unloads WHERE id = $1 AND job_id = $2 AND labour_id IS NULL`
			}
			// A truck the warehouse or godown has signed for stays: the warehouse holds those goods now.
			var godown *uuid.UUID
			var goods string
			var day *time.Time
			if table == "loads" {
				var eway *string
				var made time.Time
				if err := tx.QueryRow(q.ctx, `SELECT godown_id, goods, received_on, eway_bill_no, created_at FROM handling_loads WHERE id = $1 AND job_id = $2`, eid, id).
					Scan(&godown, &goods, &day, &eway, &made); err != nil {
					return err
				}
				note = ewayCancelNote(eway, made)
				var linked string
				if err := tx.QueryRow(q.ctx, `SELECT COALESCE((SELECT 'trip cost ' || entry_no FROM handling_job_expenses WHERE load_id = $1 AND cancelled_at IS NULL LIMIT 1),
					(SELECT 'shortage claim ' || claim_no FROM handling_claims WHERE load_id = $1 AND status <> 'cancelled' LIMIT 1), '')`, eid).Scan(&linked); err != nil {
					return err
				}
				if linked != "" {
					return problem(http.StatusConflict, "load_linked", "This truck load has "+linked+"; cancel it first.")
				}
				if day != nil && godown != nil {
					return problem(http.StatusConflict, "load_received", "The warehouse signed for this truck on "+day.Format("02/01/2006")+"; correct its receipt instead of removing it.")
				}
			}
			tag, err := tx.Exec(q.ctx, sql, eid, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return pgx.ErrNoRows
			}
			_ = goods
			q.audit(tx, table+"_removed", "handling_job", id.String(), map[string]any{"entry": eid})
			return touch(q, tx, id)
		})
		if err != nil {
			reply(w, r, err)
			return
		}
		cancelled(w, note)
	}
}

func (h *Handler) releaseJob(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ ReleasedAt time.Time }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		_, placed, err := lockJob(q, tx, id, ResJob, authz.Edit)
		if err != nil {
			return err
		}
		if in.ReleasedAt.IsZero() || in.ReleasedAt.Before(placed) || in.ReleasedAt.After(time.Now().Add(5*time.Minute)) {
			return fieldErrors{"releasedAt": "Give a time after the rake was placed and not in the future."}
		}
		// The wagons leave with the release: no unloading, and no truck loaded from a wagon, after that day.
		var last *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT max(d) FROM (SELECT work_date AS d FROM handling_unloads WHERE job_id = $1
			UNION ALL SELECT load_date FROM handling_loads WHERE job_id = $1 AND source = 'wagon') x`, id).Scan(&last); err != nil {
			return err
		}
		if last != nil && last.After(istDate(in.ReleasedAt)) {
			return fieldErrors{"releasedAt": "Wagon work is entered on " + last.Format("02/01/2006") + ", after this release; give the release after it, or correct that entry."}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_jobs SET released_at = $2, version = version + 1 WHERE id = $1`, id, in.ReleasedAt); err != nil {
			return err
		}
		q.audit(tx, "rake_released", "handling_job", id.String(), map[string]any{"releasedAt": in.ReleasedAt})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// closeJob: an approver closes a released rake once every wagon is unloaded, every Direct tonne is
// on a truck, the platform is clear, and the contract rates every operation used.
func (h *Handler) closeJob(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var v *jobView
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Approve); err != nil {
			return err
		}
		v, err = loadJob(q, tx, id)
		if err != nil {
			return err
		}
		if len(v.Problems) > 0 {
			return problem(http.StatusConflict, "job_not_ready", strings.Join(v.Problems, " "))
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_jobs SET status = 'closed', closed_by = $2, closed_at = now(), version = version + 1 WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		// The rake is billed at the contract's rates as they stand at closing.
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_job_rates (job_id, service_id, company_id, basis, client_rate)
			SELECT $1, r.service_id, r.company_id, r.basis, r.client_rate FROM handling_contract_rates r WHERE r.contract_id = (SELECT contract_id FROM handling_jobs WHERE id = $1)`, id); err != nil {
			return err
		}
		// The gangs' wage bills and the hired trucks' hire bills are made by themselves now.
		if _, err := postRakeExpenses(q, tx, id); err != nil {
			return postErr(err)
		}
		q.audit(tx, "rake_closed", "handling_job", id.String(), map[string]any{"no": v.No, "amount": v.Amount, "wages": v.Wages})
		v.Status = "closed"
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// cancelJob cancels an open rake with nothing unloaded, with a reason.
func (h *Handler) cancelJob(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ Reason string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if len([]rune(reason)) < 3 || len([]rune(reason)) > 200 {
		reply(w, r, fieldErrors{"reason": "Say why the rake is cancelled (3 to 200 characters)."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Approve); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `SELECT (SELECT count(*) FROM handling_unloads WHERE job_id = $1) + (SELECT count(*) FROM handling_loads WHERE job_id = $1)`, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return problem(http.StatusConflict, "job_has_work", "This rake has unloading or trucks entered; remove them first, or close and bill it.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_jobs SET status = 'cancelled', cancel_reason = $2, version = version + 1 WHERE id = $1`, id, reason); err != nil {
			return err
		}
		q.audit(tx, "rake_cancelled", "handling_job", id.String(), map[string]any{"reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

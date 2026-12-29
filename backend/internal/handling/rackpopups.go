package handling

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// The four Rack Receive popups (Rajan's screens, 29 Dec 2026): Admin Charge, Wagon Entry,
// Distribution and Delivery Challan (Local and Rack Movement). See migration 00006.

type adminChargeView struct {
	ID      uuid.UUID `json:"id"`
	ItemID  uuid.UUID `json:"itemId"`
	Item    string    `json:"item"`
	Amount  string    `json:"amount"`
	Remarks *string   `json:"remarks"`
}

type wagonEntryView struct {
	ID        uuid.UUID  `json:"id"`
	WagonNo   string     `json:"wagonNo"`
	ProductID *uuid.UUID `json:"productId"`
	Product   string     `json:"product"`
	Quantity  *string    `json:"quantity"`
	Alt       *string    `json:"altQuantity"`
	Shortage  string     `json:"shortage"`
	Excess    string     `json:"excess"`
	Total     string     `json:"total"`
	Direct    string     `json:"direct"`
	Indirect  string     `json:"indirect"`
	GangID    *uuid.UUID `json:"gangId"`
	Gang      *string    `json:"gang"`
	Remarks   *string    `json:"remarks"`
	Billed    bool       `json:"billed"` // its unloading is in a gang's wage bill
}

type distributionView struct {
	ID            uuid.UUID `json:"id"`
	ProductID     uuid.UUID `json:"productId"`
	Product       string    `json:"product"`
	Wagons        int       `json:"wagons"`
	Quantity      string    `json:"quantity"`
	Alt           *string   `json:"altQuantity"`
	Shortage      string    `json:"shortage"`
	Excess        string    `json:"excess"`
	Total         string    `json:"total"`
	TransporterID uuid.UUID `json:"transporterId"`
	Transporter   string    `json:"transporter"`
	WarehouseID   uuid.UUID `json:"warehouseId"`
	Warehouse     string    `json:"warehouse"`
	Remarks       *string   `json:"remarks"`
	Version       int       `json:"version"`
}

type challanView struct {
	ID            uuid.UUID  `json:"id"`
	Movement      string     `json:"movement"`
	ChallanNo     string     `json:"challanNo"`
	ManualNo      string     `json:"manualNo"`
	Date          string     `json:"date"`
	ProductID     uuid.UUID  `json:"productId"`
	Product       string     `json:"product"`
	Quantity      string     `json:"quantity"`
	Alt           *string    `json:"altQuantity"`
	VehicleID     *uuid.UUID `json:"vehicleId"`
	TruckNo       string     `json:"truckNo"`
	TransporterID uuid.UUID  `json:"transporterId"`
	Transporter   string     `json:"transporter"`
	WarehouseID   uuid.UUID  `json:"warehouseId"`
	Warehouse     string     `json:"warehouse"`
	GodownID      uuid.UUID  `json:"godownId"`
	Godown        string     `json:"godown"`
	Shortage      string     `json:"shortage"`
	Excess        string     `json:"excess"`
	Total         string     `json:"total"`
	GangID        *uuid.UUID `json:"gangId"`
	Gang          *string    `json:"gang"`
	Remarks       *string    `json:"remarks"`
	WHPartyID     *uuid.UUID `json:"whPartyId"`
	WHParty       *string    `json:"whParty"`
	ConsigneeID   *uuid.UUID `json:"consigneeId"`
	Consignee     *string    `json:"consignee"`
	ConsignorID   *uuid.UUID `json:"consignorId"`
	Consignor     *string    `json:"consignor"`
	Status        string     `json:"status"`
	Version       int        `json:"version"`
}

type rackTotals struct {
	Received    string `json:"received"`    // Rack Received Products, packs
	Handled     string `json:"handled"`     // wagon entries, packs by the RR
	HandledNet  string `json:"handledNet"`  // wagon entries' total quantity (less shortage, plus excess)
	Distributed string `json:"distributed"` // Distribution, packs
	Moved       string `json:"moved"`       // active challans, packs
	AdminAmount string `json:"adminAmount"`
}

// loadPopups fills the popups' lists and totals into the rake's view.
func loadPopups(q *req, tx pgx.Tx, k *rackView, job uuid.UUID) error {
	k.AdminCharges, k.WagonEntries, k.Distributions, k.Challans = []adminChargeView{}, []wagonEntryView{}, []distributionView{}, []challanView{}
	rows, err := tx.Query(q.ctx, `SELECT a.id, a.item_id, i.name, (a.amount * 100)::bigint, a.remarks FROM handling_admin_charges a JOIN items i ON i.id = a.item_id
		WHERE a.job_id = $1 ORDER BY a.created_at, a.id`, job)
	if err != nil {
		return err
	}
	var admin int64
	for rows.Next() {
		var x adminChargeView
		var amt int64
		if err := rows.Scan(&x.ID, &x.ItemID, &x.Item, &amt, &x.Remarks); err != nil {
			rows.Close()
			return err
		}
		x.Amount, admin = tax.Money(amt), admin+amt
		k.AdminCharges = append(k.AdminCharges, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(q.ctx, `
		SELECT w.id, w.wagon_no, w.product_id, COALESCE(i.name, w.goods), (w.unit_qty * 1000)::bigint,
		       (COALESCE((SELECT round(w.unit_qty * s.quantity * u.base_factor / 1000, 3) FROM packing_sizes s JOIN companies c ON c.id = w.company_id
		                   JOIN units_of_measure u ON u.group_id = c.group_id AND u.code = s.unit_code AND u.dimension = 'mass' WHERE s.id = p.packing_size_id), w.rr_qty) * 1000)::bigint, (w.shortage * 1000)::bigint, (w.excess * 1000)::bigint,
		       COALESCE(w.rr_bags, 0),
		       COALESCE((SELECT sum(bags) FROM handling_unloads WHERE wagon_id = w.id AND operation = 'direct'), 0),
		       COALESCE((SELECT sum(bags) FROM handling_unloads WHERE wagon_id = w.id AND operation = 'indirect'), 0),
		       w.gang_id, g.name || ' (' || t.name || ')', w.remarks,
		       EXISTS (SELECT 1 FROM handling_unloads WHERE wagon_id = w.id AND labour_id IS NOT NULL)
		  FROM handling_wagons w LEFT JOIN handling_rake_products p ON p.id = w.product_id LEFT JOIN items i ON i.id = p.item_id
		  LEFT JOIN handling_gangs g ON g.id = w.gang_id LEFT JOIN handling_gang_types t ON t.id = g.gang_type_id
		 WHERE w.job_id = $1 ORDER BY w.wagon_no`, job)
	if err != nil {
		return err
	}
	var handled, handledNet int64
	for rows.Next() {
		var x wagonEntryView
		var unit *int64
		var alt, sh, ex int64
		var bags, d, in int64
		if err := rows.Scan(&x.ID, &x.WagonNo, &x.ProductID, &x.Product, &unit, &alt, &sh, &ex, &bags, &d, &in, &x.GangID, &x.Gang, &x.Remarks, &x.Billed); err != nil {
			rows.Close()
			return err
		}
		if unit != nil {
			s := q3(*unit)
			x.Quantity = &s
			handled += *unit
		}
		a := q3(alt)
		x.Alt = &a
		x.Shortage, x.Excess = q3(sh), q3(ex)
		x.Total, x.Direct, x.Indirect = q3(bags*1000), q3(d*1000), q3(in*1000)
		handledNet += bags * 1000
		k.WagonEntries = append(k.WagonEntries, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(q.ctx, `
		SELECT d.id, d.product_id, i.name, d.wagons, (d.quantity * 1000)::bigint, (d.alt_quantity * 1000)::bigint, (d.shortage * 1000)::bigint, (d.excess * 1000)::bigint,
		       d.transporter_id, t.name, d.warehouse_id, s.name, d.remarks, d.version
		  FROM handling_distributions d JOIN handling_rake_products p ON p.id = d.product_id JOIN items i ON i.id = p.item_id
		  JOIN handling_transporters t ON t.id = d.transporter_id JOIN handling_sites s ON s.id = d.warehouse_id
		 WHERE d.job_id = $1 ORDER BY d.created_at, d.id`, job)
	if err != nil {
		return err
	}
	var distributed int64
	for rows.Next() {
		var x distributionView
		var qty, sh, ex int64
		var alt *int64
		if err := rows.Scan(&x.ID, &x.ProductID, &x.Product, &x.Wagons, &qty, &alt, &sh, &ex, &x.TransporterID, &x.Transporter, &x.WarehouseID, &x.Warehouse, &x.Remarks, &x.Version); err != nil {
			rows.Close()
			return err
		}
		x.Quantity, x.Shortage, x.Excess, x.Total = q3(qty), q3(sh), q3(ex), q3(qty-sh+ex)
		if alt != nil {
			s := q3(*alt)
			x.Alt = &s
		}
		distributed += qty
		k.Distributions = append(k.Distributions, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(q.ctx, `
		SELECT c.id, c.movement, c.challan_no, c.manual_no, c.challan_date::text, c.product_id, i.name, (c.quantity * 1000)::bigint, (c.alt_quantity * 1000)::bigint,
		       c.vehicle_id, c.truck_no, c.transporter_id, t.name, c.warehouse_id, wh.name, c.godown_id, gd.name || COALESCE(' (' || wh.code || ')', ''),
		       (c.shortage * 1000)::bigint, (c.excess * 1000)::bigint, c.gang_id, g.name || ' (' || gt.name || ')', c.remarks,
		       c.wh_party_id, wp.name, c.consignee_id, ce.name, c.consignor_id, co.name, c.status, c.version
		  FROM handling_challans c JOIN handling_rake_products p ON p.id = c.product_id JOIN items i ON i.id = p.item_id
		  JOIN handling_transporters t ON t.id = c.transporter_id JOIN handling_sites wh ON wh.id = c.warehouse_id JOIN handling_sites gd ON gd.id = c.godown_id
		  LEFT JOIN handling_gangs g ON g.id = c.gang_id LEFT JOIN handling_gang_types gt ON gt.id = g.gang_type_id
		  LEFT JOIN handling_parties wp ON wp.id = c.wh_party_id LEFT JOIN handling_parties ce ON ce.id = c.consignee_id LEFT JOIN handling_parties co ON co.id = c.consignor_id
		 WHERE c.job_id = $1 ORDER BY c.movement, c.challan_no`, job)
	if err != nil {
		return err
	}
	var moved int64
	for rows.Next() {
		var x challanView
		var qty, sh, ex int64
		var alt *int64
		if err := rows.Scan(&x.ID, &x.Movement, &x.ChallanNo, &x.ManualNo, &x.Date, &x.ProductID, &x.Product, &qty, &alt, &x.VehicleID, &x.TruckNo, &x.TransporterID, &x.Transporter,
			&x.WarehouseID, &x.Warehouse, &x.GodownID, &x.Godown, &sh, &ex, &x.GangID, &x.Gang, &x.Remarks, &x.WHPartyID, &x.WHParty, &x.ConsigneeID, &x.Consignee,
			&x.ConsignorID, &x.Consignor, &x.Status, &x.Version); err != nil {
			rows.Close()
			return err
		}
		x.Quantity, x.Shortage, x.Excess, x.Total = q3(qty), q3(sh), q3(ex), q3(qty-sh+ex)
		if alt != nil {
			s := q3(*alt)
			x.Alt = &s
		}
		if x.Status == "active" {
			moved += qty - sh + ex
		}
		k.Challans = append(k.Challans, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var received int64
	for _, p := range k.Products {
		v, _ := tax.ParseFixed(p.Quantity, tax.ScaleQty)
		received += v
	}
	k.Totals = rackTotals{Received: q3(received), Handled: q3(handled), HandledNet: q3(handledNet), Distributed: q3(distributed), Moved: q3(moved), AdminAmount: tax.Money(admin)}
	return nil
}

// lineInfo is a rake product line's goods name (the item's name: the wagons' and trucks' goods) and
// what one pack weighs in MT, from the pack's weight or the item's unit of mass.
func lineInfo(q *req, tx pgx.Tx, job, line uuid.UUID) (goods string, perMT *string, err error) {
	err = tx.QueryRow(q.ctx, `
		SELECT left(i.name, 60), COALESCE(
		         (SELECT trim_scale(s.quantity * u.base_factor / 1000)::text FROM packing_sizes s JOIN units_of_measure u ON u.group_id = c.group_id AND u.code = s.unit_code AND u.dimension = 'mass' WHERE s.id = p.packing_size_id),
		         (SELECT trim_scale(u.base_factor / 1000)::text FROM units_of_measure u WHERE u.group_id = c.group_id AND u.code = i.unit AND u.dimension = 'mass'))
		  FROM handling_rake_products p JOIN items i ON i.id = p.item_id JOIN companies c ON c.id = p.company_id
		 WHERE p.id = $1 AND p.job_id = $2`, line, job).Scan(&goods, &perMT)
	if err == pgx.ErrNoRows {
		err = fieldErrors{"productId": "Choose a product of this rake's Rack Received Products."}
	}
	return
}

// toMT is packs (thousandths) in MT (thousandths), to 3 decimals.
func toMT(q *req, tx pgx.Tx, packs int64, perMT *string) (int64, error) {
	if perMT == nil {
		return 0, fieldErrors{"productId": "Pick the product's pack weighed in kg (or an item counted in a unit of mass) in Rack Received Products: MT is worked out from it."}
	}
	var mt int64
	err := tx.QueryRow(q.ctx, `SELECT (round($1::numeric * $2::numeric, 3) * 1000)::bigint`, q3(packs), *perMT).Scan(&mt)
	return mt, err
}

func packsIn(s string, f fieldErrors, field string, positive bool) int64 {
	s = strings.TrimSpace(s)
	if s == "" && !positive {
		return 0
	}
	v, err := tax.ParseFixed(s, tax.ScaleQty)
	if err != nil || v < 0 || (positive && v == 0) || v%1000 != 0 {
		f[field] = "Give whole packs (bags)."
		if !positive {
			f[field] = "Give whole packs (bags), 0 or more."
		}
	}
	return v
}

func optUUID(s string, f fieldErrors, field string) *uuid.UUID {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	u, err := uuid.Parse(s)
	if err != nil {
		f[field] = "Choose from the list."
		return nil
	}
	return &u
}

func jobLine(r *http.Request, param string) (uuid.UUID, *uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		return id, nil, false
	}
	if param == "" {
		return id, nil, true
	}
	l, err := uuid.Parse(chi.URLParam(r, param))
	if err != nil {
		return id, nil, false
	}
	return id, &l, true
}

// ---------- Admin Charge ----------

func (h *Handler) saveAdminCharge(w http.ResponseWriter, r *http.Request) {
	id, line, ok := jobLine(r, "lineID")
	if !ok && chi.URLParam(r, "lineID") != "" {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ ItemID, Amount, Remarks string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	item, err := uuid.Parse(in.ItemID)
	if err != nil {
		f["itemId"] = "Choose the particular."
	}
	amt, err := tax.ParseFixed(strings.TrimSpace(in.Amount), 2)
	if err != nil || amt <= 0 {
		f["amount"] = "Give an amount above 0 with up to 2 decimals."
	}
	remarks := rackText(in.Remarks, 200, f, "remarks", "Use up to 200 characters.")
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var saved uuid.UUID
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
			return err
		}
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM items WHERE id = $1 AND company_id = $2`, item, q.company).Scan(&active); err != nil || !active {
			return fieldErrors{"itemId": "Choose an active particular of this company."}
		}
		if line == nil {
			if err := tx.QueryRow(q.ctx, `INSERT INTO handling_admin_charges (company_id, job_id, item_id, amount, remarks, created_by) VALUES ($1, $2, $3, $4::numeric, $5, $6) RETURNING id`,
				q.company, id, item, tax.Money(amt), remarks, q.p.UserID).Scan(&saved); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(q.ctx, `UPDATE handling_admin_charges SET item_id = $3, amount = $4::numeric, remarks = $5 WHERE id = $1 AND job_id = $2`, *line, id, item, tax.Money(amt), remarks)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return pgx.ErrNoRows
			}
			saved = *line
		}
		q.audit(tx, "admin_charge_saved", "handling_job", id.String(), map[string]any{"line": saved, "amount": tax.Money(amt)})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, map[bool]int{true: http.StatusCreated, false: http.StatusOK}[line == nil], map[string]any{"id": saved})
}

// deleteSQL is each popup list's delete: a fixed statement, never a built one.
var deleteSQL = map[string]string{
	"admin_charge_removed": `DELETE FROM handling_admin_charges WHERE id = $1 AND job_id = $2`,
	"distribution_removed": `DELETE FROM handling_distributions WHERE id = $1 AND job_id = $2`,
}

func (h *Handler) deleteRow(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, line, ok := jobLine(r, "lineID")
		if !ok {
			reply(w, r, pgx.ErrNoRows)
			return
		}
		q := begin(r)
		err := h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
			if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
				return err
			}
			tag, err := tx.Exec(q.ctx, deleteSQL[action], *line, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return pgx.ErrNoRows
			}
			q.audit(tx, action, "handling_job", id.String(), map[string]any{"line": *line})
			return touch(q, tx, id)
		})
		if err != nil {
			reply(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// ---------- Wagon Entry ----------

type wagonEntryIn struct {
	WagonNo, ProductID, Quantity, Shortage, Excess, Indirect, GangID, Remarks string
}

// trucksCovered refuses a change that would leave trucks loaded with more than was unloaded: Direct
// goods loaded off the wagons, or goods loaded from the platform.
func trucksCovered(q *req, tx pgx.Tx, job uuid.UUID, goods string) error {
	var direct, fromWagon, indirect, fromPlatform int64
	if err := tx.QueryRow(q.ctx, `SELECT
		COALESCE((SELECT (sum(u.quantity) * 1000)::bigint FROM handling_unloads u JOIN handling_wagons w ON w.id = u.wagon_id WHERE u.job_id = $1 AND w.goods = $2 AND u.operation = 'direct'), 0),
		COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM handling_loads WHERE job_id = $1 AND goods = $2 AND source = 'wagon'), 0),
		COALESCE((SELECT (sum(u.quantity) * 1000)::bigint FROM handling_unloads u JOIN handling_wagons w ON w.id = u.wagon_id WHERE u.job_id = $1 AND w.goods = $2 AND u.operation = 'indirect'), 0),
		COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM handling_loads WHERE job_id = $1 AND goods = $2 AND source = 'platform'), 0)`, job, goods).Scan(&direct, &fromWagon, &indirect, &fromPlatform); err != nil {
		return err
	}
	if fromWagon > direct || fromPlatform > indirect {
		return problem(http.StatusConflict, "trucks_loaded", "Trucks already carry "+goods+" from this unloading; cancel those delivery challans first.")
	}
	return nil
}

func (h *Handler) saveWagonEntry(w http.ResponseWriter, r *http.Request) {
	id, line, ok := jobLine(r, "wagonID")
	if !ok && chi.URLParam(r, "wagonID") != "" {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in wagonEntryIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	no := strings.ToUpper(strings.TrimSpace(in.WagonNo))
	if no == "" || len([]rune(no)) > 20 {
		f["wagonNo"] = "Give the wagon number, up to 20 characters."
	}
	product, err := uuid.Parse(in.ProductID)
	if err != nil {
		f["productId"] = "Choose the product."
	}
	qty := packsIn(in.Quantity, f, "quantity", true)
	short := packsIn(in.Shortage, f, "shortage", false)
	excess := packsIn(in.Excess, f, "excess", false)
	indirect := packsIn(in.Indirect, f, "indirect", false)
	total := qty - short + excess
	if total <= 0 && f["quantity"] == "" {
		f["shortage"] = "The shortage leaves nothing in the wagon."
	}
	if indirect > total && f["indirect"] == "" {
		f["indirect"] = "Indirect is more than the wagon's total quantity."
	}
	gang, err := uuid.Parse(in.GangID)
	if err != nil {
		f["gangId"] = "Choose the labour gang that unloaded it."
	}
	remarks := rackText(in.Remarks, 200, f, "remarks", "Use up to 200 characters.")
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var saved uuid.UUID
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		branch, placed, err := lockJob(q, tx, id, ResJob, authz.Edit)
		if err != nil {
			return err
		}
		goods, perMT, err := lineInfo(q, tx, id, product)
		if err != nil {
			return err
		}
		var gb uuid.UUID
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, is_active FROM handling_gangs WHERE id = $1`, gang).Scan(&gb, &active); err != nil || gb != branch || !active {
			return fieldErrors{"gangId": "Choose an active gang of the rake's branch."}
		}
		var lineQty, others int64
		if err := tx.QueryRow(q.ctx, `SELECT (quantity * 1000)::bigint, COALESCE((SELECT (sum(unit_qty) * 1000)::bigint FROM handling_wagons WHERE product_id = $1 AND id IS DISTINCT FROM $2), 0)
			FROM handling_rake_products WHERE id = $1`, product, line).Scan(&lineQty, &others); err != nil {
			return err
		}
		if others+qty > lineQty {
			return fieldErrors{"quantity": "Rack Received Products has " + q3(lineQty) + " of this product; other wagons already take " + q3(others) + "."}
		}
		totalMT, err := toMT(q, tx, total, perMT)
		if err != nil {
			return err
		}
		indMT, err := toMT(q, tx, indirect, perMT)
		if err != nil {
			return err
		}
		day := istDate(placed)
		var oldGoods string
		if line == nil {
			saved = uuid.New()
			if _, err := tx.Exec(q.ctx, `INSERT INTO handling_wagons (id, company_id, job_id, wagon_no, goods, rr_qty, rr_bags, product_id, unit_qty, shortage, excess, gang_id, remarks)
				VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9::numeric, $10::numeric, $11::numeric, $12, $13)`,
				saved, q.company, id, no, goods, q3(totalMT), total/1000, product, q3(qty), q3(short), q3(excess), gang, remarks); err != nil {
				return err
			}
		} else {
			saved = *line
			var billed bool
			if err := tx.QueryRow(q.ctx, `SELECT goods, EXISTS (SELECT 1 FROM handling_unloads WHERE wagon_id = $1 AND labour_id IS NOT NULL) FROM handling_wagons WHERE id = $1 AND job_id = $2`, saved, id).Scan(&oldGoods, &billed); err != nil {
				return err
			}
			if billed {
				return problem(http.StatusConflict, "wages_billed", "This wagon's unloading is in a gang's wage bill; cancel that bill first.")
			}
			if _, err := tx.Exec(q.ctx, `DELETE FROM handling_unloads WHERE wagon_id = $1`, saved); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `UPDATE handling_wagons SET wagon_no = $2, goods = $3, rr_qty = $4::numeric, rr_bags = $5, product_id = $6, unit_qty = $7::numeric, shortage = $8::numeric,
				excess = $9::numeric, gang_id = $10, remarks = $11 WHERE id = $1`, saved, no, goods, q3(totalMT), total/1000, product, q3(qty), q3(short), q3(excess), gang, remarks); err != nil {
				return err
			}
		}
		// The unloading: Direct is the total less Indirect.
		for _, u := range []struct {
			op       string
			bags, mt int64
		}{{"direct", total - indirect, totalMT - indMT}, {"indirect", indirect, indMT}} {
			if u.bags <= 0 || u.mt <= 0 {
				continue
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO handling_unloads (company_id, job_id, wagon_id, work_date, gang_id, operation, quantity, bags, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9)`, q.company, id, saved, day, gang, u.op, q3(u.mt), u.bags/1000, q.p.UserID); err != nil {
				return err
			}
		}
		for _, g := range []string{goods, oldGoods} {
			if g == "" {
				continue
			}
			if err := trucksCovered(q, tx, id, g); err != nil {
				return err
			}
		}
		q.audit(tx, "wagon_entry_saved", "handling_job", id.String(), map[string]any{"wagon": no, "qty": q3(qty), "indirect": q3(indirect)})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, map[bool]int{true: http.StatusCreated, false: http.StatusOK}[line == nil], map[string]any{"id": saved})
}

func (h *Handler) deleteWagonEntry(w http.ResponseWriter, r *http.Request) {
	id, line, ok := jobLine(r, "wagonID")
	if !ok {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	err := h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
			return err
		}
		var goods string
		var billed bool
		if err := tx.QueryRow(q.ctx, `SELECT goods, EXISTS (SELECT 1 FROM handling_unloads WHERE wagon_id = $1 AND labour_id IS NOT NULL) FROM handling_wagons WHERE id = $1 AND job_id = $2`, *line, id).Scan(&goods, &billed); err != nil {
			return err
		}
		if billed {
			return problem(http.StatusConflict, "wages_billed", "This wagon's unloading is in a gang's wage bill; cancel that bill first.")
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM handling_wagons WHERE id = $1`, *line); err != nil {
			return err
		}
		if err := trucksCovered(q, tx, id, goods); err != nil {
			return err
		}
		q.audit(tx, "wagon_entry_removed", "handling_job", id.String(), map[string]any{"wagon": *line})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Distribution ----------

type distributionIn struct {
	ProductID, Quantity, Shortage, Excess, TransporterID, WarehouseID, Remarks string
	Wagons                                                                     int
	Version                                                                    int
}

func checkTransporterWarehouse(q *req, tx pgx.Tx, branch, transporter, warehouse uuid.UUID) error {
	var tb uuid.UUID
	var active bool
	if err := tx.QueryRow(q.ctx, `SELECT branch_id, is_active FROM handling_transporters WHERE id = $1`, transporter).Scan(&tb, &active); err != nil || tb != branch || !active {
		return fieldErrors{"transporterId": "Choose an active transporter of the rake's branch."}
	}
	var kind string
	if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind, is_active FROM handling_sites WHERE id = $1`, warehouse).Scan(&tb, &kind, &active); err != nil || tb != branch || !active || kind != "warehouse" {
		return fieldErrors{"warehouseId": "Choose an active warehouse of the rake's branch."}
	}
	return nil
}

func distributionLimit(q *req, tx pgx.Tx, product uuid.UUID, line *uuid.UUID, qty int64) error {
	var lineQty, others int64
	if err := tx.QueryRow(q.ctx, `SELECT (quantity * 1000)::bigint, COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM handling_distributions WHERE product_id = $1 AND id IS DISTINCT FROM $2), 0)
		FROM handling_rake_products WHERE id = $1`, product, line).Scan(&lineQty, &others); err != nil {
		return err
	}
	if others+qty > lineQty {
		return fieldErrors{"quantity": "Rack Received Products has " + q3(lineQty) + " of this product; " + q3(others) + " is already distributed."}
	}
	return nil
}

func (h *Handler) saveDistribution(w http.ResponseWriter, r *http.Request) {
	id, line, ok := jobLine(r, "lineID")
	if !ok && chi.URLParam(r, "lineID") != "" {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in distributionIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	product, err := uuid.Parse(in.ProductID)
	if err != nil {
		f["productId"] = "Choose the product."
	}
	qty := packsIn(in.Quantity, f, "quantity", true)
	short := packsIn(in.Shortage, f, "shortage", false)
	excess := packsIn(in.Excess, f, "excess", false)
	if qty-short+excess <= 0 && f["quantity"] == "" {
		f["shortage"] = "The shortage leaves nothing."
	}
	if in.Wagons < 0 || in.Wagons > 99 {
		f["wagons"] = "Give 0 to 99 wagons."
	}
	transporter, err := uuid.Parse(in.TransporterID)
	if err != nil {
		f["transporterId"] = "Choose the transporter."
	}
	warehouse, err := uuid.Parse(in.WarehouseID)
	if err != nil {
		f["warehouseId"] = "Choose the warehouse."
	}
	remarks := rackText(in.Remarks, 200, f, "remarks", "Use up to 200 characters.")
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var saved uuid.UUID
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		branch, _, err := lockJob(q, tx, id, ResJob, authz.Edit)
		if err != nil {
			return err
		}
		_, perMT, err := lineInfo(q, tx, id, product)
		if err != nil {
			return err
		}
		if err := checkTransporterWarehouse(q, tx, branch, transporter, warehouse); err != nil {
			return err
		}
		if err := distributionLimit(q, tx, product, line, qty); err != nil {
			return err
		}
		var alt *string
		if perMT != nil {
			mt, err := toMT(q, tx, qty, perMT)
			if err != nil {
				return err
			}
			s := q3(mt)
			alt = &s
		}
		if line == nil {
			if err := tx.QueryRow(q.ctx, `INSERT INTO handling_distributions (company_id, job_id, product_id, wagons, quantity, alt_quantity, shortage, excess, transporter_id, warehouse_id, remarks, created_by)
				VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7::numeric, $8::numeric, $9, $10, $11, $12) RETURNING id`,
				q.company, id, product, in.Wagons, q3(qty), alt, q3(short), q3(excess), transporter, warehouse, remarks, q.p.UserID).Scan(&saved); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(q.ctx, `UPDATE handling_distributions SET product_id = $3, wagons = $4, quantity = $5::numeric, alt_quantity = $6::numeric, shortage = $7::numeric, excess = $8::numeric,
				transporter_id = $9, warehouse_id = $10, remarks = $11, version = version + 1 WHERE id = $1 AND job_id = $2 AND ($12 = 0 OR version = $12)`,
				*line, id, product, in.Wagons, q3(qty), alt, q3(short), q3(excess), transporter, warehouse, remarks, in.Version)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return problem(http.StatusConflict, "stale", "This line was changed or removed meanwhile; reload the rake.")
			}
			saved = *line
		}
		q.audit(tx, "distribution_saved", "handling_job", id.String(), map[string]any{"line": saved, "qty": q3(qty)})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, map[bool]int{true: http.StatusCreated, false: http.StatusOK}[line == nil], map[string]any{"id": saved})
}

// transferDistribution moves part of a distribution line to another transporter or warehouse.
func (h *Handler) transferDistribution(w http.ResponseWriter, r *http.Request) {
	id, line, ok := jobLine(r, "lineID")
	if !ok {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Quantity, TransporterID, WarehouseID string
		Wagons                               int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	qty := packsIn(in.Quantity, f, "quantity", true)
	transporter, err := uuid.Parse(in.TransporterID)
	if err != nil {
		f["transporterId"] = "Choose the transporter."
	}
	warehouse, err := uuid.Parse(in.WarehouseID)
	if err != nil {
		f["warehouseId"] = "Choose the warehouse."
	}
	if in.Wagons < 0 {
		f["wagons"] = "Give 0 or more wagons."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var moved uuid.UUID
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		branch, _, err := lockJob(q, tx, id, ResJob, authz.Edit)
		if err != nil {
			return err
		}
		if err := checkTransporterWarehouse(q, tx, branch, transporter, warehouse); err != nil {
			return err
		}
		var product uuid.UUID
		var have int64
		var wagons int
		if err := tx.QueryRow(q.ctx, `SELECT product_id, (quantity * 1000)::bigint, wagons FROM handling_distributions WHERE id = $1 AND job_id = $2 FOR UPDATE`, *line, id).Scan(&product, &have, &wagons); err != nil {
			return err
		}
		if qty > have {
			return fieldErrors{"quantity": "This line has " + q3(have) + " to transfer."}
		}
		if in.Wagons > wagons {
			return fieldErrors{"wagons": fmt.Sprintf("This line has %d wagons.", wagons)}
		}
		_, perMT, err := lineInfo(q, tx, id, product)
		if err != nil {
			return err
		}
		alt := func(v int64) (*string, error) {
			if perMT == nil {
				return nil, nil
			}
			mt, err := toMT(q, tx, v, perMT)
			s := q3(mt)
			return &s, err
		}
		newAlt, err := alt(qty)
		if err != nil {
			return err
		}
		if qty == have {
			if _, err := tx.Exec(q.ctx, `UPDATE handling_distributions SET transporter_id = $2, warehouse_id = $3, version = version + 1 WHERE id = $1`, *line, transporter, warehouse); err != nil {
				return err
			}
			moved = *line
		} else {
			restAlt, err := alt(have - qty)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `UPDATE handling_distributions SET quantity = $2::numeric, alt_quantity = $3::numeric, wagons = wagons - $4, version = version + 1 WHERE id = $1`,
				*line, q3(have-qty), restAlt, in.Wagons); err != nil {
				return err
			}
			if err := tx.QueryRow(q.ctx, `INSERT INTO handling_distributions (company_id, job_id, product_id, wagons, quantity, alt_quantity, transporter_id, warehouse_id, remarks, created_by)
				VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7, $8, 'Transferred', $9) RETURNING id`, q.company, id, product, in.Wagons, q3(qty), newAlt, transporter, warehouse, q.p.UserID).Scan(&moved); err != nil {
				return err
			}
		}
		q.audit(tx, "distribution_transferred", "handling_job", id.String(), map[string]any{"from": *line, "to": moved, "qty": q3(qty)})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": moved})
}

// ---------- Delivery Challan ----------

type challanIn struct {
	Movement, ManualNo, ProductID, Quantity, VehicleID, TruckNo, TransporterID, WarehouseID, GodownID string
	Shortage, Excess, GangID, Remarks, WHPartyID, ConsigneeID, ConsignorID                            string
	Version                                                                                           int
}

type challanRow struct {
	movement                                   string
	product, transporter, warehouse, godown    uuid.UUID
	vehicle, gang, whParty, consignee, consign *uuid.UUID
	qty, short, excess                         int64
	truck, manual                              string
	remarks                                    *string
}

func readChallan(in challanIn) (challanRow, fieldErrors) {
	f := fieldErrors{}
	c := challanRow{movement: in.Movement}
	if c.movement != "local" && c.movement != "rack" {
		f["movement"] = "Choose Local Movement or Rack Movement."
	}
	var err error
	if c.product, err = uuid.Parse(in.ProductID); err != nil {
		f["productId"] = "Choose the product."
	}
	c.qty = packsIn(in.Quantity, f, "quantity", true)
	c.short = packsIn(in.Shortage, f, "shortage", false)
	c.excess = packsIn(in.Excess, f, "excess", false)
	if c.qty-c.short+c.excess <= 0 && f["quantity"] == "" {
		f["shortage"] = "The shortage leaves nothing."
	}
	c.vehicle = optUUID(in.VehicleID, f, "vehicleId")
	c.truck = strings.ToUpper(strings.TrimSpace(in.TruckNo))
	if c.vehicle == nil && (c.truck == "" || len([]rune(c.truck)) > 20) {
		f["truckNo"] = "Choose a registered vehicle or give the truck number."
	}
	if c.transporter, err = uuid.Parse(in.TransporterID); err != nil {
		f["transporterId"] = "Choose the transporter."
	}
	if c.warehouse, err = uuid.Parse(in.WarehouseID); err != nil {
		f["warehouseId"] = "Choose the warehouse."
	}
	if c.godown, err = uuid.Parse(in.GodownID); err != nil {
		f["godownId"] = "Choose the godown."
	}
	c.gang = optUUID(in.GangID, f, "gangId")
	c.manual = strings.TrimSpace(in.ManualNo)
	if len([]rune(c.manual)) > 30 {
		f["manualNo"] = "Use up to 30 characters."
	}
	c.remarks = rackText(in.Remarks, 200, f, "remarks", "Use up to 200 characters.")
	if c.movement == "rack" {
		for field, p := range map[string]**uuid.UUID{"whPartyId": &c.whParty, "consigneeId": &c.consignee, "consignorId": &c.consign} {
			raw := map[string]string{"whPartyId": in.WHPartyID, "consigneeId": in.ConsigneeID, "consignorId": in.ConsignorID}[field]
			*p = optUUID(raw, f, field)
			if *p == nil && f[field] == "" {
				f[field] = "Select the party."
			}
		}
	}
	return c, f
}

// dropLoads takes back the trucks an active challan put on the rake.
func dropLoads(q *req, tx pgx.Tx, challan uuid.UUID) error {
	var wl, pl *uuid.UUID
	if err := tx.QueryRow(q.ctx, `SELECT wagon_load_id, platform_load_id FROM handling_challans WHERE id = $1`, challan).Scan(&wl, &pl); err != nil {
		return err
	}
	ids := []uuid.UUID{}
	for _, l := range []*uuid.UUID{wl, pl} {
		if l != nil {
			ids = append(ids, *l)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var used bool
	if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_claims WHERE load_id = ANY($1)) OR EXISTS (SELECT 1 FROM handling_loads WHERE id = ANY($1) AND hire_id IS NOT NULL)
		OR EXISTS (SELECT 1 FROM handling_job_expenses WHERE load_id = ANY($1))`, ids).Scan(&used); err != nil {
		return err
	}
	if used {
		return problem(http.StatusConflict, "challan_in_use", "A shortage claim, truck hire bill or trip cost is entered on this challan's truck; it can no longer change.")
	}
	if _, err := tx.Exec(q.ctx, `UPDATE handling_challans SET wagon_load_id = NULL, platform_load_id = NULL WHERE id = $1`, challan); err != nil {
		return err
	}
	_, err := tx.Exec(q.ctx, `DELETE FROM handling_loads WHERE id = ANY($1)`, ids)
	return err
}

// putLoads puts an active challan's truck on the rake: Direct goods still off the wagons first, then
// the platform; to the godown (Local Movement, received there less the shortage) or the party.
func putLoads(q *req, tx pgx.Tx, job, challan uuid.UUID) error {
	var c struct {
		movement, truck, challanNo, godown string
		product, godownID                  uuid.UUID
		vehicle, gang                      *uuid.UUID
		qty, short                         int64
		consignee                          *string
	}
	if err := tx.QueryRow(q.ctx, `SELECT c.movement, c.truck_no, c.challan_no, gd.name, c.product_id, c.godown_id, c.vehicle_id, c.gang_id, (c.quantity * 1000)::bigint, (c.shortage * 1000)::bigint, ce.name
		FROM handling_challans c JOIN handling_sites gd ON gd.id = c.godown_id LEFT JOIN handling_parties ce ON ce.id = c.consignee_id WHERE c.id = $1`, challan).
		Scan(&c.movement, &c.truck, &c.challanNo, &c.godown, &c.product, &c.godownID, &c.vehicle, &c.gang, &c.qty, &c.short, &c.consignee); err != nil {
		return err
	}
	goods, perMT, err := lineInfo(q, tx, job, c.product)
	if err != nil {
		return err
	}
	mt, err := toMT(q, tx, c.qty, perMT)
	if err != nil {
		return err
	}
	shortMT, err := toMT(q, tx, c.short, perMT)
	if err != nil {
		return err
	}
	var direct, fromWagon, indirect, fromPlatform int64
	if err := tx.QueryRow(q.ctx, `SELECT
		COALESCE((SELECT (sum(u.quantity) * 1000)::bigint FROM handling_unloads u JOIN handling_wagons w ON w.id = u.wagon_id WHERE u.job_id = $1 AND w.goods = $2 AND u.operation = 'direct'), 0),
		COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM handling_loads WHERE job_id = $1 AND goods = $2 AND source = 'wagon'), 0),
		COALESCE((SELECT (sum(u.quantity) * 1000)::bigint FROM handling_unloads u JOIN handling_wagons w ON w.id = u.wagon_id WHERE u.job_id = $1 AND w.goods = $2 AND u.operation = 'indirect'), 0),
		COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM handling_loads WHERE job_id = $1 AND goods = $2 AND source = 'platform'), 0)`, job, goods).Scan(&direct, &fromWagon, &indirect, &fromPlatform); err != nil {
		return err
	}
	fromW := min(mt, max(direct-fromWagon, 0))
	fromP := mt - fromW
	if fromP > max(indirect-fromPlatform, 0) {
		return fieldErrors{"quantity": "Only " + q3(max(direct-fromWagon, 0)+max(indirect-fromPlatform, 0)) + " MT of " + goods + " is unloaded and not yet on a truck; enter its Wagon Entry first."}
	}
	var placed time.Time
	var released *time.Time
	if err := tx.QueryRow(q.ctx, `SELECT placed_at, released_at FROM handling_jobs WHERE id = $1`, job).Scan(&placed, &released); err != nil {
		return err
	}
	today := istDate(time.Now())
	if today.Before(istDate(placed)) {
		today = istDate(placed)
	}
	toKind, party := "godown", (*string)(nil)
	var godown *uuid.UUID = &c.godownID
	if c.movement == "rack" {
		toKind, godown = "party", nil
		p := *c.consignee
		if len([]rune(p)) > 80 {
			p = string([]rune(p)[:80])
		}
		party = &p
	}
	var gangName *string
	if c.gang != nil {
		var n string
		if err := tx.QueryRow(q.ctx, `SELECT name FROM handling_gangs WHERE id = $1`, *c.gang).Scan(&n); err != nil {
			return err
		}
		gangName = &n
	}
	signer := c.godown
	if gangName != nil {
		signer = *gangName
	}
	if len([]rune(signer)) < 2 {
		signer = "Godown " + signer
	}
	leftShort := shortMT
	bagsPerMT := func(v int64) *int {
		if mt == 0 {
			return nil
		}
		b := int(tax.MulDiv(c.qty/1000, v, 1, mt))
		if b <= 0 {
			return nil
		}
		return &b
	}
	var ids [2]*uuid.UUID
	for i, part := range []struct {
		source string
		qty    int64
	}{{"wagon", fromW}, {"platform", fromP}} {
		if part.qty <= 0 {
			continue
		}
		day := today
		if part.source == "wagon" && released != nil && day.After(istDate(*released)) {
			day = istDate(*released)
		}
		var recvOn *time.Time
		var recvQty *string
		var recvBags *int
		var recvBy *string
		if c.movement == "local" {
			s := min(leftShort, part.qty)
			leftShort -= s
			rq := q3(part.qty - s)
			recvOn, recvQty, recvBy = &day, &rq, &signer
			recvBags = bagsPerMT(part.qty - s)
		}
		no := c.challanNo
		if part.source == "platform" && fromW > 0 { // one challan, two trucks' entries: the platform part is marked /P
			no += "/P"
		}
		var lid uuid.UUID
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_loads (company_id, job_id, load_date, truck_no, vehicle_id, goods, source, quantity, bags, to_kind, godown_id, party, transport, challan_no,
			received_on, received_qty, received_bags, received_by, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10, $11, $12, false, $13, $14, $15::numeric, $16, $17, $18) RETURNING id`,
			q.company, job, day, c.truck, c.vehicle, goods, part.source, q3(part.qty), bagsPerMT(part.qty), toKind, godown, party, no, recvOn, recvQty, recvBags, recvBy, q.p.UserID).Scan(&lid); err != nil {
			return err
		}
		ids[i] = &lid
	}
	_, err = tx.Exec(q.ctx, `UPDATE handling_challans SET wagon_load_id = $2, platform_load_id = $3 WHERE id = $1`, challan, ids[0], ids[1])
	return err
}

func nextChallanNo(q *req, tx pgx.Tx, job uuid.UUID, movement string) (string, error) {
	prefix := map[string]string{"local": "LMV", "rack": "RMV"}[movement]
	var n int
	if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substr(challan_no, 4)::int), 0) + 1 FROM handling_challans WHERE job_id = $1 AND left(challan_no, 3) = $2`, job, prefix).Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%02d", prefix, n), nil
}

func checkChallanMasters(q *req, tx pgx.Tx, branch uuid.UUID, c *challanRow) error {
	if err := checkTransporterWarehouse(q, tx, branch, c.transporter, c.warehouse); err != nil {
		return err
	}
	var gb uuid.UUID
	var kind string
	var parent *uuid.UUID
	var active bool
	if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind, parent_id, is_active FROM handling_sites WHERE id = $1`, c.godown).Scan(&gb, &kind, &parent, &active); err != nil ||
		gb != branch || !active || kind != "godown" || parent == nil || *parent != c.warehouse {
		return fieldErrors{"godownId": "Choose an active godown of the chosen warehouse."}
	}
	if c.vehicle != nil {
		var no string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, vehicle_no, is_active FROM handling_vehicles WHERE id = $1`, *c.vehicle).Scan(&gb, &no, &active); err != nil || gb != branch || !active {
			return fieldErrors{"vehicleId": "Choose an active registered vehicle of the rake's branch."}
		}
		c.truck = no
	}
	if c.gang != nil {
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, is_active FROM handling_gangs WHERE id = $1`, *c.gang).Scan(&gb, &active); err != nil || gb != branch || !active {
			return fieldErrors{"gangId": "Choose an active gang of the rake's branch."}
		}
	}
	for field, p := range map[string]*uuid.UUID{"whPartyId": c.whParty, "consigneeId": c.consignee, "consignorId": c.consign} {
		if p == nil {
			continue
		}
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM handling_parties WHERE id = $1 AND company_id = $2`, *p, q.company).Scan(&active); err != nil || !active {
			return fieldErrors{field: "Select an active party."}
		}
	}
	return nil
}

func (h *Handler) saveChallan(w http.ResponseWriter, r *http.Request) {
	id, line, ok := jobLine(r, "challanID")
	if !ok && chi.URLParam(r, "challanID") != "" {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in challanIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	c, f := readChallan(in)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var saved uuid.UUID
	var number string
	err := h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		branch, _, err := lockJob(q, tx, id, ResJob, authz.Edit)
		if err != nil {
			return err
		}
		if err := checkChallanMasters(q, tx, branch, &c); err != nil {
			return err
		}
		_, perMT, err := lineInfo(q, tx, id, c.product)
		if err != nil {
			return err
		}
		mt, err := toMT(q, tx, c.qty, perMT)
		if err != nil {
			return err
		}
		status := "active"
		if line == nil {
			if number, err = nextChallanNo(q, tx, id, c.movement); err != nil {
				return err
			}
			if c.manual == "" {
				c.manual = number
			}
			if err := tx.QueryRow(q.ctx, `INSERT INTO handling_challans (company_id, job_id, movement, challan_no, manual_no, challan_date, product_id, quantity, alt_quantity, vehicle_id, truck_no,
				transporter_id, warehouse_id, godown_id, shortage, excess, gang_id, remarks, wh_party_id, consignee_id, consignor_id, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9::numeric, $10, $11, $12, $13, $14, $15::numeric, $16::numeric, $17, $18, $19, $20, $21, $22) RETURNING id`,
				q.company, id, c.movement, number, c.manual, istDate(time.Now()), c.product, q3(c.qty), q3(mt), c.vehicle, c.truck, c.transporter, c.warehouse, c.godown,
				q3(c.short), q3(c.excess), c.gang, c.remarks, c.whParty, c.consignee, c.consign, q.p.UserID).Scan(&saved); err != nil {
				return err
			}
		} else {
			saved = *line
			var oldMovement string
			var version int
			if err := tx.QueryRow(q.ctx, `SELECT movement, challan_no, status, version FROM handling_challans WHERE id = $1 AND job_id = $2 FOR UPDATE`, saved, id).Scan(&oldMovement, &number, &status, &version); err != nil {
				return err
			}
			if in.Version != 0 && in.Version != version {
				return problem(http.StatusConflict, "stale", "This challan was changed meanwhile; reload the rake.")
			}
			if err := dropLoads(q, tx, saved); err != nil {
				return err
			}
			if oldMovement != c.movement { // moved between Local and Rack Movement: the other series' next number
				if number, err = nextChallanNo(q, tx, id, c.movement); err != nil {
					return err
				}
			}
			if c.manual == "" {
				c.manual = number
			}
			if _, err := tx.Exec(q.ctx, `UPDATE handling_challans SET movement = $2, challan_no = $3, manual_no = $4, product_id = $5, quantity = $6::numeric, alt_quantity = $7::numeric, vehicle_id = $8,
				truck_no = $9, transporter_id = $10, warehouse_id = $11, godown_id = $12, shortage = $13::numeric, excess = $14::numeric, gang_id = $15, remarks = $16,
				wh_party_id = $17, consignee_id = $18, consignor_id = $19, version = version + 1 WHERE id = $1`,
				saved, c.movement, number, c.manual, c.product, q3(c.qty), q3(mt), c.vehicle, c.truck, c.transporter, c.warehouse, c.godown, q3(c.short), q3(c.excess), c.gang, c.remarks,
				c.whParty, c.consignee, c.consign); err != nil {
				return err
			}
		}
		if status == "active" {
			if err := putLoads(q, tx, id, saved); err != nil {
				return err
			}
		}
		q.audit(tx, "challan_saved", "handling_job", id.String(), map[string]any{"challan": number, "movement": c.movement, "qty": q3(c.qty)})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, map[bool]int{true: http.StatusCreated, false: http.StatusOK}[line == nil], map[string]any{"id": saved, "challanNo": number})
}

// setChallanStatus cancels a challan (it stays listed and its truck comes off the rake) or activates
// it again.
func (h *Handler) setChallanStatus(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, line, ok := jobLine(r, "challanID")
		if !ok {
			reply(w, r, pgx.ErrNoRows)
			return
		}
		q := begin(r)
		err := h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
			if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
				return err
			}
			var now string
			if err := tx.QueryRow(q.ctx, `SELECT status FROM handling_challans WHERE id = $1 AND job_id = $2 FOR UPDATE`, *line, id).Scan(&now); err != nil {
				return err
			}
			if now == status {
				return problem(http.StatusConflict, "same_status", "This challan is already "+map[string]string{"active": "active", "cancelled": "cancelled"}[status]+".")
			}
			if status == "cancelled" {
				if err := dropLoads(q, tx, *line); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE handling_challans SET status = $2, version = version + 1 WHERE id = $1`, *line, status); err != nil {
				return err
			}
			if status == "active" {
				if err := putLoads(q, tx, id, *line); err != nil {
					return err
				}
			}
			q.audit(tx, "challan_"+status, "handling_job", id.String(), map[string]any{"challan": *line})
			return touch(q, tx, id)
		})
		if err != nil {
			reply(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) deleteChallan(w http.ResponseWriter, r *http.Request) {
	id, line, ok := jobLine(r, "challanID")
	if !ok {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	err := h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
			return err
		}
		if err := dropLoads(q, tx, *line); err != nil {
			return err
		}
		tag, err := tx.Exec(q.ctx, `DELETE FROM handling_challans WHERE id = $1 AND job_id = $2`, *line, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		q.audit(tx, "challan_removed", "handling_job", id.String(), map[string]any{"challan": *line})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// createParty adds one of the vendor's parties (warehousing party, consignee, consignor).
func (h *Handler) createParty(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Address, Gstin string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 120 {
		f["name"] = "Give the party's name, up to 120 characters."
	}
	addr := rackText(in.Address, 300, f, "address", "Use up to 300 characters.")
	gstin := consigneeGSTIN(in.Gstin, f)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var id uuid.UUID
	err := h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_parties (company_id, name, address, gstin, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			q.company, name, addr, gstin, q.p.UserID).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "delivery_party_created", "handling_party", id.String(), map[string]any{"name": name})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) listParties(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	type party struct {
		ID      uuid.UUID `json:"id"`
		Name    string    `json:"name"`
		Address *string   `json:"address"`
		Gstin   *string   `json:"gstin"`
	}
	var out []party
	err := h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT id, name, address, gstin FROM handling_parties WHERE company_id = $1 AND is_active ORDER BY name`, q.company)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[party])
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []party{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"parties": out})
}

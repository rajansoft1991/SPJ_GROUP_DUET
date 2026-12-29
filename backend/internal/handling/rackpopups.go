package handling

import (
	"bytes"
	"encoding/csv"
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
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/tax"
)

// The four Rack Receive popups (Rajan's screens, 29 Dec 2026): Admin Charge, Wagon Entry,
// Distribution and Delivery Challan (Local and Rack Movement). See migration 00006.

type adminChargeView struct {
	ID      uuid.UUID `json:"id"`
	ItemID  uuid.UUID `json:"particularId"`
	Item    string    `json:"particular"`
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
	Billed    bool       `json:"billed"`  // its unloading is in a gang's wage bill
	Matched   string     `json:"matched"` // held by active challans' Match
}

type distributionView struct {
	ID            uuid.UUID    `json:"id"`
	ProductID     uuid.UUID    `json:"productId"`
	Product       string       `json:"product"`
	Wagons        int          `json:"wagons"`
	Quantity      string       `json:"quantity"`
	Alt           *string      `json:"altQuantity"`
	Shortage      string       `json:"shortage"`
	Excess        string       `json:"excess"`
	Total         string       `json:"total"`
	TransporterID uuid.UUID    `json:"transporterId"`
	Transporter   string       `json:"transporter"`
	WarehouseID   uuid.UUID    `json:"warehouseId"`
	Warehouse     string       `json:"warehouse"`
	Remarks       *string      `json:"remarks"`
	Version       int          `json:"version"`
	Godowns       []godownView `json:"godowns"`
}

type challanView struct {
	ID            uuid.UUID   `json:"id"`
	Movement      string      `json:"movement"`
	ChallanNo     string      `json:"challanNo"`
	ManualNo      string      `json:"manualNo"`
	Date          string      `json:"date"`
	ProductID     uuid.UUID   `json:"productId"`
	Product       string      `json:"product"`
	Quantity      string      `json:"quantity"`
	Alt           *string     `json:"altQuantity"`
	VehicleID     *uuid.UUID  `json:"vehicleId"`
	TruckNo       string      `json:"truckNo"`
	TransporterID uuid.UUID   `json:"transporterId"`
	Transporter   string      `json:"transporter"`
	WarehouseID   uuid.UUID   `json:"warehouseId"`
	Warehouse     string      `json:"warehouse"`
	GodownID      uuid.UUID   `json:"godownId"`
	Godown        string      `json:"godown"`
	Shortage      string      `json:"shortage"`
	Excess        string      `json:"excess"`
	Total         string      `json:"total"`
	GangID        *uuid.UUID  `json:"gangId"`
	Gang          *string     `json:"gang"`
	Remarks       *string     `json:"remarks"`
	WHPartyID     *uuid.UUID  `json:"whPartyId"`
	WHParty       *string     `json:"whParty"`
	ConsigneeID   *uuid.UUID  `json:"consigneeId"`
	Consignee     *string     `json:"consignee"`
	ConsignorID   *uuid.UUID  `json:"consignorId"`
	Consignor     *string     `json:"consignor"`
	Status        string      `json:"status"`
	Version       int         `json:"version"`
	Wagons        []matchView `json:"wagons"`
	Matched       string      `json:"matched"`
}

type matchView struct {
	WagonID  uuid.UUID `json:"wagonId"`
	WagonNo  string    `json:"wagonNo"`
	Quantity string    `json:"quantity"`
}

type rackTotals struct {
	Received    string `json:"received"`    // Rack Received Products, packs
	Handled     string `json:"handled"`     // wagon entries, packs by the RR
	HandledNet  string `json:"handledNet"`  // wagon entries' total quantity (less shortage, plus excess)
	Distributed string `json:"distributed"` // Distribution, packs
	Moved       string `json:"moved"`       // active challans' quantity loaded, packs
	MovedNet    string `json:"movedNet"`    // active challans' net (less shortage, plus excess)
	AdminAmount string `json:"adminAmount"`
}

// loadPopups fills the popups' lists and totals into the rake's view.
func loadPopups(q *req, tx pgx.Tx, k *rackView, job uuid.UUID) error {
	k.AdminCharges, k.WagonEntries, k.Distributions, k.Challans = []adminChargeView{}, []wagonEntryView{}, []distributionView{}, []challanView{}
	rows, err := tx.Query(q.ctx, `SELECT a.id, a.lookup_id, l.name, (a.amount * 100)::bigint, a.remarks FROM handling_admin_charges a JOIN handling_rake_lookups l ON l.id = a.lookup_id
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
		       EXISTS (SELECT 1 FROM handling_unloads WHERE wagon_id = w.id AND labour_id IS NOT NULL),
		       COALESCE((SELECT (sum(cw.quantity) * 1000)::bigint FROM handling_challan_wagons cw JOIN handling_challans c ON c.id = cw.challan_id WHERE cw.wagon_id = w.id AND c.status = 'active'), 0)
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
		var bags, d, in, matched int64
		if err := rows.Scan(&x.ID, &x.WagonNo, &x.ProductID, &x.Product, &unit, &alt, &sh, &ex, &bags, &d, &in, &x.GangID, &x.Gang, &x.Remarks, &x.Billed, &matched); err != nil {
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
		x.Total, x.Direct, x.Indirect, x.Matched = q3(bags*1000), q3(d*1000), q3(in*1000), q3(matched)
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
		x.Godowns = []godownView{}
		k.Distributions = append(k.Distributions, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	grows, err := tx.Query(q.ctx, `SELECT g.distribution_id, g.warehouse_id, w.name, g.godown_id, gd.name, (g.quantity * 1000)::bigint
		FROM handling_distribution_godowns g JOIN handling_distributions d ON d.id = g.distribution_id JOIN handling_sites w ON w.id = g.warehouse_id JOIN handling_sites gd ON gd.id = g.godown_id
		WHERE d.job_id = $1 ORDER BY w.name, gd.name`, job)
	if err != nil {
		return err
	}
	for grows.Next() {
		var did uuid.UUID
		var x godownView
		var qty int64
		if err := grows.Scan(&did, &x.WarehouseID, &x.Warehouse, &x.GodownID, &x.Godown, &qty); err != nil {
			grows.Close()
			return err
		}
		x.Quantity = q3(qty)
		for i := range k.Distributions {
			if k.Distributions[i].ID == did {
				k.Distributions[i].Godowns = append(k.Distributions[i].Godowns, x)
			}
		}
	}
	grows.Close()
	if err := grows.Err(); err != nil {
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
	var moved, movedNet int64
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
			moved += qty
			movedNet += qty - sh + ex
		}
		x.Wagons, x.Matched = []matchView{}, "0.000"
		k.Challans = append(k.Challans, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	mrows, err := tx.Query(q.ctx, `SELECT cw.challan_id, cw.wagon_id, w.wagon_no, (cw.quantity * 1000)::bigint FROM handling_challan_wagons cw JOIN handling_wagons w ON w.id = cw.wagon_id
		JOIN handling_challans c ON c.id = cw.challan_id WHERE c.job_id = $1 ORDER BY w.wagon_no`, job)
	if err != nil {
		return err
	}
	for mrows.Next() {
		var cid uuid.UUID
		var m matchView
		var qty int64
		if err := mrows.Scan(&cid, &m.WagonID, &m.WagonNo, &qty); err != nil {
			mrows.Close()
			return err
		}
		m.Quantity = q3(qty)
		for i := range k.Challans {
			if k.Challans[i].ID == cid {
				k.Challans[i].Wagons = append(k.Challans[i].Wagons, m)
				had, _ := tax.ParseFixed(k.Challans[i].Matched, tax.ScaleQty)
				k.Challans[i].Matched = q3(had + qty)
			}
		}
	}
	mrows.Close()
	if err := mrows.Err(); err != nil {
		return err
	}
	var received int64
	for _, p := range k.Products {
		v, _ := tax.ParseFixed(p.Quantity, tax.ScaleQty)
		received += v
	}
	k.Problems = rackProblems(k, received, handled, handledNet, moved)
	if k.Allocations, _, err = loadAllocations(q, tx, job, nil); err != nil {
		return err
	}
	k.Totals = rackTotals{Received: q3(received), Handled: q3(handled), HandledNet: q3(handledNet), Distributed: q3(distributed), Moved: q3(moved), MovedNet: q3(movedNet), AdminAmount: tax.Money(admin)}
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

// ---------- Repeated requests ----------

// replayed is a repeated request: its key was already used for this very request, which saved id.
type replayed struct{ id string }

func (replayed) Error() string { return "replayed" }

// once records the request's Idempotency-Key, when the screen sends one: the same Add pressed twice,
// or retried after a dropped answer, saves once. A repeat answers with what the first one saved.
func once(q *req, tx pgx.Tx, r *http.Request) (*uuid.UUID, error) {
	raw := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if raw == "" {
		return nil, nil
	}
	key, err := uuid.Parse(raw)
	if err != nil || key == uuid.Nil {
		return nil, fieldErrors{"key": "The request identity is not valid. Nothing was saved."}
	}
	replay, err := idem.HoldReq(q.ctx, tx, q.company, &key, r, httpx.Raw(r))
	if err != nil {
		return nil, err
	}
	if replay {
		id, err := idem.Load(q.ctx, tx, q.company, key)
		if err != nil {
			return nil, err
		}
		return nil, replayed{id}
	}
	return &key, nil
}

// keep saves what the first request saved, for its repeats.
func keep(q *req, tx pgx.Tx, key *uuid.UUID, id uuid.UUID) error {
	if key == nil {
		return nil
	}
	return idem.Save(q.ctx, tx, q.company, *key, id.String())
}

// answer replies to a save: a repeat answers 200 with the first one's id.
func answer(w http.ResponseWriter, r *http.Request, err error, status int, body map[string]any) {
	var rp replayed
	if errors.As(err, &rp) {
		httpx.JSON(w, http.StatusOK, map[string]any{"id": rp.id, "replayed": true})
		return
	}
	if err != nil {
		reply(w, r, err)
		return
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	httpx.JSON(w, status, body)
}

// ---------- Admin Charge ----------

func (h *Handler) saveAdminCharge(w http.ResponseWriter, r *http.Request) {
	id, line, ok := jobLine(r, "lineID")
	if !ok && chi.URLParam(r, "lineID") != "" {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ ParticularID, Amount, Remarks string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	item, err := uuid.Parse(in.ParticularID)
	if err != nil {
		f["particularId"] = "Choose the particular."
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
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM handling_rake_lookups WHERE id = $1 AND company_id = $2 AND kind = 'admin_charge'`, item, q.company).Scan(&active); err != nil || !active {
			return fieldErrors{"particularId": "Choose an active particular from the charge master."}
		}
		key, err := once(q, tx, r)
		if err != nil {
			return err
		}
		if line == nil {
			if err := tx.QueryRow(q.ctx, `INSERT INTO handling_admin_charges (company_id, job_id, lookup_id, amount, remarks, created_by) VALUES ($1, $2, $3, $4::numeric, $5, $6) RETURNING id`,
				q.company, id, item, tax.Money(amt), remarks, q.p.UserID).Scan(&saved); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(q.ctx, `UPDATE handling_admin_charges SET lookup_id = $3, amount = $4::numeric, remarks = $5 WHERE id = $1 AND job_id = $2`, *line, id, item, tax.Money(amt), remarks)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return pgx.ErrNoRows
			}
			saved = *line
		}
		if err := keep(q, tx, key, saved); err != nil {
			return err
		}
		q.audit(tx, "admin_charge_saved", "handling_job", id.String(), map[string]any{"line": saved, "amount": tax.Money(amt)})
		return touch(q, tx, id)
	})
	answer(w, r, err, map[bool]int{true: http.StatusCreated, false: http.StatusOK}[line == nil], map[string]any{"id": saved})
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
			if action == "distribution_removed" {
				if err := allocationsHold(q, tx, id); err != nil {
					return err
				}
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
		key, err := once(q, tx, r)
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
		var held int64
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE((SELECT (sum(cw.quantity) * 1000)::bigint FROM handling_challan_wagons cw JOIN handling_challans c ON c.id = cw.challan_id
			WHERE cw.wagon_id = $1 AND c.status = 'active'), 0)`, saved).Scan(&held); err != nil {
			return err
		}
		if held > total {
			return problem(http.StatusConflict, "wagon_matched", "Active challans are matched to "+q3(held)+" of this wagon, more than its new total "+q3(total)+".")
		}
		if line != nil {
			var other bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_challan_wagons cw JOIN handling_challans c ON c.id = cw.challan_id JOIN handling_wagons w ON w.id = cw.wagon_id
				WHERE cw.wagon_id = $1 AND c.product_id IS DISTINCT FROM w.product_id)`, saved).Scan(&other); err != nil {
				return err
			}
			if other {
				return problem(http.StatusConflict, "wagon_matched", "Challans of the wagon's earlier product are matched to it; change their Match first.")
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
		if err := keep(q, tx, key, saved); err != nil {
			return err
		}
		q.audit(tx, "wagon_entry_saved", "handling_job", id.String(), map[string]any{"wagon": no, "qty": q3(qty), "indirect": q3(indirect)})
		return touch(q, tx, id)
	})
	answer(w, r, err, map[bool]int{true: http.StatusCreated, false: http.StatusOK}[line == nil], map[string]any{"id": saved})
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
		var matched bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_challan_wagons WHERE wagon_id = $1)`, *line).Scan(&matched); err != nil {
			return err
		}
		if matched {
			return problem(http.StatusConflict, "wagon_matched", "Delivery challans are matched to this wagon; change their Match first.")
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

type godownIn struct{ WarehouseID, GodownID, Quantity string }

type distributionIn struct {
	ProductID, Quantity, Shortage, Excess, TransporterID, WarehouseID, Remarks string
	Wagons                                                                     int
	Version                                                                    int
	Godowns                                                                    []godownIn // Transfer: the net quantity split by godown
}

type godownView struct {
	WarehouseID uuid.UUID `json:"warehouseId"`
	Warehouse   string    `json:"warehouse"`
	GodownID    uuid.UUID `json:"godownId"`
	Godown      string    `json:"godown"`
	Quantity    string    `json:"quantity"`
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
	net := qty - short + excess
	if net <= 0 && f["quantity"] == "" {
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
	// Transfer: the net quantity split by godown, each godown once.
	type split struct {
		warehouse, godown uuid.UUID
		qty               int64
	}
	var splits []split
	seen := map[uuid.UUID]bool{}
	var splitTotal int64
	for i, g := range in.Godowns {
		key := fmt.Sprintf("godowns.%d", i)
		wh, e1 := uuid.Parse(g.WarehouseID)
		gd, e2 := uuid.Parse(g.GodownID)
		if e1 != nil || e2 != nil {
			f[key] = "Choose the warehouse and its godown."
			continue
		}
		if seen[gd] {
			f[key] = "This godown is given twice; change its quantity on the one row."
		}
		seen[gd] = true
		q := packsIn(g.Quantity, f, key, true)
		splitTotal += q
		splits = append(splits, split{wh, gd, q})
	}
	if splitTotal > net && len(f) == 0 {
		f["godowns"] = "The godowns take " + q3(splitTotal) + ", more than this distribution's net " + q3(net) + "."
	}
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
		key, err := once(q, tx, r)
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
		for i, s := range splits {
			var gb uuid.UUID
			var kind string
			var parent *uuid.UUID
			var active bool
			if s.warehouse != warehouse {
				return fieldErrors{fmt.Sprintf("godowns.%d", i): "Split only into godowns of this distribution's warehouse."}
			}
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind, parent_id, is_active FROM handling_sites WHERE id = $1`, s.godown).Scan(&gb, &kind, &parent, &active); err != nil ||
				gb != branch || kind != "godown" || !active || parent == nil || *parent != s.warehouse {
				return fieldErrors{fmt.Sprintf("godowns.%d", i): "Choose an active godown of the chosen warehouse."}
			}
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
			// A saved line is corrected, not re-pointed (Rajan's reference): product, wagons, quantity,
			// transporter and warehouse stay; shortage, excess, remarks and the godown split may change.
			var oProduct, oTransporter, oWarehouse uuid.UUID
			var oWagons int
			var oQty int64
			if err := tx.QueryRow(q.ctx, `SELECT product_id, wagons, (quantity * 1000)::bigint, transporter_id, warehouse_id FROM handling_distributions WHERE id = $1 AND job_id = $2`,
				*line, id).Scan(&oProduct, &oWagons, &oQty, &oTransporter, &oWarehouse); err != nil {
				return err
			}
			if oProduct != product || oWagons != in.Wagons || oQty != qty || oTransporter != transporter || oWarehouse != warehouse {
				return problem(http.StatusConflict, "distribution_locked", "A saved distribution keeps its product, wagons, quantity, transporter and warehouse; correct the shortage, excess, remarks or godown split, or remove the line and enter it again.")
			}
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
		// The split replaces the line's earlier one: the line's own quantity is never counted twice.
		if _, err := tx.Exec(q.ctx, `DELETE FROM handling_distribution_godowns WHERE distribution_id = $1`, saved); err != nil {
			return err
		}
		for _, s := range splits {
			if _, err := tx.Exec(q.ctx, `INSERT INTO handling_distribution_godowns (distribution_id, company_id, warehouse_id, godown_id, quantity) VALUES ($1, $2, $3, $4, $5::numeric)`,
				saved, q.company, s.warehouse, s.godown, q3(s.qty)); err != nil {
				return err
			}
		}
		if err := keep(q, tx, key, saved); err != nil {
			return err
		}
		if err := allocationsHold(q, tx, id); err != nil {
			return err
		}
		q.audit(tx, "distribution_saved", "handling_job", id.String(), map[string]any{"line": saved, "qty": q3(qty), "godowns": len(splits)})
		return touch(q, tx, id)
	})
	answer(w, r, err, map[bool]int{true: http.StatusCreated, false: http.StatusOK}[line == nil], map[string]any{"id": saved})
}

// ---------- Delivery Challan ----------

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

type matchIn struct{ WagonID, Quantity string }

type challanIn struct {
	Movement, ManualNo, ProductID, Quantity, VehicleID, TruckNo, TransporterID, WarehouseID, GodownID string
	Shortage, Excess, GangID, Remarks, WHPartyID, ConsigneeID, ConsignorID                            string
	Version                                                                                           int
	Wagons                                                                                            []matchIn // Match: the wagons the quantity was loaded from
}

type match struct {
	wagon uuid.UUID
	qty   int64
}

type challanRow struct {
	id                                         *uuid.UUID // the challan being edited; nil for a new one
	movement                                   string
	product, transporter, warehouse, godown    uuid.UUID
	vehicle, gang, whParty, consignee, consign *uuid.UUID
	qty, short, excess                         int64
	truck, manual                              string
	remarks                                    *string
	matches                                    []match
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
	seen := map[uuid.UUID]bool{}
	var matched int64
	for i, m := range in.Wagons {
		key := fmt.Sprintf("wagons.%d", i)
		wg, err := uuid.Parse(m.WagonID)
		if err != nil {
			f[key] = "Choose the wagon."
			continue
		}
		if seen[wg] {
			f[key] = "This wagon is matched twice."
		}
		seen[wg] = true
		v := packsIn(m.Quantity, f, key, true)
		matched += v
		c.matches = append(c.matches, match{wg, v})
	}
	if matched > c.qty && f["quantity"] == "" {
		f["wagons"] = "The wagons are matched for " + q3(matched) + ", more than the challan's " + q3(c.qty) + "."
	}
	return c, f
}

// checkMatches holds each matched wagon's quantity: the same rake and product, and no more than the
// wagon's net quantity less what other active challans hold. The challan's own earlier matches are
// left out, so editing it never counts them twice.
func checkMatches(q *req, tx pgx.Tx, job uuid.UUID, challan *uuid.UUID, product uuid.UUID, matches []match) error {
	for i, m := range matches {
		var wjob uuid.UUID
		var wprod *uuid.UUID
		var no string
		var net, held int64
		if err := tx.QueryRow(q.ctx, `SELECT w.job_id, w.product_id, w.wagon_no, (COALESCE(w.rr_bags, 0) * 1000)::bigint,
			COALESCE((SELECT (sum(cw.quantity) * 1000)::bigint FROM handling_challan_wagons cw JOIN handling_challans c ON c.id = cw.challan_id
			           WHERE cw.wagon_id = w.id AND c.status = 'active' AND c.id IS DISTINCT FROM $2), 0)
			FROM handling_wagons w WHERE w.id = $1`, m.wagon, challan).Scan(&wjob, &wprod, &no, &net, &held); err != nil {
			if err == pgx.ErrNoRows {
				return fieldErrors{fmt.Sprintf("wagons.%d", i): "Choose a wagon of this rake."}
			}
			return err
		}
		if wjob != job || wprod == nil || *wprod != product {
			return fieldErrors{fmt.Sprintf("wagons.%d", i): "Wagon " + no + " is not on this rake with this product."}
		}
		if held+m.qty > net {
			return fieldErrors{fmt.Sprintf("wagons.%d", i): "Wagon " + no + " has " + q3(max(net-held, 0)) + " left to match."}
		}
	}
	return nil
}

func saveMatches(q *req, tx pgx.Tx, challan uuid.UUID, matches []match) error {
	if _, err := tx.Exec(q.ctx, `DELETE FROM handling_challan_wagons WHERE challan_id = $1`, challan); err != nil {
		return err
	}
	for _, m := range matches {
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_challan_wagons (challan_id, company_id, wagon_id, quantity) VALUES ($1, $2, $3, $4::numeric)`, challan, q.company, m.wagon, q3(m.qty)); err != nil {
			return err
		}
	}
	return nil
}

// checkChallanMasters checks the challan's masters and returns the parties as they stand now, kept
// with the challan.
func checkChallanMasters(q *req, tx pgx.Tx, branch uuid.UUID, c *challanRow) (*string, error) {
	if err := checkTransporterWarehouse(q, tx, branch, c.transporter, c.warehouse); err != nil {
		return nil, err
	}
	var gb uuid.UUID
	var kind string
	var parent *uuid.UUID
	var active bool
	if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind, parent_id, is_active FROM handling_sites WHERE id = $1`, c.godown).Scan(&gb, &kind, &parent, &active); err != nil ||
		gb != branch || !active || kind != "godown" || parent == nil || *parent != c.warehouse {
		return nil, fieldErrors{"godownId": "Choose an active godown of the chosen warehouse."}
	}
	if c.vehicle != nil {
		var no string
		// An edit may keep the truck it saved even if the Truck Master has since closed it.
		var kept bool
		if c.id != nil {
			_ = tx.QueryRow(q.ctx, `SELECT vehicle_id IS NOT DISTINCT FROM $2 FROM handling_challans WHERE id = $1`, *c.id, *c.vehicle).Scan(&kept)
		}
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, vehicle_no, is_active FROM handling_vehicles WHERE id = $1`, *c.vehicle).Scan(&gb, &no, &active); err != nil || gb != branch || (!active && !kept) {
			return nil, fieldErrors{"vehicleId": "Choose an active registered vehicle of the rake's branch."}
		}
		c.truck = no
	}
	if c.gang != nil {
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, is_active FROM handling_gangs WHERE id = $1`, *c.gang).Scan(&gb, &active); err != nil || gb != branch || !active {
			return nil, fieldErrors{"gangId": "Choose an active gang of the rake's branch."}
		}
	}
	if c.movement != "rack" {
		return nil, nil
	}
	snap := map[string]any{}
	for _, p := range []struct {
		field, role, key string
		id               *uuid.UUID
	}{{"whPartyId", "is_warehousing", "warehousing", c.whParty}, {"consigneeId", "is_consignee", "consignee", c.consignee}, {"consignorId", "is_consignor", "consignor", c.consign}} {
		var name string
		var addr, gstin *string
		var ok bool
		if err := tx.QueryRow(q.ctx, `SELECT name, address, gstin, is_active AND `+map[string]string{"is_warehousing": "is_warehousing", "is_consignee": "is_consignee", "is_consignor": "is_consignor"}[p.role]+`
			FROM handling_parties WHERE id = $1 AND company_id = $2`, *p.id, q.company).Scan(&name, &addr, &gstin, &ok); err != nil || !ok {
			return nil, fieldErrors{p.field: "Select an active party kept for this role in the H&T masters."}
		}
		snap[p.key] = map[string]any{"id": *p.id, "name": name, "address": addr, "gstin": gstin}
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	s := string(b)
	return &s, nil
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
		key, err := once(q, tx, r)
		if err != nil {
			return err
		}
		c.id = line
		snap, err := checkChallanMasters(q, tx, branch, &c)
		if err != nil {
			return err
		}
		if err := checkAllocation(q, tx, id, line, c); err != nil {
			return err
		}
		if err := checkMatches(q, tx, id, line, c.product, c.matches); err != nil {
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
				transporter_id, warehouse_id, godown_id, shortage, excess, gang_id, remarks, wh_party_id, consignee_id, consignor_id, parties_snapshot, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9::numeric, $10, $11, $12, $13, $14, $15::numeric, $16::numeric, $17, $18, $19, $20, $21, $22::jsonb, $23) RETURNING id`,
				q.company, id, c.movement, number, c.manual, istDate(time.Now()), c.product, q3(c.qty), q3(mt), c.vehicle, c.truck, c.transporter, c.warehouse, c.godown,
				q3(c.short), q3(c.excess), c.gang, c.remarks, c.whParty, c.consignee, c.consign, snap, q.p.UserID).Scan(&saved); err != nil {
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
			if oldMovement != c.movement {
				return problem(http.StatusConflict, "movement_fixed", "A challan keeps its movement and number; cancel it and enter a new one under the other tab.")
			}
			if status != "active" {
				return problem(http.StatusConflict, "challan_cancelled", "This challan is cancelled; activate it before changing it.")
			}
			if err := dropLoads(q, tx, saved); err != nil {
				return err
			}
			if c.manual == "" {
				c.manual = number
			}
			if _, err := tx.Exec(q.ctx, `UPDATE handling_challans SET manual_no = $2, product_id = $3, quantity = $4::numeric, alt_quantity = $5::numeric, vehicle_id = $6,
				truck_no = $7, transporter_id = $8, warehouse_id = $9, godown_id = $10, shortage = $11::numeric, excess = $12::numeric, gang_id = $13, remarks = $14,
				wh_party_id = $15, consignee_id = $16, consignor_id = $17, parties_snapshot = COALESCE($18::jsonb, parties_snapshot), version = version + 1 WHERE id = $1`,
				saved, c.manual, c.product, q3(c.qty), q3(mt), c.vehicle, c.truck, c.transporter, c.warehouse, c.godown, q3(c.short), q3(c.excess), c.gang, c.remarks,
				c.whParty, c.consignee, c.consign, snap); err != nil {
				return err
			}
		}
		if err := saveMatches(q, tx, saved, c.matches); err != nil {
			return err
		}
		if err := putLoads(q, tx, id, saved); err != nil {
			return err
		}
		if err := keep(q, tx, key, saved); err != nil {
			return err
		}
		q.audit(tx, "challan_saved", "handling_job", id.String(), map[string]any{"challan": number, "movement": c.movement, "qty": q3(c.qty), "wagons": len(c.matches)})
		return touch(q, tx, id)
	})
	answer(w, r, err, map[bool]int{true: http.StatusCreated, false: http.StatusOK}[line == nil], map[string]any{"id": saved, "challanNo": number})
}

// setChallanStatus cancels a challan (it stays listed, its truck comes off the rake and its wagon
// matches are released) or activates it again, rechecking its wagons and goods. A repeat of the same
// change does nothing.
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
			var product uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT status, product_id FROM handling_challans WHERE id = $1 AND job_id = $2 FOR UPDATE`, *line, id).Scan(&now, &product); err != nil {
				return err
			}
			if now == status {
				return nil
			}
			if status == "cancelled" {
				if err := dropLoads(q, tx, *line); err != nil {
					return err
				}
			} else {
				rows, err := tx.Query(q.ctx, `SELECT wagon_id, (quantity * 1000)::bigint FROM handling_challan_wagons WHERE challan_id = $1`, *line)
				if err != nil {
					return err
				}
				var ms []match
				for rows.Next() {
					var m match
					if err := rows.Scan(&m.wagon, &m.qty); err != nil {
						rows.Close()
						return err
					}
					ms = append(ms, m)
				}
				rows.Close()
				if err := checkMatches(q, tx, id, line, product, ms); err != nil {
					var fe fieldErrors
					if !errors.As(err, &fe) {
						return err
					}
					why := make([]string, 0, len(fe))
					for _, m := range fe {
						why = append(why, m)
					}
					sort.Strings(why)
					return problem(http.StatusConflict, "match_taken", "Its wagons are now matched to other challans: "+strings.Join(why, " "))
				}
				// Its godown's share of the Distribution must still have room.
				c := challanRow{product: product}
				if err := tx.QueryRow(q.ctx, `SELECT transporter_id, warehouse_id, godown_id, (quantity * 1000)::bigint FROM handling_challans WHERE id = $1`, *line).Scan(&c.transporter, &c.warehouse, &c.godown, &c.qty); err != nil {
					return err
				}
				if err := checkAllocation(q, tx, id, line, c); err != nil {
					var fe fieldErrors
					if !errors.As(err, &fe) {
						return err
					}
					why := make([]string, 0, len(fe))
					for _, m := range fe {
						why = append(why, m)
					}
					sort.Strings(why)
					return problem(http.StatusConflict, "allocation_taken", "It no longer fits its Distribution: "+strings.Join(why, " "))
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

// deleteChallan removes a cancelled challan entered by mistake; an active one is cancelled first.
func (h *Handler) deleteChallan(w http.ResponseWriter, r *http.Request) {
	id, line, ok := jobLine(r, "challanID")
	if !ok {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	// An issued challan is never deleted (Rajan, 29 Dec): cancelled, it stays in the register under its
	// number and counts for nothing; its number is never issued again.
	err := h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		// The rake first, as every change does: its branch must be the user's to edit (the challan table's
		// policy is company-wide), so another branch's challan number is never shown.
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
			return err
		}
		var no string
		if err := tx.QueryRow(q.ctx, `SELECT challan_no FROM handling_challans WHERE id = $1 AND job_id = $2`, *line, id).Scan(&no); err != nil {
			return err
		}
		return problem(http.StatusConflict, "challan_issued", "Challan "+no+" is issued and stays in the register; cancel it instead. Its number is not used again.")
	})
	reply(w, r, err)
}

// createParty adds one of the vendor's parties to the H&T masters, with the roles it may play.
func (h *Handler) createParty(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Address, Gstin              string
		Warehousing, Consignee, Consignor bool
		PartyID                           string `json:"partyId"`
	}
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
	if !in.Warehousing && !in.Consignee && !in.Consignor {
		f["roles"] = "Tick at least one role: warehousing party, consignee or consignor."
	}
	master := partyMasterID(in.PartyID, f)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var id uuid.UUID
	err := h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		if err := checkPartyMaster(q, tx, master); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_parties (company_id, name, address, gstin, is_warehousing, is_consignee, is_consignor, party_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`, q.company, name, addr, gstin, in.Warehousing, in.Consignee, in.Consignor, master, q.p.UserID).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "delivery_party_created", "handling_party", id.String(), map[string]any{"name": name, "partyId": master})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// partyMasterID reads the optional group Party an H&T party points to.
func partyMasterID(s string, f fieldErrors) *uuid.UUID {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		f["partyId"] = "Choose a Party from the Party master."
		return nil
	}
	return &id
}

// checkPartyMaster lets an H&T party point only to an approved, active Party of the company's group,
// and only for a user who may see the Party master.
func checkPartyMaster(q *req, tx pgx.Tx, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	if !mayReadPartyMaster(q) {
		return fieldErrors{"partyId": "Linking to the Party master needs the right to view it."}
	}
	var status string
	var active bool
	if err := tx.QueryRow(q.ctx, `SELECT p.approval_status, p.is_active FROM parties p JOIN companies c ON c.group_id = p.group_id
		WHERE p.id = $1 AND c.id = $2`, *id, q.company).Scan(&status, &active); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fieldErrors{"partyId": "Choose a Party of this company's group."}
		}
		return err
	}
	if status != "approved" || !active {
		return fieldErrors{"partyId": "Choose an approved, active Party; this one is " + map[bool]string{true: status, false: "closed"}[active] + "."}
	}
	return nil
}

// mayReadPartyMaster: contact details and PAN from the Party master show only to a user with its view right.
func mayReadPartyMaster(q *req) bool {
	all, ids := q.perms.Branches("master.party", authz.View)
	return all || len(ids) > 0
}

// linkParty points an H&T party to a group Party, or clears the link; saved challans keep their names.
func (h *Handler) linkParty(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		PartyID string `json:"partyId"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	master := partyMasterID(in.PartyID, f)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		if err := checkPartyMaster(q, tx, master); err != nil {
			return err
		}
		tag, err := tx.Exec(q.ctx, `UPDATE handling_parties SET party_id = $3 WHERE id = $1 AND company_id = $2`, id, q.company, master)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		q.audit(tx, "delivery_party_linked", "handling_party", id.String(), map[string]any{"partyId": master})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id})
}

// listParties lists the vendor's parties, active and closed, for the party pickers and the masters.
// A party linked to the group Party master also carries the Party's code, its current address's
// State, District, Block and PIN (from the geography catalogue) and, for a user who may view the
// Party master, its PAN and main contact's mobile and email.
func (h *Handler) listParties(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	type party struct {
		ID          uuid.UUID  `json:"id"`
		Name        string     `json:"name"`
		Address     *string    `json:"address"`
		Gstin       *string    `json:"gstin"`
		Warehousing bool       `json:"warehousing"`
		Consignee   bool       `json:"consignee"`
		Consignor   bool       `json:"consignor"`
		Active      bool       `json:"active"`
		PartyID     *uuid.UUID `json:"partyId"`
		Code        *string    `json:"code"`
		Pan         *string    `json:"pan"`
		Mobile      *string    `json:"mobile"`
		Email       *string    `json:"email"`
		StateID     *uuid.UUID `json:"stateId"`
		State       *string    `json:"state"`
		DistrictID  *uuid.UUID `json:"districtId"`
		District    *string    `json:"district"`
		BlockID     *uuid.UUID `json:"blockId"`
		Block       *string    `json:"block"`
		Pin         *string    `json:"pin"`
	}
	var out []party
	contacts := mayReadPartyMaster(q)
	err := h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT hp.id, hp.name, hp.address, hp.gstin, hp.is_warehousing, hp.is_consignee, hp.is_consignor, hp.is_active,
			hp.party_id, p.code, CASE WHEN $2 THEN p.pan END, CASE WHEN $2 THEN ct.mobile1 END, CASE WHEN $2 THEN ct.email END,
			ad.state_id, st.name, ad.district_id, di.name, ad.block_id, bl.name, ad.pin
			FROM handling_parties hp
			LEFT JOIN parties p ON p.id = hp.party_id
			LEFT JOIN LATERAL (SELECT a.state_id, a.district_id, a.block_id, a.pin FROM party_addresses a
				WHERE a.party_id = p.id AND a.valid_from <= (now() AT TIME ZONE 'Asia/Kolkata')::date AND (a.valid_to IS NULL OR a.valid_to >= (now() AT TIME ZONE 'Asia/Kolkata')::date)
				ORDER BY array_position(ARRAY['registered', 'billing', 'office', 'delivery', 'other'], a.purpose), a.created_at LIMIT 1) ad ON true
			LEFT JOIN reference_entries st ON st.id = ad.state_id
			LEFT JOIN reference_entries di ON di.id = ad.district_id
			LEFT JOIN reference_entries bl ON bl.id = ad.block_id
			LEFT JOIN LATERAL (SELECT c.mobile1, c.email FROM party_contacts c
				WHERE c.party_id = p.id AND c.valid_from <= (now() AT TIME ZONE 'Asia/Kolkata')::date AND (c.valid_to IS NULL OR c.valid_to >= (now() AT TIME ZONE 'Asia/Kolkata')::date)
				ORDER BY c.purpose <> 'main', c.created_at LIMIT 1) ct ON true
			WHERE hp.company_id = $1 ORDER BY hp.name`, q.company, contacts)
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
	httpx.JSON(w, http.StatusOK, map[string]any{"parties": out, "contactsShown": contacts})
}

// rackProblems is what keeps an open rake from closing on its Rack Receive entries: every wagon
// entered, every received bag handled, every handled bag on an active challan, each challan matched
// to its wagons in full.
func rackProblems(k *rackView, received, handled, handledNet, moved int64) []string {
	out := []string{}
	if len(k.Products) == 0 && len(k.WagonEntries) == 0 {
		return out
	}
	if k.WagonCount != nil && len(k.WagonEntries) < *k.WagonCount {
		out = append(out, fmt.Sprintf("Wagon Entry has %d of the rake's %d wagons.", len(k.WagonEntries), *k.WagonCount))
	}
	if handled != received {
		out = append(out, "Wagon Entry takes "+q3(handled)+" of the "+q3(received)+" received.")
	}
	if len(k.Challans) > 0 && moved != handledNet {
		out = append(out, "Delivery challans move "+q3(moved)+" of the "+q3(handledNet)+" handled (net).")
	}
	for _, c := range k.Challans {
		if c.Status == "active" && c.Matched != c.Quantity {
			out = append(out, "Challan "+c.ChallanNo+" is matched to wagons for "+c.Matched+" of "+c.Quantity+".")
		}
	}
	return out
}

// exportChallans is Delivery Challan's Export Local + Rack: both movements of one rake in one list,
// cancelled challans included and marked. It answers CSV; ?format=xlsx turns the same rows into an
// Excel workbook (the shared export middleware), with the same check and audit.
func (h *Handler) exportChallans(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var v *jobView
	err = h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		if v, err = loadJob(q, tx, id); err != nil {
			return err
		}
		if !q.branchAllowed(ResJob, authz.View, v.BranchID) {
			return errNoAccess
		}
		q.audit(tx, "challans_exported", "handling_job", id.String(), map[string]any{"format": r.URL.Query().Get("format")})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{"Movement", "Delivery No.", "Manual No.", "Date", "Product", "Qty", "Qty (MT)", "Vehicle No", "Transporter", "Warehouse", "Godown",
		"Shortage", "Excess", "Total Qty", "Unloading Labour", "Warehousing Party", "Consignee", "Consignor", "Matched to Wagons", "Remarks", "Status"})
	s := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	if v.Rack != nil {
		for _, c := range v.Rack.Challans {
			mv := map[string]string{"local": "Local Movement", "rack": "Rack Movement"}[c.Movement]
			st := map[string]string{"active": "Active", "cancelled": "Cancelled"}[c.Status]
			_ = cw.Write([]string{mv, c.ChallanNo, c.ManualNo, c.Date, c.Product, c.Quantity, s(c.Alt), c.TruckNo, c.Transporter, c.Warehouse, c.Godown,
				c.Shortage, c.Excess, c.Total, s(c.Gang), s(c.WHParty), s(c.Consignee), s(c.Consignor), c.Matched, s(c.Remarks), st})
		}
	}
	cw.Flush()
	ref := fmt.Sprintf("rack-%d", v.No)
	if v.Rack != nil && v.Rack.RefNo != nil {
		ref = *v.Rack.RefNo
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="delivery-challans-local-rack-`+ref+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// ---------- Movement allocations ----------

// allocation is one godown's share of a rack's Distribution (product, transporter, warehouse), and
// what active challans have moved against it. Challan entry offers only these destinations.
type allocation struct {
	ProductID     uuid.UUID `json:"productId"`
	TransporterID uuid.UUID `json:"transporterId"`
	Transporter   string    `json:"transporter"`
	WarehouseID   uuid.UUID `json:"warehouseId"`
	Warehouse     string    `json:"warehouse"`
	GodownID      uuid.UUID `json:"godownId"`
	Godown        string    `json:"godown"`
	Allocated     string    `json:"allocated"`
	Moved         string    `json:"moved"` // active challans' quantity to this godown
}

const allocationSQL = `
	WITH a AS (
	  SELECT d.product_id, d.transporter_id, d.warehouse_id, g.godown_id, sum(g.quantity) AS allocated
	  FROM handling_distributions d JOIN handling_distribution_godowns g ON g.distribution_id = d.id
	  WHERE d.job_id = $1 GROUP BY 1, 2, 3, 4),
	m AS (
	  SELECT product_id, transporter_id, warehouse_id, godown_id, sum(quantity) AS moved
	  FROM handling_challans WHERE job_id = $1 AND status = 'active' AND ($2::uuid IS NULL OR id <> $2) GROUP BY 1, 2, 3, 4)
	SELECT a.product_id, a.transporter_id, t.name, a.warehouse_id, w.name, a.godown_id, g.name, (a.allocated * 1000)::bigint, (COALESCE(m.moved, 0) * 1000)::bigint
	FROM a JOIN handling_transporters t ON t.id = a.transporter_id JOIN handling_sites w ON w.id = a.warehouse_id JOIN handling_sites g ON g.id = a.godown_id
	LEFT JOIN m USING (product_id, transporter_id, warehouse_id, godown_id)
	ORDER BY t.name, w.name, g.name`

func loadAllocations(q *req, tx pgx.Tx, job uuid.UUID, except *uuid.UUID) ([]allocation, map[[4]uuid.UUID][2]int64, error) {
	rows, err := tx.Query(q.ctx, allocationSQL, job, except)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	list := []allocation{}
	by := map[[4]uuid.UUID][2]int64{}
	for rows.Next() {
		var a allocation
		var alloc, moved int64
		if err := rows.Scan(&a.ProductID, &a.TransporterID, &a.Transporter, &a.WarehouseID, &a.Warehouse, &a.GodownID, &a.Godown, &alloc, &moved); err != nil {
			return nil, nil, err
		}
		a.Allocated, a.Moved = q3(alloc), q3(moved)
		list = append(list, a)
		by[[4]uuid.UUID{a.ProductID, a.TransporterID, a.WarehouseID, a.GodownID}] = [2]int64{alloc, moved}
	}
	return list, by, rows.Err()
}

// checkAllocation keeps a challan to its rack's Distribution: the transporter, warehouse and godown must
// be a saved split of that product, and active challans (this one's own earlier quantity given back)
// may move at most the godown's share. The screen offers the same choices; this refuses a stale or
// forged one.
func checkAllocation(q *req, tx pgx.Tx, job uuid.UUID, challan *uuid.UUID, c challanRow) error {
	_, by, err := loadAllocations(q, tx, job, challan)
	if err != nil {
		return err
	}
	var tOK, wOK bool
	for k := range by {
		if k[0] == c.product && k[1] == c.transporter {
			tOK = true
			if k[2] == c.warehouse {
				wOK = true
			}
		}
	}
	switch {
	case !tOK:
		return fieldErrors{"transporterId": "Choose a transporter this rack's Distribution gives the product to."}
	case !wOK:
		return fieldErrors{"warehouseId": "Choose a warehouse this rack's Distribution gives the product to with this transporter."}
	}
	a, ok := by[[4]uuid.UUID{c.product, c.transporter, c.warehouse, c.godown}]
	if !ok {
		return fieldErrors{"godownId": "Choose a godown from this distribution's Transfer split."}
	}
	if left := a[0] - a[1]; c.qty > left {
		return fieldErrors{"quantity": "At most " + q3(left) + " can move to this godown (split " + q3(a[0]) + ", other active challans " + q3(a[1]) + ")."}
	}
	return nil
}

// allocationsHold checks, after a Distribution change, that no godown now holds less than its active
// challans have moved.
func allocationsHold(q *req, tx pgx.Tx, job uuid.UUID) error {
	_, by, err := loadAllocations(q, tx, job, nil)
	if err != nil {
		return err
	}
	rows, err := tx.Query(q.ctx, `SELECT c.challan_no, c.product_id, c.transporter_id, c.warehouse_id, c.godown_id, (sum(c.quantity) OVER (PARTITION BY c.product_id, c.transporter_id, c.warehouse_id, c.godown_id) * 1000)::bigint
		FROM handling_challans c WHERE c.job_id = $1 AND c.status = 'active' ORDER BY c.challan_no`, job)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var no string
		var p, t, w, g uuid.UUID
		var moved int64
		if err := rows.Scan(&no, &p, &t, &w, &g, &moved); err != nil {
			return err
		}
		if a := by[[4]uuid.UUID{p, t, w, g}]; moved > a[0] {
			return problem(http.StatusConflict, "allocation_short", "Challan "+no+" and other active challans move "+q3(moved)+" to its godown, more than this change leaves ("+q3(a[0])+"). Cancel or change those challans first.")
		}
	}
	return rows.Err()
}

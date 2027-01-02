package handling

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// Handling masters: services (company-wide), and per branch: sites, gangs, rate contracts with
// their rates, and where gang wages are booked.

func (h *Handler) setup(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type service struct {
		ID     uuid.UUID `json:"id"`
		Code   string    `json:"code"`
		Name   string    `json:"name"`
		Kind   string    `json:"kind"`
		ItemID uuid.UUID `json:"itemId"`
		Item   string    `json:"item"`
		SAC    string    `json:"sac"`
		GST    string    `json:"gstRate"`
		Active bool      `json:"active"`
	}
	type site struct {
		ID      uuid.UUID  `json:"id"`
		Code    string     `json:"code"`
		Name    string     `json:"name"`
		Kind    string     `json:"kind"`
		Active  bool       `json:"active"`
		FreeHrs *int       `json:"railwayFreeHours"`
		Parent  *uuid.UUID `json:"parentId"`
	}
	type gang struct {
		ID        uuid.UUID `json:"id"`
		Code      string    `json:"code"`
		Name      string    `json:"name"`
		TypeID    uuid.UUID `json:"gangTypeId"`
		Type      string    `json:"gangType"`
		Party     string    `json:"party"`
		Leader    *string   `json:"leader"`
		Headcount int       `json:"headcount"`
		Active    bool      `json:"active"`
		PAN       *string   `json:"pan"`
	}
	type rate struct {
		ServiceID  uuid.UUID `json:"serviceId"`
		Service    string    `json:"service"`
		Kind       string    `json:"kind"`
		Basis      string    `json:"basis"`
		ClientRate string    `json:"clientRate"`
	}
	type gangType struct {
		ID     uuid.UUID `json:"id"`
		Code   string    `json:"code"`
		Name   string    `json:"name"`
		Active bool      `json:"active"`
	}
	type labourRate struct {
		ID        uuid.UUID  `json:"id"`
		TypeID    uuid.UUID  `json:"gangTypeId"`
		Type      string     `json:"gangType"`
		Operation string     `json:"operation"`
		SiteID    *uuid.UUID `json:"siteId"`
		Site      string     `json:"site"`
		Basis     string     `json:"basis"`
		Rate      string     `json:"rate"`
		From      string     `json:"validFrom"`
	}
	type vehicle struct {
		ID          uuid.UUID  `json:"id"`
		No          string     `json:"vehicleNo"`
		Kind        string     `json:"kind"`
		Owner       *string    `json:"owner"`
		Capacity    *string    `json:"capacity"`
		Active      bool       `json:"active"`
		Transporter *string    `json:"transporter"`
		TransportID *uuid.UUID `json:"transporterId"`
		Party       *string    `json:"party"`
		Insurance   *string    `json:"insuranceUpto"`
		Fitness     *string    `json:"fitnessUpto"`
		Permit      *string    `json:"permitUpto"`
		PUC         *string    `json:"pucUpto"`
	}
	type transporter struct {
		ID     uuid.UUID `json:"id"`
		Code   string    `json:"code"`
		Name   string    `json:"name"`
		Phone  *string   `json:"phone"`
		Party  string    `json:"party"`
		Active bool      `json:"active"`
		PAN    *string   `json:"pan"`
		GST    string    `json:"gstMode"`
		TDSOn  *string   `json:"tdsDeclaredOn"`
	}
	type truckRate struct {
		ID          uuid.UUID  `json:"id"`
		DistanceID  uuid.UUID  `json:"distanceId"`
		Route       string     `json:"route"`
		TransportID *uuid.UUID `json:"transporterId"`
		Transporter string     `json:"transporter"`
		Basis       string     `json:"basis"`
		Rate        string     `json:"rate"`
		From        string     `json:"validFrom"`
	}
	type distance struct {
		ID       uuid.UUID  `json:"id"`
		FromID   uuid.UUID  `json:"fromSiteId"`
		From     string     `json:"from"`
		ToSiteID *uuid.UUID `json:"toSiteId"`
		To       string     `json:"to"`
		Km       string     `json:"km"`
		Active   bool       `json:"active"`
	}
	type contract struct {
		ID           uuid.UUID `json:"id"`
		Code         string    `json:"code"`
		Name         string    `json:"name"`
		CustomerID   uuid.UUID `json:"customerId"`
		Customer     string    `json:"customer"`
		CustAddress  string    `json:"customerAddress"`
		ValidFrom    string    `json:"validFrom"`
		ValidTo      *string   `json:"validTo"`
		FreeHours    int       `json:"freeHours"`
		TransportGST string    `json:"transportGst"`
		TExempt      bool      `json:"transportExempt"`
		HExempt      bool      `json:"handlingExempt"`
		WorkOrder    *string   `json:"workOrderNo"`
		Active       bool      `json:"active"`
		Rates        []rate    `json:"rates"`
		id           uuid.UUID
	}
	type settings struct {
		LabourItemID    *uuid.UUID `json:"labourItemId"`
		HireItemID      *uuid.UUID `json:"hireItemId"`
		DemurrageItemID *uuid.UUID `json:"demurrageItemId"`
		WharfageItemID  *uuid.UUID `json:"wharfageItemId"`
		RailwayID       *uuid.UUID `json:"railwaySupplierId"`
		Railway         *string    `json:"railwaySupplier"`
	}
	out := map[string]any{}
	err = h.tx(q, ResSetup, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResSetup, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT s.id, s.code, s.name, s.kind, s.item_id, i.name, COALESCE(i.hsn_code, ''), trim_scale(i.gst_rate)::text, s.is_active
			FROM handling_services s JOIN items i ON i.id = s.item_id WHERE s.company_id = $1 ORDER BY s.code`, q.company)
		if err != nil {
			return err
		}
		services, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (service, error) {
			var x service
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.Kind, &x.ItemID, &x.Item, &x.SAC, &x.GST, &x.Active)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT id, code, name, kind, is_active, railway_free_hours, parent_id FROM handling_sites WHERE branch_id = $1 ORDER BY code`, branch)
		if err != nil {
			return err
		}
		sites, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (site, error) {
			var x site
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.Kind, &x.Active, &x.FreeHrs, &x.Parent)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT g.id, g.code, g.name, g.gang_type_id, t.name, sp.code || ' ' || sp.name, g.leader, g.headcount, g.is_active, g.pan
			FROM handling_gangs g JOIN handling_gang_types t ON t.id = g.gang_type_id JOIN suppliers sp ON sp.id = g.supplier_id WHERE g.branch_id = $1 ORDER BY g.code`, branch)
		if err != nil {
			return err
		}
		gangs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (gang, error) {
			var x gang
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.TypeID, &x.Type, &x.Party, &x.Leader, &x.Headcount, &x.Active, &x.PAN)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT id, code, name, is_active FROM handling_gang_types WHERE company_id = $1 ORDER BY code`, q.company)
		if err != nil {
			return err
		}
		types, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (gangType, error) {
			var x gangType
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.Active)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT l.id, l.gang_type_id, t.name, l.operation, l.site_id, COALESCE(s.code || ' ' || s.name, 'All rake points'), l.basis, l.rate::text, l.valid_from::text
			FROM handling_labour_rates l JOIN handling_gang_types t ON t.id = l.gang_type_id LEFT JOIN handling_sites s ON s.id = l.site_id
			WHERE l.branch_id = $1 ORDER BY t.code, l.operation, s.code NULLS FIRST, l.valid_from DESC`, branch)
		if err != nil {
			return err
		}
		labour, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (labourRate, error) {
			var x labourRate
			return x, r.Scan(&x.ID, &x.TypeID, &x.Type, &x.Operation, &x.SiteID, &x.Site, &x.Basis, &x.Rate, &x.From)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT v.id, v.vehicle_no, v.kind, v.owner, trim_scale(v.capacity)::text, v.is_active, t.name, v.transporter_id, sp.code || ' ' || sp.name,
			v.insurance_upto::text, v.fitness_upto::text, v.permit_upto::text, v.puc_upto::text
			FROM handling_vehicles v LEFT JOIN handling_transporters t ON t.id = v.transporter_id LEFT JOIN suppliers sp ON sp.id = COALESCE(t.supplier_id, v.supplier_id)
			WHERE v.branch_id = $1 ORDER BY v.vehicle_no`, branch)
		if err != nil {
			return err
		}
		vehicles, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (vehicle, error) {
			var x vehicle
			return x, r.Scan(&x.ID, &x.No, &x.Kind, &x.Owner, &x.Capacity, &x.Active, &x.Transporter, &x.TransportID, &x.Party, &x.Insurance, &x.Fitness, &x.Permit, &x.PUC)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT d.id, d.from_site_id, f.code || ' ' || f.name, d.to_site_id, COALESCE(t.code || ' ' || t.name, d.to_place), trim_scale(d.km)::text, d.is_active
			FROM handling_distances d JOIN handling_sites f ON f.id = d.from_site_id LEFT JOIN handling_sites t ON t.id = d.to_site_id
			WHERE d.branch_id = $1 ORDER BY f.code, 5`, branch)
		if err != nil {
			return err
		}
		distances, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (distance, error) {
			var x distance
			return x, r.Scan(&x.ID, &x.FromID, &x.From, &x.ToSiteID, &x.To, &x.Km, &x.Active)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT t.id, t.code, t.name, t.phone, sp.code || ' ' || sp.name, t.is_active, t.pan, t.gst_mode, t.tds_declared_on::text FROM handling_transporters t JOIN suppliers sp ON sp.id = t.supplier_id WHERE t.branch_id = $1 ORDER BY t.code`, branch)
		if err != nil {
			return err
		}
		transporters, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (transporter, error) {
			var x transporter
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.Phone, &x.Party, &x.Active, &x.PAN, &x.GST, &x.TDSOn)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT r.id, r.distance_id, f.code || ' → ' || COALESCE(ts.code || ' ' || ts.name, d.to_place) || ' (' || trim_scale(d.km) || ' km)',
			r.transporter_id, COALESCE(t.name, 'Any truck'), r.basis, r.rate::text, r.valid_from::text
			FROM handling_truck_rates r JOIN handling_distances d ON d.id = r.distance_id JOIN handling_sites f ON f.id = d.from_site_id
			LEFT JOIN handling_sites ts ON ts.id = d.to_site_id LEFT JOIN handling_transporters t ON t.id = r.transporter_id
			WHERE r.branch_id = $1 ORDER BY 3, 5, r.valid_from DESC`, branch)
		if err != nil {
			return err
		}
		truckRates, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (truckRate, error) {
			var x truckRate
			return x, r.Scan(&x.ID, &x.DistanceID, &x.Route, &x.TransportID, &x.Transporter, &x.Basis, &x.Rate, &x.From)
		})
		if err != nil {
			return err
		}
		type pick struct {
			ID   uuid.UUID `json:"id"`
			Name string    `json:"name"`
		}
		rows, err = tx.Query(q.ctx, `SELECT id, code || ' ' || name FROM suppliers WHERE company_id = $1 AND is_active ORDER BY code`, q.company)
		if err != nil {
			return err
		}
		suppliers, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pick])
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT id, code || ' ' || name || ' (SAC ' || COALESCE(hsn_code, '?') || ', GST ' || trim_scale(gst_rate) || '%)' FROM items
			WHERE company_id = $1 AND is_active AND kind = 'service' ORDER BY code`, q.company)
		if err != nil {
			return err
		}
		serviceItems, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pick])
		if err != nil {
			return err
		}
		// The vendor's goods a rake carries (Rack Received Products).
		rows, err = tx.Query(q.ctx, `SELECT id, code || ' ' || name FROM items WHERE company_id = $1 AND is_active AND kind = 'goods' ORDER BY name`, q.company)
		if err != nil {
			return err
		}
		goodsItems, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pick])
		if err != nil {
			return err
		}
		out["goodsItems"] = goodsItems
		out["gangTypes"], out["labourRates"], out["vehicles"], out["distances"], out["transporters"] = types, labour, vehicles, distances, transporters
		type rakeLookup struct {
			ID     uuid.UUID `json:"id"`
			Kind   string    `json:"kind"`
			Name   string    `json:"name"`
			Active bool      `json:"active"`
		}
		rows, err = tx.Query(q.ctx, `SELECT id, kind, name, is_active FROM handling_rake_lookups WHERE company_id = $1 ORDER BY kind, name`, q.company)
		if err != nil {
			return err
		}
		lookups, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rakeLookup, error) {
			var x rakeLookup
			return x, r.Scan(&x.ID, &x.Kind, &x.Name, &x.Active)
		})
		if err != nil {
			return err
		}
		out["rakeLookups"] = lookups
		out["truckRates"], out["suppliers"], out["serviceItems"] = truckRates, suppliers, serviceItems
		rows, err = tx.Query(q.ctx, `SELECT c.id, c.code, c.name, c.customer_id, cu.name,
			       COALESCE(NULLIF(concat_ws(', ', NULLIF(btrim(cu.address->>'line1'), ''), NULLIF(btrim(cu.address->>'line2'), ''), NULLIF(btrim(cu.address->>'city'), ''), NULLIF(btrim(cu.address->>'postalCode'), '')), ''), 'N/A'),
			       c.valid_from::text, c.valid_to::text, c.free_hours, c.transport_gst, c.is_active, c.transport_exempt, c.handling_exempt, c.work_order_no
			FROM handling_contracts c JOIN customers cu ON cu.id = c.customer_id WHERE c.branch_id = $1 ORDER BY c.code`, branch)
		if err != nil {
			return err
		}
		contracts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (contract, error) {
			x := contract{Rates: []rate{}}
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.CustomerID, &x.Customer, &x.CustAddress, &x.ValidFrom, &x.ValidTo, &x.FreeHours, &x.TransportGST, &x.Active, &x.TExempt, &x.HExempt, &x.WorkOrder)
		})
		if err != nil {
			return err
		}
		for i := range contracts {
			rows, err := tx.Query(q.ctx, `SELECT r.service_id, s.name, s.kind, r.basis, r.client_rate::text
				FROM handling_contract_rates r JOIN handling_services s ON s.id = r.service_id WHERE r.contract_id = $1 ORDER BY s.code`, contracts[i].ID)
			if err != nil {
				return err
			}
			list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rate, error) {
				var x rate
				return x, r.Scan(&x.ServiceID, &x.Service, &x.Kind, &x.Basis, &x.ClientRate)
			})
			if err != nil {
				return err
			}
			contracts[i].Rates = append(contracts[i].Rates, list...)
		}
		var st settings
		err = tx.QueryRow(q.ctx, `SELECT hb.labour_item_id, hb.hire_item_id, hb.demurrage_item_id, hb.wharfage_item_id, hb.railway_supplier_id, sp.code || ' ' || sp.name
			FROM handling_branches hb LEFT JOIN suppliers sp ON sp.id = hb.railway_supplier_id WHERE hb.branch_id = $1`, branch).
			Scan(&st.LabourItemID, &st.HireItemID, &st.DemurrageItemID, &st.WharfageItemID, &st.RailwayID, &st.Railway)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			out["settings"] = nil
		case err != nil:
			return err
		default:
			out["settings"] = st
		}
		out["services"], out["sites"], out["gangs"], out["contracts"] = services, sites, gangs, contracts
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// createService adds a handling service, billed through one of the company's service items.
func (h *Handler) createService(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code, Name, Kind, ItemID string
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 {
		f["name"] = "Give the service a name of up to 80 characters."
	}
	switch in.Kind {
	case "direct", "indirect", "transport", "other":
	default:
		f["kind"] = "Choose what it is billed on: direct unloading, indirect unloading, transport or another service (storage and warehouse work are the Warehouse (CNF) module's)."
	}
	item, err := uuid.Parse(in.ItemID)
	if err != nil {
		f["itemId"] = "Choose the service item it is billed as (its SAC and GST rate are used)."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		var kind string
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT kind, is_active FROM items WHERE id = $1 AND company_id = $2`, item, q.company).Scan(&kind, &active); err != nil || kind != "service" || !active {
			return fieldErrors{"itemId": "Choose an active service item of this company."}
		}
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_services (id, company_id, code, name, kind, item_id, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			id, q.company, code, name, in.Kind, item, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "service_created", "handling_service", id.String(), map[string]any{"code": code, "kind": in.Kind})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) createSite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID, Code, Name, Kind, ParentID string
		RailwayFreeHours                     *int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	if in.RailwayFreeHours != nil && (*in.RailwayFreeHours < 0 || *in.RailwayFreeHours > 240 || in.Kind != "rake_point") {
		f["railwayFreeHours"] = "The railway's free hours (0 to 240) are given for a rake point only."
	}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up Handling."
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 {
		f["name"] = "Give the site a name of up to 80 characters."
	}
	switch in.Kind {
	case "rake_point", "warehouse", "godown":
	default:
		f["kind"] = "Choose rake point, warehouse or godown."
	}
	// A godown may belong to a warehouse (Rajan's Delivery Challan: the warehouse's godowns).
	parent := optUUID(in.ParentID, f, "parentId")
	if parent != nil && in.Kind != "godown" {
		f["parentId"] = "Only a godown belongs to a warehouse."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		if parent != nil {
			var pb uuid.UUID
			var kind string
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind FROM handling_sites WHERE id = $1`, *parent).Scan(&pb, &kind); err != nil || pb != branch || kind != "warehouse" {
				return fieldErrors{"parentId": "Choose a warehouse of the same branch."}
			}
		}
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_sites (id, company_id, branch_id, code, name, kind, railway_free_hours, created_by, parent_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, q.company, branch, code, name, in.Kind, in.RailwayFreeHours, q.p.UserID, parent); err != nil {
			return err
		}
		q.audit(tx, "site_created", "handling_site", id.String(), map[string]any{"code": code, "kind": in.Kind})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) createGang(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID, Code, Name, Leader, GangTypeID, SupplierID, PAN string
		Headcount                                                 int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up Handling."
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 {
		f["name"] = "Give the gang a name of up to 80 characters."
	}
	if in.Headcount < 0 || in.Headcount > 500 {
		f["headcount"] = "Give a headcount from 0 to 500."
	}
	leader := optText(in.Leader)
	if leader != nil && len([]rune(*leader)) > 80 {
		f["leader"] = "Use at most 80 characters."
	}
	gtype, err := uuid.Parse(in.GangTypeID)
	if err != nil {
		f["gangTypeId"] = "Choose the gang's group type."
	}
	sup, err := uuid.Parse(in.SupplierID)
	if err != nil {
		f["supplierId"] = "Choose the gang's party ledger (a supplier): its wage bills are owed there."
	}
	pan := readPAN(in.PAN, f)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM handling_gang_types WHERE id = $1 AND company_id = $2`, gtype, q.company).Scan(&active); err != nil || !active {
			return fieldErrors{"gangTypeId": "Choose an active gang group type."}
		}
		if err := checkSupplier(q, tx, sup, "supplierId"); err != nil {
			return err
		}
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_gangs (id, company_id, branch_id, code, name, gang_type_id, supplier_id, leader, headcount, created_by, pan) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			id, q.company, branch, code, name, gtype, sup, leader, in.Headcount, q.p.UserID, pan); err != nil {
			return err
		}
		q.audit(tx, "gang_created", "handling_gang", id.String(), map[string]any{"code": code})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

type rateIn struct {
	ServiceID  string `json:"serviceId"`
	Basis      string `json:"basis"`
	ClientRate string `json:"clientRate"`
}

func (h *Handler) createContract(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID, CustomerID, Code, Name, ValidFrom, ValidTo, TransportGST, WorkOrderNo string
		FreeHours                                                                       *int
		TransportExempt, HandlingExempt                                                 bool
		Rates                                                                           []rateIn
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up Handling."
	}
	cust, err := uuid.Parse(in.CustomerID)
	if err != nil {
		f["customerId"] = "Choose the client."
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 {
		f["name"] = "Give the contract a name of up to 80 characters."
	}
	from, err := time.Parse("2006-01-02", in.ValidFrom)
	if err != nil {
		f["validFrom"] = "Give the date the rates start."
	}
	var to *time.Time
	if strings.TrimSpace(in.ValidTo) != "" {
		t, err := time.Parse("2006-01-02", in.ValidTo)
		if err != nil || t.Before(from) {
			f["validTo"] = "Give an end date on or after the start, or leave it empty."
		}
		to = &t
	}
	free := 9
	gstMode := in.TransportGST
	if gstMode == "" {
		gstMode = "forward"
	}
	if gstMode != "forward" && gstMode != "rcm" {
		f["transportGst"] = "Choose GST on transport: forward charge on our bill, or 5% under reverse charge (RCM)."
	}
	if in.FreeHours != nil {
		free = *in.FreeHours
	}
	if free < 0 || free > 240 {
		f["freeHours"] = "Give free hours from 0 to 240."
	}
	if in.TransportExempt && gstMode == "rcm" {
		f["transportGst"] = "Exempt transport carries no GST, so it cannot be under reverse charge."
	}
	wo := optText(in.WorkOrderNo)
	if wo != nil && len([]rune(*wo)) > 40 {
		f["workOrderNo"] = "Give the vendor's work order or PO number, up to 40 characters."
	}
	rates, rf := parseRates(in.Rates)
	for k, v := range rf {
		f[k] = v
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		var active bool
		var gstin string
		if err := tx.QueryRow(q.ctx, `SELECT is_active, COALESCE(gstin, '') FROM customers WHERE id = $1 AND company_id = $2`, cust, q.company).Scan(&active, &gstin); err != nil || !active {
			return fieldErrors{"customerId": "Choose an active client of this company."}
		}
		// Reverse charge on a goods transport agency applies only to a GST-registered recipient.
		if gstMode == "rcm" && gstin == "" {
			return fieldErrors{"transportGst": "Reverse charge (RCM) applies only to a vendor registered under GST; this vendor has no GSTIN."}
		}
		id = uuid.New()
		if err := contractClash(q, tx, branch, cust, from, to, uuid.Nil, "validFrom"); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_contracts (id, company_id, branch_id, customer_id, code, name, valid_from, valid_to, free_hours, transport_gst, created_by,
			transport_exempt, handling_exempt, work_order_no)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`, id, q.company, branch, cust, code, name, from, to, free, gstMode, q.p.UserID,
			in.TransportExempt, in.HandlingExempt, wo); err != nil {
			return err
		}
		if err := saveRates(q, tx, id, rates); err != nil {
			return err
		}
		q.audit(tx, "contract_created", "handling_contract", id.String(), map[string]any{"code": code, "customer": cust, "rates": len(rates)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

type rate struct {
	service    uuid.UUID
	basis      string
	client     int64
	clientText string
}

func parseRates(in []rateIn) ([]rate, fieldErrors) {
	f := fieldErrors{}
	seen := map[uuid.UUID]bool{}
	var out []rate
	for _, x := range in {
		s, err := uuid.Parse(x.ServiceID)
		if err != nil || seen[s] {
			f["rates"] = "Give each service once, with the vendor's rate."
			continue
		}
		seen[s] = true
		b := strings.ToUpper(strings.TrimSpace(x.Basis))
		switch b {
		case "MT", "BAG", "MTKM", "TRIP", "NOS":
		default:
			f["rates"] = "Say what each rate is for: a tonne (MT), a bag, a tonne-km (MTKM), a trip or a unit (NOS)."
		}
		c := parseMoney(x.ClientRate, f, "rates", false)
		out = append(out, rate{service: s, basis: b, client: c, clientText: tax.Money(c)})
	}
	return out, f
}

func saveRates(q *req, tx pgx.Tx, contract uuid.UUID, rates []rate) error {
	for _, x := range rates {
		var ok bool
		var kind string
		if err := tx.QueryRow(q.ctx, `SELECT is_active, kind FROM handling_services WHERE id = $1 AND company_id = $2`, x.service, q.company).Scan(&ok, &kind); err != nil || !ok {
			return fieldErrors{"rates": "Choose active services of this company."}
		}
		switch {
		case (kind == "direct" || kind == "indirect") && x.basis != "MT" && x.basis != "BAG":
			return fieldErrors{"rates": "Unloading is billed a tonne (MT) or a bag."}
		case kind == "transport" && x.basis != "MT" && x.basis != "MTKM" && x.basis != "BAG" && x.basis != "TRIP":
			return fieldErrors{"rates": "Transport is billed a tonne (MT), a tonne-km, a bag or a trip."}
		case kind == "other" && x.basis != "MT" && x.basis != "BAG" && x.basis != "TRIP" && x.basis != "NOS":
			return fieldErrors{"rates": "Another service is billed a tonne (MT), a bag, a trip or a unit (NOS)."}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_contract_rates (contract_id, service_id, company_id, basis, client_rate) VALUES ($1, $2, $3, $4, $5::numeric)
			ON CONFLICT (contract_id, service_id) DO UPDATE SET basis = EXCLUDED.basis, client_rate = EXCLUDED.client_rate`,
			contract, x.service, q.company, x.basis, x.clientText); err != nil {
			return err
		}
	}
	// Direct and Indirect unloading and transport are billed on measured quantities, so the
	// contract holds at most one service of each.
	var dup string
	if err := tx.QueryRow(q.ctx, `SELECT COALESCE(string_agg(DISTINCT s.kind, ', '), '') FROM handling_contract_rates r JOIN handling_services s ON s.id = r.service_id
		WHERE r.contract_id = $1 AND s.kind <> 'other' GROUP BY s.kind HAVING count(*) > 1`, contract).Scan(&dup); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if dup != "" {
		return fieldErrors{"rates": "A contract has one rate each for direct unloading, indirect unloading and transport; " + dup + " is given twice."}
	}
	return nil
}

// setRates adds or changes a contract's rates. A rate already billed stays on its invoice: bills
// keep the rate they were made at.
func (h *Handler) setRates(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "contractID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ Rates []rateIn }
	if !httpx.Decode(w, r, &in) {
		return
	}
	rates, f := parseRates(in.Rates)
	if len(rates) == 0 && len(f) == 0 {
		f["rates"] = "Give at least one rate."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM handling_contracts WHERE id = $1 FOR UPDATE`, id).Scan(&branch); err != nil {
			return err
		}
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return errNoAccess
		}
		if err := saveRates(q, tx, id, rates); err != nil {
			return err
		}
		q.audit(tx, "rates_set", "handling_contract", id.String(), map[string]any{"rates": len(rates)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setBranch chooses where a branch's gang wages are booked: an expense account and the account
// the gangs are owed in until paid.
func (h *Handler) setBranch(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ LabourItemID, HireItemID, DemurrageItemID, WharfageItemID, RailwaySupplierID string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, errNoAccess)
		return
	}
	f := fieldErrors{}
	opt := func(v, field string) *uuid.UUID {
		if strings.TrimSpace(v) == "" {
			return nil
		}
		x, err := uuid.Parse(v)
		if err != nil {
			f[field] = "Choose from the list."
		}
		return &x
	}
	items := map[string]*uuid.UUID{"labourItemId": opt(in.LabourItemID, "labourItemId"), "hireItemId": opt(in.HireItemID, "hireItemId"),
		"demurrageItemId": opt(in.DemurrageItemID, "demurrageItemId"), "wharfageItemId": opt(in.WharfageItemID, "wharfageItemId")}
	railway := opt(in.RailwaySupplierID, "railwaySupplierId")
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		for field, id := range items {
			if id == nil {
				continue
			}
			var kind string
			var active bool
			if err := tx.QueryRow(q.ctx, `SELECT kind, is_active FROM items WHERE id = $1 AND company_id = $2`, *id, q.company).Scan(&kind, &active); err != nil || kind != "service" || !active {
				return fieldErrors{field: "Choose an active service item."}
			}
		}
		if railway != nil {
			if err := checkSupplier(q, tx, *railway, "railwaySupplierId"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_branches (branch_id, company_id, labour_item_id, hire_item_id, demurrage_item_id, wharfage_item_id, railway_supplier_id, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (branch_id) DO UPDATE SET labour_item_id = EXCLUDED.labour_item_id, hire_item_id = EXCLUDED.hire_item_id, demurrage_item_id = EXCLUDED.demurrage_item_id,
			wharfage_item_id = EXCLUDED.wharfage_item_id, railway_supplier_id = EXCLUDED.railway_supplier_id, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			branch, q.company, items["labourItemId"], items["hireItemId"], items["demurrageItemId"], items["wharfageItemId"], railway, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "branch_set", "branch", branch.String(), map[string]any{"labourItem": items["labourItemId"], "hireItem": items["hireItemId"], "railway": railway})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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

// endContract gives a contract its last day, so a renewed contract can follow it. The day is not
// before a rake placed under it.
func (h *Handler) endContract(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "contractID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ ValidTo string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	to, err := time.Parse("2006-01-02", in.ValidTo)
	if err != nil {
		reply(w, r, fieldErrors{"validTo": "Give the contract's last day."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var branch, cust uuid.UUID
		var from time.Time
		var used *time.Time
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, customer_id, is_active, valid_from,
			(SELECT max((placed_at AT TIME ZONE 'Asia/Kolkata')::date) FROM handling_jobs WHERE contract_id = c.id AND status <> 'cancelled')
			FROM handling_contracts c WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &cust, &active, &from, &used); err != nil {
			return err
		}
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return errNoAccess
		}
		if to.Before(from) {
			return fieldErrors{"validTo": "Give a day on or after the contract's start, " + from.Format("02/01/2006") + "."}
		}
		if used != nil && to.Before(*used) {
			return fieldErrors{"validTo": "A rake under this contract is dated " + used.Format("02/01/2006") + "; give that day or later."}
		}
		// Moving the last day later must not run into the renewal that follows.
		if active {
			if err := contractClash(q, tx, branch, cust, from, &to, id, "validTo"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_contracts SET valid_to = $2 WHERE id = $1`, id, to); err != nil {
			return err
		}
		q.audit(tx, "contract_ended", "handling_contract", id.String(), map[string]any{"validTo": in.ValidTo})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// contractClash takes the vendor's contract lock at the branch, then refuses dates that overlap
// another contract in force for the vendor there (self aside): one contract, one rate, on any day.
// Creating, changing the last day and switching a contract back on all pass through it.
func contractClash(q *req, tx pgx.Tx, branch, cust uuid.UUID, from time.Time, to *time.Time, self uuid.UUID, field string) error {
	if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtext('handling.contract:' || $1::text || ':' || $2::text))`, branch, cust); err != nil {
		return err
	}
	var clash *string
	if err := tx.QueryRow(q.ctx, `SELECT code || ' (from ' || to_char(valid_from, 'DD/MM/YYYY') || COALESCE(' to ' || to_char(valid_to, 'DD/MM/YYYY'), '') || ')'
		FROM handling_contracts WHERE branch_id = $1 AND customer_id = $2 AND is_active AND id <> $5
		  AND valid_from <= COALESCE($4::date, 'infinity') AND COALESCE(valid_to, 'infinity') >= $3
		ORDER BY valid_from LIMIT 1`, branch, cust, from, to, self).Scan(&clash); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if clash != nil {
		return fieldErrors{field: "Contract " + *clash + " is in force for this vendor on these dates; one contract is in force on any day. Give it its last day first, or keep the dates apart."}
	}
	return nil
}

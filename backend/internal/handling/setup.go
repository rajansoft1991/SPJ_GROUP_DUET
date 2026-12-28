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
		ID     uuid.UUID `json:"id"`
		Code   string    `json:"code"`
		Name   string    `json:"name"`
		Kind   string    `json:"kind"`
		Active bool      `json:"active"`
	}
	type gang struct {
		ID        uuid.UUID `json:"id"`
		Code      string    `json:"code"`
		Name      string    `json:"name"`
		TypeID    uuid.UUID `json:"gangTypeId"`
		Type      string    `json:"gangType"`
		Leader    *string   `json:"leader"`
		Headcount int       `json:"headcount"`
		Active    bool      `json:"active"`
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
		ID       uuid.UUID `json:"id"`
		No       string    `json:"vehicleNo"`
		Kind     string    `json:"kind"`
		Owner    *string   `json:"owner"`
		Capacity *string   `json:"capacity"`
		Active   bool      `json:"active"`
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
		ID         uuid.UUID `json:"id"`
		Code       string    `json:"code"`
		Name       string    `json:"name"`
		CustomerID uuid.UUID `json:"customerId"`
		Customer   string    `json:"customer"`
		ValidFrom  string    `json:"validFrom"`
		ValidTo    *string   `json:"validTo"`
		FreeHours  int       `json:"freeHours"`
		Active     bool      `json:"active"`
		Rates      []rate    `json:"rates"`
		id         uuid.UUID
	}
	type settings struct {
		LabourAccountID  uuid.UUID `json:"labourAccountId"`
		LabourAccount    string    `json:"labourAccount"`
		PayableAccountID uuid.UUID `json:"payableAccountId"`
		PayableAccount   string    `json:"payableAccount"`
	}
	type account struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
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
		rows, err = tx.Query(q.ctx, `SELECT id, code, name, kind, is_active FROM handling_sites WHERE branch_id = $1 ORDER BY code`, branch)
		if err != nil {
			return err
		}
		sites, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (site, error) {
			var x site
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.Kind, &x.Active)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT g.id, g.code, g.name, g.gang_type_id, t.name, g.leader, g.headcount, g.is_active
			FROM handling_gangs g JOIN handling_gang_types t ON t.id = g.gang_type_id WHERE g.branch_id = $1 ORDER BY g.code`, branch)
		if err != nil {
			return err
		}
		gangs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (gang, error) {
			var x gang
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.TypeID, &x.Type, &x.Leader, &x.Headcount, &x.Active)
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
		rows, err = tx.Query(q.ctx, `SELECT id, vehicle_no, kind, owner, trim_scale(capacity)::text, is_active FROM handling_vehicles WHERE branch_id = $1 ORDER BY vehicle_no`, branch)
		if err != nil {
			return err
		}
		vehicles, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (vehicle, error) {
			var x vehicle
			return x, r.Scan(&x.ID, &x.No, &x.Kind, &x.Owner, &x.Capacity, &x.Active)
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
		out["gangTypes"], out["labourRates"], out["vehicles"], out["distances"] = types, labour, vehicles, distances
		rows, err = tx.Query(q.ctx, `SELECT c.id, c.code, c.name, c.customer_id, cu.name, c.valid_from::text, c.valid_to::text, c.free_hours, c.is_active
			FROM handling_contracts c JOIN customers cu ON cu.id = c.customer_id WHERE c.branch_id = $1 ORDER BY c.code`, branch)
		if err != nil {
			return err
		}
		contracts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (contract, error) {
			x := contract{Rates: []rate{}}
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.CustomerID, &x.Customer, &x.ValidFrom, &x.ValidTo, &x.FreeHours, &x.Active)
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
		err = tx.QueryRow(q.ctx, `SELECT hb.labour_account_id, la.code || ' ' || la.name, hb.payable_account_id, pa.code || ' ' || pa.name
			FROM handling_branches hb JOIN accounts la ON la.id = hb.labour_account_id JOIN accounts pa ON pa.id = hb.payable_account_id
			WHERE hb.branch_id = $1`, branch).Scan(&st.LabourAccountID, &st.LabourAccount, &st.PayableAccountID, &st.PayableAccount)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			out["settings"] = nil
		case err != nil:
			return err
		default:
			out["settings"] = st
		}
		accounts := func(cond string) ([]account, error) {
			rows, err := tx.Query(q.ctx, `SELECT id, code || ' ' || name FROM accounts WHERE company_id = $1 AND is_active AND `+cond+` ORDER BY code`, q.company)
			if err != nil {
				return nil, err
			}
			return pgx.CollectRows(rows, func(r pgx.CollectableRow) (account, error) {
				var x account
				return x, r.Scan(&x.ID, &x.Name)
			})
		}
		// The chart of accounts is made the first time it is needed; the wage account pickers need it.
		if err := ledger.EnsureChart(q.ctx, tx, q.company); err != nil {
			return err
		}
		exp, err := accounts(`group_code IN ('direct_expenses', 'indirect_expenses')`)
		if err != nil {
			return err
		}
		liab, err := accounts(`group_code IN ('payables', 'current_liabilities')`)
		if err != nil {
			return err
		}
		out["services"], out["sites"], out["gangs"], out["contracts"], out["expenseAccounts"], out["liabilityAccounts"] = services, sites, gangs, contracts, exp, liab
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
		f["kind"] = "Choose what it is billed on: direct unloading, indirect unloading, transport or other."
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
		BranchID, Code, Name, Kind string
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
		f["name"] = "Give the site a name of up to 80 characters."
	}
	switch in.Kind {
	case "rake_point", "warehouse", "godown":
	default:
		f["kind"] = "Choose rake point, warehouse or godown."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_sites (id, company_id, branch_id, code, name, kind, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			id, q.company, branch, code, name, in.Kind, q.p.UserID); err != nil {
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
		BranchID, Code, Name, Leader, GangTypeID string
		Headcount                                int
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
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_gangs (id, company_id, branch_id, code, name, gang_type_id, leader, headcount, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, q.company, branch, code, name, gtype, leader, in.Headcount, q.p.UserID); err != nil {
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
		BranchID, CustomerID, Code, Name, ValidFrom, ValidTo string
		FreeHours                                            *int
		Rates                                                []rateIn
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
	if in.FreeHours != nil {
		free = *in.FreeHours
	}
	if free < 0 || free > 240 {
		f["freeHours"] = "Give free hours from 0 to 240."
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
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM customers WHERE id = $1 AND company_id = $2`, cust, q.company).Scan(&active); err != nil || !active {
			return fieldErrors{"customerId": "Choose an active client of this company."}
		}
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_contracts (id, company_id, branch_id, customer_id, code, name, valid_from, valid_to, free_hours, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, id, q.company, branch, cust, code, name, from, to, free, q.p.UserID); err != nil {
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
		case "MT", "BAG", "MTKM", "TRIP":
		default:
			f["rates"] = "Say what each rate is for: a tonne (MT), a bag, a tonne-km (MTKM) or a trip."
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
		if (kind == "direct" || kind == "indirect") && x.basis != "MT" && x.basis != "BAG" {
			return fieldErrors{"rates": "Unloading is billed a tonne (MT) or a bag."}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_contract_rates (contract_id, service_id, company_id, basis, client_rate) VALUES ($1, $2, $3, $4, $5::numeric)
			ON CONFLICT (contract_id, service_id) DO UPDATE SET basis = EXCLUDED.basis, client_rate = EXCLUDED.client_rate`,
			contract, x.service, q.company, x.basis, x.clientText); err != nil {
			return err
		}
	}
	// Direct and Indirect unloading and transport are billed on the rake's own quantities, so the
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
	var in struct{ LabourAccountID, PayableAccountID string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	if !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, errNoAccess)
		return
	}
	la, err := uuid.Parse(in.LabourAccountID)
	if err != nil {
		f["labourAccountId"] = "Choose the expense account gang wages are booked to."
	}
	pa, err := uuid.Parse(in.PayableAccountID)
	if err != nil {
		f["payableAccountId"] = "Choose the account the gangs are owed in until paid."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		check := func(id uuid.UUID, groups []string, field, msg string) error {
			var g string
			var active bool
			if err := tx.QueryRow(q.ctx, `SELECT group_code, is_active FROM accounts WHERE id = $1 AND company_id = $2`, id, q.company).Scan(&g, &active); err != nil || !active || (g != groups[0] && g != groups[1]) {
				return fieldErrors{field: msg}
			}
			return nil
		}
		if err := check(la, []string{"direct_expenses", "indirect_expenses"}, "labourAccountId", "Choose an active expense account."); err != nil {
			return err
		}
		if err := check(pa, []string{"payables", "current_liabilities"}, "payableAccountId", "Choose an active liability account."); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_branches (branch_id, company_id, labour_account_id, payable_account_id, updated_by) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (branch_id) DO UPDATE SET labour_account_id = EXCLUDED.labour_account_id, payable_account_id = EXCLUDED.payable_account_id,
			updated_by = EXCLUDED.updated_by, updated_at = now()`, branch, q.company, la, pa, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "branch_set", "branch", branch.String(), map[string]any{"labourAccount": la, "payableAccount": pa})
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

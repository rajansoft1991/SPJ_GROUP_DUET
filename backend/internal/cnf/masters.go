package cnf

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// Masters: principals (each billed through a Common customer), godowns of a branch, the principals'
// products and parties, and our fee agreements.

type codeName struct{ Code, Name string }

func (c codeName) check(f fieldErrors, what string) (string, string) {
	code := strings.ToUpper(strings.TrimSpace(c.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _."
	}
	name := strings.TrimSpace(c.Name)
	if !textLen(name, 1, 80) {
		f["name"] = "Give the " + what + " a name of up to 80 characters."
	}
	return code, name
}

func (h *Handler) created(w http.ResponseWriter, r *http.Request, f fieldErrors, res string, fn func(*req, pgx.Tx) (uuid.UUID, error)) {
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var id uuid.UUID
	err := h.tx(q, res, authz.Create, func(tx pgx.Tx) error {
		var err error
		id, err = fn(q, tx)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) createPrincipal(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Name, CustomerID string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	code, name := codeName{in.Code, in.Name}.check(f, "principal")
	cust := parseID(in.CustomerID, f, "customerId", "Choose the principal's party ledger (a customer), which our fee bills go to.")
	h.created(w, r, f, ResSetup, func(q *req, tx pgx.Tx) (uuid.UUID, error) {
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM customers WHERE id = $1 AND company_id = $2`, cust, q.company).Scan(&active); err != nil || !active {
			return uuid.Nil, fieldErrors{"customerId": "Choose an active customer of this company."}
		}
		var id uuid.UUID
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_principals (company_id, code, name, customer_id, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			q.company, code, name, cust, q.p.UserID).Scan(&id); err != nil {
			return id, err
		}
		q.audit(tx, "principal_created", "cnf_principal", id.String(), map[string]any{"code": code})
		return id, nil
	})
}

func (h *Handler) createGodown(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, Code, Name, CapacityMT string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	code, name := codeName{in.Code, in.Name}.check(f, "godown")
	branch := parseID(in.BranchID, f, "branchId", "Choose the branch.")
	if _, bad := f["branchId"]; !bad && !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up the warehouse."
	}
	var capacity *string
	if strings.TrimSpace(in.CapacityMT) != "" {
		c := q3(parseQty(in.CapacityMT, f, "capacityMt"))
		capacity = &c
	}
	h.created(w, r, f, ResSetup, func(q *req, tx pgx.Tx) (uuid.UUID, error) {
		var id uuid.UUID
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_godowns (company_id, branch_id, code, name, capacity_mt, created_by) VALUES ($1, $2, $3, $4, $5::numeric, $6) RETURNING id`,
			q.company, branch, code, name, capacity, q.p.UserID).Scan(&id); err != nil {
			return id, err
		}
		q.audit(tx, "godown_created", "cnf_godown", id.String(), map[string]any{"code": code})
		return id, nil
	})
}

func (h *Handler) createProduct(w http.ResponseWriter, r *http.Request) {
	var in struct{ PrincipalID, Code, Name, BagKg string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	code, name := codeName{in.Code, in.Name}.check(f, "product")
	principal := parseID(in.PrincipalID, f, "principalId", "Choose the principal.")
	var bag *string
	if strings.TrimSpace(in.BagKg) != "" {
		b := q3(parseQty(in.BagKg, f, "bagKg"))
		if _, bad := f["bagKg"]; bad {
			f["bagKg"] = "Give the bag weight in kg, for example 50."
		}
		bag = &b
	}
	h.created(w, r, f, ResSetup, func(q *req, tx pgx.Tx) (uuid.UUID, error) {
		if err := activePrincipal(q, tx, principal); err != nil {
			return uuid.Nil, err
		}
		var id uuid.UUID
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_products (company_id, principal_id, code, name, bag_kg, created_by) VALUES ($1, $2, $3, $4, $5::numeric, $6) RETURNING id`,
			q.company, principal, code, name, bag, q.p.UserID).Scan(&id); err != nil {
			return id, err
		}
		q.audit(tx, "product_created", "cnf_product", id.String(), map[string]any{"code": code})
		return id, nil
	})
}

func (h *Handler) createParty(w http.ResponseWriter, r *http.Request) {
	var in struct{ PrincipalID, Code, Name, GSTIN, Place, PartyType, Address, Email, Mobile, State, District, Block, FOArea string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	code, name := codeName{in.Code, in.Name}.check(f, "party")
	if in.PartyType == "" {
		in.PartyType = "registered_firm"
	}
	if in.PartyType != "registered_firm" && in.PartyType != "warehouse_party" && in.PartyType != "distribution_party" {
		f["partyType"] = "Choose Registered Firm, Warehouse Party or Distribution Party."
	}
	if in.Address != "" && !textLen(in.Address, 1, 200) {
		f["address"] = "Up to 200 characters."
	}
	if in.Email != "" && !emailPattern.MatchString(strings.TrimSpace(in.Email)) {
		f["email"] = "Give an email address like name@example.com."
	}
	if in.Mobile != "" && !mobilePattern.MatchString(in.Mobile) {
		f["mobile"] = "Give a 10-digit mobile number starting 6 to 9."
	}
	for k, v := range map[string]string{"state": in.State, "district": in.District, "block": in.Block, "foArea": in.FOArea} {
		if v != "" && !textLen(v, 1, 60) {
			f[k] = "Up to 60 characters."
		}
	}
	principal := parseID(in.PrincipalID, f, "principalId", "Choose the principal whose party it is.")
	gstin := strings.ToUpper(strings.TrimSpace(in.GSTIN))
	if gstin != "" && !gstinPattern.MatchString(gstin) {
		f["gstin"] = "A GSTIN has 15 characters: 2 digits, the PAN, then 3 more."
	}
	if in.Place != "" && !textLen(in.Place, 1, 80) {
		f["place"] = "Up to 80 characters."
	}
	h.created(w, r, f, ResSetup, func(q *req, tx pgx.Tx) (uuid.UUID, error) {
		if err := activePrincipal(q, tx, principal); err != nil {
			return uuid.Nil, err
		}
		var id uuid.UUID
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_parties (company_id, principal_id, code, name, gstin, place, created_by, party_type, address, email, mobile, state, district, block, fo_area)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) RETURNING id`,
			q.company, principal, code, name, optText(gstin), optText(in.Place), q.p.UserID, in.PartyType, optText(in.Address), optText(strings.ToLower(in.Email)), optText(in.Mobile),
			optText(in.State), optText(in.District), optText(in.Block), optText(in.FOArea)).Scan(&id); err != nil {
			return id, err
		}
		q.audit(tx, "party_created", "cnf_party", id.String(), map[string]any{"code": code})
		return id, nil
	})
}

func activePrincipal(q *req, tx pgx.Tx, id uuid.UUID) error {
	var active bool
	if err := tx.QueryRow(q.ctx, `SELECT is_active FROM cnf_principals WHERE id = $1`, id).Scan(&active); err != nil || !active {
		return fieldErrors{"principalId": "Choose an active principal."}
	}
	return nil
}

// createAgreement sets our handling fee from a principal at a branch from a date; a later agreement
// takes over from its date, and work before it keeps the fee in force then.
func (h *Handler) createAgreement(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, PrincipalID, ValidFrom, ReceiptRate, DispatchRate, ItemID string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch := parseID(in.BranchID, f, "branchId", "Choose the branch.")
	if _, bad := f["branchId"]; !bad && !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up the warehouse."
	}
	principal := parseID(in.PrincipalID, f, "principalId", "Choose the principal.")
	item := parseID(in.ItemID, f, "itemId", "Choose the service item the fee is billed as (its SAC and GST).")
	from, err := time.Parse("2006-01-02", strings.TrimSpace(in.ValidFrom))
	if err != nil {
		f["validFrom"] = "Give the first day of the fee."
	}
	rr := parseMoney(in.ReceiptRate, f, "receiptRate")
	dr := parseMoney(in.DispatchRate, f, "dispatchRate")
	if len(f) == 0 && rr+dr == 0 {
		f["receiptRate"] = "Give a receipt or dispatch fee a tonne."
	}
	h.created(w, r, f, ResSetup, func(q *req, tx pgx.Tx) (uuid.UUID, error) {
		if err := activePrincipal(q, tx, principal); err != nil {
			return uuid.Nil, err
		}
		var kind string
		var active bool
		var hsn *string
		if err := tx.QueryRow(q.ctx, `SELECT kind, is_active, hsn_code FROM items WHERE id = $1 AND company_id = $2`, item, q.company).Scan(&kind, &active, &hsn); err != nil || kind != "service" || !active {
			return uuid.Nil, fieldErrors{"itemId": "Choose an active service item."}
		}
		if hsn == nil || *hsn == "" {
			return uuid.Nil, fieldErrors{"itemId": "Give this service item its SAC code first."}
		}
		var billedTo *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT max(period_to) FROM cnf_bills WHERE branch_id = $1 AND principal_id = $2`, branch, principal).Scan(&billedTo); err != nil {
			return uuid.Nil, err
		}
		if billedTo != nil && !from.After(*billedTo) {
			return uuid.Nil, fieldErrors{"validFrom": "Fees are billed up to " + dmy(*billedTo) + "; a new fee starts after that."}
		}
		var id uuid.UUID
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_agreements (company_id, branch_id, principal_id, valid_from, receipt_rate, dispatch_rate, item_id, created_by)
			VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7, $8) RETURNING id`,
			q.company, branch, principal, from, money(rr), money(dr), item, q.p.UserID).Scan(&id); err != nil {
			return id, err
		}
		q.audit(tx, "agreement_created", "cnf_agreement", id.String(), map[string]any{"from": in.ValidFrom, "receipt": money(rr), "dispatch": money(dr)})
		return id, nil
	})
}

func (h *Handler) setActive(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ Active *bool }
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Active == nil {
		reply(w, r, fieldErrors{"active": "Say whether it is active."})
		return
	}
	kind := chi.URLParam(r, "kind")
	table := map[string]string{"principals": "cnf_principals", "godowns": "cnf_godowns", "products": "cnf_products", "parties": "cnf_parties",
		"transporters": "cnf_transporters", "trucks": "cnf_trucks"}[kind]
	if table == "" {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		if kind == "godowns" {
			var branch uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM cnf_godowns WHERE id = $1`, id).Scan(&branch); err != nil {
				return err
			}
			if !q.branchAllowed(ResSetup, authz.Edit, branch) {
				return errNoAccess
			}
			if !*in.Active {
				var holding int
				if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM (`+balanceSQL+`) s WHERE s.godown_id = $1 AND (s.book <> 0 OR s.physical <> 0)`, id).Scan(&holding); err != nil {
					return err
				}
				if holding > 0 {
					return problem(http.StatusConflict, "godown_holds_stock", "This godown still holds goods (book or physical); it stays active until they are out.")
				}
			}
		}
		var tag pgconn.CommandTag
		tag, err := tx.Exec(q.ctx, `UPDATE `+table+` SET is_active = $2 WHERE id = $1 AND company_id = $3`, id, *in.Active, q.company)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		q.audit(tx, "master_active_set", table[:len(table)-1], id.String(), map[string]any{"active": *in.Active})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setup lists the masters for the masters page.
func (h *Handler) setup(w http.ResponseWriter, r *http.Request) {
	h.masterLists(w, r, []string{ResSetup}, true)
}

// choices lists the masters the voucher screens choose from, for anyone who may view any warehouse page.
func (h *Handler) choices(w http.ResponseWriter, r *http.Request) {
	h.masterLists(w, r, []string{ResSetup, ResOrder, ResStock, ResBill}, false)
}

func (h *Handler) masterLists(w http.ResponseWriter, r *http.Request, resources []string, full bool) {
	q := begin(r)
	out := map[string]any{}
	err := h.txAny(q, resources, authz.View, func(tx pgx.Tx) error {
		lists := []struct{ key, sql string }{
			{"branches", `SELECT b.id, b.code, b.name FROM branches b JOIN plugin_branches p ON p.branch_id = b.id AND p.code = 'cnf' AND p.enabled WHERE b.company_id = $1 ORDER BY b.code`},
			{"principals", `SELECT p.id, p.code, p.name, p.customer_id AS "customerId", c.name AS "customerName", p.is_active AS active FROM cnf_principals p JOIN customers c ON c.id = p.customer_id WHERE p.company_id = $1 ORDER BY p.code`},
			{"godowns", `SELECT g.id, g.branch_id AS "branchId", g.code, g.name, g.capacity_mt::text AS "capacityMt", g.is_active AS active,
				g.cash_account_id AS "cashAccountId", ca.name AS "cashAccount", g.credit_account_id AS "creditAccountId", cr.name AS "creditAccount"
				FROM cnf_godowns g LEFT JOIN accounts ca ON ca.id = g.cash_account_id LEFT JOIN accounts cr ON cr.id = g.credit_account_id WHERE g.company_id = $1 ORDER BY g.code`},
			{"products", `SELECT id, principal_id AS "principalId", code, name, bag_kg::text AS "bagKg", is_active AS active FROM cnf_products WHERE company_id = $1 ORDER BY code`},
			{"parties", `SELECT id, principal_id AS "principalId", code, name, gstin, place, is_active AS active, party_type AS "partyType", address, email, mobile,
				state, district, block, fo_area AS "foArea" FROM cnf_parties WHERE company_id = $1 ORDER BY code`},
			{"transporters", `SELECT id, branch_id AS "branchId", code, name, mobile, is_active AS active FROM cnf_transporters WHERE company_id = $1 ORDER BY code`},
			{"trucks", `SELECT t.id, t.branch_id AS "branchId", t.transporter_id AS "transporterId", t.truck_no AS "truckNo", t.is_active AS active FROM cnf_trucks t WHERE t.company_id = $1 ORDER BY t.truck_no`},
			{"gpRates", `SELECT r.id, r.godown_id AS "godownId", r.product_id AS "productId", to_char(r.valid_from, 'YYYY-MM-DD') AS "validFrom", r.rate::text AS rate
				FROM cnf_gp_rates r WHERE r.company_id = $1 ORDER BY r.valid_from DESC`},
			{"agreements", `SELECT a.id, a.branch_id AS "branchId", a.principal_id AS "principalId", to_char(a.valid_from, 'YYYY-MM-DD') AS "validFrom",
				a.receipt_rate::text AS "receiptRate", a.dispatch_rate::text AS "dispatchRate", a.item_id AS "itemId", i.name AS "itemName"
				FROM cnf_agreements a JOIN items i ON i.id = a.item_id WHERE a.company_id = $1 ORDER BY a.valid_from DESC`},
			{"customers", `SELECT id, code, name FROM customers WHERE company_id = $1 AND is_active ORDER BY name`},
			{"serviceItems", `SELECT id, code, name, hsn_code AS hsn FROM items WHERE company_id = $1 AND kind = 'service' AND is_active ORDER BY name`},
			{"staff", `SELECT DISTINCT u.id, u.full_name AS name, u.email FROM users u JOIN role_assignments ra ON ra.user_id = u.id
				WHERE (ra.company_id = $1 OR ra.branch_id IN (SELECT id FROM branches WHERE company_id = $1)) AND u.is_super_admin = false ORDER BY u.full_name`},
			{"godownStaff", `SELECT godown_id AS "godownId", user_id AS "userId" FROM cnf_godown_staff WHERE company_id = $1`},
			{"accounts", `SELECT id, code, name, group_code AS "group" FROM accounts WHERE company_id = $1 AND is_active AND group_code IN ('cash_bank', 'receivables') ORDER BY name`},
		}
		if !full { // agreements, customers, service items, staff and ledgers are for the masters page only
			lists = lists[:8]
			lists[1].sql = `SELECT id, code, name, is_active AS active FROM cnf_principals WHERE company_id = $1 ORDER BY code`
		}
		for _, l := range lists {
			rows, err := tx.Query(q.ctx, l.sql, q.company)
			if err != nil {
				return err
			}
			v, err := collectMaps(rows)
			if err != nil {
				return err
			}
			if v == nil {
				v = []map[string]any{}
			}
			if !full && l.key == "godowns" { // only the godowns the user works
				vis, err := visible(q, tx)
				if err != nil {
					return err
				}
				keep := []map[string]any{}
				for _, g := range v {
					if id, err := uuid.Parse(fmtVal(g["id"])); err == nil && vis[id] {
						keep = append(keep, g)
					}
				}
				v = keep
			}
			out[l.key] = v
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

package cnf

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/attach"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/tax"
)

// The Warehouse Sale Order (Rajan's acceptance list, 29 Dec): a header received for a warehouse
// (godown), product lines, and its children. A gate pass is issued on one line, with the principal's GP
// number, transport details and an optional issue charge that is only recorded (the fee posts on the
// handling fee bill as before). A lifting certificate takes the book stock out and a packing slip the
// physical stock, as before. A delivery challan is the dispatch paper of a gate pass with its three
// parties; it moves no stock and stays within what was both lifted and packed on the gate pass.

var (
	mobilePattern = regexp.MustCompile(`^[6-9][0-9]{9}$`)
	truckPattern  = regexp.MustCompile(`^[A-Z]{2}[0-9]{1,2}[A-Z]{0,3}[0-9]{1,4}$`)
	emailPattern  = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

var orderTypes = map[string]string{"manual_release": "Manual Release Order No.", "delivery_order": "Delivery Order No.", "stock_transfer": "Stock Transfer Order No."}

func (h *Handler) saleOrderRoutes(r chi.Router) {
	r.With(authz.Require(ResSetup, authz.Create)).Post("/transporters", h.createTransporter)
	r.With(authz.Require(ResSetup, authz.Create)).Post("/trucks", h.createTruck)
	r.With(authz.Require(ResSetup, authz.Create)).Post("/gp-rates", h.createRate)
	r.With(authz.Require(ResSetup, authz.Edit)).Put("/godowns/{id}/issue-ledgers", h.setIssueLedgers)
	r.With(authz.Require(ResOrder, authz.View)).Get("/sale-orders", h.listSaleOrders)
	r.With(authz.Require(ResOrder, authz.Create)).Get("/sale-orders/next-no", h.nextReceiptNo)
	r.With(authz.Require(ResOrder, authz.Create)).Post("/sale-orders", h.saveSaleOrder)
	r.With(authz.Require(ResOrder, authz.View)).Get("/sale-orders/{id}", h.getSaleOrder)
	r.With(authz.Require(ResOrder, authz.Edit)).Put("/sale-orders/{id}", h.saveSaleOrder)
	r.With(authz.Require(ResOrder, authz.Edit)).Put("/sale-orders/{id}/attachment", h.uploadOrderCopy)
	r.With(authz.Require(ResOrder, authz.View)).Get("/sale-orders/{id}/attachment", h.downloadOrderCopy)
	r.With(authz.Require(ResOrder, authz.Edit)).Put("/sale-orders/{id}/recon", h.saveRecon)
	r.With(authz.Require(ResOrder, authz.Create)).Post("/sale-orders/{id}/lines", h.saveLine)
	r.With(authz.Require(ResOrder, authz.Edit)).Put("/sale-orders/{id}/lines/{lineID}", h.saveLine)
	r.With(authz.Require(ResOrder, authz.Edit)).Delete("/sale-orders/{id}/lines/{lineID}", h.deleteLine)
	r.With(authz.Require(ResOrder, authz.Create)).Post("/sale-orders/{id}/gate-passes", h.saveGatePass)
	r.With(authz.Require(ResOrder, authz.Edit)).Put("/sale-orders/{id}/gate-passes/{gpID}", h.saveGatePass)
	r.With(authz.Require(ResStock, authz.Edit)).Put("/liftings/{id}", h.updateLifting)
	r.With(authz.Require(ResStock, authz.Create)).Post("/gate-passes/{id}/challans", h.saveChallan)
	r.With(authz.Require(ResStock, authz.Edit)).Put("/challans/{id}", h.saveChallan)
	r.With(authz.Require(ResStock, authz.Approve)).Post("/challans/{id}/cancel", h.cancelChallan)
}

// ---------- Repeated requests ----------

// replay: a create sent again with the same Idempotency-Key gives the first answer and saves nothing
// more (a double press, or a retry after a lost answer).
func replay(q *req, tx pgx.Tx, r *http.Request, out any) (*uuid.UUID, bool, error) {
	v := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if v == "" {
		return nil, false, nil
	}
	k, err := uuid.Parse(v)
	if err != nil || k == uuid.Nil {
		return nil, false, fieldErrors{"key": "The request identity is not valid. Nothing was saved."}
	}
	again, err := idem.HoldReq(q.ctx, tx, q.company, &k, r, httpx.Raw(r))
	if err != nil || !again {
		return &k, false, err
	}
	saved, err := idem.Load(q.ctx, tx, q.company, k)
	if err != nil || saved == "" {
		return &k, true, err
	}
	return &k, true, json.Unmarshal([]byte(saved), out)
}

func keep(q *req, tx pgx.Tx, key *uuid.UUID, out any) error {
	if key == nil {
		return nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return idem.Save(q.ctx, tx, q.company, *key, string(b))
}

// ---------- Units ----------

// unitQty turns a quantity in the product's unit into tonnes and bags: whole bags for a product with a
// bag weight (exact to the kilogram's thousandth, as the master stores it), tonnes otherwise.
func unitQty(s string, bagKg *string, f fieldErrors, field string) (mt int64, bags *int) {
	s = strings.TrimSpace(s)
	if bagKg == nil {
		v, err := tax.ParseFixed(s, tax.ScaleQty)
		if err != nil || v <= 0 {
			f[field] = "Give a quantity in MT above 0 with up to 3 decimals."
		}
		return v, nil
	}
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || n.Sign() <= 0 || !n.IsInt64() || n.Int64() > 10_000_000 {
		f[field] = "Give the bags as a whole number above 0."
		return 0, nil
	}
	kg, err := tax.ParseFixed(*bagKg, tax.ScaleQty) // thousandths of a kg
	if err != nil {
		f[field] = "This product's bag weight is not readable."
		return 0, nil
	}
	grams := n.Int64() * kg // thousandths of a kg = grams
	if grams%1000 != 0 {    // tonnes keep 3 decimals: whole kilograms only
		f[field] = "These bags do not make an exact quantity in MT (3 decimals); check the bag weight."
		return 0, nil
	}
	b := int(n.Int64())
	return grams / 1000, &b
}

func productBag(q *req, tx pgx.Tx, product uuid.UUID) (*string, string, error) {
	var bag *string
	var name string
	err := tx.QueryRow(q.ctx, `SELECT bag_kg::text, name FROM cnf_products WHERE id = $1`, product).Scan(&bag, &name)
	return bag, name, err
}

// ---------- Transport details ----------

type transportIn struct {
	Source            string `json:"source"`
	TransporterID     string `json:"transporterId"`
	TransporterName   string `json:"transporterName"`
	TransporterMobile string `json:"transporterMobile"`
	TruckMode         string `json:"truckMode"`
	TruckID           string `json:"truckId"`
	TruckNo           string `json:"truckNo"`
	DriverName        string `json:"driverName"`
	DriverMobile      string `json:"driverMobile"`
	ReceivedBy        string `json:"receivedBy"`
	ReceiverMobile    string `json:"receiverMobile"`
}

// transport checks the details and returns what is kept: only the active truck input, the master's own
// names for a master choice. needTruck: a gate pass lets a truck in, so it needs one.
func transport(q *req, tx pgx.Tx, in *transportIn, branch uuid.UUID, needTruck bool, prefix string) (map[string]any, error) {
	if in == nil {
		if needTruck {
			return nil, fieldErrors{prefix + "truckNo": "Give the truck in the transport details."}
		}
		return nil, nil
	}
	f := fieldErrors{}
	out := map[string]any{"source": in.Source}
	switch in.Source {
	case "warehouse":
		id, err := uuid.Parse(in.TransporterID)
		var name string
		var mobile *string
		var b uuid.UUID
		var active bool
		if err == nil {
			err = tx.QueryRow(q.ctx, `SELECT name, mobile, branch_id, is_active FROM cnf_transporters WHERE id = $1`, id).Scan(&name, &mobile, &b, &active)
		}
		if err != nil || b != branch || !active {
			f[prefix+"transporterId"] = "Choose an active transporter of this warehouse."
			break
		}
		out["transporterId"], out["transporterName"] = id.String(), name
		if in.TransporterMobile != "" {
			out["transporterMobile"] = in.TransporterMobile
		} else if mobile != nil {
			out["transporterMobile"] = *mobile
		}
	case "self_party":
		if !textLen(in.TransporterName, 2, 80) {
			f[prefix+"transporterName"] = "Give the party's transporter name."
		}
		out["transporterName"] = strings.TrimSpace(in.TransporterName)
		if in.TransporterMobile != "" {
			out["transporterMobile"] = in.TransporterMobile
		}
	default:
		f[prefix+"source"] = "Choose Warehouse Transport or Self Party Transport."
	}
	if v, ok := out["transporterMobile"].(string); ok && !mobilePattern.MatchString(v) {
		f[prefix+"transporterMobile"] = "Give a 10-digit mobile number starting 6 to 9."
	}
	switch {
	case in.TruckMode == "master" && in.Source == "warehouse":
		id, err := uuid.Parse(in.TruckID)
		var no string
		var tr uuid.UUID
		var active bool
		if err == nil {
			err = tx.QueryRow(q.ctx, `SELECT truck_no, transporter_id, is_active FROM cnf_trucks WHERE id = $1`, id).Scan(&no, &tr, &active)
		}
		if err != nil || !active || fmtVal(out["transporterId"]) != tr.String() {
			f[prefix+"truckId"] = "Choose an active truck of this transporter."
		} else {
			out["truckMode"], out["truckId"], out["truckNo"] = "master", id.String(), no
		}
	case in.TruckMode == "master":
		f[prefix+"truckId"] = "A truck from the master goes with Warehouse Transport; enter the party's truck number."
	default:
		no := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(in.TruckNo), " ", ""))
		if no == "" {
			if needTruck {
				f[prefix+"truckNo"] = "Give the truck number."
			}
		} else if !truckPattern.MatchString(no) {
			f[prefix+"truckNo"] = "Give a truck number like JH01AB1234."
		} else {
			out["truckMode"], out["truckNo"] = "manual", no
		}
	}
	for _, x := range []struct{ key, val string }{{"driverMobile", in.DriverMobile}, {"receiverMobile", in.ReceiverMobile}} {
		if x.val != "" {
			if !mobilePattern.MatchString(x.val) {
				f[prefix+x.key] = "Give a 10-digit mobile number starting 6 to 9."
			}
			out[x.key] = x.val
		}
	}
	for _, x := range []struct{ key, val string }{{"driverName", in.DriverName}, {"receivedBy", in.ReceivedBy}} {
		if strings.TrimSpace(x.val) != "" {
			if !textLen(x.val, 2, 80) {
				f[prefix+x.key] = "2 to 80 characters."
			}
			out[x.key] = strings.TrimSpace(x.val)
		}
	}
	if len(f) > 0 {
		return nil, f
	}
	return out, nil
}

func jsonOrNil(m map[string]any) any {
	if m == nil {
		return nil
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// ---------- Masters: transporters, trucks, issue rates, issue ledgers ----------

func (h *Handler) createTransporter(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, Code, Name, Mobile string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	code, name := codeName{in.Code, in.Name}.check(f, "transporter")
	branch := parseID(in.BranchID, f, "branchId", "Choose the branch.")
	if _, bad := f["branchId"]; !bad && !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up the warehouse."
	}
	if in.Mobile != "" && !mobilePattern.MatchString(in.Mobile) {
		f["mobile"] = "Give a 10-digit mobile number starting 6 to 9."
	}
	h.created(w, r, f, ResSetup, func(q *req, tx pgx.Tx) (uuid.UUID, error) {
		var id uuid.UUID
		err := tx.QueryRow(q.ctx, `INSERT INTO cnf_transporters (company_id, branch_id, code, name, mobile, created_by) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			q.company, branch, code, name, optText(in.Mobile), q.p.UserID).Scan(&id)
		if err == nil {
			q.audit(tx, "transporter_created", "cnf_transporter", id.String(), map[string]any{"code": code})
		}
		return id, err
	})
}

func (h *Handler) createTruck(w http.ResponseWriter, r *http.Request) {
	var in struct{ TransporterID, TruckNo string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	tr := parseID(in.TransporterID, f, "transporterId", "Choose the transporter.")
	no := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(in.TruckNo), " ", ""))
	if !truckPattern.MatchString(no) {
		f["truckNo"] = "Give a truck number like JH01AB1234."
	}
	h.created(w, r, f, ResSetup, func(q *req, tx pgx.Tx) (uuid.UUID, error) {
		var branch uuid.UUID
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, is_active FROM cnf_transporters WHERE id = $1`, tr).Scan(&branch, &active); err != nil || !active || !q.branchAllowed(ResSetup, authz.Create, branch) {
			return uuid.Nil, fieldErrors{"transporterId": "Choose an active transporter of a branch you may set up."}
		}
		var id uuid.UUID
		err := tx.QueryRow(q.ctx, `INSERT INTO cnf_trucks (company_id, branch_id, transporter_id, truck_no, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			q.company, branch, tr, no, q.p.UserID).Scan(&id)
		if err == nil {
			q.audit(tx, "truck_created", "cnf_truck", id.String(), map[string]any{"truckNo": no})
		}
		return id, err
	})
}

func (h *Handler) createRate(w http.ResponseWriter, r *http.Request) {
	var in struct{ GodownID, ProductID, ValidFrom, Rate string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	godown := parseID(in.GodownID, f, "godownId", "Choose the godown.")
	product := parseID(in.ProductID, f, "productId", "Choose the product.")
	from, err := time.Parse("2006-01-02", strings.TrimSpace(in.ValidFrom))
	if err != nil {
		f["validFrom"] = "Give the first day of the rate."
	}
	rate := parseMoney(in.Rate, f, "rate")
	h.created(w, r, f, ResSetup, func(q *req, tx pgx.Tx) (uuid.UUID, error) {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM cnf_godowns WHERE id = $1 AND is_active`, godown).Scan(&branch); err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
			return uuid.Nil, fieldErrors{"godownId": "Choose an active godown of a branch you may set up."}
		}
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM cnf_products WHERE id = $1`, product).Scan(&active); err != nil || !active {
			return uuid.Nil, fieldErrors{"productId": "Choose an active product."}
		}
		var id uuid.UUID
		err := tx.QueryRow(q.ctx, `INSERT INTO cnf_gp_rates (company_id, branch_id, godown_id, product_id, valid_from, rate, created_by) VALUES ($1, $2, $3, $4, $5, $6::numeric, $7) RETURNING id`,
			q.company, branch, godown, product, from, money(rate), q.p.UserID).Scan(&id)
		if err == nil {
			q.audit(tx, "gp_rate_created", "cnf_gp_rate", id.String(), map[string]any{"from": in.ValidFrom, "rate": money(rate)})
		}
		return id, err
	})
}

func (h *Handler) setIssueLedgers(w http.ResponseWriter, r *http.Request) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ CashAccountID, CreditAccountID string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM cnf_godowns WHERE id = $1`, id).Scan(&branch); err != nil {
			return err
		}
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return errNoAccess
		}
		ids := [2]*uuid.UUID{}
		for i, x := range []struct{ field, v, group string }{{"cashAccountId", in.CashAccountID, "cash_bank"}, {"creditAccountId", in.CreditAccountID, "receivables"}} {
			if strings.TrimSpace(x.v) == "" {
				continue
			}
			a, err := uuid.Parse(x.v)
			var group string
			var active bool
			if err == nil {
				err = tx.QueryRow(q.ctx, `SELECT group_code, is_active FROM accounts WHERE id = $1 AND company_id = $2`, a, q.company).Scan(&group, &active)
			}
			if err != nil || !active || group != x.group {
				label := "a cash or bank"
				if x.group == "receivables" {
					label = "a receivables"
				}
				return fieldErrors{x.field: "Choose " + label + " ledger of this company."}
			}
			ids[i] = &a
		}
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_godowns SET cash_account_id = $2, credit_account_id = $3 WHERE id = $1`, id, ids[0], ids[1]); err != nil {
			return err
		}
		q.audit(tx, "issue_ledgers_set", "cnf_godown", id.String(), map[string]any{"cash": in.CashAccountID, "credit": in.CreditAccountID})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Sale order header ----------

type orderIn struct {
	BranchID, PrincipalID, GodownID, ReceivedDate, OrderType string
	ReconApplicable                                          *bool
	OrderNo, OrderDate, InvoiceNo, InvoiceDate, PartyID      string
	UpdatedAt                                                string
}

// nextReceiptNo previews the next Order Received No. at a branch (the number is given on save).
func (h *Handler) nextReceiptNo(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	godown, err := uuid.Parse(r.URL.Query().Get("godown"))
	if err != nil {
		reply(w, r, fieldErrors{"godownId": "Choose the warehouse."})
		return
	}
	day := today()
	if d, err := time.Parse("2006-01-02", r.URL.Query().Get("date")); err == nil {
		day = d
	}
	var no string
	err = h.tx(q, ResOrder, authz.Create, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM cnf_godowns WHERE id = $1`, godown).Scan(&branch); err != nil {
			return fieldErrors{"godownId": "Choose the warehouse."}
		}
		if err := mayWork(q, tx, godown); err != nil {
			return fieldErrors{"godownId": "Choose a warehouse you are assigned to."}
		}
		var err error
		no, err = peekNo(q, tx, branch, "WO", "cnf_orders", "receipt_no", day)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"receiptNo": no})
}

// peekNo is nextNo without the lock: a preview that saving may move on.
func peekNo(q *req, tx pgx.Tx, branch uuid.UUID, tag, table, column string, day time.Time) (string, error) {
	var code string
	var start int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, c.fiscal_year_start FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, branch).Scan(&code, &start); err != nil {
		return "", err
	}
	prefix := fmt.Sprintf("%s/%s/%s/", code, tag, tax.FiscalYear(day, start))
	// CNF-16: the preview reads the series the way issuing does (highest issued serial, not a count).
	n, err := highestIssued(q, tx, branch, table, column, prefix, "")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%d", prefix, n+1), nil
}

// sameStamp: the order was not saved again since the client read it (microseconds, as stored).
func sameStamp(t time.Time, s string) bool {
	c, err := time.Parse(time.RFC3339Nano, s)
	return err == nil && c.Truncate(time.Microsecond).Equal(t.Truncate(time.Microsecond))
}

func optDay(s string, f fieldErrors, field string) *time.Time {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	d := parseDay(s, f, field)
	return &d
}

// saveSaleOrder receives a sale order (POST) or updates its header (PUT). A header whose gate passes
// are issued keeps its principal, warehouse and consignee, and its received date stays on or before
// the first gate pass.
func (h *Handler) saveSaleOrder(w http.ResponseWriter, r *http.Request) {
	var in orderIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	var id uuid.UUID
	editing := r.Method == http.MethodPut
	if editing {
		var err error
		if id, err = urlID(r); err != nil {
			reply(w, r, pgx.ErrNoRows)
			return
		}
	}
	q := begin(r)
	f := fieldErrors{}
	act := authz.Create
	if editing {
		act = authz.Edit
	}
	branch := parseID(in.BranchID, f, "branchId", "Choose the branch.")
	if _, bad := f["branchId"]; !bad && !q.branchAllowed(ResOrder, act, branch) {
		f["branchId"] = "Choose a branch where you may enter sale orders."
	}
	principal := parseID(in.PrincipalID, f, "principalId", "Choose the principal whose order it is.")
	godown := parseID(in.GodownID, f, "godownId", "Select Warehouse.")
	received := parseDay(in.ReceivedDate, f, "receivedDate")
	if orderTypes[in.OrderType] == "" {
		f["orderType"] = "Select Type Of Order."
	}
	if in.ReconApplicable == nil {
		f["reconApplicable"] = "Select Yes or No."
	}
	if !textLen(in.OrderNo, 1, 40) {
		f["orderNo"] = "Give the principal's order number, up to 40 characters."
	}
	orderDay := parseDay(in.OrderDate, f, "orderDate")
	if _, bad := f["orderDate"]; !bad {
		if _, bad := f["receivedDate"]; !bad && orderDay.After(received) {
			f["orderDate"] = "The order date cannot be after the day it was received, " + dmy(received) + "."
		}
	}
	invDay := optDay(in.InvoiceDate, f, "invoiceDate")
	inv := optText(in.InvoiceNo)
	if inv != nil && !textLen(*inv, 1, 40) {
		f["invoiceNo"] = "Up to 40 characters."
	}
	if (inv == nil) != (invDay == nil) {
		if inv == nil {
			f["invoiceNo"] = "Give the invoice number with its date, or leave both empty."
		} else {
			f["invoiceDate"] = "Give the invoice date with its number, or leave both empty."
		}
	}
	party := parseID(in.PartyID, f, "partyId", "Select the consignee.")
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var out struct {
		ID        uuid.UUID `json:"id"`
		RefNo     string    `json:"refNo"`
		ReceiptNo string    `json:"receiptNo"`
	}
	err := h.tx(q, ResOrder, act, func(tx pgx.Tx) error {
		var key *uuid.UUID
		if !editing {
			k, again, err := replay(q, tx, r, &out)
			if err != nil || again {
				return err
			}
			key = k
		}
		if err := checkGodown(q, tx, godown, branch, "godownId"); err != nil {
			return err
		}
		if err := activePrincipal(q, tx, principal); err != nil {
			return err
		}
		var pp uuid.UUID
		var active bool
		var pname string
		var paddr *string
		if err := tx.QueryRow(q.ctx, `SELECT principal_id, is_active, name, address FROM cnf_parties WHERE id = $1`, party).Scan(&pp, &active, &pname, &paddr); err != nil || pp != principal {
			return fieldErrors{"partyId": "Select a party of this principal."}
		}
		if editing {
			var ob, op, oparty uuid.UUID
			var og *uuid.UUID
			var status string
			var upd *time.Time
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, principal_id, godown_id, party_id, status, updated_at FROM cnf_orders WHERE id = $1 FOR UPDATE`, id).
				Scan(&ob, &op, &og, &oparty, &status, &upd); err != nil {
				return err
			}
			if !q.branchAllowed(ResOrder, authz.Edit, ob) {
				return errNoAccess
			}
			if ob != branch {
				return fieldErrors{"branchId": "A sale order stays at the branch it was received at."}
			}
			if status != "open" {
				return problem(http.StatusConflict, "order_not_open", "This sale order is "+status+"; its header can no longer change.")
			}
			if in.UpdatedAt != "" && upd != nil && !sameStamp(*upd, in.UpdatedAt) {
				return problem(http.StatusConflict, "order_changed", "Someone saved this sale order after you opened it. Reload it and make your change again.")
			}
			// A party no longer active stays allowed when it is the one already saved.
			if !active && party != oparty {
				return fieldErrors{"partyId": "Select an active party; a closed party stays only on orders that already have it."}
			}
			var live int
			var first *time.Time
			if err := tx.QueryRow(q.ctx, `SELECT count(*), min(gp_date) FROM cnf_gate_passes WHERE order_id = $1 AND status <> 'cancelled'`, id).Scan(&live, &first); err != nil {
				return err
			}
			if live > 0 {
				switch {
				case principal != op:
					return fieldErrors{"principalId": fmt.Sprintf("%d gate pass(es) are issued on this order, so its principal stays.", live)}
				case og == nil || godown != *og:
					return fieldErrors{"godownId": fmt.Sprintf("%d gate pass(es) are issued on this order, so its warehouse stays.", live)}
				case party != oparty:
					return fieldErrors{"partyId": fmt.Sprintf("%d gate pass(es) are issued on this order, so its consignee stays.", live)}
				case first != nil && received.After(*first):
					return fieldErrors{"receivedDate": "The first gate pass is dated " + dmy(*first) + "; the received date stays on or before it."}
				}
			}
			if principal != op {
				var lines int
				if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM cnf_order_lines WHERE order_id = $1`, id).Scan(&lines); err != nil {
					return err
				}
				if lines > 0 {
					return fieldErrors{"principalId": "Remove the product lines first: they are this principal's products."}
				}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE cnf_orders SET principal_id = $2, godown_id = $3, received_date = $4, order_type = $5, recon_applicable = $6,
				order_no = $7, order_date = $8, invoice_no = $9, invoice_date = $10, party_id = $11, party_name = $12, party_address = $13,
				updated_by = $14, updated_at = now() WHERE id = $1`,
				id, principal, godown, received, in.OrderType, *in.ReconApplicable, strings.TrimSpace(in.OrderNo), orderDay, inv, invDay, party, pname, paddr, q.p.UserID); err != nil {
				return err
			}
			out.ID = id
			q.audit(tx, "sale_order_updated", "cnf_order", id.String(), map[string]any{"orderNo": in.OrderNo})
			return nil
		}
		if !active {
			return fieldErrors{"partyId": "Select an active party."}
		}
		no, err := nextNo(q, tx, branch, "WO", "cnf_orders", "receipt_no", received)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('cnf-ref:' || $1::text, 0))`, q.company); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) + 1 FROM cnf_orders WHERE company_id = $1`, q.company).Scan(&n); err != nil {
			return err
		}
		out.RefNo, out.ReceiptNo = fmt.Sprintf("SOR%08d", n), no
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_orders (company_id, branch_id, principal_id, order_no, order_date, party_id, quantity, ref_no, receipt_no, godown_id,
			received_date, order_type, recon_applicable, invoice_no, invoice_date, party_name, party_address, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, 0, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17) RETURNING id`,
			q.company, branch, principal, strings.TrimSpace(in.OrderNo), orderDay, party, out.RefNo, no, godown, received, in.OrderType, *in.ReconApplicable,
			inv, invDay, pname, paddr, q.p.UserID).Scan(&out.ID); err != nil {
			return err
		}
		q.audit(tx, "sale_order_received", "cnf_order", out.ID.String(), map[string]any{"refNo": out.RefNo, "receiptNo": no, "orderNo": in.OrderNo, "type": in.OrderType})
		return keep(q, tx, key, out)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	status := http.StatusCreated
	if editing {
		status = http.StatusOK
	}
	httpx.JSON(w, status, out)
}

// lockOrder reads an order for a change and checks the user may make it at its branch.
func lockOrder(q *req, tx pgx.Tx, id uuid.UUID, a authz.Action) (branch, principal uuid.UUID, godown *uuid.UUID, status string, err error) {
	err = tx.QueryRow(q.ctx, `SELECT branch_id, principal_id, godown_id, status FROM cnf_orders WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &principal, &godown, &status)
	if err == nil && !q.branchAllowed(ResOrder, a, branch) {
		err = errNoAccess
	}
	return
}

func (h *Handler) uploadOrderCopy(w http.ResponseWriter, r *http.Request) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, attach.MaxBytes+1))
	if err != nil {
		reply(w, r, fieldErrors{"file": "The file could not be read."})
		return
	}
	name := attach.SafeName(r.URL.Query().Get("filename"))
	kind, msg := attach.Kind(name, body)
	if msg == "" && kind != "application/pdf" {
		msg = "Attach the order copy as a PDF."
	}
	if msg != "" {
		reply(w, r, fieldErrors{"file": msg})
		return
	}
	q := begin(r)
	err = h.tx(q, ResOrder, authz.Edit, func(tx pgx.Tx) error {
		if _, _, _, status, err := lockOrder(q, tx, id, authz.Edit); err != nil {
			return err
		} else if status == "cancelled" {
			return problem(http.StatusConflict, "order_not_open", "This sale order is cancelled.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_orders SET attachment = $2, attachment_name = $3, attachment_size = $4, updated_by = $5, updated_at = now() WHERE id = $1`,
			id, body, name, len(body), q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "order_copy_attached", "cnf_order", id.String(), map[string]any{"file": name, "bytes": len(body)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) downloadOrderCopy(w http.ResponseWriter, r *http.Request) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var name *string
	var body []byte
	err = h.tx(q, ResOrder, authz.View, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, attachment_name, attachment FROM cnf_orders WHERE id = $1`, id).Scan(&branch, &name, &body); err != nil {
			return err
		}
		if !q.branchAllowed(ResOrder, authz.View, branch) {
			return errNoAccess
		}
		if body == nil {
			return pgx.ErrNoRows
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+*name+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// saveRecon saves the Reconciliation step's fields (type, recon, the principal's references) without
// touching the rest of the header or any voucher.
func (h *Handler) saveRecon(w http.ResponseWriter, r *http.Request) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in orderIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	if orderTypes[in.OrderType] == "" {
		f["orderType"] = "Select Type Of Order."
	}
	if in.ReconApplicable == nil {
		f["reconApplicable"] = "Select Yes or No."
	}
	if !textLen(in.OrderNo, 1, 40) {
		f["orderNo"] = "Give the principal's order number, up to 40 characters."
	}
	orderDay := parseDay(in.OrderDate, f, "orderDate")
	invDay := optDay(in.InvoiceDate, f, "invoiceDate")
	inv := optText(in.InvoiceNo)
	if (inv == nil) != (invDay == nil) {
		f["invoiceNo"] = "Give the invoice number and its date together, or leave both empty."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResOrder, authz.Edit, func(tx pgx.Tx) error {
		if _, _, _, _, err := lockOrder(q, tx, id, authz.Edit); err != nil {
			return err
		}
		var received time.Time
		var upd *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT received_date, updated_at FROM cnf_orders WHERE id = $1`, id).Scan(&received, &upd); err != nil {
			return err
		}
		if in.UpdatedAt != "" && upd != nil && !sameStamp(*upd, in.UpdatedAt) {
			return problem(http.StatusConflict, "order_changed", "Someone saved this sale order after you opened it. Reload it and reconcile again.")
		}
		if orderDay.After(received) {
			return fieldErrors{"orderDate": "The order date cannot be after the day it was received, " + dmy(received) + "."}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_orders SET order_type = $2, recon_applicable = $3, order_no = $4, order_date = $5, invoice_no = $6, invoice_date = $7,
			updated_by = $8, updated_at = now() WHERE id = $1`, id, in.OrderType, *in.ReconApplicable, strings.TrimSpace(in.OrderNo), orderDay, inv, invDay, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "sale_order_reconciled", "cnf_order", id.String(), map[string]any{"type": in.OrderType, "recon": *in.ReconApplicable})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Product lines ----------

// lineUsed is what a line's gate passes hold (as orderUsed, line by line), in tonnes and bags.
func lineUsed(q *req, tx pgx.Tx, line uuid.UUID, except *uuid.UUID) (mt, bags int64, err error) {
	err = tx.QueryRow(q.ctx, `SELECT
		COALESCE((sum(CASE WHEN gp.status = 'short' THEN (SELECT COALESCE(sum(quantity), 0) FROM cnf_liftings WHERE gate_pass_id = gp.id AND cancelled_at IS NULL) ELSE gp.quantity END) * 1000)::bigint, 0),
		COALESCE(sum(CASE WHEN gp.status = 'short' THEN (SELECT COALESCE(sum(bags), 0) FROM cnf_liftings WHERE gate_pass_id = gp.id AND cancelled_at IS NULL) ELSE COALESCE(gp.bags, 0) END), 0)::bigint
		FROM cnf_gate_passes gp WHERE gp.line_id = $1 AND gp.status <> 'cancelled' AND ($2::uuid IS NULL OR gp.id <> $2)`, line, except).Scan(&mt, &bags)
	return
}

// syncOrder keeps the order's total (and its one product, when it has one line) in step with its lines.
func syncOrder(q *req, tx pgx.Tx, order uuid.UUID) error {
	_, err := tx.Exec(q.ctx, `UPDATE cnf_orders o SET quantity = COALESCE((SELECT sum(quantity) FROM cnf_order_lines WHERE order_id = o.id), 0),
		bags = (SELECT CASE WHEN count(*) = count(bags) AND count(*) > 0 THEN sum(bags)::int END FROM cnf_order_lines WHERE order_id = o.id),
		product_id = (SELECT CASE WHEN count(DISTINCT product_id) = 1 THEN (array_agg(product_id))[1] END FROM cnf_order_lines WHERE order_id = o.id)
		WHERE o.id = $1`, order)
	if err != nil {
		return err
	}
	return settleOrder(q, tx, order)
}

func (h *Handler) saveLine(w http.ResponseWriter, r *http.Request) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var line uuid.UUID
	editing := r.Method == http.MethodPut
	if editing {
		if line, err = uuid.Parse(chi.URLParam(r, "lineID")); err != nil {
			reply(w, r, pgx.ErrNoRows)
			return
		}
	}
	var in struct{ ProductID, BatchDate, GodownID, Quantity string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	product := parseID(in.ProductID, f, "productId", "Select Product.")
	godown := parseID(in.GodownID, f, "godownId", "Select the warehouse the goods go from.")
	batch := optDay(in.BatchDate, f, "batchDate")
	if strings.TrimSpace(in.Quantity) == "" {
		f["quantity"] = "Enter Quantity."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	act := authz.Create
	if editing {
		act = authz.Edit
	}
	q := begin(r)
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	err = h.tx(q, ResOrder, act, func(tx pgx.Tx) error {
		branch, principal, _, status, err := lockOrder(q, tx, id, act)
		if err != nil {
			return err
		}
		var key *uuid.UUID
		if !editing {
			k, again, err := replay(q, tx, r, &out)
			if err != nil || again {
				return err
			}
			key = k
		}
		if status != "open" {
			return problem(http.StatusConflict, "order_not_open", "This sale order is "+status+"; its products can no longer change.")
		}
		if err := checkGodown(q, tx, godown, branch, "godownId"); err != nil {
			return err
		}
		if err := checkProduct(q, tx, product, principal); err != nil {
			return err
		}
		bag, _, err := productBag(q, tx, product)
		if err != nil {
			return err
		}
		lf := fieldErrors{}
		mt, bags := unitQty(in.Quantity, bag, lf, "quantity")
		if len(lf) > 0 {
			return lf
		}
		if editing {
			var oldProduct uuid.UUID
			var oldGodown *uuid.UUID
			var lo uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT order_id, product_id, godown_id FROM cnf_order_lines WHERE id = $1 FOR UPDATE`, line).Scan(&lo, &oldProduct, &oldGodown); err != nil || lo != id {
				return pgx.ErrNoRows
			}
			usedMT, usedBags, err := lineUsed(q, tx, line, nil)
			if err != nil {
				return err
			}
			if usedMT > 0 {
				if product != oldProduct {
					return fieldErrors{"productId": "Gate passes are issued on this line, so its product stays."}
				}
				if oldGodown == nil || godown != *oldGodown {
					return fieldErrors{"godownId": "Gate passes are issued on this line, so its warehouse stays."}
				}
				if mt < usedMT || (bags != nil && int64(*bags) < usedBags) {
					return fieldErrors{"quantity": "Gate passes already hold " + unitText(usedMT, usedBags, bag) + " of this line; it cannot go below that."}
				}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE cnf_order_lines SET product_id = $2, batch_date = $3, godown_id = $4, quantity = $5::numeric, bags = $6, updated_by = $7, updated_at = now() WHERE id = $1`,
				line, product, batch, godown, q3(mt), bags, q.p.UserID); err != nil {
				return err
			}
			out.ID = line
			q.audit(tx, "order_line_updated", "cnf_order_line", line.String(), map[string]any{"quantity": q3(mt)})
		} else {
			defer func() { _ = keep(q, tx, key, out) }()
			if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_order_lines (company_id, branch_id, order_id, product_id, batch_date, godown_id, quantity, bags, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9) RETURNING id`, q.company, branch, id, product, batch, godown, q3(mt), bags, q.p.UserID).Scan(&out.ID); err != nil {
				return err
			}
			q.audit(tx, "order_line_added", "cnf_order_line", out.ID.String(), map[string]any{"quantity": q3(mt)})
		}
		_, err = tx.Exec(q.ctx, `UPDATE cnf_orders SET updated_by = $2, updated_at = now() WHERE id = $1`, id, q.p.UserID)
		if err != nil {
			return err
		}
		return syncOrder(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	status := http.StatusCreated
	if editing {
		status = http.StatusOK
	}
	httpx.JSON(w, status, out)
}

// qtyText says a quantity in the product's unit: bags (with tonnes) for a product with a bag weight.
func qtyText(mt int64, bag *string) string {
	if bag == nil {
		return q3(mt) + " MT"
	}
	kg, err := tax.ParseFixed(*bag, tax.ScaleQty)
	if err != nil || kg == 0 {
		return q3(mt) + " MT"
	}
	return fmt.Sprintf("%d Bag (%s MT)", mt*1000/kg, q3(mt))
}

func unitText(mt, bags int64, bag *string) string {
	if bag != nil {
		return fmt.Sprintf("%d Bag (%s MT)", bags, q3(mt))
	}
	return q3(mt) + " MT"
}

func (h *Handler) deleteLine(w http.ResponseWriter, r *http.Request) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	line, err := uuid.Parse(chi.URLParam(r, "lineID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	err = h.tx(q, ResOrder, authz.Edit, func(tx pgx.Tx) error {
		if _, _, _, status, err := lockOrder(q, tx, id, authz.Edit); err != nil {
			return err
		} else if status != "open" {
			return problem(http.StatusConflict, "order_not_open", "This sale order is "+status+"; its products can no longer change.")
		}
		var lo uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT order_id FROM cnf_order_lines WHERE id = $1 FOR UPDATE`, line).Scan(&lo); err != nil || lo != id {
			return pgx.ErrNoRows
		}
		var gps int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM cnf_gate_passes WHERE line_id = $1`, line).Scan(&gps); err != nil {
			return err
		}
		if gps > 0 {
			return problem(http.StatusConflict, "line_used", fmt.Sprintf("%d gate pass(es) were issued on this line (cancelled ones count too, for the history), so it cannot be removed. Lower its quantity to what they hold instead.", gps))
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM cnf_order_lines WHERE id = $1`, line); err != nil {
			return err
		}
		q.audit(tx, "order_line_removed", "cnf_order_line", line.String(), nil)
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_orders SET updated_by = $2, updated_at = now() WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		return syncOrder(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Gate pass (with its issue charge) ----------

type chargeIn struct {
	IssueMode, IssueDate, MailReceipt, EwayReceipt, Discount, Remarks string
}

type gatePassIn struct {
	LineID, DocNo, GPDate, Quantity, Remarks, GodownID string
	Transport                                          *transportIn `json:"transport"`
	Charge                                             *chargeIn    `json:"charge"`
}

// rateOn is the issue rate of a product at a godown on a day (hundredths), and whether one is set.
func rateOn(q *req, tx pgx.Tx, godown, product uuid.UUID, day time.Time) (int64, bool, error) {
	var t string
	err := tx.QueryRow(q.ctx, `SELECT rate::text FROM cnf_gp_rates WHERE godown_id = $1 AND product_id = $2 AND valid_from <= $3 ORDER BY valid_from DESC LIMIT 1`, godown, product, day).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	v, _ := tax.ParseFixed(t, tax.ScaleMoney)
	return v, true, nil
}

type charge struct {
	mode                                      *string
	account                                   *uuid.UUID
	day                                       *time.Time
	rate, amount, mail, eway, discount, total *string
	remarks                                   *string
}

// issueCharge prices a gate pass: amount = quantity (in the product's unit) x the rate in force, total
// = amount + mail receipt + e-way receipt - discount. Nothing posts: the values are kept on the gate
// pass for the receipt; the handling fee still bills on the fee bill.
func issueCharge(q *req, tx pgx.Tx, in *chargeIn, godown, product uuid.UUID, unitQ string, gpDay time.Time) (charge, error) {
	var c charge
	if in == nil {
		return c, nil
	}
	f := fieldErrors{}
	day := gpDay
	if strings.TrimSpace(in.IssueDate) != "" {
		day = parseDay(in.IssueDate, f, "charge.issueDate")
		if _, bad := f["charge.issueDate"]; !bad && day.Before(gpDay) {
			f["charge.issueDate"] = "The issue date cannot be before the gate pass, " + dmy(gpDay) + "."
		}
	}
	mail := parseMoney(orZero(in.MailReceipt), f, "charge.mailReceipt")
	eway := parseMoney(orZero(in.EwayReceipt), f, "charge.ewayReceipt")
	disc := parseMoney(orZero(in.Discount), f, "charge.discount")
	if in.Remarks != "" && !textLen(in.Remarks, 1, 200) {
		f["charge.remarks"] = "Up to 200 characters."
	}
	if len(f) > 0 {
		return c, f
	}
	rate, set, err := rateOn(q, tx, godown, product, day)
	if err != nil {
		return c, err
	}
	if !set {
		return c, fieldErrors{"charge.rate": "No gate pass issue rate is set for this product at this warehouse on " + dmy(day) + "; ask the warehouse manager to add it in Warehouse masters, or leave the charge out."}
	}
	units, err := tax.ParseFixed(strings.TrimSpace(unitQ), tax.ScaleQty)
	if err != nil {
		return c, fieldErrors{"quantity": "Give the quantity first."}
	}
	// amount in paise = units (thousandths) x rate (paise) / 1000, rounded half up
	amount := (units*rate + 500) / 1000
	base := amount + mail + eway
	if disc > base {
		return c, fieldErrors{"charge.discount": "The discount cannot be more than the charge, " + money(base) + "."}
	}
	total := base - disc
	if total > 0 || amount > 0 {
		switch in.IssueMode {
		case "cash", "credit":
			col := in.IssueMode + "_account_id"
			var acc *uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT `+col+` FROM cnf_godowns WHERE id = $1`, godown).Scan(&acc); err != nil {
				return c, err
			}
			if acc == nil {
				return c, fieldErrors{"charge.issueMode": "No " + in.IssueMode + " ledger is set for this warehouse; ask the warehouse manager to set it in Warehouse masters."}
			}
			c.account = acc
		default:
			return c, fieldErrors{"charge.issueMode": "Select Issue Mode."}
		}
		mode := in.IssueMode
		c.mode = &mode
	}
	s := func(v int64) *string { x := money(v); return &x }
	c.day, c.rate, c.amount, c.mail, c.eway, c.discount, c.total = &day, s(rate), s(amount), s(mail), s(eway), s(disc), s(total)
	c.remarks = optText(in.Remarks)
	return c, nil
}

func orZero(s string) string {
	if strings.TrimSpace(s) == "" {
		return "0"
	}
	return s
}

// saveGatePass issues a gate pass on one line of the order (POST) or changes it (PUT). Its quantity,
// line and date change only while nothing was lifted, packed or dispatched on it; its GP number,
// remarks, transport and charge while it is open.
func (h *Handler) saveGatePass(w http.ResponseWriter, r *http.Request) {
	order, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	editing := r.Method == http.MethodPut
	var gpID uuid.UUID
	if editing {
		if gpID, err = uuid.Parse(chi.URLParam(r, "gpID")); err != nil {
			reply(w, r, pgx.ErrNoRows)
			return
		}
	}
	var in gatePassIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	line := parseID(in.LineID, f, "lineId", "Select Product.")
	if !textLen(in.DocNo, 1, 40) {
		f["docNo"] = "Enter GP Number, up to 40 characters."
	}
	day := parseDay(in.GPDate, f, "gpDate")
	if strings.TrimSpace(in.Quantity) == "" {
		f["quantity"] = "Enter the quantity."
	}
	if in.Remarks != "" && !textLen(in.Remarks, 1, 200) {
		f["remarks"] = "Up to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	act := authz.Create
	if editing {
		act = authz.Edit
	}
	q := begin(r)
	var out struct {
		ID uuid.UUID `json:"id"`
		No string    `json:"gpNo"`
	}
	err = h.tx(q, ResOrder, act, func(tx pgx.Tx) error {
		branch, _, _, status, err := lockOrder(q, tx, order, act)
		if err != nil {
			return err
		}
		var key *uuid.UUID
		if !editing {
			k, again, err := replay(q, tx, r, &out)
			if err != nil || again {
				return err
			}
			key = k
		}
		var lo, product uuid.UUID
		var lgodown *uuid.UUID
		var lqtyT string
		var lbags *int
		if err := tx.QueryRow(q.ctx, `SELECT order_id, product_id, godown_id, quantity::text, bags FROM cnf_order_lines WHERE id = $1`, line).Scan(&lo, &product, &lgodown, &lqtyT, &lbags); err != nil || lo != order {
			return fieldErrors{"lineId": "Select a product line of this order."}
		}
		godown := uuid.Nil
		if lgodown != nil {
			godown = *lgodown
		} else if g, err := uuid.Parse(in.GodownID); err == nil {
			godown = g
		} else {
			return fieldErrors{"godownId": "Choose the godown the truck goes to."}
		}
		if err := checkGodown(q, tx, godown, branch, "godownId"); err != nil {
			if lgodown != nil {
				return fieldErrors{"lineId": "This line's warehouse is not one you are assigned to."}
			}
			return err
		}
		var orderDate, received time.Time
		var till *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT order_date, received_date, valid_till FROM cnf_orders WHERE id = $1`, order).Scan(&orderDate, &received, &till); err != nil {
			return err
		}
		from := received
		if orderDate.After(from) {
			from = orderDate
		}
		if day.Before(from) {
			return fieldErrors{"gpDate": "Give a day on or after the order was received, " + dmy(from) + "."}
		}
		if till != nil && day.After(*till) {
			return fieldErrors{"gpDate": "The order was valid till " + dmy(*till) + "; ask the principal to extend it."}
		}
		bag, _, err := productBag(q, tx, product)
		if err != nil {
			return err
		}
		qf := fieldErrors{}
		mt, bags := unitQty(in.Quantity, bag, qf, "quantity")
		if len(qf) > 0 {
			return qf
		}
		var except *uuid.UUID
		var old struct {
			status   string
			line     *uuid.UUID
			qty      string
			day      time.Time
			children int
		}
		if editing {
			except = &gpID
			var og uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT order_id, status, line_id, quantity::text, gp_date,
				(SELECT count(*) FROM cnf_liftings WHERE gate_pass_id = gp.id AND cancelled_at IS NULL) + (SELECT count(*) FROM cnf_packing_slips WHERE gate_pass_id = gp.id AND cancelled_at IS NULL)
				+ (SELECT count(*) FROM cnf_challans WHERE gate_pass_id = gp.id AND cancelled_at IS NULL)
				FROM cnf_gate_passes gp WHERE id = $1 FOR UPDATE`, gpID).Scan(&og, &old.status, &old.line, &old.qty, &old.day, &old.children); err != nil || og != order {
				return pgx.ErrNoRows
			}
			if err := mayWork(q, tx, godown); err != nil {
				return err
			}
			if old.status != "open" {
				return problem(http.StatusConflict, "gate_pass_not_open", "This gate pass is "+gpStatusText(old.status)+"; it can no longer change.")
			}
			if old.children > 0 && (old.line == nil || *old.line != line || mustQty(old.qty) != mt || !old.day.Equal(day)) {
				return problem(http.StatusConflict, "gate_pass_used", "Lifting certificates, packing slips or delivery challans are entered on this gate pass, so its product, quantity and date stay. Cancel them first, or change only the GP number, remarks, transport or charge.")
			}
		} else if status != "open" {
			return fieldErrors{"lineId": "This order is " + status + "; no gate pass can be issued on it."}
		}
		usedMT, usedBags, err := lineUsed(q, tx, line, except)
		if err != nil {
			return err
		}
		if left := mustQty(lqtyT) - usedMT; mt > left {
			var lb int64
			if lbags != nil {
				lb = int64(*lbags) - usedBags
			}
			return fieldErrors{"quantity": "This line has " + unitText(left, lb, bag) + " left for gate passes."}
		}
		if bags != nil && lbags != nil && int64(*bags) > int64(*lbags)-usedBags {
			return fieldErrors{"quantity": fmt.Sprintf("This line has %d bags left for gate passes.", int64(*lbags)-usedBags)}
		}
		tp, err := transport(q, tx, in.Transport, branch, true, "transport.")
		if err != nil {
			return err
		}
		c, err := issueCharge(q, tx, in.Charge, godown, product, in.Quantity, day)
		if err != nil {
			return err
		}
		truck := fmtVal(tp["truckNo"])
		if editing {
			if _, err := tx.Exec(q.ctx, `UPDATE cnf_gate_passes SET line_id = $2, product_id = $3, doc_no = $4, gp_date = $5, quantity = $6::numeric, bags = $7, remarks = $8,
				transport = $9::jsonb, truck_no = $10, driver = $11, issue_mode = $12, issue_account_id = $13, issue_date = $14, gp_rate = $15::numeric, gp_amount = $16::numeric,
				mail_receipt = $17::numeric, eway_receipt = $18::numeric, discount = $19::numeric, total_receipt = $20::numeric, charge_remarks = $21, updated_by = $22, updated_at = now()
				WHERE id = $1`, gpID, line, product, strings.TrimSpace(in.DocNo), day, q3(mt), bags, optText(in.Remarks), jsonOrNil(tp), truck, optText(fmtVal(tp["driverName"])),
				c.mode, c.account, c.day, c.rate, c.amount, c.mail, c.eway, c.discount, c.total, c.remarks, q.p.UserID); err != nil {
				return err
			}
			out.ID = gpID
			q.audit(tx, "gate_pass_updated", "cnf_gate_pass", gpID.String(), map[string]any{"docNo": in.DocNo, "quantity": q3(mt)})
		} else {
			no, err := nextNo(q, tx, branch, "GP", "cnf_gate_passes", "gp_no", day)
			if err != nil {
				return err
			}
			defer func() { _ = keep(q, tx, key, out) }()
			out.No = no
			if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_gate_passes (company_id, branch_id, gp_no, order_id, godown_id, gp_date, truck_no, driver, quantity, bags, created_by,
				line_id, product_id, doc_no, remarks, transport, issue_mode, issue_account_id, issue_date, gp_rate, gp_amount, mail_receipt, eway_receipt, discount, total_receipt, charge_remarks)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10, $11, $12, $13, $14, $15, $16::jsonb, $17, $18, $19, $20::numeric, $21::numeric, $22::numeric, $23::numeric, $24::numeric, $25::numeric, $26)
				RETURNING id`, q.company, branch, no, order, godown, day, truck, optText(fmtVal(tp["driverName"])), q3(mt), bags, q.p.UserID,
				line, product, strings.TrimSpace(in.DocNo), optText(in.Remarks), jsonOrNil(tp), c.mode, c.account, c.day, c.rate, c.amount, c.mail, c.eway, c.discount, c.total, c.remarks).Scan(&out.ID); err != nil {
				return err
			}
			q.audit(tx, "gate_pass_created", "cnf_gate_pass", out.ID.String(), map[string]any{"no": no, "docNo": in.DocNo, "quantity": q3(mt), "truck": truck})
		}
		return settleOrder(q, tx, order)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	st := http.StatusCreated
	if editing {
		st = http.StatusOK
	}
	httpx.JSON(w, st, out)
}

// ---------- Lifting certificate: number, remarks and transport ----------

// updateLifting changes a certificate's LC number, remarks or transport. Its quantity and date took the
// book stock out (and may be billed), so a wrong one is cancelled and entered again.
func (h *Handler) updateLifting(w http.ResponseWriter, r *http.Request) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		DocNo, Remarks, Quantity, LCDate string
		Transport                        *transportIn `json:"transport"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	if !textLen(in.DocNo, 1, 40) {
		f["docNo"] = "Enter LC Number, up to 40 characters."
	}
	if in.Remarks != "" && !textLen(in.Remarks, 1, 200) {
		f["remarks"] = "Up to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResStock, authz.Edit, func(tx pgx.Tx) error {
		var gp uuid.UUID
		var cancelled *time.Time
		var qtyT string
		var day time.Time
		var bags *int
		// CNF-06: one lock order everywhere, the gate pass first and then its voucher, re-read after
		// the wait, so an edit and a cancel of the same certificate serialize without a deadlock.
		if err := tx.QueryRow(q.ctx, `SELECT gate_pass_id FROM cnf_liftings WHERE id = $1`, id).Scan(&gp); err != nil {
			return err
		}
		g, err := lockGatePass(q, tx, gp)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT cancelled_at, quantity::text, lc_date, bags FROM cnf_liftings WHERE id = $1 AND gate_pass_id = $2 FOR UPDATE`, id, gp).Scan(&cancelled, &qtyT, &day, &bags); err != nil {
			return err
		}
		if !q.branchAllowed(ResStock, authz.Edit, g.branch) {
			return errNoAccess
		}
		if cancelled != nil {
			return problem(http.StatusConflict, "already_cancelled", "This lifting certificate is cancelled.")
		}
		if in.LCDate != "" && in.LCDate != day.Format("2006-01-02") {
			return fieldErrors{"lcDate": "The LC date took the book stock out on " + dmy(day) + "; cancel this certificate and enter it again to change it."}
		}
		if in.Quantity != "" {
			bag, _, err := productBag(q, tx, g.product)
			if err != nil {
				return err
			}
			qf := fieldErrors{}
			mt, b := unitQty(in.Quantity, bag, qf, "quantity")
			if len(qf) > 0 || mt != mustQty(qtyT) || (b != nil && (bags == nil || *b != *bags)) {
				return fieldErrors{"quantity": "The quantity took the book stock out; cancel this certificate and enter it again to change it."}
			}
		}
		tp, err := transport(q, tx, in.Transport, g.branch, false, "transport.")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_liftings SET doc_no = $2, remarks = $3, transport = $4::jsonb, updated_by = $5, updated_at = now() WHERE id = $1`,
			id, strings.TrimSpace(in.DocNo), optText(in.Remarks), jsonOrNil(tp), q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "lifting_updated", "cnf_lifting", id.String(), map[string]any{"docNo": in.DocNo})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Delivery challan ----------

type challanIn struct {
	DocNo, DCDate, Quantity, Remarks, ConsigneeID, ConsignorID string
	Transport                                                  *transportIn `json:"transport"`
}

// saveChallan makes (POST on a gate pass) or changes (PUT) a delivery challan. It moves no stock; it
// stays within what was both lifted (lifting certificates) and loaded (packing slips) on its gate pass.
func (h *Handler) saveChallan(w http.ResponseWriter, r *http.Request) {
	urlid, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	editing := r.Method == http.MethodPut
	var in challanIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	if !textLen(in.DocNo, 1, 40) {
		f["docNo"] = "Enter DC Number, up to 40 characters."
	}
	day := parseDay(in.DCDate, f, "dcDate")
	if strings.TrimSpace(in.Quantity) == "" {
		f["quantity"] = "Enter the quantity."
	}
	consignee := parseID(in.ConsigneeID, f, "consigneeId", "Select the consignee.")
	consignor := parseID(in.ConsignorID, f, "consignorId", "Select the consignor.")
	if in.Remarks != "" && !textLen(in.Remarks, 1, 200) {
		f["remarks"] = "Up to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	act := authz.Create
	if editing {
		act = authz.Edit
	}
	q := begin(r)
	var out struct {
		ID uuid.UUID `json:"id"`
		No string    `json:"dcNo"`
	}
	err = h.tx(q, ResStock, act, func(tx pgx.Tx) error {
		gp, id := urlid, uuid.Nil
		var old struct {
			consignee, consignor uuid.UUID
		}
		var key *uuid.UUID
		if !editing {
			k, again, err := replay(q, tx, r, &out)
			if err != nil || again {
				return err
			}
			key = k
		}
		if editing {
			id = urlid
			if err := tx.QueryRow(q.ctx, `SELECT gate_pass_id FROM cnf_challans WHERE id = $1`, id).Scan(&gp); err != nil {
				return err
			}
		}
		// CNF-06: the gate pass is locked first, then the challan is re-read under its own lock.
		g, err := lockGatePass(q, tx, gp)
		if err != nil {
			return err
		}
		if editing {
			var cancelled *time.Time
			if err := tx.QueryRow(q.ctx, `SELECT cancelled_at, consignee_id, consignor_id FROM cnf_challans WHERE id = $1 AND gate_pass_id = $2 FOR UPDATE`, id, gp).Scan(&cancelled, &old.consignee, &old.consignor); err != nil {
				return err
			}
			if cancelled != nil {
				return problem(http.StatusConflict, "already_cancelled", "This delivery challan is cancelled.")
			}
		}
		if !q.branchAllowed(ResStock, act, g.branch) {
			return errNoAccess
		}
		if g.status == "cancelled" {
			return problem(http.StatusConflict, "gate_pass_not_open", "This gate pass is cancelled; no delivery challan can go on it.")
		}
		if day.Before(g.day) {
			return fieldErrors{"dcDate": "Give a day on or after the gate pass, " + dmy(g.day) + "."}
		}
		var principal, whParty uuid.UUID
		var whName string
		var whAddr *string
		if err := tx.QueryRow(q.ctx, `SELECT o.principal_id, o.party_id, o.party_name, o.party_address FROM cnf_orders o WHERE o.id = $1`, g.order).Scan(&principal, &whParty, &whName, &whAddr); err != nil {
			return err
		}
		pick := func(pid, kept uuid.UUID, field string) (string, *string, error) {
			var pp uuid.UUID
			var active bool
			var name string
			var addr *string
			if err := tx.QueryRow(q.ctx, `SELECT principal_id, is_active, name, address FROM cnf_parties WHERE id = $1`, pid).Scan(&pp, &active, &name, &addr); err != nil || pp != principal {
				return "", nil, fieldErrors{field: "Select a party of this order's principal."}
			}
			if !active && pid != kept {
				return "", nil, fieldErrors{field: "Select an active party; a closed party stays only where it was already chosen."}
			}
			return name, addr, nil
		}
		ceName, ceAddr, err := pick(consignee, old.consignee, "consigneeId")
		if err != nil {
			return err
		}
		crName, crAddr, err := pick(consignor, old.consignor, "consignorId")
		if err != nil {
			return err
		}
		bag, _, err := productBag(q, tx, g.product)
		if err != nil {
			return err
		}
		qf := fieldErrors{}
		mt, bags := unitQty(in.Quantity, bag, qf, "quantity")
		if len(qf) > 0 {
			return qf
		}
		lifted, packed, err := gpDone(q, tx, gp)
		if err != nil {
			return err
		}
		var dcDone int64
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE((sum(quantity) * 1000)::bigint, 0) FROM cnf_challans WHERE gate_pass_id = $1 AND cancelled_at IS NULL AND id <> $2`, gp, id).Scan(&dcDone); err != nil {
			return err
		}
		room := lifted
		if packed < room {
			room = packed
		}
		if room == 0 {
			return fieldErrors{"quantity": "Nothing is both lifted and loaded on this gate pass yet: enter its lifting certificate and its packing slip (Gate passes) first."}
		}
		if mt > room-dcDone {
			return fieldErrors{"quantity": "This gate pass has " + qtyText(room-dcDone, bag) + " lifted and loaded but not yet on a delivery challan (lifted " + qtyText(lifted, bag) + ", loaded " + qtyText(packed, bag) + ")."}
		}
		tp, err := transport(q, tx, in.Transport, g.branch, false, "transport.")
		if err != nil {
			return err
		}
		if editing {
			if _, err := tx.Exec(q.ctx, `UPDATE cnf_challans SET doc_no = $2, dc_date = $3, quantity = $4::numeric, bags = $5, consignee_id = $6, consignee_name = $7, consignee_address = $8,
				consignor_id = $9, consignor_name = $10, consignor_address = $11, remarks = $12, transport = $13::jsonb, updated_by = $14, updated_at = now() WHERE id = $1`,
				id, strings.TrimSpace(in.DocNo), day, q3(mt), bags, consignee, ceName, ceAddr, consignor, crName, crAddr, optText(in.Remarks), jsonOrNil(tp), q.p.UserID); err != nil {
				return err
			}
			out.ID = id
			q.audit(tx, "challan_updated", "cnf_challan", id.String(), map[string]any{"docNo": in.DocNo, "quantity": q3(mt)})
			return nil
		}
		no, err := nextNo(q, tx, g.branch, "WD", "cnf_challans", "dc_no", day)
		if err != nil {
			return err
		}
		out.No = no
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_challans (company_id, branch_id, dc_no, doc_no, gate_pass_id, dc_date, quantity, bags, wh_party_id, wh_party_name, wh_party_address,
			consignee_id, consignee_name, consignee_address, consignor_id, consignor_name, consignor_address, remarks, transport, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19::jsonb, $20) RETURNING id`,
			q.company, g.branch, no, strings.TrimSpace(in.DocNo), gp, day, q3(mt), bags, whParty, whName, whAddr, consignee, ceName, ceAddr, consignor, crName, crAddr,
			optText(in.Remarks), jsonOrNil(tp), q.p.UserID).Scan(&out.ID); err != nil {
			return err
		}
		q.audit(tx, "challan_created", "cnf_challan", out.ID.String(), map[string]any{"no": no, "docNo": in.DocNo, "gatePass": g.no, "quantity": q3(mt)})
		return keep(q, tx, key, out)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	st := http.StatusCreated
	if editing {
		st = http.StatusOK
	}
	httpx.JSON(w, st, out)
}

func (h *Handler) cancelChallan(w http.ResponseWriter, r *http.Request) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	why, ok := readReason(w, r)
	if !ok {
		return
	}
	q := begin(r)
	err = h.tx(q, ResStock, authz.Approve, func(tx pgx.Tx) error {
		var gp uuid.UUID
		var no string
		var cancelled *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT gate_pass_id FROM cnf_challans WHERE id = $1`, id).Scan(&gp); err != nil {
			return err
		}
		// CNF-06: the gate pass first, then the challan re-read under its own lock.
		g, err := lockGatePass(q, tx, gp)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT dc_no, cancelled_at FROM cnf_challans WHERE id = $1 AND gate_pass_id = $2 FOR UPDATE`, id, gp).Scan(&no, &cancelled); err != nil {
			return err
		}
		if !q.branchAllowed(ResStock, authz.Approve, g.branch) {
			return errNoAccess
		}
		if cancelled != nil {
			return problem(http.StatusConflict, "already_cancelled", "This delivery challan is already cancelled.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_challans SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`, id, q.p.UserID, why); err != nil {
			return err
		}
		q.audit(tx, "challan_cancelled", "cnf_challan", id.String(), map[string]any{"no": no, "reason": why})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Records and the selected order ----------

func (h *Handler) listSaleOrders(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, ResOrder, `SELECT x.id, x.ref_no AS "refNo", x.receipt_no AS "receiptNo", to_char(x.received_date, 'YYYY-MM-DD') AS "receivedDate", x.branch_id AS "branchId",
		x.status, x.order_type AS "orderType", x.recon_applicable AS "reconApplicable", x.order_no AS "orderNo", to_char(x.order_date, 'YYYY-MM-DD') AS "orderDate",
		x.invoice_no AS "invoiceNo", to_char(x.invoice_date, 'YYYY-MM-DD') AS "invoiceDate", x.party_name AS "partyName", pa.code AS "partyCode",
		g.code AS "godownCode", g.name AS godown, p.name AS principal,
		(SELECT CASE WHEN count(DISTINCT l.product_id) = 1 THEN min(pr.name) WHEN count(*) = 0 THEN NULL ELSE 'Multiple' END
		   FROM cnf_order_lines l JOIN cnf_products pr ON pr.id = l.product_id WHERE l.order_id = x.id) AS product,
		x.quantity::text AS quantity, (SELECT count(*) FROM cnf_order_lines WHERE order_id = x.id) AS lines,
		cu.full_name AS "createdBy", to_char(x.created_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD"T"HH24:MI') AS "createdAt",
		uu.full_name AS "updatedBy", to_char(x.updated_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD"T"HH24:MI') AS "updatedAt"
		FROM cnf_orders x JOIN cnf_principals p ON p.id = x.principal_id JOIN cnf_parties pa ON pa.id = x.party_id
		LEFT JOIN cnf_godowns g ON g.id = x.godown_id LEFT JOIN users cu ON cu.id = x.created_by LEFT JOIN users uu ON uu.id = x.updated_by
		WHERE true /*where*/ ORDER BY x.received_date DESC, x.created_at DESC LIMIT 2000`,
		map[string]string{"branch": "x.branch_id", "principal": "x.principal_id", "date": "x.received_date"}, func(f *filter) error {
			if s := r.URL.Query().Get("status"); s != "" {
				f.add("x.status = ?", s)
			}
			return nil
		})
}

// getSaleOrder is the selected order with its lines, gate passes (with charge, transport and what
// went on each), lifting certificates and delivery challans. Gate passes of godowns the user does not
// work are left out, as elsewhere.
func (h *Handler) getSaleOrder(w http.ResponseWriter, r *http.Request) {
	h.detail(w, r, ResOrder, `SELECT x.id, x.ref_no AS "refNo", x.receipt_no AS "receiptNo", to_char(x.received_date, 'YYYY-MM-DD') AS "receivedDate", x.branch_id AS "branchId",
		x.status, x.close_reason AS "closeReason", x.order_type AS "orderType", x.recon_applicable AS "reconApplicable", x.order_no AS "orderNo",
		to_char(x.order_date, 'YYYY-MM-DD') AS "orderDate", x.invoice_no AS "invoiceNo", to_char(x.invoice_date, 'YYYY-MM-DD') AS "invoiceDate",
		x.principal_id AS "principalId", p.name AS principal, x.godown_id AS "godownId", g.code AS "godownCode", g.name AS godown,
		x.party_id AS "partyId", x.party_name AS "partyName", x.party_address AS "partyAddress", pa.code AS "partyCode", pa.is_active AS "partyActive",
		x.attachment_name AS "attachmentName", x.attachment_size AS "attachmentSize", x.quantity::text AS quantity,
		to_char(x.updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"') AS "updatedAtRaw",
		cu.full_name AS "createdBy", to_char(x.created_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD"T"HH24:MI') AS "createdAt",
		uu.full_name AS "updatedBy", to_char(x.updated_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD"T"HH24:MI') AS "updatedAt"
		FROM cnf_orders x JOIN cnf_principals p ON p.id = x.principal_id JOIN cnf_parties pa ON pa.id = x.party_id
		LEFT JOIN cnf_godowns g ON g.id = x.godown_id LEFT JOIN users cu ON cu.id = x.created_by LEFT JOIN users uu ON uu.id = x.updated_by
		WHERE x.id = $1`, func(q *req, tx pgx.Tx, id uuid.UUID, out map[string]any) error {
		ids, err := visibleList(q, tx)
		if err != nil {
			return err
		}
		lists := []struct{ key, sql string }{
			{"lines", `SELECT l.id, l.product_id AS "productId", pr.name AS product, pr.code AS "productCode", pr.bag_kg::text AS "bagKg", to_char(l.batch_date, 'YYYY-MM-DD') AS "batchDate",
				l.godown_id AS "godownId", g.name AS godown, l.quantity::text AS quantity, l.bags,
				(SELECT COALESCE(sum(CASE WHEN gp.status = 'short' THEN (SELECT COALESCE(sum(quantity), 0) FROM cnf_liftings WHERE gate_pass_id = gp.id AND cancelled_at IS NULL) ELSE gp.quantity END), 0)
				   FROM cnf_gate_passes gp WHERE gp.line_id = l.id AND gp.status <> 'cancelled')::numeric(16,3)::text AS issued,
				(SELECT COALESCE(sum(CASE WHEN gp.status = 'short' THEN (SELECT COALESCE(sum(bags), 0) FROM cnf_liftings WHERE gate_pass_id = gp.id AND cancelled_at IS NULL) ELSE COALESCE(gp.bags, 0) END), 0)
				   FROM cnf_gate_passes gp WHERE gp.line_id = l.id AND gp.status <> 'cancelled')::int AS "issuedBags",
				(SELECT count(*) FROM cnf_gate_passes gp WHERE gp.line_id = l.id) AS "gatePasses"
				FROM cnf_order_lines l JOIN cnf_products pr ON pr.id = l.product_id LEFT JOIN cnf_godowns g ON g.id = l.godown_id WHERE l.order_id = $1 ORDER BY l.created_at`},
			{"gatePasses", `SELECT x.id, x.gp_no AS "gpNo", x.doc_no AS "docNo", to_char(x.gp_date, 'YYYY-MM-DD') AS "gpDate", x.status, x.line_id AS "lineId", x.product_id AS "productId",
				pr.name AS product, pr.bag_kg::text AS "bagKg", x.godown_id AS "godownId", g.name AS godown, x.quantity::text AS quantity, x.bags, x.remarks, x.transport, x.truck_no AS "truckNo",
				x.issue_mode AS "issueMode", to_char(x.issue_date, 'YYYY-MM-DD') AS "issueDate", x.gp_rate::text AS "gpRate", x.gp_amount::text AS "gpAmount",
				x.mail_receipt::text AS "mailReceipt", x.eway_receipt::text AS "ewayReceipt", x.discount::text AS discount, x.total_receipt::text AS "totalReceipt", x.charge_remarks AS "chargeRemarks",
				(SELECT COALESCE(sum(quantity), 0) FROM cnf_liftings WHERE gate_pass_id = x.id AND cancelled_at IS NULL)::numeric(16,3)::text AS lifted,
				(SELECT COALESCE(sum(bags), 0) FROM cnf_liftings WHERE gate_pass_id = x.id AND cancelled_at IS NULL)::int AS "liftedBags",
				(SELECT COALESCE(sum(quantity), 0) FROM cnf_packing_slips WHERE gate_pass_id = x.id AND cancelled_at IS NULL)::numeric(16,3)::text AS packed,
				(SELECT COALESCE(sum(quantity), 0) FROM cnf_challans WHERE gate_pass_id = x.id AND cancelled_at IS NULL)::numeric(16,3)::text AS dispatched,
				(SELECT COALESCE(sum(bags), 0) FROM cnf_challans WHERE gate_pass_id = x.id AND cancelled_at IS NULL)::int AS "dispatchedBags",
				(SELECT count(*) FROM cnf_liftings WHERE gate_pass_id = x.id AND cancelled_at IS NULL) + (SELECT count(*) FROM cnf_packing_slips WHERE gate_pass_id = x.id AND cancelled_at IS NULL)
				  + (SELECT count(*) FROM cnf_challans WHERE gate_pass_id = x.id AND cancelled_at IS NULL) AS children
				FROM cnf_gate_passes x JOIN cnf_products pr ON pr.id = x.product_id JOIN cnf_godowns g ON g.id = x.godown_id
				WHERE x.order_id = $1 AND x.godown_id = ANY($2) ORDER BY x.gp_date, x.created_at`},
			{"liftings", `SELECT l.id, l.lc_no AS "lcNo", l.doc_no AS "docNo", to_char(l.lc_date, 'YYYY-MM-DD') AS "lcDate", l.gate_pass_id AS "gatePassId", gp.gp_no AS "gpNo",
				gp.doc_no AS "gpDocNo", to_char(gp.gp_date, 'YYYY-MM-DD') AS "gpDate", pr.name AS product, pr.bag_kg::text AS "bagKg", l.quantity::text AS quantity, l.bags, l.remarks, l.transport,
				l.invoice_no AS "invoiceNo", l.bill_id IS NOT NULL AS billed, l.cancelled_at IS NOT NULL AS cancelled, l.cancel_reason AS "cancelReason"
				FROM cnf_liftings l JOIN cnf_gate_passes gp ON gp.id = l.gate_pass_id JOIN cnf_products pr ON pr.id = gp.product_id
				WHERE gp.order_id = $1 AND gp.godown_id = ANY($2) ORDER BY l.lc_date, l.created_at`},
			{"packingSlips", `SELECT s.id, s.ps_no AS "psNo", to_char(s.ps_date, 'YYYY-MM-DD') AS "psDate", s.gate_pass_id AS "gatePassId", s.quantity::text AS quantity, s.bags,
				s.cancelled_at IS NOT NULL AS cancelled
				FROM cnf_packing_slips s JOIN cnf_gate_passes gp ON gp.id = s.gate_pass_id WHERE gp.order_id = $1 AND gp.godown_id = ANY($2) ORDER BY s.ps_date, s.created_at`},
			{"challans", `SELECT c.id, c.dc_no AS "dcNo", c.doc_no AS "docNo", to_char(c.dc_date, 'YYYY-MM-DD') AS "dcDate", c.gate_pass_id AS "gatePassId", gp.gp_no AS "gpNo",
				gp.doc_no AS "gpDocNo", to_char(gp.gp_date, 'YYYY-MM-DD') AS "gpDate", pr.name AS product, pr.bag_kg::text AS "bagKg", c.quantity::text AS quantity, c.bags,
				c.wh_party_name AS "whPartyName", c.wh_party_address AS "whPartyAddress", c.consignee_id AS "consigneeId", c.consignee_name AS "consigneeName",
				c.consignee_address AS "consigneeAddress", c.consignor_id AS "consignorId", c.consignor_name AS "consignorName", c.consignor_address AS "consignorAddress",
				c.remarks, c.transport, c.cancelled_at IS NOT NULL AS cancelled, c.cancel_reason AS "cancelReason"
				FROM cnf_challans c JOIN cnf_gate_passes gp ON gp.id = c.gate_pass_id JOIN cnf_products pr ON pr.id = gp.product_id
				WHERE gp.order_id = $1 AND gp.godown_id = ANY($2) ORDER BY c.dc_date, c.created_at`},
		}
		for _, l := range lists {
			args := []any{id}
			if strings.Contains(l.sql, "$2") {
				args = append(args, ids)
			}
			rows, err := tx.Query(q.ctx, l.sql, args...)
			if err != nil {
				return err
			}
			if out[l.key], err = collect(rows); err != nil {
				return err
			}
		}
		return nil
	})
}

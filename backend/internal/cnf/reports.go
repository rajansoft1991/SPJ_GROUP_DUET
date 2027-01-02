package cnf

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// Lists and reports. Lists read inside the user's branches (the row rules hold that); a branch or
// godown filter narrows them.

type filter struct {
	args  []any
	conds []string
}

func (f *filter) add(cond string, v any) {
	f.args = append(f.args, v)
	f.conds = append(f.conds, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(f.args))))
}

func (f *filter) where() string {
	if len(f.conds) == 0 {
		return ""
	}
	return " AND " + strings.Join(f.conds, " AND ")
}

// common reads the usual filters: branch, godown, principal and a period.
func common(r *http.Request, f *filter, alias map[string]string) error {
	qs := r.URL.Query()
	for _, k := range []string{"branch", "godown", "principal"} {
		v := qs.Get(k)
		col, ok := alias[k]
		if v == "" || !ok {
			continue
		}
		id, err := uuid.Parse(v)
		if err != nil {
			return fieldErrors{k: "Choose from the list."}
		}
		f.add(col+" = ?", id)
	}
	for _, k := range []string{"from", "to"} {
		v := qs.Get(k)
		col, ok := alias["date"]
		if v == "" || !ok {
			continue
		}
		d, err := time.Parse("2006-01-02", v)
		if err != nil {
			return fieldErrors{k: "Give a date."}
		}
		if k == "from" {
			f.add(col+" >= ?", d)
		} else {
			f.add(col+" <= ?", d)
		}
	}
	return nil
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, res, sql string, alias map[string]string, extra func(*filter) error) {
	q := begin(r)
	f := &filter{}
	f.add("x.company_id = ?", q.company)
	if err := common(r, f, alias); err != nil {
		reply(w, r, err)
		return
	}
	if extra != nil {
		if err := extra(f); err != nil {
			reply(w, r, err)
			return
		}
	}
	var out []map[string]any
	err := h.tx(q, res, authz.View, func(tx pgx.Tx) error {
		if col := alias["vis"]; col != "" { // only the godowns the user works
			ids, err := visibleList(q, tx)
			if err != nil {
				return err
			}
			f.add(col+" = ANY(?)", ids)
		}
		rows, err := tx.Query(q.ctx, strings.Replace(sql, "/*where*/", f.where(), 1), f.args...)
		if err != nil {
			return err
		}
		out, err = collectMaps(rows)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []map[string]any{}
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) listReceipts(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, ResStock, `SELECT x.id, x.receipt_no AS "receiptNo", to_char(x.receipt_date, 'YYYY-MM-DD') AS "receiptDate", x.branch_id AS "branchId",
		p.name AS principal, g.name AS godown, pr.name AS product, x.quantity::text AS quantity, x.bags, x.damaged_bags AS "damagedBags",
		x.source, x.source_doc AS "sourceDoc", x.truck_no AS "truckNo", x.received_by AS "receivedBy", x.bill_id IS NOT NULL AS billed,
		x.cancelled_at IS NOT NULL AS cancelled, x.cancel_reason AS "cancelReason"
		FROM cnf_receipts x JOIN cnf_principals p ON p.id = x.principal_id JOIN cnf_godowns g ON g.id = x.godown_id JOIN cnf_products pr ON pr.id = x.product_id
		WHERE true /*where*/ ORDER BY x.receipt_date DESC, x.created_at DESC LIMIT 500`,
		map[string]string{"branch": "x.branch_id", "godown": "x.godown_id", "principal": "x.principal_id", "date": "x.receipt_date", "vis": "x.godown_id"}, nil)
}

const orderCols = `x.id, x.order_no AS "orderNo", to_char(x.order_date, 'YYYY-MM-DD') AS "orderDate", x.branch_id AS "branchId", x.status,
		x.principal_id AS "principalId", p.name AS principal, pa.name AS party, pa.place, x.product_id AS "productId", pr.name AS product,
		x.quantity::text AS quantity, x.bags, to_char(x.valid_till, 'YYYY-MM-DD') AS "validTill", x.close_reason AS "closeReason",
		(SELECT COALESCE(sum(CASE WHEN gp.status = 'short' THEN (SELECT COALESCE(sum(quantity), 0) FROM cnf_liftings WHERE gate_pass_id = gp.id AND cancelled_at IS NULL) ELSE gp.quantity END), 0)
		   FROM cnf_gate_passes gp WHERE gp.order_id = x.id AND gp.status <> 'cancelled')::numeric(16,3)::text AS issued,
		(SELECT COALESCE(sum(l.quantity), 0) FROM cnf_liftings l JOIN cnf_gate_passes gp ON gp.id = l.gate_pass_id WHERE gp.order_id = x.id AND l.cancelled_at IS NULL)::numeric(16,3)::text AS lifted,
		(SELECT COALESCE(sum(s.quantity), 0) FROM cnf_packing_slips s JOIN cnf_gate_passes gp ON gp.id = s.gate_pass_id WHERE gp.order_id = x.id AND s.cancelled_at IS NULL)::numeric(16,3)::text AS packed
		FROM cnf_orders x JOIN cnf_principals p ON p.id = x.principal_id JOIN cnf_parties pa ON pa.id = x.party_id LEFT JOIN cnf_products pr ON pr.id = x.product_id`

func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, ResOrder, `SELECT `+orderCols+` WHERE true /*where*/ ORDER BY x.order_date DESC, x.created_at DESC LIMIT 500`,
		map[string]string{"branch": "x.branch_id", "principal": "x.principal_id", "date": "x.order_date"}, func(f *filter) error {
			if s := r.URL.Query().Get("status"); s != "" {
				f.add("x.status = ?", s)
			}
			return nil
		})
}

const gpCols = `x.id, x.gp_no AS "gpNo", to_char(x.gp_date, 'YYYY-MM-DD') AS "gpDate", x.branch_id AS "branchId", x.status, x.order_id AS "orderId",
		o.order_no AS "orderNo", p.name AS principal, pa.name AS party, pr.name AS product, g.name AS godown, x.godown_id AS "godownId",
		x.truck_no AS "truckNo", x.driver, x.quantity::text AS quantity, x.bags, x.close_reason AS "closeReason",
		(SELECT COALESCE(sum(quantity), 0) FROM cnf_liftings WHERE gate_pass_id = x.id AND cancelled_at IS NULL)::numeric(16,3)::text AS lifted,
		(SELECT COALESCE(sum(quantity), 0) FROM cnf_packing_slips WHERE gate_pass_id = x.id AND cancelled_at IS NULL)::numeric(16,3)::text AS packed
		FROM cnf_gate_passes x JOIN cnf_orders o ON o.id = x.order_id JOIN cnf_principals p ON p.id = o.principal_id
		JOIN cnf_parties pa ON pa.id = o.party_id JOIN cnf_products pr ON pr.id = x.product_id JOIN cnf_godowns g ON g.id = x.godown_id`

func (h *Handler) listGatePasses(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, ResOrder, `SELECT `+gpCols+` WHERE true /*where*/ ORDER BY x.gp_date DESC, x.created_at DESC LIMIT 500`,
		map[string]string{"branch": "x.branch_id", "godown": "x.godown_id", "principal": "o.principal_id", "date": "x.gp_date", "vis": "x.godown_id"}, func(f *filter) error {
			if s := r.URL.Query().Get("status"); s != "" {
				f.add("x.status = ?", s)
			}
			if s := r.URL.Query().Get("order"); s != "" {
				id, err := uuid.Parse(s)
				if err != nil {
					return fieldErrors{"order": "Choose from the list."}
				}
				f.add("x.order_id = ?", id)
			}
			return nil
		})
}

func (h *Handler) getOrder(w http.ResponseWriter, r *http.Request) {
	h.detail(w, r, ResOrder, `SELECT `+orderCols+` WHERE x.id = $1`, func(q *req, tx pgx.Tx, id uuid.UUID, out map[string]any) error {
		ids, err := visibleList(q, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT `+gpCols+` WHERE x.order_id = $1 AND x.godown_id = ANY($2) ORDER BY x.gp_date, x.created_at`, id, ids)
		if err != nil {
			return err
		}
		out["gatePasses"], err = collect(rows)
		return err
	})
}

func (h *Handler) getGatePass(w http.ResponseWriter, r *http.Request) {
	h.detail(w, r, ResOrder, `SELECT `+gpCols+` WHERE x.id = $1`, func(q *req, tx pgx.Tx, id uuid.UUID, out map[string]any) error {
		g, _ := uuid.Parse(fmtVal(out["godownId"]))
		if err := mayWork(q, tx, g); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT id, lc_no AS no, to_char(lc_date, 'YYYY-MM-DD') AS date, quantity::text AS quantity, bags, invoice_no AS "invoiceNo",
			eway_bill_no AS "ewayBillNo", bill_id IS NOT NULL AS billed, cancelled_at IS NOT NULL AS cancelled, cancel_reason AS "cancelReason"
			FROM cnf_liftings WHERE gate_pass_id = $1 ORDER BY lc_date, created_at`, id)
		if err != nil {
			return err
		}
		if out["liftings"], err = collect(rows); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT id, ps_no AS no, to_char(ps_date, 'YYYY-MM-DD') AS date, quantity::text AS quantity, bags, loaded_by AS "loadedBy",
			cancelled_at IS NOT NULL AS cancelled, cancel_reason AS "cancelReason"
			FROM cnf_packing_slips WHERE gate_pass_id = $1 ORDER BY ps_date, created_at`, id)
		if err != nil {
			return err
		}
		out["packingSlips"], err = collect(rows)
		return err
	})
}

func fmtVal(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func collect(rows pgx.Rows) ([]map[string]any, error) {
	v, err := collectMaps(rows)
	if v == nil {
		v = []map[string]any{}
	}
	return v, err
}

// collectMaps reads rows as maps, ids as their text (pgx gives a uuid in a map as 16 bytes).
func collectMaps(rows pgx.Rows) ([]map[string]any, error) {
	v, err := pgx.CollectRows(rows, pgx.RowToMap)
	for _, m := range v {
		fixIDs(m)
	}
	return v, err
}

func oneMap(rows pgx.Rows) (map[string]any, error) {
	m, err := pgx.CollectExactlyOneRow(rows, pgx.RowToMap)
	fixIDs(m)
	return m, err
}

func fixIDs(m map[string]any) {
	for k, x := range m {
		if b, ok := x.([16]uint8); ok {
			m[k] = uuid.UUID(b).String()
		}
	}
}

func (h *Handler) detail(w http.ResponseWriter, r *http.Request, res, sql string, more func(*req, pgx.Tx, uuid.UUID, map[string]any) error) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var out map[string]any
	err = h.tx(q, res, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, sql, id)
		if err != nil {
			return err
		}
		out, err = oneMap(rows)
		if err != nil {
			return err
		}
		return more(q, tx, id, out)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) listAdjustments(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, ResStock, `SELECT x.id, x.adj_no AS "adjNo", to_char(x.adj_date, 'YYYY-MM-DD') AS "adjDate", x.branch_id AS "branchId", g.name AS godown,
		p.name AS principal, pr.name AS product, x.side, x.kind, x.quantity::text AS quantity, x.bags, x.reason, u.full_name AS "approvedBy",
		x.cancelled_at IS NOT NULL AS cancelled, x.cancel_reason AS "cancelReason"
		FROM cnf_adjustments x JOIN cnf_godowns g ON g.id = x.godown_id JOIN cnf_principals p ON p.id = x.principal_id JOIN cnf_products pr ON pr.id = x.product_id
		LEFT JOIN users u ON u.id = x.created_by
		WHERE true /*where*/ ORDER BY x.adj_date DESC, x.created_at DESC LIMIT 500`,
		map[string]string{"branch": "x.branch_id", "godown": "x.godown_id", "principal": "x.principal_id", "date": "x.adj_date", "vis": "x.godown_id"}, nil)
}

// stockStatement: each godown, principal and product as on a day: received, lifting certificates,
// packing slips, adjustments, the book and physical stock, and their difference.
func (h *Handler) stockStatement(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	on := today()
	if s := r.URL.Query().Get("on"); s != "" {
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			reply(w, r, fieldErrors{"on": "Give a date."})
			return
		}
		on = d
	}
	f := &filter{}
	f.add("s.company_id = ?", q.company)
	f.args = append(f.args, on) // $2 is the day
	if err := common(r, f, map[string]string{"branch": "s.branch_id", "godown": "s.godown_id", "principal": "s.principal_id"}); err != nil {
		reply(w, r, err)
		return
	}
	var out []map[string]any
	err := h.tx(q, ResStock, authz.View, func(tx pgx.Tx) error {
		ids, err := visibleList(q, tx)
		if err != nil {
			return err
		}
		f.add("s.godown_id = ANY(?)", ids)
		rows, err := tx.Query(q.ctx, `SELECT b.code AS branch, g.code AS "godownCode", g.name AS godown, p.name AS principal, pr.name AS product, pr.bag_kg::text AS "bagKg",
			s.received::text AS received, s.lifted::text AS lifted, s.packed::text AS packed, s.book_adj::text AS "bookAdj", s.phys_adj::text AS "physAdj",
			s.book::text AS book, s.physical::text AS physical, (s.physical - s.book)::text AS difference,
			s.received_bags AS "receivedBags", s.lifted_bags AS "liftedBags", s.packed_bags AS "packedBags", s.book_bags AS "bookBags", s.phys_bags AS "physBags"
			FROM (`+balanceUpTo("$2")+`) s JOIN branches b ON b.id = s.branch_id JOIN cnf_godowns g ON g.id = s.godown_id
			JOIN cnf_principals p ON p.id = s.principal_id JOIN cnf_products pr ON pr.id = s.product_id
			WHERE true`+f.where()+` ORDER BY b.code, g.code, p.code, pr.code`, f.args...)
		if err != nil {
			return err
		}
		out, err = collect(rows)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"on": on.Format("2006-01-02"), "lines": out})
}

// reconciliation is the book against physical tracing. Gate passes with a lifting certificate whose
// goods have not gone ("LC done, physical pending") and ones whose goods went with no certificate yet
// ("physical done, LC pending"), oldest first with their age; then each godown and product's
// difference, explained by those gate passes and by adjustments of one side only.
func (h *Handler) reconciliation(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f := &filter{}
	f.add("x.company_id = ?", q.company)
	if err := common(r, f, map[string]string{"branch": "x.branch_id", "godown": "x.godown_id", "principal": "o.principal_id"}); err != nil {
		reply(w, r, err)
		return
	}
	pending := r.URL.Query().Get("pending") // "", "physical" or "lc"
	out := map[string]any{}
	err := h.tx(q, ResStock, authz.View, func(tx pgx.Tx) error {
		ids, err := visibleList(q, tx)
		if err != nil {
			return err
		}
		f.add("x.godown_id = ANY(?)", ids)
		cond := `(t.lifted <> t.packed)`
		switch pending {
		case "physical":
			cond = `(t.lifted > t.packed)`
		case "lc":
			cond = `(t.packed > t.lifted)`
		}
		rows, err := tx.Query(q.ctx, `SELECT t.id, t."gpNo", t."gpDate", t.status, t."orderNo", t.principal, t.party, t.product, t.godown, t."truckNo",
			t.quantity::text AS quantity, t.lifted::text AS lifted, t.packed::text AS packed,
			CASE WHEN t.lifted > t.packed THEN 'physical' ELSE 'lc' END AS pending,
			abs(t.lifted - t.packed)::text AS difference,
			((now() AT TIME ZONE 'Asia/Kolkata')::date - t.gp_date) AS "ageDays",
			t."lastLc", t."lastPs"
			FROM (SELECT x.id, x.gp_no AS "gpNo", to_char(x.gp_date, 'YYYY-MM-DD') AS "gpDate", x.gp_date, x.status, o.order_no AS "orderNo", p.name AS principal,
			        pa.name AS party, pr.name AS product, g.name AS godown, x.truck_no AS "truckNo", x.quantity,
			        (SELECT COALESCE(sum(quantity), 0) FROM cnf_liftings WHERE gate_pass_id = x.id AND cancelled_at IS NULL) AS lifted,
			        (SELECT COALESCE(sum(quantity), 0) FROM cnf_packing_slips WHERE gate_pass_id = x.id AND cancelled_at IS NULL) AS packed,
			        (SELECT max(lc_no) FROM cnf_liftings WHERE gate_pass_id = x.id AND cancelled_at IS NULL) AS "lastLc",
			        (SELECT max(ps_no) FROM cnf_packing_slips WHERE gate_pass_id = x.id AND cancelled_at IS NULL) AS "lastPs"
			      FROM cnf_gate_passes x JOIN cnf_orders o ON o.id = x.order_id JOIN cnf_principals p ON p.id = o.principal_id
			      JOIN cnf_parties pa ON pa.id = o.party_id JOIN cnf_products pr ON pr.id = x.product_id JOIN cnf_godowns g ON g.id = x.godown_id
			      WHERE x.status <> 'cancelled'`+f.where()+`) t
			WHERE `+cond+` ORDER BY t.gp_date, t."gpNo"`, f.args...)
		if err != nil {
			return err
		}
		if out["gatePasses"], err = collect(rows); err != nil {
			return err
		}
		g := &filter{}
		g.add("s.company_id = ?", q.company)
		if err := common(r, g, map[string]string{"branch": "s.branch_id", "godown": "s.godown_id", "principal": "s.principal_id"}); err != nil {
			return err
		}
		g.add("s.godown_id = ANY(?)", ids)
		rows, err = tx.Query(q.ctx, `SELECT g.name AS godown, p.name AS principal, pr.name AS product,
			s.book::text AS book, s.physical::text AS physical, (s.physical - s.book)::text AS difference,
			(s.lifted - s.packed)::text AS "byGatePasses", (s.phys_adj - s.book_adj)::text AS "byAdjustments"
			FROM (`+balanceSQL+`) s JOIN cnf_godowns g ON g.id = s.godown_id JOIN cnf_principals p ON p.id = s.principal_id JOIN cnf_products pr ON pr.id = s.product_id
			WHERE (s.book <> 0 OR s.physical <> 0 OR s.lifted <> s.packed)`+g.where()+` ORDER BY g.code, p.code, pr.code`, g.args...)
		if err != nil {
			return err
		}
		out["stock"], err = collect(rows)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// register lists every warehouse voucher of a period, newest first: receipts, gate passes, lifting
// certificates, packing slips and adjustments, each with its number and quantity.
func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, ResStock, `SELECT x.kind, x.id, x.no, to_char(x.day, 'YYYY-MM-DD') AS day, x.quantity, x.detail, x.cancelled FROM (
		SELECT x.company_id, x.branch_id, x.godown_id, 'Stock receipt' AS kind, x.id, x.receipt_no AS no, x.receipt_date AS day, x.quantity::text AS quantity,
		       p.name || ' / ' || pr.name AS detail, x.cancelled_at IS NOT NULL AS cancelled
		  FROM cnf_receipts x JOIN cnf_principals p ON p.id = x.principal_id JOIN cnf_products pr ON pr.id = x.product_id
		UNION ALL
		SELECT x.company_id, x.branch_id, x.godown_id, 'Gate pass', x.id, x.gp_no, x.gp_date, x.quantity::text, o.order_no || ', truck ' || x.truck_no, x.status = 'cancelled'
		  FROM cnf_gate_passes x JOIN cnf_orders o ON o.id = x.order_id
		UNION ALL
		SELECT x.company_id, x.branch_id, gp.godown_id, 'Lifting certificate', x.id, x.lc_no, x.lc_date, x.quantity::text, gp.gp_no, x.cancelled_at IS NOT NULL
		  FROM cnf_liftings x JOIN cnf_gate_passes gp ON gp.id = x.gate_pass_id
		UNION ALL
		SELECT x.company_id, x.branch_id, gp.godown_id, 'Packing slip', x.id, x.ps_no, x.ps_date, x.quantity::text, gp.gp_no, x.cancelled_at IS NOT NULL
		  FROM cnf_packing_slips x JOIN cnf_gate_passes gp ON gp.id = x.gate_pass_id
		UNION ALL
		SELECT x.company_id, x.branch_id, x.godown_id, 'Stock adjustment', x.id, x.adj_no, x.adj_date, x.quantity::text, x.side || ' ' || x.kind || ': ' || x.reason, x.cancelled_at IS NOT NULL
		  FROM cnf_adjustments x
	) x WHERE true /*where*/ ORDER BY x.day DESC, x.no DESC LIMIT 1000`,
		map[string]string{"branch": "x.branch_id", "godown": "x.godown_id", "date": "x.day", "vis": "x.godown_id"}, nil)
}

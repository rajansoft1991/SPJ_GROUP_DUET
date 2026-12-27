package pump

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// dsr is the Daily Stock Register of a branch's tanks: for each pump day and tank, the opening dip
// (the last dip of an earlier day), the litres tanker receipts put in, the meter, the testing returned
// to the tank, the litres closed shifts sold from it, the book closing (opening + receipts − sales),
// the closing dip (the day's last dip) and the variation (closing dip − book), with totals per tank.
// Dips that were rejected are left out; a day closes only once its dips and receipts are checked.
func (h *Handler) dsr(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	f := fieldErrors{}
	branch, err := uuid.Parse(v.Get("branch"))
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	from, err1 := time.Parse("2006-01-02", v.Get("from"))
	to, err2 := time.Parse("2006-01-02", v.Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.After(tax.Today()) || to.Sub(from) > 92*24*time.Hour {
		f["to"] = "Choose dates up to today, at most three months apart."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	type row struct {
		Day        string  `json:"day"`
		DayStatus  string  `json:"dayStatus"`
		Tank       string  `json:"tank"`
		Product    string  `json:"product"`
		Opening    *string `json:"opening"`
		Receipts   string  `json:"receipts"`
		Meter      string  `json:"meter"`
		Testing    string  `json:"testing"`
		Sales      string  `json:"sales"`
		Book       *string `json:"book"`
		Closing    *string `json:"closing"`
		Variation  *string `json:"variation"`
		VariationP *string `json:"variationPct"` // of the day's sales
		LimitPct   *string `json:"limitPct"`     // the loss the branch allows for the product
		Beyond     bool    `json:"beyond"`       // a loss beyond it
	}
	type total struct {
		Tank       string  `json:"tank"`
		Product    string  `json:"product"`
		Receipts   string  `json:"receipts"`
		Sales      string  `json:"sales"`
		Testing    string  `json:"testing"`
		Variation  string  `json:"variation"`
		VariationP *string `json:"variationPct"`
		Beyond     bool    `json:"beyond"`
	}
	out := struct {
		Rows   []row   `json:"rows"`
		Totals []total `json:"totals"`
	}{Rows: []row{}, Totals: []total{}}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		type tot struct {
			product                            string
			receipts, sales, testing, variance int64
			limit                              *int64
			varSales                           int64 // sales of the days with a variation
		}
		totals := map[string]*tot{}
		var order []string
		fx := func(v int64) string { return signed(v) }
		pct := func(v, base int64) *string {
			if base == 0 {
				return nil
			}
			s := signed(tax.MulDiv(v, 100000, 1, base)) // thousandths of a percent → shown with 3 decimals
			return &s
		}
		rows, err := tx.Query(q.ctx, `
			SELECT d.day::text, d.status, t.code, i.name,
			       (SELECT (p.measured * 1000)::bigint FROM pump_dips p WHERE p.tank_id = t.id AND p.status <> 'rejected'
			         AND (p.measured_at AT TIME ZONE 'Asia/Kolkata')::date < d.day ORDER BY p.measured_at DESC LIMIT 1),
			       (SELECT COALESCE(sum(CASE WHEN r.status = 'rejected' THEN r.billed ELSE r.dip_after - r.dip_before END), 0) * 1000 FROM pump_receipts r
			         WHERE r.tank_id = t.id AND (r.received_at AT TIME ZONE 'Asia/Kolkata')::date = d.day)::bigint,
			       (SELECT COALESCE(sum(rd.closing - rd.opening + rd.jump), 0) * 1000 FROM pump_readings rd JOIN pump_shifts s ON s.id = rd.shift_id
			         WHERE s.day_id = d.id AND s.status = 'closed' AND rd.tank_id = t.id)::bigint,
			       (SELECT COALESCE(sum(rd.testing), 0) * 1000 FROM pump_readings rd JOIN pump_shifts s ON s.id = rd.shift_id
			         WHERE s.day_id = d.id AND s.status = 'closed' AND rd.tank_id = t.id)::bigint,
			       (SELECT COALESCE(sum(a.litres), 0) * 1000 FROM pump_tank_allocations a JOIN pump_shifts s ON s.id = a.shift_id
			         WHERE s.day_id = d.id AND s.status = 'closed' AND a.tank_id = t.id)::bigint,
			       (SELECT (p.measured * 1000)::bigint FROM pump_dips p WHERE p.tank_id = t.id AND p.status <> 'rejected'
			         AND (p.measured_at AT TIME ZONE 'Asia/Kolkata')::date = d.day ORDER BY p.measured_at DESC LIMIT 1),
			       (SELECT (l.pct * 100)::bigint FROM pump_loss_limits l WHERE l.branch_id = d.branch_id AND l.item_id = t.item_id)
			  FROM pump_days d JOIN pump_tanks t ON t.branch_id = d.branch_id JOIN items i ON i.id = t.item_id
			 WHERE d.branch_id = $1 AND d.day BETWEEN $2 AND $3
			 ORDER BY d.day, t.code`, branch, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x row
			var opening, closing, limit *int64
			var receipts, meter, testing, sales int64
			if err := rows.Scan(&x.Day, &x.DayStatus, &x.Tank, &x.Product, &opening, &receipts, &meter, &testing, &sales, &closing, &limit); err != nil {
				return err
			}
			x.Receipts, x.Meter, x.Testing, x.Sales = fx(receipts), fx(meter), fx(testing), fx(sales)
			t := totals[x.Tank]
			if t == nil {
				t = &tot{product: x.Product}
				totals[x.Tank] = t
				order = append(order, x.Tank)
			}
			t.receipts += receipts
			t.sales += sales
			t.testing += testing
			if opening != nil {
				o, b := fx(*opening), *opening+receipts-sales
				bs := fx(b)
				x.Opening, x.Book = &o, &bs
				if closing != nil {
					v := *closing - b
					vs := fx(v)
					x.Variation, x.VariationP = &vs, pct(v, sales)
					t.variance += v
					t.varSales += sales
					// a loss beyond the allowed percent of the day's sales
					if limit != nil && v < 0 && -v*10000 > *limit*sales {
						x.Beyond = true
					}
				}
			}
			if closing != nil {
				c := fx(*closing)
				x.Closing = &c
			}
			if limit != nil {
				l := tax.FormatFixed(*limit, 2)
				x.LimitPct = &l
				t.limit = limit
			}
			out.Rows = append(out.Rows, x)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, code := range order {
			t := totals[code]
			out.Totals = append(out.Totals, total{Tank: code, Product: t.product, Receipts: fx(t.receipts), Sales: fx(t.sales), Testing: fx(t.testing),
				Variation: fx(t.variance), VariationP: pct(t.variance, t.varSales),
				Beyond: t.limit != nil && t.variance < 0 && -t.variance*10000 > *t.limit*t.varSales})
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if wantsFile(r) {
		rows := [][]string{{"Day", "Tank", "Product", "Opening dip", "Receipts", "Meter", "Testing", "Sales", "Book", "Closing dip", "Variation", "Variation %", "Allowed %", "Beyond"}}
		for _, x := range out.Rows {
			beyond := ""
			if x.Beyond {
				beyond = "Beyond"
			}
			rows = append(rows, []string{x.Day, x.Tank, x.Product, orDash(x.Opening), x.Receipts, x.Meter, x.Testing, x.Sales, orDash(x.Book), orDash(x.Closing),
				orDash(x.Variation), orDash(x.VariationP), orDash(x.LimitPct), beyond})
		}
		for _, x := range out.Totals {
			rows = append(rows, []string{"Total", x.Tank, x.Product, "", x.Receipts, "", x.Testing, x.Sales, "", "", x.Variation, orDash(x.VariationP), "", ""})
		}
		sendCSV(w, "dsr-"+r.URL.Query().Get("from")+"-to-"+r.URL.Query().Get("to")+".csv", rows)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

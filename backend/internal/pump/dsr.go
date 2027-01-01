package pump

import (
	"errors"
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
		DayID      string  `json:"dayId"` // opens the day's closing and the vouchers it posted
		Tank       string  `json:"tank"`
		Product    string  `json:"product"`
		Opening    *string `json:"opening"`
		Receipts   string  `json:"receipts"`
		Meter      string  `json:"meter"`
		Testing    string  `json:"testing"`
		Sales      string  `json:"sales"`
		TestingNet string  `json:"testingTransfer"` // testing fuel returned into the tank from other tanks, less its own returned to others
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
		// Each day and tank: the tank's book comes from the one calculation the tank book and the
		// stock check use (tankFlow): its last accepted dip before the day, carried to the day's start
		// and through the day by receipts, sales and testing fuel returned between tanks. A dip still
		// waiting for its check opens nothing.
		rows, err := tx.Query(q.ctx, `
			SELECT d.day, d.status, d.id::text, t.id, t.code, i.name,
			       (SELECT COALESCE(sum(rd.closing - rd.opening + rd.jump), 0) * 1000 FROM pump_readings rd JOIN pump_shifts s ON s.id = rd.shift_id
			         WHERE s.day_id = d.id AND s.status IN ('closed', 'correction', 'recovery') AND rd.tank_id = t.id)::bigint,
			       (SELECT COALESCE(sum(rd.testing), 0) * 1000 FROM pump_readings rd JOIN pump_shifts s ON s.id = rd.shift_id
			         WHERE s.day_id = d.id AND s.status IN ('closed', 'correction', 'recovery') AND rd.tank_id = t.id)::bigint,
			       (SELECT (l.pct * 100)::bigint FROM pump_loss_limits l WHERE l.branch_id = d.branch_id AND l.item_id = t.item_id)
			  FROM pump_days d JOIN pump_tanks t ON t.branch_id = d.branch_id JOIN items i ON i.id = t.item_id
			 WHERE d.branch_id = $1 AND d.day BETWEEN $2 AND $3
			 ORDER BY d.day, t.code`, branch, from, to)
		if err != nil {
			return err
		}
		type dayTank struct {
			day                time.Time
			status, code, name string
			dayID              string
			tank               uuid.UUID
			meter, testing     int64
			limit              *int64
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (dayTank, error) {
			var x dayTank
			return x, r.Scan(&x.day, &x.status, &x.dayID, &x.tank, &x.code, &x.name, &x.meter, &x.testing, &x.limit)
		})
		if err != nil {
			return err
		}
		for _, dt := range list {
			start := time.Date(dt.day.Year(), dt.day.Month(), dt.day.Day(), 0, 0, 0, 0, india)
			end := start.Add(24 * time.Hour)
			x := row{Day: dt.day.Format("2006-01-02"), DayStatus: dt.status, DayID: dt.dayID, Tank: dt.code, Product: dt.name, Meter: fx(dt.meter), Testing: fx(dt.testing)}
			// The closing dip: the day's last dip that is not rejected (a waiting one is a reading too).
			var closeAt *time.Time
			var closing *int64
			if err := tx.QueryRow(q.ctx, `SELECT measured_at, (measured * 1000)::bigint FROM pump_dips WHERE tank_id = $1 AND status <> 'rejected'
				AND measured_at >= $2 AND measured_at < $3 ORDER BY measured_at DESC LIMIT 1`, dt.tank, start, end).Scan(&closeAt, &closing); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			upTo := end
			if closeAt != nil {
				upTo = *closeAt
			}
			day, err := tankFlow(q, tx, dt.tank, &start, upTo)
			if err != nil {
				return err
			}
			x.Receipts, x.Sales, x.TestingNet = fx(day.receipts), fx(day.sales), fx(day.testingIn-day.testingOut)
			t := totals[x.Tank]
			if t == nil {
				t = &tot{product: x.Product}
				totals[x.Tank] = t
				order = append(order, x.Tank)
			}
			t.receipts += day.receipts
			t.sales += day.sales
			t.testing += dt.testing
			opening, err := tankBookAt(q, tx, dt.tank, start)
			if err != nil {
				return err
			}
			if opening != nil {
				o, b := fx(*opening), *opening+day.net()
				bs := fx(b)
				x.Opening, x.Book = &o, &bs
				if closing != nil {
					v := *closing - b
					vs := fx(v)
					x.Variation, x.VariationP = &vs, pct(v, day.sales)
					t.variance += v
					t.varSales += day.sales
					if dt.limit != nil && v < 0 && -v*10000 > *dt.limit*day.sales {
						x.Beyond = true
					}
				}
			}
			if closing != nil {
				c := fx(*closing)
				x.Closing = &c
			}
			if dt.limit != nil {
				l := tax.FormatFixed(*dt.limit, 2)
				x.LimitPct = &l
				t.limit = dt.limit
			}
			out.Rows = append(out.Rows, x)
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
		rows := [][]string{{"Day", "Tank", "Product", "Opening", "Receipts", "Meter", "Testing", "Testing between tanks", "Sales", "Book", "Closing dip", "Variation", "Variation %", "Allowed %", "Beyond"}}
		for _, x := range out.Rows {
			beyond := ""
			if x.Beyond {
				beyond = "Beyond"
			}
			rows = append(rows, []string{x.Day, x.Tank, x.Product, orDash(x.Opening), x.Receipts, x.Meter, x.Testing, x.TestingNet, x.Sales, orDash(x.Book), orDash(x.Closing),
				orDash(x.Variation), orDash(x.VariationP), orDash(x.LimitPct), beyond})
		}
		for _, x := range out.Totals {
			rows = append(rows, []string{"Total", x.Tank, x.Product, "", x.Receipts, "", x.Testing, "", x.Sales, "", "", x.Variation, orDash(x.VariationP), "", ""})
		}
		sendCSV(w, "dsr-"+r.URL.Query().Get("from")+"-to-"+r.URL.Query().Get("to")+".csv", rows)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// stockCheck sets, for each fuel at a branch, the shared stock (what the books hold) against the
// tanks: each tank's last accepted dip carried forward by what came in and went out since. The two
// agree when every movement reached both; a difference points to a dip, receipt or shift that did
// not. Shifts still open count in neither yet.
func (h *Handler) stockCheck(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type tankLine struct {
		Tank    string     `json:"tank"`
		LastDip *string    `json:"lastDip"` // its last accepted dip
		DipAt   *time.Time `json:"dipAt"`
		Since   string     `json:"since"` // came in less went out since that dip
		Book    *string    `json:"book"`  // where the tank stands now; none before its first dip
	}
	type itemLine struct {
		ItemID     uuid.UUID  `json:"itemId"`
		Item       string     `json:"item"`
		Stock      string     `json:"stock"`      // the shared stock at the branch
		Tanks      string     `json:"tanks"`      // the tanks' books together
		Difference *string    `json:"difference"` // stock less tanks; none while a tank has no dip
		OpenShifts int        `json:"openShifts"`
		Lines      []tankLine `json:"lines"`
	}
	out := []itemLine{}
	q := begin(r)
	if !q.branchAllowed(ResDip, authz.View, branch) {
		reply(w, r, errNoAccess)
		return
	}
	err = h.tx(q, ResDip, authz.View, func(tx pgx.Tx) error {
		var open int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE d.branch_id = $1 AND s.status = 'open'`, branch).Scan(&open); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT t.id, t.code, t.item_id, i.name,
			       (SELECT (sum(m.qty) * 1000)::bigint FROM stock_moves m WHERE m.item_id = t.item_id AND m.branch_id = t.branch_id),
			       d.measured_at, (d.measured * 1000)::bigint
			  FROM pump_tanks t JOIN items i ON i.id = t.item_id
			  LEFT JOIN LATERAL (SELECT measured_at, measured FROM pump_dips WHERE tank_id = t.id AND status IN ('matched', 'approved') ORDER BY measured_at DESC LIMIT 1) d ON true
			 WHERE t.branch_id = $1 AND t.is_active ORDER BY i.name, t.code`, branch)
		if err != nil {
			return err
		}
		type raw struct {
			tank, item  uuid.UUID
			code, name  string
			stock, last *int64
			at          *time.Time
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (raw, error) {
			var x raw
			return x, r.Scan(&x.tank, &x.code, &x.item, &x.name, &x.stock, &x.at, &x.last)
		})
		if err != nil {
			return err
		}
		idx := map[uuid.UUID]int{}
		tanks := map[uuid.UUID]int64{}
		complete := map[uuid.UUID]bool{}
		now := time.Now()
		for _, x := range list {
			i, ok := idx[x.item]
			if !ok {
				var st int64
				if x.stock != nil {
					st = *x.stock
				}
				out = append(out, itemLine{ItemID: x.item, Item: x.name, Stock: tax.FormatFixed(st, tax.ScaleQty), OpenShifts: open, Lines: []tankLine{}})
				i = len(out) - 1
				idx[x.item] = i
				complete[x.item] = true
			}
			line := tankLine{Tank: x.code, DipAt: x.at}
			if x.last == nil {
				complete[x.item] = false
				line.Since = "0"
			} else {
				moved, err := tankMoved(q, tx, x.tank, x.at, now)
				if err != nil {
					return err
				}
				book := *x.last + moved
				tanks[x.item] += book
				l, b := tax.FormatFixed(*x.last, tax.ScaleQty), tax.FormatFixed(book, tax.ScaleQty)
				line.LastDip, line.Since, line.Book = &l, tax.FormatFixed(moved, tax.ScaleQty), &b
			}
			out[i].Lines = append(out[i].Lines, line)
		}
		for id, i := range idx {
			out[i].Tanks = tax.FormatFixed(tanks[id], tax.ScaleQty)
			if complete[id] {
				st, _ := tax.ParseFixed(out[i].Stock, tax.ScaleQty)
				d := tax.FormatFixed(st-tanks[id], tax.ScaleQty)
				out[i].Difference = &d
			}
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// india is the clock pump days run on.
var india = time.FixedZone("IST", 5*3600+1800)

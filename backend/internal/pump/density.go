package pump

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// ---------- Daily density register ----------

// recordDensity records a tank's density for a day: the density observed with its temperature, and
// the density at 15 °C read from the conversion table. One record a tank a day.
func (h *Handler) recordDensity(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TankID      string  `json:"tankId"`
		Day         string  `json:"day"`
		Observed    tax.Dec `json:"observed"`
		Temperature tax.Dec `json:"temperature"`
		At15        tax.Dec `json:"at15"`
		Note        string  `json:"note"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	tank, err := uuid.Parse(in.TankID)
	if err != nil {
		f["tankId"] = "Choose a tank."
	}
	day, err := time.Parse("2006-01-02", in.Day)
	if err != nil || day.After(tax.Today()) {
		f["day"] = "Give the day, not later than today."
	}
	density := func(d tax.Dec, key string) int64 {
		v, err := tax.ParseFixed(string(d), 1)
		if err != nil || v < 6000 || v > 10000 {
			f[key] = "Give the density in kg/m³ with up to 1 decimal, for example 832.5."
		}
		return v
	}
	observed, at15 := density(in.Observed, "observed"), density(in.At15, "at15")
	temp, err := tax.ParseFixed(string(in.Temperature), 1)
	if err != nil || temp < -100 || temp > 600 {
		f["temperature"] = "Give the temperature in °C with up to 1 decimal."
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > 200 {
		f["note"] = "Use up to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out struct {
		ID      uuid.UUID `json:"id"`
		Challan *string   `json:"challan"` // the density on the tank's last tanker receipt
		Off     bool      `json:"off"`     // more than 3 kg/m³ from it
	}
	err = h.tx(q, ResDip, authz.Create, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM pump_tanks WHERE id = $1 AND is_active`, tank).Scan(&branch); err != nil {
			return fieldErrors{"tankId": "Choose an active tank."}
		}
		var challan *int64
		if err := tx.QueryRow(q.ctx, `SELECT (density_challan * 10)::bigint FROM pump_receipts WHERE tank_id = $1 AND status <> 'rejected'
			AND (received_at AT TIME ZONE 'Asia/Kolkata')::date <= $2 ORDER BY received_at DESC LIMIT 1`, tank, day).Scan(&challan); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if challan != nil {
			c := tax.FormatFixed(*challan, 1)
			out.Challan = &c
			gap := at15 - *challan
			if gap < 0 {
				gap = -gap
			}
			out.Off = gap > densityTolerance
		}
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `SAVEPOINT pump_density`); err != nil {
			return err
		}
		_, err := tx.Exec(q.ctx, `INSERT INTO pump_densities (id, company_id, branch_id, tank_id, day, observed, temperature, at15, off_challan, note, recorded_by)
			VALUES ($1, $2, $3, $4, $5, $6::numeric / 10, $7::numeric / 10, $8::numeric / 10, $9, NULLIF($10, ''), $11)`,
			out.ID, q.company, branch, tank, day, observed, temp, at15, out.Off, note, q.p.UserID)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			if _, err := tx.Exec(q.ctx, `ROLLBACK TO SAVEPOINT pump_density`); err != nil {
				return err
			}
			return fieldErrors{"day": "This tank's density for that day is already recorded."}
		}
		if err != nil {
			return err
		}
		q.audit(tx, "density_recorded", "pump_tank", tank.String(), map[string]any{"day": in.Day, "at15": tax.FormatFixed(at15, 1), "offChallan": out.Off})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// listDensities lists a branch's density register for dates, newest first.
func (h *Handler) listDensities(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	f := fieldErrors{}
	branch, err := uuid.Parse(v.Get("branch"))
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	from, err1 := time.Parse("2006-01-02", v.Get("from"))
	to, err2 := time.Parse("2006-01-02", v.Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		f["to"] = "Choose dates at most a year apart."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	type row struct {
		Day         string  `json:"day"`
		Tank        string  `json:"tank"`
		Product     string  `json:"product"`
		Observed    string  `json:"observed"`
		Temperature string  `json:"temperature"`
		At15        string  `json:"at15"`
		Off         bool    `json:"off"`
		Note        *string `json:"note"`
		By          *string `json:"by"`
	}
	q := begin(r)
	out := []row{}
	err = h.tx(q, ResDip, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT d.day::text, t.code, i.name, d.observed::text, d.temperature::text, d.at15::text, d.off_challan, d.note, u.full_name
			  FROM pump_densities d JOIN pump_tanks t ON t.id = d.tank_id JOIN items i ON i.id = t.item_id LEFT JOIN users u ON u.id = d.recorded_by
			 WHERE d.branch_id = $1 AND d.day BETWEEN $2 AND $3 ORDER BY d.day DESC, t.code`, branch, from, to)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.Day, &x.Tank, &x.Product, &x.Observed, &x.Temperature, &x.At15, &x.Off, &x.Note, &x.By)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// trips lists a Fuel On Call branch's closed trips for dates: driver, km run, deliveries and litres.
func (h *Handler) trips(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	f := fieldErrors{}
	branch, err := uuid.Parse(v.Get("branch"))
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	from, err1 := time.Parse("2006-01-02", v.Get("from"))
	to, err2 := time.Parse("2006-01-02", v.Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		f["to"] = "Choose dates at most a year apart."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	type row struct {
		ShiftID    uuid.UUID `json:"shiftId"`
		Day        string    `json:"day"`
		Shift      int       `json:"shift"`
		Driver     string    `json:"driver"`
		Helper     *string   `json:"helper"`
		KmStart    string    `json:"kmStart"`
		KmEnd      *string   `json:"kmEnd"`
		Km         *string   `json:"km"`
		Deliveries int       `json:"deliveries"`
		Litres     string    `json:"litres"`
	}
	q := begin(r)
	out := []row{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT s.id, d.day::text, s.shift_no, t.driver, t.helper, t.km_start::text, t.km_end::text, (t.km_end - t.km_start)::text,
			       (SELECT count(*) FROM pump_credit_slips c WHERE c.shift_id = s.id)::int,
			       (SELECT trim_scale(COALESCE(sum(c.litres), 0))::text FROM pump_credit_slips c WHERE c.shift_id = s.id)
			  FROM pump_trips t JOIN pump_shifts s ON s.id = t.shift_id JOIN pump_days d ON d.id = s.day_id
			 WHERE s.branch_id = $1 AND s.status IN ('closed', 'correction') AND d.day BETWEEN $2 AND $3 ORDER BY d.day, s.shift_no`, branch, from, to)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ShiftID, &x.Day, &x.Shift, &x.Driver, &x.Helper, &x.KmStart, &x.KmEnd, &x.Km, &x.Deliveries, &x.Litres)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// route lists a Fuel On Call trip's pinned deliveries in the order they were made, with the straight
// distance from the one before (the first from the bowser's previous pin is not known).
func (h *Handler) route(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(r.URL.Query().Get("shift"))
	if err != nil {
		reply(w, r, fieldErrors{"shift": "Choose a trip."})
		return
	}
	type stop struct {
		SlipNo    string    `json:"slipNo"`
		Customer  string    `json:"customer"`
		Site      *string   `json:"site"`
		Litres    string    `json:"litres"`
		Latitude  string    `json:"latitude"`
		Longitude string    `json:"longitude"`
		PinnedAt  time.Time `json:"pinnedAt"`
		FromLast  *string   `json:"kmFromLast"`
	}
	q := begin(r)
	out := struct {
		Stops    []stop `json:"stops"`
		Unpinned int    `json:"unpinned"`
		Km       string `json:"km"` // the straight distance stop to stop
	}{Stops: []stop{}}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM pump_credit_slips WHERE shift_id = $1 AND latitude IS NULL`, shift).Scan(&out.Unpinned); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT s.slip_no, c.name, s.site, trim_scale(s.litres)::text, s.latitude::text, s.longitude::text, s.pinned_at
			FROM pump_credit_slips s JOIN customers c ON c.id = s.customer_id WHERE s.shift_id = $1 AND s.latitude IS NOT NULL ORDER BY s.pinned_at, s.slip_no`, shift)
		if err != nil {
			return err
		}
		out.Stops, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (stop, error) {
			var x stop
			return x, r.Scan(&x.SlipNo, &x.Customer, &x.Site, &x.Litres, &x.Latitude, &x.Longitude, &x.PinnedAt)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	var total float64
	for i := 1; i < len(out.Stops); i++ {
		d := haversineKm(out.Stops[i-1].Latitude, out.Stops[i-1].Longitude, out.Stops[i].Latitude, out.Stops[i].Longitude)
		total += d
		s := strconv.FormatFloat(d, 'f', 1, 64)
		out.Stops[i].FromLast = &s
	}
	out.Km = strconv.FormatFloat(total, 'f', 1, 64)
	httpx.JSON(w, http.StatusOK, out)
}

// haversineKm is the straight distance in km between two points given as decimal degrees.
func haversineKm(lat1, lng1, lat2, lng2 string) float64 {
	p := func(s string) float64 { f, _ := strconv.ParseFloat(s, 64); return f * math.Pi / 180 }
	a1, o1, a2, o2 := p(lat1), p(lng1), p(lat2), p(lng2)
	h := math.Pow(math.Sin((a2-a1)/2), 2) + math.Cos(a1)*math.Cos(a2)*math.Pow(math.Sin((o2-o1)/2), 2)
	return 2 * 6371.0088 * math.Asin(math.Sqrt(h))
}

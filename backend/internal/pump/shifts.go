package pump

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// shiftStateName is a shift's state as every screen and register shows it: Open, Closed, Correction,
// Reclosed (closed again after a correction round) or Reversed.
func shiftStateName(status string, round int) string {
	if status == "closed" && round > 0 {
		return "Reclosed"
	}
	return map[string]string{"open": "Open", "closed": "Closed", "correction": "Correction", "reversed": "Reversed", "recovery": "Recovery required"}[status]
}

// readingAmountSQL is a nozzle reading's sale amount, the one authoritative calculation used by the
// shift, the Shift Sale Records register, the MIS and exports: the net litres at the rate in force when
// the shift opened, plus, for each rate change inside the shift, the litres after its meter reading at
// the difference from the rate before it. It reads a pump_readings row as r and its shift as s, with
// pr the rate in force when the shift opened (a LATERAL join on pump_rates).
const readingAmountSQL = `round(CASE WHEN r.closing IS NULL THEN 0 ELSE (r.closing - r.opening + r.jump - r.testing) * COALESCE(pr.rate, 0)
	+ COALESCE((SELECT sum(GREATEST(r.closing - GREATEST(r.opening, rr.reading), 0) * (p1.rate - (SELECT p0.rate FROM pump_rates p0 WHERE p0.branch_id = p1.branch_id
	    AND p0.item_id = p1.item_id AND p0.effective_from < p1.effective_from ORDER BY p0.effective_from DESC LIMIT 1)))
	   FROM pump_rate_readings rr JOIN pump_rates p1 ON p1.id = rr.rate_id WHERE rr.shift_id = r.shift_id AND rr.nozzle_id = r.nozzle_id), 0) END, 2)`

// openingRateSQL joins pr, the rate of a reading's product in force when its shift opened.
const openingRateSQL = `LEFT JOIN LATERAL (SELECT x.rate FROM pump_rates x WHERE x.branch_id = s.branch_id AND x.item_id = r.item_id AND x.effective_from <= s.opened_at
	ORDER BY x.effective_from DESC LIMIT 1) pr ON true`

// openShift starts the next shift of an open day. Each active nozzle gets a reading row that starts
// where its last closed reading ended, from the tank it draws from now.
func (h *Handler) openShift(w http.ResponseWriter, r *http.Request) {
	day, err := uuid.Parse(chi.URLParam(r, "dayID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		OpeningCash  tax.Dec            `json:"openingCash"`
		Openings     map[string]tax.Dec `json:"openings"`     // nozzle id -> first meter reading, for a nozzle never read before
		SupervisorID string             `json:"supervisorId"` // the shift supervisor in charge (an employee); needed on a day with Day Start
		StartTime    string             `json:"startTime"`    // HH:MM; empty: now
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	cash := int64(0)
	if in.OpeningCash != "" {
		cash = money(in.OpeningCash, f, "openingCash")
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var id uuid.UUID
	err = h.tx(q, ResShift, authz.Create, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status FROM pump_days WHERE id = $1 FOR UPDATE`, day).Scan(&branch, &status); err != nil {
			return err
		}
		if status == "correction" {
			return problem(http.StatusConflict, "day_in_correction", "This day is open for correction: correct its shifts; it opens no new shift.")
		}
		if status != "open" {
			return problem(http.StatusConflict, "day_closed", "This day is closed.")
		}
		// A shift needing recovery does not stop the next one (Rajan, 1 Jan 2027, FPR-12): its meters are
		// physical, so the next shift's opening meters follow its readings, and its money waits for
		// recovery. Only a shift that can still close (open, or a correction that can reclose) is open.
		var open, next int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FILTER (WHERE status = 'open'), COALESCE(max(shift_no), 0) + 1 FROM pump_shifts WHERE day_id = $1`, day).Scan(&open, &next); err != nil {
			return err
		}
		if n, err := closableCorrections(q, tx, day); err != nil {
			return err
		} else {
			open += n
		}
		if open > 0 {
			return problem(http.StatusConflict, "shift_open", "Close the open shift of this day first.")
		}
		var planned *int
		if err := tx.QueryRow(q.ctx, `SELECT shifts_planned FROM pump_days WHERE id = $1`, day).Scan(&planned); err != nil {
			return err
		}
		if planned != nil && next > *planned {
			return problem(http.StatusConflict, "shift_limit", fmt.Sprintf("This day runs %d shift(s) by its Day Start; change the count there to open another.", *planned))
		}
		// Shift header: reference (the day's, with the shift number), supervisor, start time.
		var dayRefNo *string
		var dayDate time.Time
		var dayStart, dayEnd *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT ref_no, day, start_at, end_at FROM pump_days WHERE id = $1`, day).Scan(&dayRefNo, &dayDate, &dayStart, &dayEnd); err != nil {
			return err
		}
		var sup *uuid.UUID
		startAt := time.Now()
		var shiftRef *string
		if dayRefNo != nil {
			hf := fieldErrors{}
			if s, err := uuid.Parse(in.SupervisorID); err != nil {
				hf["supervisorId"] = "Choose the shift supervisor in charge."
			} else {
				var ok bool
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id = $1 AND company_id = $2 AND joining_date <= $3 AND (leaving_date IS NULL OR leaving_date >= $3))`,
					s, q.company, dayDate).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					hf["supervisorId"] = "Choose an employee of this company working on the EOD date."
				}
				sup = &s
			}
			var prevEnd *time.Time
			if err := tx.QueryRow(q.ctx, `SELECT max(COALESCE(end_at, closed_at)) FROM pump_shifts WHERE day_id = $1 AND status IN ('closed', 'correction', 'recovery')`, day).Scan(&prevEnd); err != nil {
				return err
			}
			// The day's first shift starts with the day (06:00:00); a later one exactly where the one before
			// ended (a shift's end is excluded from it and is the next shift's start).
			// A blank start follows on without a gap: the first shift at the day's start, a later one at
			// the previous shift's end (never the clock now, which would leave time no shift covers).
			var follows *time.Time
			fromDay := false
			if next == 1 && dayStart != nil {
				follows, fromDay = dayStart, true
			} else if prevEnd != nil {
				follows = prevEnd
			} else if dayStart != nil {
				follows, fromDay = dayStart, true
			}
			if follows != nil {
				startAt = *follows
			}
			if t := strings.TrimSpace(in.StartTime); t != "" {
				base := time.Date(dayDate.Year(), dayDate.Month(), dayDate.Day(), 0, 0, 0, 0, istZone)
				if dayStart != nil {
					base = *dayStart
				}
				if from := clockAfter(dayDate, t, base, false, hf, "startTime"); from != nil {
					if dayStart != nil && dayEnd != nil && !from.Before(*dayEnd) {
						hf["startTime"] = "The shift starts inside the day's hours (" + dayStart.In(istZone).Format("15:04:05") + " to " + dayEnd.In(istZone).Format("15:04:05") + ")."
					}
					startAt = *from
				}
				where := "previous shift ended"
				if fromDay {
					where = "day starts"
				}
				switch {
				case prevEnd != nil && startAt.Before(*prevEnd):
					hf["startTime"] = "The previous shift ended at " + prevEnd.In(istZone).Format("15:04:05") + "; shifts do not overlap."
				case follows != nil && startAt.Sub(*follows) > 2*time.Second:
					hf["startTime"] = "Start this shift at " + follows.In(istZone).Format("15:04:05") + ", where the " + where + "; a gap leaves time no shift covers."
				}
			}
			if len(hf) > 0 {
				return hf
			}
			r := fmt.Sprintf("%s/S%d", *dayRefNo, next)
			shiftRef = &r
		}
		rows, err := tx.Query(q.ctx, `
			SELECT n.id, n.code, m.tank_id, t.item_id,
			       (SELECT r.closing FROM pump_readings r JOIN pump_shifts s ON s.id = r.shift_id
			         WHERE r.nozzle_id = n.id AND s.status IN ('closed', 'correction', 'recovery') ORDER BY s.closed_at DESC LIMIT 1)
			  FROM pump_nozzles n
			  JOIN pump_nozzle_tanks m ON m.nozzle_id = n.id AND m.valid_to IS NULL
			  JOIN pump_tanks t ON t.id = m.tank_id
			 WHERE n.branch_id = $1 AND n.is_active ORDER BY n.code`, branch)
		if err != nil {
			return err
		}
		type nz struct {
			id, tank, item uuid.UUID
			code           string
			last           *string
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (nz, error) {
			var x nz
			return x, r.Scan(&x.id, &x.code, &x.tank, &x.item, &x.last)
		})
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return problem(http.StatusConflict, "no_nozzle", "Set up the branch's nozzles and tanks first.")
		}
		morning := map[uuid.UUID]*int64{}
		mrows, err := tx.Query(q.ctx, `SELECT nozzle_id, (opening * 1000)::bigint FROM pump_day_meters WHERE day_id = $1`, day)
		if err != nil {
			return err
		}
		for mrows.Next() {
			var id uuid.UUID
			var v int64
			if err := mrows.Scan(&id, &v); err != nil {
				mrows.Close()
				return err
			}
			morning[id] = &v
		}
		mrows.Close()
		// The float stays in the drawer from shift to shift: with none given, the shift opens with the
		// last closed shift's opening cash.
		if strings.TrimSpace(string(in.OpeningCash)) == "" {
			var last *int64
			if err := tx.QueryRow(q.ctx, `SELECT (opening_cash * 100)::bigint FROM pump_shifts WHERE branch_id = $1 AND status IN ('closed', 'correction', 'recovery') ORDER BY closed_at DESC LIMIT 1`, branch).
				Scan(&last); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if last != nil {
				cash = *last
			}
		}
		id = uuid.New()
		// The first shift opened after one was taken back corrects it: it opens from the same meter
		// readings (the last closed shift's) and links back to it.
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_shifts (id, company_id, day_id, branch_id, shift_no, opening_cash, opened_by, corrects_shift_id, ref_no, supervisor_id, start_at)
			VALUES ($1, $2, $3, $4, $5, $6::numeric / 100, $7, (SELECT r.id FROM pump_shifts r WHERE r.day_id = $3 AND r.status = 'reversed'
			  AND NOT EXISTS (SELECT 1 FROM pump_shifts c WHERE c.corrects_shift_id = r.id) ORDER BY r.reversed_at DESC LIMIT 1), $8, $9, $10)`,
			id, q.company, day, branch, next, cash, q.p.UserID, shiftRef, sup, startAt); err != nil {
			return err
		}
		for _, n := range list {
			var opening int64
			switch {
			case n.last != nil:
				v, err := tax.ParseFixed(*n.last, tax.ScaleQty)
				if err != nil {
					return err
				}
				opening = v
			case in.Openings[n.id.String()] != "":
				opening = qty(in.Openings[n.id.String()], f, "openings."+n.id.String())
			case morning[n.id] != nil:
				opening = *morning[n.id] // the day's morning Meter Reading of a nozzle never read before
			default:
				f["openings."+n.id.String()] = fmt.Sprintf("Give the first meter reading of nozzle %s.", n.code)
			}
			if len(f) > 0 {
				continue
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_readings (company_id, shift_id, nozzle_id, tank_id, item_id, opening) VALUES ($1, $2, $3, $4, $5, $6::numeric / 1000)`,
				q.company, id, n.id, n.tank, n.item, opening); err != nil {
				return err
			}
		}
		if len(f) > 0 {
			return f
		}
		q.audit(tx, "shift_opened", "pump_shift", id.String(), map[string]any{"day": day, "shift": next, "openingCash": tax.Money(cash)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

type shiftView struct {
	ID          uuid.UUID      `json:"id"`
	DayID       uuid.UUID      `json:"dayId"`
	DayStatus   string         `json:"dayStatus"` // open, correction or closed: what handover actions the day allows
	BranchID    uuid.UUID      `json:"branchId"`
	No          int            `json:"no"`
	Status      string         `json:"status"`
	OpeningCash string         `json:"openingCash"`
	CountedCash *string        `json:"countedCash"`
	CashCount   map[string]int `json:"cashCount"` // the counted cash by denomination, when counted that way
	OpenedAt    time.Time      `json:"openedAt"`
	ClosedAt    *time.Time     `json:"closedAt"`
	Version     int            `json:"version"`
	Readings    []readingView  `json:"readings"`
	Bills       []billView     `json:"bills"`
	Resolutions []resolveView  `json:"resolutions"`
	Counter     []counterView  `json:"counterSales"` // other products sold over the counter
	// Each salesman's settlement: what the meters say they sold against what they handed in.
	Settlement []settleView `json:"settlement"`
	// Cash handed over: each salesman's to the shift manager, and the shift's to the day manager.
	Handovers   []handoverRow  `json:"handovers"`
	Slips       []slipView     `json:"slips"`
	Allocations []allocateView `json:"allocations"`
	Tenders     []tenderView   `json:"tenders"`
	CashLines   []cashView     `json:"cashLines"`
	// Rounding off and the oil company's invoice difference: what makes the MOPs meet the nozzle sale.
	Adjustments []adjustView `json:"adjustments"`
	// Fleet Customer, Own Party, Cash Loading and Apna Card Reconcile lines.
	FleetLines []fleetLineView `json:"fleetLines"`
	// A Fuel On Call Delivery branch (one with a bowser): each credit slip names the site delivered to,
	// and the trip names its driver and the km at its start and end.
	Delivery bool      `json:"delivery"`
	Trip     *tripView `json:"trip"`
	// Rates that took effect while the shift was open, and the meter readings given at each.
	RateChanges  []rateChangeView  `json:"rateChanges"`
	RateReadings []rateReadingView `json:"rateReadings"`
	Check        Check             `json:"check"`
	rates        map[uuid.UUID][]shiftRate
	// Shift header (Shift Update): the day's header and the shift's own.
	Header shiftHeader `json:"header"`
	// Correction Mode: the round the shift is in (0 until first reopened), its state as the screens
	// show it (Open, Closed, Correction, Reclosed, Reversed), each round's record, and the four totals
	// a corrector declared.
	Round       int               `json:"correctionRound"`
	State       string            `json:"state"`
	Corrections []correctionRound `json:"corrections"`
	// MetersLocked: the shift is in correction with shifts after it, so only its money is corrected;
	// its meter readings and tank allocations stay (Rajan, 31 Dec 2026).
	MetersLocked bool            `json:"metersLocked"`
	Declared     []declaredTotal `json:"declared"`
	// Recovery: the shift was reopened under an earlier version, which cancelled its postings; it
	// reads recovery until they are put back under the approved Common contract (FPR-03).
	Recovery *recoveryView `json:"recovery,omitempty"`
	// CorrectionSave: whether a correction of the posted sale, money and meters can be saved in
	// place here, and why not. The screen reads it before it offers the save (FP-28).
	CorrectionSave correctionSave `json:"correctionSave"`
	// Amended: the outcome of a correction save, on the answer to that save only.
	Amended *amendOutcome `json:"amended,omitempty"`
}

// recoveryView says why a shift reads recovery and since when.
type recoveryView struct {
	Cause   string     `json:"cause"` // legacy_reversed: the round's record shows the old cancellation; unproven: it shows nothing kept; inconsistent: kept, but the postings no longer stand as recorded
	Since   *time.Time `json:"since,omitempty"`
	Message string     `json:"message"`
	Reasons []string   `json:"reasons,omitempty"` // inconsistent: each posting that does not stand as recorded
}

type shiftHeader struct {
	Ref          *string    `json:"ref"`
	DayRef       *string    `json:"dayRef"`
	EODNo        *int       `json:"eodNo"`
	Day          string     `json:"day"`
	Manager      *string    `json:"manager"`
	DayStart     *time.Time `json:"dayStart"`
	DayEnd       *time.Time `json:"dayEnd"`
	Sequence     int        `json:"sequence"`
	Planned      *int       `json:"shiftsPlanned"`
	SupervisorID *string    `json:"supervisorId"`
	Supervisor   *string    `json:"supervisor"`
	StartAt      *time.Time `json:"startAt"`
	EndAt        *time.Time `json:"endAt"`
	Rates        []dayRate  `json:"rates"`
}

type settleView struct {
	Salesman   string `json:"salesman"` // "" for tenders and slips that name no one
	Litres     string `json:"litres"`
	Value      string `json:"value"`    // litres sold at the pump rate
	Tendered   string `json:"tendered"` // tenders they handed in
	Slips      string `json:"slips"`    // fuel they filled on credit slips
	Difference string `json:"difference"`
}

type counterView struct {
	ItemID    uuid.UUID `json:"itemId"`
	Item      string    `json:"item"`
	Qty       string    `json:"qty"`
	Rate      string    `json:"rate"`
	Amount    string    `json:"amount"`
	InvoiceNo *string   `json:"invoiceNo"`
}

type tripView struct {
	Driver  string  `json:"driver"`
	Helper  *string `json:"helper"`
	KmStart string  `json:"kmStart"`
	KmEnd   *string `json:"kmEnd"`
}

type meterChange struct {
	OldReading string `json:"oldReading"` // the old meter's last reading
	NewReading string `json:"newReading"` // the new meter's first reading
	Reason     string `json:"reason"`
}

type rateChangeView struct {
	RateID uuid.UUID `json:"rateId"`
	ItemID uuid.UUID `json:"itemId"`
	Item   string    `json:"item"`
	Rate   string    `json:"rate"`
	From   time.Time `json:"from"`
}

type rateReadingView struct {
	NozzleID uuid.UUID `json:"nozzleId"`
	RateID   uuid.UUID `json:"rateId"`
	Reading  string    `json:"reading"`
}

type readingView struct {
	NozzleID uuid.UUID `json:"nozzleId"`
	Nozzle   string    `json:"nozzle"`
	TankID   uuid.UUID `json:"tankId"`
	ItemID   uuid.UUID `json:"itemId"`
	Item     string    `json:"item"`
	Opening  string    `json:"opening"`
	Closing  *string   `json:"closing"`
	Testing  string    `json:"testing"`
	Operator *string   `json:"operator"`
	// The tank testing went back into, when not the nozzle's own.
	TestingTankID *uuid.UUID `json:"testingTankId"`
	// A meter replaced or reset during the shift.
	MeterChange *meterChange `json:"meterChange"`
	// Salesmen who took the nozzle over during the shift, from a meter reading on.
	Handovers []handoverView `json:"handovers"`
	// Nozzle Sale: dispensed (closing less opening, with a meter change), net of testing, the rate at
	// the shift's start, the amount (with any rate change inside the shift), the amount as per the
	// company and the difference.
	Dispenser     *string `json:"dispenser"`
	Dispensed     string  `json:"dispensed"`
	NetSale       string  `json:"netSale"`
	Rate          *string `json:"rate"`
	Amount        string  `json:"amount"`
	CompanyAmount *string `json:"companyAmount"`
	Difference    *string `json:"difference"`
}
type handoverView struct {
	AtReading string `json:"atReading"`
	Salesman  string `json:"salesman"`
}
type billView struct {
	InvoiceID uuid.UUID `json:"invoiceId"`
	LineNo    int       `json:"lineNo"`
	ItemID    uuid.UUID `json:"itemId"`
	DocRef    string    `json:"docRef"`
	Litres    string    `json:"litres"`
}
type resolveView struct {
	ItemID uuid.UUID `json:"itemId"`
	Kind   string    `json:"kind"`
	Litres string    `json:"litres"`
	Rate   *string   `json:"rate"`
	Amount *string   `json:"amount"`
	Reason string    `json:"reason"`
	// The sales invoice the summary sale posted as, once the shift closed.
	InvoiceID *uuid.UUID `json:"invoiceId"`
	InvoiceNo *string    `json:"invoiceNo"`
	// A variance: who entered it, and who approved it (someone else), once approved.
	ProposedBy *string `json:"proposedBy"`
	ApprovedBy *string `json:"approvedBy"`
}
type slipView struct {
	SlipNo string `json:"slipNo"` // the challan number, once per branch
	// The pump rate the slip's rate came from and what its rate type added or took off the amount at
	// that rate (rounded rate or manual rate), shown apart from the sale at the pump rate.
	DayRate    *string    `json:"dayRate,omitempty"`
	Rounding   *string    `json:"rounding,omitempty"`
	RateType   string     `json:"rateType"` // pump, customer (legacy), day, up, down or manual
	Category   string     `json:"category"`
	CustomerID *uuid.UUID `json:"customerId"`
	EmployeeID *uuid.UUID `json:"employeeId"`
	Customer   string     `json:"customer"` // the customer's or staff member's name
	Vehicle    string     `json:"vehicle"`
	Site       *string    `json:"site"`
	Charge     string     `json:"charge"`
	Latitude   *string    `json:"latitude"`
	Longitude  *string    `json:"longitude"`
	PinnedAt   *time.Time `json:"pinnedAt"`
	OrderID    *string    `json:"orderId"`
	OrderNo    *int       `json:"orderNo"`
	ItemID     uuid.UUID  `json:"itemId"`
	Litres     string     `json:"litres"`
	Rate       string     `json:"rate"`
	Amount     string     `json:"amount"`
	InvoiceNo  *string    `json:"invoiceNo"`
	Salesman   *string    `json:"salesman"`
	Machine    *string    `json:"machine"`
	ReceivedBy *string    `json:"receivedBy"`
}
type allocateView struct {
	TankID uuid.UUID `json:"tankId"`
	Litres string    `json:"litres"`
}
type tenderView struct {
	// ReceiptID: the receipt the tender posted as, once the shift closed; a correction names it.
	ReceiptID *uuid.UUID `json:"receiptId"`
	MopID     *string    `json:"mopId"` // the branch MOP it was tendered as
	Mop       *string    `json:"mop"`
	Mode      string     `json:"mode"`
	Amount    string     `json:"amount"`
	Reference *string    `json:"reference"`
	ReceiptNo *string    `json:"receiptNo"` // the receipt a cash, UPI or card tender posted as, once the shift closed
	Salesman  *string    `json:"salesman"`  // who handed it in
}
type adjustView struct {
	Kind      string    `json:"kind"` // rounding, difference, or mop (an adjustment transaction mode)
	MopID     *string   `json:"mopId"`
	Mop       *string   `json:"mop"`
	Amount    string    `json:"amount"` // positive: collected less than the nozzle sale; negative: more
	AccountID uuid.UUID `json:"accountId"`
	Account   string    `json:"account"`
	Note      *string   `json:"note"`
}
type cashView struct {
	ID         uuid.UUID  `json:"id"` // a correction names the line it changes
	Kind       string     `json:"kind"`
	Amount     string     `json:"amount"`
	Note       string     `json:"note"`
	CustomerID *uuid.UUID `json:"customerId"`
	EmployeeID *uuid.UUID `json:"employeeId"`
	AccountID  *uuid.UUID `json:"accountId"`
	For        string     `json:"for"`        // the customer, employee or account, by name
	ReceiptNo  *string    `json:"receiptNo"`  // a collection's receipt, once the shift closed
	Mode       string     `json:"mode"`       // cash, or a credit receipt's or party payment's mode
	SupplierID *uuid.UUID `json:"supplierId"` // a party payment's party
	Category   *string    `json:"category"`
	MopID      *string    `json:"mopId"`
	Mop        *string    `json:"mop"`
	ExpenseID  *string    `json:"expenseId"`
	Expense    *string    `json:"expense"` // head: particular
}

func loadShift(q *req, tx pgx.Tx, id uuid.UUID, lock bool) (shiftView, Shift, error) {
	var v shiftView
	sel := `SELECT id, day_id, branch_id, shift_no, status, opening_cash::text, counted_cash::text, opened_at, closed_at, version, cash_count, correction_round, recovery_cause, recovery_since FROM pump_shifts WHERE id = $1`
	if lock {
		sel += ` FOR UPDATE`
	}
	var cause *string
	var since *time.Time
	if err := tx.QueryRow(q.ctx, sel, id).Scan(&v.ID, &v.DayID, &v.BranchID, &v.No, &v.Status, &v.OpeningCash, &v.CountedCash, &v.OpenedAt, &v.ClosedAt, &v.Version, &v.CashCount, &v.Round, &cause, &since); err != nil {
		return v, Shift{}, err
	}
	if err := tx.QueryRow(q.ctx, `SELECT status FROM pump_days WHERE id = $1`, v.DayID).Scan(&v.DayStatus); err != nil {
		return v, Shift{}, err
	}
	if v.Status == "recovery" {
		v.Recovery, _ = recoveryOf(q, tx, id, v.Status, v.Round, cause, since) // no query for this status
	}
	collect := func(sql string, scan func(pgx.Rows) error) error {
		rows, err := tx.Query(q.ctx, sql, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	names := map[uuid.UUID]string{}
	err := collect(`SELECT r.nozzle_id, n.code, r.tank_id, r.item_id, i.name, trim_scale(r.opening)::text, trim_scale(r.closing)::text, trim_scale(r.testing)::text, r.operator,
		       trim_scale(r.change_old)::text, trim_scale(r.change_new)::text, r.change_reason, r.testing_tank_id
		FROM pump_readings r JOIN pump_nozzles n ON n.id = r.nozzle_id JOIN items i ON i.id = r.item_id WHERE r.shift_id = $1 ORDER BY n.code`, func(rows pgx.Rows) error {
		var x readingView
		var co, cn, cr *string
		if err := rows.Scan(&x.NozzleID, &x.Nozzle, &x.TankID, &x.ItemID, &x.Item, &x.Opening, &x.Closing, &x.Testing, &x.Operator, &co, &cn, &cr, &x.TestingTankID); err != nil {
			return err
		}
		if co != nil && cn != nil && cr != nil {
			x.MeterChange = &meterChange{OldReading: *co, NewReading: *cn, Reason: *cr}
		}
		names[x.ItemID] = x.Item
		v.Readings = append(v.Readings, x)
		return nil
	})
	if err == nil {
		// Nozzle Sale amounts: the litres at the rate in force when the shift opened, plus what a rate
		// change inside the shift adds from its meter reading on (as the salesman settlement counts it).
		amounts := map[uuid.UUID]int{}
		for i, rv := range v.Readings {
			amounts[rv.NozzleID] = i
		}
		err = collect(`
			SELECT r.nozzle_id, dp.code,
			       trim_scale(CASE WHEN r.closing IS NULL THEN 0 ELSE r.closing - r.opening + r.jump END)::text,
			       trim_scale(CASE WHEN r.closing IS NULL THEN 0 ELSE r.closing - r.opening + r.jump - r.testing END)::text,
			       pr.rate::text,
			       (`+readingAmountSQL+` * 100)::bigint,
			       r.company_amount::text
			  FROM pump_readings r JOIN pump_shifts s ON s.id = r.shift_id JOIN pump_nozzles n ON n.id = r.nozzle_id
			  LEFT JOIN pump_dispensers dp ON dp.id = n.dispenser_id
			  LEFT JOIN LATERAL (SELECT x.rate FROM pump_rates x WHERE x.branch_id = s.branch_id AND x.item_id = r.item_id AND x.effective_from <= s.opened_at
			                     ORDER BY x.effective_from DESC LIMIT 1) pr ON true
			 WHERE r.shift_id = $1`, func(rows pgx.Rows) error {
			var nz uuid.UUID
			var disp, rate, company *string
			var dispensed, net string
			var amount int64
			if err := rows.Scan(&nz, &disp, &dispensed, &net, &rate, &amount, &company); err != nil {
				return err
			}
			if i, ok := amounts[nz]; ok {
				x := &v.Readings[i]
				x.Dispenser, x.Dispensed, x.NetSale, x.Rate, x.Amount, x.CompanyAmount = disp, dispensed, net, rate, tax.Money(amount), company
				if company != nil {
					c, _ := tax.ParseFixed(*company, tax.ScaleMoney)
					d := tax.Money(amount - c)
					x.Difference = &d
				}
			}
			return nil
		})
	}
	if err == nil {
		h := &v.Header
		err = tx.QueryRow(q.ctx, `SELECT s.ref_no, d.ref_no, d.eod_no, d.day::text, e.name, d.start_at, d.end_at, s.shift_no, d.shifts_planned, s.supervisor_id::text, se.name, s.start_at, s.end_at,
			COALESCE((SELECT json_agg(json_build_object('itemId', r.item_id, 'item', i.name, 'rate', r.rate::text) ORDER BY i.name) FROM pump_day_rates r JOIN items i ON i.id = r.item_id WHERE r.day_id = d.id), '[]')
			FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id LEFT JOIN employees e ON e.id = d.manager_id LEFT JOIN employees se ON se.id = s.supervisor_id WHERE s.id = $1`, id).
			Scan(&h.Ref, &h.DayRef, &h.EODNo, &h.Day, &h.Manager, &h.DayStart, &h.DayEnd, &h.Sequence, &h.Planned, &h.SupervisorID, &h.Supervisor, &h.StartAt, &h.EndAt, &h.Rates)
	}
	if err == nil {
		at := map[uuid.UUID]int{}
		for i, rv := range v.Readings {
			at[rv.NozzleID] = i
			v.Readings[i].Handovers = []handoverView{}
		}
		err = collect(`SELECT nozzle_id, trim_scale(at_reading)::text, salesman FROM pump_reading_handovers WHERE shift_id = $1 ORDER BY nozzle_id, at_reading`, func(rows pgx.Rows) error {
			var nz uuid.UUID
			var h handoverView
			if err := rows.Scan(&nz, &h.AtReading, &h.Salesman); err != nil {
				return err
			}
			if i, ok := at[nz]; ok {
				v.Readings[i].Handovers = append(v.Readings[i].Handovers, h)
			}
			return nil
		})
	}
	if err == nil {
		var items []uuid.UUID
		for id := range names {
			items = append(items, id)
		}
		until := time.Now()
		if v.ClosedAt != nil {
			until = *v.ClosedAt
		}
		v.rates, err = shiftRates(q, tx, v.BranchID, items, v.OpenedAt, until)
		for _, list := range v.rates {
			for _, x := range list {
				if x.Change {
					v.RateChanges = append(v.RateChanges, rateChangeView{RateID: x.ID, ItemID: x.Item, Item: names[x.Item], Rate: tax.Money(x.Rate), From: x.From})
				}
			}
		}
		sort.Slice(v.RateChanges, func(i, j int) bool { return v.RateChanges[i].From.Before(v.RateChanges[j].From) })
	}
	if err == nil {
		err = collect(`SELECT nozzle_id, rate_id, trim_scale(reading)::text FROM pump_rate_readings WHERE shift_id = $1`, func(rows pgx.Rows) error {
			var x rateReadingView
			err := rows.Scan(&x.NozzleID, &x.RateID, &x.Reading)
			v.RateReadings = append(v.RateReadings, x)
			return err
		})
	}
	if err == nil {
		err = collect(`SELECT invoice_id, line_no, item_id, doc_ref, trim_scale(litres)::text FROM pump_shift_bills WHERE shift_id = $1 ORDER BY doc_ref, line_no`, func(rows pgx.Rows) error {
			var x billView
			err := rows.Scan(&x.InvoiceID, &x.LineNo, &x.ItemID, &x.DocRef, &x.Litres)
			v.Bills = append(v.Bills, x)
			return err
		})
	}
	if err == nil {
		err = collect(`SELECT s.slip_no, s.category, s.customer_id, s.employee_id, COALESCE(c.name, e.code || ' ' || e.name), s.vehicle, s.site, s.charge::text, s.latitude::text, s.longitude::text, s.pinned_at, s.order_id::text, o.order_no, s.item_id, trim_scale(s.litres)::text, s.rate::text, s.amount::text, i.invoice_no, s.salesman, s.machine, s.received_by, s.rate_type
			FROM pump_credit_slips s LEFT JOIN customers c ON c.id = s.customer_id LEFT JOIN employees e ON e.id = s.employee_id LEFT JOIN sales_invoices i ON i.id = s.invoice_id
			LEFT JOIN pump_orders o ON o.id = s.order_id
			WHERE s.shift_id = $1 ORDER BY s.slip_no`, func(rows pgx.Rows) error {
			var x slipView
			err := rows.Scan(&x.SlipNo, &x.Category, &x.CustomerID, &x.EmployeeID, &x.Customer, &x.Vehicle, &x.Site, &x.Charge, &x.Latitude, &x.Longitude, &x.PinnedAt, &x.OrderID, &x.OrderNo, &x.ItemID, &x.Litres, &x.Rate, &x.Amount, &x.InvoiceNo, &x.Salesman, &x.Machine, &x.ReceivedBy, &x.RateType)
			v.Slips = append(v.Slips, x)
			return err
		})
	}
	if err == nil {
		err = collect(`SELECT r.item_id, r.kind, trim_scale(r.litres)::text, r.rate::text, r.amount::text, r.reason, r.invoice_id, i.invoice_no,
			       CASE WHEN r.kind = 'variance' THEN pu.full_name END, CASE WHEN r.kind = 'variance' THEN au.full_name END
			FROM pump_resolutions r LEFT JOIN sales_invoices i ON i.id = r.invoice_id
			LEFT JOIN users pu ON pu.id = r.proposed_by LEFT JOIN users au ON au.id = r.approved_by
			WHERE r.shift_id = $1 ORDER BY r.kind DESC, r.item_id`, func(rows pgx.Rows) error {
			var x resolveView
			err := rows.Scan(&x.ItemID, &x.Kind, &x.Litres, &x.Rate, &x.Amount, &x.Reason, &x.InvoiceID, &x.InvoiceNo, &x.ProposedBy, &x.ApprovedBy)
			v.Resolutions = append(v.Resolutions, x)
			return err
		})
	}
	if err == nil {
		err = collect(`
			WITH rd AS (
			  SELECT r.nozzle_id, r.opening, COALESCE(r.closing, r.opening) AS closing, r.jump, r.testing, r.closing IS NULL AS unread,
			         (SELECT pr.rate FROM pump_rates pr WHERE pr.branch_id = s.branch_id AND pr.item_id = r.item_id AND pr.effective_from <= s.opened_at
			           ORDER BY pr.effective_from DESC LIMIT 1) AS rate
			    FROM pump_readings r JOIN pump_shifts s ON s.id = r.shift_id WHERE r.shift_id = $1),
			  -- Each salesman's stretch of the meter: from the opening (the reading's operator) or a handover
			  -- reading, to the next handover or the closing. Testing and a meter change sit on the first.
			  pts AS (SELECT r.nozzle_id, r.opening AS a, COALESCE(r.operator, '') AS salesman, true AS is_first FROM pump_readings r WHERE r.shift_id = $1
			          UNION ALL SELECT h.nozzle_id, h.at_reading, h.salesman, false FROM pump_reading_handovers h WHERE h.shift_id = $1),
			  segs AS (SELECT p.nozzle_id, p.salesman, p.is_first, p.a, rd.jump, rd.testing, rd.rate, rd.unread,
			                  COALESCE(LEAD(p.a) OVER (PARTITION BY p.nozzle_id ORDER BY p.a), rd.closing) AS b
			             FROM pts p JOIN rd ON rd.nozzle_id = p.nozzle_id),
			  sold AS (
			  SELECT salesman, CASE WHEN unread THEN 0 ELSE b - a + CASE WHEN is_first THEN jump - testing ELSE 0 END END AS litres, rate,
			         CASE WHEN unread THEN 0 ELSE (SELECT COALESCE(sum(GREATEST(segs.b - GREATEST(segs.a, rr.reading), 0) * (pr.rate - (SELECT p0.rate FROM pump_rates p0 WHERE p0.branch_id = pr.branch_id AND p0.item_id = pr.item_id
			                   AND p0.effective_from < pr.effective_from ORDER BY p0.effective_from DESC LIMIT 1))), 0)
			            FROM pump_rate_readings rr JOIN pump_rates pr ON pr.id = rr.rate_id WHERE rr.shift_id = $1 AND rr.nozzle_id = segs.nozzle_id) END AS extra
			    FROM segs),
			  v AS (SELECT salesman, sum(litres) AS litres, round(sum(litres * COALESCE(rate, 0) + COALESCE(extra, 0)), 2) AS value FROM sold GROUP BY 1),
			  t AS (SELECT COALESCE(salesman, '') AS salesman, sum(amount) AS tendered FROM pump_tenders WHERE shift_id = $1 GROUP BY 1),
			  sl AS (SELECT COALESCE(salesman, '') AS salesman, sum(amount - charge) AS slips FROM pump_credit_slips WHERE shift_id = $1 GROUP BY 1)
			SELECT salesman, trim_scale(COALESCE(v.litres, 0))::text, (COALESCE(v.value, 0) * 100)::bigint, (COALESCE(t.tendered, 0) * 100)::bigint, (COALESCE(sl.slips, 0) * 100)::bigint
			  FROM v FULL JOIN t USING (salesman) FULL JOIN sl USING (salesman)
			 WHERE (SELECT count(*) FROM pump_tenders WHERE shift_id = $1 AND salesman IS NOT NULL) + (SELECT count(*) FROM pump_credit_slips WHERE shift_id = $1 AND salesman IS NOT NULL) > 0
			 ORDER BY salesman = '', salesman`, func(rows pgx.Rows) error {
			var x settleView
			var value, tendered, slips int64
			err := rows.Scan(&x.Salesman, &x.Litres, &value, &tendered, &slips)
			x.Value, x.Tendered, x.Slips, x.Difference = tax.Money(value), tax.Money(tendered), tax.Money(slips), tax.Money(tendered+slips-value)
			v.Settlement = append(v.Settlement, x)
			return err
		})
	}
	if err == nil {
		err = collect(`SELECT c.item_id, it.name, trim_scale(c.qty)::text, c.rate::text, c.amount::text, i.invoice_no
			FROM pump_counter_sales c JOIN items it ON it.id = c.item_id LEFT JOIN sales_invoices i ON i.id = c.invoice_id
			WHERE c.shift_id = $1 ORDER BY it.name, c.id`, func(rows pgx.Rows) error {
			var x counterView
			err := rows.Scan(&x.ItemID, &x.Item, &x.Qty, &x.Rate, &x.Amount, &x.InvoiceNo)
			v.Counter = append(v.Counter, x)
			return err
		})
	}
	if err == nil {
		err = collect(`SELECT tank_id, trim_scale(litres)::text FROM pump_tank_allocations WHERE shift_id = $1 ORDER BY tank_id`, func(rows pgx.Rows) error {
			var x allocateView
			err := rows.Scan(&x.TankID, &x.Litres)
			v.Allocations = append(v.Allocations, x)
			return err
		})
	}
	if err == nil {
		err = collect(`SELECT t.payment_id, t.mop_id::text, m.name, t.mode, t.amount::text, t.reference, p.payment_no, t.salesman FROM pump_tenders t LEFT JOIN payments p ON p.id = t.payment_id
			LEFT JOIN pump_mops m ON m.id = t.mop_id WHERE t.shift_id = $1 ORDER BY t.mode, t.id`, func(rows pgx.Rows) error {
			var x tenderView
			err := rows.Scan(&x.ReceiptID, &x.MopID, &x.Mop, &x.Mode, &x.Amount, &x.Reference, &x.ReceiptNo, &x.Salesman)
			v.Tenders = append(v.Tenders, x)
			return err
		})
	}
	if err == nil {
		v.FleetLines, err = loadFleetLines(q, tx, id)
	}
	if err == nil {
		v.Corrections, err = loadCorrections(q, tx, id)
	}
	if err == nil {
		v.Declared, err = loadDeclared(q, tx, id)
	}
	v.State = shiftStateName(v.Status, v.Round)
	if err == nil {
		err = collect(`SELECT j.kind, j.mop_id::text, m.name, j.amount::text, j.account_id, a.code || ' ' || a.name, j.note FROM pump_adjustments j JOIN accounts a ON a.id = j.account_id
			LEFT JOIN pump_mops m ON m.id = j.mop_id WHERE j.shift_id = $1 ORDER BY j.kind, j.id`, func(rows pgx.Rows) error {
			var x adjustView
			err := rows.Scan(&x.Kind, &x.MopID, &x.Mop, &x.Amount, &x.AccountID, &x.Account, &x.Note)
			v.Adjustments = append(v.Adjustments, x)
			return err
		})
	}
	if err == nil {
		err = collect(`SELECT l.id, l.kind, l.amount::text, l.note, l.customer_id, l.employee_id, l.account_id,
			       COALESCE(c.name, e.code || ' ' || e.name, su.name, a.code || ' ' || a.name, ''), p.payment_no, l.mode, l.supplier_id,
			       l.category, l.mop_id::text, m.name, l.expense_id::text, x.head || ': ' || x.particular
			  FROM pump_cash_lines l LEFT JOIN customers c ON c.id = l.customer_id LEFT JOIN employees e ON e.id = l.employee_id
			  LEFT JOIN accounts a ON a.id = l.account_id LEFT JOIN payments p ON p.id = l.payment_id LEFT JOIN suppliers su ON su.id = l.supplier_id
			  LEFT JOIN pump_mops m ON m.id = l.mop_id LEFT JOIN pump_expense_items x ON x.id = l.expense_id
			 WHERE l.shift_id = $1 ORDER BY l.kind, l.id`, func(rows pgx.Rows) error {
			var x cashView
			err := rows.Scan(&x.ID, &x.Kind, &x.Amount, &x.Note, &x.CustomerID, &x.EmployeeID, &x.AccountID, &x.For, &x.ReceiptNo, &x.Mode, &x.SupplierID,
				&x.Category, &x.MopID, &x.Mop, &x.ExpenseID, &x.Expense)
			v.CashLines = append(v.CashLines, x)
			return err
		})
	}
	if err != nil {
		return v, Shift{}, err
	}
	// The pure picture the close check reads.
	tankItem := map[uuid.UUID]uuid.UUID{}
	rows, err := tx.Query(q.ctx, `SELECT id, item_id FROM pump_tanks WHERE branch_id = $1`, v.BranchID)
	if err != nil {
		return v, Shift{}, err
	}
	for rows.Next() {
		var t, i uuid.UUID
		if err := rows.Scan(&t, &i); err != nil {
			rows.Close()
			return v, Shift{}, err
		}
		tankItem[t] = i
	}
	rows.Close()
	p := func(s string, scale int) int64 { n, _ := tax.ParseFixed(strings.TrimPrefix(s, "-"), scale); return n }
	s := Shift{Billed: map[uuid.UUID]int64{}, Tenders: map[string]int64{}, OpeningCash: p(v.OpeningCash, 2)}
	for _, r := range v.Readings {
		rd := Reading{Nozzle: r.Nozzle, Item: r.ItemID, Opening: p(r.Opening, 3), Testing: p(r.Testing, 3)}
		if c := r.MeterChange; c != nil { // the litres across a meter change: count from an opening shifted by the jump
			rd.Opening -= p(c.OldReading, 3) - p(c.NewReading, 3)
		}
		if r.Operator != nil {
			rd.Salesman = *r.Operator
		}
		if r.Closing != nil {
			c := p(*r.Closing, 3)
			rd.Closing = &c
		}
		s.Readings = append(s.Readings, rd)
	}
	for _, b := range v.Bills {
		s.Billed[b.ItemID] += p(b.Litres, 3)
	}
	for _, sl := range v.Slips { // a credit slip is billed to its customer like a bill
		s.Billed[sl.ItemID] += p(sl.Litres, 3)
	}
	for _, x := range v.Resolutions {
		l := p(x.Litres, 3)
		if strings.HasPrefix(x.Litres, "-") {
			l = -l
		}
		res := Resolution{Item: x.ItemID, Kind: x.Kind, Litres: l}
		if x.Amount != nil {
			res.Amount = p(*x.Amount, 2)
		}
		s.Resolutions = append(s.Resolutions, res)
	}
	for _, c := range v.Counter {
		s.Counter += p(c.Amount, 2)
	}
	for _, a := range v.Allocations {
		s.Allocations = append(s.Allocations, Allocation{Tank: a.TankID.String(), Item: tankItem[a.TankID], Litres: p(a.Litres, 3)})
	}
	// Cash comes into the drawer only where it is booked into the branch's cash account: a cash MOP
	// with an account of its own (an office cash ledger) is received there, so the drawer does not
	// expect it, the same way the receipt and the journal book it.
	away, err := mopsAwayFromDrawer(q, tx, v.BranchID)
	if err != nil {
		return v, Shift{}, err
	}
	elsewhere := func(mop *string) bool { return mop != nil && away[*mop] }
	for _, t := range v.Tenders {
		mode := t.Mode
		if mode == "cash" && elsewhere(t.MopID) {
			mode = "cash_elsewhere"
		}
		s.Tenders[mode] += p(t.Amount, 2)
	}
	for _, l := range v.FleetLines {
		switch {
		case l.Kind == "fleet": // a fleet customer's fuel: the oil company pays for it, like a fleet card tender
			s.Tenders["fleet"] += p(l.Amount, 2)
		case l.Kind == "own": // an own card draw: its fuel is paid for by what Apna Card Reconcile says
			s.Tenders["own"] += p(l.Amount, 2)
		case (l.Kind == "loading" || l.Kind == "reconcile") && l.Mode != nil && *l.Mode == "cash" && !elsewhere(l.MopID): // paid in cash: into the drawer
			s.CashIn += p(l.Amount, 2)
		}
	}
	for _, a := range v.Adjustments {
		n := p(a.Amount, 2)
		if strings.HasPrefix(a.Amount, "-") {
			n = -n
		}
		s.Adjust += n
	}
	for _, c := range v.CashLines {
		if c.Mode != "" && c.Mode != "cash" || elsewhere(c.MopID) {
			continue // a credit receipt or party payment by UPI, card, cheque or transfer, or into another cash account: not in the drawer
		}
		if c.Kind == "collection" || c.Kind == "excess" {
			s.CashIn += p(c.Amount, 2)
		} else {
			s.CashOut += p(c.Amount, 2)
		}
	}
	if v.CountedCash != nil {
		c := p(*v.CountedCash, 2)
		s.Counted = &c
	}
	// A tank dip of this branch that differs from the book and waits for its check is an open
	// stock difference: no shift closes over it.
	if err := tx.QueryRow(q.ctx, `SELECT (SELECT count(*) FROM pump_dips d JOIN pump_tanks t ON t.id = d.tank_id WHERE t.branch_id = $1 AND d.status = 'pending')
		+ (SELECT count(*) FROM pump_receipts WHERE branch_id = $1 AND status = 'pending')`, v.BranchID).Scan(&s.PendingDips); err != nil {
		return v, Shift{}, err
	}
	v.Check = Reconcile(s, func(id uuid.UUID) string { return names[id] })
	if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_tanks WHERE branch_id = $1 AND kind = 'bowser' AND is_active)`, v.BranchID).Scan(&v.Delivery); err != nil {
		return v, Shift{}, err
	}
	if v.Delivery {
		var t tripView
		err := tx.QueryRow(q.ctx, `SELECT driver, helper, km_start::text, km_end::text FROM pump_trips WHERE shift_id = $1`, v.ID).Scan(&t.Driver, &t.Helper, &t.KmStart, &t.KmEnd)
		if err == nil {
			v.Trip = &t
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return v, Shift{}, err
		}
		if v.editable() && (v.Trip == nil || v.Trip.KmEnd == nil) {
			v.Check.Problems = append(v.Check.Problems, "Give the trip's driver and the bowser vehicle's km at the start and end.")
		}
	}
	// Testing above the branch's limit, and a meter replaced or reset, hide litres from the sale
	// unless someone other than who entered them approves them.
	if v.editable() {
		rows, err := tx.Query(q.ctx, `SELECT n.code, trim_scale(r.testing)::text, trim_scale(p.testing_limit)::text,
			       r.testing > COALESCE(p.testing_limit, 5) AND r.testing_ok_by IS NULL, r.change_new IS NOT NULL AND r.change_ok_by IS NULL
			  FROM pump_readings r JOIN pump_nozzles n ON n.id = r.nozzle_id LEFT JOIN pump_branches p ON p.branch_id = $2
			 WHERE r.shift_id = $1 ORDER BY n.code`, id, v.BranchID)
		if err != nil {
			return v, Shift{}, err
		}
		for rows.Next() {
			var code, testing string
			var limit *string
			var testOpen, changeOpen bool
			if err := rows.Scan(&code, &testing, &limit, &testOpen, &changeOpen); err != nil {
				rows.Close()
				return v, Shift{}, err
			}
			if testOpen {
				l := "5"
				if limit != nil {
					l = *limit
				}
				v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("Nozzle %s returned %s L for testing, above the %s L allowed; it waits for approval by someone other than who entered it.", code, testing, l))
			}
			if changeOpen {
				v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("Nozzle %s's meter change waits for approval by someone other than who entered it.", code))
			}
		}
		rows.Close()
	}
	// A counter sale below the item's price stands once someone other than who entered it approves it.
	if v.editable() {
		rows, err := tx.Query(q.ctx, `SELECT i.name, c.rate::text, c.list_rate::text FROM pump_counter_sales c JOIN items i ON i.id = c.item_id
			WHERE c.shift_id = $1 AND c.list_rate IS NOT NULL AND c.approved_by IS NULL ORDER BY i.name`, id)
		if err != nil {
			return v, Shift{}, err
		}
		for rows.Next() {
			var name, rate, list string
			if err := rows.Scan(&name, &rate, &list); err != nil {
				rows.Close()
				return v, Shift{}, err
			}
			v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("%s sold over the counter at ₹%s, below its price of ₹%s; it waits for approval by someone other than who entered it.", name, rate, list))
		}
		rows.Close()
	}
	if rows, err := tx.Query(q.ctx, handoverSelect+` WHERE h.shift_id = $1 ORDER BY h.stage DESC, h.from_name`, id); err != nil {
		return v, Shift{}, err
	} else if v.Handovers, err = scanHandovers(rows); err != nil {
		return v, Shift{}, err
	}
	// Apna Card Reconcile: each own draw is accounted for, part by part, before the shift closes. A
	// customer's card typed on the shift waits for a check in Fleet cards (listed, not blocking).
	if v.editable() {
		for _, l := range v.FleetLines {
			if l.Kind != "own" {
				continue
			}
			if l.Remaining != nil && *l.Remaining != "0.00" {
				v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("Own card %s drew ₹%s; Apna Card Reconcile accounts for ₹%s, so ₹%s is still to account for (cash, PhonePe, card, a credit customer or staff).",
					deref(l.CardNo), l.Amount, deref(l.Linked), *l.Remaining))
				continue
			}
			// The money can match while litres do not (5 L reconciled at ₹200 for a 10 L draw at ₹100):
			// the draw is reconciled only when its litres are too.
			if l.RemainingLitres != nil {
				left, _ := tax.ParseFixed(strings.TrimPrefix(*l.RemainingLitres, "-"), tax.ScaleQty)
				if left > reconcileLitresTolerance {
					v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("Own card %s drew %s L; Apna Card Reconcile accounts for %s L though the money matches, so %s L is still to account for. A reconcile at another rate needs its own accounting rule, which the owner has not set; reconcile the litres at the draw's rate.",
						deref(l.CardNo), qtyText(deref(l.Litres)), deref(l.LinkedLitres), *l.RemainingLitres))
				}
			}
		}
	}
	// Declared totals meet the calculated ones; on a day with Day Start the shift names its supervisor.
	if p := fillDeclared(&v); v.editable() {
		v.Check.Problems = append(v.Check.Problems, p...)
		if v.Header.DayStart != nil && v.Header.SupervisorID == nil {
			v.Check.Problems = append(v.Check.Problems, "Choose the shift supervisor in Shift Details.")
		}
	}
	// The drawer's counted cash is what the shift manager took from the salesmen, counted on each
	// handover.
	if v.editable() && v.CountedCash != nil {
		if c, err := tax.ParseFixed(*v.CountedCash, 2); err == nil && c > 0 {
			var taken int64
			if err := tx.QueryRow(q.ctx, `SELECT (COALESCE(sum(counted), 0) * 100)::bigint FROM pump_cash_handovers WHERE shift_id = $1 AND stage = 'salesman'`, id).Scan(&taken); err != nil {
				return v, Shift{}, err
			}
			if taken != c {
				v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("The salesmen's cash handed to the shift manager adds up to ₹%s; the counted cash is ₹%s. Record each salesman's handover.", tax.Money(taken), tax.Money(c)))
			}
		}
	}
	// A salesman's shortage goes to their account to recover: it stands once someone other than who
	// entered it approves it.
	if v.editable() {
		rows, err := tx.Query(q.ctx, `SELECT e.name, l.amount::text FROM pump_cash_lines l JOIN employees e ON e.id = l.employee_id
			WHERE l.shift_id = $1 AND l.kind = 'shortage' AND l.approved_by IS NULL ORDER BY 1`, id)
		if err != nil {
			return v, Shift{}, err
		}
		for rows.Next() {
			var name, amount string
			if err := rows.Scan(&name, &amount); err != nil {
				rows.Close()
				return v, Shift{}, err
			}
			v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("The shortage of ₹%s of %s waits for approval by someone other than who entered it.", amount, name))
		}
		rows.Close()
	}
	// A variance is a write-off of litres: it stands only once someone other than who entered it
	// approves it, and the check names one beyond the product's allowed loss.
	if v.editable() {
		for _, x := range v.Resolutions {
			if x.Kind == "variance" && x.ApprovedBy == nil {
				v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("The variance of %s L of %s waits for approval by someone other than who entered it.", x.Litres, names[x.ItemID]))
			}
		}
	}
	// A nozzle whose latest 5-litre measure check failed sells nothing until a later check passes.
	if v.editable() {
		for _, rd := range v.Readings {
			if rd.Closing == nil || *rd.Closing == rd.Opening {
				continue
			}
			var failed *time.Time
			if err := tx.QueryRow(q.ctx, `SELECT checked_at FROM (SELECT checked_at, passed FROM pump_measure_checks WHERE nozzle_id = $1 ORDER BY checked_at DESC LIMIT 1) m
				WHERE NOT passed`, rd.NozzleID).Scan(&failed); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return v, Shift{}, err
			}
			if failed != nil {
				v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("Nozzle %s failed its 5-litre measure check at %s; it sells again after a check passes.",
					rd.Nozzle, failed.In(istZone).Format("02/01 15:04")))
			}
			// A nozzle whose Legal Metrology stamping ran out before the pump day sells nothing until
			// the stamping is renewed in the compliance register.
			var until *time.Time
			if err := tx.QueryRow(q.ctx, `SELECT max(c.valid_until) FROM pump_compliance c WHERE c.nozzle_id = $1 AND c.kind = 'stamping'
				HAVING max(c.valid_until) < (SELECT d.day FROM pump_days d WHERE d.id = $2)`, rd.NozzleID, v.DayID).Scan(&until); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return v, Shift{}, err
			}
			if until != nil {
				v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("Nozzle %s's stamping ran out on %s; renew it in the compliance register, then close.",
					rd.Nozzle, until.Format("02/01/2006")))
			}
		}
	}
	// A billing hold stops the bills an open shift would post when it closes.
	if v.editable() && (len(v.Slips) > 0 || hasSummary(v.Resolutions)) {
		var items []uuid.UUID
		for _, sl := range v.Slips {
			items = append(items, sl.ItemID)
		}
		for _, r := range v.Resolutions {
			if r.Kind == "summary_sale" {
				items = append(items, r.ItemID)
			}
		}
		var hold *string
		if err := tx.QueryRow(q.ctx, `SELECT billing_hold($1, $2, $3)`, q.company, v.BranchID, items).Scan(&hold); err != nil {
			return v, Shift{}, err
		}
		if hold != nil {
			v.Check.Problems = append(v.Check.Problems, *hold)
		}
	}
	// A rate change inside the shift needs each nozzle of the product read at that moment.
	given := map[[2]uuid.UUID]bool{}
	for _, x := range v.RateReadings {
		given[[2]uuid.UUID{x.NozzleID, x.RateID}] = true
	}
	for _, c := range v.RateChanges {
		for _, rd := range v.Readings {
			if rd.ItemID == c.ItemID && !given[[2]uuid.UUID{rd.NozzleID, c.RateID}] {
				v.Check.Problems = append(v.Check.Problems, fmt.Sprintf("Nozzle %s: give the meter reading when the rate changed to ₹%s at %s.",
					rd.Nozzle, c.Rate, c.From.In(istZone).Format("02/01 15:04")))
			}
		}
	}
	for _, sl := range []*[]billView{&v.Bills} {
		if *sl == nil {
			*sl = []billView{}
		}
	}
	if v.Resolutions == nil {
		v.Resolutions = []resolveView{}
	}
	if v.Slips == nil {
		v.Slips = []slipView{}
	}
	if v.Status == "correction" {
		v.CorrectionSave = correctionSaveOf()
		if v.MetersLocked, err = metersLocked(q, tx, id); err != nil {
			return v, Shift{}, err
		}
		// FPR-04/FPR-12: a retained-posting round is shown as needing recovery, with its actual reason,
		// while its record or its postings do not stand; its reclose and settlement are refused meanwhile.
		if v.Recovery, err = recoveryOf(q, tx, id, v.Status, v.Round, nil, nil); err != nil {
			return v, Shift{}, err
		}
	}
	for i := range v.Slips {
		v.Slips[i].DayRate, v.Slips[i].Rounding = slipRounding(v.rates[v.Slips[i].ItemID], v.Slips[i])
	}
	if v.Counter == nil {
		v.Counter = []counterView{}
	}
	if v.Settlement == nil {
		v.Settlement = []settleView{}
	}
	if v.Allocations == nil {
		v.Allocations = []allocateView{}
	}
	if v.Tenders == nil {
		v.Tenders = []tenderView{}
	}
	if v.CashLines == nil {
		v.CashLines = []cashView{}
	}
	if v.Adjustments == nil {
		v.Adjustments = []adjustView{}
	}
	if v.RateChanges == nil {
		v.RateChanges = []rateChangeView{}
	}
	if v.RateReadings == nil {
		v.RateReadings = []rateReadingView{}
	}
	return v, s, nil
}

func (h *Handler) getShift(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var v shiftView
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		var err error
		v, _, err = loadShift(q, tx, id, false)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

type shiftInput struct {
	Version  int `json:"version"`
	Readings []struct {
		NozzleID string  `json:"nozzleId"`
		Closing  tax.Dec `json:"closing"`
		Testing  tax.Dec `json:"testing"`
		Operator string  `json:"operator"`
		// Amount As Per Company: what the oil company's system shows for the nozzle this shift.
		CompanyAmount tax.Dec `json:"companyAmount"`
		// The tank the testing litres went back into, when not the nozzle's own.
		TestingTankID string `json:"testingTankId"`
		// Salesmen who took the nozzle over during the shift: from this meter reading on, it is theirs.
		Handovers []struct {
			AtReading tax.Dec `json:"atReading"`
			Salesman  string  `json:"salesman"`
		} `json:"handovers"`
		// A meter replaced or reset during the shift: the old meter's last reading, the new one's
		// first, and why.
		MeterChange *struct {
			OldReading tax.Dec `json:"oldReading"`
			NewReading tax.Dec `json:"newReading"`
			Reason     string  `json:"reason"`
		} `json:"meterChange"`
	} `json:"readings"`
	// Bills are lines of approved sales invoices of the branch on the pump day; each line counts
	// toward one shift only, at the litres it carries.
	Bills []struct {
		InvoiceID string `json:"invoiceId"`
		LineNo    int    `json:"lineNo"`
	} `json:"bills"`
	// Credit slips: litres a credit customer's vehicle took, at the pump rate in effect.
	Slips []struct {
		SlipNo     string  `json:"slipNo"`
		Category   string  `json:"category"` // customer (default), manager, supervisor, dsm, driver or employee
		CustomerID string  `json:"customerId"`
		EmployeeID string  `json:"employeeId"` // the staff member a non-customer category names
		Vehicle    string  `json:"vehicle"`
		ItemID     string  `json:"itemId"`
		RateType   string  `json:"rateType"` // day, up, down, manual; empty or pump/customer: the pump rate less the customer's discount
		Litres     tax.Dec `json:"litres"`
		Amount     tax.Dec `json:"amount"` // with the new rate types, the amount may be given in place of the litres
		Rate       tax.Dec `json:"rate"`   // needed only when the rate changed during the shift, or a manual rate
		Site       string  `json:"site"`   // where a bowser delivered; needed at a Fuel On Call Delivery branch
		Charge     tax.Dec `json:"charge"` // a delivery charge, tax included; empty takes the branch's rate a litre
		// Where the bowser delivered, as the driver's phone placed it, and when.
		Latitude   tax.Dec    `json:"latitude"`
		Longitude  tax.Dec    `json:"longitude"`
		PinnedAt   *time.Time `json:"pinnedAt"`
		OrderID    string     `json:"orderId"`    // the booked order the delivery fulfils, wholly or in part
		Salesman   string     `json:"salesman"`   // who filled, as named on the readings
		Machine    string     `json:"machine"`    // the machine or generator filled at the site
		ReceivedBy string     `json:"receivedBy"` // who signed for it: the delivery proof
	} `json:"slips"`
	// A Fuel On Call trip: the driver and the bowser vehicle's km at the start and end.
	Trip *struct {
		Driver  string  `json:"driver"`
		Helper  string  `json:"helper"`
		KmStart tax.Dec `json:"kmStart"`
		KmEnd   tax.Dec `json:"kmEnd"`
	} `json:"trip"`
	// Meter readings at each rate change inside the shift.
	RateReadings []struct {
		NozzleID string  `json:"nozzleId"`
		RateID   string  `json:"rateId"`
		Reading  tax.Dec `json:"reading"`
	} `json:"rateReadings"`
	Resolutions []struct {
		ItemID string  `json:"itemId"`
		Kind   string  `json:"kind"`
		Litres string  `json:"litres"` // a variance may be negative (excess)
		Rate   tax.Dec `json:"rate"`
		Reason string  `json:"reason"`
	} `json:"resolutions"`
	Allocations []struct {
		TankID string  `json:"tankId"`
		Litres tax.Dec `json:"litres"`
	} `json:"allocations"`
	// Other products sold over the counter: lubricants, 2T oil, AdBlue. Rate tax included.
	CounterSales []struct {
		ItemID string  `json:"itemId"`
		Qty    tax.Dec `json:"qty"`
		Rate   tax.Dec `json:"rate"`
	} `json:"counterSales"`
	Tenders []struct {
		MopID     string  `json:"mopId"` // a branch MOP; its kind gives the mode
		Mode      string  `json:"mode"`
		Amount    tax.Dec `json:"amount"`
		Reference string  `json:"reference"`
		Salesman  string  `json:"salesman"` // who handed it in, as named on the readings
	} `json:"tenders"`
	// Cash in and out besides sales, each naming who or what it is for: a collection its customer,
	// an employee payment or a shortage the employee, an expense, return or transfer out its account.
	CashLines []struct {
		Kind       string  `json:"kind"`
		Amount     tax.Dec `json:"amount"`
		Note       string  `json:"note"`
		CustomerID string  `json:"customerId"`
		EmployeeID string  `json:"employeeId"`
		AccountID  string  `json:"accountId"`
		SupplierID string  `json:"supplierId"` // a party payment's party
		Mode       string  `json:"mode"`       // a collection's or party payment's mode; cash when none
		// Correction Mode rework: the person category and its particular (Credit Receipt, DSM Shortage,
		// Payment Made), the transaction mode, and an expense particular (Shift Expenses).
		Category  string `json:"category"`
		PartyID   string `json:"partyId"`
		MopID     string `json:"mopId"`
		ExpenseID string `json:"expenseId"`
	} `json:"cashLines"`
	// Rounding off and invoice differences: kind, a signed amount and the income or expense account.
	Adjustments []struct {
		Kind      string  `json:"kind"`
		MopID     string  `json:"mopId"` // an adjustment transaction mode (Rounding Off, Meter Variance...); its account is used
		Amount    tax.Dec `json:"amount"`
		AccountID string  `json:"accountId"`
		Note      string  `json:"note"`
	} `json:"adjustments"`
	FleetLines  []fleetLineIn `json:"fleetLines"`
	CountedCash tax.Dec       `json:"countedCash"`
	// The counted cash by denomination (rupee note or coin -> how many); its total is the counted cash.
	CashCount map[string]int `json:"cashCount"`
	// Corrections: a correction of the posted sale, money and meters, saved in place of the posted
	// vouchers (FP-28). Read only where correctionSave says it is supported.
	Corrections json.RawMessage `json:"corrections"`
	// CorrectionRound is the correction round the form was opened in (FP-31): a correction is refused
	// when the shift has moved to another round since, as it is when its version moved.
	CorrectionRound *int `json:"correctionRound"`
}

// saveShift replaces what an open shift holds. A summary sale or credit slip uses a pump rate in
// effect during the shift (the one it opened at, or one a rate change brought in), and its amount is
// litres times that rate.
func (h *Handler) saveShift(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in shiftInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var out shiftView
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		v, _, err := loadShift(q, tx, id, true)
		if err != nil {
			return err
		}
		if v.Status == "recovery" {
			return recoveryRequired(v.No)
		}
		if !v.editable() {
			return problem(http.StatusConflict, "shift_closed", "This shift is closed.")
		}
		if in.Version != v.Version {
			return problem(http.StatusConflict, "changed_meanwhile", "Someone else saved this shift. Open it again and repeat your change.")
		}
		if hasCorrections(in.Corrections) && v.Status != "correction" {
			return problem(http.StatusUnprocessableEntity, "not_in_correction", "Only a shift reopened for correction takes a correction of its posted entries.")
		}
		if hasCorrections(in.Corrections) && (in.CorrectionRound == nil || *in.CorrectionRound != v.Round) {
			return problem(http.StatusConflict, "changed_meanwhile", "This shift is in another correction round than the one you opened. Nothing was saved; open it again and repeat your correction.")
		}
		if v.Status == "correction" {
			return amendPending() // nothing is changed: the posted vouchers stay linked to these entries
		}
		shiftDay, err := time.Parse(tax.DateLayout, v.Header.Day)
		if err != nil {
			shiftDay = tax.Today()
		}
		checks := fleetChecks{manual: q.branchAllowed(ResShift, authz.Approve, v.BranchID), day: shiftDay}
		f := fieldErrors{}
		items := map[uuid.UUID]bool{}
		for _, rd := range v.Readings {
			items[rd.ItemID] = true
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM pump_reading_handovers WHERE shift_id = $1`, id); err != nil {
			return err
		}
		openings := map[uuid.UUID]int64{}
		for _, rv := range v.Readings {
			openings[rv.NozzleID], _ = tax.ParseFixed(rv.Opening, 3)
		}
		// In the correction of an earlier shift only money is corrected: a meter reading, testing
		// figure, meter change or tank allocation that differs from the one saved is refused.
		if v.MetersLocked {
			saved := map[string]readingView{}
			for _, rv := range v.Readings {
				saved[rv.NozzleID.String()] = rv
			}
			same := func(a, b string, scale int) bool { // an empty figure reads as zero
				num := func(v string) (int64, error) {
					if v = strings.TrimSpace(v); v == "" {
						return 0, nil
					}
					return tax.ParseFixed(v, scale)
				}
				x, e1 := num(a)
				y, e2 := num(b)
				return e1 == nil && e2 == nil && x == y
			}
			for i, rd := range in.Readings {
				rv, ok := saved[rd.NozzleID]
				if !ok || !same(string(rd.Closing), deref(rv.Closing), 3) || !same(string(rd.Testing), rv.Testing, 3) || (rd.MeterChange != nil) != (rv.MeterChange != nil) {
					f[fmt.Sprintf("readings.%d", i)] = "Shifts after this one follow its meters, so its meter readings, testing and meter change stay as they are; only money is corrected."
				}
			}
			allocs := map[string]string{}
			for _, a := range v.Allocations {
				allocs[a.TankID.String()] = a.Litres
			}
			for i, a := range in.Allocations {
				if l, ok := allocs[a.TankID]; !ok || !same(string(a.Litres), l, 3) || len(in.Allocations) != len(v.Allocations) {
					f[fmt.Sprintf("allocations.%d", i)] = "Shifts after this one follow its stock, so its tank allocations stay as they are; only money is corrected."
				}
			}
			if len(f) > 0 {
				return f
			}
		}
		for i, rd := range in.Readings {
			key := fmt.Sprintf("readings.%d", i)
			nz, err := uuid.Parse(rd.NozzleID)
			if err != nil {
				f[key] = "Choose a nozzle of this shift."
				continue
			}
			var closing any
			if rd.Closing != "" {
				closing = qty(rd.Closing, f, key)
			}
			testing := int64(0)
			if rd.Testing != "" {
				testing = qty(rd.Testing, f, key)
			}
			var oldR, newR any
			reason := ""
			if c := rd.MeterChange; c != nil {
				oldR, newR = qty(c.OldReading, f, key), qty(c.NewReading, f, key)
				if reason = strings.TrimSpace(c.Reason); reason == "" || len([]rune(reason)) > 200 {
					f[key] = "Say why the meter was replaced or reset."
				}
			}
			if len(f) > 0 {
				continue
			}
			// A changed testing figure or meter change needs its approval again; who changed it is kept.
			tag, err := tx.Exec(q.ctx, `UPDATE pump_readings SET closing = $3::numeric / 1000, testing = $4::numeric / 1000, operator = NULLIF($5, ''),
				change_old = $6::numeric / 1000, change_new = $7::numeric / 1000, change_reason = NULLIF($8, ''),
				testing_ok_by = CASE WHEN testing IS DISTINCT FROM $4::numeric / 1000 THEN NULL ELSE testing_ok_by END,
				change_ok_by = CASE WHEN (change_old, change_new, change_reason) IS DISTINCT FROM ($6::numeric / 1000, $7::numeric / 1000, NULLIF($8, '')) THEN NULL ELSE change_ok_by END,
				updated_by = CASE WHEN closing IS DISTINCT FROM $3::numeric / 1000 OR testing IS DISTINCT FROM $4::numeric / 1000
				  OR (change_old, change_new, change_reason) IS DISTINCT FROM ($6::numeric / 1000, $7::numeric / 1000, NULLIF($8, '')) THEN $9 ELSE updated_by END
				WHERE shift_id = $1 AND nozzle_id = $2`, id, nz, closing, testing, strings.TrimSpace(rd.Operator), oldR, newR, reason, q.p.UserID)
			if err != nil {
				if rd.MeterChange != nil {
					return fieldErrors{key: "The old meter's last reading is not below the opening, the closing is not below the new meter's first reading, and testing fits inside the litres pumped."}
				}
				return fieldErrors{key: "The closing reading must not be below the opening, and testing must fit inside the litres pumped."}
			}
			var company any
			if strings.TrimSpace(string(rd.CompanyAmount)) != "" {
				ff := fieldErrors{}
				company = money(rd.CompanyAmount, ff, key)
				if len(ff) > 0 || company.(int64) < 0 {
					return fieldErrors{key + ".companyAmount": "Give the amount as per the company with up to 2 decimals, not below zero."}
				}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE pump_readings SET company_amount = $3::numeric / 100 WHERE shift_id = $1 AND nozzle_id = $2`, id, nz, company); err != nil {
				return err
			}
			if rd.MeterChange != nil {
				q.audit(tx, "meter_changed", "pump_nozzle", nz.String(), map[string]any{"shift": id, "old": tax.FormatFixed(oldR.(int64), tax.ScaleQty),
					"new": tax.FormatFixed(newR.(int64), tax.ScaleQty), "reason": reason})
			}
			if tag.RowsAffected() == 0 {
				f[key] = "Choose a nozzle of this shift."
				continue
			}
			// Testing litres go back into the nozzle's tank unless another tank of the same product at the
			// branch is named.
			var testTank *uuid.UUID
			if t := strings.TrimSpace(rd.TestingTankID); t != "" {
				tt, err := uuid.Parse(t)
				var ok bool
				if err == nil {
					if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_tanks t JOIN pump_readings r ON r.item_id = t.item_id AND r.shift_id = $1 AND r.nozzle_id = $2
						JOIN pump_shifts s ON s.id = r.shift_id WHERE t.id = $3 AND t.branch_id = s.branch_id AND t.is_active)`, id, nz, tt).Scan(&ok); err != nil {
						return err
					}
				}
				if !ok {
					f[key] = "Testing goes back into an active tank of the same product at this branch."
					continue
				}
				testTank = &tt
			}
			if _, err := tx.Exec(q.ctx, `UPDATE pump_readings SET testing_tank_id = CASE WHEN $3::uuid = tank_id THEN NULL ELSE $3 END WHERE shift_id = $1 AND nozzle_id = $2`, id, nz, testTank); err != nil {
				return err
			}
			// Handovers run upward from the opening, each to another salesman, before the closing.
			last, prev := openings[nz], strings.TrimSpace(rd.Operator)
			for _, hd := range rd.Handovers {
				at := qty(hd.AtReading, f, key)
				name := strings.TrimSpace(hd.Salesman)
				switch {
				case rd.MeterChange != nil:
					f[key] = "A nozzle whose meter changed in the shift is not handed over; split it into another shift."
				case prev == "":
					f[key] = "Name the salesman who had the nozzle from the opening before a handover."
				case name == "" || len([]rune(name)) > 80 || strings.EqualFold(name, prev):
					f[key] = "A handover names another salesman, in up to 80 characters."
				case at <= last || closing != nil && at >= closing.(int64):
					f[key] = "Each handover reading is above the opening and the one before, and below the closing."
				}
				if _, bad := f[key]; bad {
					break
				}
				if _, err := tx.Exec(q.ctx, `INSERT INTO pump_reading_handovers (company_id, shift_id, nozzle_id, at_reading, salesman) VALUES ($1, $2, $3, $4::numeric / 1000, $5)`,
					q.company, id, nz, at, name); err != nil {
					return err
				}
				last, prev = at, name
			}
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM pump_rate_readings WHERE shift_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM pump_trips WHERE shift_id = $1`, id); err != nil {
			return err
		}
		if t := in.Trip; t != nil {
			driver, helper := strings.TrimSpace(t.Driver), strings.TrimSpace(t.Helper)
			start, err1 := tax.ParseFixed(string(t.KmStart), 1)
			var end *int64
			var err2 error
			if strings.TrimSpace(string(t.KmEnd)) != "" {
				var e int64
				e, err2 = tax.ParseFixed(string(t.KmEnd), 1)
				end = &e
			}
			switch {
			case !v.Delivery:
				f["trip"] = "Only a Fuel On Call Delivery branch keeps a trip log."
			case driver == "" || len([]rune(driver)) > 80 || len([]rune(helper)) > 80:
				f["trip"] = "Give the driver's name, up to 80 characters."
			case err1 != nil || start < 0 || err2 != nil || (end != nil && *end < start):
				f["trip"] = "Give the km at the start and, at the end, a km not below it."
			default:
				if _, err := tx.Exec(q.ctx, `INSERT INTO pump_trips (shift_id, company_id, driver, helper, km_start, km_end) VALUES ($1, $2, $3, NULLIF($4, ''), $5::numeric / 10, $6::numeric / 10)`,
					id, q.company, driver, helper, start, end); err != nil {
					return err
				}
			}
		}
		changes := map[uuid.UUID]rateChangeView{}
		for _, c := range v.RateChanges {
			changes[c.RateID] = c
		}
		type mark struct {
			at      time.Time
			reading int64
			key     string
		}
		marks := map[uuid.UUID][]mark{}
		for i, x := range in.RateReadings {
			key := fmt.Sprintf("rateReadings.%d", i)
			nz, err1 := uuid.Parse(x.NozzleID)
			rid, err2 := uuid.Parse(x.RateID)
			reading := qty(x.Reading, f, key)
			c, ok := changes[rid]
			if err1 != nil || err2 != nil || !ok {
				f[key] = "Choose a nozzle and a rate change of this shift."
				continue
			}
			var item uuid.UUID
			var opening int64
			var closing *int64
			if err := tx.QueryRow(q.ctx, `SELECT item_id, (opening * 1000)::bigint, (closing * 1000)::bigint FROM pump_readings WHERE shift_id = $1 AND nozzle_id = $2`, id, nz).
				Scan(&item, &opening, &closing); err != nil || item != c.ItemID {
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				f[key] = "That nozzle does not pump the product whose rate changed."
				continue
			}
			var jump int64
			if err := tx.QueryRow(q.ctx, `SELECT (jump * 1000)::bigint FROM pump_readings WHERE shift_id = $1 AND nozzle_id = $2`, id, nz).Scan(&jump); err != nil {
				return err
			}
			if jump != 0 {
				f[key] = "This nozzle's meter changed in the shift; give the rate change in a shift of its own meter."
				continue
			}
			if reading < opening || (closing != nil && reading > *closing) {
				f[key] = "The reading at the rate change lies between the opening and closing readings."
				continue
			}
			marks[nz] = append(marks[nz], mark{c.From, reading, key})
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_rate_readings (company_id, shift_id, nozzle_id, rate_id, reading) VALUES ($1, $2, $3, $4, $5::numeric / 1000)
				ON CONFLICT DO NOTHING`, q.company, id, nz, rid, reading); err != nil {
				return err
			}
		}
		for _, list := range marks { // a later rate change has a reading no lower than an earlier one
			sort.Slice(list, func(i, j int) bool { return list[i].at.Before(list[j].at) })
			for i := 1; i < len(list); i++ {
				if list[i].reading < list[i-1].reading {
					f[list[i].key] = "A later rate change has a meter reading no lower than an earlier one."
				}
			}
		}
		// A variance saved again unchanged keeps who entered it and who approved it.
		type varMark struct{ proposed, approved *uuid.UUID }
		kept := map[string]varMark{}
		if rows, err := tx.Query(q.ctx, `SELECT item_id::text || '|' || (litres * 1000)::bigint::text || '|' || reason, proposed_by, approved_by
			FROM pump_resolutions WHERE shift_id = $1 AND kind = 'variance'`, id); err != nil {
			return err
		} else {
			for rows.Next() {
				var k string
				var m varMark
				if err := rows.Scan(&k, &m.proposed, &m.approved); err != nil {
					rows.Close()
					return err
				}
				kept[k] = m
			}
			rows.Close()
		}
		// A counter sale below its price saved again unchanged keeps who entered and approved it.
		keptCounter := map[string]varMark{}
		if rows, err := tx.Query(q.ctx, `SELECT item_id::text || '|' || (qty * 1000)::bigint::text || '|' || (rate * 100)::bigint::text, proposed_by, approved_by
			FROM pump_counter_sales WHERE shift_id = $1 AND list_rate IS NOT NULL`, id); err != nil {
			return err
		} else {
			for rows.Next() {
				var k string
				var m varMark
				if err := rows.Scan(&k, &m.proposed, &m.approved); err != nil {
					rows.Close()
					return err
				}
				keptCounter[k] = m
			}
			rows.Close()
		}
		// A salesman's shortage saved again unchanged keeps who entered and approved it.
		keptShort := map[string]varMark{}
		if rows, err := tx.Query(q.ctx, `SELECT employee_id::text || '|' || (amount * 100)::bigint::text, proposed_by, approved_by
			FROM pump_cash_lines WHERE shift_id = $1 AND kind = 'shortage'`, id); err != nil {
			return err
		} else {
			for rows.Next() {
				var k string
				var m varMark
				if err := rows.Scan(&k, &m.proposed, &m.approved); err != nil {
					rows.Close()
					return err
				}
				keptShort[k] = m
			}
			rows.Close()
		}
		for _, del := range []string{
			`DELETE FROM pump_shift_bills WHERE shift_id = $1`, `DELETE FROM pump_credit_slips WHERE shift_id = $1`, `DELETE FROM pump_resolutions WHERE shift_id = $1`,
			`DELETE FROM pump_tank_allocations WHERE shift_id = $1`, `DELETE FROM pump_tenders WHERE shift_id = $1`, `DELETE FROM pump_counter_sales WHERE shift_id = $1`,
			`DELETE FROM pump_cash_lines WHERE shift_id = $1`, `DELETE FROM pump_adjustments WHERE shift_id = $1`,
		} {
			if _, err := tx.Exec(q.ctx, del, id); err != nil {
				return err
			}
		}
		var day time.Time
		if err := tx.QueryRow(q.ctx, `SELECT day FROM pump_days WHERE id = $1`, v.DayID).Scan(&day); err != nil {
			return err
		}
		for i, b := range in.Bills {
			key := fmt.Sprintf("bills.%d", i)
			inv, err := uuid.Parse(b.InvoiceID)
			if err != nil {
				f[key] = "Choose an approved sales invoice line."
				continue
			}
			if msg, err := countBill(q, tx, id, v.BranchID, day, items, inv, b.LineNo); err != nil {
				return err
			} else if msg != "" {
				f[key] = msg
			}
		}
		// The salesmen named on the readings: a tender or slip may name one of them as who handed it in.
		salesmen := salesmanSet{}
		if rows, err := tx.Query(q.ctx, `SELECT operator FROM pump_readings WHERE shift_id = $1 AND operator IS NOT NULL
			UNION SELECT salesman FROM pump_reading_handovers WHERE shift_id = $1`, id); err != nil {
			return err
		} else {
			names, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			for _, n := range names {
				salesmen[strings.ToLower(strings.TrimSpace(n))] = n
			}
		}
		var delivery struct {
			item *uuid.UUID
			rate *int64 // paise a litre
		}
		if len(in.Slips) > 0 {
			if err := tx.QueryRow(q.ctx, `SELECT delivery_item_id, (delivery_rate * 100)::bigint FROM pump_branches WHERE branch_id = $1`, v.BranchID).
				Scan(&delivery.item, &delivery.rate); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		for i, sl := range in.Slips {
			key := fmt.Sprintf("slips.%d", i)
			slipSM, ok := salesmen.pick(sl.Salesman)
			if !ok {
				f[key] = "Name a salesman given on this shift's readings."
				continue
			}
			// A delivery that fulfils a booked order takes its customer, product, site and vehicle
			// from the order unless it gives them.
			var order *uuid.UUID
			if strings.TrimSpace(sl.OrderID) != "" {
				oid, err := uuid.Parse(sl.OrderID)
				var o struct {
					branch, cust, item uuid.UUID
					status, site, vhcl string
				}
				if err == nil {
					err = tx.QueryRow(q.ctx, `SELECT branch_id, customer_id, item_id, status, site, vehicle FROM pump_orders WHERE id = $1`, oid).
						Scan(&o.branch, &o.cust, &o.item, &o.status, &o.site, &o.vhcl)
				}
				if err != nil || o.branch != v.BranchID {
					if err != nil && !errors.Is(err, pgx.ErrNoRows) && !strings.Contains(err.Error(), "invalid UUID") {
						return err
					}
					f[key] = "Choose a booked order of this branch."
					continue
				}
				if o.status != "booked" && o.status != "part_delivered" {
					f[key] = "That order is " + strings.ReplaceAll(o.status, "_", " ") + "."
					continue
				}
				if sl.CustomerID == "" {
					sl.CustomerID = o.cust.String()
				}
				if sl.ItemID == "" {
					sl.ItemID = o.item.String()
				}
				if strings.TrimSpace(sl.Site) == "" {
					sl.Site = o.site
				}
				if strings.TrimSpace(sl.Vehicle) == "" {
					sl.Vehicle = o.vhcl
				}
				if sl.CustomerID != o.cust.String() || sl.ItemID != o.item.String() {
					f[key] = "A delivery for an order goes to that order's customer, with its product."
					continue
				}
				order = &oid
			}
			cat := strings.TrimSpace(sl.Category)
			if cat == "" {
				cat = "customer"
			}
			item, err1 := uuid.Parse(sl.ItemID)
			no, vehicle, site := strings.TrimSpace(sl.SlipNo), strings.ToUpper(strings.TrimSpace(sl.Vehicle)), strings.TrimSpace(sl.Site)
			if (v.Delivery && site == "") || len([]rune(site)) > 120 {
				f[key] = "Give the site the bowser delivered to, up to 120 characters."
				continue
			}
			if err1 != nil || !items[item] || no == "" || vehicle == "" || len([]rune(no)) > 50 || len([]rune(vehicle)) > 15 {
				f[key] = "Give the challan number (up to 50), the vehicle number (up to 15) and a product of this shift."
				continue
			}
			var cust, emp *uuid.UUID
			pid := sl.CustomerID
			if cat != "customer" {
				pid = sl.EmployeeID
				if order != nil {
					f[key] = "A delivery for a booked order goes to that order's customer."
					continue
				}
			}
			who, msg, err := pickPerson(q, tx, v.BranchID, cat, pid, shiftDay, "", "customer", "manager", "supervisor", "dsm", "driver", "employee")
			if err != nil {
				return err
			}
			if msg != "" {
				f[key] = msg
				continue
			}
			cust, emp = who.customer, who.employee
			if cust != nil {
				if msg, err := vehicleAllowed(q, tx, *cust, vehicle); err != nil {
					return err
				} else if msg != "" {
					f[key] = msg
					continue
				}
			}
			var l, r int64
			rateType := strings.TrimSpace(sl.RateType)
			if rateType == "" || rateType == "pump" || rateType == "customer" {
				l = qty(sl.Litres, f, key)
				if l <= 0 {
					f[key] = "Give the litres."
					continue
				}
				// A customer's agreed discount a litre comes off the pump rate. A slip saved again gives back
				// its discounted rate: the pump rate it came from is that plus the discount.
				var disc int64
				if cust != nil {
					if err := tx.QueryRow(q.ctx, `SELECT (discount * 100)::bigint FROM pump_customer_discounts WHERE customer_id = $1 AND item_id = $2`, *cust, item).Scan(&disc); err != nil && !errors.Is(err, pgx.ErrNoRows) {
						return err
					}
				}
				given := sl.Rate
				if g := strings.TrimSpace(string(given)); g != "" && disc > 0 {
					if gv, err := tax.ParseFixed(g, 2); err == nil {
						if _, ok := matchRate(v.rates[item], gv+disc); ok {
							given = tax.Dec(tax.Money(gv + disc))
						}
					}
				}
				var msg string
				r, msg = pickRate(v.rates[item], given)
				if msg != "" {
					f[key] = msg
					continue
				}
				if disc >= r {
					f[key] = "The customer's discount is not below the pump rate."
					continue
				}
				r -= disc
				rateType = "pump"
				if disc > 0 {
					rateType = "customer"
				}
			} else {
				ls, rt, _, msg := fuelCalc(v.rates[item], fuelLine{RateType: rateType, Rate: sl.Rate, Litres: sl.Litres, Amount: sl.Amount}, checks.manual)
				if msg != "" {
					f[key] = msg
					continue
				}
				l, r = ls, rt
			}
			// A delivery charge (tax included): the one given, or the branch's rate a litre.
			var charge int64
			if strings.TrimSpace(string(sl.Charge)) != "" {
				charge = money(sl.Charge, f, key)
				if charge < 0 {
					f[key] = "A delivery charge is not below zero."
					continue
				}
			} else if delivery.rate != nil {
				charge = tax.MulDiv(l, *delivery.rate, 1, 1000)
			}
			if charge > 0 && delivery.item == nil {
				f[key] = "Choose the delivery charge item in Fuel station setup first."
				continue
			}
			// A delivery's pin: both coordinates or neither, with when it was taken, not later than now.
			var lat, lng any
			var pinned *time.Time
			if strings.TrimSpace(string(sl.Latitude)) != "" || strings.TrimSpace(string(sl.Longitude)) != "" {
				la, e1 := tax.ParseFixed(string(sl.Latitude), 6)
				lo, e2 := tax.ParseFixed(string(sl.Longitude), 6)
				if e1 != nil || e2 != nil || la < -90000000 || la > 90000000 || lo < -180000000 || lo > 180000000 || sl.PinnedAt == nil || sl.PinnedAt.After(time.Now().Add(time.Minute)) {
					f[key] = "Pin the delivery again: its place or time is not valid."
					continue
				}
				lat, lng, pinned = tax.FormatFixed(la, 6), tax.FormatFixed(lo, 6), sl.PinnedAt
			}
			// A delivery for an order takes no more than the order has left: the litres booked, less those
			// given up and those on its other deliveries (on any trip, closed or open). More needs the
			// order amended first.
			if order != nil {
				var left int64
				if err := tx.QueryRow(q.ctx, `SELECT ((o.litres - o.cancelled_litres - COALESCE((SELECT sum(s.litres) FROM pump_credit_slips s WHERE s.order_id = o.id), 0)) * 1000)::bigint
					FROM pump_orders o WHERE o.id = $1 FOR UPDATE`, *order).Scan(&left); err != nil {
					return err
				}
				if l > left {
					f[key] = "The order has " + litresText(max(left, 0)) + " L left to deliver; amend the order before delivering more."
					continue
				}
			}
			machine, receivedBy := strings.TrimSpace(sl.Machine), strings.TrimSpace(sl.ReceivedBy)
			if len([]rune(machine)) > 60 || len([]rune(receivedBy)) > 80 {
				f[key] = "Give the machine in up to 60 characters and who signed in up to 80."
				continue
			}
			// litres × rate plus the charge, to the nearest rupee as every invoice total is
			amount := tax.MulDiv(tax.MulDiv(l, r, 1, 1000)+charge, 1, 1, 100) * 100
			if _, err := tx.Exec(q.ctx, `SAVEPOINT pump_slip`); err != nil {
				return err
			}
			_, err = tx.Exec(q.ctx, `INSERT INTO pump_credit_slips (company_id, shift_id, branch_id, slip_no, customer_id, vehicle, site, item_id, litres, rate, amount, charge, order_id,
				latitude, longitude, pinned_at, salesman, machine, received_by, rate_type, category, employee_id)
				VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, $9::numeric / 1000, $10::numeric / 100, $11::numeric / 100, $12::numeric / 100, $13, $14::numeric, $15::numeric, $16, $17, NULLIF($18, ''), NULLIF($19, ''), $20, $21, $22)`,
				q.company, id, v.BranchID, no, cust, vehicle, site, item, l, r, amount, charge, order, lat, lng, pinned, slipSM, machine, receivedBy, rateType, cat, emp)
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				if _, err := tx.Exec(q.ctx, `ROLLBACK TO SAVEPOINT pump_slip`); err != nil {
					return err
				}
				if strings.Contains(pg.ConstraintName, "order_id") {
					f[key] = "That order is already on another delivery."
				} else {
					f[key] = "Slip " + no + " is already used at this branch."
				}
				continue
			}
			if err != nil {
				return err
			}
		}
		for i, x := range in.CounterSales {
			key := fmt.Sprintf("counterSales.%d", i)
			item, err := uuid.Parse(x.ItemID)
			n := qty(x.Qty, f, key)
			rate := money(x.Rate, f, key)
			if err != nil || n <= 0 || rate <= 0 {
				f[key] = "Give the product, how many and the rate (tax included)."
				continue
			}
			if items[item] {
				f[key] = "A fuel of the nozzles is sold through the meters, not over the counter."
				continue
			}
			var ok bool
			var price int64 // the item's price with its tax, paise
			if err := tx.QueryRow(q.ctx, `SELECT true, (round(sale_price * (100 + gst_rate) / 100, 2) * 100)::bigint FROM items WHERE id = $1 AND kind = 'goods' AND is_active`, item).
				Scan(&ok, &price); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if !ok {
				f[key] = "Choose an active product."
				continue
			}
			// quantity (thousandths) × paise each, to the nearest rupee as every invoice total is
			amount := tax.MulDiv(tax.MulDiv(n, rate, 1, 1000), 1, 1, 100) * 100
			// Below the item's price, the sale waits for someone other than who entered it.
			var list any
			var m varMark
			if price > 0 && rate < price {
				list = price
				var found bool
				if m, found = keptCounter[fmt.Sprintf("%s|%d|%d", item, n, rate)]; !found {
					uid := q.p.UserID
					m = varMark{proposed: &uid}
				}
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_counter_sales (company_id, shift_id, item_id, qty, rate, amount, list_rate, proposed_by, approved_by)
				VALUES ($1, $2, $3, $4::numeric / 1000, $5::numeric / 100, $6::numeric / 100, $7::numeric / 100, $8, $9)`, q.company, id, item, n, rate, amount, list, m.proposed, m.approved); err != nil {
				return err
			}
		}
		for i, x := range in.Resolutions {
			key := fmt.Sprintf("resolutions.%d", i)
			item, err := uuid.Parse(x.ItemID)
			neg := strings.HasPrefix(strings.TrimSpace(x.Litres), "-")
			l := qty(tax.Dec(strings.TrimPrefix(strings.TrimSpace(x.Litres), "-")), f, key)
			reason := strings.TrimSpace(x.Reason)
			if err != nil || !items[item] || l == 0 || reason == "" {
				f[key] = "Give a product of this shift, the litres and the reason."
				continue
			}
			switch x.Kind {
			case "summary_sale":
				if neg {
					f[key] = "A summary sale has positive litres."
					continue
				}
				rate, msg := pickRate(v.rates[item], x.Rate)
				if msg != "" {
					f[key] = msg
					continue
				}
				// litres (thousandths) × paise per litre, to the nearest rupee as every invoice total is
				amount := tax.MulDiv(tax.MulDiv(l, rate, 1, 1000), 1, 1, 100) * 100
				if _, err := tx.Exec(q.ctx, `INSERT INTO pump_resolutions (company_id, shift_id, item_id, kind, litres, rate, amount, reason, approved_by)
					VALUES ($1, $2, $3, 'summary_sale', $4::numeric / 1000, $5::numeric / 100, $6::numeric / 100, $7, $8)`,
					q.company, id, item, l, rate, amount, reason, q.p.UserID); err != nil {
					return err
				}
			case "variance":
				if neg {
					l = -l
				}
				m, ok := kept[fmt.Sprintf("%s|%d|%s", item, l, reason)]
				if !ok {
					uid := q.p.UserID
					m = varMark{proposed: &uid}
				}
				if _, err := tx.Exec(q.ctx, `INSERT INTO pump_resolutions (company_id, shift_id, item_id, kind, litres, reason, approved_by, proposed_by) VALUES ($1, $2, $3, 'variance', $4::numeric / 1000, $5, $6, $7)`,
					q.company, id, item, l, reason, m.approved, m.proposed); err != nil {
					return err
				}
			default:
				f[key] = "Choose summary sale or variance."
			}
		}
		for i, a := range in.Allocations {
			key := fmt.Sprintf("allocations.%d", i)
			tank, err := uuid.Parse(a.TankID)
			l := qty(a.Litres, f, key)
			if err != nil {
				f[key] = "Choose a tank of this branch."
				continue
			}
			var tb uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM pump_tanks WHERE id = $1`, tank).Scan(&tb); err != nil || tb != v.BranchID {
				f[key] = "Choose a tank of this branch."
				continue
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_tank_allocations (company_id, shift_id, tank_id, litres) VALUES ($1, $2, $3, $4::numeric / 1000)`, q.company, id, tank, l); err != nil {
				f[key] = "Give each tank once."
			}
		}
		for i, t := range in.Tenders {
			key := fmt.Sprintf("tenders.%d", i)
			var mop *uuid.UUID
			if strings.TrimSpace(t.MopID) != "" {
				m, err := uuid.Parse(t.MopID)
				var kind string
				if err == nil {
					err = tx.QueryRow(q.ctx, `SELECT kind FROM pump_mops WHERE id = $1 AND branch_id = $2 AND active`, m, v.BranchID).Scan(&kind)
				}
				if err != nil && !errors.Is(err, pgx.ErrNoRows) && !strings.HasPrefix(err.Error(), "invalid UUID") {
					return err
				}
				if err != nil {
					f[key] = "Choose an active MOP of this branch."
					continue
				}
				if kind == "allocation" {
					f[key] = "This transaction mode is filled from its own screen (credit sales, fleet sales, shortages, expenses or Cash Loading), not typed in Sales By MOP."
					continue
				}
				if kind == "adjustment" {
					in.Adjustments = append(in.Adjustments, struct {
						Kind      string  `json:"kind"`
						MopID     string  `json:"mopId"`
						Amount    tax.Dec `json:"amount"`
						AccountID string  `json:"accountId"`
						Note      string  `json:"note"`
					}{Kind: "mop", MopID: m.String(), Amount: t.Amount, Note: t.Reference})
					continue
				}
				mop, t.Mode = &m, kind
			}
			a := money(t.Amount, f, key)
			// Credit goes on a credit slip to the customer who owes it, never as an unnamed tender.
			if t.Mode == "credit" {
				f[key] = "Credit goes on a credit slip to the customer who owes it, not as a tender."
				continue
			}
			if t.Mode != "cash" && t.Mode != "upi" && t.Mode != "card" && t.Mode != "fleet" && (t.Mode != "account" || mop == nil) || a <= 0 {
				f[key] = "Choose cash, UPI, card or fleet card and the amount."
				continue
			}
			sm, ok := salesmen.pick(t.Salesman)
			if !ok {
				f[key] = "Name a salesman given on this shift's readings."
				continue
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_tenders (company_id, shift_id, mode, amount, reference, salesman, mop_id) VALUES ($1, $2, $3, $4::numeric / 100, NULLIF($5, ''), $6, $7)`,
				q.company, id, t.Mode, a, strings.TrimSpace(t.Reference), sm, mop); err != nil {
				return err
			}
		}
		var roundLimit int64 = 1000
		if err := tx.QueryRow(q.ctx, `SELECT (rounding_limit * 100)::bigint FROM pump_branches WHERE branch_id = $1`, v.BranchID).Scan(&roundLimit); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		for i, a := range in.Adjustments {
			key := fmt.Sprintf("adjustments.%d", i)
			raw := strings.TrimSpace(string(a.Amount))
			n, perr := tax.ParseFixed(strings.TrimPrefix(raw, "-"), 2)
			if perr != nil || n == 0 {
				f[key] = "Give the difference in rupees: positive when less was collected than the nozzle sale, negative when more."
				continue
			}
			if strings.HasPrefix(raw, "-") {
				n = -n
			}
			var mop *uuid.UUID
			if s := strings.TrimSpace(a.MopID); s != "" {
				a.Kind = "mop"
				m, err := uuid.Parse(s)
				var acc *uuid.UUID
				if err == nil {
					err = tx.QueryRow(q.ctx, `SELECT account_id FROM pump_mops WHERE id = $1 AND branch_id = $2 AND active AND kind = 'adjustment'`, m, v.BranchID).Scan(&acc)
				}
				if err != nil && !errors.Is(err, pgx.ErrNoRows) && !strings.HasPrefix(err.Error(), "invalid UUID") {
					return err
				}
				if err != nil || acc == nil {
					f[key] = "Choose an active adjustment mode of this branch that names its account."
					continue
				}
				mop, a.AccountID = &m, acc.String()
			}
			if a.Kind != "rounding" && a.Kind != "difference" && a.Kind != "mop" {
				f[key] = "Choose rounding off, invoice difference or an adjustment mode."
				continue
			}
			if a.Kind == "rounding" && (n > roundLimit || n < -roundLimit) {
				f[key] = fmt.Sprintf("Rounding off is up to ₹%s at this branch; put a larger amount as the invoice difference.", tax.Money(roundLimit))
				continue
			}
			acc, err := uuid.Parse(a.AccountID)
			var nature string
			if err == nil {
				err = tx.QueryRow(q.ctx, `SELECT nature FROM accounts WHERE id = $1 AND company_id = $2 AND is_active`, acc, q.company).Scan(&nature)
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) && !strings.HasPrefix(err.Error(), "invalid UUID") {
				return err
			}
			if err != nil || nature != "income" && nature != "expense" {
				f[key] = "Choose an active income or expense account: the difference goes to profit and loss."
				continue
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_adjustments (company_id, shift_id, kind, amount, account_id, note, mop_id) VALUES ($1, $2, $3, $4::numeric / 100, $5, NULLIF($6, ''), $7)`,
				q.company, id, a.Kind, n, acc, strings.TrimSpace(a.Note), mop); err != nil {
				return err
			}
		}
		if err := saveFleetLines(q, tx, id, v.BranchID, v.rates, in.FleetLines, f, checks); err != nil {
			return err
		}
		for i, c := range in.CashLines {
			key := fmt.Sprintf("cashLines.%d", i)
			a := money(c.Amount, f, key)
			note := strings.TrimSpace(c.Note)
			if a <= 0 {
				f[key] = "Give the amount."
				continue
			}
			if len([]rune(note)) > 250 {
				f[key] = "Keep the remarks to 250 characters."
				continue
			}
			legacy := c.Kind == "employee_payment" || c.Kind == "return" || c.Kind == "transfer_out" || c.Kind == "excess"
			if note == "" && legacy {
				f[key] = "Give the amount and what it was for."
				continue
			}
			mode := strings.TrimSpace(c.Mode)
			if mode == "" {
				mode = "cash"
			}
			var mop *uuid.UUID
			if s := strings.TrimSpace(c.MopID); s != "" && (c.Kind == "collection" || c.Kind == "party_payment") {
				use := map[string]string{"collection": "receipt", "party_payment": "payment"}[c.Kind]
				p, msg, err := pickPerson(q, tx, v.BranchID, "mode", s, shiftDay, use, "mode")
				if err != nil {
					return err
				}
				if msg != "" {
					f[key] = "Choose a transaction mode that may " + map[string]string{"receipt": "take a receipt.", "payment": "make a payment."}[use]
					continue
				}
				mop = p.mop
				switch p.mopKind {
				case "cash", "upi", "card":
					mode = p.mopKind
				default:
					mode = "transfer"
				}
			}
			if mode != "cash" && mode != "upi" && mode != "card" && mode != "cheque" && mode != "transfer" || mode != "cash" && c.Kind != "collection" && c.Kind != "party_payment" {
				f[key] = "Only a credit receipt or a party payment can be by UPI, card, cheque or transfer."
				continue
			}
			var supplier, expense *uuid.UUID
			var ref cashRef
			var category *string
			cat := strings.TrimSpace(c.Category)
			switch {
			case c.Kind == "party_payment" || c.Kind == "collection" && cat != "" || c.Kind == "shortage" && cat != "":
				allowed := map[string][]string{
					"party_payment": {"customer", "supplier", "manager", "supervisor", "dsm", "driver", "employee"},
					"collection":    {"customer", "manager", "supervisor", "dsm", "driver", "employee"},
					"shortage":      {"manager", "supervisor", "dsm", "driver", "employee"},
				}[c.Kind]
				pid := c.PartyID
				if cat == "" { // a party payment saved before the rework names a supplier
					cat, pid = "supplier", c.SupplierID
				}
				p, msg, err := pickPerson(q, tx, v.BranchID, cat, pid, shiftDay, "", allowed...)
				if err != nil {
					return err
				}
				if msg != "" {
					f[key] = msg
					continue
				}
				supplier, ref.customer, ref.employee, category = p.supplier, p.customer, p.employee, &cat
				if note == "" {
					note = p.name
				}
			case c.Kind == "expense" && strings.TrimSpace(c.ExpenseID) != "":
				eid, err := uuid.Parse(c.ExpenseID)
				var acc uuid.UUID
				var name string
				if err == nil {
					err = tx.QueryRow(q.ctx, `SELECT x.account_id, x.head || ': ' || x.particular FROM pump_expense_items x JOIN accounts a ON a.id = x.account_id
						WHERE x.id = $1 AND x.company_id = $2 AND x.active AND a.is_active AND a.nature = 'expense'`, eid, q.company).Scan(&acc, &name)
				}
				if err != nil && !errors.Is(err, pgx.ErrNoRows) && !strings.HasPrefix(err.Error(), "invalid UUID") {
					return err
				}
				if err != nil {
					f[key] = "Choose an active expense particular whose account is an active expense account (Petroleum masters, Expense heads)."
					continue
				}
				expense, ref.account = &eid, &acc
				if note == "" {
					note = name
				}
			default:
				if note == "" && c.Kind == "expense" {
					f[key] = "Choose the expense head and particular, or give the account and what it was for."
					continue
				}
				var msg string
				var err error
				ref, msg, err = cashLineRef(q, tx, v.BranchID, day, c.Kind, c.CustomerID, c.EmployeeID, c.AccountID)
				if err != nil {
					return err
				}
				if msg != "" {
					f[key] = msg
					continue
				}
				if note == "" {
					note = map[string]string{"collection": "Credit receipt", "shortage": "DSM shortage"}[c.Kind]
				}
			}
			prop, appr := &q.p.UserID, (*uuid.UUID)(nil)
			if c.Kind == "shortage" && ref.employee != nil {
				if m, ok := keptShort[ref.employee.String()+"|"+strconv.FormatInt(a, 10)]; ok {
					prop, appr = m.proposed, m.approved
				}
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_cash_lines (company_id, shift_id, kind, amount, note, customer_id, employee_id, account_id, proposed_by, approved_by, mode, supplier_id,
				category, mop_id, expense_id)
				VALUES ($1, $2, $3, $4::numeric / 100, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`, q.company, id, c.Kind, a, note, ref.customer, ref.employee, ref.account, prop, appr, mode, supplier,
				category, mop, expense); err != nil {
				return err
			}
		}
		var counted any
		if in.CountedCash != "" {
			counted = money(in.CountedCash, f, "countedCash")
		}
		var count any
		if len(in.CashCount) > 0 {
			var total int64
			for d, n := range in.CashCount {
				if !denominations[d] || n < 0 || n > 100000 {
					f["cashCount"] = "Count notes and coins of ₹2000, 500, 200, 100, 50, 20, 10, 5, 2 and 1 only."
					break
				}
				v, _ := strconv.Atoi(d)
				total += int64(v) * int64(n) * 100
			}
			c, ok := counted.(int64)
			if _, bad := f["cashCount"]; !bad && (!ok || c != total) {
				f["cashCount"] = "The notes and coins add up to ₹" + tax.Money(total) + "; that is the counted cash."
			}
			count = in.CashCount
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_shifts SET counted_cash = $2::numeric / 100, cash_count = $3, version = version + 1 WHERE id = $1`, id, counted, count); err != nil {
			return err
		}
		q.audit(tx, "shift_saved", "pump_shift", id.String(), map[string]any{"readings": len(in.Readings), "bills": len(in.Bills), "resolutions": len(in.Resolutions)})
		out, _, err = loadShift(q, tx, id, false)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// closeShift closes a shift only when its stock, tenders and cash agree.
func (h *Handler) closeShift(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	// The close names the shift's version the screen showed, and it must be the saved version (FPR-09):
	// a close with no version, or against totals someone has saved since, is refused.
	var in struct {
		Version *int `json:"version"`
	}
	if r.ContentLength != 0 && r.Body != nil {
		if !httpx.Decode(w, r, &in) {
			return
		}
	}
	q := begin(r)
	var out shiftView
	err = h.tx(q, ResShift, authz.Approve, func(tx pgx.Tx) error {
		v, _, err := loadShift(q, tx, id, true)
		if err != nil {
			return err
		}
		// One rule for recovery (FPR-12): a shift in recovery, or a correction whose record or postings
		// do not stand (FPR-04, FPR-11), neither closes nor recloses. A reclose posts nothing, so it is
		// only for a round whose own record shows the postings kept and still standing as recorded.
		if v.Recovery != nil {
			return recoveryError(v.No, v.Recovery)
		}
		if !v.editable() {
			return problem(http.StatusConflict, "shift_closed", "This shift is already closed.")
		}
		if in.Version == nil {
			return problem(http.StatusConflict, "version_required", "Open the shift again and close it from there: the close did not say which saved version of the shift it was read at.")
		}
		if *in.Version != v.Version {
			return problem(http.StatusConflict, "changed_meanwhile", "Someone else saved this shift since you opened it. Open it again, check its totals and close it.")
		}
		if len(v.Check.Problems) > 0 {
			return &httpx.Problem{Status: http.StatusConflict, Code: "shift_not_reconciled",
				Message: "The shift cannot close yet: " + strings.Join(v.Check.Problems, " ")}
		}
		var day time.Time
		if err := tx.QueryRow(q.ctx, `SELECT day FROM pump_days WHERE id = $1`, v.DayID).Scan(&day); err != nil {
			return err
		}
		// A bill counted while the shift was open may have been cancelled since.
		var cancelled []string
		rows, err := tx.Query(q.ctx, `SELECT DISTINCT b.doc_ref FROM pump_shift_bills b JOIN sales_invoices i ON i.id = b.invoice_id
			WHERE b.shift_id = $1 AND i.status <> 'posted' ORDER BY 1`, id)
		if err != nil {
			return err
		}
		if cancelled, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if len(cancelled) > 0 {
			return problem(http.StatusConflict, "bill_cancelled", "Invoice "+strings.Join(cancelled, ", ")+" is no longer approved. Remove it from the shift's bills and resolve its litres.")
		}
		// A reclose posts nothing: the first close's vouchers were kept, and the entries behind them could
		// not change in correction (amendPending).
		var numbers, receipts []string
		if v.Status != "correction" {
			if numbers, err = postShiftSales(q, tx, id, v.BranchID, day); err != nil {
				return postErr(err)
			}
			if receipts, err = postShiftCash(q, tx, id, v.BranchID, v.No, day); err != nil {
				return postErr(err)
			}
		}
		// The day's last shift ends with the day (06:00:00 the next date, excluded); another where it was set, or now.
		// A reclose keeps the first close's time: the rates in force while the shift sold run to it, so a
		// rate set after the first close never reprices the corrected shift (the reclose time is kept on
		// its correction round).
		if _, err := tx.Exec(q.ctx, `UPDATE pump_shifts s SET status = 'closed', closed_by = $2, closed_at = CASE WHEN s.status = 'correction' THEN COALESCE(s.closed_at, now()) ELSE now() END,
			end_at = CASE WHEN s.shift_no = d.shifts_planned AND d.end_at > s.start_at THEN d.end_at
			              WHEN s.status = 'correction' THEN COALESCE(s.end_at, s.closed_at, GREATEST(now(), s.start_at + interval '1 minute'))
			              ELSE COALESCE(s.end_at, GREATEST(now(), s.start_at + interval '1 minute')) END,
			version = s.version + 1 FROM pump_days d WHERE d.id = s.day_id AND s.id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		if v.Status == "correction" {
			if err := closeCorrection(q, tx, id, v.Round); err != nil {
				return err
			}
		}
		q.audit(tx, "shift_closed", "pump_shift", id.String(), map[string]any{"summarySales": v.Check.SummarySales, "expectedCash": v.Check.ExpectedCash, "invoices": numbers, "receipts": receipts, "round": v.Round})
		out, _, err = loadShift(q, tx, id, false)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ---------- Dips ----------

// recordDip compares a measured tank level with the book level at that moment: the last accepted
// dip, plus the litres tanker receipts put in since (the dips' difference, or the billed litres of a
// rejected receipt), minus the litres closed shifts took from the tank since. Any difference waits
// for a second person.
func (h *Handler) recordDip(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TankID     string    `json:"tankId"`
		MeasuredAt time.Time `json:"measuredAt"`
		Measured   tax.Dec   `json:"measured"`
		DipMM      tax.Dec   `json:"dipMm"`   // or the rod reading in millimetres, converted by the tank's chart
		WaterMM    tax.Dec   `json:"waterMm"` // water found at the bottom with water-finding paste, in millimetres
		Reference  string    `json:"reference"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	tank, err := uuid.Parse(in.TankID)
	if err != nil {
		f["tankId"] = "Choose a tank."
	}
	if strings.TrimSpace(string(in.DipMM)) == "" {
		qty(in.Measured, f, "measured")
	}
	if in.MeasuredAt.IsZero() || in.MeasuredAt.After(time.Now()) {
		f["measuredAt"] = "Give when the dip was taken, not later than now."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out dipResult
	err = h.tx(q, ResDip, authz.Create, func(tx pgx.Tx) error {
		var err error
		out, err = newDip(q, tx, tank, in.MeasuredAt, in.Measured, in.DipMM, in.WaterMM, in.Reference)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

type dipResult struct {
	ID       uuid.UUID `json:"id"`
	Measured string    `json:"measured"`
	Book     string    `json:"book"`
	Status   string    `json:"status"`
	Diff     string    `json:"difference"`
}

// newDip records a dip of a tank at a time against the book: litres given, or a rod reading in
// millimetres turned into litres by the tank's chart; it waits for a second person when it differs.
func newDip(q *req, tx pgx.Tx, tank uuid.UUID, at time.Time, measuredIn, dipMM, waterMM tax.Dec, reference string) (dipResult, error) {
	var out dipResult
	in := struct {
		MeasuredAt time.Time
		Measured   tax.Dec
		DipMM      tax.Dec
		WaterMM    tax.Dec
		Reference  string
	}{at, measuredIn, dipMM, waterMM, reference}
	byChart := strings.TrimSpace(string(in.DipMM)) != ""
	var measured int64
	if !byChart {
		f := fieldErrors{}
		measured = qty(in.Measured, f, "measured")
		if len(f) > 0 {
			return out, f
		}
	}
	err := func() error {
		var branch uuid.UUID
		var capacity string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, capacity::text FROM pump_tanks WHERE id = $1 AND is_active`, tank).Scan(&branch, &capacity); err != nil {
			return fieldErrors{"tankId": "Choose an active tank."}
		}
		var water *int64
		if s := strings.TrimSpace(string(in.WaterMM)); s != "" {
			w, err := tax.ParseFixed(s, 1)
			if err != nil || w < 0 || w > 99999 {
				return fieldErrors{"waterMm": "Give the water at the bottom in millimetres, or leave it empty."}
			}
			water = &w
		}
		var mm *int64
		if byChart {
			ff := fieldErrors{}
			var err error
			if measured, mm, err = dipInput(q, tx, tank, in.Measured, in.DipMM, ff, "dipMm"); err != nil {
				return err
			}
			if len(ff) > 0 {
				return ff
			}
		}
		// A tank holds no more than its capacity: a dip above it is a mistake in the reading.
		if c, err := tax.ParseFixed(capacity, tax.ScaleQty); err == nil && measured > c {
			return fieldErrors{"measured": "Tank holds " + tax.FormatFixed(c, tax.ScaleQty) + " L; the dip reads more than that."}
		}
		// A dip counts each shift wholly before or after it: none is taken while a shift of the branch
		// that opened before it is still open, or closed after it.
		var spanning *int
		if err := tx.QueryRow(q.ctx, `SELECT s.shift_no FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE d.branch_id = $1 AND s.opened_at < $2
			AND (s.closed_at IS NULL OR s.closed_at > $2) ORDER BY s.opened_at LIMIT 1`, branch, in.MeasuredAt).Scan(&spanning); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if spanning != nil {
			return fieldErrors{"measuredAt": fmt.Sprintf("Shift %d was running at that time; take the dip before it opened or after it closed.", *spanning)}
		}
		var lastAt *time.Time
		var last *string
		if err := tx.QueryRow(q.ctx, `SELECT measured_at, measured::text FROM pump_dips WHERE tank_id = $1 AND status IN ('matched', 'approved') AND measured_at <= $2
			ORDER BY measured_at DESC LIMIT 1`, tank, in.MeasuredAt).Scan(&lastAt, &last); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		moved, err := tankMoved(q, tx, tank, lastAt, in.MeasuredAt)
		if err != nil {
			return err
		}
		p := func(s string) int64 { n, _ := tax.ParseFixed(s, tax.ScaleQty); return n }
		book := moved
		if last != nil {
			book += p(*last)
		}
		status := "matched"
		if last == nil {
			// The first dip of a tank: when it is its product's only tank at the branch, the book is the
			// product's stock there; otherwise the first dip sets the tank's level, and the stock check
			// report compares the tanks' total with the stock.
			var alone bool
			var stock int64
			if err := tx.QueryRow(q.ctx, `SELECT NOT EXISTS (SELECT 1 FROM pump_tanks o WHERE o.branch_id = t.branch_id AND o.item_id = t.item_id AND o.id <> t.id AND o.is_active),
				COALESCE((SELECT (sum(m.qty) * 1000)::bigint FROM stock_moves m WHERE m.item_id = t.item_id AND m.branch_id = t.branch_id AND (m.move_date < ($2 AT TIME ZONE 'Asia/Kolkata')::date OR m.move_date = ($2 AT TIME ZONE 'Asia/Kolkata')::date AND m.created_at <= $2)), 0)
				FROM pump_tanks t WHERE t.id = $1`, tank, in.MeasuredAt).Scan(&alone, &stock); err != nil {
				return err
			}
			book = measured
			if alone {
				book = stock
			} else {
				// A product held in several tanks: the first dip of each is no opening balance until
				// the product's stock is allocated across its tanks and someone else approves that.
				status = "pending"
			}
		}
		if measured != book {
			status = "pending"
		}
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_dips (id, company_id, tank_id, measured_at, measured, dip_mm, book, status, reason, measured_by, water_mm)
			VALUES ($1, $2, $3, $4, $5::numeric / 1000, $6::numeric / 10, $7::numeric / 1000, $8, NULLIF($9, ''), $10, $11::numeric / 10)`,
			out.ID, q.company, tank, in.MeasuredAt, measured, mm, book, status, strings.TrimSpace(in.Reference), q.p.UserID, water); err != nil {
			return err
		}
		out.Measured, out.Book, out.Status, out.Diff = tax.FormatFixed(measured, tax.ScaleQty), tax.FormatFixed(book, tax.ScaleQty), status, signed(measured-book)
		q.audit(tx, "dip_recorded", "pump_tank", tank.String(), map[string]any{"measured": tax.FormatFixed(measured, tax.ScaleQty), "book": out.Book, "status": status})
		return nil
	}()
	return out, err
}

func signed(v int64) string {
	if v < 0 {
		return "-" + tax.FormatFixed(-v, tax.ScaleQty)
	}
	return tax.FormatFixed(v, tax.ScaleQty)
}

// checkDip approves or rejects a dip that differs from the book, by someone other than who took it.
// An approved difference posts as a stock adjustment through the shared stock and ledger engines.
func (h *Handler) checkDip(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "dipID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Approve bool   `json:"approve"`
		Reason  string `json:"reason"`
		Cause   string `json:"cause"` // on approval: evaporation, temperature, shortage, excess or measuring_error
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		reply(w, r, fieldErrors{"reason": "Say why, for example suspected evaporation or a measuring error."})
		return
	}
	causes := map[string]bool{"evaporation": true, "temperature": true, "shortage": true, "excess": true, "measuring_error": true}
	if in.Approve && !causes[in.Cause] {
		reply(w, r, fieldErrors{"cause": "Choose the cause: evaporation, temperature, shortage, excess or measuring error."})
		return
	}
	q := begin(r)
	var out struct {
		Status     string `json:"status"`
		Adjustment string `json:"adjustmentNo"`
	}
	err = h.tx(q, ResDip, authz.Approve, func(tx pgx.Tx) error {
		var status string
		var by *uuid.UUID
		var diff int64
		if err := tx.QueryRow(q.ctx, `SELECT status, measured_by, ((measured - book) * 1000)::bigint FROM pump_dips WHERE id = $1 FOR UPDATE`, id).Scan(&status, &by, &diff); err != nil {
			return err
		}
		// More fuel than the book is an excess; less is never an excess.
		if in.Approve && (diff > 0 && (in.Cause == "evaporation" || in.Cause == "shortage") || diff < 0 && in.Cause == "excess") {
			return fieldErrors{"cause": "The dip reads " + map[bool]string{true: "more", false: "less"}[diff > 0] + " than the book; choose a cause that fits."}
		}
		if status != "pending" {
			return problem(http.StatusConflict, "not_pending", "Only a dip that differs from the book waits for a check.")
		}
		// A first dip of a product held in several tanks is accepted only by an approved opening allocation.
		if first, err := openingDip(q, tx, id); err != nil {
			return err
		} else if first {
			return problem(http.StatusConflict, "opening_allocation", "This is the tank's first dip, and its product is held in several tanks: allocate the product's opening stock across them first (Tank dips › Opening allocation).")
		}
		if by != nil && *by == q.p.UserID {
			return problem(http.StatusForbidden, "same_person", "Someone other than the person who took the dip checks it.")
		}
		next := "rejected"
		if in.Approve {
			next = "approved"
		}
		var cause any
		if in.Approve {
			cause = in.Cause
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_dips SET status = $2, reason = $3, checked_by = $4, checked_at = now(), cause = $5 WHERE id = $1`, id, next, in.Reason, q.p.UserID, cause); err != nil {
			return err
		}
		if in.Approve { // the checked difference reaches the stock and the books
			if out.Adjustment, err = postDipAdjustment(q, tx, id); err != nil {
				return postErr(err)
			}
		}
		out.Status = next
		q.audit(tx, "dip_checked", "pump_dip", id.String(), map[string]any{"status": next, "reason": in.Reason, "adjustment": out.Adjustment})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// salesmanSet maps a salesman's name, lower-cased, to the name as the readings give it.
type salesmanSet map[string]string

// pick answers the salesman a tender or slip names (nil for none), and false for a name that is not
// on the shift's readings.
func (s salesmanSet) pick(name string) (*string, bool) {
	n := strings.TrimSpace(name)
	if n == "" {
		return nil, true
	}
	v, ok := s[strings.ToLower(n)]
	if !ok {
		return nil, false
	}
	return &v, true
}

// tankMoved is what came into a tank less what it gave between two moments (after from, up to to),
// in thousandths of a litre: tanker receipts in; the litres its shifts drew, and testing pumped
// from it that went back into another tank, out; testing from another tank's nozzle returned into
// it, in. A shift counts by when it opened, so one closed late still falls before a dip it preceded.
func tankMoved(q *req, tx pgx.Tx, tank uuid.UUID, from *time.Time, to time.Time) (int64, error) {
	f, err := tankFlow(q, tx, tank, from, to)
	return f.net(), err
}

// flow is what came into and went out of a tank over a span, in thousandths of a litre: the one
// calculation behind the tank book (a dip's book), the Daily Stock Register and the stock check.
type flow struct {
	receipts   int64 // tankers and stock transfers received into it (an approved difference as measured, a rejected one as billed)
	sales      int64 // its litres in closed shifts (testing fuel returned to it excluded)
	testingOut int64 // testing fuel drawn from it and returned to another tank
	testingIn  int64 // testing fuel drawn from another tank and returned to it
	// stock transfers sent out of its branch for its product, when it is the product's only tank
	// there (a bowser draining back to the pump): what left it by a Common stock transfer
	transfersOut int64
}

func (f flow) net() int64 { return f.receipts - f.sales - f.testingOut + f.testingIn - f.transfersOut }

// tankFlow is the tank's flow after from (nil: from the start) up to and including to. A shift
// counts by when it opened; shifts that are open or were reversed count in nothing. A shift needing
// recovery counts: its litres left the tank whatever became of its money (FPR-12).
func tankFlow(q *req, tx pgx.Tx, tank uuid.UUID, from *time.Time, to time.Time) (flow, error) {
	var s, out, in, rec, tr string
	if err := tx.QueryRow(q.ctx, `SELECT
		COALESCE((SELECT sum(a.litres) FROM pump_tank_allocations a JOIN pump_shifts s ON s.id = a.shift_id
		  WHERE a.tank_id = $1 AND s.status IN ('closed', 'correction', 'recovery') AND s.opened_at <= $2 AND ($3::timestamptz IS NULL OR s.opened_at > $3)), 0)::text,
		COALESCE((SELECT sum(r.testing) FROM pump_readings r JOIN pump_shifts s ON s.id = r.shift_id
		  WHERE r.tank_id = $1 AND r.testing_tank_id IS NOT NULL AND r.testing_tank_id <> r.tank_id
		    AND s.status IN ('closed', 'correction', 'recovery') AND s.opened_at <= $2 AND ($3::timestamptz IS NULL OR s.opened_at > $3)), 0)::text,
		COALESCE((SELECT sum(r.testing) FROM pump_readings r JOIN pump_shifts s ON s.id = r.shift_id
		  WHERE r.testing_tank_id = $1 AND r.tank_id <> $1
		    AND s.status IN ('closed', 'correction', 'recovery') AND s.opened_at <= $2 AND ($3::timestamptz IS NULL OR s.opened_at > $3)), 0)::text,
		COALESCE((SELECT sum(CASE WHEN status = 'rejected' THEN billed ELSE dip_after - dip_before END)
		  FROM pump_receipts WHERE tank_id = $1 AND received_at <= $2 AND ($3::timestamptz IS NULL OR received_at > $3)), 0)::text,
		COALESCE((SELECT sum(l.qty) FROM pump_tanks t JOIN stock_docs d ON d.kind = 'transfer' AND d.status = 'posted' AND d.branch_id = t.branch_id
		  JOIN stock_doc_lines l ON l.doc_id = d.id AND l.item_id = t.item_id
		  WHERE t.id = $1 AND d.posted_at <= $2 AND ($3::timestamptz IS NULL OR d.posted_at > $3)
		    AND NOT EXISTS (SELECT 1 FROM pump_tanks o WHERE o.branch_id = t.branch_id AND o.item_id = t.item_id AND o.id <> t.id AND o.is_active)), 0)::text`,
		tank, to, from).Scan(&s, &out, &in, &rec, &tr); err != nil {
		return flow{}, err
	}
	p := func(s string) int64 { n, _ := tax.ParseFixed(s, tax.ScaleQty); return n }
	return flow{receipts: p(rec), sales: p(s), testingOut: p(out), testingIn: p(in), transfersOut: p(tr)}, nil
}

// tankBookAt is where the tank's book stands at a moment: its last accepted dip (matched, approved,
// or accepted by an opening allocation) before it, carried forward by tankFlow; nil before its
// first accepted dip.
func tankBookAt(q *req, tx pgx.Tx, tank uuid.UUID, at time.Time) (*int64, error) {
	var dipAt time.Time
	var measured int64
	err := tx.QueryRow(q.ctx, `SELECT measured_at, (measured * 1000)::bigint FROM pump_dips WHERE tank_id = $1 AND status IN ('matched', 'approved') AND measured_at < $2
		ORDER BY measured_at DESC LIMIT 1`, tank, at).Scan(&dipAt, &measured)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f, err := tankFlow(q, tx, tank, &dipAt, at)
	if err != nil {
		return nil, err
	}
	b := measured + f.net()
	return &b, nil
}

// editable is true while the shift may be changed: open, or reopened for correction.
func (v shiftView) editable() bool { return v.Status == "open" || v.Status == "correction" }

// qtyText shows litres to three decimals.
func qtyText(s string) string {
	n, err := tax.ParseFixed(strings.TrimSpace(s), tax.ScaleQty)
	if err != nil {
		return s
	}
	return tax.FormatFixed(n, tax.ScaleQty)
}

// slipRounding is the pump rate a credit slip's rate came from and the amount its rate type added
// (or took off) at that rate: litres at the slip's rate less litres at the pump rate. A slip at a
// pump rate in force shows none.
func slipRounding(rates []shiftRate, sl slipView) (*string, *string) {
	if len(rates) == 0 {
		return nil, nil
	}
	rate, err1 := tax.ParseFixed(sl.Rate, tax.ScaleMoney)
	litres, err2 := tax.ParseFixed(sl.Litres, tax.ScaleQty)
	amount, err3 := tax.ParseFixed(sl.Amount, tax.ScaleMoney)
	if err1 != nil || err2 != nil || err3 != nil {
		return nil, nil
	}
	for _, x := range rates {
		if x.Rate == rate {
			return nil, nil
		}
	}
	base := rates[len(rates)-1].Rate
	for i := len(rates) - 1; i >= 0; i-- {
		r := rates[i].Rate
		up := r
		if r%100 != 0 {
			up = (r/100 + 1) * 100
		}
		if (sl.RateType == "up" && up == rate) || (sl.RateType == "down" && r/100*100 == rate) {
			base = r
			break
		}
	}
	atBase := tax.MulDiv(litres, base, 1, 1000)
	d, rd := tax.Money(base), signedMoney(amount-atBase)
	return &d, &rd
}

// mopsAwayFromDrawer is the branch's cash MOPs booked into an account other than the branch's cash
// account (by MOP id): money in them does not come into the drawer.
func mopsAwayFromDrawer(q *req, tx pgx.Tx, branch uuid.UUID) (map[string]bool, error) {
	rows, err := tx.Query(q.ctx, `SELECT m.id::text FROM pump_mops m LEFT JOIN pump_branches p ON p.branch_id = m.branch_id
		WHERE m.branch_id = $1 AND m.account_id IS NOT NULL AND m.account_id IS DISTINCT FROM p.cash_account_id`, branch)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

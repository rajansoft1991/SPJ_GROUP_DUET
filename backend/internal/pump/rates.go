package pump

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// shiftRate is a pump rate in effect during a shift: the one the shift opened at, or one that took
// effect while it was open (a rate change inside the shift).
type shiftRate struct {
	ID     uuid.UUID
	Item   uuid.UUID
	Rate   int64 // paise a litre
	From   time.Time
	Change bool // took effect after the shift opened
}

// shiftRates answers the rates of a branch's products in effect during a shift that opened at
// opened and runs to until (its close, or now): per product, the rate it opened at, then each change
// in the order it took effect.
func shiftRates(q *req, tx pgx.Tx, branch uuid.UUID, items []uuid.UUID, opened, until time.Time) (map[uuid.UUID][]shiftRate, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT id, item_id, (rate * 100)::bigint, effective_from, false FROM (
		  SELECT DISTINCT ON (item_id) id, item_id, rate, effective_from FROM pump_rates
		   WHERE branch_id = $1 AND item_id = ANY ($2) AND effective_from <= $3 ORDER BY item_id, effective_from DESC) opened
		UNION ALL
		SELECT id, item_id, (rate * 100)::bigint, effective_from, true FROM pump_rates
		 WHERE branch_id = $1 AND item_id = ANY ($2) AND effective_from > $3 AND effective_from <= $4
		ORDER BY 4`, branch, items, opened, until)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (shiftRate, error) {
		var x shiftRate
		return x, r.Scan(&x.ID, &x.Item, &x.Rate, &x.From, &x.Change)
	})
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]shiftRate{}
	for _, x := range list {
		out[x.Item] = append(out[x.Item], x)
	}
	return out, nil
}

// pickRate checks a rate given for a sale of the shift against the rates in effect during it. With
// one rate the rate may be left out; with a change inside the shift it must be one of them.
func pickRate(rates []shiftRate, given tax.Dec) (int64, string) {
	if len(rates) == 0 {
		return 0, "Set the pump rate of this product first."
	}
	if strings.TrimSpace(string(given)) == "" {
		if len(rates) == 1 {
			return rates[0].Rate, ""
		}
		return 0, "The rate changed during this shift; choose " + rateList(rates) + "."
	}
	r, err := tax.ParseFixed(string(given), tax.ScaleMoney)
	if err == nil {
		for _, x := range rates {
			if x.Rate == r {
				return r, ""
			}
		}
	}
	if len(rates) == 1 {
		return 0, fmt.Sprintf("A sale uses the pump rate in effect, ₹%s a litre.", tax.Money(rates[0].Rate))
	}
	return 0, "A sale uses a pump rate in effect during the shift: " + rateList(rates) + "."
}

func rateList(rates []shiftRate) string {
	var s []string
	for _, x := range rates {
		s = append(s, "₹"+tax.Money(x.Rate))
	}
	return strings.Join(s, " or ")
}

// istZone is India time, for the times a person reads.
var istZone = time.FixedZone("IST", 5*3600+1800)

func hasSummary(rs []resolveView) bool {
	for _, r := range rs {
		if r.Kind == "summary_sale" {
			return true
		}
	}
	return false
}

// denominations are the rupee notes and coins a cash count takes.
var denominations = map[string]bool{"2000": true, "500": true, "200": true, "100": true, "50": true, "20": true, "10": true, "5": true, "2": true, "1": true}

// matchRate answers whether r is one of the shift's rates.
func matchRate(rates []shiftRate, r int64) (int64, bool) {
	for _, x := range rates {
		if x.Rate == r {
			return r, true
		}
	}
	return 0, false
}

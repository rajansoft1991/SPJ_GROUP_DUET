// Package pump is the Petroleum Fixed Pump workflow (Duet D3): tanks, nozzles, the tank a nozzle
// draws from over time, pump rates, the Day Manager's day, the Shift Manager's shifts with meter
// readings, and tank dips. A shift closes only when its stock, tenders and cash agree; nothing is
// assumed to be a cash sale or a shortage.
package pump

import (
	"fmt"
	"sort"

	"github.com/google/uuid"

	"spjerp/internal/tax"
)

// Quantities are litres in thousandths and amounts in paise, as everywhere else.

// Reading is one nozzle's meter for a shift.
type Reading struct {
	Nozzle  string
	Item    uuid.UUID
	Opening int64
	Closing *int64
	Testing int64
	// Salesman is who sold through the nozzle this shift; the register drills down by it.
	Salesman string
}

// Resolution settles litres a shift sold by meter beyond its bills.
type Resolution struct {
	Item   uuid.UUID
	Kind   string // summary_sale or variance
	Litres int64
	Amount int64 // paise, summary sale only
}

// Allocation is the litres taken out of one tank.
type Allocation struct {
	Tank   string
	Item   uuid.UUID
	Litres int64
}

// Shift is what the close check reads.
type Shift struct {
	Readings    []Reading
	Billed      map[uuid.UUID]int64 // litres already on ordinary bills
	Resolutions []Resolution
	Allocations []Allocation
	Tenders     map[string]int64 // cash, upi, card, credit (paise)
	Counter     int64            // other products sold over the counter (paise)
	Adjust      int64            // rounding off and invoice differences: collected less (+) or more (-) than the sales
	OpeningCash int64
	CashIn      int64 // previous collections
	CashOut     int64 // expenses, employee payments, returns, transfers out
	Counted     *int64
	PendingDips int // tank dips of the branch waiting for their check
}

// ProductLine is one product's stock picture for the shift.
type ProductLine struct {
	Item     uuid.UUID `json:"itemId"`
	Meter    string    `json:"meter"`    // closing - opening, all nozzles
	Testing  string    `json:"testing"`  // returned to the tank
	Sold     string    `json:"sold"`     // meter - testing
	Billed   string    `json:"billed"`   // already on bills
	Left     string    `json:"left"`     // sold - billed: to resolve
	Resolved string    `json:"resolved"` // summary sales and variances
	Open     string    `json:"open"`     // left - resolved: must be zero to close
	Tanks    string    `json:"tanks"`    // allocated to tanks: must equal sold
}

// Check is the result of the close check.
type Check struct {
	Products     []ProductLine `json:"products"`
	SummarySales string        `json:"summarySales"` // summary sales and counter sales: what the tenders pay
	CounterSales *string       `json:"counterSales"`
	Tendered     string        `json:"tendered"`
	ExpectedCash string        `json:"expectedCash"`
	CountedCash  *string       `json:"countedCash"`
	Problems     []string      `json:"problems"`
}

// Reconcile works out the shift's stock, tender and cash picture and every reason it cannot close.
func Reconcile(s Shift, name func(uuid.UUID) string) Check {
	type acc struct{ meter, testing, resolved, tanks, billed int64 }
	per := map[uuid.UUID]*acc{}
	get := func(id uuid.UUID) *acc {
		if per[id] == nil {
			per[id] = &acc{}
		}
		return per[id]
	}
	var out Check
	for _, r := range s.Readings {
		a := get(r.Item)
		if r.Closing == nil {
			out.Problems = append(out.Problems, fmt.Sprintf("Nozzle %s has no closing reading.", r.Nozzle))
			continue
		}
		a.meter += *r.Closing - r.Opening
		a.testing += r.Testing
		if *r.Closing != r.Opening && r.Salesman == "" {
			out.Problems = append(out.Problems, fmt.Sprintf("Nozzle %s: name the salesman who sold through it.", r.Nozzle))
		}
	}
	for id, l := range s.Billed {
		get(id).billed += l
	}
	var summary int64
	for _, r := range s.Resolutions {
		get(r.Item).resolved += r.Litres
		if r.Kind == "summary_sale" {
			summary += r.Amount
		}
	}
	for _, t := range s.Allocations {
		get(t.Item).tanks += t.Litres
	}
	ids := make([]uuid.UUID, 0, len(per))
	for id := range per {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return name(ids[i]) < name(ids[j]) })
	q := func(v int64) string { return tax.FormatFixed(v, tax.ScaleQty) }
	for _, id := range ids {
		a := per[id]
		sold := a.meter - a.testing
		left := sold - a.billed
		open := left - a.resolved
		out.Products = append(out.Products, ProductLine{Item: id, Meter: q(a.meter), Testing: q(a.testing), Sold: q(sold), Billed: q(a.billed),
			Left: q(left), Resolved: q(a.resolved), Open: q(open), Tanks: q(a.tanks)})
		n := name(id)
		if left < 0 {
			out.Problems = append(out.Problems, fmt.Sprintf("%s: bills show %s L but the meters show only %s L sold.", n, q(a.billed), q(sold)))
		}
		if open != 0 {
			out.Problems = append(out.Problems, fmt.Sprintf("%s: %s L are not resolved as a summary sale or a documented variance.", n, q(open)))
		}
		if a.tanks != sold {
			out.Problems = append(out.Problems, fmt.Sprintf("%s: the tanks account for %s L but %s L were sold.", n, q(a.tanks), q(sold)))
		}
	}
	var tendered int64
	for _, v := range s.Tenders {
		tendered += v
	}
	m := tax.Money
	out.SummarySales, out.Tendered = m(summary+s.Counter), m(tendered)
	if s.Counter > 0 {
		c := m(s.Counter)
		out.CounterSales = &c
	}
	if tendered+s.Adjust != summary+s.Counter {
		what := "summary sales"
		if s.Counter > 0 {
			what = "summary and counter sales"
		}
		if s.Adjust != 0 {
			what += " less rounding off and invoice differences"
			out.Problems = append(out.Problems, fmt.Sprintf("Tenders total ₹%s but %s total ₹%s.", m(tendered), what, m(summary+s.Counter-s.Adjust)))
		} else {
			out.Problems = append(out.Problems, fmt.Sprintf("Tenders total ₹%s but %s total ₹%s.", m(tendered), what, m(summary+s.Counter)))
		}
	}
	expected := s.OpeningCash + s.Tenders["cash"] + s.CashIn - s.CashOut
	out.ExpectedCash = m(expected)
	if s.Counted == nil {
		out.Problems = append(out.Problems, "Count the cash in the drawer.")
	} else {
		c := m(*s.Counted)
		out.CountedCash = &c
		if *s.Counted != expected {
			out.Problems = append(out.Problems, fmt.Sprintf("Counted cash ₹%s differs from the expected ₹%s.", c, m(expected)))
		}
	}
	if s.PendingDips > 0 {
		out.Problems = append(out.Problems, fmt.Sprintf("%d tank dip(s) of this branch differ from the book and wait for their check.", s.PendingDips))
	}
	if out.Problems == nil {
		out.Problems = []string{}
	}
	return out
}

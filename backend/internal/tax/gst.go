package tax

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// State is a GST state or union territory, by its two-digit code.
type State struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// States lists the GST state codes. 96 stands for outside India: exports and imports.
var States = []State{
	{"01", "Jammu and Kashmir"}, {"02", "Himachal Pradesh"}, {"03", "Punjab"}, {"04", "Chandigarh"},
	{"05", "Uttarakhand"}, {"06", "Haryana"}, {"07", "Delhi"}, {"08", "Rajasthan"}, {"09", "Uttar Pradesh"},
	{"10", "Bihar"}, {"11", "Sikkim"}, {"12", "Arunachal Pradesh"}, {"13", "Nagaland"}, {"14", "Manipur"},
	{"15", "Mizoram"}, {"16", "Tripura"}, {"17", "Meghalaya"}, {"18", "Assam"}, {"19", "West Bengal"},
	{"20", "Jharkhand"}, {"21", "Odisha"}, {"22", "Chhattisgarh"}, {"23", "Madhya Pradesh"}, {"24", "Gujarat"},
	{"26", "Dadra and Nagar Haveli and Daman and Diu"}, {"27", "Maharashtra"}, {"29", "Karnataka"}, {"30", "Goa"},
	{"31", "Lakshadweep"}, {"32", "Kerala"}, {"33", "Tamil Nadu"}, {"34", "Puducherry"},
	{"35", "Andaman and Nicobar Islands"}, {"36", "Telangana"}, {"37", "Andhra Pradesh"}, {"38", "Ladakh"},
	{"97", "Other territory"}, {"96", "Outside India (export)"},
}

// Abroad is the state code for places outside India.
const Abroad = "96"

// StateName gives the name of a state code, or "" when the code is unknown.
func StateName(code string) string {
	for _, s := range States {
		if s.Code == code {
			return s.Name
		}
	}
	return ""
}

// StateCodeOf finds a state by name, as typed in a branch address.
func StateCodeOf(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, s := range States {
		if strings.ToLower(s.Name) == n {
			return s.Code
		}
	}
	return ""
}

// StateOrCode names a state for messages, falling back to its code.
func StateOrCode(code string) string {
	if n := StateName(code); n != "" {
		return n
	}
	return "state " + code
}

// BranchState is the GST state of a branch: the state in its address, else the first two
// digits of the company's GSTIN. "" means GST cannot be worked out until the address is set.
func BranchState(addressState, companyGSTIN string) string {
	if c := StateCodeOf(addressState); c != "" {
		return c
	}
	if len(companyGSTIN) >= 2 && StateName(companyGSTIN[:2]) != "" {
		return companyGSTIN[:2]
	}
	return ""
}

// BranchTaxState is the GST state a branch charges under: its own GSTIN, else the address,
// else the company GSTIN. A branch registered in another state must not take the company's state.
func BranchTaxState(addressState, branchGSTIN, companyGSTIN string) string {
	g := strings.ToUpper(strings.TrimSpace(branchGSTIN))
	if len(g) >= 2 && StateName(g[:2]) != "" {
		return g[:2]
	}
	return BranchState(addressState, companyGSTIN)
}

// BranchGSTIN is the GST registration a branch in the state uses: its own GSTIN, or the company's
// when that is the registration for the state; "" when the state has none on record.
func BranchGSTIN(state, branchGSTIN, companyGSTIN string) string {
	for _, g := range []string{branchGSTIN, companyGSTIN} {
		g = strings.ToUpper(strings.TrimSpace(g))
		if state != "" && len(g) == 15 && strings.HasPrefix(g, state) {
			return g
		}
	}
	return ""
}

// GSTINPattern is the shape of a GST identification number: state, PAN, entity, Z, check character.
var GSTINPattern = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)

const gstinChars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// GSTINCheck is the check character of the first 14 characters of a GSTIN.
func GSTINCheck(first14 string) byte {
	sum := 0
	for i := 0; i < 14; i++ {
		v := strings.IndexByte(gstinChars, first14[i])
		p := v * (1 + i%2)
		sum += p/36 + p%36
	}
	return gstinChars[(36-sum%36)%36]
}

// HSNKindProblem explains why an HSN or SAC does not match goods or a service, or "" when it does.
func HSNKindProblem(kind, hsn string) string {
	switch {
	case kind == "service" && !strings.HasPrefix(hsn, "99"):
		return "A service uses a SAC code, which starts with 99."
	case kind == "goods" && strings.HasPrefix(hsn, "99"):
		return "Codes starting with 99 are SAC codes for services. Use the HSN code of the goods."
	}
	return ""
}

// GSTINProblem explains why a GSTIN is not valid, or "" when it is.
func GSTINProblem(g string) string {
	if !GSTINPattern.MatchString(g) {
		return "A GSTIN is 15 characters: state code, PAN, entity number, Z and a check character."
	}
	if StateName(g[:2]) == "" {
		return g[:2] + " is not a GST state code."
	}
	if GSTINCheck(g[:14]) != g[14] {
		return "The last character does not match the rest: check the GSTIN for a typing mistake."
	}
	return ""
}

// HSNPattern accepts 4, 6 or 8 digit HSN (goods) and SAC (services) codes.
var HSNPattern = regexp.MustCompile(`^[0-9]{4}([0-9]{2}){0,2}$`)

// RateList is every GST rate a line may carry, in hundredths of a percent: only the rates notified
// in India after the rate changes of 22 September 2025. 5% and 18% are the main slabs and 40% the
// special one; 0.25% (rough diamonds, precious stones), 1.5% (cut diamonds), 3% (gold, silver,
// jewellery) and 0.1% (supplies to merchant exporters) are special rates; 12% is still notified
// for some goods such as bricks and roof tiles, and 28% for pan masala and tobacco until they move
// to 40%. Nothing outside this list can be put on an item or a document.
var RateList = []int64{0, 10, 25, 150, 300, 500, 1200, 1800, 2800, 4000}

// ValidRate reports whether a rate, in hundredths of a percent, is in RateList.
func ValidRate(bps int64) bool {
	for _, r := range RateList {
		if r == bps {
			return true
		}
	}
	return false
}

// Rates lists the GST rates as decimal text for forms.
func Rates() []string {
	out := make([]string, len(RateList))
	for i, r := range RateList {
		out[i] = FormatFixed(r, ScalePct)
	}
	return out
}

// DateLayout is the date format of the API.
const DateLayout = "2006-01-02"

var ist = time.FixedZone("IST", 5*3600+1800)

// Today is the current date in India, at midnight UTC so it compares with dates read from the API.
func Today() time.Time { return TodayAt(time.Now()) }

// TodayAt is the Indian calendar day of an instant, at midnight UTC like every business date.
func TodayAt(t time.Time) time.Time {
	y, m, d := t.In(ist).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ParseReportDate reads the date a report or statement is as of, or runs to: a YYYY-MM-DD date
// no later than today (Indian time). msg is what to tell the user when it is not; it is empty
// when the date is good. Due dates, delivery dates and plans may lie ahead and do not use this.
func ParseReportDate(s string, today time.Time) (d time.Time, msg string) {
	d, err := time.Parse(DateLayout, s)
	switch {
	case err != nil:
		return time.Time{}, "Use a date like 2026-04-01."
	case d.After(today):
		return time.Time{}, "The date cannot be in the future."
	}
	return d, ""
}

// BooksStart is the first date a document may carry. Rajan, 25 December 2026: entries from 2008.
var BooksStart = time.Date(2008, 1, 1, 0, 0, 0, 0, time.UTC)

// GSTStart is the day GST began in India. Documents dated before it are VAT (and CST across states).
var GSTStart = time.Date(2017, 7, 1, 0, 0, 0, 0, time.UTC)

// BeforeBooksStart reports whether a document date is earlier than 1 January 2008.
func BeforeBooksStart(d time.Time) bool {
	return d.Before(BooksStart)
}

// UsesGST reports whether a document date falls on or after 1 July 2017.
func UsesGST(d time.Time) bool {
	return !d.Before(GSTStart)
}

// FiscalYear labels the financial year a date falls in: "2627" for April 2026 to March 2027
// when the year starts in April, or "2026" when it starts in January.
func FiscalYear(d time.Time, startMonth int) string {
	y := d.Year()
	if startMonth == 1 {
		return fmt.Sprintf("%d", y)
	}
	if int(d.Month()) < startMonth {
		y--
	}
	return fmt.Sprintf("%02d%02d", y%100, (y+1)%100)
}

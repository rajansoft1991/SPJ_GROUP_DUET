package codes

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Internal voucher standard approved on 2026-12-21. On 2026-12-25 Rajan removed the cut-over:
// every new issue uses the 16-character format from the start, including documents dated from 2008.
// Issued numbers already stored are rewritten by migration 00081. A branch whose code is not four
// characters stays on its current series.

const (
	VoucherSerialMax = 999999
	VoucherWarnAt    = 999000
)

var (
	voucherBranch = regexp.MustCompile(`^[A-Z0-9]{4}$`)
	voucherType   = regexp.MustCompile(`^[A-Z]{2}$`)
	voucherYear   = regexp.MustCompile(`^[0-9]{4}$`)
	alreadyNew    = regexp.MustCompile(`^[A-Z0-9]{4}[A-Z]{2}[0-9]{10}$`)
	legacySale    = regexp.MustCompile(`^([A-Z0-9]{4})/([0-9]{4})/([0-9]+)$`)
	legacyTagged  = regexp.MustCompile(`^([A-Z0-9]{4})/([A-Z]{2,3})/([0-9]{4})/([0-9]+)$`)
	legacyPOS     = regexp.MustCompile(`^([A-Z0-9]{4})/([CRS])([0-9]{4})/([0-9]+)$`)
	legacyYearEnd = regexp.MustCompile(`^([A-Z0-9]{4})/YE/([0-9]{4})$`)
)

// VoucherTypes is the collision-free registry. PI is the internal purchase bill.
// The supplier's own invoice number is stored separately and is not formatted here.
var VoucherTypes = map[string]string{
	"SI": "sales invoice",
	"PI": "internal purchase bill",
	"CN": "credit note",
	"DN": "debit note",
	"ST": "stock transfer",
	"TI": "inter-state transfer tax invoice",
	"DC": "delivery challan",
	"GT": "godown transfer",
	"PS": "POS sale",
	"PR": "POS return",
	"RC": "receipt",
	"PY": "payment",
	"JV": "journal voucher",
	"CT": "contra voucher",
	"RF": "refund voucher",
	"QT": "quotation",
	"SO": "sales order",
	"PO": "purchase order",
	"GR": "goods receipt",
	"SA": "stock adjustment",
	"SR": "transfer receipt",
	"YE": "year-end closing",
	"PD": "production order",
	"PL": "payroll run",
	"SE": "POS session",
	"WR": "warehouse receipt",
	"GP": "warehouse gate pass",
	"LC": "warehouse lifting certificate",
	"PK": "warehouse packing slip",
	"WA": "warehouse adjustment",
}

var legacyType = map[string]string{
	"PB": "PI", "GRN": "GR", "PRD": "PD", "PAY": "PL", "RV": "RC", "PV": "PY",
	"CN": "CN", "DN": "DN", "ST": "ST", "TI": "TI", "SA": "SA", "QT": "QT",
	"SO": "SO", "PO": "PO", "JV": "JV", "CT": "CT", "RF": "RF", "YE": "YE",
	"WR": "WR", "GP": "GP", "LC": "LC", "PK": "PK", "WA": "WA",
}

// FormatVoucher returns the 16-character internal number. It does not allocate a serial.
func FormatVoucher(branch, typ, fiscalYear string, serial int) (string, error) {
	branch = strings.ToUpper(strings.TrimSpace(branch))
	typ = strings.ToUpper(strings.TrimSpace(typ))
	if !voucherBranch.MatchString(branch) {
		return "", fmt.Errorf("branch code %q is not 4 characters", branch)
	}
	if !voucherType.MatchString(typ) || VoucherTypes[typ] == "" {
		return "", fmt.Errorf("voucher type %q is not in the registry", typ)
	}
	if !voucherYear.MatchString(fiscalYear) {
		return "", fmt.Errorf("fiscal year %q is not 4 digits", fiscalYear)
	}
	if serial < 1 || serial > VoucherSerialMax {
		return "", fmt.Errorf("serial %d is outside 1 to %d", serial, VoucherSerialMax)
	}
	return fmt.Sprintf("%s%s%s%06d", branch, typ, fiscalYear, serial), nil
}

// CutoverDate stays empty: there is no cut-over date. The 16-character format applies from the start.
const CutoverDate = ""

// VoucherCutoverActive reports that the 16-character format is the live issue format.
func VoucherCutoverActive() bool {
	return true
}

// NumberError refuses a new issue. The series is left unchanged by the caller rolling back.
type NumberError struct{ Msg string }

func (e *NumberError) Error() string { return e.Msg }

// UsesVoucherFormat reports whether this branch uses the 16-character format.
// Document date is ignored: there is no cut-over. A branch whose code is not four characters stays on its current series.
func UsesVoucherFormat(_ time.Time, branch string) bool {
	branch = strings.ToUpper(strings.TrimSpace(branch))
	return voucherBranch.MatchString(branch)
}

// IssueNumber returns the number to store for a newly issued document.
// A four-character branch always gets the 16-character format. Otherwise legacy is kept.
func IssueNumber(branch, typ, fiscalYear string, serial int, docDate time.Time, legacy string) (string, error) {
	if !UsesVoucherFormat(docDate, branch) {
		return legacy, nil
	}
	if serial > VoucherSerialMax {
		return "", &NumberError{Msg: "This series has reached 999999. The next number cannot be issued."}
	}
	got, err := FormatVoucher(branch, typ, fiscalYear, serial)
	if err != nil {
		return "", &NumberError{Msg: err.Error()}
	}
	return got, nil
}

// RewriteLegacy converts a stored current-format number to the 16-character format.
// ok is false when the number is already new, or the branch code is not four characters.
func RewriteLegacy(old string) (string, bool) {
	old = strings.ToUpper(strings.TrimSpace(old))
	if old == "" || alreadyNew.MatchString(old) {
		return old, false
	}
	if m := legacySale.FindStringSubmatch(old); m != nil {
		return formatRewrite(m[1], "SI", m[2], m[3])
	}
	if m := legacyPOS.FindStringSubmatch(old); m != nil {
		typ := map[string]string{"C": "PS", "R": "PR", "S": "SE"}[m[2]]
		return formatRewrite(m[1], typ, m[3], m[4])
	}
	if m := legacyYearEnd.FindStringSubmatch(old); m != nil {
		return formatRewrite(m[1], "YE", m[2], "1")
	}
	if m := legacyTagged.FindStringSubmatch(old); m != nil {
		typ := legacyType[m[2]]
		if typ == "" {
			return old, false
		}
		return formatRewrite(m[1], typ, m[3], m[4])
	}
	return old, false
}

func formatRewrite(branch, typ, fy, serial string) (string, bool) {
	n, err := strconv.Atoi(serial)
	if err != nil {
		return "", false
	}
	got, err := FormatVoucher(branch, typ, fy, n)
	if err != nil {
		return "", false
	}
	return got, true
}

// RewriteIssue is one stored number and the number a rewrite would give it.
type RewriteIssue struct {
	Old, New, Problem string
}

// PreflightRewrite compares every candidate with the numbers already stored.
// It writes nothing. Formatted and legacy numbers are both checked. A leading zero, a zero or
// overflow serial, or a collision is reported. Issued numbers stay as stored.
func PreflightRewrite(stored []string) []RewriteIssue {
	seenNew := map[string]string{}
	have := map[string]int{}
	for _, n := range stored {
		have[strings.ToUpper(strings.TrimSpace(n))]++
	}
	var out []RewriteIssue
	reported := map[string]bool{}
	add := func(issue RewriteIssue) {
		key := issue.Old + "\n" + issue.Problem
		if reported[key] {
			return
		}
		reported[key] = true
		out = append(out, issue)
	}
	for _, raw := range stored {
		old := strings.ToUpper(strings.TrimSpace(raw))
		if old == "" {
			continue
		}
		if have[old] > 1 {
			add(RewriteIssue{Old: old, New: old, Problem: "collision: this stored number is used more than once"})
		}
		if old[0] == '0' {
			add(RewriteIssue{Old: old, New: old, Problem: "leading zero: the stored number starts with 0"})
		}
		neu, changed := RewriteLegacy(old)
		if !changed {
			if serialZero(old) {
				add(RewriteIssue{Old: old, New: old, Problem: "serial zero is not issued and is not rewritten"})
			}
			if serialOverflow(old) {
				add(RewriteIssue{Old: old, New: old, Problem: "serial overflow is outside 1 to 999999"})
			}
			continue
		}
		issue := RewriteIssue{Old: old, New: neu}
		switch {
		case serialZero(old):
			issue.Problem = "serial zero is not issued and is not rewritten"
		case serialOverflow(old):
			issue.Problem = "serial overflow is outside 1 to 999999"
		case neu == "" || neu[0] == '0' || len(neu) > 16:
			issue.Problem = "the rewritten number cannot be reported on an e-document"
		case seenNew[neu] != "" && seenNew[neu] != old:
			issue.Problem = "two stored numbers rewrite to " + neu
		case have[neu] > 0 && neu != old:
			issue.Problem = "the rewritten number is already stored"
		}
		seenNew[neu] = old
		if issue.Problem != "" {
			add(issue)
		}
	}
	return out
}

func serialZero(old string) bool {
	n, ok := storedSerial(old)
	return ok && n == 0
}

func serialOverflow(old string) bool {
	n, ok := storedSerial(old)
	return ok && n > VoucherSerialMax
}

func storedSerial(old string) (int, bool) {
	if alreadyNew.MatchString(old) {
		n, err := strconv.Atoi(old[10:])
		return n, err == nil
	}
	for _, re := range []*regexp.Regexp{legacySale, legacyTagged, legacyPOS} {
		m := re.FindStringSubmatch(old)
		if m == nil {
			continue
		}
		n, err := strconv.Atoi(m[len(m)-1])
		return n, err == nil
	}
	return 0, false
}

// VoucherExhausted reports whether the next serial cannot be issued.
func VoucherExhausted(next int) bool {
	return next > VoucherSerialMax
}

// VoucherNearExhaustion reports whether issue should warn before the series ends.
func VoucherNearExhaustion(next int) bool {
	return next >= VoucherWarnAt && next <= VoucherSerialMax
}

// EDocumentNote is DUET-FIX 13's read-only preflight for a branch code. The code rule takes four
// letters or digits, a zero first included, but the GST portal refuses an e-invoice or e-way bill
// number that starts with 0, and every 16-character number of the branch starts with its code. So
// such a branch can issue its vouchers but none of them can be reported. Nothing is changed here:
// the code, the numbering and issued numbers stay; another alphabet or a fallback series needs
// the owner's written choice. Empty when the code has no such problem.
func EDocumentNote(branch string) string {
	branch = strings.ToUpper(strings.TrimSpace(branch))
	if voucherBranch.MatchString(branch) && branch[0] == '0' {
		return "Numbers from branch " + branch + " start with 0, which the GST portal does not take for e-invoices or e-way bills. " +
			"Changing the code or its numbering needs the owner's written choice."
	}
	return ""
}

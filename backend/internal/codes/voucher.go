package codes

import (
	"fmt"
	"regexp"
	"strings"
)

// Internal voucher standard approved on 2026-12-21. Live issue stays on the current
// formats until an owner sets a cut-over date. Nothing in this file changes a stored number.
// CutoverDate stays empty: no cut-over date is approved, and live approval does not call this file.

const (
	VoucherSerialMax = 999999
	VoucherWarnAt    = 999000
)

var (
	voucherBranch = regexp.MustCompile(`^[A-Z0-9]{4}$`)
	voucherType   = regexp.MustCompile(`^[A-Z]{2}$`)
	voucherYear   = regexp.MustCompile(`^[0-9]{4}$`)
)

// VoucherTypes is the collision-free registry. PI is the internal purchase bill.
// The supplier's own invoice number is stored separately and is not formatted here.
var VoucherTypes = map[string]string{
	"SI": "sales invoice",
	"PI": "internal purchase bill",
	"CN": "credit note",
	"DN": "debit note",
	"ST": "stock transfer",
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

// CutoverDate is the owner-set first date of the 16-character format. Empty means not activated.
const CutoverDate = ""

// VoucherCutoverActive reports whether new issues may use the 16-character format.
func VoucherCutoverActive() bool {
	return CutoverDate != ""
}

// VoucherExhausted reports whether the next serial cannot be issued.
func VoucherExhausted(next int) bool {
	return next > VoucherSerialMax
}

// VoucherNearExhaustion reports whether issue should warn before the series ends.
func VoucherNearExhaustion(next int) bool {
	return next >= VoucherWarnAt && next <= VoucherSerialMax
}

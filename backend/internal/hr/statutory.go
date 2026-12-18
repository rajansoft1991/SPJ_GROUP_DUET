package hr

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Files for the monthly PF and ESI returns, made from an approved payroll run:
//
//   - ECR: the electronic challan cum return that EPFO's employer portal takes, one line per member
//     in the ECR 2.0 text layout (fields joined by #~#): UAN, name, gross wages, EPF wages, EPS
//     wages, EDLI wages, EPF (employee share), EPS (8.33% of EPS wages), EPF less EPS (the rest of
//     the employer share), non-contributing days and refund of advances, all in whole rupees.
//   - ESI: the monthly contribution sheet for the ESIC portal: IP number, name, days paid, wages,
//     the reason code when no days were paid and the last working day of anyone who left.
//
// Both refuse a run with a member missing their UAN or IP number, and say who, since the portals
// reject the whole file for one bad line.

// epsCeiling is the wage ceiling for the pension and EDLI shares, ₹15,000 a month, in paise.
const epsCeiling = 1500000

// epsPct is the pension share of the employer's PF, 8.33%, in hundredths of a percent.
const epsPct = 833

// epsAge is the age at which a member stops paying into the pension scheme.
const epsAge = 58

// pensionStopped tells whether a member born on birth was already 58 when the wage month (2026-11)
// began: from that month on, EPS wages and the pension share are nil and the employer's whole
// share goes to the provident fund. The month in which they turn 58 still pays in full. An
// unknown date of birth keeps the pension share.
func pensionStopped(birth *time.Time, month string) bool {
	if birth == nil {
		return false
	}
	start, err := time.Parse("2006-01", month)
	if err != nil {
		return false
	}
	return AgeOn(*birth, start) >= epsAge
}

var (
	uanRe   = regexp.MustCompile(`^[0-9]{12}$`)
	esiIPRe = regexp.MustCompile(`^[0-9]{10}$`)
)

type statSlip struct {
	payslip
	leaving   *time.Time
	birth     *time.Time
	uan, ipNo string // as the employee record has them now, so a number added after approval counts
}

func (h *Handler) loadStatutory(w http.ResponseWriter, r *http.Request) (run, []statSlip, Settings, bool) {
	q := begin(r)
	id, ok := urlID(w, r, "runID")
	if !ok {
		return run{}, nil, Settings{}, false
	}
	var x run
	var slips []statSlip
	var st Settings
	err := h.tx(q, resRun, authz.Download, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+runCols+runFrom+` WHERE r.id = $1`, id)
		if err != nil {
			return err
		}
		if x, err = pgx.CollectExactlyOneRow(rows, scanRun); err != nil {
			return err
		}
		if !q.allowedAt(resRun, authz.Download, x.BranchID) {
			return errNoAccess
		}
		if x.Status != "approved" {
			return conflict("not_approved", "Approve the run first: the PF and ESI files are made from approved pay.")
		}
		if st, _, err = loadSettings(q, tx); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT `+slipCols+`, e.leaving_date, e.uan, e.esi_no, e.birth_date FROM payslips p JOIN employees e ON e.id = p.employee_id
			WHERE p.run_id = $1 ORDER BY p.employee->>'name'`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s statSlip
			if err := rows.Scan(&s.EmployeeID, &s.Employee, &s.DaysInMonth, &s.EmployedDays, &s.LOPDays, &s.PaidDays, &s.Basic,
				&s.HRA, &s.Special, &s.Other, &s.Gross, &s.PFEmployee, &s.ESIEmployee, &s.PT, &s.TDS, &s.OtherDed, &s.Deductions,
				&s.Net, &s.PFEmployer, &s.ESIEmployer, &s.PrintCount, &s.PTState, &s.TaxCalc, &s.leaving, &s.uan, &s.ipNo, &s.birth); err != nil {
				return err
			}
			slips = append(slips, s)
		}
		return rows.Err()
	})
	if err != nil {
		fail(w, r, err)
		return run{}, nil, Settings{}, false
	}
	return x, slips, st, true
}

// paise reads an amount the database gave as text.
func paise(s string) int64 {
	v, _ := tax.ParseFixed(s, tax.ScaleMoney)
	return v
}

// rupees writes whole rupees, as both portals want them.
func rupees(v int64) string { return strconv.FormatInt((v+50)/100, 10) }

// days writes a day count that may hold a half day, rounded to the nearest whole day.
func days(s string) string {
	f, _ := strconv.ParseFloat(s, 64)
	return strconv.Itoa(int(f + 0.5))
}

func (h *Handler) exportECR(w http.ResponseWriter, r *http.Request) {
	x, slips, st, ok := h.loadStatutory(w, r)
	if !ok {
		return
	}
	var missing []string
	var lines []string
	for _, s := range slips {
		pf := paise(s.PFEmployee)
		if pf == 0 {
			continue
		}
		uan := strings.TrimSpace(s.uan)
		if !uanRe.MatchString(uan) {
			missing = append(missing, s.Employee["name"]+" ("+s.Employee["code"]+")")
			continue
		}
		epf := paise(s.Basic)
		if st.PFWageCeiling > 0 {
			epf = min(epf, st.PFWageCeiling)
		}
		edli := min(epf, epsCeiling)
		eps, pension := edli, int64(0)
		if pensionStopped(s.birth, x.Month) {
			eps = 0 // the whole employer share goes to the provident fund
		} else {
			pension = tax.MulDiv(eps, epsPct, 1, 10000)
			pension = (pension + 50) / 100 * 100
		}
		diff := max(paise(s.PFEmployer)-pension, 0)
		name := strings.ToUpper(strings.Join(strings.Fields(strings.ReplaceAll(s.Employee["name"], "#~#", " ")), " "))
		lines = append(lines, strings.Join([]string{uan, name, rupees(paise(s.Gross)), rupees(epf), rupees(eps), rupees(edli),
			rupees(pf), rupees(pension), rupees(diff), days(s.LOPDays), "0"}, "#~#"))
	}
	if len(missing) > 0 {
		fail(w, r, conflict("missing_uan", "Add a 12-digit UAN for "+strings.Join(missing, ", ")+" under HR › Employees and export again. EPFO refuses the whole file for one line without it."))
		return
	}
	if len(lines) == 0 {
		fail(w, r, conflict("no_members", "No one in this run has PF deducted, so there is nothing to file."))
		return
	}
	q := begin(r)
	if err := q.audit(h.pool, "payroll.ecr_exported", "payroll_run", x.ID.String(), map[string]any{"rows": len(lines)}); err != nil {
		httpx.Fail(w, 503, "audit_unavailable", "Export unavailable. No file was sent.")
		return
	}
	send(w, "ecr-"+x.Month+"-"+x.Branch+".txt", "text/plain; charset=utf-8", []byte(strings.Join(lines, "\n")+"\n"))
}

func (h *Handler) exportESI(w http.ResponseWriter, r *http.Request) {
	x, slips, _, ok := h.loadStatutory(w, r)
	if !ok {
		return
	}
	month, _ := time.Parse("2006-01", x.Month)
	end := month.AddDate(0, 1, -1)
	var missing []string
	var buf bytes.Buffer
	c := csv.NewWriter(&buf)
	_ = c.Write([]string{"IP Number", "IP Name", "No of Days for which wages paid/payable during the month", "Total Monthly Wages",
		"Reason Code for Zero workings days", "Last Working Day"})
	n := 0
	for _, s := range slips {
		if paise(s.ESIEmployee) == 0 && paise(s.ESIEmployer) == 0 {
			continue
		}
		ip := strings.TrimSpace(s.ipNo)
		if !esiIPRe.MatchString(ip) {
			missing = append(missing, s.Employee["name"]+" ("+s.Employee["code"]+")")
			continue
		}
		paid := days(s.PaidDays)
		reason, last := "", ""
		if s.leaving != nil && !s.leaving.After(end) && !s.leaving.Before(month) {
			reason, last = "2", s.leaving.Format("02/01/2006") // left service
		} else if paid == "0" {
			reason = "1" // on leave
		} else {
			reason = "0"
		}
		_ = c.Write([]string{ip, tax.SafeCell(s.Employee["name"]), paid, rupees(paise(s.Gross)), reason, last})
		n++
	}
	c.Flush()
	if len(missing) > 0 {
		fail(w, r, conflict("missing_ip", "Add the 10-digit ESI IP number for "+strings.Join(missing, ", ")+" under HR › Employees and export again. ESIC refuses the whole sheet for one line without it."))
		return
	}
	if n == 0 {
		fail(w, r, conflict("no_members", "No one in this run has ESI deducted, so there is nothing to file."))
		return
	}
	q := begin(r)
	if err := q.audit(h.pool, "payroll.esi_exported", "payroll_run", x.ID.String(), map[string]any{"rows": n}); err != nil {
		httpx.Fail(w, 503, "audit_unavailable", "Export unavailable. No file was sent.")
		return
	}
	send(w, "esi-"+x.Month+"-"+x.Branch+".csv", "text/csv; charset=utf-8", buf.Bytes())
}

func send(w http.ResponseWriter, name, kind string, body []byte) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.Map(safeName, strings.ReplaceAll(strings.ToLower(name), " ", "-"))+`"`)
	_, _ = w.Write(body)
}

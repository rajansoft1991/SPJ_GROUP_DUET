// PARTY-06: the party ledger as a CSV file, for companies where the user may read and download
// account ledgers for the whole company (finance.account READ and DOWNLOAD). Same lines and balances
// as the screen, each led by its company code; nothing netted. The export is audited on the party.

package masters

import (
	"bytes"
	"fmt"
	"net/http"
	"spjerp/internal/audit"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// partyExportLimit bounds one file; a longer period is exported in parts.
const partyExportLimit = 20000

func (h *Handler) exportPartyLedger(w http.ResponseWriter, r *http.Request) {
	pid, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	from, to, bad := ledgerPeriod(r)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	q := begin(r)
	companies, err := h.partyCompanies(q, pid)
	if err != nil {
		replyParty(w, r, err)
		return
	}
	allowed, hidden := h.ledgerCompanies(q, companies, true)
	if len(allowed) == 0 {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "Downloading this party's ledger needs the right to read and download account ledgers in at least one of its companies.")
		return
	}
	accounts, lines, truncated, err := h.readPartyLedger(q, allowed, pid, from, to, partyExportLimit)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var p Party
	err = h.tx(q, func(tx pgx.Tx) error {
		var err error
		if p, err = getParty(q, tx, pid, false); err != nil {
			return err
		}
		// A download must not go ahead unrecorded: a failed audit row refuses it (DUET-FIX 04).
		return audit.Record(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "master.party_ledger_exported",
			Entity: "party", EntityID: pid.String(), IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(),
			Details: map[string]any{"code": p.Code, "from": from.Format(tax.DateLayout), "to": to.Format(tax.DateLayout),
				"rows": len(lines), "companies": len(allowed), "hiddenCompanies": hidden}})
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	_ = cw.Write([]string{tax.SafeCell(p.Code + " " + p.LegalName), "From " + from.Format(tax.DateLayout) + " to " + to.Format(tax.DateLayout)})
	if hidden > 0 {
		_ = cw.Write([]string{fmt.Sprintf("%d companies not included: no right to read and download their ledgers", hidden)})
	}
	_ = cw.Write([]string{"Company", "Role", "Account", "Name", "Opening", "Debit", "Credit", "Closing"})
	for _, a := range accounts {
		_ = cw.Write([]string{a.CompanyCode, a.Role, a.Code, tax.SafeCell(a.Name), a.Opening, a.Debit, a.Credit, a.Closing})
	}
	// Totals from every account's full summary (DUET-FIX 05): each company's customer and supplier
	// accounts, then the group total of each side; the two sides are never set off.
	byCompany, group := ledgerTotals(accounts)
	_ = cw.Write([]string{})
	_ = cw.Write([]string{"Totals", "Role", "Accounts", "", "Opening", "Debit", "Credit", "Closing"})
	for _, t := range byCompany {
		_ = cw.Write([]string{t.CompanyCode, t.Role, fmt.Sprint(t.Accounts), "", t.Opening, t.Debit, t.Credit, t.Closing})
	}
	for _, t := range group {
		_ = cw.Write([]string{"All companies shown", t.Role, fmt.Sprint(t.Accounts), "", t.Opening, t.Debit, t.Credit, t.Closing})
	}
	_ = cw.Write([]string{})
	_ = cw.Write([]string{"Date", "Company", "Role", "Account", "Voucher", "Type", "Narration", "Debit", "Credit", "Balance"})
	for _, l := range lines {
		_ = cw.Write([]string{l.Date, l.CompanyCode, l.Role, l.Account, l.Number, l.Type, tax.SafeCell(l.Narration),
			zeroBlank(l.Debit), zeroBlank(l.Credit), l.Balance})
	}
	if truncated {
		_ = cw.Write([]string{fmt.Sprintf("Only the first %d lines are included. Export a shorter period for the rest.", partyExportLimit)})
	}
	cw.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="party-ledger-%s-%s-%s.csv"`, p.Code, from.Format("20060102"), to.Format("20060102")))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

func zeroBlank(s string) string {
	if s == "0.00" {
		return ""
	}
	return s
}

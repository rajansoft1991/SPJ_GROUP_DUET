package finance

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// openingCredit is the credit in a state's electronic credit ledger when its returns start here.
type openingCredit struct {
	Month     string    `json:"month"` // YYYY-MM
	IGST      string    `json:"igst"`
	CGST      string    `json:"cgst"`
	SGST      string    `json:"sgst"`
	UpdatedBy string    `json:"updatedBy"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func loadOpeningCredit(q *req, tx pgx.Tx, state string) (*openingCredit, time.Time, [3]int64, error) {
	var o openingCredit
	var from time.Time
	var v [3]int64
	err := tx.QueryRow(q.ctx, `
		SELECT o.from_month, (o.igst * 100)::bigint, (o.cgst * 100)::bigint, (o.sgst * 100)::bigint, u.full_name, o.updated_at
		  FROM gst_credit_opening o JOIN users u ON u.id = o.updated_by
		 WHERE o.company_id = $1 AND o.state_code = $2`, q.company, state).
		Scan(&from, &v[0], &v[1], &v[2], &o.UpdatedBy, &o.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, time.Time{}, v, nil
	}
	if err != nil {
		return nil, time.Time{}, v, err
	}
	o.Month = from.Format("2006-01")
	o.IGST, o.CGST, o.SGST = tax.Money(v[0]), tax.Money(v[1]), tax.Money(v[2])
	return &o, from, v, nil
}

// creditBroughtForward is the credit the month's GSTR-3B starts with: the state's opening credit, if
// one is set for a month before this one, carried through each month since, each month's return
// using what it can and leaving the rest. Without an opening credit it starts from the first month
// with any document in the state. It assumes the earlier returns were filed as worked out here.
func creditBroughtForward(q *req, tx pgx.Tx, g gstQuery) ([3]int64, error) {
	_, from, bf, err := loadOpeningCredit(q, tx, g.state)
	if err != nil {
		return bf, err
	}
	if g.stateRegs > 1 { // DUET-FIX 07: a state's opening credit cannot be split between its registrations
		from, bf = time.Time{}, [3]int64{}
	}
	switch {
	case !from.IsZero() && from.Equal(g.from):
		return bf, nil // the opening credit is the balance at the start of this very month
	case !from.IsZero() && from.Before(g.from):
		// carry the opening credit forward from its month
	default:
		bf = [3]int64{}
		var first *time.Time
		if err := tx.QueryRow(q.ctx, `
			SELECT min(d) FROM (
			  SELECT min(invoice_date) d FROM sales_invoices WHERE status = 'posted' AND company_id = $2 AND COALESCE(gstin, '') = ANY($1) AND branch_id = ANY($3)
			  UNION ALL SELECT min(bill_date) FROM purchase_bills WHERE status = 'posted' AND company_id = $2 AND COALESCE(gstin, '') = ANY($1) AND branch_id = ANY($3)
			  UNION ALL SELECT min(sale_date) FROM pos_sales WHERE status = 'posted' AND company_id = $2 AND COALESCE(gstin, '') = ANY($1) AND branch_id = ANY($3)
			  UNION ALL SELECT min(note_date) FROM notes WHERE status = 'posted' AND company_id = $2 AND COALESCE(gstin, '') = ANY($1) AND branch_id = ANY($3)
			  UNION ALL SELECT min(doc_date) FROM stock_docs WHERE kind = 'transfer' AND supply_type = 'inter' AND status = 'posted' AND company_id = $2
			                AND ((COALESCE(NULLIF(from_gstin, ''), gstin, '') = ANY($1) AND branch_id = ANY($3)) OR (COALESCE(to_gstin, '') = ANY($1) AND to_branch_id = ANY($3)))) x`,
			g.match(), g.company, g.stateBranches).Scan(&first); err != nil {
			return bf, err
		}
		if first == nil || !first.Before(g.from) {
			return bf, nil
		}
		from = time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	past := g
	past.from, past.to = from, g.from.AddDate(0, 0, -1)
	sales, err := loadGSTLines(q, tx, past, true)
	if err != nil {
		return bf, err
	}
	purchases, err := loadGSTLines(q, tx, past, false)
	if err != nil {
		return bf, err
	}
	month := func(t time.Time) string { return t.Format("2006-01") }
	bySale, byBuy := map[string][]gstLine{}, map[string][]gstLine{}
	for _, l := range sales {
		bySale[month(l.date)] = append(bySale[month(l.date)], l)
	}
	for _, l := range purchases {
		byBuy[month(l.date)] = append(byBuy[month(l.date)], l)
	}
	for m := from; m.Before(g.from); m = m.AddDate(0, 1, 0) {
		r := buildGSTR3BFrom(bySale[month(m)], byBuy[month(m)], bf)
		for i, s := range []string{r.CreditLeft.IGST, r.CreditLeft.CGST, r.CreditLeft.SGST} {
			v, err := tax.ParseFixed(s, tax.ScaleMoney)
			if err != nil {
				return bf, err
			}
			bf[i] = v
		}
	}
	return bf, nil
}

type openingInput struct {
	State string `json:"state"`
	Month string `json:"month"`
	IGST  string `json:"igst"`
	CGST  string `json:"cgst"`
	SGST  string `json:"sgst"`
}

// setOpeningCredit records (or, with all three amounts zero, clears) a state's opening credit.
func (h *Handler) setOpeningCredit(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in openingInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	bad := map[string]string{}
	month, err := time.Parse("2006-01", in.Month)
	if err != nil {
		bad["month"] = "Use a month like 2026-04."
	}
	var v [3]int64
	for i, f := range []struct{ key, val string }{{"igst", in.IGST}, {"cgst", in.CGST}, {"sgst", in.SGST}} {
		if f.val == "" {
			continue
		}
		n, err := tax.ParseFixed(f.val, tax.ScaleMoney)
		if err != nil || n < 0 {
			bad[f.key] = "Enter an amount of 0 or more, with up to 2 decimals."
			continue
		}
		v[i] = n
	}
	if len(bad) > 0 {
		fail(w, r, invalid(bad))
		return
	}
	// The state, and the right to see every branch in it, come from the same check as the returns.
	r2 := r.Clone(r.Context())
	qs := r2.URL.Query()
	qs.Set("state", in.State)
	qs.Set("month", in.Month)
	r2.URL.RawQuery = qs.Encode()
	g, _, err := h.gstScope(q, r2, authz.Edit)
	if err != nil {
		fail(w, r, err)
		return
	}
	if g.state != in.State {
		fail(w, r, invalid(map[string]string{"state": "No branch of this company is in that state."}))
		return
	}
	err = h.tx(q, resGST, authz.Edit, func(tx pgx.Tx) error {
		if v == [3]int64{} {
			if _, err := tx.Exec(q.ctx, `DELETE FROM gst_credit_opening WHERE company_id = $1 AND state_code = $2`, q.company, g.state); err != nil {
				return err
			}
		} else if _, err := tx.Exec(q.ctx, `
			INSERT INTO gst_credit_opening (company_id, state_code, from_month, igst, cgst, sgst, updated_by)
			VALUES ($1, $2, $3, $4::numeric / 100, $5::numeric / 100, $6::numeric / 100, $7)
			ON CONFLICT (company_id, state_code) DO UPDATE SET from_month = EXCLUDED.from_month, igst = EXCLUDED.igst,
			  cgst = EXCLUDED.cgst, sgst = EXCLUDED.sgst, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			q.company, g.state, month, v[0], v[1], v[2], q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "reports.gst_opening_credit_set", "gst_credit_opening", g.state, map[string]any{
			"state": tax.StateName(g.state), "month": in.Month, "igst": tax.Money(v[0]), "cgst": tax.Money(v[1]), "sgst": tax.Money(v[2])})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

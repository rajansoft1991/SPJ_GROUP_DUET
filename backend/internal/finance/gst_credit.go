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

// openingCredit is the credit in a registration's electronic credit ledger when its returns start here.
type openingCredit struct {
	Month     string    `json:"month"` // YYYY-MM
	IGST      string    `json:"igst"`
	CGST      string    `json:"cgst"`
	SGST      string    `json:"sgst"`
	UpdatedBy string    `json:"updatedBy"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func scanOpening(q *req, tx pgx.Tx, state, gstin string) (*openingCredit, time.Time, [3]int64, error) {
	var o openingCredit
	var from time.Time
	var v [3]int64
	err := tx.QueryRow(q.ctx, `
		SELECT o.from_month, (o.igst * 100)::bigint, (o.cgst * 100)::bigint, (o.sgst * 100)::bigint, u.full_name, o.updated_at
		  FROM gst_credit_opening o JOIN users u ON u.id = o.updated_by
		 WHERE o.company_id = $1 AND o.state_code = $2 AND o.gstin = $3`, q.company, state, gstin).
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

// loadOpeningCredit reads the opening credit of the selected registration. A state-level row
// (gstin ”) stays in place. When the state has more than one GSTIN, that row is not applied to
// either registration; the caller routes it for review.
func loadOpeningCredit(q *req, tx pgx.Tx, g gstQuery) (*openingCredit, time.Time, [3]int64, bool, error) {
	if g.gstin != "" {
		o, from, v, err := scanOpening(q, tx, g.state, g.gstin)
		if err != nil || o != nil {
			return o, from, v, false, err
		}
	}
	o, from, v, err := scanOpening(q, tx, g.state, "")
	if err != nil || o == nil {
		return o, from, v, false, err
	}
	if len(g.regs) > 1 && g.gstin != "" {
		return nil, time.Time{}, [3]int64{}, true, nil
	}
	return o, from, v, false, nil
}

// pastCreditHold is true when an earlier unresolved entry can change this month's
// carried-forward credit. The scan starts at the selected registration's opening
// credit when that credit is the start of this return. Vouchers before that date
// are not part of the calculation. GSTR-1 of a later clean month does not use that hold.
func pastCreditHold(q *req, tx pgx.Tx, g gstQuery) (bool, error) {
	opening, from, _, _, err := loadOpeningCredit(q, tx, g)
	if err != nil {
		return false, err
	}
	since := time.Time{}
	if opening != nil && !from.IsZero() && !from.After(g.from) {
		since = from
	}
	return pastBlankGSTIN(q, tx, g, since, g.from)
}

func pastBlankGSTIN(q *req, tx pgx.Tx, g gstQuery, since, before time.Time) (bool, error) {
	if before.IsZero() {
		return false, nil
	}
	var sinceArg any
	if !since.IsZero() {
		sinceArg = since
	}
	var n int
	err := tx.QueryRow(q.ctx, `
		SELECT count(*) FROM (
		  SELECT 1 FROM sales_invoices WHERE company_id = $2 AND status = 'posted' AND deleted_at IS NULL AND invoice_date < $1 AND ($4::date IS NULL OR invoice_date >= $4) AND branch_id = ANY($3) AND COALESCE(gstin, '') = ''
		  UNION ALL
		  SELECT 1 FROM purchase_bills WHERE company_id = $2 AND status = 'posted' AND deleted_at IS NULL AND bill_date < $1 AND ($4::date IS NULL OR bill_date >= $4) AND branch_id = ANY($3) AND COALESCE(gstin, '') = ''
		  UNION ALL
		  SELECT 1 FROM notes WHERE company_id = $2 AND status = 'posted' AND deleted_at IS NULL AND note_date < $1 AND ($4::date IS NULL OR note_date >= $4) AND branch_id = ANY($3) AND COALESCE(gstin, '') = ''
		  UNION ALL
		  SELECT 1 FROM pos_sales WHERE company_id = $2 AND status = 'posted' AND sale_date < $1 AND ($4::date IS NULL OR sale_date >= $4) AND branch_id = ANY($3) AND COALESCE(gstin, '') = ''
		  UNION ALL
		  SELECT 1 FROM pos_returns WHERE company_id = $2 AND status = 'posted' AND return_date < $1 AND ($4::date IS NULL OR return_date >= $4) AND branch_id = ANY($3) AND COALESCE(gstin, '') = ''
		  UNION ALL
		  SELECT 1 FROM stock_docs WHERE company_id = $2 AND kind = 'transfer' AND supply_type = 'inter' AND status = 'posted' AND deleted_at IS NULL
		    AND ((doc_date < $1 AND ($4::date IS NULL OR doc_date >= $4) AND branch_id = ANY($3) AND COALESCE(from_gstin, '') = '')
		      OR (received_date < $1 AND ($4::date IS NULL OR received_date >= $4) AND to_branch_id = ANY($3) AND COALESCE(to_gstin, '') = ''))
		) x`, before, q.company, g.branches, sinceArg).Scan(&n)
	return n > 0, err
}

// creditBroughtForward is the credit the month's GSTR-3B starts with: the selected registration's
// opening credit, if one is set for a month before this one, carried through each month since.
// A state-level historical credit is not guessed onto one of two GSTINs.
func creditBroughtForward(q *req, tx pgx.Tx, g gstQuery) ([3]int64, bool, error) {
	_, from, bf, review, err := loadOpeningCredit(q, tx, g)
	if err != nil {
		return bf, false, err
	}
	blank, err := pastCreditHold(q, tx, g)
	if err != nil {
		return bf, false, err
	}
	review = review || blank
	if review {
		return [3]int64{}, true, nil
	}
	switch {
	case !from.IsZero() && from.Equal(g.from):
		return bf, false, nil
	case !from.IsZero() && from.Before(g.from):
	default:
		bf = [3]int64{}
		var first *time.Time
		if err := tx.QueryRow(q.ctx, `
			SELECT min(d) FROM (
			  SELECT min(invoice_date) d FROM sales_invoices WHERE status = 'posted' AND branch_id = ANY($1)
			    AND ($2 = '' OR COALESCE(gstin, '') = $2)
			  UNION ALL SELECT min(bill_date) FROM purchase_bills WHERE status = 'posted' AND branch_id = ANY($1)
			    AND ($2 = '' OR COALESCE(gstin, '') = $2)
			  UNION ALL SELECT min(sale_date) FROM pos_sales WHERE status = 'posted' AND branch_id = ANY($1)
			    AND ($2 = '' OR COALESCE(gstin, '') = $2)
			  UNION ALL SELECT min(return_date) FROM pos_returns WHERE status = 'posted' AND branch_id = ANY($1)
			    AND ($2 = '' OR COALESCE(gstin, '') = $2)
			  UNION ALL SELECT min(note_date) FROM notes WHERE status = 'posted' AND branch_id = ANY($1)
			    AND ($2 = '' OR COALESCE(gstin, '') = $2)
			  UNION ALL SELECT min(doc_date) FROM stock_docs WHERE kind = 'transfer' AND supply_type = 'inter' AND status = 'posted'
			                AND (branch_id = ANY($1) OR to_branch_id = ANY($1))
			                AND ($2 = '' OR COALESCE(from_gstin, '') = $2 OR COALESCE(to_gstin, '') = $2)) x`, g.branches, g.gstin).Scan(&first); err != nil {
			return bf, false, err
		}
		if first == nil || !first.Before(g.from) {
			return bf, false, nil
		}
		from = time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	past := g
	past.from, past.to = from, g.from.AddDate(0, 0, -1)
	sales, err := loadGSTLines(q, tx, past, true)
	if err != nil {
		return bf, false, err
	}
	sales, err = keepGSTIN(q, tx, past, sales, true)
	if err != nil {
		return bf, false, err
	}
	purchases, err := loadGSTLines(q, tx, past, false)
	if err != nil {
		return bf, false, err
	}
	purchases, err = keepGSTIN(q, tx, past, purchases, false)
	if err != nil {
		return bf, false, err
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
				return bf, false, err
			}
			bf[i] = v
		}
	}
	return bf, false, nil
}

type openingInput struct {
	State string `json:"state"`
	GSTIN string `json:"gstin"`
	Month string `json:"month"`
	IGST  string `json:"igst"`
	CGST  string `json:"cgst"`
	SGST  string `json:"sgst"`
}

// setOpeningCredit records (or, with all three amounts zero, clears) one registration's opening credit.
// The historical state-level row is left in place.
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
	r2 := r.Clone(r.Context())
	qs := r2.URL.Query()
	qs.Set("state", in.State)
	qs.Set("month", in.Month)
	if in.GSTIN != "" {
		qs.Set("gstin", in.GSTIN)
	}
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
	if g.choose {
		fail(w, r, invalid(map[string]string{"gstin": "This state has more than one GST registration. Choose the GSTIN before setting opening credit."}))
		return
	}
	key := ""
	if len(g.regs) > 1 {
		key = g.gstin
	}
	err = h.tx(q, resGST, authz.Edit, func(tx pgx.Tx) error {
		if v == [3]int64{} {
			if _, err := tx.Exec(q.ctx, `DELETE FROM gst_credit_opening WHERE company_id = $1 AND state_code = $2 AND gstin = $3`, q.company, g.state, key); err != nil {
				return err
			}
		} else if _, err := tx.Exec(q.ctx, `
			INSERT INTO gst_credit_opening (company_id, state_code, gstin, from_month, igst, cgst, sgst, updated_by)
			VALUES ($1, $2, $3, $4, $5::numeric / 100, $6::numeric / 100, $7::numeric / 100, $8)
			ON CONFLICT (company_id, state_code, gstin) DO UPDATE SET from_month = EXCLUDED.from_month, igst = EXCLUDED.igst,
			  cgst = EXCLUDED.cgst, sgst = EXCLUDED.sgst, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			q.company, g.state, key, month, v[0], v[1], v[2], q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "reports.gst_opening_credit_set", "gst_credit_opening", g.state, map[string]any{
			"state": tax.StateName(g.state), "gstin": key, "month": in.Month, "igst": tax.Money(v[0]), "cgst": tax.Money(v[1]), "sgst": tax.Money(v[2])})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

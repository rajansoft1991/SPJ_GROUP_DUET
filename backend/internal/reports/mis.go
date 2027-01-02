package reports

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// MIS (Duet D3, Advanced Reporting): month by month, approved sales and purchase less their notes,
// taxable value and document count, and the trading spread (sales taxable less purchase taxable,
// not a gross profit: stock on hand is not valued here). Each side is read under its own report
// right and its own branch limit, so a user with only the sales report sees only sales; a side the
// user may not see comes back empty and marked so. Top five customers and items by sales follow.
type misMonth struct {
	Month           string  `json:"month"`
	Label           string  `json:"label"`
	SalesTaxable    *string `json:"salesTaxable"`
	SalesDocs       *int    `json:"salesDocs"`
	PurchaseTaxable *string `json:"purchaseTaxable"`
	PurchaseDocs    *int    `json:"purchaseDocs"`
	Spread          *string `json:"spread"`
}

type misTop struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Taxable string `json:"taxable"`
}

func (h *Handler) mis(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	bad := map[string]string{}
	branch, err := h.branchFilter(q)
	if err = noteBadBranch(bad, err); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	from, to, err := h.period(q, bad)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if to.Sub(from).Hours() > 24*366 {
		bad["from"] = "Choose at most a year."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	type side struct {
		taxable map[string]string
		docs    map[string]int
		label   map[string]string
		top     map[string][]misTop
	}
	read := func(k docKind) (*side, error) {
		s := &side{taxable: map[string]string{}, docs: map[string]int{}, label: map[string]string{}, top: map[string][]misTop{}}
		err := h.tx(q, k.resource, authz.View, func(tx pgx.Tx) error {
			rows, err := tx.Query(q.ctx, sumSQL(k, "month"), q.company, from, to, branch)
			if err != nil {
				return err
			}
			list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[summaryRow])
			if err != nil {
				return err
			}
			for _, x := range list {
				s.taxable[x.Key], s.docs[x.Key], s.label[x.Key] = x.Taxable, x.Documents, x.Name
			}
			if k.name != "sales" {
				return nil
			}
			for _, g := range []string{k.partyBy, "item"} {
				rows, err := tx.Query(q.ctx, sumSQL(k, g), q.company, from, to, branch)
				if err != nil {
					return err
				}
				list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[summaryRow])
				if err != nil {
					return err
				}
				top := []misTop{}
				for i, x := range list {
					if i == 5 {
						break
					}
					top = append(top, misTop{Code: x.Code, Name: x.Name, Taxable: x.Taxable})
				}
				s.top[g] = top
			}
			return nil
		})
		if errors.Is(err, errNoAccess) {
			return nil, nil
		}
		return s, err
	}
	sales, err := read(salesDocs)
	if err != nil {
		fail(w, r, err)
		return
	}
	purchase, err := read(purchaseDocs)
	if err != nil {
		fail(w, r, err)
		return
	}
	if sales == nil && purchase == nil {
		fail(w, r, errNoAccess)
		return
	}
	months := []misMonth{}
	for m := from.AddDate(0, 0, 1-from.Day()); !m.After(to); m = m.AddDate(0, 1, 0) {
		key := m.Format("2006-01")
		row := misMonth{Month: key, Label: m.Format("January 2006")}
		var st, pt int64
		if sales != nil {
			v, n := "0.00", 0
			if x, ok := sales.taxable[key]; ok {
				v, n = x, sales.docs[key]
			}
			row.SalesTaxable, row.SalesDocs = &v, &n
			st = signedPaise(v)
		}
		if purchase != nil {
			v, n := "0.00", 0
			if x, ok := purchase.taxable[key]; ok {
				v, n = x, purchase.docs[key]
			}
			row.PurchaseTaxable, row.PurchaseDocs = &v, &n
			pt = signedPaise(v)
		}
		if sales != nil && purchase != nil {
			s := tax.FormatFixed(st-pt, 2)
			row.Spread = &s
		}
		months = append(months, row)
	}
	out := map[string]any{"from": from.Format(tax.DateLayout), "to": to.Format(tax.DateLayout), "branch": branch, "months": months,
		"sales": sales != nil, "purchase": purchase != nil}
	if sales != nil {
		out["topCustomers"], out["topItems"] = sales.top["customer"], sales.top["item"]
	}
	httpx.JSON(w, http.StatusOK, out)
}

// signedPaise reads a money figure that may be negative (a month of notes only) into paise.
func signedPaise(v string) int64 {
	neg := strings.HasPrefix(v, "-")
	n, _ := tax.ParseFixed(strings.TrimPrefix(v, "-"), 2)
	if neg {
		return -n
	}
	return n
}

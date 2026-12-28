package finance

import (
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/tax"
	"spjerp/internal/taxref"
)

// datedTDSRate fills a payment's TDS rate left blank with the group's dated reference of that
// section on the payment date (T40). A rate the user entered is kept, and without a dated
// reference a blank rate is refused as before.
func (h *Handler) datedTDSRate(w http.ResponseWriter, r *http.Request, in *paymentInput, action authz.Action) bool {
	if in.Kind != "payment" || strings.TrimSpace(in.TDSSection) == "" || strings.TrimSpace(string(in.TDSRate)) != "" {
		return true
	}
	d, err := time.Parse(tax.DateLayout, strings.TrimSpace(in.Date))
	if err != nil {
		return true
	}
	q := begin(r)
	if all, ids := q.perms.Branches(resPayment, action); !all && len(ids) == 0 {
		return true
	}
	var rule *taxref.Rule
	err = h.companyTx(q, func(tx pgx.Tx) error {
		book, err := taxref.Load(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		if rule, err = book.TDS(in.TDSSection, d); err != nil {
			return invalid(map[string]string{"tdsRate": err.Error()})
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return false
	}
	if rule != nil {
		in.TDSRate = tax.Dec(rule.Rate)
	}
	return true
}

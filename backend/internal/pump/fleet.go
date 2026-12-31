package pump

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Fleet cards (Shift Update B4 to B6 and B11, Rajan's answers of 30 Dec 2026). A branch keeps the oil
// company's fleet cards it sees: a fleet customer's, or the business's own (Own Party). A shift's
// fleet lines are a fleet customer's fuel on the card (Net Loading), fuel drawn on an own card, Cash
// Loading (a customer paying the pump to top up a card) and Apna Card Reconcile (how own-card fuel
// was disposed of). See migration 00004 for how each posts.

type fleetCard struct {
	ID         string  `json:"id"`
	CardNo     string  `json:"cardNo"`
	CardName   string  `json:"cardName"`
	Own        bool    `json:"own"`
	CustomerID *string `json:"customerId"`
	Customer   *string `json:"customer"`
	Active     bool    `json:"active"`
	Verified   bool    `json:"verified"` // false: typed on a shift and not yet checked in this master
}

// listFleetCards answers GET /pump/fleet-cards?branch=: the branch's cards and its own card account.
func (h *Handler) listFleetCards(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	q := begin(r)
	out := map[string]any{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResShift, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT f.id::text, f.card_no, f.card_name, f.own, f.customer_id::text, c.name, f.active, f.verified
			FROM pump_fleet_cards f LEFT JOIN customers c ON c.id = f.customer_id WHERE f.branch_id = $1 ORDER BY f.own DESC, f.card_name, f.card_no`, branch)
		if err != nil {
			return err
		}
		cards, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fleetCard, error) {
			var x fleetCard
			return x, r.Scan(&x.ID, &x.CardNo, &x.CardName, &x.Own, &x.CustomerID, &x.Customer, &x.Active, &x.Verified)
		})
		if err != nil {
			return err
		}
		if cards == nil {
			cards = []fleetCard{}
		}
		var own *string
		if err := tx.QueryRow(q.ctx, `SELECT own_card_account_id::text FROM pump_branches WHERE branch_id = $1`, branch).Scan(&own); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		type acc struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		rows, err = tx.Query(q.ctx, `SELECT id::text, code || ' ' || name FROM accounts WHERE company_id = $1 AND is_active AND nature = 'asset'
			AND COALESCE(system_key, '') NOT IN ('receivables', 'payables') AND (owner_branch_id IS NULL OR owner_branch_id = $2) ORDER BY code LIMIT 500`, q.company, branch)
		if err != nil {
			return err
		}
		accs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (acc, error) {
			var x acc
			return x, r.Scan(&x.ID, &x.Name)
		})
		if err != nil {
			return err
		}
		out["cards"], out["ownCardAccountId"], out["assetAccounts"] = cards, own, accs
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// saveFleetCards answers PUT /pump/fleet-cards?branch=: the whole list, and the account that keeps the
// business's money on its own cards. A card left out is switched off, never deleted.
func (h *Handler) saveFleetCards(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	var in struct {
		OwnCardAccountID string `json:"ownCardAccountId"`
		Cards            []struct {
			ID         string `json:"id"`
			CardNo     string `json:"cardNo"`
			CardName   string `json:"cardName"`
			Own        bool   `json:"own"`
			CustomerID string `json:"customerId"`
			Active     *bool  `json:"active"`
		} `json:"cards"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return errNoAccess
		}
		f := fieldErrors{}
		var ownAcc *uuid.UUID
		if s := strings.TrimSpace(in.OwnCardAccountID); s != "" {
			a, err := uuid.Parse(s)
			var nature string
			if err == nil {
				err = tx.QueryRow(q.ctx, `SELECT nature FROM accounts WHERE id = $1 AND company_id = $2 AND is_active AND COALESCE(system_key, '') NOT IN ('receivables', 'payables')`, a, q.company).Scan(&nature)
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) && !strings.HasPrefix(err.Error(), "invalid UUID") {
				return err
			}
			if err != nil || nature != "asset" {
				f["ownCardAccountId"] = "Choose an active asset account: the money on the business's own cards."
			} else {
				ownAcc = &a
			}
		}
		kept := []uuid.UUID{}
		seen := map[string]bool{}
		for i, c := range in.Cards {
			key := fmt.Sprintf("cards.%d", i)
			no, name := strings.ToUpper(strings.TrimSpace(c.CardNo)), strings.TrimSpace(c.CardName)
			if l := len([]rune(no)); l < 4 || l > 20 || name == "" || len([]rune(name)) > 50 {
				f[key] = "Give the card number (4 to 20 characters) and the name on the card (up to 50)."
				continue
			}
			if seen[no] {
				f[key] = "Give each card once."
				continue
			}
			seen[no] = true
			var cust *uuid.UUID
			if s := strings.TrimSpace(c.CustomerID); s != "" && !c.Own {
				id, err := uuid.Parse(s)
				var ok bool
				if err == nil {
					if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id = $1 AND company_id = $2)`, id, q.company).Scan(&ok); err != nil {
						return err
					}
				}
				if !ok {
					f[key] = "Choose a customer of this company."
					continue
				}
				cust = &id
			}
			active := c.Active == nil || *c.Active
			if c.ID != "" {
				id, err := uuid.Parse(c.ID)
				var used bool
				var own bool
				if err == nil {
					err = tx.QueryRow(q.ctx, `SELECT own, EXISTS (SELECT 1 FROM pump_fleet_lines WHERE card_id = $1) FROM pump_fleet_cards WHERE id = $1 AND branch_id = $2`, id, branch).Scan(&own, &used)
				}
				if err != nil && !errors.Is(err, pgx.ErrNoRows) && !strings.HasPrefix(err.Error(), "invalid UUID") {
					return err
				}
				if err != nil {
					f[key] = "This card is not of this branch."
					continue
				}
				if used && own != c.Own {
					f[key] = "Shifts already name this card, so whether it is an own card stays as it is."
					continue
				}
				if _, err := tx.Exec(q.ctx, `UPDATE pump_fleet_cards SET card_no = $2, card_name = $3, own = $4, customer_id = $5, active = $6, updated_by = $7, updated_at = now(), verified = true WHERE id = $1`,
					id, no, name, c.Own, cust, active, q.p.UserID); err != nil {
					var pe *pgconn.PgError
					if errors.As(err, &pe) && pe.Code == "23505" {
						f[key] = "This branch already has a card of this number."
						continue
					}
					return err
				}
				kept = append(kept, id)
				continue
			}
			var taken bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_fleet_cards WHERE branch_id = $1 AND upper(btrim(card_no)) = $2)`, branch, no).Scan(&taken); err != nil {
				return err
			}
			if taken {
				f[key] = "This branch already has a card of this number."
				continue
			}
			var id uuid.UUID
			if err := tx.QueryRow(q.ctx, `INSERT INTO pump_fleet_cards (company_id, branch_id, card_no, card_name, own, customer_id, active, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
				q.company, branch, no, name, c.Own, cust, active, q.p.UserID).Scan(&id); err != nil {
				var pe *pgconn.PgError
				if errors.As(err, &pe) && pe.Code == "23505" {
					f[key] = "This branch already has a card of this number."
					continue
				}
				return err
			}
			kept = append(kept, id)
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_fleet_cards SET active = false, updated_by = $3, updated_at = now() WHERE branch_id = $1 AND active AND NOT (id = ANY ($2))`,
			branch, kept, q.p.UserID); err != nil {
			return err
		}
		if ownAcc != nil {
			tag, err := tx.Exec(q.ctx, `UPDATE pump_branches SET own_card_account_id = $2, updated_by = $3, updated_at = now() WHERE branch_id = $1`, branch, ownAcc, q.p.UserID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return fieldErrors{"ownCardAccountId": "Set up the branch in Fuel station setup first."}
			}
		}
		q.audit(tx, "fleet_cards_set", "branch", branch.String(), map[string]any{"cards": len(in.Cards)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fleetLineView is one fleet line of a shift.
type fleetLineView struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"` // fleet, own, loading, reconcile or netload
	CardID     *string `json:"cardId"`
	CardNo     *string `json:"cardNo"`
	CardName   *string `json:"cardName"`
	Verified   *bool   `json:"cardVerified"`
	Particular *string `json:"particular"`
	Category   *string `json:"category"`
	PartyID    *string `json:"partyId"` // the customer, employee or transaction mode its category names
	MopID      *string `json:"mopId"`
	Mop        *string `json:"mop"`
	Vehicle    *string `json:"vehicle"`
	ItemID     *string `json:"itemId"`
	Item       *string `json:"item"`
	RateType   *string `json:"rateType"`
	Litres     *string `json:"litres"`
	Rate       *string `json:"rate"`
	Amount     string  `json:"amount"`
	ChallanNo  *string `json:"challanNo"`
	Mode       *string `json:"mode"`
	Remarks    *string `json:"remarks"`
	ReceiptNo  *string `json:"receiptNo"`
	SourceID   *string `json:"sourceId"`
	Source     *int    `json:"source"` // the place in this list of the line it is linked to
	// An own draw: what Apna Card Reconcile accounts for and what remains. A fleet sale: what Net
	// Loading records of it, the difference and whether it is settled.
	Linked    *string `json:"linked,omitempty"`
	Remaining *string `json:"remaining,omitempty"`
	// An own draw's litres accounted for and still to account for (Apna Card Reconcile): a draw is
	// reconciled only when both its amount and its litres are.
	LinkedLitres    *string `json:"linkedLitres,omitempty"`
	RemainingLitres *string `json:"remainingLitres,omitempty"`
	// A fleet sale's Net Loading: confirmed is the oil company's record entered on the shift. It is an
	// operational confirmation only, never proof that the money was settled: settlement is the fleet
	// card settlement posted against the clearing account.
	Confirmed *bool `json:"confirmed,omitempty"`
	// A fleet sale's Net Loading figures: the TDS the oil company keeps back at the branch's percent,
	// the credit expected (gross less TDS), the credit confirmed by Net Loading lines, what is still
	// pending, and a status: pending (nothing confirmed), partial, confirmed (within ₹1), or over.
	TDS              *string `json:"tds,omitempty"`
	ExpectedCredit   *string `json:"expectedCredit,omitempty"`
	ConfirmedCredit  *string `json:"confirmedCredit,omitempty"`
	PendingCredit    *string `json:"pendingCredit,omitempty"`
	NetLoadingStatus *string `json:"netLoadingStatus,omitempty"`
}

func loadFleetLines(q *req, tx pgx.Tx, shift uuid.UUID) ([]fleetLineView, error) {
	rows, err := tx.Query(q.ctx, `SELECT l.id::text, l.kind, l.card_id::text, f.card_no, f.card_name, f.verified, l.particular, l.category,
		COALESCE(l.customer_id, l.employee_id, CASE WHEN l.kind = 'reconcile' THEN l.mop_id END)::text, l.mop_id::text, m.name, l.vehicle, l.item_id::text, i.name, l.rate_type,
		trim_scale(l.litres)::text, l.rate::text, l.amount::text, l.challan_no, l.mode, l.remarks, p.payment_no, l.source_id::text
		FROM pump_fleet_lines l LEFT JOIN pump_fleet_cards f ON f.id = l.card_id LEFT JOIN items i ON i.id = l.item_id LEFT JOIN payments p ON p.id = l.payment_id
		LEFT JOIN pump_mops m ON m.id = l.mop_id
		WHERE l.shift_id = $1 ORDER BY array_position(ARRAY['fleet', 'own', 'loading', 'reconcile', 'netload'], l.kind), l.challan_no NULLS LAST, l.id`, shift)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fleetLineView, error) {
		var x fleetLineView
		return x, r.Scan(&x.ID, &x.Kind, &x.CardID, &x.CardNo, &x.CardName, &x.Verified, &x.Particular, &x.Category, &x.PartyID, &x.MopID, &x.Mop, &x.Vehicle,
			&x.ItemID, &x.Item, &x.RateType, &x.Litres, &x.Rate, &x.Amount, &x.ChallanNo, &x.Mode, &x.Remarks, &x.ReceiptNo, &x.SourceID)
	})
	if out == nil {
		out = []fleetLineView{}
	}
	if err != nil {
		return out, err
	}
	// The branch's Net Loading TDS percent (thousandths of a percent; 0.100% unless set).
	tdsRate := int64(100)
	if err := tx.QueryRow(q.ctx, `SELECT (p.net_loading_tds * 1000)::bigint FROM pump_shifts s JOIN pump_branches p ON p.branch_id = s.branch_id WHERE s.id = $1`, shift).Scan(&tdsRate); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	// Link each line to its source by place, and add up what each source's linked lines account for.
	at := map[string]int{}
	for i, x := range out {
		at[x.ID] = i
	}
	linked := map[string][2]int64{} // litres, amount
	for i, x := range out {
		if x.SourceID != nil {
			if j, ok := at[*x.SourceID]; ok {
				out[i].Source = &j
			}
			a, _ := tax.ParseFixed(x.Amount, tax.ScaleMoney)
			var l int64
			if x.Litres != nil {
				l, _ = tax.ParseFixed(*x.Litres, tax.ScaleQty)
			}
			s := linked[*x.SourceID]
			linked[*x.SourceID] = [2]int64{s[0] + l, s[1] + a}
		}
	}
	for i, x := range out {
		if x.Kind != "own" && x.Kind != "fleet" {
			continue
		}
		a, _ := tax.ParseFixed(x.Amount, tax.ScaleMoney)
		s := linked[x.ID]
		l, rem := tax.Money(s[1]), tax.Money(a-s[1])
		out[i].Linked, out[i].Remaining = &l, &rem
		if x.Kind == "own" {
			var drawn int64
			if x.Litres != nil {
				drawn, _ = tax.ParseFixed(*x.Litres, tax.ScaleQty)
			}
			ll, rl := tax.FormatFixed(s[0], tax.ScaleQty), signedQty(drawn-s[0])
			out[i].LinkedLitres, out[i].RemainingLitres = &ll, &rl
		}
		if x.Kind == "fleet" {
			confirmed := s[1] > 0
			out[i].Confirmed = &confirmed
			t := tdsPaise(a, tdsRate)
			exp := a - t
			st := "pending"
			switch d := exp - s[1]; {
			case s[1] == 0:
			case d > 100:
				st = "partial"
			case d < -100:
				st = "over"
			default:
				st = "confirmed"
			}
			ts, es, cs, ps := tax.Money(t), tax.Money(exp), tax.Money(s[1]), tax.Money(exp-s[1])
			out[i].TDS, out[i].ExpectedCredit, out[i].ConfirmedCredit, out[i].PendingCredit, out[i].NetLoadingStatus = &ts, &es, &cs, &ps, &st
		}
	}
	return out, nil
}

// fleetLineIn is a fleet line as saveShift takes it.
type fleetLineIn struct {
	Kind       string  `json:"kind"`
	CardID     string  `json:"cardId"`
	CardNo     string  `json:"cardNo"`   // a card typed on the shift (up to 20), when no master card is chosen
	CardName   string  `json:"cardName"` // its printed name (up to 50)
	Particular string  `json:"particular"`
	Category   string  `json:"category"` // Apna Card Reconcile: whom or how the own-card fuel went
	PartyID    string  `json:"partyId"`  // the customer, employee or transaction mode of the category
	MopID      string  `json:"mopId"`    // Cash Loading and Net Loading: the transaction mode
	Vehicle    string  `json:"vehicle"`
	ItemID     string  `json:"itemId"`
	RateType   string  `json:"rateType"`
	Litres     tax.Dec `json:"litres"`
	Rate       tax.Dec `json:"rate"`
	Amount     tax.Dec `json:"amount"`
	ChallanNo  string  `json:"challanNo"`
	Mode       string  `json:"mode"`
	Remarks    string  `json:"remarks"`
	Source     *int    `json:"source"` // Apna Card Reconcile: its own draw; Net Loading: its fleet sale (place in this list)
	// The line's id as saved, kept when the shift is saved again, and the saved id of the line it is
	// linked to; a link by id wins over a link by place, so a link never follows a row that moved.
	ID       string `json:"id"`
	SourceID string `json:"sourceId"`
}

// reconcileLitresTolerance is the litres an own draw may differ from its Apna Card Reconcile lines and
// still count as reconciled: half of the smallest litre a line shows to two decimals, for litres worked
// out from amounts (Duet default, documented in the correction handoff).
const reconcileLitresTolerance = 5 // thousandths of a litre

func signedQty(n int64) string {
	if n < 0 {
		return "-" + tax.FormatFixed(-n, tax.ScaleQty)
	}
	return tax.FormatFixed(n, tax.ScaleQty)
}

// fleetCardFor finds or records the card a fleet line names: a master card by id, or by the number
// typed on the shift. A customer's card typed for the first time is recorded in the master as not yet
// checked (audited, and listed for a check); an own card must already be in the master as own.
func fleetCardFor(q *req, tx pgx.Tx, branch uuid.UUID, l fleetLineIn, wantOwn bool) (*uuid.UUID, string, error) {
	var id uuid.UUID
	var own, active bool
	var name string
	var err error
	if s := strings.TrimSpace(l.CardID); s != "" {
		id, err = uuid.Parse(s)
		if err == nil {
			err = tx.QueryRow(q.ctx, `SELECT own, active, card_name FROM pump_fleet_cards WHERE id = $1 AND branch_id = $2`, id, branch).Scan(&own, &active, &name)
		}
	} else {
		no, nm := strings.ToUpper(strings.TrimSpace(l.CardNo)), strings.TrimSpace(l.CardName)
		if n := len([]rune(no)); n < 4 || n > 20 || nm == "" || len([]rune(nm)) > 50 {
			return nil, "Give the card number (4 to 20 characters) and the name printed on it (up to 50).", nil
		}
		err = tx.QueryRow(q.ctx, `SELECT id, own, active, card_name FROM pump_fleet_cards WHERE branch_id = $1 AND upper(btrim(card_no)) = $2`, branch, no).Scan(&id, &own, &active, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			if wantOwn {
				return nil, "Card " + no + " is not among the branch's own cards; add it in Fleet cards first.", nil
			}
			if err := tx.QueryRow(q.ctx, `INSERT INTO pump_fleet_cards (company_id, branch_id, card_no, card_name, own, active, verified, updated_by)
				VALUES ($1, $2, $3, $4, false, true, false, $5) RETURNING id`, q.company, branch, no, nm, q.p.UserID).Scan(&id); err != nil {
				return nil, "", err
			}
			q.audit(tx, "fleet_card_typed", "fleet_card", id.String(), map[string]any{"cardNo": no, "cardName": nm})
			return &id, "", nil
		}
		if err == nil && !strings.EqualFold(strings.TrimSpace(name), nm) {
			return nil, fmt.Sprintf("Card %s is in Fleet cards as %q; give that name, or correct the card there.", no, name), nil
		}
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) && !strings.HasPrefix(err.Error(), "invalid UUID") {
		return nil, "", err
	}
	if err != nil || !active {
		return nil, "Choose an active fleet card of this branch.", nil
	}
	if own != wantOwn {
		if own {
			return nil, "This is an own card: enter it under Own Party.", nil
		}
		return nil, "This is a customer's card, not one of the branch's own cards.", nil
	}
	return &id, "", nil
}

// fleetChecks are the rules saveFleetLines needs from outside: whether the person may type a manual
// rate, and the shift's day.
type fleetChecks struct {
	manual bool
	day    time.Time
}

// saveFleetLines replaces a shift's fleet lines.
//   - Fleet Sale Customer and Own Party: a card, a product on the shift's nozzles, the rate type and the
//     litres or the amount (fuelCalc); a fleet sale names the vehicle; a challan is used once at the
//     branch.
//   - Cash Loading: a customer's card, the amount and how it was paid (a mode, or a transaction mode).
//   - Apna Card Reconcile: the own draw it accounts for, a category and its particular, and the fuel
//     line (same product as the draw); all of a draw's lines add up to no more than the draw.
//   - Net Loading: the fleet sale it records, the amount the oil company records for it (no more than
//     the sale) and the transaction mode. It posts nothing: the sale's receipt already counts it.
func saveFleetLines(q *req, tx pgx.Tx, shift, branch uuid.UUID, rates map[uuid.UUID][]shiftRate, lines []fleetLineIn, f fieldErrors, c fleetChecks) error {
	if _, err := tx.Exec(q.ctx, `DELETE FROM pump_fleet_lines WHERE shift_id = $1`, shift); err != nil {
		return err
	}
	challans := map[string]bool{}
	ids := make([]*uuid.UUID, len(lines))
	// Stable ids: a line saved before keeps its id; a link by the saved id of its source wins over a
	// link by place.
	keep := make([]*uuid.UUID, len(lines))
	byID := map[uuid.UUID]int{}
	for i, l := range lines {
		if id, err := uuid.Parse(strings.TrimSpace(l.ID)); err == nil {
			if _, dup := byID[id]; !dup {
				byID[id] = i
				keep[i] = &id
			}
		}
	}
	for i, l := range lines {
		if sid, err := uuid.Parse(strings.TrimSpace(l.SourceID)); err == nil {
			if j, ok := byID[sid]; ok {
				lines[i].Source = &j
			}
		}
	}
	type src struct {
		kind           string
		card, item     *uuid.UUID
		litres, amount int64
	}
	srcs := make([]*src, len(lines))
	used := map[int][2]int64{}
	// Sources first (fleet sales and own draws), so a linked line can come before or after its source.
	order := []int{}
	for i, l := range lines {
		if l.Kind == "fleet" || l.Kind == "own" {
			order = append(order, i)
		}
	}
	for i, l := range lines {
		if l.Kind != "fleet" && l.Kind != "own" {
			order = append(order, i)
		}
	}
	for _, i := range order {
		l := lines[i]
		key := fmt.Sprintf("fleetLines.%d", i)
		remarks := strings.TrimSpace(l.Remarks)
		if len([]rune(remarks)) > 250 {
			f[key] = "Keep the remarks to 250 characters."
			continue
		}
		var card, item, customer, employee, mop, source *uuid.UUID
		var litres, rate, amount int64
		var rateType, category *string
		mode, particular, vehicle := strings.TrimSpace(l.Mode), strings.TrimSpace(l.Particular), strings.ToUpper(strings.TrimSpace(l.Vehicle))
		var linkedSrc *src
		if l.Kind == "reconcile" || l.Kind == "netload" {
			want := map[string]string{"reconcile": "own", "netload": "fleet"}[l.Kind]
			if l.Source == nil || *l.Source < 0 || *l.Source >= len(lines) || srcs[*l.Source] == nil || srcs[*l.Source].kind != want {
				if l.Kind == "reconcile" {
					f[key] = "Choose the Own Party draw this line accounts for."
				} else {
					f[key] = "Choose the Fleet Sale Customer line this Net Loading records."
				}
				continue
			}
			linkedSrc, source = srcs[*l.Source], ids[*l.Source]
		}
		switch l.Kind {
		case "fleet", "own":
			cd, msg, err := fleetCardFor(q, tx, branch, l, l.Kind == "own")
			if err != nil {
				return err
			}
			if msg != "" {
				f[key] = msg
				continue
			}
			card = cd
			fallthrough
		case "reconcile":
			it, err := uuid.Parse(l.ItemID)
			rs, ok := rates[it]
			if err != nil || !ok {
				f[key] = "Choose a product sold through this shift's nozzles."
				continue
			}
			if linkedSrc != nil && (linkedSrc.item == nil || *linkedSrc.item != it) {
				f[key] = "An Apna Card Reconcile line is of the product its own draw was."
				continue
			}
			ls, r, a, msg := fuelCalc(rs, fuelLine{RateType: l.RateType, Rate: l.Rate, Litres: l.Litres, Amount: l.Amount}, c.manual)
			if msg != "" {
				f[key] = msg
				continue
			}
			litres, rate, amount, item = ls, r, a, &it
			rt := strings.TrimSpace(l.RateType)
			if rt == "" {
				rt = "day"
			}
			rateType = &rt
			if len([]rune(vehicle)) > 15 {
				f[key] = "Keep the vehicle number to 15 characters."
				continue
			}
			if l.Kind == "fleet" && vehicle == "" {
				f[key] = "Give the vehicle number."
				continue
			}
			if l.Kind == "reconcile" {
				cat := strings.TrimSpace(l.Category)
				p, msg, err := pickPerson(q, tx, branch, cat, l.PartyID, c.day, "", "customer", "manager", "supervisor", "dsm", "driver", "employee", "mode")
				if err != nil {
					return err
				}
				if msg != "" {
					f[key] = msg
					continue
				}
				customer, employee, mop, category, particular = p.customer, p.employee, p.mop, &cat, p.name
				switch {
				case p.mop == nil:
					mode = "credit"
				case p.mopKind == "cash" || p.mopKind == "upi" || p.mopKind == "card":
					mode = p.mopKind
				default:
					mode = "transfer"
				}
				u := used[*l.Source]
				u[0], u[1] = u[0]+litres, u[1]+amount
				used[*l.Source] = u
				if u[1] > linkedSrc.amount || u[0] > linkedSrc.litres+reconcileLitresTolerance {
					f[key] = fmt.Sprintf("The own draw is %s L, ₹%s; Apna Card Reconcile cannot account for more litres or more money than that.", tax.FormatFixed(linkedSrc.litres, tax.ScaleQty), tax.Money(linkedSrc.amount))
					continue
				}
				// The reconcile line may name the vehicle and a challan of its own (optional; a challan
				// here is a reference, not a sale challan, so it is not checked against the branch's).
				if ch := strings.ToUpper(strings.TrimSpace(l.ChallanNo)); len([]rune(ch)) > 50 {
					f[key] = "Keep the challan number to 50 characters."
					continue
				}
				break
			}
			ch := strings.ToUpper(strings.TrimSpace(l.ChallanNo))
			if len([]rune(ch)) > 50 {
				f[key] = "Keep the challan number to 50 characters."
				continue
			}
			if ch != "" {
				if challans[ch] {
					f[key] = "Challan " + ch + " is given twice."
					continue
				}
				challans[ch] = true
				var dup bool
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_fleet_lines l JOIN pump_shifts s ON s.id = l.shift_id
					WHERE s.branch_id = $1 AND l.shift_id <> $2 AND upper(l.challan_no) = $3)`, branch, shift, ch).Scan(&dup); err != nil {
					return err
				}
				if dup {
					f[key] = "Challan " + ch + " is already used at this branch."
					continue
				}
			}
			mode = ""
		case "loading", "netload":
			amount = money(l.Amount, f, key)
			if amount <= 0 {
				f[key] = "Give the amount."
				continue
			}
			if l.Kind == "loading" {
				cd, msg, err := fleetCardFor(q, tx, branch, l, false)
				if err != nil {
					return err
				}
				if msg != "" {
					f[key] = msg
					continue
				}
				card = cd
			} else {
				card = linkedSrc.card
				u := used[*l.Source]
				u[1] += amount
				used[*l.Source] = u
				if u[1] > linkedSrc.amount {
					f[key] = fmt.Sprintf("The fleet sale is ₹%s; Net Loading cannot record more for it.", tax.Money(linkedSrc.amount))
					continue
				}
			}
			if s := strings.TrimSpace(l.MopID); s != "" {
				p, msg, err := pickPerson(q, tx, branch, "mode", s, c.day, "receipt", "mode")
				if err != nil {
					return err
				}
				if msg != "" {
					f[key] = "Choose a transaction mode that may take a receipt."
					continue
				}
				mop = p.mop
				switch p.mopKind {
				case "cash", "upi", "card":
					mode = p.mopKind
				default:
					mode = "transfer"
				}
			} else if l.Kind == "netload" {
				f[key] = "Choose the transaction mode."
				continue
			}
			if l.Kind == "netload" {
				mode = ""
				break
			}
			if !map[string]bool{"cash": true, "upi": true, "card": true, "cheque": true, "transfer": true}[mode] {
				f[key] = "Choose how it was paid."
				continue
			}
		default:
			f[key] = "Choose Fleet Sale Customer, Own Party, Cash Loading, Apna Card Reconcile or Net Loading."
			continue
		}
		var lp, rp *int64
		if item != nil {
			lp, rp = &litres, &rate
		}
		var modeArg *string
		if mode != "" {
			modeArg = &mode
		}
		id := uuid.New()
		if keep[i] != nil {
			id = *keep[i]
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO pump_fleet_lines (id, company_id, shift_id, kind, card_id, particular, vehicle, item_id, litres, rate, amount, challan_no, mode, remarks,
			rate_type, category, customer_id, employee_id, mop_id, source_id)
			VALUES ($20, $1, $2, $3, $4, NULLIF(left($5, 80), ''), NULLIF($6, ''), $7, $8::numeric / 1000, $9::numeric / 100, $10::numeric / 100, NULLIF(upper(btrim($11)), ''), $12, NULLIF($13, ''),
			$14, $15, $16, $17, $18, $19) RETURNING id`,
			q.company, shift, l.Kind, card, particular, vehicle, item, lp, rp, amount, l.ChallanNo, modeArg, remarks, rateType, category, customer, employee, mop, source, id).Scan(&id); err != nil {
			return err
		}
		ids[i] = &id
		if l.Kind == "fleet" || l.Kind == "own" {
			srcs[i] = &src{kind: l.Kind, card: card, item: item, litres: litres, amount: amount}
		}
	}
	return nil
}

// tdsPaise is the TDS on a gross in paise at a percent given in thousandths (100 = 0.10%), rounded to
// the paisa, half up.
func tdsPaise(gross, rate int64) int64 {
	if gross <= 0 || rate <= 0 {
		return 0
	}
	return (gross*rate + 50000) / 100000
}

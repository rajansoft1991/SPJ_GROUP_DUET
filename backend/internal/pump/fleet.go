package pump

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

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
		rows, err := tx.Query(q.ctx, `SELECT f.id::text, f.card_no, f.card_name, f.own, f.customer_id::text, c.name, f.active
			FROM pump_fleet_cards f LEFT JOIN customers c ON c.id = f.customer_id WHERE f.branch_id = $1 ORDER BY f.own DESC, f.card_name, f.card_no`, branch)
		if err != nil {
			return err
		}
		cards, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fleetCard, error) {
			var x fleetCard
			return x, r.Scan(&x.ID, &x.CardNo, &x.CardName, &x.Own, &x.CustomerID, &x.Customer, &x.Active)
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
			if l := len([]rune(no)); l < 4 || l > 30 || name == "" || len([]rune(name)) > 80 {
				f[key] = "Give the card number (4 to 30 characters) and the name on the card."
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
				if _, err := tx.Exec(q.ctx, `UPDATE pump_fleet_cards SET card_no = $2, card_name = $3, own = $4, customer_id = $5, active = $6, updated_by = $7, updated_at = now() WHERE id = $1`,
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
	Kind       string  `json:"kind"` // fleet, own, loading or reconcile
	CardID     *string `json:"cardId"`
	CardNo     *string `json:"cardNo"`
	CardName   *string `json:"cardName"`
	Particular *string `json:"particular"`
	Vehicle    *string `json:"vehicle"`
	ItemID     *string `json:"itemId"`
	Item       *string `json:"item"`
	Litres     *string `json:"litres"`
	Rate       *string `json:"rate"`
	Amount     string  `json:"amount"`
	ChallanNo  *string `json:"challanNo"`
	Mode       *string `json:"mode"`
	Remarks    *string `json:"remarks"`
	ReceiptNo  *string `json:"receiptNo"`
}

func loadFleetLines(q *req, tx pgx.Tx, shift uuid.UUID) ([]fleetLineView, error) {
	rows, err := tx.Query(q.ctx, `SELECT l.kind, l.card_id::text, f.card_no, f.card_name, l.particular, l.vehicle, l.item_id::text, i.name, trim_scale(l.litres)::text, l.rate::text,
		l.amount::text, l.challan_no, l.mode, l.remarks, p.payment_no
		FROM pump_fleet_lines l LEFT JOIN pump_fleet_cards f ON f.id = l.card_id LEFT JOIN items i ON i.id = l.item_id LEFT JOIN payments p ON p.id = l.payment_id
		WHERE l.shift_id = $1 ORDER BY l.kind, l.challan_no NULLS LAST, l.id`, shift)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fleetLineView, error) {
		var x fleetLineView
		return x, r.Scan(&x.Kind, &x.CardID, &x.CardNo, &x.CardName, &x.Particular, &x.Vehicle, &x.ItemID, &x.Item, &x.Litres, &x.Rate, &x.Amount, &x.ChallanNo, &x.Mode, &x.Remarks, &x.ReceiptNo)
	})
	if out == nil {
		out = []fleetLineView{}
	}
	return out, err
}

// fleetLineIn is a fleet line as saveShift takes it.
type fleetLineIn struct {
	Kind       string  `json:"kind"`
	CardID     string  `json:"cardId"`
	Particular string  `json:"particular"`
	Vehicle    string  `json:"vehicle"`
	ItemID     string  `json:"itemId"`
	Litres     tax.Dec `json:"litres"`
	Rate       tax.Dec `json:"rate"`
	Amount     tax.Dec `json:"amount"`
	ChallanNo  string  `json:"challanNo"`
	Mode       string  `json:"mode"`
	Remarks    string  `json:"remarks"`
}

// saveFleetLines replaces a shift's fleet lines. A fuel line (fleet or own) names an active card of
// the branch, a product on the shift's nozzles, the litres and a rate the shift's rates allow; its
// amount is the litres at the rate and its challan is used once at the branch. Cash Loading names a
// card, the amount and how it was paid; a reconcile line who or how the own-card fuel went.
func saveFleetLines(q *req, tx pgx.Tx, shift, branch uuid.UUID, rates map[uuid.UUID][]shiftRate, lines []fleetLineIn, f fieldErrors) error {
	if _, err := tx.Exec(q.ctx, `DELETE FROM pump_fleet_lines WHERE shift_id = $1`, shift); err != nil {
		return err
	}
	challans := map[string]bool{}
	for i, l := range lines {
		key := fmt.Sprintf("fleetLines.%d", i)
		var card *uuid.UUID
		if l.Kind != "reconcile" {
			id, err := uuid.Parse(l.CardID)
			var own, active bool
			if err == nil {
				err = tx.QueryRow(q.ctx, `SELECT own, active FROM pump_fleet_cards WHERE id = $1 AND branch_id = $2`, id, branch).Scan(&own, &active)
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) && !strings.HasPrefix(err.Error(), "invalid UUID") {
				return err
			}
			if err != nil || !active {
				f[key] = "Choose an active fleet card of this branch."
				continue
			}
			if l.Kind == "fleet" && own {
				f[key] = "This is an own card: enter it under Own Party."
				continue
			}
			if l.Kind == "own" && !own {
				f[key] = "This is a customer's card: enter it under Fleet Customer."
				continue
			}
			card = &id
		}
		var item *uuid.UUID
		var litres, rate, amount int64
		mode, particular, vehicle := strings.TrimSpace(l.Mode), strings.TrimSpace(l.Particular), strings.ToUpper(strings.TrimSpace(l.Vehicle))
		switch l.Kind {
		case "fleet", "own":
			it, err := uuid.Parse(l.ItemID)
			rs, ok := rates[it]
			if err != nil || !ok {
				f[key] = "Choose a product sold through this shift's nozzles."
				continue
			}
			litres = qty(l.Litres, f, key)
			if litres <= 0 {
				f[key] = "Give the litres."
				continue
			}
			r, msg := pickRate(rs, l.Rate)
			if msg != "" {
				f[key] = msg
				continue
			}
			rate, amount, item = r, tax.MulDiv(litres, r, 1, 1000), &it
			if l.Kind == "fleet" && vehicle == "" {
				f[key] = "Give the vehicle number."
				continue
			}
			ch := strings.ToUpper(strings.TrimSpace(l.ChallanNo))
			if ch != "" {
				if challans[ch] {
					f[key] = "Challan " + ch + " is given twice."
					continue
				}
				challans[ch] = true
				var used bool
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_fleet_lines l JOIN pump_shifts s ON s.id = l.shift_id
					WHERE s.branch_id = $1 AND l.shift_id <> $2 AND upper(l.challan_no) = $3)`, branch, shift, ch).Scan(&used); err != nil {
					return err
				}
				if used {
					f[key] = "Challan " + ch + " is already used at this branch."
					continue
				}
			}
			mode = ""
		case "loading", "reconcile":
			amount = money(l.Amount, f, key)
			if amount <= 0 {
				f[key] = "Give the amount."
				continue
			}
			allowed := map[string]bool{"cash": true, "upi": true, "card": true, "cheque": true, "transfer": true}
			if l.Kind == "reconcile" {
				allowed = map[string]bool{"cash": true, "upi": true, "card": true, "credit": true}
				if particular == "" {
					f[key] = "Say who or how the own-card fuel went: cash, PhonePe, card or the credit customer."
					continue
				}
			}
			if !allowed[mode] {
				f[key] = "Choose how it was paid."
				continue
			}
		default:
			f[key] = "Choose Fleet Customer, Own Party, Cash Loading or Apna Card Reconcile."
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
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_fleet_lines (company_id, shift_id, kind, card_id, particular, vehicle, item_id, litres, rate, amount, challan_no, mode, remarks)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7, $8::numeric / 1000, $9::numeric / 100, $10::numeric / 100, NULLIF(upper(btrim($11)), ''), $12, NULLIF(btrim($13), ''))`,
			q.company, shift, l.Kind, card, particular, vehicle, item, lp, rp, amount, l.ChallanNo, modeArg, l.Remarks); err != nil {
			return err
		}
	}
	return nil
}

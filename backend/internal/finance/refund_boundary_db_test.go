package finance_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/tax"
)

// DUET-FIX 03 and 07 correction: payment_refunds and gst_attribution (00088, 00089) lift only the
// branch limit, for an advance or company the caller may see. Checked under both kinds of owner:
// the test database's superuser, which bypasses row-level security, and erp_app, a role without
// superuser or BYPASSRLS standing in for production's schema owner, which the policies hold; the
// answers must be the same. Two companies: a refund of company B that names company A's advance
// (written straight into the database, as a damaged or hostile row would be) never counts for A.
func TestRefundAndGSTFunctionsCompanyBoundary(t *testing.T) {
	a, b := newVoucherWorld(t), newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	today := a.today.Format(tax.DateLayout)
	st, out := a.call("POST", "/finance/payments", map[string]any{"kind": "receipt", "branchId": a.branch, "partyId": a.customer, "accountId": a.bank,
		"date": today, "amount": "1000", "mode": "transfer", "instrumentNo": "UTRCO1", "narration": "Synthetic advance"})
	if st != 201 {
		t.Fatalf("advance: %d %v", st, out)
	}
	adv := uuid.MustParse(out["id"].(string))
	if st, out := a.call("POST", "/finance/payments/"+adv.String()+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve advance: %d %v", st, out)
	}
	// ₹400 refunded at company A's other branch.
	st, out = a.call("POST", "/finance/journals", map[string]any{"voucherType": "RF", "branchId": a.other, "date": today, "narration": "Synthetic refund",
		"refundOf": adv, "lines": []map[string]any{{"accountId": a.receivables, "partyId": a.customer, "debit": "400"}, {"accountId": a.otherBank, "credit": "400"}}})
	if st != 201 {
		t.Fatalf("refund: %d %v", st, out)
	}
	if st, out := a.call("POST", "/finance/journals/"+out["id"].(string)+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve refund: %d %v", st, out)
	}
	// A posted refund of company B naming A's advance, written straight into the database.
	var userB uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT user_id FROM role_assignments WHERE company_id = $1 LIMIT 1`, b.company).Scan(&userB); err != nil {
		t.Fatal(err)
	}
	foreign := uuid.New()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`SET LOCAL session_replication_role = replica`, nil},
		{`INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, created_by, status, voucher_type, refund_payment_id, total)
			VALUES ($1, $2, $3, 'manual', $4, $5, 'posted', 'RF', $6, 999)`, []any{foreign, b.company, b.branch, a.today, userB, adv}},
		{`INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, party_type, party_id, debit, credit)
			VALUES ($1, 1, $2, $3, $4, 'customer', $5, 999, 0)`, []any{foreign, b.company, b.branch, b.receivables, b.customer}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	type session struct {
		name      string
		companies []uuid.UUID
		branches  []uuid.UUID
	}
	refunds := func(tx pgx.Tx, s session) (string, int, error) {
		if err := scope(ctx, tx, s.companies, s.branches); err != nil {
			return "", 0, err
		}
		var refunded string
		var n int
		err := tx.QueryRow(ctx, `SELECT refunded::numeric(14,2)::text, refunds FROM payment_refunds($1)`, adv).Scan(&refunded, &n)
		return refunded, n, err
	}
	attribution := func(tx pgx.Tx, s session, company uuid.UUID) error {
		if err := scope(ctx, tx, s.companies, s.branches); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT * FROM gst_attribution($1, $2, $3)`, company, a.today.AddDate(0, 0, -31), a.today)
		if err != nil {
			return err
		}
		rows.Close()
		return rows.Err()
	}
	refused := func(err error) bool {
		var pe *pgconn.PgError
		return errors.As(err, &pe) && pe.Code == "42501"
	}
	for _, owner := range []string{"superuser", "erp_app"} {
		t.Run("owner "+owner, func(t *testing.T) {
			run := func(f func(pgx.Tx) error) {
				t.Helper()
				tx, err := pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx) //nolint:errcheck
				if owner == "erp_app" {
					for _, q := range []string{`ALTER FUNCTION payment_refunds(uuid) OWNER TO erp_app`, `ALTER FUNCTION gst_attribution(uuid, date, date) OWNER TO erp_app`} {
						if _, err := tx.Exec(ctx, q); err != nil {
							t.Fatal(err)
						}
					}
				}
				if _, err := tx.Exec(ctx, `SET LOCAL ROLE erp_app`); err != nil {
					t.Fatal(err)
				}
				if err := f(tx); err != nil {
					t.Fatal(err)
				}
			}
			// Company A, limited to the advance's branch: the other branch's ₹400 counts, B's row does not.
			run(func(tx pgx.Tx) error {
				got, n, err := refunds(tx, session{"A branch", []uuid.UUID{a.company}, []uuid.UUID{a.branch}})
				if err != nil {
					return err
				}
				if got != "400.00" || n != 1 {
					t.Errorf("A at the advance's branch: refunded %s in %d, want 400.00 in 1", got, n)
				}
				return nil
			})
			// Company A without a branch limit: the same.
			run(func(tx pgx.Tx) error {
				got, n, err := refunds(tx, session{"A", []uuid.UUID{a.company}, nil})
				if err != nil {
					return err
				}
				if got != "400.00" || n != 1 {
					t.Errorf("A: refunded %s in %d, want 400.00 in 1", got, n)
				}
				return nil
			})
			// Refused: company B's session, a session with both companies but only B's branch, and A
			// limited to the other branch (the advance is not theirs to see).
			for _, s := range []session{
				{"B", []uuid.UUID{b.company}, nil},
				{"A and B at B's branch", []uuid.UUID{a.company, b.company}, []uuid.UUID{b.branch}},
				{"A at the other branch", []uuid.UUID{a.company}, []uuid.UUID{a.other}},
				{"no company", nil, nil},
			} {
				run(func(tx pgx.Tx) error {
					if got, n, err := refunds(tx, s); !refused(err) {
						t.Errorf("%s: payment_refunds answered %s in %d (err %v), want refused", s.name, got, n, err)
					}
					return nil
				})
			}
			// gst_attribution answers only for a company of the session.
			run(func(tx pgx.Tx) error {
				if err := attribution(tx, session{"A", []uuid.UUID{a.company}, []uuid.UUID{a.branch}}, a.company); err != nil {
					t.Errorf("gst_attribution for A in A's session: %v", err)
				}
				return nil
			})
			run(func(tx pgx.Tx) error {
				if err := attribution(tx, session{"B", []uuid.UUID{b.company}, nil}, a.company); !refused(err) {
					t.Errorf("gst_attribution for A in B's session: %v, want refused", err)
				}
				return nil
			})
		})
	}
}

// scope sets a session's companies and branches as db.InCompanyTx does.
func scope(ctx context.Context, tx pgx.Tx, companies, branches []uuid.UUID) error {
	list := func(ids []uuid.UUID) string {
		if len(ids) == 0 {
			return ""
		}
		s := "{"
		for i, id := range ids {
			if i > 0 {
				s += ","
			}
			s += id.String()
		}
		return s + "}"
	}
	_, err := tx.Exec(ctx, `SELECT set_config('app.company_ids', $1, true), set_config('app.branch_ids', $2, true)`, list(companies), list(branches))
	return err
}

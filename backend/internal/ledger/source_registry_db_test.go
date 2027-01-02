package ledger_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/testdb"
)

func TestJournalSourceRegistry(t *testing.T) {
	url := testdb.URL(t, "TEST_DATABASE_URL")
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	for _, code := range []string{"sales.invoice", "pump.shift", "mpump.shift", "handling.claim"} {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_sources WHERE code = $1`, code).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("source %s count %d", code, n)
		}
	}
	var check int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conname = 'journal_entries_source_check'`).Scan(&check); err != nil {
		t.Fatal(err)
	}
	if check != 0 {
		t.Fatal("journal source CHECK is still present")
	}
	_, err = pool.Exec(ctx, `INSERT INTO journal_sources (code, label) VALUES ('pump.shift', 'again')`)
	if err == nil {
		t.Fatal("duplicate source was accepted")
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO journal_entries (id, company_id, source, entry_date, narration, total, status)
		VALUES ($1, $2, 'not.a.source', CURRENT_DATE, 'x', 0, 'draft')`, uuid.New(), uuid.New())
	if err == nil {
		t.Fatal("unknown journal source was accepted")
	}
}

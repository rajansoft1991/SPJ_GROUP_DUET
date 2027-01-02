package ledger

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Posting for plug-in business modules. A module builds a balanced Journal from its own records
// and hands it here. The ledger checks the period, the balance, the accounts and the source
// registry exactly as for its own sources. A source posts once: a second call for the same
// source and id adds nothing.

// JournalLine is one line of a plug-in journal: a ledger key or an account the module names.
type JournalLine struct {
	Key       string
	Account   uuid.UUID
	Branch    uuid.UUID
	Debit     int64
	Credit    int64
	Narration string
	PartyType string
	PartyID   *uuid.UUID
}

// Journal is a plug-in module's balanced entry.
type Journal struct {
	Company   uuid.UUID
	Branch    uuid.UUID
	Source    string
	SourceID  uuid.UUID
	Number    string
	Date      time.Time
	Narration string
	Lines     []JournalLine
}

func checkJournalParty(ctx context.Context, tx pgx.Tx, company uuid.UUID, partyType string, partyID *uuid.UUID) error {
	if partyType == "" && partyID == nil {
		return nil
	}
	if partyID == nil || (partyType != "customer" && partyType != "supplier") {
		return fmt.Errorf("ledger: a journal party is a customer or a supplier of this company")
	}
	table := "customers"
	if partyType == "supplier" {
		table = "suppliers"
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id = $1 AND company_id = $2)`, *partyID, company).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("ledger: that %s is not in this company", partyType)
	}
	return nil
}

// Posted says whether a source and id already carry a live journal.
func Posted(ctx context.Context, tx pgx.Tx, source string, id uuid.UUID) (bool, error) {
	var posted bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL)`, source, id).Scan(&posted)
	return posted, err
}

// PostJournal posts a plug-in module's journal once.
func PostJournal(ctx context.Context, tx pgx.Tx, j Journal, userID uuid.UUID) error {
	if err := knownSource(ctx, tx, j.Source); err != nil {
		return err
	}
	if posted, err := Posted(ctx, tx, j.Source, j.SourceID); err != nil || posted {
		return err
	}
	e := entry{company: j.Company, branch: j.Branch, source: j.Source, sourceID: j.SourceID, number: j.Number, date: j.Date, narration: j.Narration}
	for _, l := range j.Lines {
		if err := checkJournalParty(ctx, tx, j.Company, l.PartyType, l.PartyID); err != nil {
			return err
		}
		e.lines = append(e.lines, line{key: l.Key, account: l.Account, branch: l.Branch, debit: l.Debit, credit: l.Credit, narration: l.Narration,
			partyType: l.PartyType, partyID: l.PartyID})
	}
	return post(ctx, tx, e, userID)
}

var (
	sourceMu     sync.RWMutex
	pluginSource = map[string]string{}
)

// RegisterSource names a plug-in module's journal source, for lists and filters. The database
// registry is journal_sources; a source missing there is refused when the journal is posted.
func RegisterSource(code, label string) {
	sourceMu.Lock()
	defer sourceMu.Unlock()
	pluginSource[code] = label
}

// SourceLabel is the label a plug-in module registered for its source.
func SourceLabel(code string) (string, bool) {
	sourceMu.RLock()
	defer sourceMu.RUnlock()
	l, ok := pluginSource[code]
	return l, ok
}

// PluginSources lists the plug-in sources compiled into this build, in order.
func PluginSources() []string {
	sourceMu.RLock()
	defer sourceMu.RUnlock()
	out := make([]string, 0, len(pluginSource))
	for k := range pluginSource {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// RecordPluginSources writes every plug-in source this build registered into journal_sources.
// A source already there keeps its label. Release calls this after Common's migrations.
func RecordPluginSources(ctx context.Context, databaseURL string) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	var ready bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('public.journal_sources') IS NOT NULL`).Scan(&ready); err != nil || !ready {
		return err
	}
	for _, code := range PluginSources() {
		label, ok := SourceLabel(code)
		if !ok || label == "" {
			continue
		}
		if _, err := conn.Exec(ctx, `
			INSERT INTO journal_sources (code, label) VALUES ($1, $2)
			ON CONFLICT (code) DO NOTHING`, code, label); err != nil {
			return err
		}
	}
	return nil
}

// RecordSource writes a registered source into the durable registry. Repeating it keeps the
// first label. An empty code is refused.
func RecordSource(ctx context.Context, tx pgx.Tx, code, label, module string) error {
	if code == "" || label == "" {
		return fmt.Errorf("ledger: a journal source needs a code and a label")
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO journal_sources (code, label, module) VALUES ($1, $2, NULLIF($3, ''))
		ON CONFLICT (code) DO NOTHING`, code, label, module)
	return err
}

func knownSource(ctx context.Context, tx pgx.Tx, source string) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_sources WHERE code = $1)`, source).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("ledger: journal source %q is not registered", source)
	}
	return nil
}

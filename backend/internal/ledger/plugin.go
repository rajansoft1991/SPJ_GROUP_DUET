package ledger

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---------- Posting for plug-in business modules (Duet D3 adapter, demo branch) ----------
//
// A plug-in business module (Fuel station, and any later one) posts its own journals through the
// shared ledger without the ledger knowing the module: it builds a balanced Journal from its own
// records and hands it here. The ledger checks the period, the balance and the accounts exactly as
// for its own sources, and a source posts once: a second call for the same source and id adds
// nothing. A module registers its sources with a label so journal lists and filters can name them;
// the database's list of allowed sources is widened by the module's own migration when it is
// installed (proposed contract for Cursor: a source registry table in place of that list).

// JournalLine is one line of a plug-in journal: either a ledger key (a system account such as
// Salary advances) or an account the module's record names.
type JournalLine struct {
	Key       string
	Account   uuid.UUID
	Branch    uuid.UUID
	Debit     int64 // paise
	Credit    int64 // paise
	Narration string
	// A line on a party's account (a receivable from a customer): its kind (customer or supplier)
	// and id. None for any other line.
	PartyType string
	PartyID   *uuid.UUID
}

// Journal is a plug-in module's balanced entry.
type Journal struct {
	Company   uuid.UUID
	Branch    uuid.UUID
	Source    string // registered with RegisterSource
	SourceID  uuid.UUID
	Number    string
	Date      time.Time
	Narration string
	Lines     []JournalLine
}

// Posted says whether a source and id already carry a live journal.
func Posted(ctx context.Context, tx pgx.Tx, source string, id uuid.UUID) (bool, error) {
	var posted bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL)`, source, id).Scan(&posted)
	return posted, err
}

// PostJournal posts a plug-in module's journal once.
func PostJournal(ctx context.Context, tx pgx.Tx, j Journal, userID uuid.UUID) error {
	if posted, err := Posted(ctx, tx, j.Source, j.SourceID); err != nil || posted {
		return err
	}
	e := entry{company: j.Company, branch: j.Branch, source: j.Source, sourceID: j.SourceID, number: j.Number, date: j.Date, narration: j.Narration}
	for _, l := range j.Lines {
		e.lines = append(e.lines, line{key: l.Key, account: l.Account, branch: l.Branch, debit: l.Debit, credit: l.Credit, narration: l.Narration,
			partyType: l.PartyType, partyID: l.PartyID})
	}
	return post(ctx, tx, e, userID)
}

var (
	sourceMu     sync.RWMutex
	pluginSource = map[string]string{}
)

// RegisterSource names a plug-in module's journal source, for lists and filters.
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

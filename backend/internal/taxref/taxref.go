// Package taxref resolves a group's effective-dated GST and TDS references (T40, MASTER-03) on a
// document's date. No rule is seeded: without rules the built-in GST slabs and TDS sections apply
// as before. Resolution only reads; saved documents keep the rates they were saved with.
package taxref

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/tax"
)

// Kinds of dated reference.
const (
	GSTRate    = "gst_rate"    // a window in which a GST slab may be used
	GSTHSN     = "gst_hsn"     // the default GST rate of an HSN or SAC code
	TDSSection = "tds_section" // the suggested rate and threshold of a TDS section
)

// TDSCodes are the TDS sections the payment screen offers, in its spelling.
var TDSCodes = []string{"194C", "194J_tech", "194J_prof", "194H", "194I_plant", "194I_land", "194Q"}

// TDSCode returns the payment screen's spelling of a TDS section code.
func TDSCode(s string) (string, bool) {
	for _, c := range TDSCodes {
		if strings.EqualFold(c, strings.TrimSpace(s)) {
			return c, true
		}
	}
	return "", false
}

// Rule is one active dated reference.
type Rule struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Code      string    `json:"code"`
	Rate      string    `json:"rate"`
	Threshold string    `json:"threshold,omitempty"`
	From      string    `json:"effectiveFrom"`
	To        *string   `json:"effectiveTo"`
	Source    string    `json:"source"`
	// Inactive: the catalogue entry the rule belongs to is disabled or deleted.
	Inactive bool `json:"inactive,omitempty"`

	bps  int64
	from time.Time
	to   *time.Time
}

// Bps is the rule's rate in hundredths of a percent.
func (r Rule) Bps() int64 { return r.bps }

func (r Rule) on(d time.Time) bool {
	return !d.Before(r.from) && (r.to == nil || !d.After(*r.to))
}

// Book is every active dated reference of one group.
type Book struct{ Rules []Rule }

// Load reads the active dated references of a company's group.
func Load(ctx context.Context, tx pgx.Tx, company uuid.UUID) (Book, error) {
	return load(ctx, tx, `(SELECT c.group_id FROM companies c WHERE c.id = $1)`, company)
}

// LoadGroup reads the active dated references of a group.
func LoadGroup(ctx context.Context, tx pgx.Tx, group uuid.UUID) (Book, error) {
	return load(ctx, tx, `$1`, group)
}

func load(ctx context.Context, tx pgx.Tx, group string, id uuid.UUID) (Book, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.id, t.kind, t.code, t.rate::text, COALESCE(t.threshold, ''), t.effective_from, t.effective_to, t.source,
		       COALESCE(NOT e.is_active OR e.deleted_at IS NOT NULL, false)
		  FROM tax_reference_rules t
		  LEFT JOIN reference_entries e ON e.group_id = t.group_id AND e.id = t.entry_id
		 WHERE t.group_id = `+group+` AND t.status = 'active'
		 ORDER BY t.kind, t.code, t.effective_from`, id)
	if err != nil {
		return Book{}, err
	}
	rules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rule, error) {
		var r Rule
		if err := row.Scan(&r.ID, &r.Kind, &r.Code, &r.Rate, &r.Threshold, &r.from, &r.to, &r.Source, &r.Inactive); err != nil {
			return r, err
		}
		var err error
		r.bps, err = tax.ParseFixed(r.Rate, tax.ScalePct)
		r.From = r.from.Format(time.DateOnly)
		if r.to != nil {
			s := r.to.Format(time.DateOnly)
			r.To = &s
		}
		return r, err
	})
	if rules == nil {
		rules = []Rule{}
	}
	return Book{Rules: rules}, err
}

// Ambiguous is a selection that cannot be made cleanly.
type Ambiguous struct{ Message string }

func (a *Ambiguous) Error() string { return a.Message }

// Find returns the one rule of a kind and code in effect on a date, or nil when none is.
func (b Book) Find(kind, code string, d time.Time) (*Rule, error) {
	var hit *Rule
	for i := range b.Rules {
		r := &b.Rules[i]
		if r.Kind != kind || r.Code != code || !r.on(d) {
			continue
		}
		if hit != nil {
			return nil, &Ambiguous{fmt.Sprintf("More than one dated tax reference applies to %s on %s. Correct the references first.", code, d.Format(time.DateOnly))}
		}
		hit = r
	}
	if hit != nil && hit.Inactive {
		return nil, &Ambiguous{fmt.Sprintf("The dated tax reference for %s belongs to an inactive entry. Reactivate the entry or withdraw the reference.", code)}
	}
	return hit, nil
}

// SlabProblem says why a GST slab may not be used on a date, or "" when it may. A slab without
// windows, and a slab before its first window, keeps its built-in availability; from its first
// window on it may be used only inside a window.
func (b Book) SlabProblem(bps int64, d time.Time) string {
	if !tax.UsesGST(d) {
		return ""
	}
	code := tax.FormatFixed(bps, tax.ScalePct)
	var first *time.Time
	for i := range b.Rules {
		r := &b.Rules[i]
		if r.Kind == GSTRate && r.Code == code && (first == nil || r.from.Before(*first)) {
			first = &r.from
		}
	}
	if first == nil || d.Before(*first) {
		return ""
	}
	r, err := b.Find(GSTRate, code, d)
	if err != nil {
		return err.Error()
	}
	if r == nil {
		return fmt.Sprintf("GST %s%% is not in effect on %s under the group's dated tax references.", strings.TrimSuffix(strings.TrimRight(code, "0"), "."), d.Format(time.DateOnly))
	}
	return ""
}

// HSN returns the default GST rate reference of an HSN or SAC code on a date.
func (b Book) HSN(code string, d time.Time) (*Rule, error) {
	code = strings.TrimSpace(code)
	if code == "" || !tax.UsesGST(d) {
		return nil, nil
	}
	r, err := b.Find(GSTHSN, code, d)
	if err != nil || r == nil {
		return nil, err
	}
	if p := b.SlabProblem(r.bps, d); p != "" {
		return nil, &Ambiguous{fmt.Sprintf("The dated tax reference for HSN/SAC %s cannot be used: %s", code, p)}
	}
	return r, nil
}

// TDS returns the suggested TDS reference of a section on a date.
func (b Book) TDS(code string, d time.Time) (*Rule, error) {
	c, ok := TDSCode(code)
	if !ok {
		return nil, nil
	}
	return b.Find(TDSSection, c, d)
}

// Line is a document line's GST choice.
type Line struct {
	HSN string
	Bps int64
}

// LineProblems checks document lines on the document's tax date and returns field errors keyed
// lines.N.gstRate. exempt: the document carries no GST at all (an unregistered supplier).
func (b Book) LineProblems(d time.Time, lines []Line, exempt bool) map[string]string {
	if len(b.Rules) == 0 || exempt {
		return nil
	}
	out := map[string]string{}
	for i, l := range lines {
		key := fmt.Sprintf("lines.%d.gstRate", i)
		if p := b.SlabProblem(l.Bps, d); p != "" {
			out[key] = p
		} else if _, err := b.HSN(l.HSN, d); err != nil {
			out[key] = err.Error()
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// CheckLines loads the group's references and checks a document's lines.
func CheckLines(ctx context.Context, tx pgx.Tx, company uuid.UUID, d time.Time, lines []Line, exempt bool) (map[string]string, error) {
	b, err := Load(ctx, tx, company)
	if err != nil {
		return nil, err
	}
	return b.LineProblems(d, lines, exempt), nil
}

// SavedProblem checks lines read from a saved draft (hsn_code, gst_rate::text) and returns the
// first problem, for approval.
func SavedProblem(ctx context.Context, tx pgx.Tx, company uuid.UUID, d time.Time, exempt bool, query string, args ...any) (string, error) {
	b, err := Load(ctx, tx, company)
	if err != nil || len(b.Rules) == 0 {
		return "", err
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return "", err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Line, error) {
		var l Line
		var rate string
		if err := row.Scan(&l.HSN, &rate); err != nil {
			return l, err
		}
		l.Bps, err = tax.ParseFixed(rate, tax.ScalePct)
		return l, err
	})
	if err != nil {
		return "", err
	}
	bad := b.LineProblems(d, lines, exempt)
	for i := range lines {
		if p := bad[fmt.Sprintf("lines.%d.gstRate", i)]; p != "" {
			return fmt.Sprintf("Line %d: %s", i+1, p), nil
		}
	}
	return "", nil
}

// Of returns the rules of the given kinds, for a document form's options.
func (b Book) Of(kinds ...string) []Rule {
	out := []Rule{}
	for _, r := range b.Rules {
		for _, k := range kinds {
			if r.Kind == k {
				out = append(out, r)
			}
		}
	}
	return out
}

// GSTOptions are the dated GST references a document form resolves on its date.
func GSTOptions(ctx context.Context, pool *pgxpool.Pool, user, company uuid.UUID) ([]Rule, error) {
	var out []Rule
	err := db.InCompanyTx(ctx, pool, user, []uuid.UUID{company}, nil, func(tx pgx.Tx) error {
		b, err := Load(ctx, tx, company)
		out = b.Of(GSTRate, GSTHSN)
		return err
	})
	return out, err
}

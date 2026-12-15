package opscope

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"spjerp/internal/authz"
)

// fakeDB answers the two queries check makes: the branch's active flag and its mapped types.
type fakeDB struct {
	branches map[uuid.UUID]bool        // branch -> active (missing: not in the company)
	mapping  map[uuid.UUID][]uuid.UUID // branch -> mapped types
}

type row struct {
	v   any
	err error
}

func (r row) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*dest[0].(*bool) = r.v.(bool)
	return nil
}

func (f fakeDB) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	active, ok := f.branches[args[0].(uuid.UUID)]
	if !ok {
		return row{err: pgx.ErrNoRows}
	}
	return row{v: active}
}

func (f fakeDB) Query(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
	return &rows{ids: f.mapping[args[0].(uuid.UUID)], i: -1}, nil
}

type rows struct {
	ids []uuid.UUID
	i   int
}

func (r *rows) Close()                                       {}
func (r *rows) Err() error                                   { return nil }
func (r *rows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *rows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *rows) Next() bool                                   { r.i++; return r.i < len(r.ids) }
func (r *rows) Scan(dest ...any) error                       { *dest[0].(*uuid.UUID) = r.ids[r.i]; return nil }
func (r *rows) Values() ([]any, error)                       { return []any{r.ids[r.i]}, nil }
func (r *rows) RawValues() [][]byte                          { return nil }
func (r *rows) Conn() *pgx.Conn                              { return nil }
func (r *rows) TypeMap() *pgtype.Map                         { return nil }

const res = "sales.invoice"

var (
	fert, cement, other     = uuid.New(), uuid.New(), uuid.New()
	palamu, palamuC, closed = uuid.New(), uuid.New(), uuid.New()
	unmapped, elsewhere     = uuid.New(), uuid.New()
)

func db() fakeDB {
	return fakeDB{
		branches: map[uuid.UUID]bool{palamu: true, palamuC: true, closed: false, unmapped: true},
		mapping: map[uuid.UUID][]uuid.UUID{
			palamu:  {fert},
			palamuC: {cement},
			closed:  {fert},
		},
	}
}

// operator holds sales rights at the Palamu (fertilizer) branch only.
func operator() *authz.PermissionSet {
	return &authz.PermissionSet{
		ScopedGrants:       map[string]authz.Action{},
		ScopedBranchGrants: map[uuid.UUID]map[string]authz.Action{palamu: {res: authz.View | authz.Create | authz.Approve}},
	}
}

func code(err error) string {
	var oe *Error
	if errors.As(err, &oe) {
		return oe.Code
	}
	if err != nil {
		return "other:" + err.Error()
	}
	return ""
}

func TestCheck(t *testing.T) {
	SetEnforce(true)
	defer SetEnforce(false)
	ctx := context.Background()
	typeOnly := &authz.PermissionSet{ // rights that came only from a type grant
		Grants:             map[string]authz.Action{res: authz.View | authz.Create},
		ScopedGrants:       map[string]authz.Action{},
		ScopedBranchGrants: map[uuid.UUID]map[string]authz.Action{},
	}
	company := &authz.PermissionSet{ScopedGrants: map[string]authz.Action{res: authz.View | authz.Create | authz.Approve}}
	cases := []struct {
		name   string
		ps     *authz.PermissionSet
		action authz.Action
		branch uuid.UUID
		typ    uuid.UUID
		want   string
	}{
		{"mapped type at own branch", operator(), authz.Create, palamu, fert, ""},
		{"approve at own branch", operator(), authz.Approve, palamu, fert, ""},
		{"cement type at the fertilizer branch", operator(), authz.Create, palamu, cement, "type_not_at_branch"},
		{"fertilizer operator at the cement branch", operator(), authz.Create, palamuC, cement, "access_review"},
		{"type grant alone does not give scope", typeOnly, authz.Create, palamu, fert, "access_review"},
		{"company grant covers every branch", company, authz.Approve, palamuC, cement, ""},
		{"branch with no mapping", company, authz.Create, unmapped, fert, "branch_not_ready"},
		{"closed branch", company, authz.Create, closed, fert, "validation"},
		{"branch of another company", company, authz.Create, elsewhere, fert, "validation"},
		{"type of another company", company, authz.Create, palamu, other, "type_not_at_branch"},
	}
	for _, c := range cases {
		got := code(Check(ctx, db(), c.ps, res, c.action, c.branch, "Branch", c.typ))
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCheckOffByDefault(t *testing.T) {
	SetEnforce(false)
	if err := Check(context.Background(), db(), operator(), res, authz.Create, palamu, "Palamu", cement); err != nil {
		t.Fatalf("not enforced: want no refusal, got %v", err)
	}
}

func TestAllowed(t *testing.T) {
	ps := operator()
	if !Allowed(ps, res, authz.Create, palamu, []uuid.UUID{fert}, fert) {
		t.Error("mapped type at own branch should be allowed")
	}
	if Allowed(ps, res, authz.Create, palamu, []uuid.UUID{fert}, cement) {
		t.Error("unmapped type should not be allowed")
	}
	if Allowed(ps, res, authz.Create, palamuC, []uuid.UUID{cement}, cement) {
		t.Error("another branch should not be allowed")
	}
	if Allowed(ps, res, authz.Create, palamu, nil, fert) {
		t.Error("empty mapping means none (G3)")
	}
}

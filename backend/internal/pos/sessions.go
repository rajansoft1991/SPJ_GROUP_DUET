package pos

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/tax"
)

// session is a cash session as lists and the detail show it. Sales totals count posted sales only.
type session struct {
	ID           uuid.UUID `json:"id"`
	Number       string    `json:"number"`
	BranchID     uuid.UUID `json:"branchId"`
	Branch       string    `json:"branch"`
	Date         string    `json:"date"`
	OpeningCash  string    `json:"openingCash"`
	Status       string    `json:"status"`
	CountedCash  *string   `json:"countedCash"`
	ExpectedCash string    `json:"expectedCash"`
	Difference   *string   `json:"difference"`
	CloseNotes   string    `json:"closeNotes"`
	Version      int       `json:"version"`
	OpenedByID   uuid.UUID `json:"openedById"`
	OpenedBy     string    `json:"openedBy"`
	OpenedAt     time.Time `json:"openedAt"`
	ClosedBy     *string   `json:"closedBy"`
	ClosedAt     *string   `json:"closedAt"`
	Sales        int       `json:"sales"`
	Cancelled    int       `json:"cancelled"`
	Cash         string    `json:"cash"`
	UPI          string    `json:"upi"`
	Card         string    `json:"card"`
	Total        string    `json:"total"`
	Returns      int       `json:"returns"`    // counter returns paid back from the session
	RefundCash   string    `json:"refundCash"` // the cash of them, out of the drawer
	Refunds      string    `json:"refunds"`
	EntryID      *string   `json:"entryId"`
}

// Expected cash of an open session is worked out live; a closed one keeps what it was at closing.
const sessionCols = `
	s.id, s.session_no, s.branch_id, b.name, s.session_date::text, s.opening_cash::text, s.status,
	s.counted_cash::text,
	COALESCE(s.expected_cash, s.opening_cash + COALESCE(t.cash, 0) - COALESCE(rt.cash, 0))::text, s.difference::text, s.close_notes, s.version,
	s.opened_by, uo.full_name, s.opened_at, uc.full_name, to_char(s.closed_at, 'YYYY-MM-DD"T"HH24:MI:SSOF'),
	COALESCE(t.sales, 0)::int, COALESCE(t.cancelled, 0)::int,
	COALESCE(t.cash, 0)::text, COALESCE(t.upi, 0)::text, COALESCE(t.card, 0)::text, COALESCE(t.total, 0)::text,
	COALESCE(rt.returns, 0)::int, COALESCE(rt.cash, 0)::text, COALESCE(rt.total, 0)::text,
	(SELECT e.id::text FROM journal_entries e WHERE e.source = 'pos.session' AND e.source_id = s.id AND e.reversal_of IS NULL LIMIT 1)`

const sessionFrom = `
	  FROM pos_sessions s
	  JOIN branches b ON b.id = s.branch_id
	  JOIN users uo ON uo.id = s.opened_by
	  LEFT JOIN users uc ON uc.id = s.closed_by
	  LEFT JOIN LATERAL (
	    SELECT count(*) FILTER (WHERE status = 'posted') AS sales, count(*) FILTER (WHERE status = 'cancelled') AS cancelled,
	           sum(cash) FILTER (WHERE status = 'posted') AS cash, sum(upi) FILTER (WHERE status = 'posted') AS upi,
	           sum(card) FILTER (WHERE status = 'posted') AS card, sum(total) FILTER (WHERE status = 'posted') AS total
	      FROM pos_sales WHERE session_id = s.id) t ON true
	  LEFT JOIN LATERAL (
	    SELECT count(*) AS returns, sum(cash) AS cash, sum(total) AS total
	      FROM pos_returns WHERE session_id = s.id AND status = 'posted') rt ON true`

func scanSession(row pgx.CollectableRow) (session, error) {
	var s session
	err := row.Scan(&s.ID, &s.Number, &s.BranchID, &s.Branch, &s.Date, &s.OpeningCash, &s.Status, &s.CountedCash, &s.ExpectedCash,
		&s.Difference, &s.CloseNotes, &s.Version, &s.OpenedByID, &s.OpenedBy, &s.OpenedAt, &s.ClosedBy, &s.ClosedAt,
		&s.Sales, &s.Cancelled, &s.Cash, &s.UPI, &s.Card, &s.Total, &s.Returns, &s.RefundCash, &s.Refunds, &s.EntryID)
	return s, err
}

func (q *req) sessionCan(s session) map[string]bool {
	mine := s.OpenedByID == q.p.UserID
	open := s.Status == "open"
	return map[string]bool{
		"close": open && ((mine && q.allowedAt(resSession, authz.Edit, s.BranchID)) || q.allowedAt(resSession, authz.Approve, s.BranchID)),
		"bill":  open && mine && q.allowedAt(resSale, authz.Create, s.BranchID),
	}
}

func (h *Handler) listSessions(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	status := v.Get("status")
	if status != "open" && status != "closed" {
		status = ""
	}
	from, to := strings.TrimSpace(v.Get("from")), strings.TrimSpace(v.Get("to"))
	if _, err := time.Parse(tax.DateLayout, from); err != nil {
		from = ""
	}
	if _, err := time.Parse(tax.DateLayout, to); err != nil {
		to = ""
	}
	page, _ := strconv.Atoi(v.Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 25)
	var list []session
	var total int
	counts := map[string]int{}
	err := h.tx(q, resSession, authz.View, func(tx pgx.Tx) error {
		where := ` WHERE ($1 = '' OR s.session_date >= $1::date) AND ($2 = '' OR s.session_date <= $2::date) AND ($3::uuid IS NULL OR s.branch_id = $3)`
		args := []any{from, to, q.pickBranch(v.Get("branch"))}
		rows, err := tx.Query(q.ctx, `SELECT s.status, count(*)::int FROM pos_sessions s`+where+` GROUP BY s.status`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var st string
			var n int
			if err := rows.Scan(&st, &n); err != nil {
				rows.Close()
				return err
			}
			counts[st] = n
			if status == "" || status == st {
				total += n
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT `+sessionCols+sessionFrom+where+` AND ($4 = '' OR s.status = $4)
			ORDER BY (s.status = 'open') DESC, s.opened_at DESC LIMIT $5 OFFSET $6`, append(args, status, size, (page-1)*size)...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanSession)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	type row struct {
		session
		Can map[string]bool `json:"can"`
	}
	out := []row{}
	for _, s := range list {
		out = append(out, row{s, q.sessionCan(s)})
	}
	view, err := h.branches(q, resSession, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	open, err := h.branches(q, resSession, authz.Create)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"sessions": out, "total": total, "page": page, "pageSize": size, "counts": counts, "branches": view,
		"openBranches": open, "can": map[string]bool{"open": len(open) > 0},
	})
}

type openInput struct {
	BranchID    string  `json:"branchId"`
	OpeningCash tax.Dec `json:"openingCash"`
}

func (h *Handler) openSession(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in openInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	bad := map[string]string{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil {
		bad["branchId"] = "Choose the store."
	}
	cash := money(in.OpeningCash, "openingCash", bad)
	if len(bad) > 0 {
		fail(w, r, invalid(bad))
		return
	}
	id := uuid.Must(uuid.NewV7())
	var no string
	replay := false
	err = h.tx(q, resSession, authz.Create, func(tx pgx.Tx) error {
		if !q.allowedAt(resSession, authz.Create, branch) {
			return forbidden("You may not open cash sessions at this branch.")
		}
		var ok bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id = $1 AND is_active)`, branch).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return invalid(map[string]string{"branchId": "Choose the store."})
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, branch, "This store"); err != nil {
			return err
		}
		// One cashier at one store opens one session. The lock makes the check and the insert one step.
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, branch.String(), q.p.UserID.String()); err != nil {
			return err
		}
		var openID uuid.UUID
		var open, openCash string
		err := tx.QueryRow(q.ctx, `SELECT id, session_no, opening_cash::text FROM pos_sessions WHERE branch_id = $1 AND opened_by = $2 AND status = 'open'`, branch, q.p.UserID).Scan(&openID, &open, &openCash)
		if err == nil {
			if openCash != tax.Money(cash) {
				return conflict("opening_cash_differs", "This store already has your open cash session with a different opening cash. Close it, or open again with the same opening cash.")
			}
			// A lost reply retries the same open: return the session the first request made.
			id, no, replay = openID, open, true
			return nil
		} else if err != pgx.ErrNoRows {
			return err
		}
		today := tax.Today()
		if err := ledger.CheckOpen(q.ctx, tx, q.company, today); err != nil {
			return err
		}
		if no, err = nextNumber(q, tx, branch, resSession, "S", 4, today); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO pos_sessions (id, company_id, branch_id, session_no, session_date, opening_cash, opened_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, q.company, branch, no, today, tax.Money(cash), q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "pos.session_opened", "pos_session", id.String(), map[string]any{"number": no, "openingCash": tax.Money(cash)})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if replay {
		status = http.StatusOK
	}
	httpx.JSON(w, status, map[string]any{"id": id, "number": no})
}

func (h *Handler) loadSession(q *req, tx pgx.Tx, id uuid.UUID) (session, error) {
	rows, err := tx.Query(q.ctx, `SELECT `+sessionCols+sessionFrom+` WHERE s.id = $1`, id)
	if err != nil {
		return session{}, err
	}
	return pgx.CollectExactlyOneRow(rows, scanSession)
}

func (h *Handler) getSession(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "sessionID")
	if !ok {
		return
	}
	var s session
	var sales []saleRow
	err := h.tx(q, resSession, authz.Read, func(tx pgx.Tx) error {
		var err error
		if s, err = h.loadSession(q, tx, id); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT `+saleCols+saleFrom+` WHERE d.session_id = $1 ORDER BY d.created_at DESC`, id)
		if err != nil {
			return err
		}
		sales, err = pgx.CollectRows(rows, scanSale)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if sales == nil {
		sales = []saleRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"session": s, "sales": sales, "can": q.sessionCan(s)})
}

type closeInput struct {
	Version     int     `json:"version"`
	CountedCash tax.Dec `json:"countedCash"`
	Notes       string  `json:"notes"`
}

func (h *Handler) closeSession(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "sessionID")
	if !ok {
		return
	}
	var in closeInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	bad := map[string]string{}
	if strings.TrimSpace(string(in.CountedCash)) == "" {
		bad["countedCash"] = "Count the cash in the drawer and enter it."
	}
	counted := money(in.CountedCash, "countedCash", bad)
	notes := strings.TrimSpace(in.Notes)
	if httpx.CharCount(notes) > 500 {
		bad["notes"] = "Keep the notes under 500 characters."
	}
	if len(bad) > 0 {
		fail(w, r, invalid(bad))
		return
	}
	var no string
	var expected, diff int64
	err := h.tx(q, resSession, anyOf(q, resSession, authz.Edit, authz.Approve), func(tx pgx.Tx) error {
		var branch, openedBy uuid.UUID
		var status string
		var version int
		var opening int64
		err := tx.QueryRow(q.ctx, `SELECT branch_id, opened_by, status, version, session_no, (opening_cash * 100)::bigint
			FROM pos_sessions WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &openedBy, &status, &version, &no, &opening)
		if err != nil {
			return err
		}
		if status != "open" {
			return conflict("closed", "Session "+no+" is already closed.")
		}
		if in.Version != 0 && in.Version != version {
			return conflict("stale", "Someone else changed this session. Reload it and try again.")
		}
		mine := openedBy == q.p.UserID
		if !(mine && q.allowedAt(resSession, authz.Edit, branch)) && !q.allowedAt(resSession, authz.Approve, branch) {
			return forbidden("Only the cashier who opened this session, or a manager who can approve sessions at this store, may close it.")
		}
		// No sale or return can be added to the session while it closes.
		if expected, err = drawerCash(q, tx, id, opening); err != nil {
			return err
		}
		diff = counted - expected
		if diff != 0 {
			if err := ledger.CheckOpen(q.ctx, tx, q.company, tax.Today()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pos_sessions SET status = 'closed', counted_cash = $2, expected_cash = $3, difference = $4,
			close_notes = $5, closed_by = $6, closed_at = now(), version = version + 1 WHERE id = $1`,
			id, tax.Money(counted), tax.Money(expected), tax.Money(diff), notes, q.p.UserID); err != nil {
			return err
		}
		if err := ledger.POSSessionClose(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "pos.session_closed", "pos_session", id.String(), map[string]any{"number": no, "expected": tax.Money(expected),
			"counted": tax.Money(counted), "difference": tax.Money(diff)})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "number": no, "expectedCash": tax.Money(expected), "difference": tax.Money(diff)})
}

// anyOf picks the first of the actions the caller has somewhere, for the transaction's branch scope.
func anyOf(q *req, resource string, actions ...authz.Action) authz.Action {
	for _, a := range actions {
		if anywhere(q.scope, resource, a) {
			return a
		}
	}
	return actions[0]
}

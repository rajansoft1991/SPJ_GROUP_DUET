package handling

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// Gang wages: each unloading earns its gang the Labour Charges Master rate for its gang type and
// operation at the rake point on the work date, a tonne or a bag (Indirect costs more: the gang dumps
// on the platform and loads the trucks from it). Wages of a gang for a
// period post as one journal: Dr the branch's handling labour expense, Cr what the gangs are owed.
// Each unloading is paid once.

func periodArgs(r *http.Request) (time.Time, time.Time, fieldErrors) {
	f := fieldErrors{}
	from, err1 := time.Parse("2006-01-02", r.URL.Query().Get("from"))
	to, err2 := time.Parse("2006-01-02", r.URL.Query().Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) {
		f["from"] = "Give the period: from and to dates, to on or after from."
	}
	return from, to, f
}

type gangWage struct {
	GangID   uuid.UUID `json:"gangId"`
	Gang     string    `json:"gang"`
	Direct   string    `json:"direct"`   // MT
	Indirect string    `json:"indirect"` // MT
	Bags     int64     `json:"bags"`
	Wages    string    `json:"wages"`
	Entries  int       `json:"entries"`
	Unrated  int       `json:"unrated"` // unloadings with no Labour Charges rate (or no bags where paid by the bag)
}

const wagesSQL = `
SELECT g.id, g.code || ' ' || g.name,
       COALESCE((sum(u.quantity) FILTER (WHERE u.operation = 'direct') * 1000)::bigint, 0),
       COALESCE((sum(u.quantity) FILTER (WHERE u.operation = 'indirect') * 1000)::bigint, 0),
       COALESCE(sum(u.bags), 0)::bigint,
       COALESCE(sum(` + wageExpr + `) * 100, 0)::bigint, count(u.id)::int, (count(u.id) FILTER (WHERE ` + wageExpr + ` IS NULL))::int
  FROM handling_unloads u JOIN handling_gangs g ON g.id = u.gang_id JOIN handling_jobs j ON j.id = u.job_id
  ` + wageRateJoin + `
 WHERE j.branch_id = $1 AND j.status <> 'cancelled' AND u.labour_id IS NULL AND u.work_date BETWEEN $2 AND $3 AND ($4::uuid IS NULL OR g.id = $4)
 GROUP BY g.id, g.code, g.name ORDER BY g.code`

func scanWages(rows pgx.Rows) ([]gangWage, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (gangWage, error) {
		var x gangWage
		var d, in, wg int64
		if err := r.Scan(&x.GangID, &x.Gang, &d, &in, &x.Bags, &wg, &x.Entries, &x.Unrated); err != nil {
			return x, err
		}
		x.Direct, x.Indirect, x.Wages = q3(d), q3(in), tax.Money(wg)
		return x, nil
	})
}

// labourPreview lists each gang's unpaid wages for the period.
func (h *Handler) labourPreview(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	from, to, f := periodArgs(r)
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	out := []gangWage{}
	err = h.tx(q, ResLabour, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResLabour, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, wagesSQL, branch, from, to, nil)
		if err != nil {
			return err
		}
		out, err = scanWages(rows)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"gangs": out})
}

// postLabour posts a gang's unpaid wages for the period as one journal and marks each unloading paid.
func (h *Handler) postLabour(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, GangID, From, To string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResLabour, authz.Approve, branch) {
		f["branchId"] = "Choose a branch where you may post gang wages."
	}
	gang, err := uuid.Parse(in.GangID)
	if err != nil {
		f["gangId"] = "Choose the gang."
	}
	from, err1 := time.Parse("2006-01-02", in.From)
	to, err2 := time.Parse("2006-01-02", in.To)
	if err1 != nil || err2 != nil || to.Before(from) || to.After(istDate(time.Now())) {
		f["from"] = "Give the period: to on or after from, and not after today."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	type posted struct {
		ID      uuid.UUID `json:"id"`
		EntryNo string    `json:"entryNo"`
		Amount  string    `json:"amount"`
	}
	var out posted
	err = h.tx(q, ResLabour, authz.Approve, func(tx pgx.Tx) error {
		var labourAcc, payAcc uuid.UUID
		err := tx.QueryRow(q.ctx, `SELECT labour_account_id, payable_account_id FROM handling_branches WHERE branch_id = $1`, branch).Scan(&labourAcc, &payAcc)
		if errors.Is(err, pgx.ErrNoRows) {
			return problem(http.StatusConflict, "labour_accounts_missing", "Choose where gang wages are booked in Handling masters first.")
		}
		if err != nil {
			return err
		}
		var gb uuid.UUID
		var gcode, bcode string
		if err := tx.QueryRow(q.ctx, `SELECT g.branch_id, g.code, b.code FROM handling_gangs g JOIN branches b ON b.id = g.branch_id WHERE g.id = $1 FOR UPDATE OF g`, gang).Scan(&gb, &gcode, &bcode); err != nil || gb != branch {
			return fieldErrors{"gangId": "Choose a gang of the same branch."}
		}
		rows, err := tx.Query(q.ctx, wagesSQL, branch, from, to, gang)
		if err != nil {
			return err
		}
		list, err := scanWages(rows)
		if err != nil {
			return err
		}
		if len(list) > 0 && list[0].Unrated > 0 {
			return problem(http.StatusConflict, "labour_rate_missing", fmt.Sprintf("%d unloading entries of this gang have no Labour Charges rate (or no bags where it pays by the bag); fix them first.", list[0].Unrated))
		}
		if len(list) == 0 || list[0].Wages == "0.00" {
			return problem(http.StatusConflict, "no_wages", "The gang has no unpaid unloading in this period.")
		}
		amount, _ := tax.ParseFixed(list[0].Wages, tax.ScaleMoney)
		if err := ledger.CheckOpen(q.ctx, tx, q.company, to); err != nil {
			return postErr(err)
		}
		var seq int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) + 1 FROM handling_labour_bills WHERE gang_id = $1`, gang).Scan(&seq); err != nil {
			return err
		}
		id := uuid.New()
		number := fmt.Sprintf("%s/HLW/%s/%s-%d", bcode, to.Format("20060102"), gcode, seq)
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_labour_bills (id, company_id, branch_id, gang_id, period_from, period_to, amount, entry_no, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9)`, id, q.company, branch, gang, from, to, tax.Money(amount), number, q.p.UserID); err != nil {
			return err
		}
		tag, err := tx.Exec(q.ctx, `UPDATE handling_unloads u SET labour_id = $1 FROM handling_jobs j
			WHERE j.id = u.job_id AND j.branch_id = $2 AND j.status <> 'cancelled' AND u.gang_id = $3 AND u.labour_id IS NULL AND u.work_date BETWEEN $4 AND $5`,
			id, branch, gang, from, to)
		if err != nil {
			return err
		}
		if int(tag.RowsAffected()) != list[0].Entries {
			return problem(http.StatusConflict, "wages_changed", "The gang's unloading changed while the wages were posted; nothing was saved. Try again.")
		}
		j := ledger.Journal{Company: q.company, Branch: branch, Source: SourceLabour, SourceID: id, Number: number, Date: to,
			Narration: fmt.Sprintf("Handling gang %s wages %s to %s: Direct %s MT, Indirect %s MT", gcode, from.Format("02 Jan 2006"), to.Format("02 Jan 2006"), list[0].Direct, list[0].Indirect),
			Lines: []ledger.JournalLine{
				{Account: labourAcc, Branch: branch, Debit: amount, Narration: "Gang " + gcode + " wages"},
				{Account: payAcc, Branch: branch, Credit: amount, Narration: "Owed to gang " + gcode},
			}}
		if err := ledger.PostJournal(q.ctx, tx, j, q.p.UserID); err != nil {
			return postErr(err)
		}
		q.audit(tx, "wages_posted", "handling_labour_bill", id.String(), map[string]any{"gang": gcode, "amount": tax.Money(amount), "entry": number})
		out = posted{ID: id, EntryNo: number, Amount: tax.Money(amount)}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) labourBills(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type row struct {
		ID        uuid.UUID  `json:"id"`
		Gang      string     `json:"gang"`
		From      string     `json:"from"`
		To        string     `json:"to"`
		Amount    string     `json:"amount"`
		EntryNo   *string    `json:"entryNo"`
		JournalID *uuid.UUID `json:"journalId"`
	}
	out := []row{}
	err = h.tx(q, ResLabour, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResLabour, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT b.id, g.code || ' ' || g.name, b.period_from::text, b.period_to::text, b.amount::text, b.entry_no,
			(SELECT je.id FROM journal_entries je WHERE je.source = 'handling.labour' AND je.source_id = b.id AND je.reversal_of IS NULL LIMIT 1)
			FROM handling_labour_bills b JOIN handling_gangs g ON g.id = b.gang_id WHERE b.branch_id = $1 ORDER BY b.created_at DESC LIMIT 200`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.Gang, &x.From, &x.To, &x.Amount, &x.EntryNo, &x.JournalID)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bills": out})
}

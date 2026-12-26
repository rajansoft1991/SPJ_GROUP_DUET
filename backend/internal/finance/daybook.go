package finance

// Day Book (COMMON-05): every voucher posted to the books on a day or over a period, of every type,
// day by day with each day's debit and credit, in one place. Today this is only partly given by the
// journal list's type filter.
//
// - A cancelled voucher stays on the day it was posted and its reversal on the day it was cancelled,
//   because both are in the books; a switch hides the pair.
// - Documents that post nothing (quotations, sales orders, purchase orders) are kept out of the
//   accounting list. Rajan's decision 2 (22 Dec 2026): they show in their own section, behind a
//   switch, and only the kinds the person may view, at the branches they may view them.
// - The rights are those of the journal list (finance.journal); nothing new is opened.

import (
	"bytes"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

const (
	dayBookLimit   = 5000
	dayBookMaxDays = 366
)

// dayBookOrderLimit is how many documents that post nothing the Day Book lists for a period,
// across every kind (DUET-FIX 08). A variable so a test can reach it with a few documents.
var dayBookOrderLimit = 5000

type dayBookEntry struct {
	ID        uuid.UUID  `json:"id"`
	Number    string     `json:"number"`
	Source    string     `json:"source"`
	Type      string     `json:"type"`
	SourceID  *uuid.UUID `json:"sourceId"`
	Status    string     `json:"status"`   // posted or cancelled
	Reversal  bool       `json:"reversal"` // the entry that cancelled another
	Branch    ref        `json:"branch"`
	Party     string     `json:"party"`
	Narration string     `json:"narration"`
	Debit     string     `json:"debit"`
	Credit    string     `json:"credit"`
}

type dayBookDay struct {
	Date    string         `json:"date"`
	Debit   string         `json:"debit"`
	Credit  string         `json:"credit"`
	Entries []dayBookEntry `json:"entries"`
}

type dayBookOrder struct {
	ID     uuid.UUID `json:"id"`
	Date   string    `json:"date"`
	Number string    `json:"number"`
	Kind   string    `json:"kind"`
	Type   string    `json:"type"`
	Party  string    `json:"party"`
	Branch ref       `json:"branch"`
	Total  string    `json:"total"`
}

type dayBook struct {
	From          string         `json:"from"`
	To            string         `json:"to"`
	Days          []dayBookDay   `json:"days"`
	Entries       int            `json:"entries"`
	Debit         string         `json:"debit"`
	Credit        string         `json:"credit"`
	Limited       bool           `json:"limited"` // more than dayBookLimit entries: shorten the period
	Limit         int            `json:"limit"`
	HideCancelled bool           `json:"hideCancelled"`
	NonAccounting bool           `json:"nonAccounting"`
	Orders        []dayBookOrder `json:"orders,omitempty"`
	// OrdersLimited says the documents that post nothing passed OrdersLimit in the period: the
	// list shows the first ones only and the CSV is refused (DUET-FIX 08).
	OrdersLimited bool `json:"ordersLimited,omitempty"`
	OrdersLimit   int  `json:"ordersLimit,omitempty"`
	// OrderKinds are the kinds of non-accounting documents the person may view, shown in Orders.
	OrderKinds []string `json:"orderKinds,omitempty"`
}

type dayBookQuery struct {
	from, to      time.Time
	branch        *uuid.UUID
	hideCancelled bool
	nonAccounting bool
}

var orderKinds = []struct{ kind, resource, label string }{
	{"quotation", "sales.quotation", "Quotation"},
	{"sales_order", "sales.order", "Sales order"},
	{"purchase_order", "purchase.order", "Purchase order"},
}

func (h *Handler) readDayBook(q *req) (dayBookQuery, map[string]string) {
	v := q.r.URL.Query()
	bad := map[string]string{}
	today := tax.Today()
	d := dayBookQuery{from: today, to: today, hideCancelled: v.Get("hideCancelled") == "1", nonAccounting: v.Get("nonAccounting") == "1"}
	for k, p := range map[string]*time.Time{"from": &d.from, "to": &d.to} {
		if s := v.Get(k); s != "" {
			t, msg := tax.ParseReportDate(s, today)
			if msg != "" {
				bad[k] = msg
				continue
			}
			*p = t
		}
	}
	if v.Get("from") != "" && v.Get("to") == "" {
		d.to = d.from
	}
	if len(bad) == 0 {
		switch {
		case d.from.After(d.to):
			bad["from"] = "The start comes after the end."
		case d.to.Sub(d.from) > dayBookMaxDays*24*time.Hour:
			bad["to"] = "Choose at most a year at a time."
		}
	}
	branch, err := h.branchFilter(q)
	if err = noteBadBranch(bad, err); err != nil {
		bad["branch"] = "The branch filter could not be checked."
	}
	d.branch = branch
	return d, bad
}

func loadDayBook(q *req, tx pgx.Tx, d dayBookQuery) (dayBook, error) {
	out := dayBook{From: d.from.Format(tax.DateLayout), To: d.to.Format(tax.DateLayout), Days: []dayBookDay{}, Limit: dayBookLimit,
		HideCancelled: d.hideCancelled, NonAccounting: d.nonAccounting}
	rows, err := tx.Query(q.ctx, `
		SELECT x.id, COALESCE(x.entry_no, ''), CASE x.voucher_type WHEN 'CT' THEN 'contra' WHEN 'RF' THEN 'refund' ELSE x.source END, x.source_id, x.status, x.reversal_of IS NOT NULL, to_char(x.entry_date, 'YYYY-MM-DD'),
		       b.id, b.code, b.name, x.narration,
		       COALESCE((SELECT string_agg(DISTINCT COALESCE(c.name, s.name), ', ')
		                   FROM journal_lines l LEFT JOIN customers c ON l.party_type = 'customer' AND c.id = l.party_id
		                   LEFT JOIN suppliers s ON l.party_type = 'supplier' AND s.id = l.party_id
		                  WHERE l.entry_id = x.id AND l.party_id IS NOT NULL), ''),
		       COALESCE((SELECT sum(l.debit) FROM journal_lines l WHERE l.entry_id = x.id), 0)::text,
		       COALESCE((SELECT sum(l.credit) FROM journal_lines l WHERE l.entry_id = x.id), 0)::text
		  FROM journal_entries x JOIN branches b ON b.id = x.branch_id
		 WHERE x.company_id = $1 AND x.deleted_at IS NULL AND x.status <> 'draft'
		   AND x.entry_date BETWEEN $2 AND $3
		   AND ($4::uuid IS NULL OR x.branch_id = $4 OR x.to_branch_id = $4)
		   AND NOT ($5 AND (x.status = 'cancelled' OR x.reversal_of IS NOT NULL))
		 ORDER BY x.entry_date, x.posted_at NULLS LAST, x.created_at, x.id
		 LIMIT $6`, q.company, d.from, d.to, d.branch, d.hideCancelled, dayBookLimit+1)
	if err != nil {
		return out, err
	}
	var dayDr, dayCr, totDr, totCr int64
	var cur *dayBookDay
	closeDay := func() {
		if cur != nil {
			cur.Debit, cur.Credit = tax.Money(dayDr), tax.Money(dayCr)
			out.Days = append(out.Days, *cur)
		}
	}
	for rows.Next() {
		var e dayBookEntry
		var date string
		if err := rows.Scan(&e.ID, &e.Number, &e.Source, &e.SourceID, &e.Status, &e.Reversal, &date, &e.Branch.ID, &e.Branch.Code, &e.Branch.Name,
			&e.Narration, &e.Party, &e.Debit, &e.Credit); err != nil {
			rows.Close()
			return out, err
		}
		if out.Entries == dayBookLimit {
			out.Limited = true
			break
		}
		e.Type = sourceLabels[e.Source]
		if e.Type == "" {
			e.Type = e.Source
		}
		dr, err := tax.ParseFixed(e.Debit, tax.ScaleMoney)
		if err != nil {
			rows.Close()
			return out, err
		}
		cr, err := tax.ParseFixed(e.Credit, tax.ScaleMoney)
		if err != nil {
			rows.Close()
			return out, err
		}
		if cur == nil || cur.Date != date {
			closeDay()
			cur = &dayBookDay{Date: date, Entries: []dayBookEntry{}}
			dayDr, dayCr = 0, 0
		}
		cur.Entries = append(cur.Entries, e)
		dayDr += dr
		dayCr += cr
		totDr += dr
		totCr += cr
		out.Entries++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	closeDay()
	out.Debit, out.Credit = tax.Money(totDr), tax.Money(totCr)
	if !d.nonAccounting {
		return out, nil
	}
	out.Orders = []dayBookOrder{}
	out.OrderKinds = []string{}
	out.OrdersLimit = dayBookOrderLimit
	for _, k := range orderKinds {
		all, ids := q.perms.Branches(k.resource, authz.View)
		if !all && len(ids) == 0 {
			continue
		}
		out.OrderKinds = append(out.OrderKinds, k.kind)
		var limit []uuid.UUID
		if !all {
			limit = ids
		}
		rows, err := tx.Query(q.ctx, `
			SELECT o.id, to_char(o.order_date, 'YYYY-MM-DD'), COALESCE(o.order_no, ''), COALESCE(o.party->>'name', ''), b.id, b.code, b.name, o.total::text
			  FROM orders o JOIN branches b ON b.id = o.branch_id
			 WHERE o.company_id = $1 AND o.kind = $2 AND o.status = 'posted' AND o.deleted_at IS NULL
			   AND o.order_date BETWEEN $3 AND $4 AND ($5::uuid IS NULL OR o.branch_id = $5)
			   AND ($6::uuid[] IS NULL OR o.branch_id = ANY($6))
			 ORDER BY o.order_date, o.order_no, o.id
			 LIMIT $7`, q.company, k.kind, d.from, d.to, d.branch, limit, dayBookOrderLimit+1)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			o := dayBookOrder{Kind: k.kind, Type: k.label}
			if err := rows.Scan(&o.ID, &o.Date, &o.Number, &o.Party, &o.Branch.ID, &o.Branch.Code, &o.Branch.Name, &o.Total); err != nil {
				rows.Close()
				return out, err
			}
			// One limit for the whole section, across kinds: past it, the section says so.
			if len(out.Orders) == dayBookOrderLimit {
				out.OrdersLimited = true
				break
			}
			out.Orders = append(out.Orders, o)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (h *Handler) dayBook(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	d, bad := h.readDayBook(q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var out dayBook
	if err := h.tx(q, resJournal, authz.View, func(tx pgx.Tx) (err error) {
		out, err = loadDayBook(q, tx, d)
		return err
	}); err != nil {
		fail(w, r, err)
		return
	}
	branches, err := h.visibleBranches(q, resJournal, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"report": out, "branches": branches, "today": tax.Today().Format(tax.DateLayout),
		"can": map[string]bool{"download": anywhere(q.scope, resJournal, authz.Download)},
	})
}

func (h *Handler) exportDayBook(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	d, bad := h.readDayBook(q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	period := "From " + d.from.Format(tax.DateLayout) + " to " + d.to.Format(tax.DateLayout)
	err := h.tx(q, resJournal, authz.Download, func(tx pgx.Tx) error {
		out, err := loadDayBook(q, tx, d)
		if err != nil {
			return err
		}
		if out.Limited {
			return &clientError{http.StatusUnprocessableEntity, "too_many", "More than " + strconv.Itoa(dayBookLimit) + " vouchers: choose a shorter period.", nil}
		}
		if out.OrdersLimited {
			return &clientError{http.StatusUnprocessableEntity, "too_many", "More than " + strconv.Itoa(dayBookOrderLimit) +
				" documents that post nothing: choose a shorter period, or leave them out.", nil}
		}
		_ = cw.Write([]string{"Day Book", period})
		_ = cw.Write([]string{"Date", "Number", "Type", "Status", "Branch", "Party", "Narration", "Debit", "Credit"})
		for _, day := range out.Days {
			for _, e := range day.Entries {
				status := map[string]string{"posted": "Posted", "cancelled": "Cancelled"}[e.Status]
				if e.Reversal {
					status = "Reversal"
				}
				_ = cw.Write([]string{day.Date, tax.SafeCell(e.Number), e.Type, status, tax.SafeCell(e.Branch.Name), tax.SafeCell(e.Party),
					tax.SafeCell(e.Narration), e.Debit, e.Credit})
			}
			_ = cw.Write([]string{day.Date, "", "Day total", "", "", "", "", day.Debit, day.Credit})
		}
		_ = cw.Write([]string{"", "", "Total", "", "", "", "", out.Debit, out.Credit})
		if out.NonAccounting {
			_ = cw.Write([]string{})
			_ = cw.Write([]string{"Documents that post nothing"})
			_ = cw.Write([]string{"Date", "Number", "Type", "Branch", "Party", "Total"})
			for _, o := range out.Orders {
				_ = cw.Write([]string{o.Date, tax.SafeCell(o.Number), o.Type, tax.SafeCell(o.Branch.Name), tax.SafeCell(o.Party), o.Total})
			}
		}
		q.audit(tx, "finance.day_book_exported", "report", "", map[string]any{"period": period, "entries": out.Entries, "nonAccounting": out.NonAccounting})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	sendCSV(w, "day-book-"+d.from.Format("20060102")+"-"+d.to.Format("20060102")+".csv", buf.Bytes())
}

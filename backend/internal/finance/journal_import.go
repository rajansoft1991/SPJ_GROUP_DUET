package finance

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/csvimport"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

var errJournalImportReplay = errors.New("journal import replay")

// Journal voucher import: a CSV file with one row per line. Rows with the same Voucher value make
// one voucher; its date, branch, narration and reference come from its first row and may be left
// blank on the others. Accounts are named by code, customers and suppliers by code. Each voucher is
// checked exactly as the voucher form checks it and saved as a draft, to be approved as usual;
// nothing is saved unless every voucher is correct.

var journalColumns = []string{"Voucher", "Date", "Branch", "Voucher type", "Narration", "Reference", "Account", "Party", "Debit", "Credit", "Line note"}

const journalMaxRows = 3000

func (h *Handler) journalTemplate(w http.ResponseWriter, r *http.Request) {
	data := csvimport.Template(journalColumns,
		[]string{"1", "30-11-2026", "HO", "JV", "Office rent for November 2026, due to the landlord", "RENT-NOV", "5200", "", "25000.00", "", ""},
		[]string{"1", "", "", "", "", "", "2300", "", "", "25000.00", "Rent payable"},
		[]string{"2", "30-11-2026", "HO", "RF", "Refund of an advance paid to a supplier", "", "1110", "", "1200.00", "", "Received in the bank"},
		[]string{"2", "", "", "", "", "", "2100", "S0001", "", "1200.00", ""})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="journal-import-template.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

type importedVoucher struct {
	Row       int        `json:"row"`
	Voucher   string     `json:"voucher"`
	Date      string     `json:"date"`
	Branch    string     `json:"branch"`
	Narration string     `json:"narration"`
	Lines     int        `json:"lines"`
	Total     string     `json:"total"`
	ID        *uuid.UUID `json:"id,omitempty"`
}

var journalField = map[string]string{
	"branchId": "Branch", "date": "Date", "narration": "Narration", "reference": "Reference", "lines": "Debit",
	"accountId": "Account", "partyId": "Party", "debit": "Debit", "credit": "Credit", "voucherType": "Voucher type",
}

func (h *Handler) importJournals(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CSV    string `json:"csv"`
		Commit bool   `json:"commit"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	var key uuid.UUID
	if in.Commit {
		k, msg := idem.CommitKey(r)
		if msg != "" {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"idempotencyKey": msg})
			return
		}
		key = k
	}
	rows, errs := csvimport.ReadRows(in.CSV, journalColumns, journalMaxRows)
	if rows == nil {
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "vouchers": []importedVoucher{}})
		return
	}
	add := func(row int, col, msg string) {
		errs = append(errs, csvimport.Error{Row: row, Column: col, Message: msg})
	}
	q := begin(r)
	var replay string

	type group struct {
		key   string
		rows  []csvimport.Row
		input journalInput
		out   importedVoucher
	}
	var groups []*group
	byKey := map[string]*group{}
	for _, row := range rows {
		k := strings.TrimSpace(row.Fields["Voucher"])
		if k == "" {
			add(row.N, "Voucher", "Give each row a voucher number or name; rows with the same one make one voucher.")
			continue
		}
		g := byKey[strings.ToUpper(k)]
		if g == nil {
			g = &group{key: k}
			byKey[strings.ToUpper(k)] = g
			groups = append(groups, g)
		} else if g.rows[len(g.rows)-1].N != row.N-1 {
			add(row.N, "Voucher", fmt.Sprintf("Keep the rows of voucher %s together; it started on row %d.", k, g.rows[0].N))
		}
		g.rows = append(g.rows, row)
	}
	if len(groups) > 500 {
		add(0, "", "A file can have up to 500 vouchers. Split it into smaller files.")
	}

	err := h.tx(q, resJournal, authz.Import, func(tx pgx.Tx) error {
		if in.Commit {
			held, err := idem.HoldOp(q.ctx, tx, q.company, key, r.URL.Path, httpx.Raw(r))
			if err != nil {
				return err
			}
			if held {
				replay, err = idem.Load(q.ctx, tx, q.company, key)
				if err != nil {
					return err
				}
				if replay == "" {
					return errors.New("the earlier import left no answer")
				}
				return errJournalImportReplay
			}
		}
		branches, err := h.companyBranchesOn(q, tx)
		if err != nil {
			return err
		}
		branchByCode := map[string]branchInfo{}
		for _, b := range branches {
			branchByCode[strings.ToUpper(b.Code)] = b
		}
		accounts := map[string]uuid.UUID{}
		keys := map[uuid.UUID]string{}
		res, err := tx.Query(q.ctx, `SELECT id, upper(code), upper(name), COALESCE(system_key, '') FROM accounts`)
		if err != nil {
			return err
		}
		names := map[string][]uuid.UUID{}
		for res.Next() {
			var id uuid.UUID
			var code, name, key string
			if err := res.Scan(&id, &code, &name, &key); err != nil {
				res.Close()
				return err
			}
			accounts[code], keys[id] = id, key
			names[name] = append(names[name], id)
		}
		res.Close()
		if err := res.Err(); err != nil {
			return err
		}
		parties := map[string]map[string]uuid.UUID{"customer": {}, "supplier": {}}
		for kind, table := range map[string]string{"customer": "customers", "supplier": "suppliers"} {
			res, err := tx.Query(q.ctx, `SELECT id, upper(code) FROM `+table)
			if err != nil {
				return err
			}
			for res.Next() {
				var id uuid.UUID
				var code string
				if err := res.Scan(&id, &code); err != nil {
					res.Close()
					return err
				}
				parties[kind][code] = id
			}
			res.Close()
		}

		bad := map[*group]bool{}
		for _, g := range groups {
			before := len(errs)
			first := g.rows[0].Fields
			g.out = importedVoucher{Row: g.rows[0].N, Voucher: g.key, Narration: first["Narration"], Lines: len(g.rows)}
			g.input = journalInput{Narration: first["Narration"], Reference: first["Reference"], VoucherType: first["Voucher type"]}
			if d, ok := csvimport.Date(first["Date"]); ok {
				g.input.Date, g.out.Date = d, d
			} else {
				add(g.rows[0].N, "Date", "Use a date like 30-11-2026 or 2026-11-30.")
			}
			code := strings.ToUpper(strings.TrimSpace(first["Branch"]))
			if b, ok := branchByCode[code]; ok {
				g.input.BranchID, g.out.Branch = b.ID, b.Code
			} else {
				add(g.rows[0].N, "Branch", "Use the code of a branch of this company, like HO.")
			}
			for _, row := range g.rows[1:] {
				for _, c := range []string{"Date", "Branch", "Voucher type", "Narration", "Reference"} {
					if v := strings.TrimSpace(row.Fields[c]); v != "" && !sameHeader(c, v, first[c]) {
						add(row.N, c, fmt.Sprintf("A voucher has one %s; leave it blank or repeat the first row's.", strings.ToLower(c)))
					}
				}
			}
			for _, row := range g.rows {
				f := row.Fields
				l := journalLineInput{Debit: tax.Dec(strings.ReplaceAll(f["Debit"], ",", "")), Credit: tax.Dec(strings.ReplaceAll(f["Credit"], ",", "")),
					Narration: f["Line note"]}
				acc := strings.ToUpper(strings.TrimSpace(f["Account"]))
				if id, ok := accounts[acc]; ok {
					l.AccountID = id
				} else if ids := names[acc]; len(ids) == 1 {
					l.AccountID = ids[0]
				} else if acc == "" {
					add(row.N, "Account", "Give the account's code from the chart of accounts.")
				} else {
					add(row.N, "Account", fmt.Sprintf("No account has the code %s.", f["Account"]))
				}
				party := strings.ToUpper(strings.TrimSpace(f["Party"]))
				kind := ledger.PartyType(keys[l.AccountID])
				switch {
				case kind != "" && party == "":
					add(row.N, "Party", fmt.Sprintf("Name the %s by code: lines on this account are kept by %s.", kind, kind))
				case kind != "":
					if id, ok := parties[kind][party]; ok {
						l.PartyID = &id
					} else {
						add(row.N, "Party", fmt.Sprintf("No %s has the code %s.", kind, f["Party"]))
					}
				case party != "" && l.AccountID != uuid.Nil:
					add(row.N, "Party", "Only lines on Trade receivables or Trade payables name a customer or supplier; leave it blank.")
				}
				g.input.Lines = append(g.input.Lines, l)
			}
			bad[g] = len(errs) > before
		}
		for _, g := range groups {
			if bad[g] {
				continue
			}
			p, fields := parseJournal(&g.input)
			if len(fields) == 0 {
				err := h.resolveJournal(q, tx, p, authz.Create)
				var ce *clientError
				switch {
				case errors.As(err, &ce) && len(ce.fields) > 0:
					fields = ce.fields
				case errors.As(err, &ce):
					add(g.rows[0].N, "Branch", ce.message)
					continue
				case err != nil:
					return err
				}
			}
			for k, msg := range fields {
				row, col := g.rows[0].N, journalField[k]
				if strings.HasPrefix(k, "lines.") {
					parts := strings.SplitN(k, ".", 3)
					if i, err := strconv.Atoi(parts[1]); err == nil && i < len(g.rows) {
						row = g.rows[i].N
					}
					if len(parts) == 3 {
						col = journalField[parts[2]]
					}
				}
				add(row, col, msg)
			}
			if len(fields) > 0 {
				continue
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
				add(g.rows[0].N, "Date", err.Error())
				continue
			}
			g.out.Total, g.out.Narration = tax.Money(p.total), p.narration
			if !in.Commit || len(errs) > 0 {
				continue
			}
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, narration, reference, total, created_by, voucher_type)
				VALUES ($1, $2, $3, 'manual', $4, $5, NULLIF($6, ''), $7::numeric, $8, $9)`,
				id, q.company, p.branch.ID, p.date, p.narration, p.ref, tax.Money(p.total), q.p.UserID, p.vtype); err != nil {
				return err
			}
			if err := h.writeJournalLines(q, tx, id, p); err != nil {
				return err
			}
			g.out.ID = &id
			q.audit(tx, "finance.journal_created", "journal_entry", id.String(), p.details())
		}
		if len(errs) > 0 || !in.Commit {
			return errDryRunFinance
		}
		q.audit(tx, "finance.journals_imported", "journal_entry", "", map[string]any{"vouchers": len(groups), "rows": len(rows)})
		savedOut := make([]importedVoucher, 0, len(groups))
		for _, g := range groups {
			savedOut = append(savedOut, g.out)
		}
		saved, err := json.Marshal(map[string]any{"ok": true, "committed": true, "errors": []csvimport.Error{}, "vouchers": savedOut})
		if err != nil {
			return err
		}
		return idem.Save(q.ctx, tx, q.company, key, string(saved))
	})
	if errors.Is(err, errJournalImportReplay) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(replay))
		return
	}
	if err != nil && !errors.Is(err, errDryRunFinance) {
		fail(w, r, err)
		return
	}
	sort.SliceStable(errs, func(i, j int) bool { return errs[i].Row < errs[j].Row })
	out := make([]importedVoucher, 0, len(groups))
	for _, g := range groups {
		if !in.Commit || len(errs) > 0 {
			g.out.ID = nil
		}
		out = append(out, g.out)
	}
	if len(errs) > 0 {
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "vouchers": out})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "committed": in.Commit, "errors": []csvimport.Error{}, "vouchers": out})
}

// sameHeader says whether a later row repeats the first row's value of a voucher-wide column.
func sameHeader(col, v, first string) bool {
	if col == "Date" {
		a, ok1 := csvimport.Date(v)
		b, ok2 := csvimport.Date(first)
		return ok1 && ok2 && a == b
	}
	return strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(first))
}

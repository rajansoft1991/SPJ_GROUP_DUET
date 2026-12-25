package purchase

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/csvimport"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/tax"
)

var errSupplierImportReplay = errors.New("supplier import replay")

// Supplier import: a CSV file with one row per supplier, checked exactly as the supplier form
// checks it. A code or GSTIN that a supplier already has is refused. A blank code gets the next
// free S0001-style code. A commit needs one Idempotency-Key, so a retry of the same request does
// not add the rows twice. Nothing is saved unless every row is correct.

var supplierColumns = []string{"Code", "Name", "GSTIN", "State", "Address line 1", "Address line 2", "City", "PIN",
	"Email", "Phone", "Credit days"}

var supplierField = map[string]string{
	"code": "Code", "name": "Name", "gstin": "GSTIN", "stateCode": "State", "address.line1": "Address line 1",
	"address.line2": "Address line 2", "address.city": "City", "address.postalCode": "PIN", "email": "Email",
	"phone": "Phone", "creditDays": "Credit days",
}

const supplierMaxRows = 2000

func (h *Handler) supplierTemplate(w http.ResponseWriter, r *http.Request) {
	data := csvimport.Template(supplierColumns,
		[]string{"", "Shree Ganesh Steel", "20AABCS1234F1Z5", "", "Plot 12, Adityapur Industrial Area", "", "Jamshedpur", "831013",
			"accounts@example.com", "9876543210", "30"},
		[]string{"PATNA-01", "Bihar Packaging Works", "", "Bihar", "Gandhi Maidan Road", "", "Patna", "800001", "", "", "15"})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="supplier-import-template.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

type importedSupplier struct {
	Row        int        `json:"row"`
	Code       string     `json:"code"`
	Name       string     `json:"name"`
	GSTIN      string     `json:"gstin"`
	State      string     `json:"state"`
	CreditDays int        `json:"creditDays"`
	ID         *uuid.UUID `json:"id,omitempty"`
}

func (h *Handler) importSuppliers(w http.ResponseWriter, r *http.Request) {
	var in importInput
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
	rows, errs := csvimport.ReadRows(in.CSV, supplierColumns, supplierMaxRows)
	if rows == nil {
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "suppliers": []importedSupplier{}})
		return
	}
	add := func(row int, col, msg string) { errs = append(errs, importError{Row: row, Column: col, Message: msg}) }
	type ready struct {
		in  supplierInput
		out importedSupplier
		bad bool
	}
	var list []ready
	codes, gstins := map[string]int{}, map[string]int{}
	for _, row := range rows {
		f := row.Fields
		s := supplierInput{Code: f["Code"], Name: f["Name"], GSTIN: f["GSTIN"], Email: f["Email"], Phone: f["Phone"],
			Address: address{Line1: f["Address line 1"], Line2: f["Address line 2"], City: f["City"], PostalCode: f["PIN"]}}
		bad, badState := false, false
		if v := f["State"]; v != "" {
			if strings.EqualFold(v, "Outside India") || strings.EqualFold(v, "Abroad") {
				s.StateCode = "96"
			} else if c, ok := csvimport.State(v); ok {
				s.StateCode = c
			} else {
				add(row.N, "State", fmt.Sprintf("%q is not a state name or GST state code.", v))
				bad, badState = true, true
			}
		}
		if v := strings.TrimSpace(f["Credit days"]); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				add(row.N, "Credit days", "Enter a whole number of days.")
				bad = true
			}
			s.CreditDays = n
		}
		for k, msg := range s.check() {
			if k == "stateCode" && badState {
				continue
			}
			add(row.N, supplierField[k], msg)
			bad = true
		}
		if s.GSTIN != "" && s.check()["gstin"] == "" {
			if p := tax.GSTINProblem(s.GSTIN); p != "" {
				add(row.N, "GSTIN", p)
				bad = true
			}
		}
		if s.Code != "" {
			if first, dup := codes[s.Code]; dup {
				add(row.N, "Code", fmt.Sprintf("Row %d of this file has the same code.", first))
				bad = true
			} else {
				codes[s.Code] = row.N
			}
		}
		if s.GSTIN != "" {
			if first, dup := gstins[s.GSTIN]; dup {
				add(row.N, "GSTIN", fmt.Sprintf("Row %d of this file has the same GSTIN.", first))
				bad = true
			} else {
				gstins[s.GSTIN] = row.N
			}
		}
		list = append(list, ready{bad: bad, in: s, out: importedSupplier{Row: row.N, Code: s.Code, Name: s.Name, GSTIN: s.GSTIN,
			State: supplierState(s.StateCode), CreditDays: s.CreditDays}})
	}
	q := begin(r)
	if !anywhere(q.scope, resSupplier, authz.Create) {
		fail(w, r, forbidden("You cannot add suppliers."))
		return
	}
	var out []importedSupplier
	var replay string
	err := h.tx(q, resSupplier, authz.Import, func(tx pgx.Tx) error {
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
				return errSupplierImportReplay
			}
		}
		var next int
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substring(code FROM 2)::int), 0) + 1 FROM suppliers WHERE code ~ '^S[0-9]{1,9}$'`).Scan(&next); err != nil {
			return err
		}
		for i := range list {
			s := &list[i]
			var existing string
			if s.in.Code != "" {
				err := tx.QueryRow(q.ctx, `SELECT name FROM suppliers WHERE upper(code) = $1`, s.in.Code).Scan(&existing)
				if err == nil {
					add(s.out.Row, "Code", fmt.Sprintf("%s already has the code %s.", existing, s.in.Code))
					s.bad = true
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			if s.in.GSTIN != "" {
				var code string
				err := tx.QueryRow(q.ctx, `SELECT code, name FROM suppliers WHERE upper(gstin) = $1 LIMIT 1`, s.in.GSTIN).Scan(&code, &existing)
				if err == nil {
					add(s.out.Row, "GSTIN", fmt.Sprintf("%s (%s) already has this GSTIN.", existing, code))
					s.bad = true
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			if s.bad {
				continue
			}
			if s.in.Code == "" {
				for {
					s.in.Code = fmt.Sprintf("S%04d", next)
					next++
					if _, used := codes[s.in.Code]; !used {
						break
					}
				}
				s.out.Code = s.in.Code
			}
			if in.Commit && len(errs) == 0 {
				id, err := uuid.NewV7()
				if err != nil {
					return err
				}
				addr, _ := json.Marshal(s.in.Address)
				if _, err := tx.Exec(q.ctx, `
					INSERT INTO suppliers (id, company_id, code, name, gstin, state_code, address, email, phone, credit_days, created_by, pan)
					VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, NULLIF($8, ''), NULLIF($9, ''), $10, $11, NULLIF($12, ''))`,
					id, q.company, s.in.Code, s.in.Name, s.in.GSTIN, s.in.StateCode, addr, s.in.Email, s.in.Phone, s.in.CreditDays, q.p.UserID, s.in.PAN); err != nil {
					return err
				}
				s.out.ID = &id
			}
			out = append(out, s.out)
		}
		if !in.Commit || len(errs) > 0 {
			return errDryRun
		}
		q.audit(tx, "purchase.suppliers_imported", "supplier", "", map[string]any{"suppliers": len(out)})
		saved, err := json.Marshal(map[string]any{"ok": true, "committed": true, "errors": []importError{}, "suppliers": out})
		if err != nil {
			return err
		}
		return idem.Save(q.ctx, tx, q.company, key, string(saved))
	})
	if errors.Is(err, errSupplierImportReplay) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(replay))
		return
	}
	if err != nil && !errors.Is(err, errDryRun) {
		fail(w, r, err)
		return
	}
	if out == nil {
		out = []importedSupplier{}
	}
	if len(errs) > 0 {
		for i := range out {
			out[i].ID = nil
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": csvimport.Sorted(errs), "suppliers": out})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "committed": in.Commit, "errors": []importError{}, "suppliers": out})
}

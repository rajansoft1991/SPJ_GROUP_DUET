package inventory

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/csvimport"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/masters"
	"spjerp/internal/tax"
)

var errItemImportReplay = errors.New("item import replay")

// Item import: a CSV file with one row per item, checked exactly as the item form checks it. A code
// that an item already has is refused. A blank code gets the next free ITM001 or SRV001 style code.
// A commit needs one Idempotency-Key, so a retry of the same request does not add the rows twice.
// Nothing is saved unless every row is correct.

var itemColumns = []string{"Code", "Name", "Kind", "HSN/SAC", "Unit", "Sale price", "Purchase price", "GST %", "Reorder level"}

var itemField = map[string]string{
	"code": "Code", "name": "Name", "kind": "Kind", "hsn": "HSN/SAC", "unit": "Unit", "salePrice": "Sale price",
	"purchasePrice": "Purchase price", "gstRate": "GST %", "reorderLevel": "Reorder level",
}

const itemMaxRows = 3000

var errDryRun = errors.New("dry run")

type importInput struct {
	CSV    string `json:"csv"`
	Commit bool   `json:"commit"`
}

type importedItem struct {
	Row          int        `json:"row"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	Kind         string     `json:"kind"`
	HSN          string     `json:"hsn"`
	Unit         string     `json:"unit"`
	GSTRate      string     `json:"gstRate"`
	ReorderLevel string     `json:"reorderLevel"`
	ID           *uuid.UUID `json:"id,omitempty"`
}

func (h *Handler) itemTemplate(w http.ResponseWriter, r *http.Request) {
	data := csvimport.Template(itemColumns,
		[]string{"", "MS pipe 25 mm", "Goods", "7306", "NOS", "450", "380", "18", "20"},
		[]string{"CEM-PPC", "Cement PPC 50 kg", "Goods", "2523", "BAG", "390", "345", "28", "100"},
		[]string{"", "Pipe cutting charges", "Service", "998898", "NOS", "50", "", "18", ""})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="item-import-template.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// importKind reads the Kind column: blank is goods.
func importKind(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "goods", "good", "g", "item", "product":
		return "goods", true
	case "service", "services", "s":
		return "service", true
	}
	return "", false
}

func (h *Handler) importItems(w http.ResponseWriter, r *http.Request) {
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
	rows, errs := csvimport.ReadRows(in.CSV, itemColumns, itemMaxRows)
	if rows == nil {
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "items": []importedItem{}})
		return
	}
	add := func(row int, col, msg string) {
		errs = append(errs, csvimport.Error{Row: row, Column: col, Message: msg})
	}
	type ready struct {
		p   *parsedItem
		out importedItem
		bad bool
	}
	var list []ready
	codes := map[string]int{}
	cost := begin(r).seesCost()
	for _, row := range rows {
		f := row.Fields
		in := itemInput{Code: f["Code"], Name: f["Name"], HSN: f["HSN/SAC"], Unit: f["Unit"], SalePrice: tax.Dec(f["Sale price"]),
			PurchasePrice: tax.Dec(f["Purchase price"]), GSTRate: tax.Dec(strings.TrimSuffix(strings.TrimSpace(f["GST %"]), "%")),
			ReorderLevel: tax.Dec(f["Reorder level"])}
		bad, badKind := false, false
		if k, ok := importKind(f["Kind"]); ok {
			in.Kind = k
		} else {
			add(row.N, "Kind", fmt.Sprintf("%q is not Goods or Service.", f["Kind"]))
			bad, badKind = true, true
		}
		if !cost && strings.TrimSpace(f["Purchase price"]) != "" {
			add(row.N, "Purchase price", "You cannot set purchase prices. Leave this column empty.")
			bad = true
			in.PurchasePrice = ""
		}
		p, fields := in.check()
		for k, msg := range fields {
			if k == "kind" && badKind {
				continue
			}
			add(row.N, itemField[k], msg)
			bad = true
		}
		if p.in.Code != "" {
			if first, dup := codes[p.in.Code]; dup {
				add(row.N, "Code", fmt.Sprintf("Row %d of this file has the same code.", first))
				bad = true
			} else {
				codes[p.in.Code] = row.N
			}
		}
		list = append(list, ready{p: p, bad: bad, out: importedItem{Row: row.N, Code: p.in.Code, Name: p.in.Name, Kind: p.in.Kind,
			HSN: p.in.HSN, Unit: p.in.Unit, GSTRate: tax.FormatFixed(p.gst, tax.ScalePct), ReorderLevel: tax.FormatFixed(p.rorl, tax.ScaleQty)}})
	}
	q := begin(r)
	if !anywhere(q.scope, resItem, authz.Create) {
		fail(w, r, forbidden("You cannot add items."))
		return
	}
	var out []importedItem
	var replay string
	err := h.companyTx(q, resItem, authz.Import, func(tx pgx.Tx) error {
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
				return errItemImportReplay
			}
		}
		next := map[string]int{}
		for _, prefix := range []string{"ITM", "SRV"} {
			var n int
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substring(code FROM 4)::int), 0) + 1 FROM items WHERE code ~ ('^' || $1 || '[0-9]{1,9}$')`,
				prefix).Scan(&n); err != nil {
				return err
			}
			next[prefix] = n
		}
		for i := range list {
			s := &list[i]
			if s.p.in.Code != "" {
				var existing string
				err := tx.QueryRow(q.ctx, `SELECT name FROM items WHERE upper(code) = $1`, s.p.in.Code).Scan(&existing)
				if err == nil {
					add(s.out.Row, "Code", fmt.Sprintf("%s already has the code %s.", existing, s.p.in.Code))
					s.bad = true
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			if !s.bad {
				ok, err := masters.UnitActive(q.ctx, tx, q.company, s.p.in.Unit)
				if err != nil {
					return err
				}
				if !ok {
					add(s.out.Row, "Unit", unitMissing(s.p.in.Unit))
					s.bad = true
				}
			}
			if s.bad {
				continue
			}
			if s.p.in.Code == "" {
				prefix := map[string]string{"goods": "ITM", "service": "SRV"}[s.p.in.Kind]
				for {
					s.p.in.Code = fmt.Sprintf("%s%03d", prefix, next[prefix])
					next[prefix]++
					if _, used := codes[s.p.in.Code]; !used {
						break
					}
				}
				s.out.Code = s.p.in.Code
			}
			if in.Commit && len(errs) == 0 {
				id, err := uuid.NewV7()
				if err != nil {
					return err
				}
				p := s.p
				if _, err := tx.Exec(q.ctx, `
					INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, alt_unit, alt_factor, sale_price, purchase_price, gst_rate, gst_supply, reorder_level, created_by, expense_account_id)
					VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), NULLIF($9, '')::numeric, $10::numeric, $11::numeric, $12::numeric, $13, $14::numeric, $15, $16)`,
					id, q.company, p.in.Code, p.in.Name, p.in.Kind, p.in.HSN, p.in.Unit, p.in.AltUnit, p.altFactor, tax.Money(p.sale), tax.Money(p.purchase),
					tax.FormatFixed(p.gst, tax.ScalePct), p.in.GSTSupply, tax.FormatFixed(p.rorl, tax.ScaleQty), q.p.UserID, p.in.ExpenseAccount); err != nil {
					return err
				}
				s.out.ID = &id
			}
			out = append(out, s.out)
		}
		if !in.Commit || len(errs) > 0 {
			return errDryRun
		}
		q.audit(tx, "inventory.items_imported", "item", "", map[string]any{"items": len(out)})
		saved, err := json.Marshal(map[string]any{"ok": true, "committed": true, "errors": []csvimport.Error{}, "items": out})
		if err != nil {
			return err
		}
		return idem.Save(q.ctx, tx, q.company, key, string(saved))
	})
	if errors.Is(err, errItemImportReplay) {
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
		out = []importedItem{}
	}
	if len(errs) > 0 {
		for i := range out {
			out[i].ID = nil
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": csvimport.Sorted(errs), "items": out})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "committed": in.Commit, "errors": []csvimport.Error{}, "items": out})
}

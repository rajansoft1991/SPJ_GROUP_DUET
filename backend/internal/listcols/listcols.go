// Package listcols builds the extra columns the voucher View Lists share (DUET-FIX 11, COMMON-05):
// the quantity of a document's lines, added up per unit, and who last changed it. Only real values
// are shown: a document without item lines has no quantity, and one never changed after it was made
// has no "updated by". Nothing is converted between units: 10 BAG and 5 KG stay two figures.
package listcols

import (
	"fmt"
	"strings"
	"time"
)

// UnitQty is one unit's total quantity on a document, exact to three decimals.
type UnitQty struct {
	Unit string `json:"unit"`
	Qty  string `json:"qty"`
}

// QtyByUnit is a SQL expression for the JSON list of unit totals of one document. lines is the line
// table (with any join, aliased l), fk the line column naming the document, doc the document's
// alias, qty and unit the expressions for a line's quantity and unit.
func QtyByUnit(lines, fk, doc, qty, unit string) string {
	return fmt.Sprintf(`(SELECT COALESCE(json_agg(json_build_object('unit', s.u, 'qty', s.q::text) ORDER BY s.u), '[]')
		FROM (SELECT %s AS u, sum(%s)::numeric(18,3) AS q FROM %s WHERE l.%s = %s.id GROUP BY 1) s)`, unit, qty, lines, fk, doc)
}

// Text writes unit totals for a CSV cell: "10.000 BAG; 5.500 KG". Empty when there are none.
func Text(q []UnitQty) string {
	parts := make([]string, 0, len(q))
	for _, x := range q {
		parts = append(parts, x.Qty+" "+x.Unit)
	}
	return strings.Join(parts, "; ")
}

// QtyText is the same totals as one CSV cell: "10.000 BAG; 5.500 KG", or ” with no lines.
func QtyText(lines, fk, doc, qty, unit string) string {
	return fmt.Sprintf(`COALESCE((SELECT string_agg(s.q::text || ' ' || s.u, '; ' ORDER BY s.u)
		FROM (SELECT %s AS u, sum(%s)::numeric(18,3) AS q FROM %s WHERE l.%s = %s.id GROUP BY 1) s), '')`, unit, qty, lines, fk, doc)
}

// Stamp writes a timestamp column in Indian time for a CSV cell, or ” when it is empty.
func Stamp(col string) string {
	return `COALESCE(to_char(` + col + ` AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD HH24:MI'), '')`
}

// AuditHeader is the CSV heading of the four columns Audit gives.
var AuditHeader = []string{"Created by", "Created at", "Updated by", "Updated at"}

// Audit is the four CSV cells of who made and who last changed the document with alias doc. The
// query joins the makers as cu (created_by) and uu (updated_by, a LEFT JOIN). A document never
// changed after it was made has the last two empty.
func Audit(doc string) string {
	return "COALESCE(cu.full_name, ''), " + Stamp(doc+".created_at") + ", COALESCE(uu.full_name, ''), " + Stamp(doc+".updated_at")
}

var ist = time.FixedZone("IST", 5*3600+1800)

// Cells is the four CSV cells of Audit for values already read: Indian time, empty when unset.
func Cells(createdBy string, createdAt time.Time, updatedBy *string, updatedAt *time.Time) []string {
	out := []string{createdBy, createdAt.In(ist).Format("2006-01-02 15:04"), "", ""}
	if updatedBy != nil {
		out[2] = *updatedBy
	}
	if updatedAt != nil {
		out[3] = updatedAt.In(ist).Format("2006-01-02 15:04")
	}
	return out
}

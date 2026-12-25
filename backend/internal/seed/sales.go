package seed

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
)

// Demo addresses of the branches, keyed "COMPANY/BRANCH". GST on an invoice depends on the
// state of the branch that issues it.
var branchAddresses = map[string][3]string{ // line1, city, PIN; all in Maharashtra
	"SPJT/HO":  {"Plot 14, Andheri-Kurla Road", "Mumbai", "400059"},
	"SPJT/PUN": {"Office 3, Baner Road", "Pune", "411045"},
	"SPJT/BHW": {"Gala 22, Rahnal Village", "Bhiwandi", "421302"},
	"SPJE/HO":  {"MIDC Satpur", "Nashik", "422007"},
	"SPJE/NSK": {"MIDC Ambad", "Nashik", "422010"},
	"SPJF/HO":  {"Hadapsar Industrial Estate", "Pune", "411013"},
	"SPJF/CHK": {"Chakan MIDC Phase 2", "Pune", "410501"},
	"SPJF/DEP": {"Wagholi", "Pune", "412207"},
	"SPJR/HO":  {"Ghodbunder Road", "Thane", "400615"},
	"SPJR/AND": {"Link Road, Andheri West", "Mumbai", "400053"},
	"SPJR/THN": {"Station Road", "Thane", "400601"},
	"SPJL/HO":  {"Sector 19, Vashi", "Navi Mumbai", "400703"},
}

type demoCustomer struct {
	code, name, gstin, state, line1, city, pin string
	creditDays                                 int
}

// Fictional businesses; the GSTINs are made up and carry a valid check character.
var demoCustomers = []demoCustomer{
	{"C0001", "Sharma Distributors", "27AAKFS4521M1ZT", "27", "12 Lamington Road", "Mumbai", "400007", 30},
	{"C0002", "Deccan Foods", "27AADCD3344Q1ZA", "27", "88 Market Yard", "Pune", "411037", 15},
	{"C0003", "Patel Traders", "24AAHFP7834K1ZV", "24", "4 Relief Road", "Ahmedabad", "380001", 45},
	{"C0004", "Bengaluru Retail Hub", "29AACCB9012L1ZI", "29", "21 Residency Road", "Bengaluru", "560025", 30},
	{"C0005", "Northline Supplies", "07AAICN5566R1ZJ", "07", "Plot 7, Okhla Phase 2", "New Delhi", "110020", 30},
	{"C0006", "Walk-in customer", "", "27", "", "Mumbai", "", 0},
	{"C0007", "Gulf Star Trading LLC", "", "96", "Al Qusais Industrial Area 4", "Dubai", "", 60},
}

type demoItem struct {
	code, name, hsn, unit, price, gst string
}

var demoItems = []demoItem{
	{"ITM001", "Steel pipe 25 mm, 6 m length", "7306", "NOS", "1450.00", "18"},
	{"ITM002", "Copper wire 2.5 sq mm, 90 m coil", "8544", "NOS", "2850.00", "18"},
	{"ITM003", "PVC conduit 20 mm, 3 m length", "3917", "NOS", "95.00", "18"},
	{"ITM004", "LED panel light 18 W", "9405", "NOS", "650.00", "18"},
	{"ITM005", "Safety helmet", "6506", "NOS", "320.00", "18"},
	{"ITM006", "Basmati rice, 25 kg bag", "1006", "BAG", "2400.00", "5"},
	{"ITM007", "Packaged tea, 1 kg", "0902", "KGS", "480.00", "5"},
	{"SRV001", "Freight and handling", "9965", "JOB", "1500.00", "18"},
}

// demoSales gives the demo branches an address, and each demo company customers and items,
// where they have none yet.
func demoSales(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID) error {
	rows, err := pool.Query(ctx, `
		SELECT c.id, c.code, b.id, b.code, b.address IS NULL OR b.address = '{}'::jsonb
		  FROM companies c JOIN company_groups g ON g.id = c.group_id AND g.id = $1
		  JOIN branches b ON b.company_id = c.id`, group)
	if err != nil {
		return err
	}
	type br struct {
		company     uuid.UUID
		key         string
		id          uuid.UUID
		noAddress   bool
		companyCode string
	}
	var list []br
	for rows.Next() {
		var b br
		var bcode string
		if err := rows.Scan(&b.company, &b.companyCode, &b.id, &bcode, &b.noAddress); err != nil {
			rows.Close()
			return err
		}
		b.key = b.companyCode + "/" + demoKey(bcode)
		list = append(list, b)
	}
	rows.Close()

	companies := map[uuid.UUID]bool{}
	addresses := 0
	for _, b := range list {
		companies[b.company] = true
		a, ok := branchAddresses[b.key]
		if !ok || !b.noAddress {
			continue
		}
		addr, _ := json.Marshal(map[string]string{"line1": a[0], "line2": "", "city": a[1], "state": "Maharashtra", "postalCode": a[2]})
		if _, err := pool.Exec(ctx, `UPDATE branches SET address = $2 WHERE id = $1`, b.id, addr); err != nil {
			return err
		}
		// Keep the company's location the same as the branch that copies it.
		if _, err := pool.Exec(ctx, `UPDATE locations l SET address = $2 FROM branches b WHERE b.id = $1 AND l.id = b.location_id`, b.id, addr); err != nil {
			return err
		}
		addresses++
	}

	added := 0
	for cid := range companies {
		err := db.InCompanyTx(ctx, pool, uuid.Nil, []uuid.UUID{cid}, nil, func(tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM customers) + (SELECT count(*) FROM items)`).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return nil
			}
			for _, c := range demoCustomers {
				addr, _ := json.Marshal(map[string]string{"line1": c.line1, "line2": "", "city": c.city, "postalCode": c.pin})
				if _, err := tx.Exec(ctx, `
					INSERT INTO customers (id, company_id, code, name, gstin, state_code, address, credit_days)
					VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8)`,
					newID(), cid, c.code, c.name, c.gstin, c.state, addr, c.creditDays); err != nil {
					return err
				}
			}
			for _, it := range demoItems {
				if _, err := tx.Exec(ctx, `
					INSERT INTO items (id, company_id, code, name, hsn_code, unit, sale_price, gst_rate, kind)
					VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, CASE WHEN $5 LIKE '99%' THEN 'service' ELSE 'goods' END)`,
					newID(), cid, it.code, it.name, it.hsn, it.unit, it.price, it.gst); err != nil {
					return err
				}
			}
			added++
			return nil
		})
		if err != nil {
			return err
		}
	}
	if addresses > 0 || added > 0 {
		slog.Info("demo sales data added", "branchAddresses", addresses, "companies", added)
	}
	return nil
}

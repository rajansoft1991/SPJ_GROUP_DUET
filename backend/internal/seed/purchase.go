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

type demoSupplier struct {
	code, name, gstin, state, line1, city, pin string
	creditDays                                 int
}

// Fictional suppliers; the GSTINs have the right shape but are made up. One is unregistered and
// one is abroad, so bills can show what GST does in those cases.
var demoSuppliers = []demoSupplier{
	{"S0001", "Mahalaxmi Steel Industries", "27AAGFM2231K1ZC", "27", "Plot 45, MIDC Taloja", "Navi Mumbai", "410208", 30},
	{"S0002", "Gujarat Cables", "24AABCG7781P1Z0", "24", "GIDC Vatva Phase 1", "Ahmedabad", "382445", 45},
	{"S0003", "Shree Ganesh Packaging", "27AAMFS9087D1ZN", "27", "Gala 9, Vasai East", "Palghar", "401208", 15},
	{"S0004", "Karnataka Lighting Company", "29AAHCK4410E1ZR", "29", "Peenya Industrial Area", "Bengaluru", "560058", 30},
	{"S0005", "Ramesh Tempo Services", "", "27", "Shivaji Chowk", "Kalyan", "421301", 0},
	{"S0006", "Brightway Electronics Ltd", "", "96", "Bao'an District", "Shenzhen", "", 60},
}

// Purchase prices of the demo items, by item code.
var demoPurchasePrices = map[string]string{
	"ITM001": "1180.00", "ITM002": "2350.00", "ITM003": "72.00", "ITM004": "495.00",
	"ITM005": "240.00", "ITM006": "2050.00", "ITM007": "390.00", "SRV001": "1200.00",
}

// demoPurchase gives each demo company suppliers, where it has none yet, and its demo items a
// purchase price.
func demoPurchase(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID) error {
	rows, err := pool.Query(ctx, `SELECT c.id FROM companies c JOIN company_groups g ON g.id = c.group_id AND g.id = $1`, group)
	if err != nil {
		return err
	}
	companies, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	added := 0
	for _, cid := range companies {
		err := db.InCompanyTx(ctx, pool, uuid.Nil, []uuid.UUID{cid}, nil, func(tx pgx.Tx) error {
			for code, price := range demoPurchasePrices {
				if _, err := tx.Exec(ctx, `UPDATE items SET purchase_price = $2::numeric WHERE code = $1 AND purchase_price = 0`, code, price); err != nil {
					return err
				}
			}
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM suppliers`).Scan(&n); err != nil || n > 0 {
				return err
			}
			for _, s := range demoSuppliers {
				addr, _ := json.Marshal(map[string]string{"line1": s.line1, "line2": "", "city": s.city, "postalCode": s.pin})
				if _, err := tx.Exec(ctx, `
					INSERT INTO suppliers (id, company_id, code, name, gstin, state_code, address, credit_days, pan)
					VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, NULLIF(substring($5 FROM 3 FOR 10), ''))`,
					newID(), cid, s.code, s.name, s.gstin, s.state, addr, s.creditDays); err != nil {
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
	if added > 0 {
		slog.Info("demo purchase data added", "companies", added)
	}
	return nil
}

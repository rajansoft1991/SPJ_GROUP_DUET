package purchase

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// Goods-purchase withholding, historically labelled 194Q. From 1 April 2026 the Income-tax Act,
// 2025 places it in section 393(1), table item 8(ii). It applies only when the company is marked
// as a buyer whose preceding-year turnover crossed the statutory limit, and not when tax is
// already deductible or collectible on the same sum. The rate is entered by the user. Nothing is
// sent to the income-tax portal.

// SetGoodsPurchaseBuyer records whether this company deducts tax on purchase of goods.
func SetGoodsPurchaseBuyer(ctx context.Context, tx pgx.Tx, company uuid.UUID, on bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO company_tax_settings (company_id, tds_goods_buyer) VALUES ($1, $2)
		ON CONFLICT (company_id) DO UPDATE SET tds_goods_buyer = EXCLUDED.tds_goods_buyer`, company, on)
	return err
}

// RecordBillWithholding stores tax withheld when a draft purchase bill is credited.
// section must be 194Q. rate is a percent the user enters. A blank amount is worked out from
// the base and rate. sellerCollected means the seller already collected tax on this sum.
func RecordBillWithholding(ctx context.Context, tx pgx.Tx, company, bill uuid.UUID, section, rate, base, amount string, sellerCollected bool) error {
	section = strings.TrimSpace(section)
	var status string
	var total int64
	err := tx.QueryRow(ctx, `SELECT status, (total * 100)::bigint FROM purchase_bills
		WHERE id = $1 AND company_id = $2 AND deleted_at IS NULL FOR UPDATE`, bill, company).Scan(&status, &total)
	if err != nil {
		return err
	}
	if status != "draft" {
		return fmt.Errorf("withholding is recorded on a draft bill, before it is credited")
	}
	if section == "" && strings.TrimSpace(amount) == "" && !sellerCollected {
		_, err := tx.Exec(ctx, `UPDATE purchase_bills SET tds_section = NULL, tds_rate = 0, tds_base = 0, tds_amount = 0,
			seller_collected_tax = false WHERE id = $1`, bill)
		return err
	}
	var buyer bool
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT tds_goods_buyer FROM company_tax_settings WHERE company_id = $1), false)`, company).Scan(&buyer); err != nil {
		return err
	}
	if !buyer {
		return fmt.Errorf("this company is not marked as a buyer that deducts tax on purchase of goods")
	}
	if sellerCollected {
		return fmt.Errorf("tax is not deducted on purchase of goods where tax is already deductible or collectible on the same sum")
	}
	if section != "194Q" {
		return fmt.Errorf("purchase-bill withholding uses the purchase-of-goods section")
	}
	rateN, err := tax.ParseFixed(strings.TrimSpace(rate), 2)
	if err != nil || rateN <= 0 || rateN > 3000 {
		return fmt.Errorf("enter the rate in percent")
	}
	baseN, err := tax.ParseFixed(strings.TrimSpace(base), tax.ScaleMoney)
	if err != nil || baseN <= 0 {
		return fmt.Errorf("enter the amount the tax is worked out on")
	}
	amt := int64(0)
	if strings.TrimSpace(amount) != "" {
		amt, err = tax.ParseFixed(strings.TrimSpace(amount), tax.ScaleMoney)
		if err != nil {
			return fmt.Errorf("enter the tax amount")
		}
	} else {
		amt = withholdOn(baseN, rateN)
	}
	if amt <= 0 || amt >= total || amt > baseN {
		return fmt.Errorf("the tax withheld must be above zero and less than the bill total")
	}
	_, err = tx.Exec(ctx, `UPDATE purchase_bills SET tds_section = $2, tds_rate = $3::numeric, tds_base = $4::numeric,
		tds_amount = $5::numeric, seller_collected_tax = false WHERE id = $1`,
		bill, section, tax.FormatFixed(rateN, 2), tax.Money(baseN), tax.Money(amt))
	return err
}

func withholdOn(base, rate int64) int64 {
	v := new(big.Int).Mul(big.NewInt(base), big.NewInt(rate))
	v.Quo(v, big.NewInt(10000))
	p := v.Int64()
	return (p + 50) / 100 * 100
}

func checkBillWithholding(ctx context.Context, tx pgx.Tx, company, bill uuid.UUID) error {
	var section *string
	var tds, total int64
	var collected, buyer bool
	err := tx.QueryRow(ctx, `
		SELECT b.tds_section, (b.tds_amount * 100)::bigint, (b.total * 100)::bigint, b.seller_collected_tax,
		       COALESCE((SELECT s.tds_goods_buyer FROM company_tax_settings s WHERE s.company_id = b.company_id), false)
		  FROM purchase_bills b WHERE b.id = $1 AND b.company_id = $2`, bill, company).
		Scan(&section, &tds, &total, &collected, &buyer)
	if err != nil {
		return err
	}
	if tds == 0 {
		return nil
	}
	if !buyer || collected || section == nil || *section != "194Q" || tds >= total {
		return fmt.Errorf("this bill's withholding is no longer valid")
	}
	return nil
}

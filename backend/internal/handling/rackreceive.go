package handling

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/attach"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Rack Receive (Rajan's screens, 29 Dec 2026): the rake's Rack Details (railway papers, arrival and
// departure, rake and demurrage type, demurrage and wharfage from the CRR, the vendor company and its
// address, the CRR copy) and its Rack Received Products lines.

type rackView struct {
	RefNo           *string            `json:"refNo"`
	SeqNo           string             `json:"seqNo"`
	RakeDate        *string            `json:"rakeDate"`
	DANo            *string            `json:"daNo"`
	DADate          *string            `json:"daDate"`
	RRDate          *string            `json:"rrDate"`
	CRRNo           *string            `json:"crrNo"`
	CRRDate         *string            `json:"crrDate"`
	WagonCount      *int               `json:"wagonCount"`
	RakeTypeID      *uuid.UUID         `json:"rakeTypeId"`
	RakeType        *string            `json:"rakeType"`
	DemurrageTypeID *uuid.UUID         `json:"demurrageTypeId"`
	DemurrageType   *string            `json:"demurrageType"`
	DemurrageHours  string             `json:"demurrageHours"`
	WharfageHours   string             `json:"wharfageHours"`
	DemurrageAmount string             `json:"demurrageAmount"`
	WharfageAmount  string             `json:"wharfageAmount"`
	CustomerAddress string             `json:"customerAddress"`
	CRRFile         *string            `json:"crrFile"`
	Products        []rakeProductView  `json:"products"`
	ProductTotal    rakeProductTotal   `json:"productTotal"`
	AdminCharges    []adminChargeView  `json:"adminCharges"`
	WagonEntries    []wagonEntryView   `json:"wagonEntries"`
	Distributions   []distributionView `json:"distributions"`
	Challans        []challanView      `json:"challans"`
	Totals          rackTotals         `json:"totals"`
}

type rakeProductView struct {
	ID          uuid.UUID  `json:"id"`
	ItemID      uuid.UUID  `json:"itemId"`
	Item        string     `json:"item"`
	MakerID     *uuid.UUID `json:"manufacturerId"`
	Maker       *string    `json:"manufacturer"`
	PackID      *uuid.UUID `json:"packingSizeId"`
	Pack        *string    `json:"pack"`
	Unit        string     `json:"unit"`
	BatchDate   string     `json:"batchDate"`
	Quantity    string     `json:"quantity"`
	AltQuantity *string    `json:"altQuantity"`
	Wagons      int        `json:"wagons"`
	Version     int        `json:"version"`
}

type rakeProductTotal struct {
	Quantity    string `json:"quantity"`
	AltQuantity string `json:"altQuantity"`
	Wagons      int    `json:"wagons"`
}

// fyShort is the Indian financial year of a day as 26-27.
func fyShort(d time.Time) string {
	y := d.Year()
	if d.Month() < time.April {
		y--
	}
	return fmt.Sprintf("%02d-%02d", y%100, (y+1)%100)
}

func loadRack(q *req, tx pgx.Tx, v *jobView) error {
	k := &rackView{Products: []rakeProductView{}}
	var branchCode string
	var rakeDate *time.Time
	var dh, wh, da, wa int64
	if err := tx.QueryRow(q.ctx, `
		SELECT j.ref_no, b.code, j.rake_date, j.da_no, j.da_date::text, j.rr_date::text, j.crr_no, j.crr_date::text, j.wagon_count,
		       j.rake_type_id, rt.name, j.demurrage_type_id, dt.name,
		       (j.demurrage_hours * 100)::bigint, (j.wharfage_hours * 100)::bigint, (j.demurrage_amount * 100)::bigint, (j.wharfage_amount * 100)::bigint,
		       COALESCE(NULLIF(concat_ws(', ', NULLIF(btrim(cu.address->>'line1'), ''), NULLIF(btrim(cu.address->>'line2'), ''), NULLIF(btrim(cu.address->>'city'), ''), NULLIF(btrim(cu.address->>'postalCode'), '')), ''), 'N/A'),
		       f.file_name
		  FROM handling_jobs j JOIN branches b ON b.id = j.branch_id JOIN customers cu ON cu.id = $2
		  LEFT JOIN handling_rake_lookups rt ON rt.id = j.rake_type_id LEFT JOIN handling_rake_lookups dt ON dt.id = j.demurrage_type_id
		  LEFT JOIN handling_job_files f ON f.job_id = j.id AND f.kind = 'crr'
		 WHERE j.id = $1`, v.ID, v.CustomerID).Scan(&k.RefNo, &branchCode, &rakeDate, &k.DANo, &k.DADate, &k.RRDate, &k.CRRNo, &k.CRRDate, &k.WagonCount,
		&k.RakeTypeID, &k.RakeType, &k.DemurrageTypeID, &k.DemurrageType, &dh, &wh, &da, &wa, &k.CustomerAddress, &k.CRRFile); err != nil {
		return err
	}
	day := istDate(v.PlacedAt)
	if rakeDate != nil {
		s := rakeDate.Format("2006-01-02")
		k.RakeDate, day = &s, *rakeDate
	}
	k.SeqNo = fmt.Sprintf("%s/%d/%s", branchCode, v.No, fyShort(day))
	k.DemurrageHours, k.WharfageHours, k.DemurrageAmount, k.WharfageAmount = tax.FormatFixed(dh, 2), tax.FormatFixed(wh, 2), tax.Money(da), tax.Money(wa)
	rows, err := tx.Query(q.ctx, `
		SELECT p.id, p.item_id, it.code || ' ' || it.name, p.manufacturer_id, m.name, p.packing_size_id, s.name, it.unit, p.batch_date::text,
		       (p.quantity * 1000)::bigint, (p.alt_quantity * 1000)::bigint, p.wagons, p.version
		  FROM handling_rake_products p JOIN items it ON it.id = p.item_id
		  LEFT JOIN manufacturers m ON m.id = p.manufacturer_id LEFT JOIN packing_sizes s ON s.id = p.packing_size_id
		 WHERE p.job_id = $1 ORDER BY p.created_at, p.id`, v.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var tq, ta int64
	for rows.Next() {
		var x rakeProductView
		var qty int64
		var alt *int64
		if err := rows.Scan(&x.ID, &x.ItemID, &x.Item, &x.MakerID, &x.Maker, &x.PackID, &x.Pack, &x.Unit, &x.BatchDate, &qty, &alt, &x.Wagons, &x.Version); err != nil {
			return err
		}
		x.Quantity = q3(qty)
		tq += qty
		if alt != nil {
			s := q3(*alt)
			x.AltQuantity, ta = &s, ta+*alt
		}
		k.ProductTotal.Wagons += x.Wagons
		k.Products = append(k.Products, x)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	k.ProductTotal.Quantity, k.ProductTotal.AltQuantity = q3(tq), q3(ta)
	if err := loadPopups(q, tx, k, v.ID); err != nil {
		return err
	}
	v.Rack = k
	return nil
}

// nextRefNo is the company's next Rack Receive Reference No (RR and 8 digits; a demo default
// pending Rajan's approval).
func nextRefNo(q *req, tx pgx.Tx) (string, error) {
	var n int64
	if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substr(ref_no, 3)::bigint), 0) + 1 FROM handling_jobs WHERE company_id = $1 AND ref_no IS NOT NULL`, q.company).Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("RR%08d", n), nil
}

// contractFor is the vendor's active contract at a branch whose rates cover a day: Rajan's screen
// picks the vendor company, and the rake bills at the contract then in force.
func contractFor(q *req, tx pgx.Tx, branch, customer uuid.UUID, day time.Time) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(q.ctx, `
		SELECT id FROM handling_contracts
		 WHERE branch_id = $1 AND customer_id = $2 AND is_active AND valid_from <= $3 AND (valid_to IS NULL OR valid_to >= $3)
		 ORDER BY valid_from DESC LIMIT 1`, branch, customer, day).Scan(&id)
	if err == pgx.ErrNoRows {
		return id, fieldErrors{"customerId": "This company has no active H&T contract at the branch for the rake's day; add one under H&T setup."}
	}
	return id, err
}

func optDate(s string, f fieldErrors, field string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	d, err := time.Parse("2006-01-02", s)
	if err != nil || d.After(istDate(time.Now())) {
		f[field] = "Give a date that is not in the future."
		return nil
	}
	return &d
}

func rackText(s string, max int, f fieldErrors, field, msg string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if len([]rune(s)) > max {
		f[field] = msg
	}
	return &s
}

func fixed(s string, scale int, f fieldErrors, field string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	v, err := tax.ParseFixed(s, scale)
	if err != nil || v < 0 {
		f[field] = fmt.Sprintf("Give a number of 0 or more with up to %d decimals.", scale)
	}
	return v
}

// setRack saves the rake's Rack Details while it is open. Departure goes through Release, so its
// checks stay in one place; arrival may move only before any work is entered after the new time.
func (h *Handler) setRack(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Version                                                        int
		SiteID, CustomerID, RRNo, RakeDate, DANo, DADate, RRDate       string
		CRRNo, CRRDate, RakeTypeID, DemurrageTypeID                    string
		DemurrageHours, WharfageHours, DemurrageAmount, WharfageAmount string
		PlacedAt                                                       time.Time
		WagonCount                                                     *int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	rr := strings.TrimSpace(in.RRNo)
	if rr == "" || len([]rune(rr)) > 40 {
		f["rrNo"] = "Give the railway receipt (RR) number."
	}
	if in.PlacedAt.IsZero() || in.PlacedAt.After(time.Now().Add(5*time.Minute)) {
		f["placedAt"] = "Give when the rake arrived at the siding; not in the future."
	}
	rakeDate := optDate(in.RakeDate, f, "rakeDate")
	daNo := rackText(in.DANo, 40, f, "daNo", "Use up to 40 characters.")
	daDate := optDate(in.DADate, f, "daDate")
	rrDate := optDate(in.RRDate, f, "rrDate")
	crrNo := rackText(in.CRRNo, 40, f, "crrNo", "Use up to 40 characters.")
	crrDate := optDate(in.CRRDate, f, "crrDate")
	if in.WagonCount != nil && (*in.WagonCount < 1 || *in.WagonCount > 99) {
		f["wagonCount"] = "Give 1 to 99 wagons."
	}
	dh, wh := fixed(in.DemurrageHours, 2, f, "demurrageHours"), fixed(in.WharfageHours, 2, f, "wharfageHours")
	da, wa := fixed(in.DemurrageAmount, 2, f, "demurrageAmount"), fixed(in.WharfageAmount, 2, f, "wharfageAmount")
	lookup := func(s, field string) *uuid.UUID {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		u, err := uuid.Parse(s)
		if err != nil {
			f[field] = "Choose from the list."
			return nil
		}
		return &u
	}
	rakeType, demType := lookup(in.RakeTypeID, "rakeTypeId"), lookup(in.DemurrageTypeID, "demurrageTypeId")
	site, err := uuid.Parse(in.SiteID)
	if err != nil {
		f["siteId"] = "Choose the rake point."
	}
	customer, err := uuid.Parse(in.CustomerID)
	if err != nil {
		f["customerId"] = "Choose the company whose goods the rake carries."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		branch, _, err := lockJob(q, tx, id, ResJob, authz.Edit)
		if err != nil {
			return err
		}
		var version int
		var released *time.Time
		var contract, oldCustomer uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT j.version, j.released_at, j.contract_id, c.customer_id FROM handling_jobs j JOIN handling_contracts c ON c.id = j.contract_id WHERE j.id = $1`, id).
			Scan(&version, &released, &contract, &oldCustomer); err != nil {
			return err
		}
		if in.Version != 0 && in.Version != version {
			return problem(http.StatusConflict, "stale", "Someone changed this rake meanwhile; reload it and enter again.")
		}
		if released != nil && in.PlacedAt.After(*released) {
			return fieldErrors{"placedAt": "Arrival must be before the departure."}
		}
		var first *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT min(d) FROM (SELECT work_date AS d FROM handling_unloads WHERE job_id = $1 UNION ALL SELECT load_date FROM handling_loads WHERE job_id = $1) x`, id).Scan(&first); err != nil {
			return err
		}
		if first != nil && istDate(in.PlacedAt).After(*first) {
			return fieldErrors{"placedAt": "Work is entered on " + first.Format("02/01/2006") + ", before this arrival; give the arrival on or before it."}
		}
		var sb uuid.UUID
		var kind string
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind, is_active FROM handling_sites WHERE id = $1`, site).Scan(&sb, &kind, &active); err != nil || sb != branch || !active || kind != "rake_point" {
			return fieldErrors{"siteId": "Choose an active rake point of the rake's branch."}
		}
		for field, l := range map[string]*uuid.UUID{"rake_type": rakeType, "demurrage_type": demType} {
			if l == nil {
				continue
			}
			var ok bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_rake_lookups WHERE id = $1 AND company_id = $2 AND kind = $3 AND is_active)`, *l, q.company, field).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				if field == "rake_type" {
					return fieldErrors{"rakeTypeId": "Choose an active rake type."}
				}
				return fieldErrors{"demurrageTypeId": "Choose an active demurrage type."}
			}
		}
		if in.WagonCount != nil {
			var used int
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(sum(wagons), 0) FROM handling_rake_products WHERE job_id = $1`, id).Scan(&used); err != nil {
				return err
			}
			if used > *in.WagonCount {
				return fieldErrors{"wagonCount": fmt.Sprintf("The product lines already count %d wagons.", used)}
			}
		}
		// The vendor company decides the contract; a new company, or a day the old contract no longer
		// covers, takes the company's contract in force that day. Rates freeze only at closing.
		day := istDate(in.PlacedAt)
		var from time.Time
		var to *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT valid_from, valid_to FROM handling_contracts WHERE id = $1`, contract).Scan(&from, &to); err != nil {
			return err
		}
		if customer != oldCustomer || day.Before(from) || (to != nil && day.After(*to)) {
			if contract, err = contractFor(q, tx, branch, customer, day); err != nil {
				return err
			}
		}
		var ref *string
		if err := tx.QueryRow(q.ctx, `SELECT ref_no FROM handling_jobs WHERE id = $1`, id).Scan(&ref); err != nil {
			return err
		}
		if ref == nil {
			n, err := nextRefNo(q, tx)
			if err != nil {
				return err
			}
			ref = &n
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE handling_jobs SET site_id = $2, contract_id = $3, rr_no = $4, placed_at = $5, rake_date = $6, da_no = $7, da_date = $8, rr_date = $9,
			       crr_no = $10, crr_date = $11, wagon_count = $12, rake_type_id = $13, demurrage_type_id = $14,
			       demurrage_hours = $15::numeric, wharfage_hours = $16::numeric, demurrage_amount = $17::numeric, wharfage_amount = $18::numeric,
			       ref_no = $19, version = version + 1
			 WHERE id = $1`, id, site, contract, rr, in.PlacedAt, rakeDate, daNo, daDate, rrDate, crrNo, crrDate, in.WagonCount, rakeType, demType,
			tax.FormatFixed(dh, 2), tax.FormatFixed(wh, 2), tax.Money(da), tax.Money(wa), *ref); err != nil {
			return err
		}
		q.audit(tx, "rack_details_saved", "handling_job", id.String(), map[string]any{"rr": rr, "da": daNo, "crr": crrNo})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type productIn struct {
	ItemID, ManufacturerID, PackingSizeID, BatchDate, Quantity string
	Wagons                                                     int
	Version                                                    int
}

// checkProduct validates a product line and works out its alternate quantity (MT): packs x the
// pack's weight, when the pack is weighed in a unit of mass.
func checkProduct(q *req, tx pgx.Tx, job uuid.UUID, line *uuid.UUID, in productIn) (item uuid.UUID, maker, pack *uuid.UUID, batch time.Time, qty int64, alt *string, err error) {
	f := fieldErrors{}
	item, e := uuid.Parse(in.ItemID)
	if e != nil {
		f["itemId"] = "Choose the product."
	}
	opt := func(s, field string) *uuid.UUID {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		u, e := uuid.Parse(s)
		if e != nil {
			f[field] = "Choose from the list."
			return nil
		}
		return &u
	}
	maker, pack = opt(in.ManufacturerID, "manufacturerId"), opt(in.PackingSizeID, "packingSizeId")
	batch, e = time.Parse("2006-01-02", strings.TrimSpace(in.BatchDate))
	if e != nil || batch.After(istDate(time.Now())) {
		f["batchDate"] = "Give the batch date; not in the future."
	}
	qty, e = tax.ParseFixed(strings.TrimSpace(in.Quantity), tax.ScaleQty)
	if e != nil || qty <= 0 {
		f["quantity"] = "Give a quantity above 0 with up to 3 decimals."
	}
	if in.Wagons < 0 || in.Wagons > 99 {
		f["wagons"] = "Give 0 to 99 wagons."
	}
	if len(f) > 0 {
		err = f
		return
	}
	var active bool
	if e := tx.QueryRow(q.ctx, `SELECT is_active FROM items WHERE id = $1 AND company_id = $2`, item, q.company).Scan(&active); e != nil || !active {
		err = fieldErrors{"itemId": "Choose an active product of this company."}
		return
	}
	var problemText *string
	if e := tx.QueryRow(q.ctx, `SELECT d24_line_maker_problem($1, $2, $3)`, item, maker, pack).Scan(&problemText); e != nil {
		err = e
		return
	}
	if problemText != nil {
		err = fieldErrors{"manufacturerId": *problemText}
		return
	}
	var count *int
	var others int
	if e := tx.QueryRow(q.ctx, `SELECT wagon_count, (SELECT COALESCE(sum(wagons), 0) FROM handling_rake_products WHERE job_id = $1 AND id IS DISTINCT FROM $2) FROM handling_jobs WHERE id = $1`, job, line).Scan(&count, &others); e != nil {
		err = e
		return
	}
	if count != nil && others+in.Wagons > *count {
		err = fieldErrors{"wagons": fmt.Sprintf("The rake has %d wagons and other lines already count %d.", *count, others)}
		return
	}
	if pack != nil {
		// MT = packs x pack quantity x the pack unit's kilograms / 1000, to 3 decimals.
		if e := tx.QueryRow(q.ctx, `
			SELECT round($2::numeric * s.quantity * u.base_factor / 1000, 3)::text
			  FROM packing_sizes s JOIN companies c ON c.id = $3
			  JOIN units_of_measure u ON u.group_id = c.group_id AND u.code = s.unit_code AND u.dimension = 'mass'
			 WHERE s.id = $1`, *pack, q3(qty), q.company).Scan(&alt); e != nil && e != pgx.ErrNoRows {
			err = e
			return
		}
	}
	return
}

func (h *Handler) addRakeProduct(w http.ResponseWriter, r *http.Request) {
	h.saveRakeProduct(w, r, nil)
}

func (h *Handler) editRakeProduct(w http.ResponseWriter, r *http.Request) {
	line, err := uuid.Parse(chi.URLParam(r, "lineID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	h.saveRakeProduct(w, r, &line)
}

func (h *Handler) saveRakeProduct(w http.ResponseWriter, r *http.Request, line *uuid.UUID) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in productIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var saved uuid.UUID
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
			return err
		}
		item, maker, pack, batch, qty, alt, err := checkProduct(q, tx, id, line, in)
		if err != nil {
			return err
		}
		if line == nil {
			if err := tx.QueryRow(q.ctx, `INSERT INTO handling_rake_products (company_id, job_id, item_id, manufacturer_id, packing_size_id, batch_date, quantity, alt_quantity, wagons, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9, $10) RETURNING id`,
				q.company, id, item, maker, pack, batch, q3(qty), alt, in.Wagons, q.p.UserID).Scan(&saved); err != nil {
				return err
			}
			q.audit(tx, "rake_product_added", "handling_job", id.String(), map[string]any{"line": saved, "qty": q3(qty)})
		} else {
			var oldItem, oldPack *uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT item_id, packing_size_id FROM handling_rake_products WHERE id = $1`, *line).Scan(&oldItem, &oldPack); err != nil {
				return err
			}
			if *oldItem != item || (oldPack == nil) != (pack == nil) || (oldPack != nil && pack != nil && *oldPack != *pack) {
				if err := lineInUse(q, tx, *line); err != nil {
					return err
				}
			}
			tag, err := tx.Exec(q.ctx, `UPDATE handling_rake_products SET item_id = $3, manufacturer_id = $4, packing_size_id = $5, batch_date = $6,
				quantity = $7::numeric, alt_quantity = $8::numeric, wagons = $9, version = version + 1
				 WHERE id = $1 AND job_id = $2 AND ($10 = 0 OR version = $10)`, *line, id, item, maker, pack, batch, q3(qty), alt, in.Wagons, in.Version)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return problem(http.StatusConflict, "stale", "This line was changed or removed meanwhile; reload the rake.")
			}
			saved = *line
			q.audit(tx, "rake_product_changed", "handling_job", id.String(), map[string]any{"line": saved, "qty": q3(qty)})
		}
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	status := http.StatusOK
	if line == nil {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, map[string]any{"id": saved})
}

func (h *Handler) deleteRakeProduct(w http.ResponseWriter, r *http.Request) {
	id, err1 := uuid.Parse(chi.URLParam(r, "jobID"))
	line, err2 := uuid.Parse(chi.URLParam(r, "lineID"))
	if err1 != nil || err2 != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	err := h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
			return err
		}
		if err := lineInUse(q, tx, line); err != nil {
			return err
		}
		tag, err := tx.Exec(q.ctx, `DELETE FROM handling_rake_products WHERE id = $1 AND job_id = $2`, line, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		q.audit(tx, "rake_product_removed", "handling_job", id.String(), map[string]any{"line": line})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// uploadCRR keeps the rake's CRR copy: one PDF of up to 100 KB, replacing any earlier copy.
func (h *Handler) uploadCRR(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, attach.MaxBytes+1))
	if err != nil {
		reply(w, r, fieldErrors{"file": "The file could not be read."})
		return
	}
	name := attach.SafeName(r.URL.Query().Get("filename"))
	kind, msg := attach.Kind(name, body)
	if msg == "" && kind != "application/pdf" {
		msg = "Attach the CRR copy as a PDF."
	}
	if msg != "" {
		reply(w, r, fieldErrors{"file": msg})
		return
	}
	q := begin(r)
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		if _, _, err := lockJob(q, tx, id, ResJob, authz.Edit); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_job_files (job_id, company_id, kind, file_name, content_type, body, uploaded_by)
			VALUES ($1, $2, 'crr', $3, $4, $5, $6)
			ON CONFLICT (job_id, kind) DO UPDATE SET file_name = EXCLUDED.file_name, body = EXCLUDED.body, uploaded_by = EXCLUDED.uploaded_by, uploaded_at = now()`,
			id, q.company, name, kind, body, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "crr_copy_attached", "handling_job", id.String(), map[string]any{"file": name, "bytes": len(body)})
		return touch(q, tx, id)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) downloadCRR(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var name, kind string
	var body []byte
	err = h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM handling_jobs WHERE id = $1`, id).Scan(&branch); err != nil {
			return err
		}
		if !q.branchAllowed(ResJob, authz.View, branch) {
			return errNoAccess
		}
		return tx.QueryRow(q.ctx, `SELECT file_name, content_type, body FROM handling_job_files WHERE job_id = $1 AND kind = 'crr'`, id).Scan(&name, &kind, &body)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// createRakeLookup adds a rake type or demurrage type to the company's lists.
func (h *Handler) createRakeLookup(w http.ResponseWriter, r *http.Request) {
	var in struct{ Kind, Name string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	if in.Kind != "rake_type" && in.Kind != "demurrage_type" {
		f["kind"] = "Choose rake type or demurrage type."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 60 {
		f["name"] = "Give a name of up to 60 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var id uuid.UUID
	err := h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_rake_lookups (company_id, kind, name, created_by) VALUES ($1, $2, $3, $4) RETURNING id`,
			q.company, in.Kind, name, q.p.UserID).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "rake_lookup_created", "handling_rake_lookup", id.String(), map[string]any{"kind": in.Kind, "name": name})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// lineInUse refuses removing a product line, or changing its product or pack, once a wagon entry,
// distribution or challan names it.
func lineInUse(q *req, tx pgx.Tx, line uuid.UUID) error {
	var used bool
	if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_wagons WHERE product_id = $1) OR EXISTS (SELECT 1 FROM handling_distributions WHERE product_id = $1)
		OR EXISTS (SELECT 1 FROM handling_challans WHERE product_id = $1)`, line).Scan(&used); err != nil {
		return err
	}
	if used {
		return problem(http.StatusConflict, "line_in_use", "Wagon entries, distribution or challans use this product line; change those first.")
	}
	return nil
}

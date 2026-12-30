package masters

// GEO-01: preview and apply of the India geography package, over HTTP for the group screens and
// from the command line for the full package.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

func (h *Handler) geographyRoutes(r chi.Router) {
	r.Route("/geography/imports", func(r chi.Router) {
		r.Use(need(ResGeography))
		r.Get("/", h.geoImportList)
		r.Post("/", h.geoImportPreview)
		r.Get("/{importID}", h.geoImportGet)
		r.Post("/{importID}/apply", h.geoImportApply)
	})
}

// GeoImport is one preview or apply as the screens show it.
type GeoImport struct {
	ID        uuid.UUID  `json:"id"`
	Package   string     `json:"package"`
	SHA256    string     `json:"sha256"`
	Status    string     `json:"status"`
	Summary   GeoSummary `json:"summary"`
	RowsTotal int        `json:"rowsTotal"`
	RowsDone  int        `json:"rowsDone"`
	CreatedAt time.Time  `json:"createdAt"`
	CreatedBy *string    `json:"createdBy"`
	AppliedAt *time.Time `json:"appliedAt"`
	AppliedBy *string    `json:"appliedBy"`
}

const geoImportSelect = `SELECT i.id, i.package_name, i.package_sha256, i.status, i.summary, i.rows_total, i.rows_done,
	i.created_at, cu.full_name, i.applied_at, au.full_name
	FROM geography_imports i LEFT JOIN users cu ON cu.id = i.created_by LEFT JOIN users au ON au.id = i.applied_by`

func scanGeoImport(row pgx.Row) (GeoImport, error) {
	var g GeoImport
	var summary []byte
	err := row.Scan(&g.ID, &g.Package, &g.SHA256, &g.Status, &summary, &g.RowsTotal, &g.RowsDone, &g.CreatedAt, &g.CreatedBy, &g.AppliedAt, &g.AppliedBy)
	if err == nil {
		err = json.Unmarshal(summary, &g.Summary)
	}
	if err == nil {
		splitAppliedCounts(&g.Summary)
	}
	return g, err
}

// geoCanApply: preview and apply both add and change geography, so both rights are needed at the group.
func (q *req) geoCanApply(tx pgx.Tx) error {
	can, err := q.refRights(tx, ResGeography)
	if err != nil {
		return err
	}
	if !can.Create || !can.Edit {
		return forbidden("Preview and apply of the India geography package need Create and Edit on Geography, given at the group itself.")
	}
	return nil
}

func (h *Handler) geoImportList(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	list := []GeoImport{}
	var canApply bool
	err := h.tx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, geoImportSelect+` WHERE i.group_id = $1 ORDER BY i.created_at DESC LIMIT 20`, q.group)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			g, err := scanGeoImport(rows)
			if err != nil {
				return err
			}
			list = append(list, g)
		}
		canApply = q.geoCanApply(tx) == nil
		return rows.Err()
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"imports": list, "canApply": canApply})
}

func (h *Handler) geoImportGet(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "importID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This import was not found.")
		return
	}
	q := begin(r)
	var g GeoImport
	err = h.tx(q, func(tx pgx.Tx) error {
		var err error
		g, err = scanGeoImport(tx.QueryRow(q.ctx, geoImportSelect+` WHERE i.group_id = $1 AND i.id = $2`, q.group, id))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This import was not found.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, g)
}

// geoImportPreview takes the package ZIP (multipart field "package"), stages every row with its
// decision and writes nothing to the masters.
func (h *Handler) geoImportPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, geoMaxUpload)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "bad_request", "Send the package ZIP in the field \"package\" (up to 512 MB). For the full package use the api -geography-preview command.")
		return
	}
	file, hdr, err := r.FormFile("package")
	if err != nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"package": "Choose the package ZIP."})
		return
	}
	defer file.Close()
	tmp, err := os.CreateTemp("", "spj-geo-*.zip")
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	defer os.Remove(tmp.Name())
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, hash), file)
	tmp.Close()
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "bad_request", "The upload was cut off or is larger than 512 MB.")
		return
	}
	f, err := os.Open(tmp.Name())
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	defer f.Close()
	src, _, err := openGeoZip(f, size)
	if err != nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"package": err.Error()})
		return
	}
	q := begin(r)
	var out GeoImport
	err = h.tx(q, func(tx pgx.Tx) error {
		if err := q.geoCanApply(tx); err != nil {
			return err
		}
		id, err := stageImport(q.ctx, tx, q.group, &q.p.UserID, hdr.Filename, hex.EncodeToString(hash.Sum(nil)), src)
		if err != nil {
			return err
		}
		q.auditGeo(tx, "previewed", id.String(), map[string]any{"package": hdr.Filename})
		out, err = scanGeoImport(tx.QueryRow(q.ctx, geoImportSelect+` WHERE i.id = $1`, id))
		return err
	})
	geoReply(w, r, err, out, http.StatusCreated)
}

func (h *Handler) geoImportApply(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "importID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This import was not found.")
		return
	}
	q := begin(r)
	if err := h.tx(q, func(tx pgx.Tx) error { return q.geoCanApply(tx) }); err != nil {
		geoReply(w, r, err, GeoImport{}, http.StatusOK)
		return
	}
	var body struct {
		SHA256 string `json:"sha256"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.SHA256) != 64 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"sha256": "Send the SHA-256 of the previewed package."})
		return
	}
	var out GeoImport
	err = h.tx(q, func(tx pgx.Tx) error {
		if err := q.geoCanApply(tx); err != nil {
			return err
		}
		var sum string
		if err := tx.QueryRow(q.ctx, `SELECT package_sha256 FROM geography_imports WHERE id = $1 AND group_id = $2`, id, q.group).Scan(&sum); err != nil {
			return err
		}
		if sum != body.SHA256 {
			return &httpx.Problem{Status: http.StatusConflict, Code: "package_mismatch", Message: "This apply does not match the reviewed package and group."}
		}
		return nil
	})
	if err == nil {
		// Each batch is its own transaction, so an interrupted apply keeps what it finished.
		err = applyImport(q.ctx, h.pool, q.companies, q.group, &q.p.UserID, id, q.company, httpx.ClientIP(r), r.UserAgent(), 0)
	}
	if err == nil {
		err = h.tx(q, func(tx pgx.Tx) error {
			var err error
			out, err = scanGeoImport(tx.QueryRow(q.ctx, geoImportSelect+` WHERE i.group_id = $1 AND i.id = $2`, q.group, id))
			return err
		})
	}
	geoReply(w, r, err, out, http.StatusOK)
}

func geoReply(w http.ResponseWriter, r *http.Request, err error, out GeoImport, status int) {
	var p *httpx.Problem
	var bad geoBad
	switch {
	case err == nil:
		httpx.JSON(w, status, out)
	case errors.As(err, &p):
		httpx.Fail(w, p.Status, p.Code, p.Message)
	case errors.As(err, &bad):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"package": bad.Error()})
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Fail(w, http.StatusNotFound, "not_found", "This import was not found.")
	default:
		httpx.Internal(w, r, err)
	}
}

type geoBad struct{ msg string }

func (b geoBad) Error() string { return b.msg }

func (q *req) auditGeo(tx pgx.Tx, action, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "master.geography_import_" + action,
		Entity: "geography_import", EntityID: id, IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

// stageImport decides every row and stores the preview. An open preview of the same package is
// returned again instead of a second one.
func stageImport(ctx context.Context, tx pgx.Tx, group uuid.UUID, user *uuid.UUID, name, sum string, src *geoSource) (uuid.UUID, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('geo-import-' || $1::text))`, group); err != nil {
		return uuid.Nil, err
	}
	var open uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM geography_imports WHERE group_id = $1 AND package_sha256 = $2 AND status IN ('PREVIEWED', 'APPLYING')`, group, sum).Scan(&open)
	if err == nil {
		return open, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	live, err := loadGeoLive(ctx, tx, group)
	if err != nil {
		return uuid.Nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO geography_imports (id, group_id, package_name, package_sha256, status, summary, rows_total, created_by)
		VALUES ($1, $2, $3, $4, 'PREVIEWED', '{}', 0, $5)`, id, group, name, sum, user); err != nil {
		return uuid.Nil, err
	}
	batch := &pgx.Batch{}
	flush := func() error {
		if batch.Len() == 0 {
			return nil
		}
		br := tx.SendBatch(ctx, batch)
		for i := 0; i < batch.Len(); i++ {
			if _, err := br.Exec(); err != nil {
				br.Close()
				return err
			}
		}
		batch = &pgx.Batch{}
		return br.Close()
	}
	summary, err := planPackage(src, live, func(seq int, r geoRow, action, reason string, m map[string]string) error {
		meta, _ := json.Marshal(map[string]any{"m": m, "file": r.File, "line": r.Line})
		var parent *string
		if r.Parent != "" {
			parent = &r.Parent
		}
		var st *string
		if s := r.State; s != "" {
			st = &s
		}
		code, rowName := r.Code, r.Name
		if code == "" {
			code = "?"
		}
		if rowName == "" {
			rowName = "?"
		}
		batch.Queue(`INSERT INTO geography_import_rows (import_id, seq, catalogue, state_code, code, name, parent_code, meta, action, reason)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, ''))`, id, seq, r.Catalogue, st, code, rowName, parent, meta, action, reason)
		if batch.Len() >= geoBatch {
			return flush()
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, geoBad{err.Error()}
	}
	if err := flush(); err != nil {
		return uuid.Nil, err
	}
	if summary.Rows == 0 {
		return uuid.Nil, geoBad{"The package has no geography rows."}
	}
	b, _ := json.Marshal(summary)
	_, err = tx.Exec(ctx, `UPDATE geography_imports SET summary = $2, rows_total = $3 WHERE id = $1`, id, b, summary.Rows)
	return id, err
}

// applyImport writes the staged rows in batches. stopAfter, when above zero, stops after that many
// batches (tests of an interrupted apply). A finished import returns at once.
func applyImport(ctx context.Context, pool *pgxpool.Pool, companies []uuid.UUID, group uuid.UUID, user *uuid.UUID, id uuid.UUID, company uuid.UUID,
	ip, agent string, stopAfter int) error {
	batches := 0
	for {
		done := false
		err := db.InCompanyTx(ctx, pool, derefID(user), companies, nil, func(tx pgx.Tx) error {
			var status string
			if err := tx.QueryRow(ctx, `SELECT status FROM geography_imports WHERE id = $1 AND group_id = $2 FOR UPDATE`, id, group).Scan(&status); err != nil {
				return err
			}
			switch status {
			case "APPLIED":
				done = true
				return nil
			case "PREVIEWED", "APPLYING":
			default:
				return &httpx.Problem{Status: http.StatusConflict, Code: "refused", Message: "This import was refused. Preview the package again."}
			}
			if _, err := tx.Exec(ctx, `UPDATE geography_imports SET status = 'APPLYING', updated_at = now() WHERE id = $1`, id); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT seq, catalogue, code, name, COALESCE(parent_code, ''), meta, action FROM geography_import_rows
				WHERE import_id = $1 AND NOT applied ORDER BY seq LIMIT $2`, id, geoBatch)
			if err != nil {
				return err
			}
			type staged struct {
				seq                  int
				cat, code, name, par string
				meta                 []byte
				action               string
			}
			var list []staged
			for rows.Next() {
				var s staged
				if err := rows.Scan(&s.seq, &s.cat, &s.code, &s.name, &s.par, &s.meta, &s.action); err != nil {
					rows.Close()
					return err
				}
				list = append(list, s)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			added, enriched, conflicts := 0, 0, 0
			var writes []geoPending
			for _, s := range list {
				if s.action != "ADD" && s.action != "ENRICH" {
					continue
				}
				var meta struct {
					M map[string]string `json:"m"`
				}
				_ = json.Unmarshal(s.meta, &meta)
				writes = append(writes, geoPending{s.seq, s.cat, s.code, s.name, s.par, s.action, meta.M})
			}
			var slow, adds []geoPending
			for _, p := range writes {
				if p.action == "ADD" {
					adds = append(adds, p)
				} else {
					slow = append(slow, p)
				}
			}
			copied, rest, err := copyNewRows(ctx, tx, group, user, adds)
			if err != nil {
				return err
			}
			added += copied
			slow = append(slow, rest...)
			for _, p := range slow {
				ok, why, err := applyRow(ctx, tx, group, user, p.cat, p.code, p.name, p.parent, p.meta, p.action)
				if err != nil {
					return err
				}
				if !ok {
					conflicts++
					if _, err := tx.Exec(ctx, `UPDATE geography_import_rows SET action = 'CONFLICT', reason = $3, applied = true WHERE import_id = $1 AND seq = $2`, id, p.seq, why); err != nil {
						return err
					}
					continue
				}
				if p.action == "ADD" {
					added++
				} else {
					enriched++
				}
			}
			seqs := make([]int32, len(list))
			for i, s := range list {
				seqs[i] = int32(s.seq)
			}
			if _, err := tx.Exec(ctx, `UPDATE geography_import_rows SET applied = true WHERE import_id = $1 AND seq = ANY($2) AND NOT applied`, id, seqs); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE geography_imports SET rows_done = rows_done + $2, updated_at = now() WHERE id = $1`, id, len(list)); err != nil {
				return err
			}
			if len(list) < geoBatch {
				done = true
				if err := recordApplied(ctx, tx, id); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE geography_imports SET status = 'APPLIED', applied_by = $2, applied_at = now() WHERE id = $1`, id, user); err != nil {
					return err
				}
				var companyID *uuid.UUID
				if company != uuid.Nil {
					companyID = &company
				}
				audit.Write(ctx, tx, audit.Entry{UserID: user, CompanyID: companyID, Action: "master.geography_import_applied", Entity: "geography_import",
					EntityID: id.String(), IP: ip, UserAgent: agent, Details: map[string]any{"group": group}})
			} else if added+enriched+conflicts > 0 {
				audit.Write(ctx, tx, audit.Entry{UserID: user, CompanyID: nilIfNil(company), Action: "master.geography_import_batch", Entity: "geography_import",
					EntityID: id.String(), IP: ip, UserAgent: agent, Details: map[string]any{"added": added, "enriched": enriched, "conflicts": conflicts}})
			}
			return nil
		})
		if err != nil {
			return err
		}
		batches++
		if done {
			return nil
		}
		if stopAfter > 0 && batches >= stopAfter {
			return errGeoStopped
		}
	}
}

var errGeoStopped = errors.New("stopped")

func aliasArg(s string) []string {
	a := splitAliases(s)
	if len(a) == 0 {
		return nil
	}
	return a
}

// recordApplied stores the counts apply actually wrote, from the staged rows.
func recordApplied(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT summary FROM geography_imports WHERE id = $1`, id).Scan(&raw); err != nil {
		return err
	}
	var sum GeoSummary
	if err := json.Unmarshal(raw, &sum); err != nil {
		return err
	}
	var added, kept, skipped int
	if err := tx.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE action = 'ADD'),
		count(*) FILTER (WHERE action IN ('EXISTING', 'ENRICH')),
		count(*) FILTER (WHERE action = 'CONFLICT')
		FROM geography_import_rows WHERE import_id = $1`, id).Scan(&added, &kept, &skipped); err != nil {
		return err
	}
	sum.Applied = &GeoApplied{
		Added: added, ExistingEnriched: kept,
		SkippedConflict: skipped + sum.Review, SkippedConflicts: skipped, SkippedReview: sum.Review,
	}
	b, err := json.Marshal(sum)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE geography_imports SET summary = $2 WHERE id = $1`, id, b)
	return err
}

func derefID(u *uuid.UUID) uuid.UUID {
	if u == nil {
		return uuid.Nil
	}
	return *u
}

func nilIfNil(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

type geoPending struct {
	seq                             int
	cat, code, name, parent, action string
	meta                            map[string]string
}

// copyNewRows inserts ADD rows that are still new, and returns the rows that need the row-by-row
// check. Each copied row is audited, the same as applyRow.
func copyNewRows(ctx context.Context, tx pgx.Tx, group uuid.UUID, user *uuid.UUID, adds []geoPending) (int, []geoPending, error) {
	if len(adds) == 0 {
		return 0, nil, nil
	}
	parents := map[string]uuid.UUID{}
	active := map[string]bool{}
	existing := map[string]bool{}
	names := map[string]bool{}
	var cats, codes, rowNames []string
	for _, p := range adds {
		cats = append(cats, p.cat)
		codes = append(codes, p.code)
		rowNames = append(rowNames, strings.ToLower(p.name))
		if c, ok := refByCat(p.cat); ok && c.ParentRequired {
			cats = append(cats, c.Parent)
			codes = append(codes, p.parent)
		}
	}
	rows, err := tx.Query(ctx, `SELECT catalogue, upper(code), id, is_active FROM reference_entries
		WHERE group_id = $1 AND deleted_at IS NULL AND catalogue = ANY($2) AND upper(code) = ANY($3)`, group, cats, codes)
	if err != nil {
		return 0, nil, err
	}
	for rows.Next() {
		var cat, code string
		var id uuid.UUID
		var on bool
		if err := rows.Scan(&cat, &code, &id, &on); err != nil {
			rows.Close()
			return 0, nil, err
		}
		parents[cat+"|"+code] = id
		active[cat+"|"+code] = on
		existing[cat+"|"+code] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}
	nrows, err := tx.Query(ctx, `SELECT e.catalogue, upper(e.code), COALESCE(upper(p.code), ''), lower(e.name), COALESCE(e.source_id, ''), COALESCE(e.lgd_code, ''), COALESCE(e.record_type, '')
		FROM reference_entries e
		LEFT JOIN reference_entries p ON p.id = e.parent_id
		WHERE e.group_id = $1 AND e.deleted_at IS NULL AND e.catalogue = ANY($2) AND lower(e.name) = ANY($3)`, group, cats, rowNames)
	if err != nil {
		return 0, nil, err
	}
	nameIDs := map[string][]string{}
	for nrows.Next() {
		var cat, code, parent, name, sourceID, lgd, recordType string
		if err := nrows.Scan(&cat, &code, &parent, &name, &sourceID, &lgd, &recordType); err != nil {
			nrows.Close()
			return 0, nil, err
		}
		key := cat + "|" + parent + "|" + name
		names[key] = true
		nameIDs[key] = append(nameIDs[key], sourceIdentity(cat, code, sourceID, lgd, recordType))
	}
	nrows.Close()
	shorts := map[string]bool{}
	lgds := map[string]bool{}
	var shortList, lgdList []string
	for _, p := range adds {
		if p.meta["short_code"] != "" {
			shortList = append(shortList, p.meta["short_code"])
		}
		if p.meta["lgd_code"] != "" {
			lgdList = append(lgdList, p.meta["lgd_code"])
		}
	}
	if len(shortList) > 0 {
		srows, err := tx.Query(ctx, `SELECT short_code FROM reference_entries WHERE group_id = $1 AND deleted_at IS NULL AND short_code = ANY($2)`, group, shortList)
		if err != nil {
			return 0, nil, err
		}
		for srows.Next() {
			var s string
			if err := srows.Scan(&s); err != nil {
				srows.Close()
				return 0, nil, err
			}
			shorts[s] = true
		}
		srows.Close()
	}
	if len(lgdList) > 0 {
		lrows, err := tx.Query(ctx, `SELECT catalogue, COALESCE(record_type, ''), lgd_code FROM reference_entries WHERE group_id = $1 AND deleted_at IS NULL AND lgd_code = ANY($2)`, group, lgdList)
		if err != nil {
			return 0, nil, err
		}
		for lrows.Next() {
			var cat, rt, lgd string
			if err := lrows.Scan(&cat, &rt, &lgd); err != nil {
				lrows.Close()
				return 0, nil, err
			}
			lgds[cat+"|"+rt+"|"+lgd] = true
		}
		lrows.Close()
	}
	var ready, rest []geoPending
	seen := map[string]bool{}
	for _, p := range adds {
		c, _ := refByCat(p.cat)
		key := p.cat + "|" + p.code
		nameKey := p.cat + "|" + p.parent + "|" + strings.ToLower(p.name)
		parentOK := !c.ParentRequired
		if c.ParentRequired {
			pk := c.Parent + "|" + p.parent
			parentOK = existing[pk] && active[pk]
		}
		shortTaken := p.meta["short_code"] != "" && shorts[p.meta["short_code"]]
		lgdKey := p.cat + "|" + p.meta["record_type"] + "|" + p.meta["lgd_code"]
		lgdTaken := p.meta["lgd_code"] != "" && lgds[lgdKey]
		incoming := sourceIdentity(p.cat, p.code, p.meta["source_id"], p.meta["lgd_code"], p.meta["record_type"])
		nameTaken := false
		if names[nameKey] {
			if !sameOfficialName(p.cat) || incoming == "" {
				nameTaken = true
			}
			for _, savedID := range nameIDs[nameKey] {
				if savedID == "" || savedID == incoming {
					nameTaken = true
				}
			}
		}
		if !parentOK || existing[key] || nameTaken || seen[key] || shortTaken || lgdTaken {
			rest = append(rest, p)
			continue
		}
		seen[key] = true
		names[nameKey] = true
		nameIDs[nameKey] = append(nameIDs[nameKey], incoming)
		if p.meta["short_code"] != "" {
			shorts[p.meta["short_code"]] = true
		}
		if p.meta["lgd_code"] != "" {
			lgds[lgdKey] = true
		}
		ready = append(ready, p)
	}
	if len(ready) == 0 {
		return 0, rest, nil
	}
	batch := &pgx.Batch{}
	var created []struct {
		id              uuid.UUID
		cat, code, name string
	}
	for _, p := range ready {
		id, err := uuid.NewV7()
		if err != nil {
			return 0, nil, err
		}
		created = append(created, struct {
			id              uuid.UUID
			cat, code, name string
		}{id, p.cat, p.code, p.name})
		c, _ := refByCat(p.cat)
		var parentID *uuid.UUID
		if c.ParentRequired {
			pid := parents[c.Parent+"|"+p.parent]
			parentID = &pid
		}
		aliases := splitAliases(p.meta["aliases"])
		if aliases == nil {
			aliases = []string{}
		}
		var ref *string
		if p.meta["ref"] != "" {
			v := p.meta["ref"]
			ref = &v
		}
		g := func(k string) *string {
			if p.meta[k] == "" {
				return nil
			}
			v := p.meta[k]
			return &v
		}
		batch.Queue(`INSERT INTO reference_entries (id, group_id, catalogue, parent_id, code, name, name_key, ref, aliases, created_by,
				state_kind, capital, capital_role, additional_capital, additional_capital_role, short_code, lgd_code, source, confidence, link_basis, record_type, source_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)`,
			id, group, p.cat, parentID, p.code, p.name, NameKey(p.name), ref, aliases, user,
			g("state_type"), g("capital"), g("capital_role"), g("additional_capital"), g("additional_capital_role"),
			g("short_code"), g("lgd_code"), g("source"), g("confidence"), g("link_basis"), g("record_type"), g("source_id"))
	}
	br := tx.SendBatch(ctx, batch)
	for i := 0; i < batch.Len(); i++ {
		if _, err := br.Exec(); err != nil {
			br.Close()
			return 0, nil, err
		}
	}
	if err := br.Close(); err != nil {
		return 0, nil, err
	}
	for _, c := range created {
		audit.Write(ctx, tx, audit.Entry{UserID: user, Action: "master.reference_created", Entity: "reference_entry", EntityID: c.id.String(),
			Details: map[string]any{"catalogue": c.cat, "code": c.code, "name": c.name, "import": true}})
	}
	return len(ready), rest, nil
}

// applyRow writes one staged row after checking it again against the data as it is now. It returns
// false with the reason when the row has become a conflict; nothing is written for it.
func applyRow(ctx context.Context, tx pgx.Tx, group uuid.UUID, user *uuid.UUID, cat, code, name, parent string, m map[string]string, action string) (bool, string, error) {
	c, _ := refByCat(cat)
	var parentID *uuid.UUID
	if c.ParentRequired {
		var pid uuid.UUID
		var active bool
		err := tx.QueryRow(ctx, `SELECT id, is_active FROM reference_entries WHERE group_id = $1 AND catalogue = $2 AND upper(code) = $3 AND deleted_at IS NULL`,
			group, c.Parent, parent).Scan(&pid, &active)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return false, "Parent " + parent + " is missing or inactive now.", nil
		}
		if err != nil {
			return false, "", err
		}
		parentID = &pid
	}
	g := func(k string) *string {
		if v := m[k]; v != "" {
			return &v
		}
		return nil
	}
	var ref *string
	if v := m["ref"]; v != "" {
		ref = &v
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM reference_entries WHERE group_id = $1 AND catalogue = $2 AND upper(code) = $3 AND deleted_at IS NULL FOR UPDATE`,
		group, cat, code).Scan(&id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if action != "ADD" {
			return false, "The saved entry is gone now.", nil
		}
		id, err = uuid.NewV7()
		if err != nil {
			return false, "", err
		}
		if _, err := tx.Exec(ctx, `SAVEPOINT geo_row`); err != nil {
			return false, "", err
		}
		aliases := splitAliases(m["aliases"])
		if aliases == nil {
			aliases = []string{}
		}
		_, err = tx.Exec(ctx, `INSERT INTO reference_entries (id, group_id, catalogue, parent_id, code, name, name_key, ref, aliases, created_by,
				state_kind, capital, capital_role, additional_capital, additional_capital_role, short_code, lgd_code, source, confidence, link_basis, record_type, source_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)`,
			id, group, cat, parentID, code, name, NameKey(name), ref, aliases, user, g("state_type"), g("capital"), g("capital_role"), g("additional_capital"),
			g("additional_capital_role"), g("short_code"), g("lgd_code"), g("source"), g("confidence"), g("link_basis"), g("record_type"), g("source_id"))
		if err != nil {
			_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT geo_row`)
			if geoUniqueProblem(err) != nil || uniqueProblem(err, c) != nil {
				return false, "Its code, name, short code or LGD code was taken after the preview.", nil
			}
			return false, "", err
		}
		audit.Write(ctx, tx, audit.Entry{UserID: user, Action: "master.reference_created", Entity: "reference_entry", EntityID: id.String(),
			Details: map[string]any{"catalogue": cat, "code": code, "name": name, "import": true}})
		return true, "", nil
	case err != nil:
		return false, "", err
	}
	// Enrich: fill only the fields that are still empty and still equal to the preview.
	tag, err := tx.Exec(ctx, `UPDATE reference_entries SET
			ref = COALESCE(ref, $2), state_kind = COALESCE(state_kind, $3), capital = COALESCE(capital, $4),
			capital_role = CASE WHEN capital IS NULL AND $4::text IS NOT NULL THEN $5 WHEN capital IS NOT NULL THEN COALESCE(capital_role, $5) END,
			additional_capital = CASE WHEN additional_capital IS NULL AND additional_capital_role IS NULL THEN $6 ELSE additional_capital END,
			additional_capital_role = CASE WHEN additional_capital IS NULL AND additional_capital_role IS NULL THEN $7 ELSE additional_capital_role END,
			short_code = COALESCE(short_code, $8), lgd_code = COALESCE(lgd_code, $9), source = COALESCE(source, $10), confidence = COALESCE(confidence, $11),
			link_basis = COALESCE(link_basis, $12), record_type = COALESCE(record_type, $13), source_id = COALESCE(source_id, $14),
			aliases = CASE WHEN $15::text[] IS NULL THEN aliases ELSE (
				SELECT ARRAY(SELECT DISTINCT a FROM unnest(aliases || $15::text[]) a)
			) END,
			updated_by = $16, updated_at = now(), version = version + 1
		WHERE id = $1 AND name = $17 AND (ref IS NULL OR $2::text IS NULL OR ref = $2)
		  AND (short_code IS NULL OR $8::text IS NULL OR short_code = $8) AND (lgd_code IS NULL OR $9::text IS NULL OR lgd_code = $9)
		  AND (source_id IS NULL OR $14::text IS NULL OR source_id = $14)`,
		id, ref, g("state_type"), g("capital"), g("capital_role"), g("additional_capital"), g("additional_capital_role"), g("short_code"), g("lgd_code"),
		g("source"), g("confidence"), g("link_basis"), g("record_type"), g("source_id"), aliasArg(m["aliases"]), user, name)
	if err != nil {
		if geoUniqueProblem(err) != nil {
			return false, "Its short code or LGD code was taken after the preview.", nil
		}
		return false, "", err
	}
	if tag.RowsAffected() == 0 {
		return false, "The saved entry changed after the preview. Its values are kept.", nil
	}
	audit.Write(ctx, tx, audit.Entry{UserID: user, Action: "master.reference_updated", Entity: "reference_entry", EntityID: id.String(),
		Details: map[string]any{"catalogue": cat, "code": code, "import": true, "filled": m}})
	return true, "", nil
}

// RunGeographyImport is the command-line preview (apply false) or apply (apply true) of the full
// package folder or ZIP for one group, run by an operator. It prints the summary as JSON.
func RunGeographyImport(ctx context.Context, pool *pgxpool.Pool, groupCode, pkg, operator string, apply bool, out io.Writer) error {
	var group uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM company_groups WHERE upper(code) = upper($1)`, groupCode).Scan(&group); err != nil {
		return fmt.Errorf("group %s was not found", groupCode)
	}
	rows, err := pool.Query(ctx, `SELECT id FROM companies WHERE group_id = $1`, group)
	if err != nil {
		return err
	}
	var companies []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		rows.Scan(&id)
		companies = append(companies, id)
	}
	rows.Close()
	if len(companies) == 0 {
		return errors.New("the group has no company, so its masters cannot be opened")
	}
	var src *geoSource
	hash := sha256.New()
	if strings.HasSuffix(strings.ToLower(pkg), ".zip") {
		f, err := os.Open(pkg)
		if err != nil {
			return err
		}
		defer f.Close()
		st, _ := f.Stat()
		if _, err := io.Copy(hash, f); err != nil {
			return err
		}
		src, _, err = openGeoZip(f, st.Size())
		if err != nil {
			return err
		}
	} else {
		if src, err = openGeoFolder(pkg); err != nil {
			return err
		}
		// The folder hash covers every file name and its contents, in name order.
		_, err := src.each(func(geoRow) error { return nil })
		if err != nil {
			return err
		}
		for _, f := range src.files {
			rc, err := f.open()
			if err != nil {
				return err
			}
			io.WriteString(hash, f.name+"\n")
			io.Copy(hash, rc)
			rc.Close()
		}
	}
	sum := hex.EncodeToString(hash.Sum(nil))
	var id uuid.UUID
	var summary GeoSummary
	err = db.InCompanyTx(ctx, pool, uuid.Nil, companies, nil, func(tx pgx.Tx) error {
		if apply {
			// Apply uses the preview already reviewed for this package and group. It does not stage a new one.
			err := tx.QueryRow(ctx, `SELECT id FROM geography_imports WHERE group_id = $1 AND package_sha256 = $2 AND status IN ('PREVIEWED', 'APPLYING', 'APPLIED') ORDER BY created_at DESC LIMIT 1`, group, sum).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return errors.New("preview this package for this group before apply")
			}
			if err != nil {
				return err
			}
			g, err := scanGeoImport(tx.QueryRow(ctx, geoImportSelect+` WHERE i.id = $1`, id))
			summary = g.Summary
			return err
		}
		var err error
		id, err = stageImport(ctx, tx, group, nil, pkg, sum, src)
		if err != nil {
			return err
		}
		audit.Write(ctx, tx, audit.Entry{Action: "master.geography_import_previewed", Entity: "geography_import", EntityID: id.String(),
			Details: map[string]any{"package": pkg, "operator": operator, "command": true}})
		g, err := scanGeoImport(tx.QueryRow(ctx, geoImportSelect+` WHERE i.id = $1`, id))
		summary = g.Summary
		return err
	})
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", " ")
	if !apply {
		return enc.Encode(map[string]any{"import": id, "sha256": sum, "summary": summary})
	}
	if err := applyImport(ctx, pool, companies, group, nil, id, uuid.Nil, "", "api -geography-apply "+operator, 0); err != nil {
		return err
	}
	_ = db.InCompanyTx(ctx, pool, uuid.Nil, companies, nil, func(tx pgx.Tx) error {
		g, err := scanGeoImport(tx.QueryRow(ctx, geoImportSelect+` WHERE i.id = $1`, id))
		summary = g.Summary
		return err
	})
	var counts = map[string]int{}
	err = db.InCompanyTx(ctx, pool, uuid.Nil, companies, nil, func(tx pgx.Tx) error {
		r, err := tx.Query(ctx, `SELECT catalogue, count(*) FROM reference_entries WHERE group_id = $1 AND deleted_at IS NULL AND catalogue = ANY($2) GROUP BY 1`, group, geoOrder)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var c string
			var n int
			r.Scan(&c, &n)
			counts[c] = n
		}
		return r.Err()
	})
	if err != nil {
		return err
	}
	return enc.Encode(map[string]any{"import": id, "applied": true, "summary": summary, "liveCounts": counts})
}

// SetGeoBatchForTest lowers the apply batch for tests of an interrupted apply, and returns the
// previous size.
func SetGeoBatchForTest(n int) int {
	old := geoBatch
	geoBatch = n
	return old
}

// ApplyGeoImportForTest runs the apply and stops after stopAfter batches when above zero.
func ApplyGeoImportForTest(ctx context.Context, pool *pgxpool.Pool, companies []uuid.UUID, group, id uuid.UUID, stopAfter int) error {
	return applyImport(ctx, pool, companies, group, nil, id, uuid.Nil, "", "test", stopAfter)
}

// GeoApplyStopped reports the test stop error.
func GeoApplyStopped(err error) bool { return errors.Is(err, errGeoStopped) }

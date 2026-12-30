package masters

// GEO-01: the shared India geography fields on states and districts, and the group-admin preview and
// bulk apply of the India-only geography package. The masters stay in reference_entries, one record
// per Group of Companies, the same in every company, branch and financial year. Rules:
//
//   - a state carries STATE or UNION_TERRITORY, its capital and capital role, and optionally an
//     additional capital with its own role; a district carries a short code (JH-PAL), fixed once
//     saved, and its official LGD code
//   - the package is a ZIP or a folder of CSV files named by catalogue (states.csv, districts.csv,
//     ...). Files in a review folder, or named review*, are shown in the preview and never applied
//   - parents resolve in order: country, states, districts, sub-districts, blocks, towns, villages
//     and panchayats, police stations, post offices. The existing IN country and exact code matches
//     are reused; a row is never matched by a similar name
//   - a village, panchayat, town or post office keeps its own row when another verified source row
//     under the same parent has the same official name and a different stable source id (source_id,
//     or the LGD code when source_id is empty). A row with no source id, a repeated source id, and
//     every other catalogue still treat that shared name as a conflict. The same code twice, or the
//     same LGD code, stays a conflict
//   - police confidence keeps HIGH, MEDIUM and LOW, and also keeps a numeric score from the source
//   - an import fills only empty fields. A stored value that differs, a different parent, a
//     different name, a missing or bad parent, or a short code or LGD code used twice is a conflict
//     and is not written. Manual values, ids and the links that point at them stay as they are
//   - preview and apply need Create and Edit on Geography given at the group; every apply is audited
//   - apply runs in batches and records its progress, so an interrupted apply resumes and a repeat
//     of an applied package changes nothing
//   - nothing is seeded and nothing is written without an explicit preview and apply

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Limits of one package: the validated India package has 1,114,600 rows, 919,603 in its largest file.
const (
	geoMaxRows     = 1_114_600
	geoMaxFileRows = 919_603
	geoMaxUpload   = 512 << 20
	geoSample      = 200
)

// geoBatch is the number of staged rows written in one transaction; tests lower it.
var geoBatch = 2000

var (
	shortCodePat    = regexp.MustCompile(`^[A-Z]{2}-[A-Z0-9]{1,10}$`)
	lgdPat          = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)
	confidenceScore = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	// postalCode is the stable post-office identity assigned in the approved India archive
	// SPJ-GEOGRAPHY-INDIA-2026.zip (SHA-256 347247e58c80493326c693e64bfecd2f57198b49850baf049d039062e2701074):
	// PO- and 24 hexadecimal characters. Any other catalogue code is not that identity.
	postalCode = regexp.MustCompile(`^PO-[0-9A-F]{24}$`)
)

// sameOfficialName reports catalogues whose verified source rows may share a name under one parent
// when each row has a different stable source id.
func sameOfficialName(cat string) bool {
	return cat == "village" || cat == "town" || cat == "post_office"
}

// postalIdentity is the namespaced fallback for a verified post-office code. A generic code is empty.
func postalIdentity(cat, code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if cat == "post_office" && postalCode.MatchString(code) {
		return "postal:" + code
	}
	return ""
}

// sourceIdentity is the stable id of a verified source row. An explicit source_id wins. Otherwise
// the LGD code, kept apart by record type, then the established postal code. A generic catalogue
// code is not a source id.
func sourceIdentity(cat, code, sourceID, lgd, recordType string) string {
	postal := postalIdentity(cat, code)
	if sourceID != "" && sourceID != strings.TrimPrefix(postal, "postal:") && sourceID != postal {
		return "id:" + sourceID
	}
	if postal != "" {
		return postal
	}
	if sourceID != "" {
		return "id:" + sourceID
	}
	if lgd != "" {
		return "lgd:" + recordType + ":" + lgd
	}
	return ""
}

// linkBasisOf maps a source district match or link basis to the stored OFFICIAL or COORDINATE
// value. STATE_AND_COORDINATES is a coordinate link. Any other value is left unmapped.
func linkBasisOf(v string) string {
	switch strings.ToUpper(strings.TrimSpace(v)) {
	case "OFFICIAL":
		return "OFFICIAL"
	case "COORDINATE", "STATE_AND_COORDINATES":
		return "COORDINATE"
	}
	return ""
}

// geoOrder is the apply order of the geography catalogues.
var geoOrder = []string{"country", "state", "district", "sub_district", "block", "town", "village", "police_station", "post_office"}

// geoFiles maps a package file name to its catalogue. The validated India ZIP uses the numbered
// names; the unprefixed names stay accepted for a folder export.
var geoFiles = map[string]string{
	"countries": "country", "01-countries": "country",
	"states": "state", "02-states": "state",
	"districts": "district", "03-districts": "district",
	"sub_districts": "sub_district", "sub-districts": "sub_district", "04-sub-districts": "sub_district",
	"blocks": "block", "05-blocks": "block",
	"towns": "town", "06-towns-cities": "town",
	"villages": "village", "villages_panchayats": "village", "07-villages-panchayats": "village",
	"police_stations": "police_station", "police-stations": "police_station", "08-police-stations": "police_station",
	"post_offices": "post_office", "post-offices": "post_office", "09-post-offices": "post_office",
}

// geoReports are coverage and validation files. They are counted and never staged.
var geoReports = map[string]bool{
	"district-coverage": true, "state-coverage": true, "regional-police-source-coverage": true, "validation": true,
}

func geoCatalogue(cat string) bool {
	for _, c := range geoOrder {
		if c == cat {
			return true
		}
	}
	return false
}

// ---- Fields on the screens and the API ----

func geoText(p **string, max int, upper bool, field, label string, f map[string]string) {
	if *p == nil {
		return
	}
	v := strings.Join(strings.Fields(**p), " ")
	if upper {
		v = strings.ToUpper(v)
	}
	if v == "" {
		*p = nil
		return
	}
	if utf8.RuneCountInString(v) > max {
		f[field] = fmt.Sprintf("Use up to %d characters for the %s.", max, label)
	}
	*p = &v
}

// cleanGeo checks the geography fields and refuses them on a catalogue they do not belong to.
func (in *refInput) cleanGeo(c RefCatalogue, f map[string]string) {
	in.cleared = map[string]bool{}
	for k, p := range map[string]**string{"stateKind": &in.StateKind, "capital": &in.Capital, "capitalRole": &in.CapitalRole, "additionalCapital": &in.AdditionalCapital,
		"additionalCapitalRole": &in.AdditionalCapitalRole, "shortCode": &in.ShortCode, "lgdCode": &in.LGDCode} {
		if *p != nil && strings.TrimSpace(**p) == "" {
			in.cleared[k] = true
		}
	}
	state := in.StateKind != nil || in.Capital != nil || in.CapitalRole != nil || in.AdditionalCapital != nil || in.AdditionalCapitalRole != nil
	if state && c.Cat != "state" {
		f["stateKind"] = "Only a state has a state type and a capital."
	}
	if in.ShortCode != nil && c.Cat != "district" {
		f["shortCode"] = "Only a district has a short code."
	}
	if in.LGDCode != nil && !geoCatalogue(c.Cat) {
		f["lgdCode"] = "Only a geography entry has an LGD code."
	}
	geoText(&in.StateKind, 20, true, "stateKind", "state type", f)
	if in.StateKind != nil && *in.StateKind != "STATE" && *in.StateKind != "UNION_TERRITORY" {
		f["stateKind"] = "Choose STATE or UNION_TERRITORY."
	}
	geoText(&in.Capital, 120, false, "capital", "capital", f)
	geoText(&in.CapitalRole, 60, false, "capitalRole", "capital role", f)
	geoText(&in.AdditionalCapital, 120, false, "additionalCapital", "additional capital", f)
	geoText(&in.AdditionalCapitalRole, 60, false, "additionalCapitalRole", "additional capital role", f)
	geoText(&in.ShortCode, 13, true, "shortCode", "short code", f)
	if in.ShortCode != nil && !shortCodePat.MatchString(*in.ShortCode) {
		f["shortCode"] = "State code, a hyphen and the district, such as JH-PAL."
	}
	geoText(&in.LGDCode, 10, false, "lgdCode", "LGD code", f)
	if in.LGDCode != nil && !lgdPat.MatchString(*in.LGDCode) {
		f["lgdCode"] = "The official LGD code, digits only."
	}
	if c.Cat == "state" {
		if in.CapitalRole != nil && in.Capital == nil {
			f["capitalRole"] = "Enter the capital first."
		}
		if (in.AdditionalCapital == nil) != (in.AdditionalCapitalRole == nil) {
			f["additionalCapitalRole"] = "An additional capital needs both its name and its role."
		}
	}
}

// geoValues are the geography fields as saved.
type geoValues struct {
	StateKind, Capital, CapitalRole, AdditionalCapital, AdditionalCapitalRole, ShortCode, LGDCode *string
}

// geoUpdate merges the geography fields of an edit. A field left out keeps its value; "" clears a
// field that may be cleared. A saved district short code cannot change.
func geoUpdate(c RefCatalogue, old RefEntry, in *refInput, details map[string]any) (geoValues, error) {
	g := geoValues{old.StateKind, old.Capital, old.CapitalRole, old.AdditionalCapital, old.AdditionalCapitalRole, old.ShortCode, old.LGDCode}
	set := func(field string, dst **string, v *string) {
		if v == nil && !clearRequested(in, field) {
			return
		}
		if deref(*dst) != deref(v) {
			details[field] = map[string]any{"from": *dst, "to": v}
			*dst = v
		}
	}
	// "" arrives as nil after cleanGeo; a field sent as "" is told apart by the raw request below.
	set("stateKind", &g.StateKind, in.StateKind)
	set("capital", &g.Capital, in.Capital)
	set("capitalRole", &g.CapitalRole, in.CapitalRole)
	set("additionalCapital", &g.AdditionalCapital, in.AdditionalCapital)
	set("additionalCapitalRole", &g.AdditionalCapitalRole, in.AdditionalCapitalRole)
	set("lgdCode", &g.LGDCode, in.LGDCode)
	if in.ShortCode != nil || clearRequested(in, "shortCode") {
		if old.ShortCode != nil && deref(in.ShortCode) != *old.ShortCode {
			return g, fieldErrors{"shortCode": "The district short code is fixed once saved."}
		}
		set("shortCode", &g.ShortCode, in.ShortCode)
	}
	if g.CapitalRole != nil && g.Capital == nil {
		return g, fieldErrors{"capitalRole": "Enter the capital first."}
	}
	if (g.AdditionalCapital == nil) != (g.AdditionalCapitalRole == nil) {
		return g, fieldErrors{"additionalCapitalRole": "An additional capital needs both its name and its role."}
	}
	if g.ShortCode != nil && c.Cat == "district" && old.Parent != nil && !strings.HasPrefix(*g.ShortCode, old.Parent.Code+"-") {
		return g, fieldErrors{"shortCode": "The short code starts with the state code, such as " + old.Parent.Code + "-PAL."}
	}
	return g, nil
}

// clearRequested says the edit sent the field as "" (cleanGeo turns "" into nil).
func clearRequested(in *refInput, field string) bool { return in.cleared[field] }

func geoUniqueProblem(err error) map[string]string {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23505" {
		return nil
	}
	switch pg.ConstraintName {
	case "reference_entries_short_code_key":
		return map[string]string{"shortCode": "This district short code is already used in this group."}
	case "reference_entries_lgd_key":
		return map[string]string{"lgdCode": "This LGD code is already used in this list."}
	case "reference_entries_source_id_key":
		return map[string]string{"sourceId": "This source id is already used in this list."}
	}
	return nil
}

func geoCSVHead(c RefCatalogue) []string {
	switch c.Cat {
	case "state":
		return []string{"State type", "Capital", "Capital role", "Additional capital", "Additional capital role", "LGD code"}
	case "district":
		return []string{"Short code", "LGD code"}
	}
	if geoCatalogue(c.Cat) {
		return []string{"LGD code"}
	}
	return nil
}

func geoCSVRow(c RefCatalogue, e RefEntry) []string {
	switch c.Cat {
	case "state":
		return []string{deref(e.StateKind), InertCell(deref(e.Capital)), InertCell(deref(e.CapitalRole)), InertCell(deref(e.AdditionalCapital)),
			InertCell(deref(e.AdditionalCapitalRole)), deref(e.LGDCode)}
	case "district":
		return []string{deref(e.ShortCode), deref(e.LGDCode)}
	}
	if geoCatalogue(c.Cat) {
		return []string{deref(e.LGDCode)}
	}
	return nil
}

// ---- Package reading ----

// geoRow is one CSV row of the package.
type geoRow struct {
	Catalogue, State, Code, Name, Parent string
	Meta                                 map[string]string
	Review                               bool
	File                                 string
	Line                                 int
}

var geoMetaColumns = []string{"ref", "gst_code", "pin", "state_type", "capital", "capital_role", "additional_capital", "additional_capital_role",
	"short_code", "lgd_code", "source", "confidence", "link_basis", "metadata_source_url", "source_url", "source_kind", "source_id",
	"district_match", "local_name", "previous_name", "record_type"}

// geoSource streams the CSV files of a package folder or ZIP.
type geoSource struct {
	files []geoFile
}

type geoFile struct {
	name   string
	review bool
	open   func() (io.ReadCloser, error)
}

func isReviewPath(name string) bool {
	for _, part := range strings.Split(strings.ToLower(name), "/") {
		if part == "review" || strings.HasPrefix(part, "review") {
			return true
		}
	}
	return false
}

func openGeoFolder(dir string) (*geoSource, error) {
	s := &geoSource{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(p), ".csv") {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		s.files = append(s.files, geoFile{name: rel, review: isReviewPath(rel), open: func() (io.ReadCloser, error) { return os.Open(p) }})
		return nil
	})
	return s, err
}

func openGeoZip(r io.ReaderAt, size int64) (*geoSource, *zip.Reader, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, nil, errors.New("This file is not a ZIP package.")
	}
	s := &geoSource{}
	for _, f := range z.File {
		name := path.Clean(f.Name)
		if strings.HasPrefix(name, "..") || !strings.HasSuffix(strings.ToLower(name), ".csv") {
			continue
		}
		f := f
		s.files = append(s.files, geoFile{name: name, review: isReviewPath(name), open: func() (io.ReadCloser, error) { return f.Open() }})
	}
	return s, z, nil
}

// fileKind is data (staged), report or review (counted only).
func fileKind(f geoFile) (cat, kind string, ok bool) {
	base := strings.TrimSuffix(strings.ToLower(path.Base(f.name)), ".csv")
	if f.review {
		return "review", "review", true
	}
	if geoReports[base] {
		return "report", "report", true
	}
	if c, found := geoFiles[base]; found {
		return c, "data", true
	}
	return "", "", false
}

// catalogueOf names the catalogue of an apply file; review files are named by their folder or file.
func catalogueOf(f geoFile) (string, bool) {
	cat, _, ok := fileKind(f)
	return cat, ok
}

// each streams every row of the package in apply order, review files last.
func (s *geoSource) each(fn func(geoRow) error) (map[string]int, error) {
	counts := map[string]int{}
	type item struct {
		f   geoFile
		cat string
		ord int
	}
	var items []item
	for _, f := range s.files {
		cat, kind, ok := fileKind(f)
		if !ok {
			return nil, fmt.Errorf("%s is not a geography file of the package. Use the numbered files, such as 03-districts.csv.", f.name)
		}
		_ = kind
		ord := len(geoOrder)
		for i, c := range geoOrder {
			if c == cat {
				ord = i
			}
		}
		if f.review {
			ord += 100
		}
		items = append(items, item{f, cat, ord})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].ord < items[j].ord })
	total := 0
	for _, it := range items {
		rc, err := it.f.open()
		if err != nil {
			return nil, err
		}
		cr := csv.NewReader(rc)
		cr.ReuseRecord = false
		head, err := cr.Read()
		if err != nil {
			rc.Close()
			return nil, fmt.Errorf("%s has no header row.", it.f.name)
		}
		col := map[string]int{}
		for i, h := range head {
			col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
		}
		_, kind, _ := fileKind(it.f)
		if kind == "data" {
			if _, ok := col["code"]; !ok {
				rc.Close()
				return nil, fmt.Errorf("%s needs a code column.", it.f.name)
			}
		}
		get := func(rec []string, k string) string {
			if i, ok := col[k]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		line, n := 1, 0
		for {
			rec, err := cr.Read()
			if err == io.EOF {
				break
			}
			line++
			if err != nil {
				rc.Close()
				return nil, fmt.Errorf("%s line %d cannot be read: %v", it.f.name, line, err)
			}
			n++
			if kind == "data" {
				total++
				if n > geoMaxFileRows || total > geoMaxRows {
					rc.Close()
					return nil, fmt.Errorf("The package is larger than %d rows, or one file larger than %d rows.", geoMaxRows, geoMaxFileRows)
				}
			}
			if kind != "data" {
				// Reports and review files are counted. They are not import rows.
				continue
			}
			row := geoRow{Catalogue: it.cat, Code: strings.ToUpper(get(rec, "code")), Name: strings.Join(strings.Fields(get(rec, "name")), " "),
				Parent: strings.ToUpper(get(rec, "parent_code")), State: strings.ToUpper(get(rec, "state_code")), Review: false, File: it.f.name, Line: line,
				Meta: map[string]string{}}
			for _, k := range geoMetaColumns {
				if v := get(rec, k); v != "" {
					row.Meta[k] = v
				}
			}
			if err := fn(row); err != nil {
				rc.Close()
				return nil, err
			}
		}
		rc.Close()
		counts[it.f.name] = n
	}
	return counts, nil
}

// ---- Preview ----

// GeoCount is the preview count of one state and catalogue.
type GeoCount struct {
	State     string `json:"state"`
	Catalogue string `json:"catalogue"`
	Rows      int    `json:"rows"`
	Additions int    `json:"additions"`
	Existing  int    `json:"existing"`
	Enriched  int    `json:"enrichments"`
	Conflicts int    `json:"conflicts"`
	Review    int    `json:"review"`
}

// GeoNote is one conflict or review row shown in the preview (a bounded sample).
type GeoNote struct {
	File       string `json:"file"`
	Line       int    `json:"line"`
	Catalogue  string `json:"catalogue"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	Action     string `json:"action"`
	Reason     string `json:"reason"`
	Source     string `json:"source,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	LinkBasis  string `json:"linkBasis,omitempty"`
	Parent     string `json:"parent,omitempty"`
	Pin        string `json:"pin,omitempty"`
}

// GeoApplied is the result written by apply, counted from the staged rows after the last batch.
// SkippedConflict stays the combined count for older consumers. SkippedConflicts and SkippedReview
// are the same total split: staged conflicts, and review rows that were never staged.
type GeoApplied struct {
	Added            int `json:"added"`
	ExistingEnriched int `json:"existingEnriched"`
	SkippedConflict  int `json:"skippedConflict"`
	SkippedConflicts int `json:"skippedConflicts"`
	SkippedReview    int `json:"skippedReview"`
}

// splitAppliedCounts fills the separate skip counts on a summary saved before those fields existed.
// A new summary already has them, including when both are zero.
func splitAppliedCounts(sum *GeoSummary) {
	if sum == nil || sum.Applied == nil {
		return
	}
	a := sum.Applied
	if a.SkippedConflicts != 0 || a.SkippedReview != 0 || a.SkippedConflict == 0 {
		return
	}
	review := sum.Review
	if review > a.SkippedConflict {
		review = a.SkippedConflict
	}
	a.SkippedReview = review
	a.SkippedConflicts = a.SkippedConflict - review
}

// GeoSummary is the preview of one package.
type GeoSummary struct {
	Files           map[string]int `json:"files"`
	Reports         map[string]int `json:"reports,omitempty"`
	Counts          []GeoCount     `json:"counts"`
	Rows            int            `json:"rows"`
	Additions       int            `json:"additions"`
	Existing        int            `json:"existing"`
	Enriched        int            `json:"enrichments"`
	Conflicts       int            `json:"conflicts"`
	Review          int            `json:"review"`
	CoordinateLinks int            `json:"coordinateLinks"`
	Notes           []GeoNote      `json:"notes"`
	CoordinateNotes []GeoNote      `json:"coordinateNotes,omitempty"`
	Applied         *GeoApplied    `json:"applied,omitempty"`
}

// geoLive is the stored geography of one group, read once per preview or apply.
type geoLive struct {
	byCode   map[string]liveEntry // catalogue|CODE
	byName   map[string][]string  // catalogue|parent code|lower name -> codes
	byAlias  map[string][]string  // catalogue|ALIAS -> codes
	bySource map[string]string    // catalogue|source identity -> code
	short    map[string]string    // short code -> district code
	lgd      map[string]string    // catalogue|record_type|lgd -> code
}

type liveEntry struct {
	ID      uuid.UUID
	Code    string
	Name    string
	Parent  string
	Ref     string
	Active  bool
	Aliases []string
	Geo     map[string]string
}

func loadGeoLive(ctx context.Context, tx pgx.Tx, group uuid.UUID) (*geoLive, error) {
	l := &geoLive{byCode: map[string]liveEntry{}, byName: map[string][]string{}, byAlias: map[string][]string{}, bySource: map[string]string{}, short: map[string]string{}, lgd: map[string]string{}}
	rows, err := tx.Query(ctx, `SELECT e.id, e.catalogue, e.code, e.name, COALESCE(p.code, ''), COALESCE(e.ref, ''), e.is_active, e.aliases,
		COALESCE(e.state_kind, ''), COALESCE(e.capital, ''), COALESCE(e.capital_role, ''), COALESCE(e.additional_capital, ''), COALESCE(e.additional_capital_role, ''),
		COALESCE(e.short_code, ''), COALESCE(e.lgd_code, ''), COALESCE(e.source, ''), COALESCE(e.confidence, ''), COALESCE(e.link_basis, ''), COALESCE(e.record_type, ''),
		COALESCE(e.source_id, '')
		FROM reference_entries e LEFT JOIN reference_entries p ON p.group_id = e.group_id AND p.id = e.parent_id
		WHERE e.group_id = $1 AND e.deleted_at IS NULL AND e.catalogue = ANY($2)`, group, geoOrder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e liveEntry
		var cat string
		var aliases []string
		g := make([]string, 12)
		if err := rows.Scan(&e.ID, &cat, &e.Code, &e.Name, &e.Parent, &e.Ref, &e.Active, &aliases, &g[0], &g[1], &g[2], &g[3], &g[4], &g[5], &g[6], &g[7], &g[8], &g[9], &g[10], &g[11]); err != nil {
			return nil, err
		}
		e.Aliases = aliases
		e.Geo = map[string]string{"state_type": g[0], "capital": g[1], "capital_role": g[2], "additional_capital": g[3], "additional_capital_role": g[4],
			"short_code": g[5], "lgd_code": g[6], "source": g[7], "confidence": g[8], "link_basis": g[9], "record_type": g[10], "source_id": g[11]}
		l.add(cat, e)
	}
	return l, rows.Err()
}

func (l *geoLive) add(cat string, e liveEntry) {
	code := strings.ToUpper(e.Code)
	l.byCode[cat+"|"+code] = e
	nameKey := cat + "|" + strings.ToUpper(e.Parent) + "|" + strings.ToLower(e.Name)
	seenName := false
	for _, have := range l.byName[nameKey] {
		if have == code {
			seenName = true
			break
		}
	}
	if !seenName {
		l.byName[nameKey] = append(l.byName[nameKey], code)
	}
	if id := sourceIdentity(cat, e.Code, e.Geo["source_id"], e.Geo["lgd_code"], e.Geo["record_type"]); id != "" {
		l.bySource[cat+"|"+id] = code
	}
	if e.Geo["short_code"] != "" {
		l.short[e.Geo["short_code"]] = code
	}
	if e.Geo["lgd_code"] != "" {
		l.lgd[cat+"|"+e.Geo["record_type"]+"|"+e.Geo["lgd_code"]] = code
	}
	for _, a := range e.Aliases {
		k := cat + "|" + strings.ToUpper(strings.TrimSpace(a))
		l.byAlias[k] = append(l.byAlias[k], code)
	}
}

// resolveCode finds a saved code, or one unique alias. More than one alias match is ambiguous.
func (l *geoLive) resolveCode(cat, code string) (string, string) {
	if code == "" {
		return "", ""
	}
	if _, ok := l.byCode[cat+"|"+code]; ok {
		return code, ""
	}
	seen := map[string]bool{}
	var hits []string
	for _, h := range l.byAlias[cat+"|"+code] {
		if !seen[h] {
			seen[h] = true
			hits = append(hits, h)
		}
	}
	switch len(hits) {
	case 0:
		return code, ""
	case 1:
		return hits[0], ""
	default:
		return "", "Alias " + code + " matches more than one saved " + cat + ". Match it by hand."
	}
}

// metaOf normalises the metadata of a row for its catalogue, or gives the reason it is bad.
func metaOf(r geoRow) (map[string]string, string) {
	m := map[string]string{}
	for k, v := range r.Meta {
		m[k] = v
	}
	if v := m["gst_code"]; v != "" {
		m["ref"] = v
	}
	if v := m["pin"]; v != "" {
		m["ref"] = v
	}
	delete(m, "gst_code")
	delete(m, "pin")
	if m["link_basis"] == "" {
		if mapped := linkBasisOf(m["district_match"]); mapped != "" {
			m["link_basis"] = mapped
		}
	} else if mapped := linkBasisOf(m["link_basis"]); mapped != "" && strings.EqualFold(strings.TrimSpace(m["link_basis"]), "STATE_AND_COORDINATES") {
		// Keep the raw basis in the source text, and store the coordinate link.
		if m["district_match"] == "" {
			m["district_match"] = m["link_basis"]
		}
		m["link_basis"] = mapped
	}
	if r.Catalogue == "village" {
		rt := strings.ToUpper(m["record_type"])
		if rt != "VILLAGE" && rt != "PANCHAYAT" {
			return nil, "record_type must be VILLAGE or PANCHAYAT."
		}
		if strings.HasPrefix(r.Code, "V-") && rt != "VILLAGE" {
			return nil, "A V- code is a village."
		}
		if strings.HasPrefix(r.Code, "GP-") && rt != "PANCHAYAT" {
			return nil, "A GP- code is a panchayat."
		}
		m["record_type"] = rt
	} else if m["record_type"] != "" {
		return nil, "record_type belongs to a village or panchayat."
	}
	var aliases []string
	for _, k := range []string{"local_name", "previous_name"} {
		if v := strings.Join(strings.Fields(m[k]), " "); v != "" {
			if utf8.RuneCountInString(v) > 120 {
				return nil, k + " is longer than 120 characters."
			}
			aliases = append(aliases, v)
		}
		delete(m, k)
	}
	if len(aliases) > 0 {
		m["aliases"] = strings.Join(aliases, "\x1f")
	}
	src := composeSource(m)
	if utf8.RuneCountInString(src) > 1000 {
		return nil, "The source text is longer than 1000 characters."
	}
	if src != "" {
		m["source"] = src
	}
	if v := strings.TrimSpace(m["source_id"]); v != "" {
		if utf8.RuneCountInString(v) > 80 {
			return nil, "source_id is longer than 80 characters."
		}
		m["source_id"] = v
	} else if id := postalIdentity(r.Catalogue, r.Code); id != "" {
		// The approved postal file has no source_id. Keep the established code as that identity.
		m["source_id"] = strings.TrimPrefix(id, "postal:")
	}
	for _, k := range []string{"metadata_source_url", "source_url", "source_kind", "district_match"} {
		delete(m, k)
	}
	c, _ := refByCat(r.Catalogue)
	if v := m["ref"]; v != "" && c.ref != nil && !c.ref.MatchString(v) {
		return nil, "The " + c.RefLabel + " is not valid. " + c.RefHint
	}
	if c.RefRequired && m["ref"] == "" {
		if _, live := m["ref"]; !live {
			return nil, "The " + c.RefLabel + " is missing."
		}
	}
	if v := strings.ToUpper(m["state_type"]); v != "" {
		if r.Catalogue != "state" || (v != "STATE" && v != "UNION_TERRITORY") {
			return nil, "state_type must be STATE or UNION_TERRITORY, on a state."
		}
		m["state_type"] = v
	}
	for _, k := range []string{"capital", "capital_role", "additional_capital", "additional_capital_role"} {
		if m[k] != "" && r.Catalogue != "state" {
			return nil, k + " belongs to a state."
		}
		if utf8.RuneCountInString(m[k]) > 120 {
			return nil, k + " is too long."
		}
	}
	if (m["additional_capital"] == "") != (m["additional_capital_role"] == "") {
		return nil, "An additional capital needs both additional_capital and additional_capital_role."
	}
	if m["capital_role"] != "" && m["capital"] == "" {
		return nil, "capital_role needs a capital."
	}
	if v := strings.ToUpper(m["short_code"]); v != "" {
		if r.Catalogue != "district" || !shortCodePat.MatchString(v) {
			return nil, "short_code must look like JH-PAL, on a district."
		}
		m["short_code"] = v
	}
	if v := m["lgd_code"]; v != "" && !lgdPat.MatchString(v) {
		return nil, "lgd_code must be the official LGD code, digits only."
	}
	if v := strings.TrimSpace(m["confidence"]); v != "" {
		u := strings.ToUpper(v)
		switch {
		case u == "HIGH" || u == "MEDIUM" || u == "LOW":
			m["confidence"] = u
		case confidenceScore.MatchString(v):
			m["confidence"] = v
		default:
			return nil, "confidence must be HIGH, MEDIUM, LOW or a numeric score."
		}
	}
	if v := strings.ToUpper(m["link_basis"]); v != "" {
		if v != "OFFICIAL" && v != "COORDINATE" {
			return nil, "link_basis must be OFFICIAL or COORDINATE."
		}
		m["link_basis"] = v
	}
	for k, v := range m {
		if v == "" {
			delete(m, k)
		}
	}
	return m, ""
}

// decide classifies one row against the live data and the rows already accepted in this package.
func decide(l *geoLive, r geoRow, planned map[string]bool) (string, string, map[string]string) {
	if r.Review {
		return "REVIEW", "Review file: shown here, never applied.", r.Meta
	}
	if r.Code == "" || !anyCode.MatchString(r.Code) {
		return "CONFLICT", "The code is missing or not valid.", r.Meta
	}
	if r.Name == "" || utf8.RuneCountInString(r.Name) > 120 {
		return "CONFLICT", "The name is missing or longer than 120 characters.", r.Meta
	}
	m, why := metaOf(r)
	if why != "" {
		return "CONFLICT", why, r.Meta
	}
	c, _ := refByCat(r.Catalogue)
	if c.ParentRequired {
		if r.Parent == "" {
			return "CONFLICT", "parent_code is missing.", m
		}
		p, live := l.byCode[c.Parent+"|"+r.Parent]
		if !live && !planned[c.Parent+"|"+r.Parent] {
			return "CONFLICT", fmt.Sprintf("Parent %s is not in this group or earlier in the package.", r.Parent), m
		}
		if live && !p.Active {
			return "CONFLICT", fmt.Sprintf("Parent %s is inactive.", r.Parent), m
		}
	} else if r.Parent != "" {
		return "CONFLICT", "A country has no parent.", m
	}
	if v := m["short_code"]; v != "" && c.Parent == "state" && !strings.HasPrefix(v, r.Parent+"-") {
		return "CONFLICT", "The short code must start with the state code.", m
	}
	key := r.Catalogue + "|" + r.Code
	e, live := l.byCode[key]
	if !live && planned[key] {
		return "CONFLICT", "This code appears twice in the package.", m
	}
	if v := m["short_code"]; v != "" {
		if other, ok := l.short[v]; ok && other != r.Code {
			return "CONFLICT", "Short code " + v + " is already used by " + other + ".", m
		}
	}
	if v := m["lgd_code"]; v != "" {
		rt := m["record_type"]
		if other, ok := l.lgd[r.Catalogue+"|"+rt+"|"+v]; ok && other != r.Code {
			return "CONFLICT", "LGD code " + v + " is already used by " + other + ".", m
		}
		// A saved village with no record type and the same LGD code is ambiguous.
		if rt != "" {
			if other, ok := l.lgd[r.Catalogue+"||"+v]; ok && other != r.Code {
				return "CONFLICT", "LGD code " + v + " is already saved as " + other + " with no record type. Match it by hand.", m
			}
		}
	}
	incoming := sourceIdentity(r.Catalogue, r.Code, m["source_id"], m["lgd_code"], m["record_type"])
	if incoming != "" {
		if other, ok := l.bySource[r.Catalogue+"|"+incoming]; ok && other != r.Code {
			shown := m["source_id"]
			if shown == "" {
				shown = m["lgd_code"]
			}
			if shown == "" {
				shown = r.Code
			}
			return "CONFLICT", "Source id " + shown + " is already used by " + other + ".", m
		}
	}
	if !live {
		for _, other := range l.byName[r.Catalogue+"|"+r.Parent+"|"+strings.ToLower(r.Name)] {
			if other == r.Code {
				continue
			}
			saved := l.byCode[r.Catalogue+"|"+other]
			savedID := sourceIdentity(r.Catalogue, saved.Code, saved.Geo["source_id"], saved.Geo["lgd_code"], saved.Geo["record_type"])
			if sameOfficialName(r.Catalogue) && incoming != "" && savedID != "" && incoming != savedID {
				continue
			}
			return "CONFLICT", "The same name is already saved under this parent as " + other + ". Match it by hand; an import never merges by name.", m
		}
		return "ADD", "", m
	}
	if !e.Active {
		return "CONFLICT", "The saved entry is inactive. Make it active first.", m
	}
	if c.ParentRequired && !strings.EqualFold(e.Parent, r.Parent) {
		return "CONFLICT", fmt.Sprintf("The saved entry is under %s, not %s. An import never moves an entry.", e.Parent, r.Parent), m
	}
	if e.Name != r.Name {
		return "CONFLICT", fmt.Sprintf("The saved name is %q. An import never renames an entry.", e.Name), m
	}
	enrich := false
	check := func(label, saved, in string) string {
		if in == "" {
			return ""
		}
		if saved == "" {
			enrich = true
			return ""
		}
		if saved != in {
			return fmt.Sprintf("The saved %s is %q; the package says %q. The saved value is kept.", label, saved, in)
		}
		return ""
	}
	if why := check(c.RefLabel, e.Ref, m["ref"]); why != "" {
		return "CONFLICT", why, m
	}
	for _, k := range []string{"state_type", "capital", "capital_role", "additional_capital", "additional_capital_role", "short_code", "lgd_code", "source", "confidence", "link_basis", "record_type", "source_id"} {
		if why := check(strings.ReplaceAll(k, "_", " "), e.Geo[k], m[k]); why != "" {
			return "CONFLICT", why, m
		}
	}
	for _, a := range splitAliases(m["aliases"]) {
		if !hasAlias(e.Aliases, a) {
			enrich = true
		}
	}
	if enrich {
		return "ENRICH", "", m
	}
	return "EXISTING", "", m
}

func composeSource(m map[string]string) string {
	var parts []string
	if v := m["source"]; v != "" {
		parts = append(parts, v)
	}
	for _, k := range []string{"source_kind", "source_id", "source_url", "metadata_source_url", "district_match"} {
		if v := m[k]; v != "" {
			parts = append(parts, k+"="+v)
		}
	}
	return strings.Join(parts, "; ")
}

func splitAliases(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\x1f")
}

func hasAlias(have []string, want string) bool {
	for _, a := range have {
		if strings.EqualFold(a, want) {
			return true
		}
	}
	return false
}

// planPackage reads the package once and decides every row. stage, when set, receives each decided
// row for staging.
func planPackage(src *geoSource, live *geoLive, stage func(seq int, r geoRow, action, reason string, m map[string]string) error) (*GeoSummary, error) {
	sum := &GeoSummary{Files: map[string]int{}, Notes: []GeoNote{}}
	counts := map[string]*GeoCount{}
	planned := map[string]bool{}
	seq := 0
	files, err := src.each(func(r geoRow) error {
		seq++
		var action, reason string
		var m map[string]string
		resolved := true
		if c, ok := refByCat(r.Catalogue); ok && r.Parent != "" {
			parent, why := live.resolveCode(c.Parent, r.Parent)
			if why != "" {
				action, reason, m, resolved = "CONFLICT", why, r.Meta, false
			} else {
				r.Parent = parent
			}
		}
		if resolved {
			if code, why := live.resolveCode(r.Catalogue, r.Code); why != "" {
				action, reason, m, resolved = "CONFLICT", why, r.Meta, false
			} else {
				r.Code = code
			}
		}
		if resolved {
			action, reason, m = decide(live, r, planned)
		}
		if action == "ADD" || action == "ENRICH" || action == "EXISTING" {
			planned[r.Catalogue+"|"+r.Code] = true
			if !live.has(r.Catalogue, r.Code) {
				// A row added earlier in the package is a parent for later rows.
				live.addPlanned(r, m)
			} else if action == "ENRICH" {
				live.enrich(r, m)
			}
		}
		state := r.State
		if state == "" {
			state = stateOf(live, r)
		}
		k := state + "|" + r.Catalogue
		if counts[k] == nil {
			counts[k] = &GeoCount{State: state, Catalogue: r.Catalogue}
		}
		gc := counts[k]
		gc.Rows++
		sum.Rows++
		switch action {
		case "ADD":
			gc.Additions++
			sum.Additions++
		case "EXISTING":
			gc.Existing++
			sum.Existing++
		case "ENRICH":
			gc.Enriched++
			sum.Enriched++
		case "CONFLICT":
			gc.Conflicts++
			sum.Conflicts++
		case "REVIEW":
			gc.Review++
			sum.Review++
		}
		if m["link_basis"] == "COORDINATE" {
			sum.CoordinateLinks++
			if len(sum.CoordinateNotes) < geoSample {
				sum.CoordinateNotes = append(sum.CoordinateNotes, GeoNote{File: r.File, Line: r.Line, Catalogue: r.Catalogue, Code: r.Code, Name: r.Name, Action: action, Reason: reason,
					Source: m["source"], Confidence: m["confidence"], LinkBasis: m["link_basis"], Parent: r.Parent, Pin: m["ref"]})
			}
		}
		if (action == "CONFLICT" || action == "REVIEW" || m["link_basis"] == "COORDINATE" || r.Catalogue == "police_station" && m["source"] != "") && len(sum.Notes) < geoSample {
			sum.Notes = append(sum.Notes, GeoNote{File: r.File, Line: r.Line, Catalogue: r.Catalogue, Code: r.Code, Name: r.Name, Action: action, Reason: reason,
				Source: m["source"], Confidence: m["confidence"], LinkBasis: m["link_basis"], Parent: r.Parent, Pin: m["ref"]})
		}
		if stage != nil {
			return stage(seq, r, action, reason, m)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sum.Files = files
	sum.Reports = map[string]int{}
	for _, f := range src.files {
		_, kind, ok := fileKind(f)
		if !ok {
			continue
		}
		switch kind {
		case "review":
			sum.Review += files[f.name]
		case "report":
			sum.Reports[f.name] = files[f.name]
		}
	}
	for _, gc := range counts {
		sum.Counts = append(sum.Counts, *gc)
	}
	sort.Slice(sum.Counts, func(i, j int) bool {
		if sum.Counts[i].State != sum.Counts[j].State {
			return sum.Counts[i].State < sum.Counts[j].State
		}
		return orderOf(sum.Counts[i].Catalogue) < orderOf(sum.Counts[j].Catalogue)
	})
	return sum, nil
}

func orderOf(cat string) int {
	for i, c := range geoOrder {
		if c == cat {
			return i
		}
	}
	return len(geoOrder)
}

func (l *geoLive) has(cat, code string) bool { _, ok := l.byCode[cat+"|"+code]; return ok }

func (l *geoLive) addPlanned(r geoRow, m map[string]string) {
	g := map[string]string{}
	for k, v := range m {
		g[k] = v
	}
	l.add(r.Catalogue, liveEntry{Code: r.Code, Name: r.Name, Parent: r.Parent, Ref: m["ref"], Active: true, Aliases: splitAliases(m["aliases"]), Geo: g})
}

func (l *geoLive) enrich(r geoRow, m map[string]string) {
	e := l.byCode[r.Catalogue+"|"+r.Code]
	if e.Ref == "" {
		e.Ref = m["ref"]
	}
	for k, v := range m {
		if e.Geo[k] == "" {
			e.Geo[k] = v
		}
	}
	for _, a := range splitAliases(m["aliases"]) {
		if !hasAlias(e.Aliases, a) {
			e.Aliases = append(e.Aliases, a)
		}
	}
	l.add(r.Catalogue, e)
}

// stateOf walks parents up to the state.
func stateOf(l *geoLive, r geoRow) string {
	if r.Catalogue == "state" {
		return r.Code
	}
	if r.Catalogue == "country" {
		return ""
	}
	cat, code := r.Catalogue, r.Parent
	for i := 0; i < 4; i++ {
		c, _ := refByCat(cat)
		if c.Parent == "state" {
			return code
		}
		if c.Parent == "" || c.Parent == "country" {
			return ""
		}
		p, ok := l.byCode[c.Parent+"|"+code]
		if !ok {
			return ""
		}
		cat, code = c.Parent, p.Parent
	}
	return ""
}

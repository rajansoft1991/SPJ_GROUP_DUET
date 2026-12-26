package masters

// Duet D2.3 (UAT assignment of 26 December 2026): a group Party's addresses, contacts, identity
// extras and private attachments (migration 00092). Changing any of them changes the Party for every
// company of the group, so it needs the right to edit parties given at the group; a user without it
// may still read them with View. Rules kept here so the form and an import agree:
//
//   - an Indian mobile or WhatsApp number is 10 digits starting 6 to 9; another country or a landline
//     names its country code; Mobile and WhatsApp are separate fields
//   - an email keeps its local part as typed and lower-cases only the domain; a website lower-cases
//     only its host and keeps its path and query
//   - PAN, GSTIN and TAN are upper case and format-checked; an outside check (verified or failed)
//     needs its source and date and is never inferred from the format
//   - geography comes from the group catalogue: each chosen level must sit under the one above it
//   - an attachment is at most 100 KB, its type read from its bytes (JPEG, PNG, WebP or PDF), shown
//     with a masked reference, downloaded only with View and Download on parties; raw Aadhaar is not
//     collected

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

var (
	indianMobile = regexp.MustCompile(`^[6-9][0-9]{9}$`)
	otherPhone   = regexp.MustCompile(`^[0-9]{6,15}$`)
	countryCode  = regexp.MustCompile(`^[1-9][0-9]{0,3}$`)
	TANPattern   = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}[A-Z]$`)
	aadhaarLike  = regexp.MustCompile(`(^|[^0-9])[2-9][0-9]{3}\s?[0-9]{4}\s?[0-9]{4}([^0-9]|$)`)
)

// Phone checks one phone field: digits only once spaces and dashes are removed.
func Phone(raw, country string, landline bool) (string, string) {
	d := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(raw))
	d = strings.TrimPrefix(d, "+")
	if d == "" {
		return "", ""
	}
	if country == "91" && !landline {
		// +91 98765 43210 and 098765 43210 are the same number; a 10-digit number is kept as typed.
		if len(d) == 12 && strings.HasPrefix(d, "91") {
			d = d[2:]
		} else if len(d) == 11 && strings.HasPrefix(d, "0") {
			d = d[1:]
		}
		if !indianMobile.MatchString(d) {
			return d, "An Indian mobile number has 10 digits starting with 6, 7, 8 or 9."
		}
		return d, ""
	}
	if !otherPhone.MatchString(d) {
		return d, "Use 6 to 15 digits."
	}
	return d, ""
}

// Email lower-cases the domain of an address and keeps its local part.
func Email(raw string) (string, string) {
	e := strings.TrimSpace(raw)
	if e == "" {
		return "", ""
	}
	at := strings.LastIndexByte(e, '@')
	if at < 1 || at == len(e)-1 || strings.ContainsAny(e, " \t") {
		return e, "Enter an email address such as name@example.com."
	}
	e = e[:at+1] + strings.ToLower(e[at+1:])
	if !regexp.MustCompile(`^[^@\s]+@[a-z0-9.-]+\.[a-z]{2,}$`).MatchString(e) {
		return e, "Enter an email address such as name@example.com."
	}
	return e, ""
}

// Website lower-cases the scheme and host of an address and keeps its path and query.
func Website(raw string) (string, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") || u.User != nil {
		return raw, "Enter a website such as https://example.com."
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	out := u.String()
	if utf8.RuneCountInString(out) > 200 {
		return raw, "Use up to 200 characters."
	}
	return out, ""
}

// ---- Identity extras ----

type partyIdentity struct {
	Version     int     `json:"version"`
	Website     *string `json:"website"`
	TAN         *string `json:"tan"`
	PANCheck    *string `json:"panCheck"`
	CheckSource *string `json:"panCheckSource"`
	CheckDate   *string `json:"panCheckDate"`
}

// PartyExtras is what D2.3 adds to a Party for the form.
type PartyExtras struct {
	Website     *string    `json:"website"`
	TAN         *string    `json:"tan"`
	PANCheck    string     `json:"panCheck"`
	CheckSource *string    `json:"panCheckSource"`
	CheckDate   *time.Time `json:"panCheckDate"`
}

func (h *Handler) partyContactRoutes(r chi.Router) {
	r.Get("/{partyID}/details", h.partyDetails)
	r.Put("/{partyID}/identity", h.updatePartyIdentity)
	r.Post("/{partyID}/addresses", h.saveAddress)
	r.Put("/{partyID}/addresses/{addressID}", h.saveAddress)
	r.Post("/{partyID}/contacts", h.saveContact)
	r.Put("/{partyID}/contacts/{contactID}", h.saveContact)
	r.Post("/{partyID}/attachments", h.addAttachment)
	r.With(authz.ProtectDownload).Get("/{partyID}/attachments/{attachmentID}", h.downloadAttachment)
	r.Delete("/{partyID}/attachments/{attachmentID}", h.removeAttachment)
}

func partyID(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "partyID"))
	return id, err == nil
}

// editParty opens a party for change: it must exist in this group and the user needs Edit at the group.
func editParty(q *req, tx pgx.Tx, id uuid.UUID) (Party, error) {
	p, err := getParty(q, tx, id, true)
	if err != nil {
		return p, err
	}
	can, err := q.rightsOn(tx, ResParty)
	if err != nil {
		return p, err
	}
	if !can.Edit {
		return p, forbidden("Changing a party changes it for every company of the group, so it needs the right to edit parties given at the group.")
	}
	return p, nil
}

func (h *Handler) updatePartyIdentity(w http.ResponseWriter, r *http.Request) {
	id, ok := partyID(r)
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	var in partyIdentity
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	var site, tan *string
	if in.Website != nil {
		if s, bad := Website(*in.Website); bad != "" {
			f["website"] = bad
		} else if s != "" {
			site = &s
		}
	}
	if in.TAN != nil {
		t := strings.ToUpper(strings.TrimSpace(*in.TAN))
		if t != "" && !TANPattern.MatchString(t) {
			f["tan"] = "A TAN is four letters, five digits and a letter, such as RANA12345B."
		} else if t != "" {
			tan = &t
		}
	}
	check := "not_checked"
	var source *string
	var date *time.Time
	if in.PANCheck != nil {
		check = *in.PANCheck
		if check != "not_checked" && check != "verified" && check != "failed" {
			f["panCheck"] = "Choose not checked, verified or failed."
		}
		if check != "not_checked" {
			if in.CheckSource == nil || utf8.RuneCountInString(strings.TrimSpace(*in.CheckSource)) < 2 {
				f["panCheckSource"] = "Say where the PAN was checked, such as the Income Tax portal."
			} else {
				s := strings.TrimSpace(*in.CheckSource)
				source = &s
			}
			if in.CheckDate == nil {
				f["panCheckDate"] = "Enter the date of the check."
			} else if d, err := time.Parse("2006-01-02", *in.CheckDate); err != nil || d.After(time.Now()) {
				f["panCheckDate"] = "Enter the date of the check, not a future date."
			} else {
				date = &d
			}
		}
	}
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	var out PartyExtras
	err := h.tx(q, func(tx pgx.Tx) error {
		p, err := editParty(q, tx, id)
		if err != nil {
			return err
		}
		if p.Version != in.Version {
			return partyConflict{now: p}
		}
		if check != "not_checked" && p.PAN == nil {
			return fieldErrors{"panCheck": "Add the PAN before recording a check of it."}
		}
		var old PartyExtras
		if err := tx.QueryRow(q.ctx, `SELECT website, tan, pan_check, pan_check_source, pan_check_date FROM parties WHERE id = $1`, id).
			Scan(&old.Website, &old.TAN, &old.PANCheck, &old.CheckSource, &old.CheckDate); err != nil {
			return err
		}
		if in.Website == nil {
			site = old.Website
		}
		if in.TAN == nil {
			tan = old.TAN
		}
		if in.PANCheck == nil {
			check, source = old.PANCheck, old.CheckSource
			date = old.CheckDate
		}
		details := map[string]any{"code": p.Code}
		if deref(site) != deref(old.Website) {
			details["website"] = map[string]any{"from": old.Website, "to": site}
		}
		if deref(tan) != deref(old.TAN) {
			details["tan"] = map[string]any{"from": old.TAN, "to": tan}
		}
		if check != old.PANCheck {
			details["panCheck"] = map[string]any{"from": old.PANCheck, "to": check, "source": source}
		}
		if len(details) > 1 {
			if _, err := tx.Exec(q.ctx, `UPDATE parties SET website = $2, tan = $3, pan_check = $4, pan_check_source = $5, pan_check_date = $6,
				updated_by = $7, updated_at = now(), version = version + 1 WHERE id = $1`, id, site, tan, check, source, date, q.p.UserID); err != nil {
				return err
			}
			q.auditParty(tx, "identity_changed", id.String(), details)
		}
		out = PartyExtras{Website: site, TAN: tan, PANCheck: check, CheckSource: source, CheckDate: date}
		return nil
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ---- Addresses ----

// Address is one address of a Party.
type Address struct {
	ID          uuid.UUID  `json:"id"`
	Purpose     string     `json:"purpose"`
	Label       *string    `json:"label"`
	Line1       string     `json:"line1"`
	Line2       *string    `json:"line2"`
	Line3       *string    `json:"line3"`
	Area        string     `json:"area"`
	Place       *Ref       `json:"place"`
	State       *Ref       `json:"state"`
	District    *Ref       `json:"district"`
	SubDistrict *Ref       `json:"subDistrict"`
	Block       *Ref       `json:"block"`
	Police      *Ref       `json:"policeStation"`
	PostOffice  *Ref       `json:"postOffice"`
	PIN         *string    `json:"pin"`
	ValidFrom   time.Time  `json:"validFrom"`
	ValidTo     *time.Time `json:"validTo"`
	Version     int        `json:"version"`
}

type addressInput struct {
	Version       int        `json:"version"`
	Purpose       string     `json:"purpose"`
	Label         *string    `json:"label"`
	Line1         string     `json:"line1"`
	Line2         *string    `json:"line2"`
	Line3         *string    `json:"line3"`
	Area          string     `json:"area"`
	PlaceID       *uuid.UUID `json:"placeId"`
	StateID       *uuid.UUID `json:"stateId"`
	DistrictID    *uuid.UUID `json:"districtId"`
	SubDistrictID *uuid.UUID `json:"subDistrictId"`
	BlockID       *uuid.UUID `json:"blockId"`
	PoliceID      *uuid.UUID `json:"policeStationId"`
	PostOfficeID  *uuid.UUID `json:"postOfficeId"`
	PIN           *string    `json:"pin"`
	ValidFrom     *string    `json:"validFrom"`
	ValidTo       *string    `json:"validTo"`
}

func optText(p *string, max int, field string, f fieldErrors) *string {
	if p == nil {
		return nil
	}
	s := strings.Join(strings.Fields(*p), " ")
	if s == "" {
		return nil
	}
	if utf8.RuneCountInString(s) > max {
		f[field] = fmt.Sprintf("Use up to %d characters.", max)
	}
	return &s
}

// geoChain checks the chosen levels: each one live, of its kind, and under the level above it.
func geoChain(q *req, tx pgx.Tx, in *addressInput) (fieldErrors, error) {
	type level struct {
		id     *uuid.UUID
		cat    string
		field  string
		parent *uuid.UUID
	}
	f := fieldErrors{}
	read := func(id uuid.UUID) (string, *uuid.UUID, bool, error) {
		var cat string
		var parent *uuid.UUID
		var live bool
		err := tx.QueryRow(q.ctx, `SELECT catalogue, parent_id, deleted_at IS NULL AND is_active FROM reference_entries WHERE id = $1 AND group_id = $2`, id, q.group).
			Scan(&cat, &parent, &live)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil, false, nil
		}
		return cat, parent, live, err
	}
	levels := []level{
		{in.StateID, "state", "stateId", nil},
		{in.DistrictID, "district", "districtId", in.StateID},
		{in.SubDistrictID, "sub_district", "subDistrictId", in.DistrictID},
		{in.BlockID, "block", "blockId", in.DistrictID},
		{in.PoliceID, "police_station", "policeStationId", in.DistrictID},
		{in.PostOfficeID, "post_office", "postOfficeId", in.DistrictID},
	}
	for _, l := range levels {
		if l.id == nil {
			continue
		}
		cat, parent, live, err := read(*l.id)
		if err != nil {
			return nil, err
		}
		spec, _ := refByCat(l.cat)
		switch {
		case cat != l.cat || !live:
			f[l.field] = fmt.Sprintf("Choose an active %s from the group's list.", spec.Noun)
		case l.parent != nil && (parent == nil || *parent != *l.parent):
			f[l.field] = fmt.Sprintf("This %s is not in the chosen %s.", spec.Noun, map[string]string{"district": "state"}[l.cat]+orDistrict(l.cat))
		}
	}
	if in.PlaceID != nil {
		cat, parent, live, err := read(*in.PlaceID)
		if err != nil {
			return nil, err
		}
		switch {
		case (cat != "village" && cat != "town") || !live:
			f["placeId"] = "Choose an active village, panchayat or town from the group's list."
		case cat == "village" && in.BlockID != nil && (parent == nil || *parent != *in.BlockID):
			f["placeId"] = "This village is not in the chosen block."
		case cat == "town" && in.DistrictID != nil && (parent == nil || *parent != *in.DistrictID):
			f["placeId"] = "This town is not in the chosen district."
		}
	}
	if in.PostOfficeID != nil && in.PIN != nil {
		var pin *string
		if err := tx.QueryRow(q.ctx, `SELECT ref FROM reference_entries WHERE id = $1`, *in.PostOfficeID).Scan(&pin); err == nil && pin != nil && *pin != *in.PIN {
			f["pin"] = fmt.Sprintf("The chosen post office has PIN %s.", *pin)
		}
	}
	return f, nil
}

func orDistrict(cat string) string {
	if cat == "district" {
		return ""
	}
	if cat == "block" || cat == "sub_district" || cat == "police_station" || cat == "post_office" {
		return "district"
	}
	return ""
}

func (h *Handler) saveAddress(w http.ResponseWriter, r *http.Request) {
	pid, ok := partyID(r)
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	var aid *uuid.UUID
	if s := chi.URLParam(r, "addressID"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, "not_found", "This address was not found.")
			return
		}
		aid = &id
	}
	var in addressInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	switch in.Purpose {
	case "billing", "delivery", "office", "registered", "other":
	default:
		f["purpose"] = "Choose billing, delivery, office, registered or other."
	}
	if in.Area == "" {
		in.Area = "urban"
	}
	if in.Area != "urban" && in.Area != "rural" {
		f["area"] = "Choose urban or rural."
	}
	in.Line1 = strings.Join(strings.Fields(in.Line1), " ")
	if in.Line1 == "" {
		f["line1"] = "Enter address line 1."
	} else if utf8.RuneCountInString(in.Line1) > 120 {
		f["line1"] = "Use up to 120 characters."
	}
	label := optText(in.Label, 60, "label", f)
	line2 := optText(in.Line2, 120, "line2", f)
	line3 := optText(in.Line3, 120, "line3", f)
	if in.PIN != nil {
		p := strings.TrimSpace(*in.PIN)
		if p == "" {
			in.PIN = nil
		} else if !pinCode.MatchString(p) {
			f["pin"] = "A PIN is six digits, not starting with 0."
		} else {
			in.PIN = &p
		}
	}
	from := time.Now().In(time.FixedZone("IST", 330*60)).Truncate(24 * time.Hour)
	var to *time.Time
	if in.ValidFrom != nil && *in.ValidFrom != "" {
		d, err := time.Parse("2006-01-02", *in.ValidFrom)
		if err != nil {
			f["validFrom"] = "Enter the date this address applies from."
		}
		from = d
	}
	if in.ValidTo != nil && *in.ValidTo != "" {
		d, err := time.Parse("2006-01-02", *in.ValidTo)
		if err != nil || d.Before(from) {
			f["validTo"] = "The end comes on or after the start."
		}
		to = &d
	}
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	var out Address
	err := h.tx(q, func(tx pgx.Tx) error {
		p, err := editParty(q, tx, pid)
		if err != nil {
			return err
		}
		gf, err := geoChain(q, tx, &in)
		if err != nil {
			return err
		}
		if len(gf) > 0 {
			return gf
		}
		details := map[string]any{"code": p.Code, "purpose": in.Purpose, "line1": in.Line1}
		var id uuid.UUID
		if aid == nil {
			if id, err = uuid.NewV7(); err != nil {
				return err
			}
			_, err = tx.Exec(q.ctx, `INSERT INTO party_addresses (id, group_id, party_id, purpose, label, line1, line2, line3, area, geo_id, state_id,
				district_id, sub_district_id, block_id, police_station_id, post_office_id, pin, valid_from, valid_to, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)`,
				id, q.group, pid, in.Purpose, label, in.Line1, line2, line3, in.Area, in.PlaceID, in.StateID, in.DistrictID, in.SubDistrictID,
				in.BlockID, in.PoliceID, in.PostOfficeID, in.PIN, from, to, q.p.UserID)
			if err != nil {
				return err
			}
			q.auditParty(tx, "address_added", pid.String(), details)
		} else {
			id = *aid
			var version int
			err := tx.QueryRow(q.ctx, `SELECT version FROM party_addresses WHERE id = $1 AND party_id = $2 FOR UPDATE`, id, pid).Scan(&version)
			if err != nil {
				return err
			}
			if version != in.Version {
				return &httpx.Problem{Status: http.StatusConflict, Code: "changed_meanwhile", Message: "Someone else changed this address. Open it again."}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE party_addresses SET purpose = $3, label = $4, line1 = $5, line2 = $6, line3 = $7, area = $8, geo_id = $9,
				state_id = $10, district_id = $11, sub_district_id = $12, block_id = $13, police_station_id = $14, post_office_id = $15, pin = $16,
				valid_from = $17, valid_to = $18, updated_by = $19, updated_at = now(), version = version + 1 WHERE id = $1 AND party_id = $2`,
				id, pid, in.Purpose, label, in.Line1, line2, line3, in.Area, in.PlaceID, in.StateID, in.DistrictID, in.SubDistrictID, in.BlockID,
				in.PoliceID, in.PostOfficeID, in.PIN, from, to, q.p.UserID); err != nil {
				return err
			}
			q.auditParty(tx, "address_changed", pid.String(), details)
		}
		list, err := addressesOf(q, tx, pid)
		for _, a := range list {
			if a.ID == id {
				out = a
			}
		}
		return err
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	status := http.StatusOK
	if aid == nil {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, out)
}

func addressesOf(q *req, tx pgx.Tx, pid uuid.UUID) ([]Address, error) {
	ref := func(alias string) string {
		return fmt.Sprintf(`%[1]s.id, %[1]s.code, %[1]s.name, COALESCE(%[1]s.is_active AND %[1]s.deleted_at IS NULL, false)`, alias)
	}
	rows, err := tx.Query(q.ctx, `
		SELECT a.id, a.purpose, a.label, a.line1, a.line2, a.line3, a.area, a.pin, a.valid_from, a.valid_to, a.version,
		       `+ref("g")+`, `+ref("s")+`, `+ref("d")+`, `+ref("sd")+`, `+ref("b")+`, `+ref("ps")+`, `+ref("po")+`
		  FROM party_addresses a
		  LEFT JOIN reference_entries g ON g.id = a.geo_id LEFT JOIN reference_entries s ON s.id = a.state_id
		  LEFT JOIN reference_entries d ON d.id = a.district_id LEFT JOIN reference_entries sd ON sd.id = a.sub_district_id
		  LEFT JOIN reference_entries b ON b.id = a.block_id LEFT JOIN reference_entries ps ON ps.id = a.police_station_id
		  LEFT JOIN reference_entries po ON po.id = a.post_office_id
		 WHERE a.party_id = $1 ORDER BY a.purpose, a.valid_from DESC, a.created_at`, pid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Address, error) {
		var a Address
		refs := make([][4]any, 7)
		targets := []any{&a.ID, &a.Purpose, &a.Label, &a.Line1, &a.Line2, &a.Line3, &a.Area, &a.PIN, &a.ValidFrom, &a.ValidTo, &a.Version}
		ids := make([]*uuid.UUID, 7)
		codes := make([]*string, 7)
		names := make([]*string, 7)
		act := make([]bool, 7)
		for i := range refs {
			targets = append(targets, &ids[i], &codes[i], &names[i], &act[i])
		}
		if err := r.Scan(targets...); err != nil {
			return a, err
		}
		dst := []**Ref{&a.Place, &a.State, &a.District, &a.SubDistrict, &a.Block, &a.Police, &a.PostOffice}
		for i := range dst {
			if ids[i] != nil {
				*dst[i] = &Ref{ID: *ids[i], Code: deref(codes[i]), Name: deref(names[i]), Active: act[i]}
			}
		}
		return a, nil
	})
}

// ---- Contacts ----

// Contact is one contact person of a Party.
type Contact struct {
	ID          uuid.UUID  `json:"id"`
	Purpose     string     `json:"purpose"`
	Name        string     `json:"name"`
	Designation *string    `json:"designation"`
	Mobile1     string     `json:"mobile1"`
	Mobile2     *string    `json:"mobile2"`
	Mobile3     *string    `json:"mobile3"`
	Mobile4     *string    `json:"mobile4"`
	WhatsApp    *string    `json:"whatsapp"`
	Landline    *string    `json:"landline"`
	CountryCode string     `json:"countryCode"`
	Email       *string    `json:"email"`
	ValidFrom   time.Time  `json:"validFrom"`
	ValidTo     *time.Time `json:"validTo"`
	Version     int        `json:"version"`
}

type contactInput struct {
	Version     int     `json:"version"`
	Purpose     string  `json:"purpose"`
	Name        string  `json:"name"`
	Designation *string `json:"designation"`
	Mobile1     string  `json:"mobile1"`
	Mobile2     *string `json:"mobile2"`
	Mobile3     *string `json:"mobile3"`
	Mobile4     *string `json:"mobile4"`
	WhatsApp    *string `json:"whatsapp"`
	Landline    *string `json:"landline"`
	CountryCode string  `json:"countryCode"`
	Email       *string `json:"email"`
}

func (in *contactInput) clean() (fieldErrors, []*string) {
	f := fieldErrors{}
	if in.Purpose == "" {
		in.Purpose = "main"
	}
	switch in.Purpose {
	case "main", "accounts", "sales", "purchase", "dispatch", "other":
	default:
		f["purpose"] = "Choose main, accounts, sales, purchase, dispatch or other."
	}
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if in.Name == "" {
		f["name"] = "Enter the contact's name."
	} else if utf8.RuneCountInString(in.Name) > 80 {
		f["name"] = "Use up to 80 characters."
	}
	in.Designation = optText(in.Designation, 60, "designation", f)
	if in.CountryCode == "" {
		in.CountryCode = "91"
	}
	in.CountryCode = strings.TrimPrefix(strings.TrimSpace(in.CountryCode), "+")
	if !countryCode.MatchString(in.CountryCode) {
		f["countryCode"] = "Enter the country code, such as 91 for India."
	}
	m1, bad := Phone(in.Mobile1, in.CountryCode, false)
	if m1 == "" {
		f["mobile1"] = "Enter mobile 1."
	} else if bad != "" {
		f["mobile1"] = bad
	}
	in.Mobile1 = m1
	opt := func(p *string, field string, landline bool) *string {
		if p == nil {
			return nil
		}
		v, bad := Phone(*p, in.CountryCode, landline)
		if v == "" {
			return nil
		}
		if bad != "" {
			f[field] = bad
		}
		return &v
	}
	in.Mobile2, in.Mobile3, in.Mobile4 = opt(in.Mobile2, "mobile2", false), opt(in.Mobile3, "mobile3", false), opt(in.Mobile4, "mobile4", false)
	in.WhatsApp = opt(in.WhatsApp, "whatsapp", false)
	in.Landline = opt(in.Landline, "landline", true)
	if in.Email != nil {
		e, bad := Email(*in.Email)
		if bad != "" {
			f["email"] = bad
		}
		if e == "" {
			in.Email = nil
		} else {
			in.Email = &e
		}
	}
	return f, nil
}

func (h *Handler) saveContact(w http.ResponseWriter, r *http.Request) {
	pid, ok := partyID(r)
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	var cid *uuid.UUID
	if s := chi.URLParam(r, "contactID"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, "not_found", "This contact was not found.")
			return
		}
		cid = &id
	}
	var in contactInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if f, _ := in.clean(); len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	var out Contact
	err := h.tx(q, func(tx pgx.Tx) error {
		p, err := editParty(q, tx, pid)
		if err != nil {
			return err
		}
		id := uuid.Nil
		if cid == nil {
			if id, err = uuid.NewV7(); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO party_contacts (id, group_id, party_id, purpose, name, designation, mobile1, mobile2, mobile3, mobile4,
				whatsapp, landline, country_code, email, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
				id, q.group, pid, in.Purpose, in.Name, in.Designation, in.Mobile1, in.Mobile2, in.Mobile3, in.Mobile4, in.WhatsApp, in.Landline,
				in.CountryCode, in.Email, q.p.UserID); err != nil {
				return err
			}
			q.auditParty(tx, "contact_added", pid.String(), map[string]any{"code": p.Code, "name": in.Name, "purpose": in.Purpose})
		} else {
			id = *cid
			var version int
			if err := tx.QueryRow(q.ctx, `SELECT version FROM party_contacts WHERE id = $1 AND party_id = $2 FOR UPDATE`, id, pid).Scan(&version); err != nil {
				return err
			}
			if version != in.Version {
				return &httpx.Problem{Status: http.StatusConflict, Code: "changed_meanwhile", Message: "Someone else changed this contact. Open it again."}
			}
			// Hidden mobiles and email are kept unless the form sends them: a switch that hides them never deletes them.
			if _, err := tx.Exec(q.ctx, `UPDATE party_contacts SET purpose = $3, name = $4, designation = $5, mobile1 = $6,
				mobile2 = COALESCE($7, mobile2), mobile3 = COALESCE($8, mobile3), mobile4 = COALESCE($9, mobile4), whatsapp = $10, landline = $11,
				country_code = $12, email = COALESCE($13, email), updated_by = $14, updated_at = now(), version = version + 1 WHERE id = $1 AND party_id = $2`,
				id, pid, in.Purpose, in.Name, in.Designation, in.Mobile1, in.Mobile2, in.Mobile3, in.Mobile4, in.WhatsApp, in.Landline,
				in.CountryCode, in.Email, q.p.UserID); err != nil {
				return err
			}
			q.auditParty(tx, "contact_changed", pid.String(), map[string]any{"code": p.Code, "name": in.Name, "purpose": in.Purpose})
		}
		list, err := contactsOf(q, tx, pid)
		for _, c := range list {
			if c.ID == id {
				out = c
			}
		}
		return err
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	status := http.StatusOK
	if cid == nil {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, out)
}

func contactsOf(q *req, tx pgx.Tx, pid uuid.UUID) ([]Contact, error) {
	rows, err := tx.Query(q.ctx, `SELECT id, purpose, name, designation, mobile1, mobile2, mobile3, mobile4, whatsapp, landline, country_code, email,
		valid_from, valid_to, version FROM party_contacts WHERE party_id = $1 ORDER BY purpose, created_at`, pid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Contact, error) {
		var c Contact
		err := r.Scan(&c.ID, &c.Purpose, &c.Name, &c.Designation, &c.Mobile1, &c.Mobile2, &c.Mobile3, &c.Mobile4, &c.WhatsApp, &c.Landline,
			&c.CountryCode, &c.Email, &c.ValidFrom, &c.ValidTo, &c.Version)
		return c, err
	})
}

// ---- Attachments ----

// Attachment is one private file of a Party, without its bytes.
type Attachment struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Reference *string   `json:"reference"` // masked: only the last four characters shown
	MIME      string    `json:"mime"`
	Size      int       `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	CreatedBy *string   `json:"createdBy"`
}

// MaxAttachment is the largest photo or document a Party may hold.
const MaxAttachment = 100 * 1024

// sniff names the type of a file from its first bytes, or "" when it is not an allowed type.
func sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(b) > 12 && bytes.Equal(b[0:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "image/webp"
	case bytes.HasPrefix(b, []byte("%PDF-")):
		return "application/pdf"
	}
	return ""
}

// MaskReference keeps the last four characters of a document number.
func MaskReference(s *string) *string {
	if s == nil {
		return nil
	}
	r := []rune(*s)
	if len(r) <= 4 {
		m := strings.Repeat("•", len(r))
		return &m
	}
	m := strings.Repeat("•", len(r)-4) + string(r[len(r)-4:])
	return &m
}

func (h *Handler) addAttachment(w http.ResponseWriter, r *http.Request) {
	pid, ok := partyID(r)
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 200*1024)
	var in struct {
		Kind      string  `json:"kind"`
		Title     string  `json:"title"`
		Reference *string `json:"reference"`
		Content   string  `json:"content"` // base64
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	switch in.Kind {
	case "photo", "pan_card", "gst_certificate", "cancelled_cheque", "trade_licence", "agreement", "other":
	case "aadhaar":
		f["kind"] = "Aadhaar copies are not collected."
	default:
		f["kind"] = "Choose the kind of document."
	}
	in.Title = strings.Join(strings.Fields(in.Title), " ")
	if in.Title == "" || utf8.RuneCountInString(in.Title) > 80 {
		f["title"] = "Enter a title of up to 80 characters."
	}
	ref := optText(in.Reference, 40, "reference", f)
	if ref != nil && aadhaarLike.MatchString(*ref) {
		f["reference"] = "This looks like an Aadhaar number, which is not collected."
	}
	data, err := base64.StdEncoding.DecodeString(in.Content)
	mime := ""
	switch {
	case err != nil || len(data) == 0:
		f["content"] = "Choose a file."
	case len(data) > MaxAttachment:
		f["content"] = "A file can be at most 100 KB."
	default:
		if mime = sniff(data); mime == "" {
			f["content"] = "Use a JPEG, PNG or WebP photo or a PDF."
		}
	}
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	sum := sha256.Sum256(data)
	q := begin(r)
	var out Attachment
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := editParty(q, tx, pid)
		if err != nil {
			return err
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO party_attachments (id, group_id, party_id, kind, title, reference, mime, size_bytes, sha256, content, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, id, q.group, pid, in.Kind, in.Title, ref, mime, len(data), hex.EncodeToString(sum[:]), data, q.p.UserID); err != nil {
			return err
		}
		q.auditParty(tx, "attachment_added", pid.String(), map[string]any{"code": p.Code, "kind": in.Kind, "title": in.Title, "bytes": len(data)})
		out = Attachment{ID: id, Kind: in.Kind, Title: in.Title, Reference: MaskReference(ref), MIME: mime, Size: len(data), CreatedAt: time.Now()}
		return nil
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func attachmentsOf(q *req, tx pgx.Tx, pid uuid.UUID) ([]Attachment, error) {
	rows, err := tx.Query(q.ctx, `SELECT a.id, a.kind, a.title, a.reference, a.mime, a.size_bytes, a.created_at, u.full_name
		FROM party_attachments a LEFT JOIN users u ON u.id = a.created_by WHERE a.party_id = $1 AND a.removed_at IS NULL ORDER BY a.created_at`, pid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Attachment, error) {
		var a Attachment
		err := r.Scan(&a.ID, &a.Kind, &a.Title, &a.Reference, &a.MIME, &a.Size, &a.CreatedAt, &a.CreatedBy)
		a.Reference = MaskReference(a.Reference)
		return a, err
	})
}

func (h *Handler) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	pid, ok1 := partyID(r)
	aid, err := uuid.Parse(chi.URLParam(r, "attachmentID"))
	if !ok1 || err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This file was not found.")
		return
	}
	q := begin(r)
	if !q.perms.Can(ResParty, authz.Download) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "Opening a party's documents needs the right to download from parties.")
		return
	}
	var mime, title string
	var data []byte
	err = h.tx(q, func(tx pgx.Tx) error {
		if _, err := getParty(q, tx, pid, false); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT mime, title, content FROM party_attachments WHERE id = $1 AND party_id = $2 AND removed_at IS NULL`, aid, pid).
			Scan(&mime, &title, &data); err != nil {
			return err
		}
		q.auditParty(tx, "attachment_opened", pid.String(), map[string]any{"attachment": aid.String()})
		return nil
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	ext := map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp", "application/pdf": "pdf"}[mime]
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="party-document-%s.%s"`, aid.String()[:8], ext))
	_, _ = w.Write(data)
}

func (h *Handler) removeAttachment(w http.ResponseWriter, r *http.Request) {
	pid, ok1 := partyID(r)
	aid, err := uuid.Parse(chi.URLParam(r, "attachmentID"))
	if !ok1 || err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This file was not found.")
		return
	}
	q := begin(r)
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := editParty(q, tx, pid)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(q.ctx, `UPDATE party_attachments SET removed_at = now(), removed_by = $3 WHERE id = $1 AND party_id = $2 AND removed_at IS NULL`, aid, pid, q.p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		q.auditParty(tx, "attachment_removed", pid.String(), map[string]any{"code": p.Code, "attachment": aid.String()})
		return nil
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// partyDetails returns the D2.3 parts of a Party: identity extras, addresses, contacts and the list
// of attachments (masked references, no bytes).
func (h *Handler) partyDetails(w http.ResponseWriter, r *http.Request) {
	pid, ok := partyID(r)
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	q := begin(r)
	var extras PartyExtras
	var addresses []Address
	var contacts []Contact
	var files []Attachment
	var can rights
	err := h.tx(q, func(tx pgx.Tx) error {
		if _, err := getParty(q, tx, pid, false); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT website, tan, pan_check, pan_check_source, pan_check_date FROM parties WHERE id = $1`, pid).
			Scan(&extras.Website, &extras.TAN, &extras.PANCheck, &extras.CheckSource, &extras.CheckDate); err != nil {
			return err
		}
		var err error
		if addresses, err = addressesOf(q, tx, pid); err != nil {
			return err
		}
		if contacts, err = contactsOf(q, tx, pid); err != nil {
			return err
		}
		if files, err = attachmentsOf(q, tx, pid); err != nil {
			return err
		}
		can, err = q.rightsOn(tx, ResParty)
		return err
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	if addresses == nil {
		addresses = []Address{}
	}
	if contacts == nil {
		contacts = []Contact{}
	}
	if files == nil {
		files = []Attachment{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"identity": extras, "addresses": addresses, "contacts": contacts, "attachments": files,
		"can": map[string]bool{"edit": can.Edit, "download": q.perms.Can(ResParty, authz.Download)}})
}

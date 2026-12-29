package masters

// PARTY-01: the group Party identity (Rajan, 21 December 2026). One party per PAN in the group; a
// GSTIN needs the party's PAN and must carry it; formats and the GSTIN check character are checked;
// an unregistered party may have neither; nothing is merged by name; each registration keeps its
// evidenced valid-from date and, once cancelled, its cancelled-from date, never rewritten; a separate
// master approver approves new parties, and any change to the legal name, PAN or registrations.
// Customer and supplier roles and company accounts come in PARTY-02; customers and suppliers are not
// touched here.

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/audit"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/tax"
)

// ResParty is the screen of the Party master.
const ResParty = "master.party"

const maxPartyGSTINs = 40

var (
	partyCodePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{1,19}$`)
	// PANPattern: 5 letters (the 4th is the holder type), 4 digits, a letter.
	PANPattern = regexp.MustCompile(`^[A-Z]{3}[ABCEFGHJLPT][A-Z][0-9]{4}[A-Z]$`)
	// gstStart is the day GST began; no registration is older.
	gstStart = time.Date(2017, 7, 1, 0, 0, 0, 0, time.UTC)
)

// GSTINCheck is the check character of the first 14 characters of a GSTIN (the published
// mod-36 method: alternate factors 1 and 2, each product's quotient and remainder by 36 summed).
func GSTINCheck(first14 string) byte {
	return tax.GSTINCheck(first14)
}

// gstinProblem explains why a GSTIN is not valid, or "" when it is.
func gstinProblem(g string) string {
	if p := tax.GSTINProblem(g); p != "" {
		return p
	}
	if !PANPattern.MatchString(g[2:12]) {
		return "Characters 3 to 12 of a GSTIN are a PAN, and these are not."
	}
	return ""
}

// PartyGSTIN is one GST registration of a party.
type PartyGSTIN struct {
	ID            uuid.UUID `json:"id"`
	GSTIN         string    `json:"gstin"`
	StateCode     string    `json:"stateCode"`
	ValidFrom     string    `json:"validFrom"`
	CancelledFrom *string   `json:"cancelledFrom"`
	Active        bool      `json:"active"`
}

// Party is one party of the group.
type Party struct {
	ID              uuid.UUID    `json:"id"`
	Code            string       `json:"code"`
	LegalName       string       `json:"legalName"`
	TradeName       *string      `json:"tradeName"`
	PAN             *string      `json:"pan"`
	GSTINs          []PartyGSTIN `json:"gstins"`
	Active          bool         `json:"active"`
	Version         int          `json:"version"`
	Approval        string       `json:"approval"`
	SubmittedBy     *string      `json:"submittedBy"`
	SubmittedByYou  bool         `json:"submittedByYou"`
	ApprovedBy      *string      `json:"approvedBy"`
	ApprovedAt      *time.Time   `json:"approvedAt"`
	RejectionReason *string      `json:"rejectionReason"`
	CreatedAt       time.Time    `json:"createdAt"`
	UpdatedAt       *time.Time   `json:"updatedAt"`
	submitter       *uuid.UUID
}

func (h *Handler) partyRoutes(r chi.Router) {
	r.Route("/parties", func(r chi.Router) {
		r.Use(need(ResParty))
		r.Get("/", h.listParties)
		r.Get("/account-review", h.accountReview)
		r.Post("/", h.createParty)
		r.Put("/{partyID}", h.updateParty)
		r.Get("/{partyID}/history", h.partyHistory)
		h.partyAttachmentRoutes(r)
		r.Post("/{partyID}/gstins", h.addPartyGSTIN)
		r.Put("/{partyID}/gstins/{gstinID}", h.updatePartyGSTIN)
		r.Post("/{partyID}/approve", func(w http.ResponseWriter, r *http.Request) { h.decideParty(w, r, "approve") })
		r.Post("/{partyID}/reject", func(w http.ResponseWriter, r *http.Request) { h.decideParty(w, r, "reject") })
		r.Post("/{partyID}/submit", func(w http.ResponseWriter, r *http.Request) { h.decideParty(w, r, "submit") })
		r.Get("/{partyID}/accounts", h.partyAccounts)
		r.Get("/{partyID}/balances", h.partyBalances)
		r.Get("/{partyID}/ledger", h.partyLedger)
		// The shared download guard: paused exports stop here, and the session and its rights are
		// checked again before the first byte (DUET-FIX 04).
		r.With(authz.ProtectDownload).Get("/{partyID}/ledger/export", h.exportPartyLedger)
		r.Post("/{partyID}/accounts", h.linkAccount)
		r.Post("/{partyID}/accounts/new", h.newPartyAccount)
		h.partyContactRoutes(r) // D2.3: addresses, contacts, identity extras, attachments
		h.partyAliasRoutes(r)   // T21: reviewed aliases
		r.Post("/{partyID}/accounts/{role}/{accountID}/unlink", h.unlinkAccount)
	})
}

const partySelect = `SELECT p.id, p.code, p.legal_name, p.trade_name, p.pan, p.is_active, p.version,
	p.approval_status, p.submitted_by, su.full_name, ua.full_name, p.approved_at, p.rejection_reason, p.created_at, p.updated_at,
	COALESCE((SELECT json_agg(json_build_object('id', g.id, 'gstin', g.gstin, 'stateCode', g.state_code,
	                 'validFrom', to_char(g.valid_from, 'YYYY-MM-DD'), 'cancelledFrom', to_char(g.cancelled_from, 'YYYY-MM-DD'), 'active', g.is_active)
	                 ORDER BY g.is_active DESC, g.gstin)
	            FROM party_gstins g WHERE g.party_id = p.id), '[]'::json)
  FROM parties p
  LEFT JOIN users su ON su.id = p.submitted_by
  LEFT JOIN users ua ON ua.id = p.approved_by`

func scanParty(row pgx.Row) (Party, error) {
	var p Party
	err := row.Scan(&p.ID, &p.Code, &p.LegalName, &p.TradeName, &p.PAN, &p.Active, &p.Version,
		&p.Approval, &p.submitter, &p.SubmittedBy, &p.ApprovedBy, &p.ApprovedAt, &p.RejectionReason, &p.CreatedAt, &p.UpdatedAt, &p.GSTINs)
	if p.GSTINs == nil {
		p.GSTINs = []PartyGSTIN{}
	}
	return p, err
}

func getParty(q *req, tx pgx.Tx, id uuid.UUID, lock bool) (Party, error) {
	s := partySelect + ` WHERE p.id = $1 AND p.group_id = $2`
	if lock {
		s += ` FOR UPDATE OF p`
	}
	p, err := scanParty(tx.QueryRow(q.ctx, s, id, q.group))
	q.markParty(&p)
	return p, err
}

func (q *req) markParty(p *Party) {
	p.SubmittedByYou = p.submitter != nil && *p.submitter == q.p.UserID
}

func (q *req) auditParty(tx pgx.Tx, action, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "master.party_" + action,
		Entity: "party", EntityID: id, IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

type partyConflict struct{ now Party }

func (partyConflict) Error() string { return "conflict" }

func replyParty(w http.ResponseWriter, r *http.Request, err error) {
	var pc partyConflict
	switch {
	case errors.As(err, &pc):
		httpx.FailDetails(w, http.StatusConflict, "changed_meanwhile",
			"Someone else changed this party after you opened it. Check how it is now, then repeat your change.", pc.now)
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
	default:
		reply(w, r, err)
	}
}

func (h *Handler) listParties(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	status := v.Get("status")
	if status != "inactive" && status != "all" {
		status = "active"
	}
	approval := v.Get("approval")
	if approval != "pending" && approval != "approved" && approval != "rejected" {
		approval = ""
	}
	search, ok := searchTerm(v.Get("q"))
	if !ok {
		httpx.Fail(w, http.StatusBadRequest, "bad_search", fmt.Sprintf("Search with up to %d characters of text.", MaxSearch))
		return
	}
	page, _ := strconv.Atoi(v.Get("page"))
	page = max(page, 1)
	size, _ := strconv.Atoi(v.Get("pageSize"))
	if size < 1 || size > MaxPageSize {
		size = 25
	}
	from, to := httpx.ListDates(r)
	where := ` WHERE p.group_id = $1 AND ($2 = 'all' OR p.is_active = ($2 = 'active')) AND ($4 = '' OR p.approval_status = $4)
	   AND ($3 = '' OR search_match($3, p.code, p.legal_name || ' ' || coalesce(p.trade_name, ''), p.pan, p.trade_name)
	        OR EXISTS (SELECT 1 FROM party_gstins g WHERE g.party_id = p.id AND search_match($3, g.gstin, '', g.gstin, g.gstin))
	        OR (NOT search_digits_only($3) AND party_alias_matches(p.id, $7, $3)))
	   AND ($5 = '' OR (p.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $5::date)
	   AND ($6 = '' OR (p.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $6::date)`
	var list []Party
	var total int
	var can rights
	var canApprove bool
	err := h.tx(q, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM parties p`+where, q.group, status, search, approval, from, to, q.company).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, partySelect+where+` ORDER BY p.legal_name, p.code LIMIT $8 OFFSET $9`, q.group, status, search, approval, from, to, q.company, size, (page-1)*size)
		if err != nil {
			return err
		}
		if list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Party, error) { return scanParty(r) }); err != nil {
			return err
		}
		if can, err = q.rightsOn(tx, ResParty); err != nil {
			return err
		}
		canApprove, err = q.canApproveOn(tx, ResParty)
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if list == nil {
		list = []Party{}
	}
	for i := range list {
		q.markParty(&list[i])
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"parties": list, "total": total, "page": page, "pageSize": size, "can": can, "canApprove": canApprove})
}

type gstinInput struct {
	GSTIN     string `json:"gstin"`
	ValidFrom string `json:"validFrom"`
}

type partyInput struct {
	Code      *string      `json:"code"`
	LegalName *string      `json:"legalName"`
	TradeName *string      `json:"tradeName"`
	PAN       *string      `json:"pan"`
	GSTINs    []gstinInput `json:"gstins"`
	IsActive  *bool        `json:"isActive"`
	Version   *int         `json:"version"`
}

func cleanName(s string) string { return strings.Join(strings.Fields(s), " ") }

// checkRegistration validates one registration against the PAN; key prefixes the field names.
func checkRegistration(in gstinInput, pan, key string, f fieldErrors) (string, time.Time) {
	g := strings.ToUpper(strings.TrimSpace(in.GSTIN))
	if p := gstinProblem(g); p != "" {
		f[key+"gstin"] = p
		return g, time.Time{}
	}
	switch {
	case pan == "":
		f[key+"gstin"] = fmt.Sprintf("Enter the party's PAN first. This GSTIN carries the PAN %s.", g[2:12])
	case g[2:12] != pan:
		f[key+"gstin"] = fmt.Sprintf("This GSTIN carries the PAN %s, not the party's PAN %s.", g[2:12], pan)
	}
	d, err := time.Parse(DateLayout, strings.TrimSpace(in.ValidFrom))
	switch {
	case err != nil:
		f[key+"validFrom"] = "Enter the date the registration took effect, from the GST certificate."
	case d.Before(gstStart):
		f[key+"validFrom"] = "GST began on 1 July 2017; a registration is not older."
	case d.After(todayIST()):
		f[key+"validFrom"] = "The date cannot be after today."
	}
	return g, d
}

// DateLayout is the API's date format.
const DateLayout = "2006-01-02"

func todayIST() time.Time {
	y, m, d := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// gstinOwner names the party that holds an active GSTIN in the group, if any.
func gstinOwner(q *req, tx pgx.Tx, gstin string) (string, error) {
	var owner string
	err := tx.QueryRow(q.ctx, `SELECT p.code || ' (' || p.legal_name || ')' FROM party_gstins g JOIN parties p ON p.id = g.party_id
		 WHERE g.group_id = $1 AND g.gstin = $2 AND g.is_active`, q.group, gstin).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return owner, err
}

// panOwner names the party that holds a PAN in the group, if any, other than except.
func panOwner(q *req, tx pgx.Tx, pan string, except *uuid.UUID) (string, error) {
	var owner string
	err := tx.QueryRow(q.ctx, `SELECT code || ' (' || legal_name || ')' FROM parties
		 WHERE group_id = $1 AND pan = $2 AND ($3::uuid IS NULL OR id <> $3)`, q.group, pan, except).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return owner, err
}

func (h *Handler) createParty(w http.ResponseWriter, r *http.Request) {
	var in partyInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	code, legal, trade, pan := "", "", "", ""
	if in.Code != nil {
		code = strings.ToUpper(strings.TrimSpace(*in.Code))
	}
	if code != "" && !partyCodePattern.MatchString(code) {
		f["code"] = "Use 2 to 20 capital letters, digits, _ or -, or leave it blank for the next number."
	}
	if in.LegalName != nil {
		legal = cleanName(*in.LegalName)
	}
	if n := utf8.RuneCountInString(legal); n < 2 || n > 120 {
		f["legalName"] = "Use 2 to 120 characters."
	}
	if in.TradeName != nil {
		trade = cleanName(*in.TradeName)
	}
	if n := utf8.RuneCountInString(trade); trade != "" && (n < 2 || n > 120) {
		f["tradeName"] = "Use 2 to 120 characters, or leave it blank."
	}
	if in.PAN != nil {
		pan = strings.ToUpper(strings.TrimSpace(*in.PAN))
	}
	if pan != "" && !PANPattern.MatchString(pan) {
		f["pan"] = "A PAN is 5 letters, 4 digits and a letter, like ABCPE1234F; the 4th letter is the holder type."
	}
	if len(in.GSTINs) > maxPartyGSTINs {
		f["gstins"] = fmt.Sprintf("Up to %d registrations.", maxPartyGSTINs)
	}
	type reg struct {
		gstin string
		from  time.Time
	}
	var regs []reg
	seen := map[string]bool{}
	for i, g := range in.GSTINs {
		key := fmt.Sprintf("gstins.%d.", i)
		gs, d := checkRegistration(g, pan, key, f)
		if seen[gs] {
			f[key+"gstin"] = "This GSTIN is entered twice."
		}
		seen[gs] = true
		regs = append(regs, reg{gs, d})
	}
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This party needs a safe request identity. Reload the page and try again.",
		})
		return
	}
	key := &k
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	status := http.StatusCreated
	err = h.tx(q, func(tx pgx.Tx) error {
		can, err := q.rightsOn(tx, ResParty)
		if err != nil {
			return err
		}
		if !can.Create {
			return forbidden("A party is one record for every company of the group, so adding one needs the right to add parties given at the group.")
		}
		if replay, ok, err := replayLegacyParty(q, tx, *key, httpx.Raw(r)); err != nil {
			return err
		} else if ok {
			id, status = replay, http.StatusOK
			return tx.QueryRow(q.ctx, `SELECT code FROM parties WHERE id = $1`, id).Scan(&code)
		}
		held, err := idem.HoldGroup(q.ctx, tx, q.group, *key, "masters.party.create", httpx.Raw(r))
		if err != nil {
			return err
		}
		if held {
			replay, err := idem.LoadGroup(q.ctx, tx, q.group, *key)
			if err != nil {
				return err
			}
			if replay == "" {
				return errors.New("the earlier party left no answer")
			}
			parsed, err := uuid.Parse(replay)
			if err != nil {
				return err
			}
			id, status = parsed, http.StatusOK
			return tx.QueryRow(q.ctx, `SELECT code FROM parties WHERE id = $1`, id).Scan(&code)
		}
		if pan != "" {
			if owner, err := panOwner(q, tx, pan, nil); err != nil {
				return err
			} else if owner != "" {
				return fieldErrors{"pan": fmt.Sprintf("PAN %s already belongs to %s. The same PAN is one party: add the GSTIN to that party.", pan, owner)}
			}
		}
		for i, rg := range regs {
			if owner, err := gstinOwner(q, tx, rg.gstin); err != nil {
				return err
			} else if owner != "" {
				return fieldErrors{fmt.Sprintf("gstins.%d.gstin", i): fmt.Sprintf("This GSTIN already belongs to %s.", owner)}
			}
		}
		if code == "" {
			var n int
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substring(code FROM 4)::int), 0) + 1 FROM parties
				 WHERE group_id = $1 AND code ~ '^PTY[0-9]{1,9}$'`, q.group).Scan(&n); err != nil {
				return err
			}
			code = fmt.Sprintf("PTY%05d", n)
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO parties (id, group_id, code, legal_name, trade_name, pan, created_by, submitted_by, submitted_at)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7, $7, now())`, id, q.group, code, legal, trade, pan, q.p.UserID); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				if strings.Contains(pgErr.ConstraintName, "pan") {
					return fieldErrors{"pan": "Another party was just added with this PAN. Look again."}
				}
				return fieldErrors{"code": "Another party already uses this code."}
			}
			return err
		}
		var gl []string
		for _, rg := range regs {
			if _, err := tx.Exec(q.ctx, `INSERT INTO party_gstins (group_id, party_id, gstin, state_code, valid_from, created_by)
				VALUES ($1, $2, $3, substr($3, 1, 2), $4, $5)`, q.group, id, rg.gstin, rg.from, q.p.UserID); err != nil {
				return err
			}
			gl = append(gl, rg.gstin)
		}
		details := map[string]any{"code": code, "legalName": legal}
		if pan != "" {
			details["pan"] = pan
		}
		if len(gl) > 0 {
			details["gstins"] = gl
		}
		q.auditParty(tx, "created", id.String(), details)
		return idem.SaveGroup(q.ctx, tx, q.group, *key, id.String())
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id, "code": code})
}

var errPartyReview = &httpx.Problem{
	Status:  http.StatusConflict,
	Code:    "review_required",
	Message: "This request key was saved before party keys moved to the group, and the earlier party cannot be confirmed. Review it before trying again. Nothing was changed.",
}

// replayLegacyParty returns the party an old company-scoped key made, when the operation,
// payload, party and group can all be confirmed. An unclear key is a review conflict.
func replayLegacyParty(q *req, tx pgx.Tx, key uuid.UUID, raw []byte) (uuid.UUID, bool, error) {
	rows, err := tx.Query(q.ctx, `SELECT company_id, payload_hash, result FROM party_legacy_request_keys($1, $2)`, q.group, key)
	if err != nil {
		return uuid.Nil, false, err
	}
	defer rows.Close()
	type hit struct {
		hash, result string
	}
	var found []hit
	for rows.Next() {
		var company uuid.UUID
		var h hit
		if err := rows.Scan(&company, &h.hash, &h.result); err != nil {
			return uuid.Nil, false, err
		}
		found = append(found, h)
	}
	if err := rows.Err(); err != nil {
		return uuid.Nil, false, err
	}
	if len(found) == 0 {
		return uuid.Nil, false, nil
	}
	wantOp, wantBody := idem.HashOp("masters.party.create", raw), idem.Hash(raw)
	var party uuid.UUID
	for i, h := range found {
		if h.hash != wantOp && h.hash != wantBody {
			return uuid.Nil, false, idem.ErrMismatch
		}
		id, err := uuid.Parse(h.result)
		if err != nil || id == uuid.Nil {
			return uuid.Nil, false, errPartyReview
		}
		if i == 0 {
			party = id
		} else if id != party {
			return uuid.Nil, false, errPartyReview
		}
	}
	var group uuid.UUID
	if err := tx.QueryRow(q.ctx, `SELECT group_id FROM parties WHERE id = $1`, party).Scan(&group); err != nil || group != q.group {
		return uuid.Nil, false, errPartyReview
	}
	if err := idem.RememberGroup(q.ctx, tx, q.group, key, "masters.party.create", raw, party.String()); err != nil {
		return uuid.Nil, false, err
	}
	return party, true, nil
}

// resubmit sends a party back for approval, by the person making the change.
func resubmit(q *req, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(q.ctx, `UPDATE parties SET approval_status = 'pending', submitted_by = $2, submitted_at = now(),
		approved_by = NULL, approved_at = NULL, rejection_reason = NULL WHERE id = $1`, id, q.p.UserID)
	return err
}

func (h *Handler) updateParty(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	var in partyInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the party again and repeat the change.")
		return
	}
	q := begin(r)
	var now Party
	err = h.tx(q, func(tx pgx.Tx) error {
		old, err := getParty(q, tx, id, true)
		if err != nil {
			return err
		}
		can, err := q.rightsOn(tx, ResParty)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("Changing a party changes it for every company of the group, so it needs the right to edit parties given at the group.")
		}
		if old.Version != *in.Version {
			return partyConflict{now: old}
		}
		if in.Code != nil && strings.ToUpper(strings.TrimSpace(*in.Code)) != old.Code {
			return fieldErrors{"code": "The code cannot change after it is added."}
		}
		details := map[string]any{"code": old.Code}
		legal, trade, pan, active := old.LegalName, deref(old.TradeName), deref(old.PAN), old.Active
		identity := false
		if in.LegalName != nil {
			l := cleanName(*in.LegalName)
			if n := utf8.RuneCountInString(l); n < 2 || n > 120 {
				return fieldErrors{"legalName": "Use 2 to 120 characters."}
			}
			if l != legal {
				details["legalName"] = map[string]string{"from": legal, "to": l}
				legal, identity = l, true
			}
		}
		if in.TradeName != nil {
			t := cleanName(*in.TradeName)
			if n := utf8.RuneCountInString(t); t != "" && (n < 2 || n > 120) {
				return fieldErrors{"tradeName": "Use 2 to 120 characters, or leave it blank."}
			}
			if t != trade {
				details["tradeName"] = map[string]string{"from": trade, "to": t}
				trade = t
			}
		}
		if in.PAN != nil {
			p := strings.ToUpper(strings.TrimSpace(*in.PAN))
			if p != pan {
				if p != "" && !PANPattern.MatchString(p) {
					return fieldErrors{"pan": "A PAN is 5 letters, 4 digits and a letter, like ABCPE1234F; the 4th letter is the holder type."}
				}
				if len(old.GSTINs) > 0 {
					return fieldErrors{"pan": "This party has GST registrations that carry its PAN, so the PAN cannot change."}
				}
				if p != "" {
					if owner, err := panOwner(q, tx, p, &id); err != nil {
						return err
					} else if owner != "" {
						return fieldErrors{"pan": fmt.Sprintf("PAN %s already belongs to %s. Parties are never merged here; tell the master approver.", p, owner)}
					}
				}
				details["pan"] = map[string]string{"from": pan, "to": p}
				pan, identity = p, true
			}
		}
		if in.IsActive != nil && *in.IsActive != active {
			active = *in.IsActive
			details["active"] = active
		}
		if len(details) == 1 {
			now = old
			return nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE parties SET legal_name = $2, trade_name = NULLIF($3, ''), pan = NULLIF($4, ''), is_active = $5,
			version = version + 1, updated_by = $6, updated_at = now() WHERE id = $1`, id, legal, trade, pan, active, q.p.UserID); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return fieldErrors{"pan": "Another party already has this PAN."}
			}
			return err
		}
		if identity || old.Approval == "rejected" {
			if err := resubmit(q, tx, id); err != nil {
				return err
			}
			details["approval"] = map[string]string{"from": old.Approval, "to": "pending"}
		}
		q.auditParty(tx, "updated", id.String(), details)
		now, err = getParty(q, tx, id, false)
		return err
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, now)
}

func (h *Handler) addPartyGSTIN(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	var in struct {
		gstinInput
		Version *int `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the party again and repeat the change.")
		return
	}
	q := begin(r)
	var now Party
	err = h.tx(q, func(tx pgx.Tx) error {
		old, err := getParty(q, tx, id, true)
		if err != nil {
			return err
		}
		can, err := q.rightsOn(tx, ResParty)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("A registration is part of the party for every company of the group, so adding one needs the right to edit parties given at the group.")
		}
		if old.Version != *in.Version {
			return partyConflict{now: old}
		}
		f := fieldErrors{}
		g, from := checkRegistration(in.gstinInput, deref(old.PAN), "", f)
		if len(f) > 0 {
			return f
		}
		if len(old.GSTINs) >= maxPartyGSTINs {
			return fieldErrors{"gstin": fmt.Sprintf("A party can have up to %d registrations.", maxPartyGSTINs)}
		}
		if owner, err := gstinOwner(q, tx, g); err != nil {
			return err
		} else if owner != "" {
			return fieldErrors{"gstin": fmt.Sprintf("This GSTIN already belongs to %s.", owner)}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO party_gstins (group_id, party_id, gstin, state_code, valid_from, created_by)
			VALUES ($1, $2, $3, substr($3, 1, 2), $4, $5)`, q.group, id, g, from, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE parties SET version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		if err := resubmit(q, tx, id); err != nil {
			return err
		}
		q.auditParty(tx, "gstin_added", id.String(), map[string]any{"code": old.Code, "gstin": g, "validFrom": from.Format(DateLayout),
			"approval": map[string]string{"from": old.Approval, "to": "pending"}})
		now, err = getParty(q, tx, id, false)
		return err
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, now)
}

// updatePartyGSTIN records a registration's cancellation date (once, never rewritten), or makes a
// wrongly entered registration inactive (or active again while no other party holds the GSTIN).
func (h *Handler) updatePartyGSTIN(w http.ResponseWriter, r *http.Request) {
	pid, err1 := uuid.Parse(chi.URLParam(r, "partyID"))
	gid, err2 := uuid.Parse(chi.URLParam(r, "gstinID"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This registration was not found.")
		return
	}
	var in struct {
		CancelledFrom *string `json:"cancelledFrom"`
		IsActive      *bool   `json:"isActive"`
		Version       *int    `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the party again and repeat the change.")
		return
	}
	q := begin(r)
	var now Party
	err := h.tx(q, func(tx pgx.Tx) error {
		old, err := getParty(q, tx, pid, true)
		if err != nil {
			return err
		}
		can, err := q.rightsOn(tx, ResParty)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("Changing a registration needs the right to edit parties given at the group.")
		}
		if old.Version != *in.Version {
			return partyConflict{now: old}
		}
		var reg *PartyGSTIN
		for i := range old.GSTINs {
			if old.GSTINs[i].ID == gid {
				reg = &old.GSTINs[i]
			}
		}
		if reg == nil {
			return pgx.ErrNoRows
		}
		details := map[string]any{"code": old.Code, "gstin": reg.GSTIN}
		cancelled, active := reg.CancelledFrom, reg.Active
		if in.CancelledFrom != nil {
			c := strings.TrimSpace(*in.CancelledFrom)
			if reg.CancelledFrom != nil {
				if c != *reg.CancelledFrom {
					return fieldErrors{"cancelledFrom": fmt.Sprintf("The cancellation date %s is on record and is never rewritten.", *reg.CancelledFrom)}
				}
			} else if c != "" {
				d, err := time.Parse(DateLayout, c)
				from, _ := time.Parse(DateLayout, reg.ValidFrom)
				switch {
				case err != nil:
					return fieldErrors{"cancelledFrom": "Enter the date the cancellation took effect."}
				case !d.After(from):
					return fieldErrors{"cancelledFrom": fmt.Sprintf("The cancellation must be after %s, when the registration took effect.", reg.ValidFrom)}
				case d.After(todayIST()):
					return fieldErrors{"cancelledFrom": "The date cannot be after today."}
				}
				cancelled = &c
				details["cancelledFrom"] = c
			}
		}
		if in.IsActive != nil && *in.IsActive != reg.Active {
			if *in.IsActive {
				if owner, err := gstinOwner(q, tx, reg.GSTIN); err != nil {
					return err
				} else if owner != "" {
					return fieldErrors{"isActive": fmt.Sprintf("This GSTIN now belongs to %s.", owner)}
				}
			}
			active = *in.IsActive
			details["active"] = active
		}
		if len(details) == 2 {
			now = old
			return nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE party_gstins SET cancelled_from = $2::date, is_active = $3, updated_by = $4, updated_at = now() WHERE id = $1`,
			gid, cancelled, active, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE parties SET version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`, pid, q.p.UserID); err != nil {
			return err
		}
		if err := resubmit(q, tx, pid); err != nil {
			return err
		}
		details["approval"] = map[string]string{"from": old.Approval, "to": "pending"}
		q.auditParty(tx, "gstin_changed", pid.String(), details)
		now, err = getParty(q, tx, pid, false)
		return err
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, now)
}

// decideParty approves or rejects a pending party (master.party APPROVE at the group, never by its
// submitter), or sends a rejected one again.
func (h *Handler) decideParty(w http.ResponseWriter, r *http.Request, what string) {
	id, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	var in productDecision
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the party again and repeat the change.")
		return
	}
	reason := cleanName(in.Reason)
	if what == "reject" {
		if n := utf8.RuneCountInString(reason); n < 3 || n > 200 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"reason": "Say why, in 3 to 200 characters, so the person who submitted it can fix it."})
			return
		}
	}
	q := begin(r)
	var now Party
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := getParty(q, tx, id, true)
		if err != nil {
			return err
		}
		if what == "submit" {
			can, err := q.rightsOn(tx, ResParty)
			if err != nil {
				return err
			}
			if !can.Edit {
				return forbidden("Sending a party for approval needs the right to edit parties given at the group.")
			}
		} else {
			ok, err := q.canApproveOn(tx, ResParty)
			if err != nil {
				return err
			}
			if !ok {
				return forbidden("Approving a party needs the master approver's right, given at the group.")
			}
		}
		if p.Version != *in.Version {
			return partyConflict{now: p}
		}
		want := map[string]string{"approve": "pending", "reject": "pending", "submit": "rejected"}[what]
		if p.Approval != want {
			return fieldErrors{"approval": fmt.Sprintf("%s is %s.", p.Code, p.Approval)}
		}
		if what != "submit" && p.submitter != nil && *p.submitter == q.p.UserID {
			return forbidden(fmt.Sprintf("You submitted %s, so another master approver decides on it.", p.Code))
		}
		details := map[string]any{"code": p.Code}
		switch what {
		case "approve":
			_, err = tx.Exec(q.ctx, `UPDATE parties SET approval_status = 'approved', approved_by = $2, approved_at = now(),
				rejection_reason = NULL, version = version + 1 WHERE id = $1`, id, q.p.UserID)
		case "reject":
			details["reason"] = reason
			_, err = tx.Exec(q.ctx, `UPDATE parties SET approval_status = 'rejected', approved_by = NULL, approved_at = NULL,
				rejection_reason = $2, version = version + 1 WHERE id = $1`, id, reason)
		case "submit":
			if err = resubmit(q, tx, id); err == nil {
				_, err = tx.Exec(q.ctx, `UPDATE parties SET version = version + 1 WHERE id = $1`, id)
			}
		}
		if err != nil {
			return err
		}
		q.auditParty(tx, map[string]string{"approve": "approved", "reject": "rejected", "submit": "submitted"}[what], id.String(), details)
		now, err = getParty(q, tx, id, false)
		return err
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, now)
}

func (h *Handler) partyHistory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	q := begin(r)
	var list []historyRow
	err = h.tx(q, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM parties WHERE id = $1 AND group_id = $2)`, id, q.group).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		rows, err := tx.Query(q.ctx, `
			SELECT l.at, l.action, l.details, u.full_name, c.short_name
			  FROM audit_log l
			  LEFT JOIN users u     ON u.id = l.user_id
			  LEFT JOIN companies c ON c.id = l.company_id
			 WHERE l.entity = 'party' AND l.entity_id = $1 AND l.action LIKE 'master.party\_%'
			   AND l.company_id IN (SELECT id FROM companies WHERE group_id = $2)
			 ORDER BY l.id DESC LIMIT 100`, id.String(), q.group)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (historyRow, error) {
			var x historyRow
			err := r.Scan(&x.At, &x.Action, &x.Details, &x.UserName, &x.Company)
			return x, err
		})
		return err
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	if list == nil {
		list = []historyRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"history": list})
}

// partyCard is the Master Dashboard card of parties.
func (q *req) partyCard(tx pgx.Tx) (*masterCard, error) {
	if !q.perms.Can(ResParty, authz.View) {
		return nil, nil
	}
	card := masterCard{Key: "parties", Title: "Parties", Path: "masters/parties"}
	if err := tx.QueryRow(q.ctx, `SELECT count(*) FILTER (WHERE is_active), count(*) FILTER (WHERE NOT is_active)
		  FROM parties WHERE group_id = $1`, q.group).Scan(&card.Active, &card.Inactive); err != nil {
		return nil, err
	}
	var err error
	card.Can, err = q.rightsOn(tx, ResParty)
	return &card, err
}

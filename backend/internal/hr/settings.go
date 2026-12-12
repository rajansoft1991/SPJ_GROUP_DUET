package hr

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// DefaultSettings are the rules a company starts with, the usual ones in India: PF 12% from the
// employee and 12% from the employer on basic up to 15,000 a month; ESI 0.75% and 3.25% of gross
// when the monthly gross is at most 21,000; professional tax on Maharashtra's slabs (nil up to
// 7,500, 175 up to 10,000, 200 above, and 300 in February). The admin can change all of them.
func DefaultSettings() Settings {
	return Settings{
		PFEmployeePct: 1200, PFEmployerPct: 1200, PFWageCeiling: 1500000,
		ESIEmployeePct: 75, ESIEmployerPct: 325, ESIWageLimit: 2100000,
		PTState: "Maharashtra",
		PTSlabs: []Slab{{UpTo: 750000}, {UpTo: 1000000, Amount: 17500, February: 17500}, {Amount: 20000, February: 30000}},
	}
}

// slabJSON is a slab as stored and sent: rupees as text, upTo null for the top slab.
type slabJSON struct {
	UpTo     *tax.Dec `json:"upTo"`
	Amount   tax.Dec  `json:"amount"`
	February tax.Dec  `json:"february"`
}

type settingsJSON struct {
	PFEmployeePct  tax.Dec    `json:"pfEmployeePct"`
	PFEmployerPct  tax.Dec    `json:"pfEmployerPct"`
	PFWageCeiling  tax.Dec    `json:"pfWageCeiling"`
	ESIEmployeePct tax.Dec    `json:"esiEmployeePct"`
	ESIEmployerPct tax.Dec    `json:"esiEmployerPct"`
	ESIWageLimit   tax.Dec    `json:"esiWageLimit"`
	PTState        string     `json:"ptState"`
	PTSlabs        []slabJSON `json:"ptSlabs"`
}

func (s Settings) toJSON() settingsJSON {
	p := func(v int64) tax.Dec { return tax.Dec(tax.FormatFixed(v, tax.ScalePct)) }
	m := func(v int64) tax.Dec { return tax.Dec(tax.Money(v)) }
	out := settingsJSON{
		PFEmployeePct: p(s.PFEmployeePct), PFEmployerPct: p(s.PFEmployerPct), PFWageCeiling: m(s.PFWageCeiling),
		ESIEmployeePct: p(s.ESIEmployeePct), ESIEmployerPct: p(s.ESIEmployerPct), ESIWageLimit: m(s.ESIWageLimit),
		PTState: s.PTState, PTSlabs: []slabJSON{},
	}
	for _, sl := range s.PTSlabs {
		j := slabJSON{Amount: m(sl.Amount), February: m(sl.February)}
		if sl.UpTo > 0 {
			u := m(sl.UpTo)
			j.UpTo = &u
		}
		out.PTSlabs = append(out.PTSlabs, j)
	}
	return out
}

// parse checks settings sent by the client.
func (in settingsJSON) parse() (Settings, map[string]string) {
	bad := map[string]string{}
	s := Settings{
		PFEmployeePct: pct(in.PFEmployeePct, "pfEmployeePct", bad), PFEmployerPct: pct(in.PFEmployerPct, "pfEmployerPct", bad),
		PFWageCeiling:  money(in.PFWageCeiling, "pfWageCeiling", bad),
		ESIEmployeePct: pct(in.ESIEmployeePct, "esiEmployeePct", bad), ESIEmployerPct: pct(in.ESIEmployerPct, "esiEmployerPct", bad),
		ESIWageLimit: money(in.ESIWageLimit, "esiWageLimit", bad),
		PTState:      strings.TrimSpace(in.PTState),
	}
	if len(s.PTState) > 60 {
		bad["ptState"] = "Use at most 60 characters."
	}
	if len(in.PTSlabs) > 12 {
		bad["ptSlabs"] = "Use at most 12 slabs."
	}
	var last int64
	for i, j := range in.PTSlabs {
		var sl Slab
		key := fmt.Sprintf("ptSlabs.%d", i)
		sl.Amount = money(j.Amount, key+".amount", bad)
		sl.February = money(j.February, key+".february", bad)
		top := j.UpTo == nil || strings.TrimSpace(string(*j.UpTo)) == ""
		if !top {
			sl.UpTo = money(*j.UpTo, key+".upTo", bad)
			if sl.UpTo <= last {
				bad[key+".upTo"] = "Each slab must go higher than the one before."
			}
			last = sl.UpTo
		}
		if top && i != len(in.PTSlabs)-1 {
			bad[key+".upTo"] = "Only the last slab can have no upper limit."
		}
		s.PTSlabs = append(s.PTSlabs, sl)
	}
	if len(s.PTSlabs) > 0 && s.PTSlabs[len(s.PTSlabs)-1].UpTo != 0 {
		bad["ptSlabs"] = "Leave the upper limit of the last slab blank, so it covers every higher salary."
	}
	return s, bad
}

// loadSettings reads the company's payroll settings, the defaults when none are saved.
func loadSettings(q *req, tx pgx.Tx) (Settings, *time.Time, error) {
	var j settingsJSON
	var slabs []byte
	var at *time.Time
	err := tx.QueryRow(q.ctx, `SELECT pf_employee_pct::text, pf_employer_pct::text, pf_wage_ceiling::text, esi_employee_pct::text,
		esi_employer_pct::text, esi_wage_limit::text, pt_state, pt_slabs, updated_at FROM payroll_settings`).
		Scan(&j.PFEmployeePct, &j.PFEmployerPct, &j.PFWageCeiling, &j.ESIEmployeePct, &j.ESIEmployerPct, &j.ESIWageLimit, &j.PTState, &slabs, &at)
	if err == pgx.ErrNoRows {
		return DefaultSettings(), nil, nil
	}
	if err != nil {
		return Settings{}, nil, err
	}
	if err := json.Unmarshal(slabs, &j.PTSlabs); err != nil {
		return Settings{}, nil, err
	}
	s, bad := j.parse()
	if len(bad) > 0 {
		return Settings{}, nil, fmt.Errorf("payroll settings stored for the company are not valid: %v", bad)
	}
	return s, at, nil
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var s Settings
	var at *time.Time
	err := h.companyTx(q, resRun, authz.View, func(tx pgx.Tx) error {
		var err error
		s, at, err = loadSettings(q, tx)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"settings": s.toJSON(), "defaults": DefaultSettings().toJSON(), "updatedAt": at,
		"can": map[string]bool{"edit": anywhere(q.scope, resRun, authz.Edit)},
	})
}

func (h *Handler) saveSettings(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	if !q.perms.Can(resRun, authz.Edit) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "Payroll settings apply to the whole company, so changing them needs the right to edit payroll runs company-wide.")
		return
	}
	var in settingsJSON
	if !httpx.Decode(w, r, &in) {
		return
	}
	s, bad := in.parse()
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	j := s.toJSON()
	err := h.companyTx(q, resRun, authz.Edit, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO payroll_settings (company_id, pf_employee_pct, pf_employer_pct, pf_wage_ceiling, esi_employee_pct, esi_employer_pct,
			  esi_wage_limit, pt_state, pt_slabs, updated_by, updated_at)
			VALUES ($1, $2::numeric, $3::numeric, $4::numeric, $5::numeric, $6::numeric, $7::numeric, $8, $9, $10, now())
			ON CONFLICT (company_id) DO UPDATE SET pf_employee_pct = EXCLUDED.pf_employee_pct, pf_employer_pct = EXCLUDED.pf_employer_pct,
			  pf_wage_ceiling = EXCLUDED.pf_wage_ceiling, esi_employee_pct = EXCLUDED.esi_employee_pct,
			  esi_employer_pct = EXCLUDED.esi_employer_pct, esi_wage_limit = EXCLUDED.esi_wage_limit, pt_state = EXCLUDED.pt_state,
			  pt_slabs = EXCLUDED.pt_slabs, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			q.company, string(j.PFEmployeePct), string(j.PFEmployerPct), string(j.PFWageCeiling), string(j.ESIEmployeePct),
			string(j.ESIEmployerPct), string(j.ESIWageLimit), j.PTState, mustJSON(j.PTSlabs), q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "payroll.settings_saved", "payroll_settings", q.company.String(), map[string]any{"settings": j})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"settings": j})
}

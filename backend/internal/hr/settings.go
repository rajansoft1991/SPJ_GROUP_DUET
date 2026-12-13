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
// when the monthly gross is at most 21,000; and professional tax for Jharkhand, Bihar and
// Maharashtra. Jharkhand and Bihar tax the yearly salary (Jharkhand: nil up to 3 lakh, 1,200 up
// to 5 lakh, 1,800 up to 8 lakh, 2,100 up to 10 lakh, 2,500 above; Bihar: nil up to 3 lakh, 1,000
// up to 5 lakh, 2,000 up to 10 lakh, 2,500 above), taken here in equal monthly parts. Maharashtra
// taxes the month's gross (nil up to 7,500, 175 up to 10,000, 200 above, and 300 in February).
// The admin can change all of them and add other states.
func DefaultSettings() Settings {
	return Settings{
		PFEmployeePct: 1200, PFEmployerPct: 1200, PFWageCeiling: 1500000,
		ESIEmployeePct: 75, ESIEmployerPct: 325, ESIWageLimit: 2100000,
		PTRules: DefaultPTRules(),
	}
}

// DefaultPTRules are the built-in professional tax rules, by GST state code.
func DefaultPTRules() []PTRule {
	return []PTRule{
		{State: "20", Basis: BasisYearly, Schedule: ScheduleMonthly, Slabs: []Slab{
			{UpTo: 30000000}, {UpTo: 50000000, Amount: 120000}, {UpTo: 80000000, Amount: 180000},
			{UpTo: 100000000, Amount: 210000}, {Amount: 250000}}},
		{State: "10", Basis: BasisYearly, Schedule: ScheduleMonthly, Slabs: []Slab{
			{UpTo: 30000000}, {UpTo: 50000000, Amount: 100000}, {UpTo: 100000000, Amount: 200000}, {Amount: 250000}}},
		{State: "27", Basis: BasisMonthly, Slabs: []Slab{
			{UpTo: 750000}, {UpTo: 1000000, Amount: 17500, February: 17500}, {Amount: 20000, February: 30000}}},
	}
}

// slabJSON is a slab as stored and sent: rupees as text, upTo null for the top slab.
type slabJSON struct {
	UpTo     *tax.Dec `json:"upTo"`
	Amount   tax.Dec  `json:"amount"`
	February tax.Dec  `json:"february"`
}

// ruleJSON is a state's professional tax rule as stored and sent. stateName is only sent.
type ruleJSON struct {
	State     string     `json:"state"`
	StateName string     `json:"stateName,omitempty"`
	Basis     string     `json:"basis"`
	Schedule  string     `json:"schedule"`
	Month     int        `json:"month"`
	Slabs     []slabJSON `json:"slabs"`
}

type settingsJSON struct {
	PFEmployeePct  tax.Dec    `json:"pfEmployeePct"`
	PFEmployerPct  tax.Dec    `json:"pfEmployerPct"`
	PFWageCeiling  tax.Dec    `json:"pfWageCeiling"`
	ESIEmployeePct tax.Dec    `json:"esiEmployeePct"`
	ESIEmployerPct tax.Dec    `json:"esiEmployerPct"`
	ESIWageLimit   tax.Dec    `json:"esiWageLimit"`
	PTRules        []ruleJSON `json:"ptRules"`
}

func m(v int64) tax.Dec { return tax.Dec(tax.Money(v)) }

func (r PTRule) toJSON() ruleJSON {
	j := ruleJSON{State: r.State, StateName: tax.StateName(r.State), Basis: r.Basis, Schedule: r.Schedule, Month: r.Month,
		Slabs: []slabJSON{}}
	for _, sl := range r.Slabs {
		x := slabJSON{Amount: m(sl.Amount), February: m(sl.February)}
		if sl.UpTo > 0 {
			u := m(sl.UpTo)
			x.UpTo = &u
		}
		j.Slabs = append(j.Slabs, x)
	}
	return j
}

func (s Settings) toJSON() settingsJSON {
	p := func(v int64) tax.Dec { return tax.Dec(tax.FormatFixed(v, tax.ScalePct)) }
	out := settingsJSON{
		PFEmployeePct: p(s.PFEmployeePct), PFEmployerPct: p(s.PFEmployerPct), PFWageCeiling: m(s.PFWageCeiling),
		ESIEmployeePct: p(s.ESIEmployeePct), ESIEmployerPct: p(s.ESIEmployerPct), ESIWageLimit: m(s.ESIWageLimit),
		PTRules: []ruleJSON{},
	}
	for _, r := range s.PTRules {
		out.PTRules = append(out.PTRules, r.toJSON())
	}
	return out
}

// parseSlabs checks one rule's slabs; key is the field prefix for errors.
func parseSlabs(in []slabJSON, key string, monthly bool, bad map[string]string) []Slab {
	if len(in) == 0 {
		bad[key] = "Add at least one slab."
		return nil
	}
	if len(in) > 12 {
		bad[key] = "Use at most 12 slabs."
	}
	var out []Slab
	var last int64
	for i, j := range in {
		var sl Slab
		k := fmt.Sprintf("%s.%d", key, i)
		sl.Amount = money(j.Amount, k+".amount", bad)
		if monthly {
			sl.February = money(j.February, k+".february", bad)
		}
		top := j.UpTo == nil || strings.TrimSpace(string(*j.UpTo)) == ""
		if !top {
			sl.UpTo = money(*j.UpTo, k+".upTo", bad)
			if sl.UpTo <= last {
				bad[k+".upTo"] = "Each slab must go higher than the one before."
			}
			last = sl.UpTo
		}
		if top && i != len(in)-1 {
			bad[k+".upTo"] = "Only the last slab can have no upper limit."
		}
		out = append(out, sl)
	}
	if len(out) > 0 && out[len(out)-1].UpTo != 0 {
		bad[key] = "Leave the upper limit of the last slab blank, so it covers every higher salary."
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
	}
	if len(in.PTRules) > 40 {
		bad["ptRules"] = "Use at most 40 states."
	}
	seen := map[string]bool{}
	for i, j := range in.PTRules {
		key := fmt.Sprintf("ptRules.%d", i)
		r := PTRule{State: strings.TrimSpace(j.State), Basis: j.Basis, Schedule: j.Schedule, Month: j.Month}
		if tax.StateName(r.State) == "" || r.State == tax.Abroad || r.State == "97" {
			bad[key+".state"] = "Choose a state."
		} else if seen[r.State] {
			bad[key+".state"] = tax.StateName(r.State) + " has a rule already."
		}
		seen[r.State] = true
		switch r.Basis {
		case BasisMonthly:
			r.Schedule, r.Month = "", 0
		case BasisYearly:
			switch r.Schedule {
			case ScheduleMonthly:
				r.Month = 0
			case ScheduleOnce:
				if r.Month < 1 || r.Month > 12 {
					bad[key+".month"] = "Choose the month the tax is taken in."
				}
			default:
				bad[key+".schedule"] = "Choose how the yearly tax is taken."
			}
		default:
			bad[key+".basis"] = "Choose what the slabs go by."
		}
		r.Slabs = parseSlabs(j.Slabs, key+".slabs", r.Basis == BasisMonthly, bad)
		s.PTRules = append(s.PTRules, r)
	}
	return s, bad
}

// loadSettings reads the company's payroll settings, the defaults when none are saved. Settings
// saved before professional tax went by state have one state's slabs: they are kept for that
// state, beside the built-in rules of the other states.
func loadSettings(q *req, tx pgx.Tx) (Settings, *time.Time, error) {
	var j settingsJSON
	var oldState string
	var oldSlabs, rules []byte
	var at *time.Time
	err := tx.QueryRow(q.ctx, `SELECT pf_employee_pct::text, pf_employer_pct::text, pf_wage_ceiling::text, esi_employee_pct::text,
		esi_employer_pct::text, esi_wage_limit::text, pt_state, pt_slabs, pt_rules, updated_at FROM payroll_settings`).
		Scan(&j.PFEmployeePct, &j.PFEmployerPct, &j.PFWageCeiling, &j.ESIEmployeePct, &j.ESIEmployerPct, &j.ESIWageLimit,
			&oldState, &oldSlabs, &rules, &at)
	if err == pgx.ErrNoRows {
		return DefaultSettings(), nil, nil
	}
	if err != nil {
		return Settings{}, nil, err
	}
	if rules != nil {
		if err := json.Unmarshal(rules, &j.PTRules); err != nil {
			return Settings{}, nil, err
		}
	} else {
		old := ruleJSON{State: tax.StateCodeOf(oldState), Basis: BasisMonthly}
		if err := json.Unmarshal(oldSlabs, &old.Slabs); err != nil {
			return Settings{}, nil, err
		}
		for _, r := range DefaultPTRules() {
			if r.State != old.State {
				j.PTRules = append(j.PTRules, r.toJSON())
			}
		}
		if old.State != "" {
			j.PTRules = append(j.PTRules, old)
		}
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

// stored leaves out the state names, which are only sent.
func stored(rules []ruleJSON) []ruleJSON {
	out := make([]ruleJSON, len(rules))
	for i, r := range rules {
		r.StateName = ""
		out[i] = r
	}
	return out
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
			  esi_wage_limit, pt_rules, updated_by, updated_at)
			VALUES ($1, $2::numeric, $3::numeric, $4::numeric, $5::numeric, $6::numeric, $7::numeric, $8, $9, now())
			ON CONFLICT (company_id) DO UPDATE SET pf_employee_pct = EXCLUDED.pf_employee_pct, pf_employer_pct = EXCLUDED.pf_employer_pct,
			  pf_wage_ceiling = EXCLUDED.pf_wage_ceiling, esi_employee_pct = EXCLUDED.esi_employee_pct,
			  esi_employer_pct = EXCLUDED.esi_employer_pct, esi_wage_limit = EXCLUDED.esi_wage_limit,
			  pt_rules = EXCLUDED.pt_rules, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			q.company, string(j.PFEmployeePct), string(j.PFEmployerPct), string(j.PFWageCeiling), string(j.ESIEmployeePct),
			string(j.ESIEmployerPct), string(j.ESIWageLimit), mustJSON(stored(j.PTRules)), q.p.UserID); err != nil {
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

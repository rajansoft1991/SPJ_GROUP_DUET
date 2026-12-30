package seed

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/codes"
	"spjerp/internal/db"
	"spjerp/internal/ledger"
	"spjerp/internal/plugin"
	"spjerp/internal/tax"
)

// SetupInput describes the first organisation of a new server.
type SetupInput struct {
	GroupCode, GroupName string
	CompanyCode          string
	LegalName, ShortName string
	GSTIN                string
	// State is the company's GST state; the GSTIN, when given, has to belong to it.
	State string
	// HeadOffice is the explicit choice to make a head office now (ORG-01). Without it the company
	// starts with no head office and no location; branches added later are ordinary branches, and
	// an administrator can make one the head office with Make head office. It is never inferred
	// from an address or a city.
	HeadOffice bool
	// City is the head office's city, used only with HeadOffice.
	City string
	// HeadOfficeCode is the head office's code, needed with HeadOffice: exactly 4 letters or
	// digits (CODE-LOCK-01). It is never filled in for the person.
	HeadOfficeCode string
	Types          []string // business type codes; the first is primary
	AdminEmail     string
	AdminName      string
}

// SetupResult is what the person running the setup needs to sign in.
type SetupResult struct {
	CompanyID    uuid.UUID
	AdminEmail   string
	TempPassword string
	HeadOffice   bool // whether a head office was made
	// HeadOfficeCode is the head office's code as saved, when one was made.
	HeadOfficeCode string
}

// ParseHeadOfficeChoice reads the -head-office answer: yes or no. Empty means not answered.
func ParseHeadOfficeChoice(s string) (choice, answered bool, err error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return false, false, nil
	case "yes", "y":
		return true, true, nil
	case "no", "n":
		return false, true, nil
	}
	return false, false, fmt.Errorf("setup: -head-office: answer yes or no, not %q", s)
}

// ErrAlreadySetUp means the database already holds an organisation.
var ErrAlreadySetUp = errors.New("setup: this database already has a company group; add companies from the admin screens instead")

// Setup creates the first group, the standard business categories and roles, one company, and a
// super admin with a one-time password, on an empty production database. The company gets a head
// office (a location and a head office branch) only when in.HeadOffice says so; by default it has
// none and no location, and its first branch is added from the admin screens as an ordinary branch.
func Setup(ctx context.Context, pool *pgxpool.Pool, in SetupInput) (SetupResult, error) {
	var res SetupResult
	in, err := normaliseSetup(in)
	if err != nil {
		return res, err
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM company_groups`).Scan(&n); err != nil {
		return res, err
	}
	if n > 0 {
		return res, ErrAlreadySetUp
	}
	pw, err := tempPassword(in.AdminEmail)
	if err != nil {
		return res, err
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return res, err
	}

	companyID := newID()
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		ids := map[string]uuid.UUID{}
		groupID := newID()
		if _, err := tx.Exec(ctx, `INSERT INTO company_groups (id, code, name) VALUES ($1, $2, $3)`,
			groupID, in.GroupCode, in.GroupName); err != nil {
			return err
		}
		for _, t := range in.Types {
			if !slices.Contains(TypeCodes(), t) {
				return fmt.Errorf("setup: unknown business type %q (choose from %s)", t, strings.Join(TypeCodes(), ", "))
			}
		}
		// Only the chosen types, with their category and sub-category; others are added from Admin → Group.
		if err := addCategories(ctx, tx, groupID, ids, in.Types...); err != nil {
			return err
		}

		var taxID *string
		if in.GSTIN != "" {
			taxID = &in.GSTIN
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
			 VALUES ($1, $2, $3, $4, $5, $6, 'INR', 4)`,
			companyID, groupID, in.CompanyCode, in.LegalName, in.ShortName, taxID); err != nil {
			return err
		}
		for i, t := range in.Types {
			if _, err := tx.Exec(ctx,
				`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, $3)`,
				companyID, ids["type:"+t], i == 0); err != nil {
				return err
			}
		}
		if err := plugin.LockRegistry(ctx, tx); err != nil {
			return err
		}
		if err := plugin.HoldNewCompanyOff(ctx, tx, companyID, nil); err != nil {
			return err
		}
		if in.HeadOffice {
			addr := map[string]string{"line1": "", "line2": "", "city": in.City, "state": in.State, "postalCode": ""}
			loc, err := ensureLocation(ctx, tx, groupID, companyID, in.HeadOfficeCode, headOfficeName(in.City), addr)
			if err != nil {
				return err
			}
			branchID := newID()
			if _, err := tx.Exec(ctx,
				`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $5, 'head_office', $6)`,
				branchID, companyID, loc, in.HeadOfficeCode, headOfficeName(in.City), addr); err != nil {
				return err
			}
			// The explicit choice is recorded like every other head office designation (ORG-01 round 2),
			// in this same transaction. The setup command runs before any user exists, so no user,
			// address or browser is recorded: source "setup" says where the choice was made.
			details, err := json.Marshal(map[string]any{
				"company": in.ShortName, "branch": headOfficeName(in.City), "branchCode": in.HeadOfficeCode,
				"previousKind": nil, "newKind": "head_office", "how": SetupHeadOfficeHow, "source": "setup",
			})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO audit_log (user_id, company_id, branch_id, action, entity, entity_id, details)
				 VALUES (NULL, $1, $2, 'settings.branch_classification', 'branch', $3, $4)`,
				companyID, branchID, branchID.String(), details); err != nil {
				return err
			}
		}
		if err := ledger.EnsureChart(ctx, tx, companyID); err != nil {
			return err
		}

		if _, err := addRoles(ctx, tx, groupID, map[string]uuid.UUID{}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO users (id, email, full_name, password_hash, is_super_admin, must_change_password)
			 VALUES ($1, $2, $3, $4, true, true)`, newID(), in.AdminEmail, in.AdminName, hash)
		return err
	})
	if err != nil {
		return res, err
	}
	out := SetupResult{CompanyID: companyID, AdminEmail: in.AdminEmail, TempPassword: pw, HeadOffice: in.HeadOffice}
	if in.HeadOffice {
		out.HeadOfficeCode = in.HeadOfficeCode
	}
	return out, nil
}

// SetupHeadOfficeHow is how the audit log describes a head office chosen with api -setup.
const SetupHeadOfficeHow = "chosen at first setup"

func normaliseSetup(in SetupInput) (SetupInput, error) {
	var problems []string
	// CODE-LOCK-01: the codes are checked before uppercasing and never padded, cut or replaced.
	var msg string
	if in.GroupCode, msg = codes.Check(codes.Group, in.GroupCode); msg != "" {
		problems = append(problems, "-group-code: "+msg)
	}
	in.GroupName = strings.TrimSpace(in.GroupName)
	if in.CompanyCode, msg = codes.Check(codes.Company, in.CompanyCode); msg != "" {
		problems = append(problems, "-company-code: "+msg)
	}
	if in.HeadOffice {
		if in.HeadOfficeCode, msg = codes.Check(codes.Branch, in.HeadOfficeCode); msg != "" {
			problems = append(problems, "-head-office-code: "+msg)
		}
	} else if strings.TrimSpace(in.HeadOfficeCode) != "" {
		problems = append(problems, "-head-office-code: give it only with -head-office yes")
	}
	in.LegalName, in.ShortName = strings.TrimSpace(in.LegalName), strings.TrimSpace(in.ShortName)
	in.GSTIN = strings.ToUpper(strings.TrimSpace(in.GSTIN))
	in.City = strings.TrimSpace(in.City)
	in.AdminEmail = auth.NormaliseEmail(in.AdminEmail)
	in.AdminName = strings.TrimSpace(in.AdminName)
	if in.ShortName == "" {
		in.ShortName = in.LegalName
	}
	var types []string
	for _, t := range in.Types {
		if t = strings.ToUpper(strings.TrimSpace(t)); t != "" {
			types = append(types, t)
		}
	}
	in.Types = types

	if len(in.GroupName) < 2 {
		problems = append(problems, "-group-name: give the group's name")
	}
	if len(in.LegalName) < 2 || len(in.LegalName) > 160 {
		problems = append(problems, "-legal-name: use 2 to 160 characters")
	}
	if len(in.ShortName) > 40 {
		problems = append(problems, "-short-name: use at most 40 characters")
	}
	code := tax.StateCodeOf(in.State)
	if code == "" || code == tax.Abroad {
		problems = append(problems, fmt.Sprintf("-state: %q is not an Indian state name, for example Jharkhand or Bihar", in.State))
	} else {
		in.State = tax.StateName(code)
	}
	if in.GSTIN != "" {
		if !tax.GSTINPattern.MatchString(in.GSTIN) {
			problems = append(problems, "-gstin: this is not a valid GSTIN")
		} else if code != "" && in.GSTIN[:2] != code {
			problems = append(problems, fmt.Sprintf("-gstin: a GSTIN for %s starts with %s", tax.StateName(code), code))
		} else if p := tax.GSTINProblem(in.GSTIN); p != "" {
			problems = append(problems, "-gstin: "+p)
		}
	}
	if len(in.Types) == 0 {
		problems = append(problems, "-types: choose at least one business type, from "+strings.Join(TypeCodes(), ", "))
	}
	if !auth.ValidEmail(in.AdminEmail) {
		problems = append(problems, "-admin-email: give a valid email address")
	}
	if len(in.AdminName) < 2 {
		problems = append(problems, "-admin-name: give the administrator's full name")
	}
	if len(problems) > 0 {
		return in, errors.New("setup: " + strings.Join(problems, "; "))
	}
	return in, nil
}

// addCategories inserts the standard business categories, sub-categories and types for a group:
// all of them, or only the given type codes with the category and sub-category above each.
func addCategories(ctx context.Context, tx pgx.Tx, groupID uuid.UUID, ids map[string]uuid.UUID, only ...string) error {
	keep := func(code string) bool { return len(only) == 0 || slices.Contains(only, code) }
	for ci, c := range categories {
		if !slices.ContainsFunc(c.subs, func(s subDef) bool {
			return slices.ContainsFunc(s.types, func(t typeDef) bool { return keep(t.code) })
		}) {
			continue
		}
		cid := newID()
		ids["category:"+c.code] = cid
		if _, err := tx.Exec(ctx, `INSERT INTO business_categories (id, group_id, code, name, sort_order) VALUES ($1,$2,$3,$4,$5)`,
			cid, groupID, c.code, c.name, ci); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO business_category_modules (category_id, module_id)
			SELECT $1, id FROM modules WHERE code = ANY($2)`, cid, c.modules); err != nil {
			return err
		}
		for si, s := range c.subs {
			if !slices.ContainsFunc(s.types, func(t typeDef) bool { return keep(t.code) }) {
				continue
			}
			sid := newID()
			ids["subCategory:"+s.code] = sid
			if _, err := tx.Exec(ctx, `INSERT INTO business_sub_categories (id, category_id, code, name, sort_order) VALUES ($1,$2,$3,$4,$5)`,
				sid, cid, s.code, s.name, si); err != nil {
				return err
			}
			for ti, t := range s.types {
				if !keep(t.code) {
					continue
				}
				tid := newID()
				ids["type:"+t.code] = tid
				if _, err := tx.Exec(ctx, `INSERT INTO business_types (id, sub_category_id, code, name, sort_order) VALUES ($1,$2,$3,$4,$5)`,
					tid, sid, t.code, t.name, ti); err != nil {
					return err
				}
				if len(t.addModules) > 0 {
					if _, err := tx.Exec(ctx, `INSERT INTO business_type_modules (business_type_id, module_id, enabled)
						SELECT $1, id, true FROM modules WHERE code = ANY($2)`, tid, t.addModules); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// TypeCodes lists the standard business type codes the setup can give a company.
func TypeCodes() []string {
	var out []string
	for _, c := range categories {
		for _, s := range c.subs {
			for _, t := range s.types {
				out = append(out, t.code)
			}
		}
	}
	return out
}

func headOfficeName(city string) string {
	if city == "" {
		return "Head office"
	}
	return "Head office, " + city
}

// tempPassword makes a random password that meets the password policy. The admin must change it
// at first sign-in.
func tempPassword(email string) (string, error) {
	const (
		upper  = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		lower  = "abcdefghijkmnpqrstuvwxyz"
		digits = "23456789"
		symbol = "@#$%&*!?"
	)
	all := upper + lower + digits + symbol
	for {
		b := make([]byte, 16)
		for i := range b {
			set := all
			switch i {
			case 0:
				set = upper
			case 1:
				set = lower
			case 2:
				set = digits
			case 3:
				set = symbol
			}
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
			if err != nil {
				return "", err
			}
			b[i] = set[n.Int64()]
		}
		// Shuffle so the required characters are not always first.
		for i := len(b) - 1; i > 0; i-- {
			j, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
			if err != nil {
				return "", err
			}
			b[i], b[j.Int64()] = b[j.Int64()], b[i]
		}
		if pw := string(b); len(auth.PolicyProblems(pw, email)) == 0 {
			return pw, nil
		}
	}
}

// Package navigation serves the read-only facts the operational views need beyond /me: each
// authorised company's enabled modules and the company-owned location of each branch the user may
// work in (views 08 Location Wise and 09 Module Wise, docs/OPERATIONAL_VIEWS.md). It reads only
// the companies and branches /me already returns, so choosing a location or a module never widens
// what a user can see, enter, export or post. Duet D2, UAT assignment of 26 December 2026.
package navigation

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

// Companies lists the authorised companies the way /me does.
type Companies interface {
	Companies(ctx context.Context, p *auth.Principal) ([]authz.Company, error)
}

type Handler struct {
	pool   *pgxpool.Pool
	engine Companies
}

func New(pool *pgxpool.Pool, engine Companies) *Handler { return &Handler{pool: pool, engine: engine} }

// Module is a module enabled for a company.
type Module struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// BranchPlace is the company-owned location a branch stands at (G7).
type BranchPlace struct {
	ID           uuid.UUID `json:"id"`
	LocationID   uuid.UUID `json:"locationId"`
	LocationCode string    `json:"locationCode"`
	Location     string    `json:"location"`
}

type CompanyFacts struct {
	ID       uuid.UUID     `json:"id"`
	Modules  []Module      `json:"modules"`
	Branches []BranchPlace `json:"branches"`
}

// Get answers GET /me/navigation.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	p := auth.FromContext(r.Context())
	out := []CompanyFacts{}
	if p == nil || p.MustChangePassword || p.MFASetupRequired {
		httpx.JSON(w, http.StatusOK, map[string]any{"companies": out})
		return
	}
	companies, err := h.engine.Companies(r.Context(), p)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	facts, err := h.facts(r.Context(), p.UserID, companies)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"companies": facts})
}

func (h *Handler) facts(ctx context.Context, user uuid.UUID, companies []authz.Company) ([]CompanyFacts, error) {
	out := make([]CompanyFacts, 0, len(companies))
	if len(companies) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(companies))
	branches := []uuid.UUID{}
	index := map[uuid.UUID]int{}
	for i, c := range companies {
		ids = append(ids, c.ID)
		index[c.ID] = i
		out = append(out, CompanyFacts{ID: c.ID, Modules: []Module{}, Branches: []BranchPlace{}})
		for _, b := range c.Branches {
			branches = append(branches, b.ID)
		}
	}
	err := db.InCompanyTx(ctx, h.pool, user, ids, nil, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT em.company_id, m.code, m.name FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id
			 WHERE em.company_id = ANY($1) ORDER BY em.company_id, m.sort_order, m.code`, ids)
		if err != nil {
			return err
		}
		for rows.Next() {
			var cid uuid.UUID
			var m Module
			if err := rows.Scan(&cid, &m.Code, &m.Name); err != nil {
				rows.Close()
				return err
			}
			if i, ok := index[cid]; ok {
				out[i].Modules = append(out[i].Modules, m)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `
			SELECT b.company_id, b.id, l.id, l.code, l.name FROM branches b JOIN locations l ON l.id = b.location_id
			 WHERE b.id = ANY($1) ORDER BY b.company_id, l.code, b.code`, branches)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var cid uuid.UUID
			var b BranchPlace
			if err := rows.Scan(&cid, &b.ID, &b.LocationID, &b.LocationCode, &b.Location); err != nil {
				return err
			}
			if i, ok := index[cid]; ok {
				out[i].Branches = append(out[i].Branches, b)
			}
		}
		return rows.Err()
	})
	return out, err
}

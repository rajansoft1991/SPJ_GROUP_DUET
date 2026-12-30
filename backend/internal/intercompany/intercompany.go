package intercompany

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
)

// A pair is a durable matching reference. Each company confirms its own document. The pair does
// not post stock, ledger, payment or bank movement in either company.

type Handler struct{ pool *pgxpool.Pool }

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

func (h *Handler) Routes(r chi.Router) {
	r.Route("/intercompany", func(r chi.Router) {
		r.With(authz.Require("inventory.stock_transfer", authz.View)).Get("/pairs", h.list)
		r.With(authz.Require("inventory.stock_transfer", authz.Create)).Post("/pairs", h.create)
		r.With(authz.Require("inventory.stock_transfer", authz.Create)).Post("/pairs/{pairID}/confirm", h.confirm)
	})
}

type pairInput struct {
	TargetCompanyID string `json:"targetCompanyId"`
}

type confirmInput struct {
	Reference string `json:"reference"`
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in pairInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	target, err := uuid.Parse(in.TargetCompanyID)
	if err != nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"targetCompanyId": "Choose the other company."})
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"idempotencyKey": keyMsg})
		return
	}
	scope := authz.ScopeFrom(r.Context())
	user := auth.FromContext(r.Context())
	company := scope.Perms.Company.ID
	group := scope.Perms.Company.GroupID
	if target == company {
		httpx.Fail(w, http.StatusUnprocessableEntity, "validation", "An intercompany pair needs two companies.")
		return
	}
	var out map[string]any
	err = db.InCompanyTx(r.Context(), h.pool, user.UserID, []uuid.UUID{company, target}, nil, func(tx pgx.Tx) error {
		var existing uuid.UUID
		var status string
		err := tx.QueryRow(r.Context(), `SELECT id, status FROM intercompany_pairs WHERE group_id = $1 AND idempotency_key = $2`, group, k).Scan(&existing, &status)
		if err == nil {
			out = map[string]any{"id": existing, "status": status, "replayed": true}
			return nil
		}
		if err != pgx.ErrNoRows {
			return err
		}
		var sameGroup bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM companies WHERE id = $1 AND group_id = $2)`, target, group).Scan(&sameGroup); err != nil {
			return err
		}
		if !sameGroup {
			return &httpx.Problem{Status: http.StatusNotFound, Code: "not_found", Message: "The other company was not found."}
		}
		id := uuid.New()
		if _, err := tx.Exec(r.Context(), `INSERT INTO intercompany_pairs
			(id, group_id, source_company_id, target_company_id, idempotency_key, created_by)
			VALUES ($1, $2, $3, $4, $5, $6)`, id, group, company, target, k, user.UserID); err != nil {
			return err
		}
		out = map[string]any{"id": id, "status": "open", "replayed": false}
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	status := http.StatusCreated
	if out["replayed"] == true {
		status = http.StatusOK
	}
	httpx.JSON(w, status, out)
}

func (h *Handler) confirm(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "pairID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This pair was not found.")
		return
	}
	var in confirmInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reference = strings.TrimSpace(in.Reference)
	if in.Reference == "" || httpx.CharCount(in.Reference) > 40 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"reference": "Enter this company's own document reference."})
		return
	}
	scope := authz.ScopeFrom(r.Context())
	user := auth.FromContext(r.Context())
	company := scope.Perms.Company.ID
	var out map[string]any
	err = db.InCompanyTx(r.Context(), h.pool, user.UserID, []uuid.UUID{company}, nil, func(tx pgx.Tx) error {
		var source, target uuid.UUID
		var sourceRef, targetRef *string
		err := tx.QueryRow(r.Context(), `SELECT source_company_id, target_company_id, source_ref, target_ref
			FROM intercompany_pairs WHERE id = $1 FOR UPDATE`, id).Scan(&source, &target, &sourceRef, &targetRef)
		if err != nil {
			return err
		}
		switch company {
		case source:
			if sourceRef != nil && *sourceRef != in.Reference {
				return &httpx.Problem{Status: http.StatusConflict, Code: "already_confirmed", Message: "This company already confirmed a different reference."}
			}
			sourceRef = &in.Reference
		case target:
			if targetRef != nil && *targetRef != in.Reference {
				return &httpx.Problem{Status: http.StatusConflict, Code: "already_confirmed", Message: "This company already confirmed a different reference."}
			}
			targetRef = &in.Reference
		default:
			return pgx.ErrNoRows
		}
		status := "open"
		if sourceRef != nil && targetRef != nil {
			status = "matched"
		}
		if _, err := tx.Exec(r.Context(), `UPDATE intercompany_pairs SET source_ref = $2, target_ref = $3, status = $4 WHERE id = $1`,
			id, sourceRef, targetRef, status); err != nil {
			return err
		}
		out = map[string]any{"id": id, "status": status, "sourceRef": sourceRef, "targetRef": targetRef}
		return nil
	})
	if err == pgx.ErrNoRows {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This pair was not found.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	scope := authz.ScopeFrom(r.Context())
	user := auth.FromContext(r.Context())
	company := scope.Perms.Company.ID
	rows := []map[string]any{}
	err := db.InCompanyTx(r.Context(), h.pool, user.UserID, []uuid.UUID{company}, nil, func(tx pgx.Tx) error {
		found, err := tx.Query(r.Context(), `SELECT id, source_company_id, target_company_id, source_ref, target_ref, status
			FROM intercompany_pairs
			WHERE source_company_id = $1 OR target_company_id = $1
			ORDER BY created_at, id`, company)
		if err != nil {
			return err
		}
		defer found.Close()
		for found.Next() {
			var id, source, target uuid.UUID
			var sourceRef, targetRef *string
			var status string
			if err := found.Scan(&id, &source, &target, &sourceRef, &targetRef, &status); err != nil {
				return err
			}
			rows = append(rows, map[string]any{"id": id, "sourceCompanyId": source, "targetCompanyId": target,
				"sourceRef": sourceRef, "targetRef": targetRef, "status": status})
		}
		return found.Err()
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"pairs": rows})
}

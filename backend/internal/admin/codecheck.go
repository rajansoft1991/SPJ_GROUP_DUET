package admin

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
)

// ---- Code availability for the Add forms (CODE-LOCK-01) ----
//
// The Add forms ask, on blur or after typing stops, whether a code can be used, so a person sees a
// problem before saving. The answer is advice only: the save checks again inside its transaction,
// under the same lock as the database's own check, and decides. Only someone who could add at that
// place may ask, and the answer says only "available" or the message the save would give: never
// which company, location or record already holds the code.

type codeAnswer struct {
	Available bool   `json:"available"`
	Code      string `json:"code"`              // the code as it would be saved, when its format is right
	Message   string `json:"message,omitempty"` // why it cannot be used
}

func answerCode(w http.ResponseWriter, canon, msg string, taken bool) {
	switch {
	case msg != "":
		httpx.JSON(w, http.StatusOK, codeAnswer{Message: msg})
	case taken:
		httpx.JSON(w, http.StatusOK, codeAnswer{Code: canon, Message: codes.MsgDuplicate})
	default:
		httpx.JSON(w, http.StatusOK, codeAnswer{Available: true, Code: canon})
	}
}

// groupCodeAvailable answers for a new category, sub-category, type, company, location or head
// office of the group: GET /group/code-available?level=&code=&parentId=.
func (h *Handler) groupCodeAvailable(w http.ResponseWriter, r *http.Request) {
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	v := r.URL.Query()
	level, raw := v.Get("level"), v.Get("code")
	var sql string
	var scope uuid.UUID
	var cl codes.Level
	switch level {
	case "category":
		cl, scope, sql = codes.Category, q.nodes.group.ID, `SELECT EXISTS (SELECT 1 FROM business_categories WHERE group_id = $1 AND upper(btrim(code)) = $2)`
	case "subCategory", "type":
		parent, err := uuid.Parse(v.Get("parentId"))
		parentLevel := map[string]string{"subCategory": "category", "type": "subCategory"}[level]
		if err != nil {
			invalid(w, map[string]string{"parentId": "Choose where it belongs."})
			return
		}
		if ok, err := h.nodeInGroup(q, parentLevel, parent); err != nil {
			httpx.Internal(w, r, err)
			return
		} else if !ok {
			invalid(w, map[string]string{"parentId": "Choose where it belongs."})
			return
		}
		cl, scope = codes.Level(level), parent
		sql = map[string]string{
			"subCategory": `SELECT EXISTS (SELECT 1 FROM business_sub_categories WHERE category_id = $1 AND upper(btrim(code)) = $2)`,
			"type":        `SELECT EXISTS (SELECT 1 FROM business_types WHERE sub_category_id = $1 AND upper(btrim(code)) = $2)`,
		}[level]
	case "company":
		cl, scope, sql = codes.Company, q.nodes.group.ID, `SELECT EXISTS (SELECT 1 FROM companies WHERE group_id = $1 AND upper(btrim(code)) = $2)`
	case "location":
		// A new location is checked against the whole group, the strictest of its possible scopes:
		// an unassigned one is unique in the group, a company's in that company (G7).
		cl, scope, sql = codes.Branch, q.nodes.group.ID, `SELECT EXISTS (SELECT 1 FROM locations WHERE group_id = $1 AND upper(btrim(code)) = $2)`
	case "headOffice":
		// A new company's head office is its first location, and codes are unique per company (G7),
		// so only the format can refuse it.
		cl, scope, sql = codes.Branch, q.nodes.group.ID, `SELECT $1::uuid IS NULL AND $2::text IS NULL`
	default:
		invalid(w, map[string]string{"level": "Choose category, subCategory, type, company, location or headOffice."})
		return
	}
	canon, msg := codes.Check(cl, raw)
	taken := false
	if msg == "" {
		var err error
		if level == "location" {
			err = h.inGroup(q, func(tx pgx.Tx) error {
				return tx.QueryRow(q.ctx, sql, scope, canon).Scan(&taken)
			})
		} else {
			err = h.pool.QueryRow(q.ctx, sql, scope, canon).Scan(&taken)
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	answerCode(w, canon, msg, taken)
}

// branchCodeAvailable answers for a new branch of the company: GET /branches/code-available?code=.
// A new branch makes a new location of the company (G7), so the code must be free in both.
func (h *Handler) branchCodeAvailable(w http.ResponseWriter, r *http.Request) {
	if q, ok := h.load(w, r); ok {
		h.answerBranchCode(w, r, q)
	}
}

// groupBranchCodeAvailable answers the same for a company of the group, as a group administrator
// adds its branch: GET /group/companies/{targetID}/branches/code-available?code=.
func (h *Handler) groupBranchCodeAvailable(w http.ResponseWriter, r *http.Request) {
	if q, ok := h.forCompany(w, r, authz.Edit); ok {
		h.answerBranchCode(w, r, q)
	}
}

func (h *Handler) answerBranchCode(w http.ResponseWriter, r *http.Request, q *req) {
	canon, msg := codes.Check(codes.Branch, strings.TrimSpace(r.URL.Query().Get("code")))
	taken := false
	if msg == "" {
		err := h.inCompany(q, func(tx pgx.Tx) error {
			return tx.QueryRow(q.ctx, `
			SELECT EXISTS (SELECT 1 FROM locations WHERE company_id = $1 AND upper(btrim(code)) = $2)
			    OR EXISTS (SELECT 1 FROM branches WHERE company_id = $1 AND upper(btrim(code)) = $2)`, q.company, canon).Scan(&taken)
		})
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	answerCode(w, canon, msg, taken)
}

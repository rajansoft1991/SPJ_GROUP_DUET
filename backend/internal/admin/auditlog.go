package admin

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"spjerp/internal/httpx"
)

type auditRow struct {
	ID        int64           `json:"id"`
	At        time.Time       `json:"at"`
	Action    string          `json:"action"`
	Entity    *string         `json:"entity"`
	EntityID  *string         `json:"entityId"`
	IP        *string         `json:"ip"`
	UserAgent *string         `json:"userAgent"`
	Details   json.RawMessage `json:"details"`
	UserName  *string         `json:"userName"`
	UserEmail *string         `json:"userEmail"`
	Result    string          `json:"result"`    // success, failed, refused or unknown (B05 F27)
	RequestID *string         `json:"requestId"` // ties the entry to the request that made it
}

// Kinds of entries the log can be filtered by: the prefix of the action name.
var auditKinds = map[string]string{"auth": "auth.", "access": "access.", "role": "role.", "settings": "settings.", "sales": "sales.", "purchase": "purchase.", "inventory": "inventory.", "finance": "finance.", "hr": "hr.", "payroll": "payroll.", "manufacturing": "manufacturing.", "pos": "pos.", "master": "master."}

const auditPage = 50

// listAudit pages backwards through this company's entries, plus sign-in events of the
// people who have access here (those are not tied to one company).
func (h *Handler) listAudit(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	if httpx.CharCount(search) > 80 {
		search = httpx.ClipChars(search, 80)
	}
	prefix := auditKinds[r.URL.Query().Get("kind")]

	args := append([]any{q.company, before, search, prefix}, q.nodes.coverArgs()...)
	rows, err := h.pool.Query(q.ctx, `
		WITH members AS (SELECT DISTINCT ra.user_id FROM role_assignments ra WHERE `+coversSQL(5)+`)
		SELECT l.id, l.at, l.action, l.entity, l.entity_id, host(l.ip), l.user_agent, l.details, u.full_name, u.email,
CASE WHEN l.result<>'success' THEN l.result
     WHEN right(l.action,7)='_failed' THEN 'failed'
     WHEN right(l.action,8)='_refused' OR right(l.action,7)='_denied' OR right(l.action,10)='_throttled' OR l.action='auth.refresh_token_reuse' THEN 'refused'
     WHEN l.recorded_outcome IS NULL AND l.request_id IS NULL THEN 'unknown'
     ELSE l.result END, l.request_id
		  FROM audit_log l
		  LEFT JOIN users u ON u.id = l.user_id
		 WHERE (l.company_id = $1
		        OR (l.company_id IS NULL AND l.action LIKE 'auth.%' AND l.user_id IN (SELECT user_id FROM members)))
		   AND ($2 = 0 OR l.id < $2)
		   AND ($4 = '' OR l.action LIKE $4 || '%')
		   AND ($3 = '' OR l.action ILIKE '%' || $3 || '%' OR u.full_name ILIKE '%' || $3 || '%'
		        OR u.email ILIKE '%' || $3 || '%' OR l.details::text ILIKE '%' || $3 || '%')
		 ORDER BY l.id DESC
		 LIMIT `+strconv.Itoa(auditPage+1), args...)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []auditRow{}
	for rows.Next() {
		var a auditRow
		if err := rows.Scan(&a.ID, &a.At, &a.Action, &a.Entity, &a.EntityID, &a.IP, &a.UserAgent, &a.Details,
			&a.UserName, &a.UserEmail, &a.Result, &a.RequestID); err != nil {
			httpx.Internal(w, r, err)
			return
		}
		list = append(list, a)
	}
	if err := rows.Err(); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var next *int64
	if len(list) > auditPage {
		list = list[:auditPage]
		next = &list[auditPage-1].ID
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"entries": list, "nextBefore": next})
}

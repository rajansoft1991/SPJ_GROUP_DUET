package authz

import (
	"context"

	"github.com/google/uuid"
)

// BusinessMenus is the read-only business-master mapping for one company.
// No installed module code identifies Petroleum, Distribution, H&T or Warehousing,
// and type names are not used. The mapping stays unavailable until such a module exists.
type BusinessMenus struct {
	Status      string              `json:"status"`
	Reason      string              `json:"reason,omitempty"`
	Mappings    []BusinessMenuMap   `json:"mappings"`
	TypeModules map[string][]string `json:"typeModules"`
}

// BusinessMenuMap is one explicit type-to-group row. None are published while the mapping is unavailable.
type BusinessMenuMap struct {
	TypeID string `json:"typeId"`
	Group  string `json:"group"`
	Setup  string `json:"setup,omitempty"`
	Module string `json:"module,omitempty"`
}

// BusinessMenus returns type module codes and an unavailable mapping. It never guesses from names.
func (e *Engine) BusinessMenus(ctx context.Context, company uuid.UUID) (BusinessMenus, error) {
	out := BusinessMenus{Status: "unavailable", Mappings: []BusinessMenuMap{}, TypeModules: map[string][]string{}}
	rows, err := e.pool.Query(ctx, `
		SELECT cbt.business_type_id::text,
		       COALESCE(array_agg(m.code ORDER BY m.sort_order) FILTER (WHERE m.code IS NOT NULL), '{}')
		  FROM company_business_types cbt
		  LEFT JOIN business_type_enabled_modules em ON em.business_type_id = cbt.business_type_id
		  LEFT JOIN modules m ON m.id = em.module_id
		 WHERE cbt.company_id = $1
		 GROUP BY cbt.business_type_id`, company)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var codes []string
		if err := rows.Scan(&id, &codes); err != nil {
			return out, err
		}
		out.TypeModules[id] = codes
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.Reason = "No stored mapping links a type of business to Petroleum, Distribution, H&T or Warehousing Masters. Type names are not used."
	return out, nil
}

import type { Action, PermissionsResponse } from "./types";

/** Business-specific entries the operational scope rule covers (docs/OPERATIONAL_VIEWS.md). */
export const SCOPED_RESOURCES = new Set([
  "sales.invoice",
  "purchase.bill",
  "sales.quotation",
  "sales.order",
  "purchase.order",
  "sales.credit_note",
  "purchase.debit_note",
  "purchase.goods_receipt",
]);
const SCOPED_ACTIONS = new Set<Action>(["CREATE", "EDIT", "APPROVE", "IMPORT"]);

/**
 * True when the action is allowed company-wide, or at the given branch.
 * Without a branch, a grant at any branch counts (the screen then filters rows by branch).
 *
 * While the server enforces the operational scope rule, creating, editing, approving and
 * importing the covered entries count only grants whose place is stated, as the server does:
 * a right that comes only from a category, sub-category or type grant offers no button there.
 * Viewing, printing and reports are never narrowed by it.
 */
export function can(
  p: PermissionsResponse | undefined,
  resource: string,
  action: Action,
  branchId?: string | null,
) {
  if (!p) return false;
  const scoped =
    p.operationalScope === "enforce" &&
    SCOPED_RESOURCES.has(resource) &&
    SCOPED_ACTIONS.has(action);
  const wide = scoped ? p.scopedPermissions : p.permissions;
  const byBranch = scoped ? p.scopedBranchPermissions : p.branchPermissions;
  if (wide?.[resource]?.includes(action)) return true;
  if (branchId) return !!byBranch?.[branchId]?.[resource]?.includes(action);
  return Object.values(byBranch ?? {}).some((m) =>
    m[resource]?.includes(action),
  );
}

export function moduleEnabled(
  p: PermissionsResponse | undefined,
  module: string,
) {
  return !!p?.modules.includes(module);
}

/** Actions allowed on a resource: company-wide, plus any extra ones limited to branches. */
export function actionsFor(
  p: PermissionsResponse | undefined,
  resource: string,
) {
  const companyWide = new Set<Action>(p?.permissions[resource] ?? []);
  const byBranch: Record<string, Action[]> = {};
  for (const [branch, map] of Object.entries(p?.branchPermissions ?? {})) {
    const extra = (map[resource] ?? []).filter((a) => !companyWide.has(a));
    if (extra.length) byBranch[branch] = extra;
  }
  return { companyWide: [...companyWide], byBranch };
}

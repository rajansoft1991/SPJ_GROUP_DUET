import type { Action, PermissionsResponse } from "./types";

/**
 * True when the action is allowed company-wide, or at the given branch.
 * Without a branch, a grant at any branch counts (the screen then filters rows by branch).
 */
export function can(p: PermissionsResponse | undefined, resource: string, action: Action, branchId?: string | null) {
  if (!p) return false;
  if (p.permissions[resource]?.includes(action)) return true;
  if (branchId) return !!p.branchPermissions[branchId]?.[resource]?.includes(action);
  return Object.values(p.branchPermissions).some((m) => m[resource]?.includes(action));
}

export function moduleEnabled(p: PermissionsResponse | undefined, module: string) {
  return !!p?.modules.includes(module);
}

/** Actions allowed on a resource: company-wide, plus any extra ones limited to branches. */
export function actionsFor(p: PermissionsResponse | undefined, resource: string) {
  const companyWide = new Set<Action>(p?.permissions[resource] ?? []);
  const byBranch: Record<string, Action[]> = {};
  for (const [branch, map] of Object.entries(p?.branchPermissions ?? {})) {
    const extra = (map[resource] ?? []).filter((a) => !companyWide.has(a));
    if (extra.length) byBranch[branch] = extra;
  }
  return { companyWide: [...companyWide], byBranch };
}

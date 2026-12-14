/**
 * The operational context: the Company, Branch and Type of Business a user works in, and the
 * three ways of choosing it that are built (views 04, 05 and 07 of docs/OPERATIONAL_VIEWS.md).
 * Every view resolves to the same context for the same selection; this file holds the shared
 * rules so the selector, the shell and the forms agree. Everything is keyed by id: equal names,
 * codes or addresses are never merged.
 */
import type { Branch, Company, MeResponse, PermissionsResponse, TypePath, Action } from "./types";

/** The views built now. 05 Company Wise is the default. */
export type OperationalView = "company" | "type" | "branch";

export const OPERATIONAL_VIEWS: { id: OperationalView; code: string; label: string; path: string }[] = [
  { id: "company", code: "05", label: "Company wise", path: "Company › Branch › Type" },
  { id: "type", code: "04", label: "Business type wise", path: "Type › Company › Branch" },
  { id: "branch", code: "07", label: "Branch wise", path: "Branch › Type" },
];

export const DEFAULT_VIEW: OperationalView = "company";

/** What the user works in. branchId null = company level (all branches the user may see). */
export type OperationalContext = {
  view: OperationalView;
  companyId: string;
  branchId: string | null;
  typeId: string | null;
};

/** A type of business with its classification, so equal names in two sub-categories stay apart. */
export function typeLabel(t: Pick<TypePath, "type" | "subCategory" | "category">) {
  return `${t.type} · ${t.subCategory} › ${t.category}`;
}

/** A branch with its company, so two companies' branches of the same name stay apart. */
export function branchLabel(b: Pick<Branch, "name" | "code">, c: Pick<Company, "name">) {
  return `${b.name} (${b.code}) · ${c.name}`;
}

/** Whether the user may pick this branch for business-specific work: a grant states the place. */
export function branchScoped(c: Company, b: Branch) {
  return c.scopedAll || b.scoped;
}

/** The company's types that are mapped to the branch, in the company's order. */
export function branchTypes(c: Company, b: Branch): TypePath[] {
  const mapped = new Set(b.types ?? []);
  return c.types.filter((t) => mapped.has(t.typeId));
}

/** Why a branch cannot be used for business-specific work, or null when it can. */
export type BranchProblem = "review" | "not-ready" | null;

export function branchProblem(c: Company, b: Branch): BranchProblem {
  if (!branchScoped(c, b)) return "review";
  if (!(b.types ?? []).length) return "not-ready";
  return null;
}

export const PROBLEM_TEXT: Record<Exclude<BranchProblem, null>, string> = {
  review:
    "Your access here comes only from a category, sub-category or type grant, which does not say which company or branch it covers. An administrator needs to review it before you can make business entries here.",
  "not-ready": "No line of business is set up for this branch yet, so business entries cannot be made here. An administrator maps it in Group Business.",
};

/**
 * How the type of business stands for a company and branch.
 * - company-level: no branch chosen (company functions, admin, reports, head office common work)
 * - set: the chosen type is valid at the branch
 * - derived: exactly one type is mapped at the branch, so it is the type
 * - choose: several types are mapped and none (or an invalid one) is chosen: the user must pick
 * - review / not-ready / no-branch: business-specific work is not possible; say why
 * Never falls back to the first or the primary type.
 */
export type TypeResolution =
  | { state: "company-level"; typeId: null }
  | { state: "set" | "derived"; typeId: string }
  | { state: "choose"; typeId: null; options: TypePath[] }
  | { state: "review" | "not-ready"; typeId: null }
  | { state: "no-branch"; typeId: null };

export function resolveType(c: Company, branchId: string | null, wanted: string | null): TypeResolution {
  if (!branchId) return c.branches.length ? { state: "company-level", typeId: null } : { state: "no-branch", typeId: null };
  const b = c.branches.find((x) => x.id === branchId);
  if (!b) return { state: "company-level", typeId: null };
  const problem = branchProblem(c, b);
  if (problem) return { state: problem, typeId: null };
  const options = branchTypes(c, b);
  if (wanted && options.some((t) => t.typeId === wanted)) return { state: "set", typeId: wanted };
  if (options.length === 1) return { state: "derived", typeId: options[0].typeId };
  return { state: "choose", typeId: null, options };
}

/** Companies, in the user's list, that have the type and give the user some access. */
export function companiesWithType(me: MeResponse, typeId: string) {
  return me.companies.filter((c) => c.types.some((t) => t.typeId === typeId));
}

/** Branches of a company where the type is mapped and the user's grant states the place. */
export function eligibleBranches(c: Company, typeId: string) {
  return c.branches.filter((b) => branchScoped(c, b) && (b.types ?? []).includes(typeId));
}

/** Every type of business across the user's companies, once per type id. */
export function allTypes(me: MeResponse): TypePath[] {
  const seen = new Map<string, TypePath>();
  for (const c of me.companies) for (const t of c.types) if (!seen.has(t.typeId)) seen.set(t.typeId, { ...t, primary: false });
  return [...seen.values()].sort((a, b) => typeLabel(a).localeCompare(typeLabel(b)));
}

/** Every branch across the user's companies, with its company. */
export function allBranches(me: MeResponse) {
  return me.companies.flatMap((c) => c.branches.map((b) => ({ company: c, branch: b })));
}

/**
 * Checks a remembered context against what the user may use now (after a refresh, a change of
 * access or mapping, or another user signing in). Returns the context to use and, when something
 * had to be dropped, a sentence saying what.
 */
export function revalidate(c: Company, saved: Partial<OperationalContext> | null): { ctx: OperationalContext; notice: string | null } {
  const view = OPERATIONAL_VIEWS.some((v) => v.id === saved?.view) ? (saved!.view as OperationalView) : DEFAULT_VIEW;
  const fallbackBranch = c.allBranches ? null : (c.branches.find((b) => branchScoped(c, b))?.id ?? c.branches[0]?.id ?? null);
  let branchId: string | null = saved?.branchId === undefined ? fallbackBranch : saved.branchId;
  let notice: string | null = null;
  if (branchId === null && !c.allBranches) branchId = fallbackBranch;
  if (branchId) {
    const b = c.branches.find((x) => x.id === branchId);
    if (!b || !branchScoped(c, b)) {
      if (saved?.branchId) notice = "The branch you last worked in is no longer available to you, so it was cleared.";
      branchId = fallbackBranch;
    }
  }
  let typeId = saved?.typeId ?? null;
  if (typeId) {
    const r = resolveType(c, branchId, typeId);
    if (r.state !== "set") {
      if (!notice && saved?.typeId) notice = "The line of business you last chose is no longer valid there, so it was cleared.";
      typeId = r.state === "derived" ? r.typeId : null;
    }
  } else {
    const r = resolveType(c, branchId, null);
    typeId = r.state === "derived" ? r.typeId : null;
  }
  return { ctx: { view, companyId: c.id, branchId, typeId }, notice };
}

// ---------- Storage ----------
// Per signed-in user and company, so nothing of another user or company is reused. sessionStorage
// keeps each tab independent; localStorage only seeds a new tab with the last choice, and every
// value is revalidated before use.

const key = (userId: string, companyId: string) => `spj-opctx:${userId}:${companyId}`;

export function loadContext(userId: string, companyId: string): Partial<OperationalContext> | null {
  try {
    const raw = sessionStorage.getItem(key(userId, companyId)) ?? localStorage.getItem(key(userId, companyId));
    if (!raw) return null;
    const v = JSON.parse(raw) as Partial<OperationalContext>;
    return v && typeof v === "object" && v.companyId === companyId ? v : null;
  } catch {
    return null;
  }
}

export function saveContext(userId: string, ctx: OperationalContext) {
  try {
    const raw = JSON.stringify(ctx);
    sessionStorage.setItem(key(userId, ctx.companyId), raw);
    localStorage.setItem(key(userId, ctx.companyId), raw);
  } catch {}
}

// ---------- Rights ----------

/**
 * True when the action is allowed at the branch through a grant whose place is stated. Rights
 * that come only from a category, sub-category or type grant do not count.
 */
export function canScoped(p: PermissionsResponse | undefined, resource: string, action: Action, branchId: string | null) {
  if (!p) return false;
  if (p.scopedPermissions?.[resource]?.includes(action)) return true;
  return !!branchId && !!p.scopedBranchPermissions?.[branchId]?.[resource]?.includes(action);
}

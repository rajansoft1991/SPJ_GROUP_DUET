/**
 * The operational context: the Company, Branch and Type of Business a user works in, and the
 * ways of choosing it (views 01 to 09 of docs/OPERATIONAL_VIEWS.md; 10 Consolidated is reporting only).
 * Every view resolves to the same context for the same selection; this file holds the shared
 * rules so the selector, the shell and the forms agree. Everything is keyed by id: equal names,
 * codes or addresses are never merged.
 */
import type { Branch, Company, MeResponse, PermissionsResponse, TypePath, Action } from "./types";

/**
 * The ways of choosing the working context (docs/OPERATIONAL_VIEWS.md). 05 Company Wise is the
 * default. Views 01, 02, 03, 08 and 09 only narrow the lists by a group, classification, location
 * or module before the same Company, Branch and Type steps; they never widen rights. View 10
 * Consolidated is reporting only and is not an entry context, so it is not listed here.
 */
export type OperationalView = "group" | "category" | "subCategory" | "type" | "company" | "companyType" | "branch" | "location" | "module";

export const OPERATIONAL_VIEWS: { id: OperationalView; code: string; label: string; short: string; path: string }[] = [
  { id: "company", code: "05", label: "Company wise", short: "Company", path: "Company › Branch › Type" },
  { id: "type", code: "04", label: "Business type wise", short: "Type", path: "Type › Company › Branch" },
  { id: "branch", code: "07", label: "Branch wise", short: "Branch", path: "Branch › Type" },
  { id: "group", code: "01", label: "Group wise", short: "Group", path: "Group › Category › Sub-category › Type › Company › Branch" },
  { id: "category", code: "02", label: "Business category wise", short: "Category", path: "Category › Sub-category › Type › Company › Branch" },
  { id: "subCategory", code: "03", label: "Business sub-category wise", short: "Sub-category", path: "Sub-category › Type › Company › Branch" },
  { id: "companyType", code: "06", label: "Company business wise", short: "Company business", path: "Company › Type › Branch" },
  { id: "location", code: "08", label: "Location wise", short: "Location", path: "Location › Company › Branch › Type" },
  { id: "module", code: "09", label: "Module wise", short: "Module", path: "Module › Company › Branch › Type" },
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

/** Whether the server refuses entries that break the rule ("enforce") or still allows them ("off"). */
export type ScopeMode = "off" | "enforce";

/**
 * Says why a branch cannot be used for business-specific work. The wording follows the server's
 * mode: while the rule is off (compatibility mode) the server still accepts such entries, so the
 * text never claims a block that does not happen.
 */
export function problemText(problem: Exclude<BranchProblem, null>, mode: ScopeMode): string {
  if (problem === "review") {
    return mode === "enforce"
      ? "Your access here comes only from a category, sub-category or type grant, which does not say which company or branch it covers. An administrator needs to review it before you can make business entries here."
      : "Your access here comes only from a category, sub-category or type grant, which does not say which company or branch it covers. The server still accepts your entries in compatibility mode, but they will be refused once an administrator switches the rule on, so ask for an access review.";
  }
  return mode === "enforce"
    ? "No line of business is set up for this branch yet, so business entries cannot be made here. An administrator maps it in Group Business."
    : "No line of business is set up for this branch yet. In compatibility mode the server still accepts entries here under the company's primary line of business; once the rule is switched on they will be refused until an administrator maps the branch in Group Business.";
}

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
 * What still has to be chosen before business entries can be made in the working context:
 * "branch" when a branch-limited user has several branches and none is validly chosen, or the
 * remembered branch (of any user, company-wide ones included) is no longer available; "type" when the remembered line of business is no
 * longer valid at the branch. null when nothing is pending.
 */
export type Pending = "branch" | "type" | null;

/**
 * Checks a remembered context against what the user may use now (after a refresh, a change of
 * access or mapping, stale storage or another user signing in). Incompatible ids are cleared,
 * never replaced by another branch or type: when something had to be dropped the user chooses
 * again (pending), and the notice says what was dropped. Only when nothing was remembered is a
 * single available option taken, because then there is nothing to choose.
 *
 * branchId null means company level, and only for a user with company-wide access; for a
 * branch-limited user null never stands for "all branches": it means no branch is chosen yet.
 */
export function revalidate(
  c: Company,
  saved: Partial<OperationalContext> | null,
): { ctx: OperationalContext; notice: string | null; pending: Pending } {
  const view = OPERATIONAL_VIEWS.some((v) => v.id === saved?.view) ? (saved!.view as OperationalView) : DEFAULT_VIEW;
  const usable = c.branches.filter((b) => branchScoped(c, b));
  const hadBranch = typeof saved?.branchId === "string";
  let notice: string | null = null;
  let pending: Pending = null;

  let branchId: string | null = null;
  if (hadBranch) {
    if (usable.some((b) => b.id === saved!.branchId)) branchId = saved!.branchId!;
    else notice = "The branch you last worked in is no longer available to you, so it was cleared. Choose where you are working before making entries.";
  }
  const dropped = hadBranch && !branchId; // the remembered branch was invalidated
  if (!branchId) {
    if (!hadBranch && !c.allBranches && usable.length === 1) {
      // First use (nothing remembered) by a branch-limited user with one branch: nothing to choose.
      branchId = usable[0].id;
    } else if (usable.length && (dropped || !c.allBranches)) {
      // They choose: a branch-limited user with several branches, or anyone whose remembered
      // branch was dropped. A company-wide user is not moved to another branch either, even when
      // only one is left: company level after an invalidation is not a choice they made. Their
      // deliberate company-level choice (branchId null remembered) stays company level.
      pending = "branch";
    }
  }

  let typeId: string | null = null;
  // A type was chosen for the remembered branch; once that branch is gone it is not carried over.
  const wanted = dropped ? null : (saved?.typeId ?? null);
  const r = resolveType(c, branchId, wanted);
  if (r.state === "set") typeId = r.typeId;
  else if (wanted && branchId && !notice) {
    notice = "The line of business you last chose is no longer valid at this branch, so it was cleared. Choose it again before making entries.";
    pending = "type";
  } else if (r.state === "derived" && !(wanted && branchId)) typeId = r.typeId;

  return { ctx: { view, companyId: c.id, branchId, typeId }, notice, pending };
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

/**
 * The selector's state machine for operational views 01 to 09. Pure, so the selector renders,
 * chooses, goes back and completes from one resolved draft, and tests can drive it. See
 * docs/OPERATIONAL_VIEWS.md (context resolution).
 *
 * Rules:
 * - every view ends in the same context: company, branch, type. Group, category, sub-category,
 *   location and module steps only narrow the lists; they never add a company, branch or type the
 *   user cannot already see, so no navigation direction widens rights
 * - a step is filled in by itself only when it has exactly one enabled choice and that choice is
 *   eligible (it leads somewhere business entries can be made, or is company level); a step the
 *   user went back to is always shown, even with one choice
 * - when a step has no enabled choice the result is "blocked" with the reason, never an empty list
 * - when every step is decided the result is "done"; nothing is applied until the user asks
 */
import {
  branchProblem,
  branchTypes,
  eligibleBranches,
  typeLabel,
  type BranchProblem,
  type OperationalView,
} from "./operational-context";
import type { Branch, Company, NavCompany, NavModule, TypePath } from "./types";

export type FilterStep = "group" | "category" | "subCategory" | "location" | "module";
export type Step = FilterStep | "company" | "branch" | "type";

/** Steps of each view, in order. */
export const STEPS: Record<OperationalView, Step[]> = {
  group: ["group", "category", "subCategory", "type", "company", "branch"], // 01
  category: ["category", "subCategory", "type", "company", "branch"], //       02
  subCategory: ["subCategory", "type", "company", "branch"], //                03
  type: ["type", "company", "branch"], //                                      04: Type > authorised Company > eligible Branch
  company: ["company", "branch", "type"], //                                   05: Company > authorised Branch > applicable Type
  companyType: ["company", "type", "branch"], //                               06: Company > Type > Branch mapping it
  branch: ["branch", "type"], //                                               07: authorised Company Branch > applicable Type
  location: ["location", "company", "branch", "type"], //                      08: company-owned Location > its Branch > Type
  module: ["module", "company", "branch", "type"], //                          09: Module > Company > Branch > Type
};

/** Views where the type of business is chosen before the company (04 and its narrower forms). */
const TYPE_FIRST: OperationalView[] = ["type", "group", "category", "subCategory"];
export const typeFirst = (v: OperationalView) => TYPE_FIRST.includes(v);

/** A choice in progress. branchSet with branchId null = company level; typeSet with typeId null = no type. */
export type Draft = {
  companyId: string | null;
  branchId: string | null;
  branchSet: boolean;
  typeId: string | null;
  typeSet: boolean;
  groupId?: string | null;
  categoryId?: string | null;
  subCategoryId?: string | null;
  locationId?: string | null;
  moduleCode?: string | null;
};

export const EMPTY_DRAFT: Draft = {
  companyId: null, branchId: null, branchSet: false, typeId: null, typeSet: false,
  groupId: null, categoryId: null, subCategoryId: null, locationId: null, moduleCode: null,
};

/** One row of a step. enabled: may be picked; eligible: leads to a usable context. */
export type Choice = {
  key: string;
  step: Step;
  patch: Partial<Draft>;
  enabled: boolean;
  eligible: boolean;
  company?: Company;
  branch?: Branch | null; // null = company level
  type?: TypePath;
  /** For a filter step: the row's own label and a second line. */
  label?: string;
  detail?: string;
  /** For a branch: why it cannot be used for business entries. For a company in view 04: eligible branches. */
  problem?: BranchProblem;
  count?: number;
};

/** Why a step has nothing to offer. */
export type BlockReason = "review" | "not-ready" | "no-branch" | "no-type";

export type Resolution = {
  draft: Draft;
  state: { kind: "ask"; step: Step; choices: Choice[] } | { kind: "done" } | { kind: "blocked"; step: Step; reason: BlockReason };
};

const companyOf = (companies: Company[], id: string | null) => companies.find((c) => c.id === id) ?? null;

/**
 * The companies, branches and types the draft's filters leave, from what /me returned. Only
 * removes: a filter never adds a company, a branch or a type.
 */
export function narrow(d: Draft, companies: Company[], nav: NavCompany[] = []): Company[] {
  const navOf = (id: string) => nav.find((n) => n.id === id);
  return companies
    .filter((c) => !d.groupId || c.groupId === d.groupId)
    .filter((c) => !d.moduleCode || (navOf(c.id)?.modules ?? []).some((m) => m.code === d.moduleCode))
    .map((c) => {
      let types = c.types;
      if (d.categoryId) types = types.filter((t) => t.categoryId === d.categoryId);
      if (d.subCategoryId) types = types.filter((t) => t.subCategoryId === d.subCategoryId);
      let branches = c.branches;
      if (d.locationId) {
        const at = new Set((navOf(c.id)?.branches ?? []).filter((p) => p.locationId === d.locationId).map((p) => p.id));
        branches = branches.filter((b) => at.has(b.id));
      }
      return types === c.types && branches === c.branches ? c : { ...c, types, branches, allBranches: d.locationId ? false : c.allBranches };
    })
    .filter((c) => !d.locationId || c.branches.length > 0);
}

/** Whether a company in the narrowed list has somewhere a type can be worked in. */
const usable = (c: Company) => c.types.some((t) => eligibleBranches(c, t.typeId).length > 0);

function uniqueTypes(companies: Company[]): TypePath[] {
  const seen = new Map<string, TypePath>();
  for (const c of companies) for (const t of c.types) if (!seen.has(t.typeId)) seen.set(t.typeId, { ...t, primary: false });
  return [...seen.values()].sort((a, b) => typeLabel(a).localeCompare(typeLabel(b)));
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

function filterChoices(step: FilterStep, d: Draft, all: Company[], nav: NavCompany[]): Choice[] {
  const scope = narrow(d, all, nav);
  if (step === "group") {
    const groups = new Map<string, { name: string; companies: Company[] }>();
    for (const c of all) {
      const g = groups.get(c.groupId) ?? { name: c.group, companies: [] };
      g.companies.push(c);
      groups.set(c.groupId, g);
    }
    return [...groups.entries()].map(([id, g]) => {
      const ok = g.companies.some(usable);
      return { key: id, step, patch: { groupId: id }, enabled: ok, eligible: ok, label: g.name, detail: plural(g.companies.length, "company", "companies"), count: g.companies.length };
    });
  }
  if (step === "category" || step === "subCategory") {
    const idOf = (t: TypePath) => (step === "category" ? t.categoryId : t.subCategoryId);
    const rows = new Map<string, { label: string; parent: string; ok: boolean; types: Set<string> }>();
    for (const c of scope)
      for (const t of c.types) {
        const r = rows.get(idOf(t)) ?? { label: step === "category" ? t.category : t.subCategory, parent: step === "category" ? "" : t.category, ok: false, types: new Set<string>() };
        r.types.add(t.typeId);
        if (eligibleBranches(c, t.typeId).length > 0) r.ok = true;
        rows.set(idOf(t), r);
      }
    return [...rows.entries()]
      .sort((a, b) => a[1].label.localeCompare(b[1].label))
      .map(([id, r]) => ({
        key: id, step, patch: step === "category" ? { categoryId: id } : { subCategoryId: id }, enabled: r.ok, eligible: r.ok,
        label: r.label, detail: [r.parent, plural(r.types.size, "type", "types")].filter(Boolean).join(" · "), count: r.types.size,
      }));
  }
  if (step === "location") {
    const out: Choice[] = [];
    for (const c of scope) {
      const places = nav.find((n) => n.id === c.id)?.branches ?? [];
      for (const b of c.branches) {
        const p = places.find((x) => x.id === b.id);
        if (!p) continue;
        const problem = branchProblem(c, b);
        // Each location belongs to one company (G7): its row always names that company.
        out.push({
          key: `${c.id}:${p.locationId}`, step, patch: { locationId: p.locationId, companyId: c.id }, enabled: problem !== "review", eligible: problem === null,
          company: c, branch: b, problem, label: `${p.location} (${p.locationCode})`, detail: `${c.name} · ${b.name} (${b.code})`,
        });
      }
    }
    return out.sort((a, b) => (a.label ?? "").localeCompare(b.label ?? ""));
  }
  // module
  const mods = new Map<string, { m: NavModule; companies: Company[] }>();
  for (const c of scope)
    for (const m of nav.find((n) => n.id === c.id)?.modules ?? []) {
      const r = mods.get(m.code) ?? { m, companies: [] };
      r.companies.push(c);
      mods.set(m.code, r);
    }
  return [...mods.values()].map(({ m, companies }) => ({
    key: m.code, step, patch: { moduleCode: m.code }, enabled: true, eligible: true, label: m.name,
    detail: plural(companies.length, "company", "companies"), count: companies.length,
  }));
}

/** The choices of a step, given the steps already decided in the draft. */
export function choices(view: OperationalView, step: Step, d: Draft, all: Company[], nav: NavCompany[] = []): Choice[] {
  if (step === "group" || step === "category" || step === "subCategory" || step === "location" || step === "module") {
    return filterChoices(step, d, all, nav);
  }
  const companies = narrow(d, all, nav);
  if (step === "company") {
    if (typeFirst(view) && d.typeId) {
      return companies
        .filter((c) => c.types.some((t) => t.typeId === d.typeId))
        .map((c) => {
          const n = eligibleBranches(c, d.typeId!).length;
          return { key: c.id, step, patch: { companyId: c.id }, enabled: n > 0, eligible: n > 0, company: c, count: n };
        });
    }
    if (view === "companyType") {
      return companies.map((c) => ({ key: c.id, step, patch: { companyId: c.id }, enabled: usable(c), eligible: usable(c), company: c }));
    }
    return companies.map((c) => ({ key: c.id, step, patch: { companyId: c.id }, enabled: true, eligible: true, company: c }));
  }
  if (step === "branch") {
    if (view === "branch") {
      return companies.flatMap((c) =>
        c.branches.map((b) => {
          const problem = branchProblem(c, b);
          return {
            key: b.id, step, patch: { companyId: c.id, branchId: b.id, branchSet: true },
            enabled: problem !== "review", eligible: problem === null, company: c, branch: b, problem,
          };
        }),
      );
    }
    const c = companyOf(companies, d.companyId);
    if (!c) return [];
    if ((typeFirst(view) || view === "companyType") && d.typeId) {
      return eligibleBranches(c, d.typeId).map((b) => ({
        key: b.id, step, patch: { branchId: b.id, branchSet: true }, enabled: true, eligible: true, company: c, branch: b, problem: null,
      }));
    }
    const out: Choice[] = [];
    if (c.allBranches && view !== "location") {
      out.push({ key: "all", step, patch: { branchId: null, branchSet: true, typeId: null, typeSet: true }, enabled: true, eligible: true, company: c, branch: null });
    }
    for (const b of c.branches) {
      const problem = branchProblem(c, b);
      out.push({ key: b.id, step, patch: { branchId: b.id, branchSet: true }, enabled: problem !== "review", eligible: problem === null, company: c, branch: b, problem });
    }
    return out;
  }
  // type
  if (typeFirst(view)) {
    return uniqueTypes(companies).map((t) => {
      const ok = companies.some((c) => c.types.some((x) => x.typeId === t.typeId) && eligibleBranches(c, t.typeId).length > 0);
      return { key: t.typeId, step, patch: { typeId: t.typeId, typeSet: true }, enabled: ok, eligible: ok, type: t };
    });
  }
  const c = companyOf(companies, d.companyId);
  if (view === "companyType") {
    if (!c) return [];
    return c.types.map((t) => {
      const n = eligibleBranches(c, t.typeId).length;
      return { key: t.typeId, step, patch: { typeId: t.typeId, typeSet: true }, enabled: n > 0, eligible: n > 0, company: c, type: t, count: n };
    });
  }
  const b = c?.branches.find((x) => x.id === d.branchId);
  if (!c || !b || branchProblem(c, b)) return [];
  return branchTypes(c, b).map((t) => ({ key: t.typeId, step, patch: { typeId: t.typeId, typeSet: true }, enabled: true, eligible: true, company: c, branch: b, type: t }));
}

const FILTER_FIELD: Record<FilterStep, keyof Draft> = {
  group: "groupId", category: "categoryId", subCategory: "subCategoryId", location: "locationId", module: "moduleCode",
};

const decided = (step: Step, d: Draft) =>
  step === "company" ? d.companyId !== null : step === "branch" ? d.branchSet : step === "type" ? d.typeSet : (d[FILTER_FIELD[step]] ?? null) !== null;

/**
 * Works out where a draft stands: the next step to ask (with its choices), done, or blocked.
 * Single eligible choices are filled in, except at the step named by hold (the step the user went
 * back to). The returned draft is the one to render, choose from, go back from and complete.
 */
export function resolveDraft(view: OperationalView, d0: Draft, companies: Company[], hold: Step | null = null, nav: NavCompany[] = []): Resolution {
  const d: Draft = { ...EMPTY_DRAFT, ...d0 };
  for (const step of STEPS[view]) {
    if (decided(step, d)) continue;
    if (step === "type" && !typeFirst(view) && view !== "companyType") {
      const c = companyOf(narrow(d, companies, nav), d.companyId);
      if (d.branchSet && d.branchId === null) {
        d.typeId = null; // company level: no line of business
        d.typeSet = true;
        continue;
      }
      const b = c?.branches.find((x) => x.id === d.branchId);
      if (c && b) {
        const problem = branchProblem(c, b);
        if (problem) return { draft: d, state: { kind: "blocked", step, reason: problem } };
      }
    }
    const list = choices(view, step, d, companies, nav);
    const enabled = list.filter((x) => x.enabled);
    if (!enabled.length) {
      const reason: BlockReason = step === "type" ? "no-type" : list.length ? "review" : "no-branch";
      return { draft: d, state: { kind: "blocked", step, reason } };
    }
    if (enabled.length === 1 && enabled[0].eligible && hold !== step) {
      Object.assign(d, enabled[0].patch);
      continue;
    }
    return { draft: d, state: { kind: "ask", step, choices: list } };
  }
  return { draft: d, state: { kind: "done" } };
}

/** Clears a step and every step after it, to choose again from there. */
export function backTo(view: OperationalView, to: Step, d: Draft): Draft {
  const steps = STEPS[view];
  const out: Draft = { ...EMPTY_DRAFT, ...d };
  for (const s of steps.slice(steps.indexOf(to))) {
    if (s === "company") out.companyId = null;
    else if (s === "branch") {
      out.branchId = null;
      out.branchSet = false;
      if (view === "branch") out.companyId = null; // in 07 the branch row also chose the company
    } else if (s === "type") {
      out.typeId = null;
      out.typeSet = false;
    } else {
      if (s === "location") out.companyId = null; // in 08 the location row also chose its company
      (out as Record<string, unknown>)[FILTER_FIELD[s]] = null;
    }
  }
  return out;
}

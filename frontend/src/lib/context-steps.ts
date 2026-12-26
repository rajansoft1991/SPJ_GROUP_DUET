/**
 * The selector's state machine for the operational views built now (05, 04, 07). Pure, so the
 * selector renders, chooses, goes back and completes from one resolved draft, and tests can
 * drive it. See docs/OPERATIONAL_VIEWS.md (context resolution).
 *
 * Rules:
 * - a step is filled in by itself only when it has exactly one enabled choice and that choice is
 *   eligible (it leads somewhere business entries can be made, or is company level); a step the
 *   user went back to is always shown, even with one choice
 * - when a step has no enabled choice the result is "blocked" with the reason, never an empty list
 * - when every step is decided the result is "done"; nothing is applied until the user asks
 */
import {
  allTypes,
  branchProblem,
  branchTypes,
  eligibleBranches,
  type BranchProblem,
  type OperationalView,
} from "./operational-context";
import type { Branch, Company, TypePath } from "./types";

export type Step = "company" | "branch" | "type";

/** Steps of each view, in order. Every view ends in the same context: company, branch, type. */
export const STEPS: Record<OperationalView, Step[]> = {
  company: ["company", "branch", "type"], // 05: Company > authorised Branch > applicable Type
  type: ["type", "company", "branch"], //    04: Type > authorised Company > eligible Branch
  branch: ["branch", "type"], //             07: authorised Company Branch > applicable Type
};

/** A choice in progress. branchSet with branchId null = company level; typeSet with typeId null = no type. */
export type Draft = {
  companyId: string | null;
  branchId: string | null;
  branchSet: boolean;
  typeId: string | null;
  typeSet: boolean;
};

export const EMPTY_DRAFT: Draft = {
  companyId: null,
  branchId: null,
  branchSet: false,
  typeId: null,
  typeSet: false,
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
  /** For a branch: why it cannot be used for business entries. For a company in view 04: eligible branches. */
  problem?: BranchProblem;
  count?: number;
};

/** Why a step has nothing to offer. */
export type BlockReason = "review" | "not-ready" | "no-branch" | "no-type";

export type Resolution = {
  draft: Draft;
  state:
    | { kind: "ask"; step: Step; choices: Choice[] }
    | { kind: "done" }
    | { kind: "blocked"; step: Step; reason: BlockReason };
};

const companyOf = (companies: Company[], id: string | null) =>
  companies.find((c) => c.id === id) ?? null;

/** The choices of a step, given the steps already decided in the draft. */
export function choices(
  view: OperationalView,
  step: Step,
  d: Draft,
  companies: Company[],
): Choice[] {
  if (step === "company") {
    if (view === "type" && d.typeId) {
      return companies
        .filter((c) => c.types.some((t) => t.typeId === d.typeId))
        .map((c) => {
          const n = eligibleBranches(c, d.typeId!).length;
          return {
            key: c.id,
            step,
            patch: { companyId: c.id },
            enabled: n > 0,
            eligible: n > 0,
            company: c,
            count: n,
          };
        });
    }
    return companies.map((c) => ({
      key: c.id,
      step,
      patch: { companyId: c.id },
      enabled: true,
      eligible: true,
      company: c,
    }));
  }
  if (step === "branch") {
    if (view === "branch") {
      return companies.flatMap((c) =>
        c.branches.map((b) => {
          const problem = branchProblem(c, b);
          return {
            key: b.id,
            step,
            patch: { companyId: c.id, branchId: b.id, branchSet: true },
            enabled: problem !== "review",
            eligible: problem === null,
            company: c,
            branch: b,
            problem,
          };
        }),
      );
    }
    const c = companyOf(companies, d.companyId);
    if (!c) return [];
    if (view === "type" && d.typeId) {
      return eligibleBranches(c, d.typeId).map((b) => ({
        key: b.id,
        step,
        patch: { branchId: b.id, branchSet: true },
        enabled: true,
        eligible: true,
        company: c,
        branch: b,
        problem: null,
      }));
    }
    const out: Choice[] = [];
    if (c.allBranches) {
      out.push({
        key: "all",
        step,
        patch: { branchId: null, branchSet: true, typeId: null, typeSet: true },
        enabled: true,
        eligible: true,
        company: c,
        branch: null,
      });
    }
    for (const b of c.branches) {
      const problem = branchProblem(c, b);
      out.push({
        key: b.id,
        step,
        patch: { branchId: b.id, branchSet: true },
        enabled: problem !== "review",
        eligible: problem === null,
        company: c,
        branch: b,
        problem,
      });
    }
    return out;
  }
  // type
  if (view === "type") {
    return allTypes({ companies } as never).map((t) => {
      const ok = companies.some(
        (c) =>
          c.types.some((x) => x.typeId === t.typeId) &&
          eligibleBranches(c, t.typeId).length > 0,
      );
      return {
        key: t.typeId,
        step,
        patch: { typeId: t.typeId, typeSet: true },
        enabled: ok,
        eligible: ok,
        type: t,
      };
    });
  }
  const c = companyOf(companies, d.companyId);
  const b = c?.branches.find((x) => x.id === d.branchId);
  if (!c || !b || branchProblem(c, b)) return [];
  return branchTypes(c, b).map((t) => ({
    key: t.typeId,
    step,
    patch: { typeId: t.typeId, typeSet: true },
    enabled: true,
    eligible: true,
    company: c,
    branch: b,
    type: t,
  }));
}

const decided = (step: Step, d: Draft) =>
  step === "company"
    ? d.companyId !== null
    : step === "branch"
      ? d.branchSet
      : d.typeSet;

/**
 * Works out where a draft stands: the next step to ask (with its choices), done, or blocked.
 * Single eligible choices are filled in, except at the step named by hold (the step the user went
 * back to). The returned draft is the one to render, choose from, go back from and complete.
 */
export function resolveDraft(
  view: OperationalView,
  d0: Draft,
  companies: Company[],
  hold: Step | null = null,
): Resolution {
  const d = { ...d0 };
  for (const step of STEPS[view]) {
    if (decided(step, d)) continue;
    if (step === "type" && view !== "type") {
      const c = companyOf(companies, d.companyId);
      if (d.branchSet && d.branchId === null) {
        d.typeId = null; // company level: no line of business
        d.typeSet = true;
        continue;
      }
      const b = c?.branches.find((x) => x.id === d.branchId);
      if (c && b) {
        const problem = branchProblem(c, b);
        if (problem)
          return {
            draft: d,
            state: { kind: "blocked", step, reason: problem },
          };
      }
    }
    const list = choices(view, step, d, companies);
    const enabled = list.filter((x) => x.enabled);
    if (!enabled.length) {
      const reason: BlockReason =
        step === "type" ? "no-type" : list.length ? "review" : "no-branch";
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
  const out = { ...d };
  for (const s of steps.slice(steps.indexOf(to))) {
    if (s === "company") out.companyId = null;
    if (s === "branch") {
      out.branchId = null;
      out.branchSet = false;
      if (view === "branch") out.companyId = null; // in 07 the branch row also chose the company
    }
    if (s === "type") {
      out.typeId = null;
      out.typeSet = false;
    }
  }
  return out;
}

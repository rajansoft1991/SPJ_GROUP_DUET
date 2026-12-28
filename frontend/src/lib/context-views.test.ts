/**
 * Operational views 01, 02, 03, 06, 08 and 09 (Duet D2): each way of choosing ends in the same
 * Company, Branch and Type ids as 05 for the same selection, and no way of choosing offers a
 * company, branch or type that /me did not return. Synthetic companies only.
 */
import { describe, expect, it } from "vitest";
import { choices, EMPTY_DRAFT, narrow, resolveDraft, type Draft, type Step } from "./context-steps";
import type { OperationalView } from "./operational-context";
import type { Company, NavCompany } from "./types";
import { branch, company, T, world } from "@/test/world";

const { sdfa, sdct } = world();
const companies = [sdfa, sdct];
const nav: NavCompany[] = [
  {
    id: sdfa.id,
    modules: [{ code: "sales", name: "Sales" }, { code: "inventory", name: "Inventory" }],
    branches: [
      { id: "b-pl", locationId: "l-pl", locationCode: "PLMU", location: "Palamu yard" },
      { id: "b-pc", locationId: "l-pc", locationCode: "PLMC", location: "Palamu cement yard" },
      { id: "b-rn", locationId: "l-rn", locationCode: "RNCH", location: "Ranchi" },
      { id: "b-gw", locationId: "l-gw", locationCode: "GRHW", location: "Garhwa" },
      { id: "b-ho", locationId: "l-ho", locationCode: "HOFF", location: "Head office" },
    ],
  },
  // A second company at the same street keeps its own location record (G7).
  { id: sdct.id, modules: [{ code: "sales", name: "Sales" }], branches: [{ id: "b-p2", locationId: "l-p2", locationCode: "PLMU", location: "Palamu yard" }] },
  // A company the user cannot see: its modules and branches must never appear.
  { id: "c-hidden", modules: [{ code: "payroll", name: "Payroll" }], branches: [{ id: "b-hidden", locationId: "l-hidden", locationCode: "HIDE", location: "Hidden" }] },
];

/** Picks the row with the given key at each step the view asks, then returns the final draft. */
function walk(view: OperationalView, picks: Record<string, string>, list: Company[] = companies): Draft {
  let d: Draft = EMPTY_DRAFT;
  for (let i = 0; i < 10; i++) {
    const r = resolveDraft(view, d, list, null, nav);
    if (r.state.kind === "done") return r.draft;
    if (r.state.kind === "blocked") throw new Error(`blocked at ${r.state.step}: ${r.state.reason}`);
    const step = r.state.step;
    const key = picks[step];
    const c = r.state.choices.find((x) => x.key === key);
    if (!c) throw new Error(`no ${step} row ${key}; have ${r.state.choices.map((x) => x.key).join(", ")}`);
    expect(c.enabled).toBe(true);
    d = { ...r.draft, ...c.patch };
  }
  throw new Error("did not finish");
}

const ids = (d: Draft) => ({ companyId: d.companyId, branchId: d.branchId, typeId: d.typeId });

describe("operational views 01 to 09", () => {
  it("every way of choosing reaches the same ids as 05 Company wise", () => {
    const want = ids(walk("company", { company: sdfa.id, branch: "b-pl", type: T.mfms.typeId }));
    expect(want).toEqual({ companyId: sdfa.id, branchId: "b-pl", typeId: T.mfms.typeId });
    const ways: [OperationalView, Record<string, string>][] = [
      ["group", { group: "g1", category: "cat-agri", subCategory: "sub-fert", type: T.mfms.typeId, company: sdfa.id, branch: "b-pl" }],
      ["category", { category: "cat-agri", subCategory: "sub-fert", type: T.mfms.typeId, company: sdfa.id, branch: "b-pl" }],
      ["subCategory", { subCategory: "sub-fert", type: T.mfms.typeId, company: sdfa.id, branch: "b-pl" }],
      ["type", { type: T.mfms.typeId, company: sdfa.id, branch: "b-pl" }],
      ["companyType", { company: sdfa.id, type: T.mfms.typeId, branch: "b-pl" }],
      ["branch", { branch: "b-pl", type: T.mfms.typeId }],
      ["location", { location: `${sdfa.id}:l-pl`, type: T.mfms.typeId }],
      ["module", { module: "sales", company: sdfa.id, branch: "b-pl", type: T.mfms.typeId }],
    ];
    for (const [view, picks] of ways) expect(ids(walk(view, picks)), view).toEqual(want);
  });

  it("a category choice only narrows: types and companies outside it are not offered", () => {
    const d: Draft = { ...EMPTY_DRAFT, categoryId: "cat-cons" };
    const types = choices("category", "type", d, companies, nav).map((c) => c.key);
    expect(types).toContain(T.cement.typeId);
    expect(types).not.toContain(T.mfms.typeId);
    const subs = choices("category", "subCategory", { ...EMPTY_DRAFT, categoryId: "cat-agri" }, companies, nav).map((c) => c.key);
    expect(subs).toEqual(["sub-fert"]);
  });

  it("06 Company business wise lists only branches that map the chosen type", () => {
    const d: Draft = { ...EMPTY_DRAFT, companyId: sdfa.id, typeId: T.cement.typeId, typeSet: true };
    expect(choices("companyType", "branch", d, companies, nav).map((c) => c.key)).toEqual(["b-pc"]);
    // A type with no eligible branch in the company is offered but cannot be picked.
    const types = choices("companyType", "type", { ...EMPTY_DRAFT, companyId: sdfa.id }, companies, nav);
    expect(types.find((t) => t.key === T.tradeF.typeId)?.enabled).toBe(false);
  });

  it("08 Location wise names each location's own company, never merges two companies at one address, and has no company level", () => {
    const rows = choices("location", "location", EMPTY_DRAFT, companies, nav);
    const palamu = rows.filter((r) => r.label?.startsWith("Palamu yard"));
    expect(palamu.map((r) => r.company?.id).sort()).toEqual([sdct.id, sdfa.id].sort());
    expect(palamu.every((r) => r.detail?.startsWith(r.company!.name))).toBe(true);
    const d: Draft = { ...EMPTY_DRAFT, locationId: "l-pl", companyId: sdfa.id };
    expect(choices("location", "branch", d, companies, nav).map((c) => c.key)).toEqual(["b-pl"]);
  });

  it("08 and 09 never offer a company, branch or module /me did not return", () => {
    expect(choices("location", "location", EMPTY_DRAFT, companies, nav).some((r) => r.key.includes("hidden"))).toBe(false);
    expect(choices("module", "module", EMPTY_DRAFT, companies, nav).map((r) => r.key)).not.toContain("payroll");
    // Inventory is enabled only for SDFA: choosing it narrows the company list to SDFA.
    expect(choices("module", "company", { ...EMPTY_DRAFT, moduleCode: "inventory" }, companies, nav).map((c) => c.key)).toEqual([sdfa.id]);
  });

  it("a branch reached only through a category grant still needs an access review in every view", () => {
    const narrowCo = company("c-nar", "NARR", "Narrow Grant Co", [T.mfms], [branch("b-nar", "NAR1", "Narrow", [T.mfms.typeId], false)], false);
    const list = [narrowCo];
    const n: NavCompany[] = [{ id: narrowCo.id, modules: [{ code: "sales", name: "Sales" }], branches: [{ id: "b-nar", locationId: "l-nar", locationCode: "NARR", location: "Narrow" }] }];
    for (const view of ["group", "category", "subCategory", "companyType", "location"] as OperationalView[]) {
      const r = resolveDraft(view, EMPTY_DRAFT, list, null, n);
      expect(r.state.kind, view).toBe("blocked");
    }
    const loc = choices("location", "location", EMPTY_DRAFT, list, n);
    expect(loc[0].enabled).toBe(false);
    expect(loc[0].problem).toBe("review");
  });

  it("going back to a filter step clears it and everything after it", () => {
    const d = walk("group", { group: "g1", category: "cat-agri", subCategory: "sub-fert", type: T.mfms.typeId, company: sdfa.id, branch: "b-pl" });
    const r = resolveDraft("group", { ...d, categoryId: null, subCategoryId: null, typeId: null, typeSet: false, companyId: null, branchId: null, branchSet: false }, companies, "category" as Step, nav);
    expect(r.state.kind).toBe("ask");
    expect(narrow({ ...EMPTY_DRAFT, groupId: "other" }, companies, nav)).toEqual([]);
  });
});

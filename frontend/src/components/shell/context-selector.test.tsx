/**
 * The operational context selector, driven the way a person uses it: open the control, pick a
 * tab, click rows. Views 05 Company wise (default), 04 Business type wise and 07 Branch wise.
 * Every case runs at a phone width (375 px, the full-width mobile control) and a desktop width.
 */
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { OperationalContext } from "@/lib/operational-context";
import type { Company } from "@/lib/types";
import { branch, company, Harness, me, T, world } from "@/test/world";
import { ContextSelector } from "./context-selector";

const companyLevel = (c: Company): OperationalContext => ({ view: "company", companyId: c.id, branchId: null, typeId: null });

function setup(companies: Company[], companyId: string, initial?: OperationalContext) {
  const m = me(companies);
  const c = companies.find((x) => x.id === companyId)!;
  const sets: OperationalContext[] = [];
  return { m, sets, initial: initial ?? companyLevel(c) };
}

const ctx = () => JSON.parse(screen.getByTestId("ctx").textContent!);
const panel = () => screen.getByTestId("context-panel");
const rowNamed = (name: RegExp) => within(panel()).getByRole("button", { name });
const queryRow = (name: RegExp) => within(panel()).queryByRole("button", { name });

describe.each([
  ["phone 375px", 375, true],
  ["desktop 1280px", 1280, false],
])("context selector at %s", (_label, width, mobile) => {
  async function open(companies: Company[], companyId: string, initial?: OperationalContext) {
    window.innerWidth = width;
    const s = setup(companies, companyId, initial);
    const user = userEvent.setup();
    render(
      <Harness m={s.m} companyId={companyId} initial={s.initial} onSet={(c) => s.sets.push(c)}>
        <ContextSelector full={mobile} />
      </Harness>,
    );
    await user.click(screen.getByRole("button", { name: /choose company, branch and line of business/i }));
    return { user, sets: s.sets };
  }
  const tab = (user: ReturnType<typeof userEvent.setup>, name: RegExp) => user.click(within(panel()).getByRole("tab", { name }));

  it("05: one company with two branches shows both branch choices (and company level)", async () => {
    const { sdfa } = world();
    const c = company(sdfa.id, sdfa.code, sdfa.name, sdfa.types, [sdfa.branches[0], sdfa.branches[1]]);
    const { sets } = await open([c], c.id);
    expect(rowNamed(/Palamu \(OVPL\)/)).toBeTruthy();
    expect(rowNamed(/Palamu Cement \(OVPC\)/)).toBeTruthy();
    expect(rowNamed(/company level/i)).toBeTruthy();
    expect(sets).toHaveLength(0); // opening changed nothing
  });

  it("05: a branch-limited user with two branches sees both and no company level", async () => {
    const { sdfa } = world({ wide: false });
    const c = company(sdfa.id, sdfa.code, sdfa.name, sdfa.types, [sdfa.branches[0], sdfa.branches[2]], false);
    await open([c], c.id, { view: "company", companyId: c.id, branchId: "b-pl", typeId: "t-mfms" });
    expect(rowNamed(/Palamu \(OVPL\)/)).toBeTruthy();
    expect(rowNamed(/Ranchi \(OVRN\)/)).toBeTruthy();
    expect(queryRow(/company level/i)).toBeNull();
  });

  it("04: one type, one company, two eligible branches shows both branches", async () => {
    const c = company("c-x", "SDFA", "Sri Durga Fertilizer Agency", [T.mfms], [
      branch("b-pl", "OVPL", "Palamu", [T.mfms.typeId]),
      branch("b-rn", "OVRN", "Ranchi", [T.mfms.typeId]),
    ]);
    const { user, sets } = await open([c], c.id);
    await tab(user, /business type wise/i);
    expect(rowNamed(/Palamu \(OVPL\)/)).toBeTruthy();
    expect(rowNamed(/Ranchi \(OVRN\)/)).toBeTruthy();
    expect(sets).toHaveLength(0);
  });

  it("07: one branch with two types needs a deliberate type choice", async () => {
    const c = company("c-x", "SDFA", "Sri Durga Fertilizer Agency", [T.fret, T.mfms], [branch("b-pl", "OVPL", "Palamu", [T.mfms.typeId, T.fret.typeId])]);
    const { user, sets } = await open([c], c.id);
    await tab(user, /branch wise/i);
    expect(rowNamed(/Fertilizer Wholesale MFMS/)).toBeTruthy();
    expect(rowNamed(/Fertilizer Retail/)).toBeTruthy();
    expect(sets).toHaveLength(0);
    await user.click(rowNamed(/Fertilizer Retail/));
    expect(ctx()).toEqual({ companyId: "c-x", branchId: "b-pl", typeId: "t-fret" });
  });

  it("07: one valid combination gives a usable resolved state, applied only on request", async () => {
    const c = company("c-x", "SDFA", "Sri Durga Fertilizer Agency", [T.mfms], [branch("b-rn", "OVRN", "Ranchi", [T.mfms.typeId])], false);
    const { user, sets } = await open([c], c.id, { view: "company", companyId: c.id, branchId: null, typeId: null });
    await tab(user, /branch wise/i);
    const result = within(panel()).getByTestId("context-result");
    expect(result.textContent).toMatch(/Ranchi/);
    expect(result.textContent).toMatch(/Fertilizer Wholesale MFMS/);
    expect(sets).toHaveLength(0);
    await user.click(within(result).getByRole("button", { name: /use this/i }));
    expect(ctx()).toEqual({ companyId: "c-x", branchId: "b-rn", typeId: "t-mfms" });
  });

  it("05: a company with no branch keeps company functions and explains setup", async () => {
    const { danb } = world();
    const { sets } = await open([danb], danb.id);
    const result = within(panel()).getByTestId("context-result");
    expect(result.textContent).toMatch(/no branch yet/i);
    expect(result.textContent).toMatch(/company level/i);
    expect(sets).toHaveLength(0);
    expect(ctx()).toEqual({ companyId: danb.id, branchId: null, typeId: null });
  });

  it("04, 05 and 07 reach identical ids for the same non-primary line of business", async () => {
    const w = world();
    const all = [w.sdfa, w.sdct, w.danb];
    const reached: unknown[] = [];

    let s = await open(all, w.sdfa.id);
    await s.user.click(rowNamed(/Sri Durga Fertilizer Agency/));
    await s.user.click(rowNamed(/Palamu \(OVPL\)/));
    await s.user.click(rowNamed(/Fertilizer Wholesale MFMS/));
    reached.push(ctx());
    cleanup();

    s = await open(all, w.sdfa.id);
    await tab(s.user, /business type wise/i);
    await s.user.click(rowNamed(/Fertilizer Wholesale MFMS/));
    await s.user.click(rowNamed(/Sri Durga Fertilizer Agency/));
    await s.user.click(rowNamed(/Palamu \(OVPL\)/));
    reached.push(ctx());
    cleanup();

    s = await open(all, w.sdfa.id);
    await tab(s.user, /branch wise/i);
    await s.user.click(rowNamed(/Palamu \(OVPL\) · Sri Durga Fertilizer Agency/));
    await s.user.click(rowNamed(/Fertilizer Wholesale MFMS/));
    reached.push(ctx());

    const want = { companyId: w.sdfa.id, branchId: "b-pl", typeId: T.mfms.typeId };
    expect(reached).toEqual([want, want, want]);
    expect(T.mfms.primary).toBe(false);
  });

  it("disabled choices: a branch needing an access review and a company with no eligible branch", async () => {
    const w = world();
    // A branch-limited user whose cement branch is reached only through a type grant.
    const limited = world({ wide: false }).sdfa;
    const sdfa = { ...limited, branches: limited.branches.map((b) => (b.id === "b-pc" ? { ...b, scoped: false } : b)) };
    let s = await open([sdfa, w.sdct, w.danb], sdfa.id);
    await s.user.click(rowNamed(/Sri Durga Fertilizer Agency/));
    expect((rowNamed(/Palamu Cement \(OVPC\)/) as HTMLButtonElement).disabled).toBe(true);
    cleanup();

    s = await open([w.sdfa, w.sdct, w.danb], w.sdfa.id);
    await tab(s.user, /business type wise/i);
    await s.user.click(rowNamed(/Fertilizer Wholesale MFMS/));
    expect((rowNamed(/Durga Agro No Branch/) as HTMLButtonElement).disabled).toBe(true);
    expect((rowNamed(/Sri Durga Cement Traders/) as HTMLButtonElement).disabled).toBe(false);
  });

  it("backtracking from the type step returns to the company list", async () => {
    const w = world();
    const s = await open([w.sdfa, w.sdct, w.danb], w.sdfa.id);
    await s.user.click(rowNamed(/Sri Durga Fertilizer Agency/));
    await s.user.click(rowNamed(/Palamu \(OVPL\)/));
    expect(rowNamed(/Fertilizer Retail/)).toBeTruthy();
    await s.user.click(within(panel()).getByRole("button", { name: /^Sri Durga Fertilizer Agency$/ }));
    expect(rowNamed(/Sri Durga Cement Traders/)).toBeTruthy();
    expect(s.sets).toHaveLength(0);
  });

  it("equal names under different identities stay apart", async () => {
    const w = world();
    const sdfa = { ...w.sdfa, branches: [...w.sdfa.branches, branch("b-tr", "OVTR", "Trading yard", [T.tradeF.typeId, T.tradeC.typeId])] };
    const s = await open([sdfa, w.sdct], sdfa.id);
    await s.user.click(rowNamed(/Sri Durga Fertilizer Agency/));
    await s.user.click(rowNamed(/Trading yard \(OVTR\)/));
    await s.user.click(rowNamed(/Trading.*Cement › Construction/));
    expect(ctx()).toEqual({ companyId: sdfa.id, branchId: "b-tr", typeId: T.tradeC.typeId });
    cleanup();

    // Two branches named Palamu in two companies: picking the other company's one goes there.
    const t = await open([w.sdfa, w.sdct], w.sdfa.id);
    await tab(t.user, /branch wise/i);
    await t.user.click(rowNamed(/Palamu \(OVP2\) · Sri Durga Cement Traders/));
    const saved = JSON.parse(sessionStorage.getItem("spj-opctx:u1:c-sdct")!);
    expect([saved.companyId, saved.branchId, saved.typeId]).toEqual(["c-sdct", "b-p2", T.mfms.typeId]);
    expect(ctx().companyId).toBe(w.sdfa.id); // this company's context is untouched
  });

  it("no eligible type: an unmapped branch shows why and what can be done, not an empty list", async () => {
    const w = world();
    const s = await open([w.sdfa, w.sdct], w.sdfa.id);
    await s.user.click(rowNamed(/Sri Durga Fertilizer Agency/));
    await s.user.click(rowNamed(/Garhwa \(OVGW\)/));
    const blocked = within(panel()).getByTestId("context-blocked");
    expect(blocked.textContent).toMatch(/no line of business is set up/i);
    expect(within(blocked).getByRole("button", { name: /company level/i })).toBeTruthy();
    expect(s.sets).toHaveLength(0);
  });
});

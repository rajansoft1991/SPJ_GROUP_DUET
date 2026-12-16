/**
 * PR 34 correction round 2, point 2: each new-entry hint matches what the form and the counter
 * actually do. The behaviour is measured here from the real code (useEntryContext and the POS
 * counter query), not from the menu constants, across: with and without a working branch and type,
 * one and several mapped types, rule off and enforced, a pending type, and POS with and without a
 * selected branch. Synthetic data only.
 */
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";
import { Harness, me, T, world } from "@/test/world";
import { installServer } from "@/test/server";
import { useEntryContext } from "@/lib/form-context";
import { usePOS } from "@/lib/pos";
import { ENTRY_HINT, ENTRY_LABEL } from "@/lib/menu";
import type { CompanyContextValue } from "./context";

const w = world();
const types = [T.mfms, T.fret, T.cement].map((t) => ({ id: t.typeId, name: t.type, subCategory: t.subCategory, category: t.category, primary: t.primary }));
/** b-pl runs two types (MFMS, Retail); b-pc runs one (Cement). The company's primary is Retail. */
const options = (enforced: boolean) => ({
  enforced,
  businessTypes: types,
  branches: [
    { id: "b-pl", name: "Palamu", code: "OVPL", canCreate: true, canEdit: true, types: [T.mfms.typeId, T.fret.typeId] },
    { id: "b-pc", name: "Palamu Cement", code: "OVPC", canCreate: true, canEdit: true, types: [T.cement.typeId] },
  ],
});

function start(enforced: boolean, branchId: string | null, typeId: string | null, extra: Partial<CompanyContextValue> = {}) {
  const wrapper = ({ children }: { children: React.ReactNode }) => (
    <Harness m={me([w.sdfa])} companyId="c-sdfa" initial={{ view: branchId ? "branch" : "company", companyId: "c-sdfa", branchId, typeId }} extra={extra}>
      {children}
    </Harness>
  );
  return renderHook(() => useEntryContext(options(enforced)), { wrapper }).result.current;
}

describe("branch and business type entries (invoice, bill, quotation, orders)", () => {
  it("a working type valid at the branch is kept, rule off or enforced", () => {
    for (const enforced of [false, true]) {
      const r = start(enforced, "b-pl", T.mfms.typeId);
      expect([r.branchId, r.typeId], String(enforced)).toEqual(["b-pl", T.mfms.typeId]);
    }
  });

  it("a branch's sole mapped type is derived, rule off or enforced", () => {
    for (const enforced of [false, true]) expect(start(enforced, "b-pc", null).typeId, String(enforced)).toBe(T.cement.typeId);
  });

  it("two mapped types, none remembered: off preselects the company primary, enforced leaves it empty", () => {
    expect(start(false, "b-pl", null).typeId).toBe(T.fret.typeId); // the primary, not a choice the user made
    const enforced = start(true, "b-pl", null);
    expect(enforced.typeId).toBe("");
    expect(enforced.blocked).toBe(true);
  });

  it("no working branch: nothing is preselected when several branches allow the entry", () => {
    for (const enforced of [false, true]) {
      const r = start(enforced, null, null);
      expect([r.branchId, r.typeId], String(enforced)).toEqual(["", ""]);
      expect(r.blocked).toBe(true);
    }
  });

  it("a pending (invalidated) type is never filled in, even where one type could be derived", () => {
    for (const enforced of [false, true]) {
      const r = start(enforced, "b-pc", null, { pending: "type" });
      expect(r.typeId, String(enforced)).toBe("");
      expect(r.blocked).toBe(true);
    }
  });

  it("so the hint promises neither a choice nor a preselection, and tells the user to check both", () => {
    const hint = ENTRY_HINT["branch-type"];
    expect(hint).toBe("Check the branch and business type on the form. A type may be preselected.");
    expect(hint).not.toMatch(/otherwise you choose|working branch/);
  });
});

describe("branch-only entries", () => {
  it("do not promise a working branch", () => {
    expect(ENTRY_HINT.branch).not.toMatch(/Starts at the working branch/);
    expect(ENTRY_HINT.branch).toMatch(/Check the branch on the form/);
  });
});

describe("POS sale: the cashier's open session supplies the store; a selected branch filters sessions", () => {
  function counter(branchId: string | null) {
    const server = installServer();
    server.on("GET", /\/pos\/sales\/counter$/, { sessions: [], openBranches: [], today: "2026-12-16" });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: React.ReactNode }) => (
      <QueryClientProvider client={client}>
        <Harness m={me([w.sdfa])} companyId="c-sdfa" initial={{ view: branchId ? "branch" : "company", companyId: "c-sdfa", branchId, typeId: null }}>
          {children}
        </Harness>
      </QueryClientProvider>
    );
    renderHook(() => usePOS("sales/counter"), { wrapper });
    return server;
  }

  it("with a selected branch, the counter query names it, so the server offers only sessions there", async () => {
    const server = counter("b-pl");
    await waitFor(() => expect(server.calls).toHaveLength(1));
    expect(server.calls[0]).toMatchObject({ path: "/c/c-sdfa/pos/sales/counter", branch: "b-pl" });
  });

  it("at company level, no branch is sent and every open session of the cashier is offered", async () => {
    const server = counter(null);
    await waitFor(() => expect(server.calls).toHaveLength(1));
    expect(server.calls[0].branch).toBeNull();
  });

  it("so the hint says the branch filters sessions and never that it is irrelevant", () => {
    expect(ENTRY_LABEL["cash-session"]).toBe("Your cash session's store");
    expect(ENTRY_HINT["cash-session"]).toBe("Uses your open cash session's store. A selected branch filters available sessions. No business type is recorded.");
    expect(ENTRY_HINT["cash-session"]).not.toMatch(/not the working branch|whatever the working branch/);
  });
});

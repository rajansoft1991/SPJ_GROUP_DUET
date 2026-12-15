/**
 * Correction 2: the working context never moves to another branch by itself.
 * Synthetic data only (src/test/world.tsx).
 */
import { act, renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Harness, me, perms, T, world } from "@/test/world";
import { revalidate } from "./operational-context";
import { startBranch, useEntryContext } from "./form-context";
import { can } from "./permissions";

describe("revalidate (stored context)", () => {
  const limited = world({ wide: false }).sdfa;

  it("a branch-limited user with several branches and nothing stored must choose", () => {
    const r = revalidate(limited, null);
    expect(r.ctx.branchId).toBeNull();
    expect(r.pending).toBe("branch");
  });

  it("a stored branch that is no longer allowed is cleared, never replaced", () => {
    const one = { ...limited, branches: limited.branches.filter((b) => b.id === "b-pc") };
    const r = revalidate(one, { companyId: one.id, branchId: "b-pl", typeId: T.fret.typeId });
    expect(r.ctx.branchId).toBeNull(); // not b-pc, though it is the only branch left
    expect(r.ctx.typeId).toBeNull();
    expect(r.pending).toBe("branch");
    expect(r.notice).toMatch(/no longer available/);
  });

  it("only with nothing stored does the single allowed branch become the working branch", () => {
    const one = { ...limited, branches: limited.branches.filter((b) => b.id === "b-pc") };
    expect(revalidate(one, null).ctx.branchId).toBe("b-pc");
  });

  it("a branch reached only through a type grant (not scoped) is not usable", () => {
    const c = { ...limited, branches: limited.branches.map((b) => ({ ...b, scoped: b.id === "b-pl" ? false : b.scoped })) };
    const r = revalidate(c, { companyId: c.id, branchId: "b-pl", typeId: null });
    expect(r.ctx.branchId).toBeNull();
    expect(r.notice).toMatch(/no longer available/);
  });

  it("a stored type no longer mapped at the branch is cleared and must be chosen again", () => {
    const r = revalidate(world().sdfa, { companyId: "c-sdfa", branchId: "b-pl", typeId: T.cement.typeId });
    expect(r.ctx).toMatchObject({ branchId: "b-pl", typeId: null });
    expect(r.pending).toBe("type");
  });

  it("a wide user keeps company level (null) and that is not read as a branch", () => {
    const r = revalidate(world().sdfa, null);
    expect(r.ctx.branchId).toBeNull();
    expect(r.pending).toBeNull();
  });
});

describe("entry form start", () => {
  it("startBranch never swaps the working branch for another allowed one", () => {
    expect(startBranch([{ id: "b-pc" }], "b-pl", null)).toEqual({ branchId: "", refused: true });
    expect(startBranch([{ id: "b-pl" }, { id: "b-pc" }], "b-pl", null)).toEqual({ branchId: "b-pl", refused: false });
    expect(startBranch([{ id: "b-pc" }], null, "branch")).toEqual({ branchId: "", refused: false });
    expect(startBranch([{ id: "b-pc" }], null, null)).toEqual({ branchId: "b-pc", refused: false });
  });

  const w = world();
  const options = {
    enforced: true,
    businessTypes: [T.mfms, T.fret, T.cement].map((t) => ({ id: t.typeId, name: t.type, subCategory: t.subCategory, category: t.category, primary: t.primary })),
    branches: [
      { id: "b-pl", name: "Palamu", code: "OVPL", canCreate: false, canEdit: false, types: [T.mfms.typeId, T.fret.typeId] },
      { id: "b-pc", name: "Palamu Cement", code: "OVPC", canCreate: true, canEdit: true, types: [T.cement.typeId] },
    ],
  };
  const wrap = (branchId: string | null, typeId: string | null) =>
    function W({ children }: { children: React.ReactNode }) {
      return (
        <Harness m={me([w.sdfa])} companyId="c-sdfa" initial={{ view: "company", companyId: "c-sdfa", branchId, typeId }}>
          {children}
        </Harness>
      );
    };

  it("Palamu Fertilizer selected, only Palamu Cement writable: the form refuses visibly", () => {
    const { result } = renderHook(() => useEntryContext(options), { wrapper: wrap("b-pl", T.fret.typeId) });
    expect(result.current.branchId).toBe("");
    expect(result.current.typeId).toBe("");
    expect(result.current.refused).toMatch(/Palamu \(OVPL\)/);
    expect(result.current.branches.map((b) => b.id)).toEqual(["b-pc"]); // offered, not chosen
  });

  it("a draft made from another document keeps its branch and type", () => {
    const doc = { branch: { id: "b-pc" }, businessType: { id: T.cement.typeId }, linked: true };
    const { result } = renderHook(() => useEntryContext(options, doc), { wrapper: wrap("b-pc", T.cement.typeId) });
    expect(result.current.branchLocked).toBe(true);
    act(() => result.current.setBranchId("b-pl"));
    expect(result.current.branchId).toBe("b-pc");
    expect(result.current.typeId).toBe(T.cement.typeId);
  });

  it("an existing draft keeps its own branch even when the working branch differs", () => {
    const doc = { branch: { id: "b-pc" }, businessType: { id: T.cement.typeId }, linked: false };
    const { result } = renderHook(() => useEntryContext(options, doc), { wrapper: wrap("b-pl", T.fret.typeId) });
    expect(result.current.branchId).toBe("b-pc");
    expect(result.current.refused).toBeNull();
  });
});

describe("action availability under enforcement", () => {
  const c = world().sdfa;
  // Legacy right from a type grant only (not scoped), plus an explicit branch grant for payments.
  const p = perms(c, {
    permissions: { "sales.invoice": ["VIEW", "CREATE", "APPROVE"], "accounts.payment": ["CREATE"] },
    branchPermissions: { "b-rn": { "sales.invoice": ["CREATE"] } },
    scopedPermissions: { "sales.invoice": ["VIEW"] },
    scopedBranchPermissions: { "b-rn": { "sales.invoice": ["CREATE"] } },
  });

  it("enforced: a type-only right offers no create or approve button", () => {
    expect(can(p, "sales.invoice", "CREATE", "b-pl")).toBe(false);
    expect(can(p, "sales.invoice", "APPROVE", "b-pl")).toBe(false);
    expect(can(p, "sales.invoice", "CREATE", "b-rn")).toBe(true); // explicit branch grant
    expect(can(p, "sales.invoice", "VIEW")).toBe(true); // viewing is never narrowed
    expect(can(p, "accounts.payment", "CREATE")).toBe(true); // not a covered entry
  });

  it("compatibility mode: the same rights work as before", () => {
    const off = { ...p, operationalScope: "off" as const };
    expect(can(off, "sales.invoice", "CREATE", "b-pl")).toBe(true);
    expect(can(off, "sales.invoice", "APPROVE")).toBe(true);
  });

  it("enforced: notes and goods receipts follow the same rule as the server", () => {
    const q = perms(world().sdfa, {
      permissions: { "sales.credit_note": ["APPROVE"], "purchase.goods_receipt": ["APPROVE"] },
      scopedPermissions: {},
    });
    expect(can(q, "sales.credit_note", "APPROVE")).toBe(false);
    expect(can(q, "purchase.goods_receipt", "APPROVE")).toBe(false);
    expect(can({ ...q, operationalScope: "off" }, "sales.credit_note", "APPROVE")).toBe(true);
  });
});

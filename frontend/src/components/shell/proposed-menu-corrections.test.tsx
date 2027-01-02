/**
 * Restricted layouts, mapped business trees and keyboard collapse. Synthetic rights only.
 */
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Action, PermissionsResponse } from "@/lib/types";
import { TooltipProvider } from "@/components/ui/overlay";
import { businessGroupVisible, permittedTypeIds, visibleBusinessMenus, BUSINESS_MASTER_MENUS } from "@/lib/proposed-master-menu";
import { company, perms, world } from "@/test/world";
import { CompanyContext, type CompanyContextValue } from "./context";
import { AdministrationSettingMenu, AuditMenus, CommonMastersMenu, CommonMastersMenuBar, MasterDashboardBusinessMenus, OpeningVerificationMenu, OpeningVerificationMenuBar } from "./proposed-master-menu";

const path = vi.hoisted(() => ({ current: "/c/c-sdfa/admin" }));
vi.mock("next/navigation", () => ({ usePathname: () => path.current }));
vi.mock("@/lib/preferences", () => ({
  usePreferences: () => ({ prefs: { sidebarCollapsed: true, layout: "vertical" }, update: vi.fn() }),
}));

function show(ui: React.ReactNode, extra: Partial<PermissionsResponse>, companyExtra?: Partial<ReturnType<typeof world>["sdfa"]>) {
  const w = world();
  const c = { ...w.sdfa, ...companyExtra };
  const p = perms(c, { modules: ["admin", "finance", "inventory"], ...extra });
  const value = {
    companyId: c.id, company: c, perms: p, me: { user: { fullName: "Test" }, companies: [c] }, menu: [],
    branchId: null, typeId: null, operational: { companyId: c.id, view: "company", branchId: null, typeId: null },
    setBranchId: () => {}, setOperational: () => {}, contextNotice: null, dismissContextNotice: () => {},
    href: (next: string) => `/c/${c.id}/${next}`, pending: null, operationalScope: "enforce",
  } as unknown as CompanyContextValue;
  return render(
    <TooltipProvider>
      <CompanyContext.Provider value={value}>{ui}</CompanyContext.Provider>
    </TooltipProvider>,
  );
}

describe("restricted menu triggers", () => {
  it("hides empty Opening and Verification triggers for a financial-year user", () => {
    path.current = "/c/c-sdfa/finance/years";
    const rights = { "finance.period": ["VIEW"] as Action[] };
    const collapsed = show(<OpeningVerificationMenu collapsed />, { permissions: rights, scopedPermissions: rights });
    expect(screen.queryByRole("button", { name: "Opening & Verification" })).toBeNull();
    collapsed.unmount();
    show(<OpeningVerificationMenuBar />, { permissions: rights, scopedPermissions: rights });
    expect(screen.queryByRole("button", { name: "Opening & Verification" })).toBeNull();
  });

  it("hides an empty Common Masters popup for a Godowns-only user", () => {
    path.current = "/c/c-sdfa/masters";
    const rights = { "inventory.godown": ["VIEW"] as Action[] };
    const collapsed = show(<CommonMastersMenu collapsed />, { modules: ["admin", "inventory"], permissions: rights, scopedPermissions: rights });
    expect(screen.queryByRole("button", { name: "Common Masters" })).toBeNull();
    collapsed.unmount();
    show(<CommonMastersMenuBar />, { modules: ["admin", "inventory"], permissions: rights, scopedPermissions: rights });
    expect(screen.queryByRole("button", { name: "Common Masters" })).toBeNull();
  });
});

describe("ready business mapping contract", () => {
  it("fails closed when a module-backed mapping has no type modules", () => {
    const types = [{ categoryId: "c", category: "Neutral", subCategoryId: "s", subCategory: "Neutral", typeId: "t-ht", type: "Neutral", primary: true }];
    const c = company("c-biz", "BIZ", "Synthetic", types, [], true);
    const p = perms(c, {
      modules: ["admin", "inventory"],
      permissions: { "master.uom": ["VIEW"] },
      businessMenus: { status: "ready", mappings: [{ typeId: "t-ht", group: "ht", module: "inventory" }] },
    });
    expect(businessGroupVisible("ht", c, p, false)).toBe(false);
  });

  it("does not show both petroleum setups when the mapping names neither", () => {
    const types = [{ categoryId: "c", category: "Neutral", subCategoryId: "s", subCategory: "Neutral", typeId: "t-pet", type: "Neutral", primary: true }];
    const c = company("c-biz", "BIZ", "Synthetic", types, [], true);
    const p = perms(c, {
      modules: ["admin", "inventory"],
      permissions: { "inventory.godown": ["VIEW"] },
      businessMenus: { status: "ready", mappings: [{ typeId: "t-pet", group: "petroleum" }], typeModules: { "t-pet": ["inventory"] } },
    });
    const menu = visibleBusinessMenus(BUSINESS_MASTER_MENUS, c, p, false).find((node) => node.key === "petroleum");
    expect(menu?.children?.map((node) => node.title) ?? []).not.toContain("Fixed Pump Setup");
    expect(menu?.children?.map((node) => node.title) ?? []).not.toContain("Moving Pump Setup");
  });

  it("keeps a branch-wide grant when another branch has only a type grant", () => {
    const types = [
      { categoryId: "c", category: "Neutral", subCategoryId: "s", subCategory: "Neutral", typeId: "t-ht", type: "Neutral H", primary: true },
      { categoryId: "c", category: "Neutral", subCategoryId: "s", subCategory: "Neutral", typeId: "t-cnf", type: "Neutral C", primary: false },
    ];
    const c = company("c-mix", "MIX", "Mixed", types, [
      { id: "b1", code: "B1", name: "One", kind: "branch", types: ["t-ht"], scoped: false },
      { id: "b2", code: "B2", name: "Two", kind: "branch", types: ["t-cnf"], scoped: true },
    ], false);
    const p = perms(c, {
      modules: ["admin", "inventory"],
      permissions: {},
      branchPermissions: { b2: { "inventory.godown": ["VIEW"] } },
      branchTypePermissions: { b1: { "t-ht": { "inventory.godown": ["VIEW"] } } },
      businessMenus: { status: "ready", mappings: [{ typeId: "t-ht", group: "ht" }, { typeId: "t-cnf", group: "warehousing" }] },
    });
    expect([...permittedTypeIds(c, p)].sort()).toEqual(["t-cnf", "t-ht"]);
  });

  it("shows nested H&T leaves for an eligible mapped customer", async () => {
    path.current = "/c/c-sdfa/masters";
    const user = userEvent.setup();
    const types = [{ categoryId: "c", category: "Neutral", subCategoryId: "s", subCategory: "Neutral", typeId: "t-ht", type: "Water Pump", primary: true }];
    show(
      <nav aria-label="Business masters"><MasterDashboardBusinessMenus /></nav>,
      { permissions: { "inventory.godown": ["VIEW"] }, businessMenus: { status: "ready", mappings: [{ typeId: "t-ht", group: "ht" }] } },
      { types },
    );
    await user.click(screen.getByRole("button", { name: "H&T Masters" }));
    await user.click(screen.getByRole("button", { name: "H&T Setup" }));
    expect(screen.getByText("Rack Point Mapping")).toBeTruthy();
  });
});

describe("active ancestor collapse", () => {
  it("lets the user close Geographical Masters on the State route and returns focus to the parent", async () => {
    path.current = "/c/c-sdfa/masters/ref/states";
    const user = userEvent.setup();
    const rights = { "master.geography": ["VIEW"] as Action[] };
    show(
      <nav aria-label="Administration Setting">
        <AdministrationSettingMenu />
      </nav>,
      { permissions: rights, scopedPermissions: rights },
    );
    const admin = screen.getByRole("navigation", { name: "Administration Setting" });
    const geo = within(admin).getByRole("button", { name: "Geographical Masters" });
    expect(geo.getAttribute("aria-expanded")).toBe("true");
    expect(within(admin).getByRole("link", { name: "State" }).getAttribute("aria-current")).toBe("page");
    await user.click(geo);
    expect(geo.getAttribute("aria-expanded")).toBe("false");
    await user.click(geo);
    const state = within(admin).getByRole("link", { name: "State" });
    state.focus();
    await user.keyboard("{ArrowLeft}");
    expect(document.activeElement).toBe(geo);
    await user.keyboard("{ArrowLeft}");
    expect(geo.getAttribute("aria-expanded")).toBe("false");
    await user.keyboard("{ArrowRight}");
    expect(geo.getAttribute("aria-expanded")).toBe("true");
    const stateAgain = within(admin).getByRole("link", { name: "State" });
    stateAgain.focus();
    await user.keyboard("{ArrowRight}");
    expect(document.activeElement).toBe(stateAgain);
  });

  it("keeps Godowns usable when the permissions payload says the mapping is unavailable", async () => {
    path.current = "/c/c-sdfa/masters";
    const user = userEvent.setup();
    const rights = { "inventory.godown": ["VIEW"] as Action[] };
    show(
      <nav aria-label="Business masters"><MasterDashboardBusinessMenus /></nav>,
      { modules: ["admin", "inventory"], permissions: rights, scopedPermissions: rights, businessMenus: { status: "unavailable", mappings: [], reason: "No stored mapping links a type of business to Petroleum, Distribution, H&T or Warehousing Masters. Type names are not used.", typeModules: {} } },
    );
    expect(screen.queryByRole("button", { name: "H&T Masters" })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Shared Master" }));
    await user.click(screen.getByRole("button", { name: "Storage Locations" }));
    expect(screen.getByRole("link", { name: "Godowns" }).getAttribute("href")).toBe("/c/c-sdfa/inventory/godowns");
  });

  it("hides Master Audit and Pending Approval for a financial-year user and keeps Recycle Bin gated", () => {
    path.current = "/c/c-sdfa/admin";
    const rights = { "finance.period": ["VIEW"] as Action[] };
    show(<AuditMenus />, { permissions: rights, scopedPermissions: rights });
    expect(screen.queryByRole("button", { name: "Master Audit" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Pending Approval" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Recycle Bin" })).toBeNull();
  });
});

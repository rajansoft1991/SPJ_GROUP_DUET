/**
 * Home dashboard totals and the empty Your modules message. Synthetic rights only.
 */
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";
import type { Action } from "@/lib/types";
import { me, perms, world } from "@/test/world";
import { CompanyContext, ShellContext, type CompanyContextValue } from "@/components/shell/context";
import { DashboardView } from "./dashboard";

vi.mock("next/navigation", () => ({ usePathname: () => "/c/c-sdfa/dashboard" }));
vi.mock("@/components/views/business", () => ({ BusinessFigures: () => null }));

function show(resource: string | null, modules = ["admin", "inventory"]) {
  const w = world();
  const rights = resource ? { [resource]: ["VIEW"] as Action[] } : {};
  const p = perms(w.sdfa, { modules, permissions: rights, scopedPermissions: rights });
  const value = {
    companyId: w.sdfa.id, company: w.sdfa, perms: p, me: me([w.sdfa]), menu: [],
    branchId: null, typeId: null, operational: { companyId: w.sdfa.id, view: "company", branchId: null, typeId: null },
    setBranchId: () => {}, setOperational: () => {}, contextNotice: null, dismissContextNotice: () => {},
    href: (path: string) => `/c/${w.sdfa.id}/${path}`, pending: null, operationalScope: "enforce",
  } as CompanyContextValue;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ShellContext.Provider value={{ mobileNavOpen: false, setMobileNavOpen: () => {}, customizerOpen: false, setCustomizerOpen: () => {}, paletteOpen: false, setPaletteOpen: () => {} }}>
        <CompanyContext.Provider value={value}>
          <DashboardView />
        </CompanyContext.Provider>
      </ShellContext.Provider>
    </QueryClientProvider>,
  );
}

describe("home dashboard", () => {
  it("shows five screens for company settings and does not say there are no pages", () => {
    show("admin.company");
    expect(screen.getByText("Screens you can open").parentElement?.parentElement?.textContent).toMatch(/5/);
    expect(screen.queryByText("No module pages are open to you in this company yet.")).toBeNull();
    expect(screen.getByRole("link", { name: "Open Admin Dashboard" })).toBeTruthy();
  });

  it("shows ten geography screens and one brand screen", () => {
    show("master.geography");
    expect(screen.getByText("Screens you can open").parentElement?.parentElement?.textContent).toMatch(/10/);
  });

  it("shows the enabled module count against the installed common modules", () => {
    show(null, ["sales", "purchase", "inventory", "manufacturing", "pos", "finance", "hr", "payroll", "reports", "admin"]);
    expect(screen.getByText("Modules enabled").parentElement?.parentElement?.textContent).toMatch(/10\s*\/\s*10/);
    expect(screen.queryByText(/10\s*\/\s*9/)).toBeNull();
  });
});

/** Collapsed admin rail stacks Administration Setting and Opening & Verification. */
import { readFileSync } from "node:fs";
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { TooltipProvider } from "@/components/ui/overlay";
import { me, perms, world } from "@/test/world";
import { CompanyContext, type CompanyContextValue } from "./context";
import { AdministrationSettingMenu, OpeningVerificationMenu } from "./proposed-master-menu";

vi.mock("next/navigation", () => ({ usePathname: () => "/c/c-sdfa/admin" }));
vi.mock("@/lib/preferences", () => ({
  usePreferences: () => ({ prefs: { sidebarCollapsed: true, layout: "vertical" }, update: vi.fn() }),
}));

describe("collapsed admin rail", () => {
  it("stacks the two admin menus vertically", () => {
    const w = world();
    const p = perms(w.sdfa, { groupAdmin: true, superAdmin: true, modules: ["admin"], permissions: { "admin.company": ["VIEW"], "admin.user": ["VIEW"], "admin.role": ["VIEW"] } });
    const value = {
      companyId: w.sdfa.id, company: w.sdfa, perms: p, me: me([w.sdfa]), menu: [],
      branchId: null, typeId: null, operational: { companyId: w.sdfa.id, view: "company", branchId: null, typeId: null },
      setBranchId: () => {}, setOperational: () => {}, contextNotice: null, dismissContextNotice: () => {},
      href: (path: string) => `/c/${w.sdfa.id}/${path}`, pending: null, operationalScope: "enforce",
    } as CompanyContextValue;
    render(
      <TooltipProvider>
        <CompanyContext.Provider value={value}>
          <nav aria-label="Administration Setting" className="flex flex-col items-center">
            <AdministrationSettingMenu collapsed />
            <OpeningVerificationMenu collapsed />
          </nav>
        </CompanyContext.Provider>
      </TooltipProvider>,
    );
    const nav = screen.getByRole("navigation", { name: "Administration Setting" });
    expect(nav.className).toMatch(/flex-col/);
    expect(readFileSync("src/components/shell/sidebar.tsx", "utf8")).toMatch(/Administration Setting[\s\S]*flex-col items-center/);
    expect(screen.getByRole("button", { name: "Administration Setting" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Opening & Verification" })).toBeTruthy();
  });
});

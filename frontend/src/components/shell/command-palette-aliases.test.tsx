/**
 * Command palette keeps former search terms and opens one authorized page for each.
 * Synthetic rights only.
 */
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Action, PermissionsResponse } from "@/lib/types";
import { TooltipProvider } from "@/components/ui/overlay";
import { me, perms, world } from "@/test/world";
import { CompanyContext, NavContext, ShellContext, type CompanyContextValue } from "./context";
import { CommandPalette } from "./command-palette";

const push = vi.fn();
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push, replace: vi.fn(), refresh: vi.fn(), back: vi.fn(), prefetch: vi.fn() }),
  usePathname: () => "/c/c-sdfa/dashboard",
}));
vi.mock("@/lib/preferences", () => ({
  usePreferences: () => ({ prefs: { layout: "vertical", theme: "light" }, update: vi.fn(), resolvedTheme: "light" }),
}));

function show(extra: Partial<PermissionsResponse>) {
  const w = world();
  const p = perms(w.sdfa, { modules: ["admin", "finance", "inventory"], ...extra });
  const value = {
    companyId: w.sdfa.id, company: w.sdfa, perms: p, me: me([w.sdfa]), menu: [],
    branchId: null, typeId: null, operational: { companyId: w.sdfa.id, view: "company", branchId: null, typeId: null },
    setBranchId: () => {}, setOperational: () => {}, contextNotice: null, dismissContextNotice: () => {},
    href: (path: string) => `/c/${w.sdfa.id}/${path}`, pending: null, operationalScope: "enforce",
  } as CompanyContextValue;
  render(
    <TooltipProvider>
      <ShellContext.Provider value={{ mobileNavOpen: false, setMobileNavOpen: () => {}, customizerOpen: false, setCustomizerOpen: () => {}, paletteOpen: true, setPaletteOpen: () => {} }}>
        <NavContext.Provider value={{ style: "modules", chosen: true, setStyle: () => {}, menu: [] }}>
          <CompanyContext.Provider value={value}>
            <CommandPalette />
          </CompanyContext.Provider>
        </NavContext.Provider>
      </ShellContext.Provider>
    </TooltipProvider>,
  );
}

async function search(term: string) {
  const user = userEvent.setup();
  const box = screen.getByPlaceholderText(/search/i);
  await user.clear(box);
  await user.type(box, term);
}

describe("command palette legacy search", () => {
  it("opens each former admin and master term once", async () => {
    show({
      groupAdmin: true,
      permissions: {
        "master.geography": ["VIEW"],
        "admin.user": ["VIEW"],
        "admin.company": ["VIEW"],
        "admin.branch": ["VIEW"],
        "master.reference": ["VIEW"],
        "finance.cost_centre": ["VIEW"],
        "master.tax_reference": ["VIEW"],
      } as Record<string, Action[]>,
    });
    const cases = [
      ["States and union territories", "State"],
      ["Villages and panchayats", "Panchayat"],
      ["Users and access", "Access Control"],
      ["Business Modules", "Business Module"],
      ["This company's branches", "Branch Setting"],
      ["Company", "Own Company"],
      ["Payment modes", "MOP Of Receipt"],
      ["Cost Center", "Cost Center"],
      ["Bank Ifsc Codes", "Bank Ifsc Codes"],
      ["HSN & SAC Codes", "HSN & SAC Codes"],
    ] as const;
    for (const [term, label] of cases) {
      await search(term);
      const hits = screen.getAllByRole("button").filter((el) => el.textContent?.includes(label));
      expect(hits, term).toHaveLength(1);
    }
  });

  it("does not offer an unauthorized legacy term", async () => {
    show({ permissions: { "master.brand": ["VIEW"] } });
    await search("States and union territories");
    expect(screen.queryByRole("button", { name: /State/ })).toBeNull();
    await search("Users and access");
    expect(screen.queryByRole("button", { name: /Access Control/ })).toBeNull();
  });
});

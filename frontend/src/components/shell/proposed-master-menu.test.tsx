import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { PROPOSED_MASTER_MENU, proposedMenuLeaves } from "@/lib/proposed-master-menu";
import { DESTINATIONS } from "@/lib/menu";
import type { PermissionsResponse } from "@/lib/types";
import { perms, world } from "@/test/world";
import { CompanyContext, type CompanyContextValue } from "./context";
import { ProposedMasterMenu } from "./proposed-master-menu";

vi.mock("next/navigation", () => ({
  usePathname: () => "/c/c-sdfa/dashboard",
}));

const LINKS = [
  ["Business Category", "/c/c-sdfa/admin/business-categories"],
  ["Business Sub-Category", "/c/c-sdfa/admin/sub-categories"],
  ["Type of Business", "/c/c-sdfa/admin/business-types"],
  ["Group Company", "/c/c-sdfa/admin/group"],
  ["Own Company", "/c/c-sdfa/admin/group-companies"],
  ["Branch Location", "/c/c-sdfa/admin/group-branches"],
] as const;

function renderMenu(groupAdmin: boolean) {
  const w = world();
  const value = {
    companyId: "c-sdfa",
    company: w.sdfa,
    perms: perms(w.sdfa, { groupAdmin, modules: ["admin"], permissions: { "admin.company": ["VIEW"] } }) as PermissionsResponse,
    href: (path: string) => `/c/c-sdfa/${path}`,
  } as CompanyContextValue;
  return render(
    <CompanyContext.Provider value={value}>
      <nav aria-label="Proposed Master Menu">
        <ProposedMasterMenu />
      </nav>
    </CompanyContext.Provider>,
  );
}

describe("Proposed Master Menu", () => {
  it("keeps the nine review groups; Organization Structure uses the existing six names as links", async () => {
    const user = userEvent.setup();
    renderMenu(true);

    expect(PROPOSED_MASTER_MENU.children?.map((g) => g.title)).toEqual([
      "Administration & System Settings",
      "Common Masters",
      "Shared Logistics Masters",
      "Petroleum Masters",
      "Distribution Masters",
      "H&T Masters",
      "Warehousing Masters",
      "Opening & Verification",
      "Master Audit",
    ]);
    expect(proposedMenuLeaves()).toHaveLength(153);
    expect(proposedMenuLeaves()).toEqual(expect.arrayContaining(LINKS.map(([title]) => title)));
    for (const gone of ["Group of Companies", "Business Subcategory", "Business Type", "Own Company / Firm", "Branch / Business Location", "Own Franchisee", "Headquarters", "Company"]) {
      expect(proposedMenuLeaves()).not.toContain(gone);
    }

    const nav = screen.getByRole("navigation", { name: "Proposed Master Menu" });
    await user.click(within(nav).getByRole("button", { name: "Proposed Master Menu" }));
    await user.click(within(nav).getByRole("button", { name: "Administration & System Settings" }));
    await user.click(within(nav).getByRole("button", { name: "Organization Structure" }));
    expect(within(nav).getAllByRole("link").map((a) => a.textContent)).toEqual(LINKS.map(([title]) => title));
    for (const [title, href] of LINKS) {
      expect(within(nav).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    expect(within(nav).queryByText("Own Franchisee")).toBeNull();
    expect(within(nav).queryByText("Headquarters")).toBeNull();
    expect(within(nav).queryByRole("link", { name: "Customers" })).toBeNull();

    await user.click(within(nav).getByRole("button", { name: "Organization Structure" }));
    expect(within(nav).queryByText("Group Company")).toBeNull();
  });

  it("hides the six Organisation links when the user is not a group admin", async () => {
    const user = userEvent.setup();
    renderMenu(false);
    const nav = screen.getByRole("navigation", { name: "Proposed Master Menu" });
    await user.click(within(nav).getByRole("button", { name: "Proposed Master Menu" }));
    await user.click(within(nav).getByRole("button", { name: "Administration & System Settings" }));
    expect(within(nav).queryByRole("button", { name: "Organization Structure" })).toBeNull();
    expect(within(nav).queryByRole("link", { name: "Group Company" })).toBeNull();
    expect(within(nav).queryByRole("link", { name: "Own Company" })).toBeNull();
    expect(DESTINATIONS.filter((d) => d.business === "group")).toHaveLength(6);
  });
});

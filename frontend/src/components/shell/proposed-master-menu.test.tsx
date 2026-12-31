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

const ORG_LINKS = [
  ["Business Category", "/c/c-sdfa/admin/business-categories"],
  ["Business Sub-Category", "/c/c-sdfa/admin/sub-categories"],
  ["Type of Business", "/c/c-sdfa/admin/business-types"],
  ["Group Company", "/c/c-sdfa/admin/group"],
  ["Own Company", "/c/c-sdfa/admin/group-companies"],
  ["Branch Location", "/c/c-sdfa/admin/group-branches"],
] as const;

const BUSINESS_LINKS = [
  ["Company Settings", "/c/c-sdfa/admin/company"],
  ["Branch Setting", "/c/c-sdfa/admin/branches"],
  ["Business Module", "/c/c-sdfa/admin/modules"],
] as const;

const ACCESS_LINKS = [
  ["Access Control", "/c/c-sdfa/admin/users"],
  ["Database Backup", "/c/c-sdfa/admin/backups"],
  ["Roles", "/c/c-sdfa/admin/roles"],
  ["Audit log", "/c/c-sdfa/admin/audit"],
] as const;

const AUDIT_LINKS = [
  ["Recycle Bin", "/c/c-sdfa/admin/recycle-bin"],
] as const;

function renderMenu(groupAdmin: boolean) {
  const w = world();
  const value = {
    companyId: "c-sdfa",
    company: w.sdfa,
    perms: perms(w.sdfa, { groupAdmin, superAdmin: true, modules: ["admin"], permissions: { "admin.company": ["VIEW"], "admin.branch": ["VIEW"], "admin.user": ["VIEW"], "admin.role": ["VIEW"], "admin.audit": ["VIEW"], "admin.recycle_bin": ["VIEW"] } }) as PermissionsResponse,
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
  it("keeps the nine review groups; Organization Structure and Business Structure link existing pages", async () => {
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
    expect(PROPOSED_MASTER_MENU.children?.[0].children?.map((g) => g.title)).toEqual([
      "Organization Structure",
      "Business Structure",
      "Geographical Masters",
      "System Configuration",
      "User & Access Management",
    ]);
    expect(proposedMenuLeaves()).toHaveLength(157);
    expect(proposedMenuLeaves()).toEqual(expect.arrayContaining([...ORG_LINKS, ...BUSINESS_LINKS, ...ACCESS_LINKS, ...AUDIT_LINKS].map(([title]) => title)));
    for (const gone of ["Group of Companies", "Business Subcategory", "Business Type", "Own Company / Firm", "Branch / Business Location", "Own Franchisee", "Headquarters", "Company", "Business Modules", "Company settings", "This company's branches", "Company Branches", "User Management"]) {
      expect(proposedMenuLeaves()).not.toContain(gone);
    }

    const nav = screen.getByRole("navigation", { name: "Proposed Master Menu" });
    await user.click(within(nav).getByRole("button", { name: "Proposed Master Menu" }));
    await user.click(within(nav).getByRole("button", { name: "Administration & System Settings" }));
    await user.click(within(nav).getByRole("button", { name: "Organization Structure" }));
    expect(within(nav).getAllByRole("link").map((a) => a.textContent)).toEqual(ORG_LINKS.map(([title]) => title));
    for (const [title, href] of ORG_LINKS) {
      expect(within(nav).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    await user.click(within(nav).getByRole("button", { name: "Business Structure" }));
    expect(within(nav).getAllByRole("link").map((a) => a.textContent)).toEqual([...ORG_LINKS, ...BUSINESS_LINKS].map(([title]) => title));
    for (const [title, href] of BUSINESS_LINKS) {
      expect(within(nav).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    await user.click(within(nav).getByRole("button", { name: "User & Access Management" }));
    expect(within(nav).getAllByRole("link").map((a) => a.textContent)).toEqual([...ORG_LINKS, ...BUSINESS_LINKS, ...ACCESS_LINKS].map(([title]) => title));
    for (const [title, href] of ACCESS_LINKS) {
      expect(within(nav).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    await user.click(within(nav).getByRole("button", { name: "Master Audit" }));
    expect(within(nav).getByRole("link", { name: "Recycle Bin" }).getAttribute("href")).toBe("/c/c-sdfa/admin/recycle-bin");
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
    await user.click(within(nav).getByRole("button", { name: "Business Structure" }));
    expect(within(nav).queryByRole("link", { name: "Group Company" })).toBeNull();
    expect(within(nav).getByRole("link", { name: "Business Module" }).getAttribute("href")).toBe("/c/c-sdfa/admin/modules");
    expect(within(nav).getByRole("link", { name: "Company Settings" }).getAttribute("href")).toBe("/c/c-sdfa/admin/company");
    expect(within(nav).getByRole("link", { name: "Branch Setting" }).getAttribute("href")).toBe("/c/c-sdfa/admin/branches");
    await user.click(within(nav).getByRole("button", { name: "User & Access Management" }));
    expect(within(nav).getByRole("link", { name: "Access Control" }).getAttribute("href")).toBe("/c/c-sdfa/admin/users");
    expect(within(nav).getByRole("link", { name: "Database Backup" }).getAttribute("href")).toBe("/c/c-sdfa/admin/backups");
    expect(within(nav).getByRole("link", { name: "Roles" }).getAttribute("href")).toBe("/c/c-sdfa/admin/roles");
    expect(within(nav).getByRole("link", { name: "Audit log" }).getAttribute("href")).toBe("/c/c-sdfa/admin/audit");
    await user.click(within(nav).getByRole("button", { name: "Master Audit" }));
    expect(within(nav).getByRole("link", { name: "Recycle Bin" }).getAttribute("href")).toBe("/c/c-sdfa/admin/recycle-bin");
    expect(DESTINATIONS.filter((d) => d.business === "group")).toHaveLength(6);
  });
});

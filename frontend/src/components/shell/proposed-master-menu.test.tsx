import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ADMINISTRATION_SETTING, BUSINESS_MASTER_MENUS, COMMON_MASTERS, MASTER_DASHBOARD_BUSINESS_MENUS, SETUP_MENUS, proposedMenuLeaves } from "@/lib/proposed-master-menu";
import { DESTINATIONS } from "@/lib/menu";
import type { PermissionsResponse } from "@/lib/types";
import { perms, world } from "@/test/world";
import { CompanyContext, type CompanyContextValue } from "./context";
import { AdministrationSettingMenu, AuditMenus, CommonMastersMenu, MasterDashboardBusinessMenus, OpeningVerificationMenu } from "./proposed-master-menu";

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
  ["Email setup", "/c/c-sdfa/admin/email"],
  ["SMS setup", "/c/c-sdfa/admin/sms"],
  ["WhatsApp", "/c/c-sdfa/admin/whatsapp"],
  ["Branch Setting", "/c/c-sdfa/admin/branches"],
  ["Business Module", "/c/c-sdfa/admin/modules"],
] as const;

const ACCESS_LINKS = [
  ["Roles", "/c/c-sdfa/admin/roles"],
  ["Access Control", "/c/c-sdfa/admin/users"],
] as const;

const DIRECT_LINKS = [
  ["Audit log", "/c/c-sdfa/admin/audit"],
  ["Database Backup", "/c/c-sdfa/admin/backups"],
] as const;

const AUDIT_LINKS = [
  ["Recycle Bin", "/c/c-sdfa/admin/recycle-bin"],
] as const;

const PARTY_LINKS = [
  ["Customers", "/c/c-sdfa/sales/customers"],
  ["Suppliers", "/c/c-sdfa/purchase/suppliers"],
  ["Parties", "/c/c-sdfa/masters/parties"],
  ["Group ledgers", "/c/c-sdfa/masters/ledgers"],
] as const;

const INVENTORY_LINKS = [
  ["Units of measure", "/c/c-sdfa/masters/units"],
  ["Product groups", "/c/c-sdfa/masters/product-groups"],
  ["Product sub-groups", "/c/c-sdfa/masters/product-sub-groups"],
  ["Product categories", "/c/c-sdfa/masters/product-categories"],
  ["Manufacturers", "/c/c-sdfa/masters/manufacturers"],
  ["Packing sizes", "/c/c-sdfa/masters/packing-sizes"],
  ["Products", "/c/c-sdfa/masters/products"],
  ["Items", "/c/c-sdfa/inventory/items"],
  ["Adjustment Reason", "/c/c-sdfa/masters/ref/adjustment-reasons"],
  ["Brand", "/c/c-sdfa/masters/ref/brands"],
] as const;

const GEO_LINKS = [
  ["India Geography Import", "/c/c-sdfa/masters/geography-import"],
  ["Countries", "/c/c-sdfa/masters/ref/countries"],
  ["State", "/c/c-sdfa/masters/ref/states"],
  ["Districts", "/c/c-sdfa/masters/ref/districts"],
  ["Sub-districts", "/c/c-sdfa/masters/ref/sub-districts"],
  ["Blocks", "/c/c-sdfa/masters/ref/blocks"],
  ["Panchayat", "/c/c-sdfa/masters/ref/villages"],
  ["Towns and cities", "/c/c-sdfa/masters/ref/towns"],
  ["Post offices", "/c/c-sdfa/masters/ref/post-offices"],
  ["Police stations", "/c/c-sdfa/masters/ref/police-stations"],
] as const;

function renderMenus(groupAdmin: boolean) {
  const w = world();
  const value = {
    companyId: "c-sdfa",
    company: w.sdfa,
    perms: perms(w.sdfa, { groupAdmin, superAdmin: true, modules: ["admin", "inventory", "sales", "purchase", "finance"], permissions: { "admin.company": ["VIEW"], "admin.branch": ["VIEW"], "admin.user": ["VIEW"], "admin.role": ["VIEW"], "admin.audit": ["VIEW"], "admin.recycle_bin": ["VIEW"], "master.geography": ["VIEW"], "master.tax_reference": ["VIEW"], "master.reference": ["VIEW"], "master.brand": ["VIEW"], "master.uom": ["VIEW"], "master.product_group": ["VIEW"], "master.product_sub_group": ["VIEW"], "master.product_category": ["VIEW"], "master.manufacturer": ["VIEW"], "master.packing_size": ["VIEW"], "master.product": ["VIEW"], "inventory.item": ["VIEW"], "inventory.godown": ["VIEW"], "sales.customer": ["VIEW"], "purchase.supplier": ["VIEW"], "master.party": ["VIEW"], "master.ledger": ["VIEW"], "finance.account": ["VIEW"], "finance.cost_centre": ["VIEW"], "finance.period": ["VIEW"] } }) as PermissionsResponse,
    href: (path: string) => `/c/c-sdfa/${path}`,
  } as CompanyContextValue;
  return render(
    <CompanyContext.Provider value={value}>
      <nav aria-label="Administration Setting">
        <AdministrationSettingMenu />
      </nav>
      <nav aria-label="Opening & Verification">
        <OpeningVerificationMenu />
      </nav>
      <nav aria-label="Audit Section">
        <AuditMenus />
      </nav>
      <nav aria-label="Common Masters">
        <CommonMastersMenu />
      </nav>
      <nav aria-label="Business masters">
        <MasterDashboardBusinessMenus />
      </nav>
    </CompanyContext.Provider>,
  );
}

describe("Administration Setting and Proposed Master Menu", () => {
  it("keeps Administration Setting on the main menu and the remaining review groups", async () => {
    const user = userEvent.setup();
    renderMenus(true);

    expect(ADMINISTRATION_SETTING.title).toBe("Administration Setting");
    expect(ADMINISTRATION_SETTING.children?.map((g) => g.title)).toEqual([
      "Accounting & FY Master",
      "Duties & Taxes Master",
      "Geographical Masters",
      "Organization Structure",
      "Business Structure",
      "User Management",
      "Admin Monitoring",
    ]);
    expect(ADMINISTRATION_SETTING.children?.find((g) => g.title === "Admin Monitoring")?.children?.map((g) => g.title)).toEqual(["Audit log", "Change History", "Database Backup", "Device Registration"]);
    expect(ADMINISTRATION_SETTING.children?.find((g) => g.title === "User Management")?.children?.map((g) => g.title)).toEqual(["Roles", "Access Control", "Company Wise Permissions", "Branch Wise Permissions", "Business Wise Permissions", "Module Wise Permissions"]);
    expect(SETUP_MENUS.map((g) => g.title)).toEqual([
      "Opening & Verification",
      "Master Audit",
      "Pending Approval",
      "Recycle Bin",
    ]);
    expect(COMMON_MASTERS.title).toBe("Common Masters");
    expect(BUSINESS_MASTER_MENUS.map((g) => g.title)).toEqual([
      "Shared Master",
      "Petroleum Masters",
      "Distribution Masters",
      "H&T Masters",
      "Warehousing Masters",
    ]);
    expect(MASTER_DASHBOARD_BUSINESS_MENUS.map((g) => g.title)).toEqual([
      "Shared Master",
      "Petroleum Masters",
      "Distribution Masters",
      "H&T Masters",
      "Warehousing Masters",
    ]);
    expect(proposedMenuLeaves(ADMINISTRATION_SETTING)).toHaveLength(42);
    expect(ADMINISTRATION_SETTING.children?.find((g) => g.title === "Financial Configuration")).toBeUndefined();
    expect(ADMINISTRATION_SETTING.children?.find((g) => g.title === "Geographical Masters")?.children?.map((g) => g.title)[0]).toBe("India Geography Import");
    expect(proposedMenuLeaves()).toHaveLength(65);
    expect(proposedMenuLeaves(COMMON_MASTERS)).toHaveLength(22);
    expect(SETUP_MENUS.find((g) => g.title === "Opening & Verification")?.children?.find((g) => g.title === "Opening Balance")?.children?.map((g) => g.title)).toEqual([
      "Company Opening Balance",
      "H&T Warehousing Opening Balance",
    ]);
    expect(SETUP_MENUS.find((g) => g.title === "Opening & Verification")?.children?.find((g) => g.title === "Opening Stock")?.children?.map((g) => g.title)).toEqual([
      "Company Opening Stock",
      "Warehouse Opening Stock",
      "Godown Opening Stock",
    ]);
    expect(COMMON_MASTERS.children?.find((g) => g.title === "Party Masters")?.children?.map((g) => g.title)).toEqual([
      "Customers",
      "Suppliers",
      "Parties",
      "Group ledgers",
    ]);
    expect(COMMON_MASTERS.children?.map((g) => g.title)).toEqual([
      "Accounting Masters",
      "Inventory Master",
      "Party Masters",
    ]);
    expect(ADMINISTRATION_SETTING.children?.find((g) => g.title === "Duties & Taxes Master")?.children?.map((g) => g.title)).toEqual([
      "Duties & Taxes Master",
      "HSN & SAC Codes",
      "TDS Section",
      "TCS Section",
    ]);
    expect(ADMINISTRATION_SETTING.children?.find((g) => g.title === "Accounting & FY Master")?.children?.map((g) => g.title)).toEqual([
      "Group Category",
      "Primary Group",
      "Sub-Group",
      "Additional Group",
      "Child Group",
      "Financial Year",
    ]);
    expect(COMMON_MASTERS.children?.find((g) => g.title === "Accounting Masters")?.children?.map((g) => g.title)).toEqual([
      "Chart of Accounts",
      "Cost Center",
      "Common Ledger",
      "Cash in Hand",
      "Bank",
      "Bank Ifsc Codes",
      "Bank Accounts",
      "MOP Of Receipt",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Shared Master")?.children?.map((g) => g.title)).toEqual([
      "Storage Locations",
      "Logistic Management",
      "Labour Management",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Shared Master")?.children?.find((g) => g.title === "Storage Locations")?.children?.map((g) => g.title)).toEqual([
      "Rack Point",
      "Warehouse",
      "Godowns",
      "Vendor Centre",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Shared Master")?.children?.find((g) => g.title === "Logistic Management")?.children?.map((g) => g.title)).toEqual([
      "Registered Transporter",
      "Local Transporter",
      "Truck / Vehicle",
      "Distance Mapping",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Shared Master")?.children?.find((g) => g.title === "Labour Management")?.children?.map((g) => g.title)).toEqual([
      "Labour Group",
      "Labour Method",
      "Labour Charges",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "H&T Masters")?.children?.map((g) => g.title)).toEqual([
      "H&T Setup",
      "Contract & Rate Setup",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "H&T Masters")?.children?.find((g) => g.title === "H&T Setup")?.children?.map((g) => g.title)).toEqual([
      "Rack Point Mapping",
      "Warehouse Mapping",
      "Godown Mapping",
      "Vendor Center Mapping",
      "H&T Transporter Mapping",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Warehousing Masters")?.children?.map((g) => g.title)).toEqual([
      "Warehouse Setup",
      "Storage Contract Settings",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Warehousing Masters")?.children?.find((g) => g.title === "Storage Contract Settings")?.children?.map((g) => g.title)).toEqual([
      "Warehousing Contract",
      "Storage Capacity Configuration",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Warehousing Masters")?.children?.find((g) => g.title === "Warehouse Setup")?.children?.map((g) => g.title)).toEqual([
      "Rack Point Mapping",
      "Warehouse Mapping",
      "Godown Mapping",
      "Vendor Center Mapping",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Distribution Masters")?.children?.map((g) => g.title)).toEqual([
      "Distribution Setup",
      "Additional Settings",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Distribution Masters")?.children?.find((g) => g.title === "Distribution Setup")?.children?.map((g) => g.title)).toEqual([
      "Distribution Centre",
      "Distribution Company",
      "Distribution Manufacturer",
      "Distribution Plant",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Distribution Masters")?.children?.find((g) => g.title === "Additional Settings")?.children?.map((g) => g.title)).toEqual([
      "MFMS Configuration",
      "Dealer Authorization",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "H&T Masters")?.children?.find((g) => g.title === "Contract & Rate Setup")?.children?.map((g) => g.title)).toEqual([
      "Company Contract",
      "Admin Charges",
      "Demurrage Charges",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Petroleum Masters")?.children?.map((g) => g.title)).toEqual([
      "Fixed Pump Setup",
      "Moving Pump Setup",
      "Fuel Tanker Setup",
      "Pump Commercial Setup",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Petroleum Masters")?.children?.find((g) => g.title === "Fixed Pump Setup")?.children?.map((g) => g.title)).toEqual([
      "Petrol Pump",
      "Ust Tank",
      "Calibration",
      "Dispensers",
      "Nozzles",
      "Pump Godown",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Petroleum Masters")?.children?.find((g) => g.title === "Moving Pump Setup")?.children?.map((g) => g.title)).toEqual([
      "Tanker Pump",
      "Tanker Tank",
      "Tanker Calibration",
      "Tanker Dispensers",
      "Tanker Nozzles",
      "Storange Tanker",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Petroleum Masters")?.children?.find((g) => g.title === "Fuel Tanker Setup")?.children?.map((g) => g.title)).toEqual([
      "Tanker Vehicle",
      "Tanker Reading",
      "Tanker Totalizer",
    ]);
    expect(BUSINESS_MASTER_MENUS.find((g) => g.title === "Petroleum Masters")?.children?.find((g) => g.title === "Pump Commercial Setup")?.children?.map((g) => g.title)).toEqual([
      "Operational Personnel",
      "MOP / MOR Mapping",
      "Fleet Card Master",
      "Pump Income",
      "Pump Expenses",
      "15°C Density Chart",
    ]);
    expect(BUSINESS_MASTER_MENUS.flatMap((g) => proposedMenuLeaves(g))).toHaveLength(52);
    expect(proposedMenuLeaves(ADMINISTRATION_SETTING)).toEqual(expect.arrayContaining([...[...ORG_LINKS, ...BUSINESS_LINKS, ...GEO_LINKS, ...ACCESS_LINKS, ...DIRECT_LINKS].map(([title]) => title), "Change History"]));
    expect([...proposedMenuLeaves(), ...proposedMenuLeaves(COMMON_MASTERS)]).toEqual(expect.arrayContaining([...AUDIT_LINKS, ...INVENTORY_LINKS, ...PARTY_LINKS].map(([title]) => title)));
    expect(BUSINESS_MASTER_MENUS.flatMap((g) => proposedMenuLeaves(g))).toContain("Godowns");
    for (const gone of ["Group of Companies", "Business Subcategory", "Business Type", "Own Company / Firm", "Branch / Business Location", "Own Franchisee", "Headquarters", "Company", "Business Modules", "Company settings", "This company's branches", "Company Branches", "User & Access Management", "Administration & System Settings", "States and union territories", "Villages and panchayats", "District", "Sub-District", "System Configuration", "Work Modules", "Module Branch Mapping", "Company Business Mapping", "Permission Management", "Proposed Master Menu", "Product Unit", "Product Group", "Product Subgroup", "Product / Item", "Product Business Mapping", "Inventory Location Classification", "Human Resource Masters", "Employee Business Assignment", "Employee Branch Assignment", "Audit Register", "Master-wise Audit", "Ledger-wise Audit", "User-wise Audit", "Module-wise Audit", "Company-wise Audit", "Branch-wise Audit", "Franchisees", "Other Parties", "Suppliers / Vendors", "Company / Manufacturer", "Transporters", "Moving Pump / Fuel On Call Setup", "Petrol Pump / Retail Outlet", "Tanks", "Tank Calibration Chart", "Pump Godown Mapping", "Pump Setup", "Mobile Fuel Unit", "Delivery Vehicle Mapping", "Mobile Tank Configuration", "Dispenser & Nozzle Mapping", "Meter / Totalizer Configuration", "Tanker Vehicle Mapping", "Pump Manager Assignment", "Shift Supervisor Assignment", "DSM Assignment", "Driver / Operator Assignment", "Product Rate Master", "MOP of Receipt Configuration", "Pump Income Mapping", "Pump Expenses Mapping", "Expense Particulars", "Credit Customer Settings", "Credit Vendor Settings", "Petroleum Commercial Settings", "Pump Comercial Setup", "Vehicle / Truck", "Driver Assignment", "Distance / Route", "Labour Rate Agreements", "Distribution Company Mapping", "Manufacturer Configuration", "Manufacturing Plant", "Distribution Party / Dealer", "WMFMS Party", "Company Vendor Mapping", "Other Vendor Mapping", "Transportation", "Logistic Setup", "Product Distribution Mapping", "Territory / Area Mapping", "Party Configuration", "Rack Point Setup", "Rack Point Warehouse Mapping", "Rack Point Godown Mapping", "Warehouse Business Mapping", "Vendor Centre Mapping", "Vehicle Assignment", "Distance Chart", "Labour Configuration", "Labour Group Mapping", "Labour Method Mapping", "Labour Charges Configuration", "Handling Rate Configuration", "Transportation Rate Configuration", "Transport Configuration", "H&T Transporter", "Operational Configuration", "Loading Charges", "Unloading Charges", "Labour Rate Mapping", "Gate Pass Configuration", "Reserved Storage Rate", "Over & Above Storage Rate", "Warehousing Party Settings", "Warehousing Customer", "Warehousing Vendor", "Virtual Payment Accounts", "Transaction Modes / MOP", "MOP of Receipt", "Income Heads", "Expense Heads", "Godown", "Transporter", "Franchisee Opening Stock", "Customer Opening Stock", "Franchisee Opening Balance", "Customer Opening Balance"]) {
      expect([...proposedMenuLeaves(ADMINISTRATION_SETTING), ...proposedMenuLeaves(), ...proposedMenuLeaves(COMMON_MASTERS), ...BUSINESS_MASTER_MENUS.flatMap((g) => proposedMenuLeaves(g))]).not.toContain(gone);
    }

    const admin = screen.getByRole("navigation", { name: "Administration Setting" });
    await user.click(within(admin).getByRole("button", { name: "Administration Setting" }));
    await user.click(within(admin).getByRole("button", { name: "Organization Structure" }));
    expect(within(admin).getAllByRole("link").map((a) => a.textContent)).toEqual(ORG_LINKS.map(([title]) => title));
    for (const [title, href] of ORG_LINKS) {
      expect(within(admin).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    await user.click(within(admin).getByRole("button", { name: "Business Structure" }));
    expect(within(admin).queryByRole("link", { name: "Group Company" })).toBeNull();
    expect(within(admin).getAllByRole("link").map((a) => a.textContent)).toEqual(BUSINESS_LINKS.map(([title]) => title));
    for (const [title, href] of BUSINESS_LINKS) {
      expect(within(admin).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    await user.click(within(admin).getByRole("button", { name: "Geographical Masters" }));
    expect(within(admin).queryByRole("link", { name: "Company Settings" })).toBeNull();
    expect(within(admin).getAllByRole("link").map((a) => a.textContent)).toEqual(GEO_LINKS.map(([title]) => title));
    for (const [title, href] of GEO_LINKS) {
      expect(within(admin).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    expect(within(admin).queryByText("States and union territories")).toBeNull();
    expect(within(admin).queryByText("Villages and panchayats")).toBeNull();
    await user.click(within(admin).getByRole("button", { name: "User Management" }));
    expect(within(admin).queryByRole("link", { name: "Countries" })).toBeNull();
    expect(within(admin).getAllByRole("link").map((a) => a.textContent)).toEqual(ACCESS_LINKS.map(([title]) => title));
    for (const [title, href] of ACCESS_LINKS) {
      expect(within(admin).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    expect(within(admin).getByText("Company Wise Permissions")).toBeTruthy();
    expect(within(admin).getByText("Branch Wise Permissions")).toBeTruthy();
    expect(within(admin).getByText("Business Wise Permissions")).toBeTruthy();
    expect(within(admin).getByText("Module Wise Permissions")).toBeTruthy();
    expect(within(admin).queryByText("Company-wise Permissions")).toBeNull();
    expect(within(admin).queryByText("Branch-wise Permissions")).toBeNull();
    expect(within(admin).queryByText("Business-wise Permissions")).toBeNull();
    expect(within(admin).queryByText("Module-wise Permissions")).toBeNull();
    expect(within(admin).queryByRole("button", { name: "User Permission" })).toBeNull();
    expect(within(admin).queryByRole("button", { name: "Permission Management" })).toBeNull();
    expect(within(admin).queryByRole("button", { name: "User & Access Management" })).toBeNull();
    expect(within(admin).queryByText("Change History")).toBeNull();
    expect(within(admin).queryByText("Device Registration")).toBeNull();
    expect(within(admin).getByRole("button", { name: "Admin Monitoring" })).toBeTruthy();
    expect(within(admin).getByRole("button", { name: "Accounting & FY Master" })).toBeTruthy();
    expect(within(admin).getByRole("button", { name: "Duties & Taxes Master" })).toBeTruthy();
    await user.click(within(admin).getByRole("button", { name: "Accounting & FY Master" }));
    expect(within(admin).queryByText("Company Wise Permissions")).toBeNull();
    expect(within(admin).getByText("Group Category")).toBeTruthy();
    expect(within(admin).getByText("Primary Group")).toBeTruthy();
    expect(within(admin).getByText("Sub-Group")).toBeTruthy();
    expect(within(admin).getByText("Additional Group")).toBeTruthy();
    expect(within(admin).getByText("Child Group")).toBeTruthy();
    expect(within(admin).getByRole("link", { name: "Financial Year" }).getAttribute("href")).toBe("/c/c-sdfa/finance/years");
    expect(within(admin).queryByRole("button", { name: "Financial Configuration" })).toBeNull();
    await user.click(within(admin).getByRole("button", { name: "Duties & Taxes Master" }));
    expect(within(admin).queryByText("Group Category")).toBeNull();
    expect(within(admin).queryByRole("link", { name: "Financial Year" })).toBeNull();
    expect(within(admin).getAllByText("Duties & Taxes Master").length).toBeGreaterThan(1);
    expect(within(admin).getByRole("link", { name: "HSN & SAC Codes" }).getAttribute("href")).toBe("/c/c-sdfa/masters/ref/hsn-sac");
    expect(within(admin).getByRole("link", { name: "TDS Section" }).getAttribute("href")).toBe("/c/c-sdfa/masters/ref/tds-sections");
    expect(within(admin).getByRole("link", { name: "TCS Section" }).getAttribute("href")).toBe("/c/c-sdfa/masters/ref/tcs-sections");
    expect(within(admin).getByRole("button", { name: "Accounting & FY Master" }).getAttribute("aria-expanded")).toBe("false");
    expect(within(admin).queryByRole("button", { name: "Financial Configuration" })).toBeNull();
    expect(within(admin).queryByRole("button", { name: "System Configuration" })).toBeNull();
    expect(within(admin).queryByText("Work Modules")).toBeNull();
    expect(within(admin).queryByText("Own Franchisee")).toBeNull();
    expect(within(admin).queryByText("Headquarters")).toBeNull();
    expect(within(admin).queryByRole("link", { name: "Customers" })).toBeNull();

    expect(within(admin).queryByText("Group Company")).toBeNull();
    expect(within(admin).getByRole("button", { name: "Organization Structure" }).getAttribute("aria-expanded")).toBe("false");
    await user.click(within(admin).getByRole("button", { name: "Admin Monitoring" }));
    expect(within(admin).queryByRole("link", { name: "HSN & SAC Codes" })).toBeNull();
    expect(within(admin).getAllByRole("link").map((a) => a.textContent)).toEqual(DIRECT_LINKS.map(([title]) => title));
    for (const [title, href] of DIRECT_LINKS) {
      expect(within(admin).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    expect(within(admin).getByText("Change History")).toBeTruthy();
    expect(within(admin).getByText("Device Registration")).toBeTruthy();

    const opening = screen.getByRole("navigation", { name: "Opening & Verification" });
    const nav = screen.getByRole("navigation", { name: "Audit Section" });
    expect(within(opening).queryByRole("button", { name: "Setup" })).toBeNull();
    expect(within(nav).queryByRole("button", { name: "Setup" })).toBeNull();
    expect(within(nav).queryByRole("button", { name: "Proposed Master Menu" })).toBeNull();
    expect(within(nav).queryByRole("button", { name: "Administration Setting" })).toBeNull();
    expect(within(nav).queryByRole("button", { name: "Administration & System Settings" })).toBeNull();
    expect(within(nav).queryByRole("button", { name: "Common Masters" })).toBeNull();
    expect(within(opening).getByRole("button", { name: "Opening & Verification" })).toBeTruthy();
    expect(within(nav).getByRole("button", { name: "Master Audit" })).toBeTruthy();
    expect(within(nav).getByRole("button", { name: "Pending Approval" })).toBeTruthy();
    const common = screen.getByRole("navigation", { name: "Common Masters" });
    await user.click(within(common).getByRole("button", { name: "Common Masters" }));
    expect(within(common).queryByRole("button", { name: "Accounting & FY Master" })).toBeNull();
    expect(within(common).queryByRole("button", { name: "Duties & Taxes Master" })).toBeNull();
    expect(within(common).getByRole("button", { name: "Accounting Masters" })).toBeTruthy();
    expect(within(common).getByRole("button", { name: "Inventory Master" })).toBeTruthy();
    expect(within(common).queryByRole("button", { name: "Inventory" })).toBeNull();
    expect(within(common).getByRole("button", { name: "Party Masters" })).toBeTruthy();
    await user.click(within(common).getByRole("button", { name: "Party Masters" }));
    for (const [title, href] of PARTY_LINKS) {
      expect(within(common).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    expect(within(common).queryByText("Suppliers / Vendors")).toBeNull();
    expect(within(common).queryByText("Company / Manufacturer")).toBeNull();
    expect(within(common).queryByText("Transporter")).toBeNull();
    expect(within(common).queryByText("Transporters")).toBeNull();
    expect(within(common).queryByText("Franchisees")).toBeNull();
    expect(within(common).queryByText("Other Parties")).toBeNull();
    await user.click(within(common).getByRole("button", { name: "Accounting Masters" }));
    expect(within(common).getByRole("link", { name: "Chart of Accounts" }).getAttribute("href")).toBe("/c/c-sdfa/finance/accounts");
    expect(within(common).getByRole("link", { name: "Cost Center" }).getAttribute("href")).toBe("/c/c-sdfa/finance/cost-centres");
    expect(within(common).getByText("Common Ledger")).toBeTruthy();
    expect(within(common).getByRole("link", { name: "Bank" }).getAttribute("href")).toBe("/c/c-sdfa/masters/ref/banks");
    expect(within(common).getByRole("link", { name: "Bank Ifsc Codes" }).getAttribute("href")).toBe("/c/c-sdfa/masters/ref/bank-branches");
    expect(within(common).getByRole("link", { name: "MOP Of Receipt" }).getAttribute("href")).toBe("/c/c-sdfa/masters/ref/payment-modes");
    await user.click(within(common).getByRole("button", { name: "Inventory Master" }));
    expect(within(common).queryByText("Common Ledger")).toBeNull();
    expect(within(common).getByRole("button", { name: "Accounting Masters" }).getAttribute("aria-expanded")).toBe("false");
    for (const [title, href] of INVENTORY_LINKS) {
      expect(within(common).getByRole("link", { name: title }).getAttribute("href")).toBe(href);
    }
    expect(within(common).queryByRole("link", { name: "Godowns" })).toBeNull();
    const logistics = screen.getByRole("navigation", { name: "Business masters" });
    await user.click(within(logistics).getByRole("button", { name: "Shared Master" }));
    await user.click(within(logistics).getByRole("button", { name: "Storage Locations" }));
    expect(within(logistics).getByRole("link", { name: "Godowns" }).getAttribute("href")).toBe("/c/c-sdfa/inventory/godowns");
    expect(within(logistics).queryByText("Godown")).toBeNull();
    expect(within(nav).queryByRole("button", { name: "Human Resource Masters" })).toBeNull();
    expect(within(nav).queryByText("Employee Business Assignment")).toBeNull();
    expect(within(nav).queryByText("Employee Branch Assignment")).toBeNull();
    await user.click(within(nav).getByRole("button", { name: "Master Audit" }));
    expect(within(nav).queryByRole("button", { name: "Accounting Masters" })).toBeNull();
    expect(within(nav).queryByRole("button", { name: "Audit Register" })).toBeNull();
    expect(within(nav).queryByText("Master-wise Audit")).toBeNull();
    expect(within(nav).queryByText("Ledger-wise Audit")).toBeNull();
    expect(within(nav).queryByText("User-wise Audit")).toBeNull();
    expect(within(nav).queryByText("Module-wise Audit")).toBeNull();
    expect(within(nav).queryByText("Company-wise Audit")).toBeNull();
    expect(within(nav).queryByText("Branch-wise Audit")).toBeNull();
    expect(SETUP_MENUS.find((g) => g.title === "Master Audit")?.children?.map((g) => g.title)).toEqual([
      "User Wise",
      "Master Wise",
      "Branch Wise",
      "Company Wise",
      "Business Type Wise",
      "Business Category Wise",
      "Business Sub Category Wise",
    ]);
    expect(SETUP_MENUS.find((g) => g.title === "Pending Approval")?.children?.map((g) => g.title)).toEqual([
      "User Wise",
      "Master Wise",
      "Branch Wise",
      "Company Wise",
      "Business Type Wise",
      "Business Category Wise",
      "Business Sub Category Wise",
    ]);
    for (const title of ["User Wise", "Master Wise", "Branch Wise", "Company Wise", "Business Type Wise", "Business Category Wise", "Business Sub Category Wise"]) {
      expect(within(nav).getByRole("button", { name: title })).toBeTruthy();
    }
    expect(within(nav).queryByText("New")).toBeNull();
    await user.click(within(nav).getByRole("button", { name: "User Wise" }));
    expect(within(nav).getByText("New")).toBeTruthy();
    expect(within(nav).getByText("Modified")).toBeTruthy();
    expect(within(nav).getByText("Audited")).toBeTruthy();
    expect(within(nav).getByText("Disable")).toBeTruthy();
    await user.click(within(nav).getByRole("button", { name: "Branch Wise" }));
    expect(within(nav).getAllByText("New")).toHaveLength(1);
    expect(within(nav).getAllByText("Modified")).toHaveLength(1);
    expect(within(nav).getAllByText("Audited")).toHaveLength(1);
    expect(within(nav).getAllByText("Disable")).toHaveLength(1);
    expect(within(nav).queryByText("Pending Approvals")).toBeNull();
    expect(within(nav).getByRole("button", { name: "Pending Approval" })).toBeTruthy();
    await user.click(within(nav).getByRole("button", { name: "Pending Approval" }));
    expect(within(nav).getByRole("button", { name: "Pending Approval" }).getAttribute("aria-expanded")).toBe("true");
    expect(within(nav).getAllByRole("button", { name: "User Wise" })).toHaveLength(2);
    expect(within(nav).getAllByRole("button", { name: "Business Sub Category Wise" })).toHaveLength(2);
    expect(within(nav).queryByText("Change History")).toBeNull();
    expect(within(nav).getByRole("link", { name: "Recycle Bin" }).getAttribute("href")).toBe("/c/c-sdfa/admin/recycle-bin");
  });

  it("hides the six Organisation links when the user is not a group admin", async () => {
    const user = userEvent.setup();
    renderMenus(false);
    const admin = screen.getByRole("navigation", { name: "Administration Setting" });
    await user.click(within(admin).getByRole("button", { name: "Administration Setting" }));
    expect(within(admin).queryByRole("button", { name: "Organization Structure" })).toBeNull();
    await user.click(within(admin).getByRole("button", { name: "Business Structure" }));
    expect(within(admin).queryByRole("link", { name: "Group Company" })).toBeNull();
    expect(within(admin).getByRole("link", { name: "Business Module" }).getAttribute("href")).toBe("/c/c-sdfa/admin/modules");
    expect(within(admin).getByRole("link", { name: "Company Settings" }).getAttribute("href")).toBe("/c/c-sdfa/admin/company");
    expect(within(admin).getByRole("link", { name: "Email setup" }).getAttribute("href")).toBe("/c/c-sdfa/admin/email");
    expect(within(admin).getByRole("link", { name: "SMS setup" }).getAttribute("href")).toBe("/c/c-sdfa/admin/sms");
    expect(within(admin).getByRole("link", { name: "WhatsApp" }).getAttribute("href")).toBe("/c/c-sdfa/admin/whatsapp");
    expect(within(admin).getByRole("link", { name: "Branch Setting" }).getAttribute("href")).toBe("/c/c-sdfa/admin/branches");
    await user.click(within(admin).getByRole("button", { name: "Geographical Masters" }));
    expect(within(admin).queryByRole("link", { name: "Company Settings" })).toBeNull();
    expect(within(admin).getByRole("link", { name: "Countries" }).getAttribute("href")).toBe("/c/c-sdfa/masters/ref/countries");
    expect(within(admin).getByRole("link", { name: "Post offices" }).getAttribute("href")).toBe("/c/c-sdfa/masters/ref/post-offices");
    await user.click(within(admin).getByRole("button", { name: "User Management" }));
    expect(within(admin).queryByRole("link", { name: "Countries" })).toBeNull();
    expect(within(admin).getByRole("link", { name: "Access Control" }).getAttribute("href")).toBe("/c/c-sdfa/admin/users");
    expect(within(admin).getByRole("link", { name: "Roles" }).getAttribute("href")).toBe("/c/c-sdfa/admin/roles");
    expect(within(admin).getByText("Company Wise Permissions")).toBeTruthy();
    expect(within(admin).queryByRole("button", { name: "User Permission" })).toBeNull();
    expect(within(admin).queryByRole("link", { name: "Audit log" })).toBeNull();
    await user.click(within(admin).getByRole("button", { name: "Admin Monitoring" }));
    expect(within(admin).queryByRole("link", { name: "Roles" })).toBeNull();
    expect(within(admin).getByRole("link", { name: "Audit log" }).getAttribute("href")).toBe("/c/c-sdfa/admin/audit");
    expect(within(admin).getByText("Change History")).toBeTruthy();
    expect(within(admin).getByRole("link", { name: "Database Backup" }).getAttribute("href")).toBe("/c/c-sdfa/admin/backups");
    expect(within(admin).getByText("Device Registration")).toBeTruthy();
    expect(within(admin).queryByRole("button", { name: "System Configuration" })).toBeNull();
    const nav = screen.getByRole("navigation", { name: "Audit Section" });
    expect(within(nav).queryByRole("button", { name: "Setup" })).toBeNull();
    expect(within(nav).queryByRole("button", { name: "Common Masters" })).toBeNull();
    const common = screen.getByRole("navigation", { name: "Common Masters" });
    await user.click(within(common).getByRole("button", { name: "Common Masters" }));
    await user.click(within(common).getByRole("button", { name: "Inventory Master" }));
    expect(within(common).getByRole("link", { name: "Items" }).getAttribute("href")).toBe("/c/c-sdfa/inventory/items");
    expect(within(nav).queryByText("Change History")).toBeNull();
    expect(within(nav).getByRole("link", { name: "Recycle Bin" }).getAttribute("href")).toBe("/c/c-sdfa/admin/recycle-bin");
    expect(DESTINATIONS.filter((d) => d.business === "group")).toHaveLength(6);
  });

  it("gates specific business groups for customer users and keeps the owner preview", () => {
    const w = world();
    const show = (types: typeof w.sdfa.types, preview: boolean) => {
      const company = { ...w.sdfa, types };
      return render(
        <CompanyContext.Provider value={{ companyId: company.id, company, perms: perms(company, { groupAdmin: preview, superAdmin: preview, modules: ["admin", "inventory"], permissions: { "inventory.godown": ["VIEW"] } }), href: (path: string) => `/c/${company.id}/${path}` } as CompanyContextValue}>
          <nav aria-label="Business masters"><MasterDashboardBusinessMenus /></nav>
        </CompanyContext.Provider>,
      );
    };
    const ht = [{ categoryId: "c", category: "Neutral", subCategoryId: "s", subCategory: "Neutral", typeId: "t-ht", type: "Water Pump", primary: true }];
    const wh = [{ categoryId: "c", category: "Neutral", subCategoryId: "s", subCategory: "Neutral", typeId: "t-wh", type: "Handling Equipment", primary: true }];
    const showMapped = (types: typeof w.sdfa.types, mappings: { typeId: string; group: "ht" | "warehousing" }[]) => {
      const company = { ...w.sdfa, types };
      return render(
        <CompanyContext.Provider value={{ companyId: company.id, company, perms: perms(company, { modules: ["admin", "inventory"], permissions: { "inventory.godown": ["VIEW"] }, businessMenus: { status: "ready", mappings } }), href: (path: string) => `/c/${company.id}/${path}` } as CompanyContextValue}>
          <nav aria-label="Business masters"><MasterDashboardBusinessMenus /></nav>
        </CompanyContext.Provider>,
      );
    };
    const unlabeled = show(ht, false);
    expect(screen.queryByRole("button", { name: "H&T Masters" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Petroleum Masters" })).toBeNull();
    unlabeled.unmount();
    const first = showMapped(ht, [{ typeId: "t-ht", group: "ht" }]);
    expect(screen.getByRole("button", { name: "Shared Master" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "H&T Masters" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Petroleum Masters" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Warehousing Masters" })).toBeNull();
    first.unmount();
    const second = showMapped(wh, [{ typeId: "t-wh", group: "warehousing" }]);
    expect(screen.getByRole("button", { name: "Warehousing Masters" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "H&T Masters" })).toBeNull();
    second.unmount();
    const third = showMapped([...ht, ...wh], [{ typeId: "t-ht", group: "ht" }, { typeId: "t-wh", group: "warehousing" }]);
    expect(screen.getByRole("button", { name: "H&T Masters" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Warehousing Masters" })).toBeTruthy();
    third.unmount();
    show(w.sdfa.types, true);
    expect(screen.getByRole("button", { name: "Petroleum Masters" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Distribution Masters" })).toBeTruthy();
  });

  it("moves keyboard focus through an open nested group", async () => {
    const user = userEvent.setup();
    renderMenus(true);
    const admin = screen.getByRole("navigation", { name: "Administration Setting" });
    await user.click(within(admin).getByRole("button", { name: "Administration Setting" }));
    const geo = within(admin).getByRole("button", { name: "Geographical Masters" });
    geo.focus();
    await user.keyboard("{ArrowRight}");
    expect(geo.getAttribute("aria-expanded")).toBe("true");
    await user.keyboard("{ArrowDown}");
    expect(document.activeElement?.textContent).toContain("India Geography Import");
    await user.keyboard("{ArrowDown}");
    expect(document.activeElement?.textContent).toContain("Countries");
    await user.keyboard("{ArrowLeft}");
    expect(document.activeElement).toBe(geo);
  });
});

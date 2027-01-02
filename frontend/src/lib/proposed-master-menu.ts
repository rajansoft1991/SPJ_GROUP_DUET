import type { BusinessGroupKey, Company, PermissionsResponse } from "./types";
import { DESTINATIONS, mayOpen } from "./menu";

/** Proposed Master Menu for owner review. Most leaves stay display-only. */
export type ProposedMenuNode = {
  title: string;
  /** Existing page path. Linked Proposed items open that page. */
  path?: string;
  /** Destination key, or a stable business-master key. */
  key?: string;
  children?: ProposedMenuNode[];
};

const leaf = (title: string): ProposedMenuNode => ({ title });
const link = (title: string, path: string, key: string): ProposedMenuNode => ({ title, path, key });
const group = (title: string, children: ProposedMenuNode[], key?: string): ProposedMenuNode => ({ title, key, children });
const auditWise = (title: string): ProposedMenuNode => group(title, [leaf("New"), leaf("Modified"), leaf("Audited"), leaf("Disable")]);
const AUDIT_WISE = ["User Wise", "Master Wise", "Branch Wise", "Company Wise", "Business Type Wise", "Business Category Wise", "Business Sub Category Wise"];

/** Main-menu Administration Setting: the former Proposed Administration & System Settings tree. */
export const ADMINISTRATION_SETTING: ProposedMenuNode = group("Administration Setting", [
  group("Accounting & FY Master", [
    leaf("Group Category"),
    leaf("Primary Group"),
    leaf("Sub-Group"),
    leaf("Additional Group"),
    leaf("Child Group"),
    link("Financial Year", "finance/years", "finance.years"),
  ]),
  group("Duties & Taxes Master", [
    leaf("Duties & Taxes Master"),
    link("HSN & SAC Codes", "masters/ref/hsn-sac", "masters.ref.hsn-sac"),
    link("TDS Section", "masters/ref/tds-sections", "masters.ref.tds-sections"),
    link("TCS Section", "masters/ref/tcs-sections", "masters.ref.tcs-sections"),
  ]),
  group("Geographical Masters", [
    link("India Geography Import", "masters/geography-import", "masters.geography-import"),
    link("Countries", "masters/ref/countries", "masters.ref.countries"),
    link("State", "masters/ref/states", "masters.ref.states"),
    link("Districts", "masters/ref/districts", "masters.ref.districts"),
    link("Sub-districts", "masters/ref/sub-districts", "masters.ref.sub-districts"),
    link("Blocks", "masters/ref/blocks", "masters.ref.blocks"),
    link("Panchayat", "masters/ref/villages", "masters.ref.villages"),
    link("Towns and cities", "masters/ref/towns", "masters.ref.towns"),
    link("Post offices", "masters/ref/post-offices", "masters.ref.post-offices"),
    link("Police stations", "masters/ref/police-stations", "masters.ref.police-stations"),
  ]),
  group("Organization Structure", [
    link("Business Category", "admin/business-categories", "group.categories"),
    link("Business Sub-Category", "admin/sub-categories", "group.sub-categories"),
    link("Type of Business", "admin/business-types", "group.types"),
    link("Group Company", "admin/group", "group.group"),
    link("Own Company", "admin/group-companies", "group.companies"),
    link("Branch Location", "admin/group-branches", "group.branches"),
  ]),
  group("Business Structure", [
    link("Company Settings", "admin/company", "admin.company"),
    link("Email setup", "admin/email", "admin.email"),
    link("SMS setup", "admin/sms", "admin.sms"),
    link("WhatsApp", "admin/whatsapp", "admin.whatsapp"),
    link("Branch Setting", "admin/branches", "admin.branches"),
    link("Business Module", "admin/modules", "admin.modules"),
  ]),
  group("User Management", [
    link("Roles", "admin/roles", "admin.roles"),
    link("Access Control", "admin/users", "admin.users"),
    leaf("Company Wise Permissions"),
    leaf("Branch Wise Permissions"),
    leaf("Business Wise Permissions"),
    leaf("Module Wise Permissions"),
  ]),
  group("Admin Monitoring", [
    link("Audit log", "admin/audit", "admin.audit"),
    leaf("Change History"),
    link("Database Backup", "admin/backups", "admin.backups"),
    leaf("Device Registration"),
  ]),
]);

/** Common Masters open from Master Dashboard. */
export const COMMON_MASTERS: ProposedMenuNode = group("Common Masters", [
  group("Accounting Masters", [
    link("Chart of Accounts", "finance/accounts", "finance.accounts"),
    link("Cost Center", "finance/cost-centres", "finance.cost-centres"),
    leaf("Common Ledger"),
    leaf("Cash in Hand"),
    link("Bank", "masters/ref/banks", "masters.ref.banks"),
    link("Bank Ifsc Codes", "masters/ref/bank-branches", "masters.ref.bank-branches"),
    leaf("Bank Accounts"),
    link("MOP Of Receipt", "masters/ref/payment-modes", "masters.ref.payment-modes"),
  ]),
  group("Inventory Master", [
    link("Units of measure", "masters/units", "masters.units"),
    link("Product groups", "masters/product-groups", "masters.product-groups"),
    link("Product sub-groups", "masters/product-sub-groups", "masters.product-sub-groups"),
    link("Product categories", "masters/product-categories", "masters.product-categories"),
    link("Manufacturers", "masters/manufacturers", "masters.manufacturers"),
    link("Packing sizes", "masters/packing-sizes", "masters.packing-sizes"),
    link("Products", "masters/products", "masters.products"),
    link("Items", "inventory/items", "inventory.items"),
    link("Adjustment Reason", "masters/ref/adjustment-reasons", "masters.ref.adjustment-reasons"),
    link("Brand", "masters/ref/brands", "masters.ref.brands"),
  ]),
  group("Party Masters", [
    link("Customers", "sales/customers", "sales.customers"),
    link("Suppliers", "purchase/suppliers", "purchase.suppliers"),
    link("Parties", "masters/parties", "masters.parties"),
    link("Group ledgers", "masters/ledgers", "masters.ledgers"),
  ]),
]);

/** Former Setup children, now direct Admin Dashboard menus. */
export const SETUP_MENUS: ProposedMenuNode[] = [
  group("Opening & Verification", [
    group("Opening Balance", [
      leaf("Company Opening Balance"),
      leaf("H&T Warehousing Opening Balance"),
    ]),
    group("Opening Stock", [
      leaf("Company Opening Stock"),
      leaf("Warehouse Opening Stock"),
      leaf("Godown Opening Stock"),
    ]),
    group("Verification", [
      leaf("Ledger Balance Verification"),
      leaf("Physical Stock Verification"),
      leaf("Physical Asset Verification"),
    ]),
  ]),
  group("Master Audit", AUDIT_WISE.map(auditWise)),
  group("Pending Approval", AUDIT_WISE.map(auditWise)),
  link("Recycle Bin", "admin/recycle-bin", "admin.recycle-bin"),
];

/** Specific business masters. Shared Logistics and the other four open from Master Dashboard. */
export const BUSINESS_MASTER_MENUS: ProposedMenuNode[] = [
  group("Shared Master", [
    group("Storage Locations", [leaf("Rack Point"), leaf("Warehouse"), link("Godowns", "inventory/godowns", "inventory.godowns"), leaf("Vendor Centre")]),
    group("Logistic Management", [
      leaf("Registered Transporter"),
      leaf("Local Transporter"),
      leaf("Truck / Vehicle"),
      leaf("Distance Mapping"),
    ]),
    group("Labour Management", [
      leaf("Labour Group"),
      leaf("Labour Method"),
      leaf("Labour Charges"),
    ]),
  ], "shared"),
  group("Petroleum Masters", [
    group("Fixed Pump Setup", [
      leaf("Petrol Pump"),
      leaf("Ust Tank"),
      leaf("Calibration"),
      leaf("Dispensers"),
      leaf("Nozzles"),
      leaf("Pump Godown"),
    ], "petroleum.fixed"),
    group("Moving Pump Setup", [
      leaf("Tanker Pump"),
      leaf("Tanker Tank"),
      leaf("Tanker Calibration"),
      leaf("Tanker Dispensers"),
      leaf("Tanker Nozzles"),
      leaf("Storange Tanker"),
    ], "petroleum.moving"),
    group("Fuel Tanker Setup", [
      leaf("Tanker Vehicle"),
      leaf("Tanker Reading"),
      leaf("Tanker Totalizer"),
    ], "petroleum.shared"),
    group("Pump Commercial Setup", [
      leaf("Operational Personnel"),
      leaf("MOP / MOR Mapping"),
      leaf("Fleet Card Master"),
      leaf("Pump Income"),
      leaf("Pump Expenses"),
      leaf("15°C Density Chart"),
    ], "petroleum.shared"),
  ], "petroleum"),
  group("Distribution Masters", [
    group("Distribution Setup", [
      leaf("Distribution Centre"),
      leaf("Distribution Company"),
      leaf("Distribution Manufacturer"),
      leaf("Distribution Plant"),
    ]),
    group("Additional Settings", [
      leaf("MFMS Configuration"),
      leaf("Dealer Authorization"),
    ]),
  ], "distribution"),
  group("H&T Masters", [
    group("H&T Setup", [
      leaf("Rack Point Mapping"),
      leaf("Warehouse Mapping"),
      leaf("Godown Mapping"),
      leaf("Vendor Center Mapping"),
      leaf("H&T Transporter Mapping"),
    ]),
    group("Contract & Rate Setup", [
      leaf("Company Contract"),
      leaf("Admin Charges"),
      leaf("Demurrage Charges"),
    ]),
  ], "ht"),
  group("Warehousing Masters", [
    group("Warehouse Setup", [
      leaf("Rack Point Mapping"),
      leaf("Warehouse Mapping"),
      leaf("Godown Mapping"),
      leaf("Vendor Center Mapping"),
    ]),
    group("Storage Contract Settings", [
      leaf("Warehousing Contract"),
      leaf("Storage Capacity Configuration"),
    ]),
  ], "warehousing"),
];

export const ADMIN_BUSINESS_MASTER_MENUS: ProposedMenuNode[] = [];
export const MASTER_DASHBOARD_BUSINESS_MENUS = BUSINESS_MASTER_MENUS;

export function proposedMenuLeaves(node: ProposedMenuNode | ProposedMenuNode[] = SETUP_MENUS): string[] {
  if (Array.isArray(node)) return node.flatMap((child) => proposedMenuLeaves(child));
  if (!node.children?.length) return [node.title];
  return node.children.flatMap((child) => proposedMenuLeaves(child));
}

/** Linked pages under a proposed tree, with the label the menu shows. */
export function proposedMenuLinks(node: ProposedMenuNode | ProposedMenuNode[]): { key: string; title: string; path: string; group: string }[] {
  const walk = (item: ProposedMenuNode, group: string): { key: string; title: string; path: string; group: string }[] => {
    if (item.path && item.key) return [{ key: item.key, title: item.title, path: item.path, group }];
    return (item.children ?? []).flatMap((child) => walk(child, item.children?.length ? item.title : group));
  };
  return Array.isArray(node) ? node.flatMap((item) => walk(item, item.title)) : walk(node, node.title);
}

export const MENU_LABELS: Record<string, string> = Object.fromEntries(
  [...proposedMenuLinks(ADMINISTRATION_SETTING), ...proposedMenuLinks(COMMON_MASTERS), ...proposedMenuLinks(SETUP_MENUS), ...proposedMenuLinks(BUSINESS_MASTER_MENUS)].map((row) => [row.key, row.title]),
);

const BUSINESS_KEYS = new Set<string>(["shared", "petroleum", "distribution", "ht", "warehousing"]);
const BY_DEST = new Map(DESTINATIONS.map((d) => [d.key, d]));

function previewOf(perms: PermissionsResponse) {
  return perms.groupAdmin || perms.superAdmin;
}

function hasAnyView(perms: PermissionsResponse) {
  if (Object.values(perms.permissions).some((acts) => acts.includes("VIEW"))) return true;
  if (Object.values(perms.branchPermissions).some((screens) => Object.values(screens).some((acts) => acts.includes("VIEW")))) return true;
  return Object.values(perms.branchTypePermissions ?? {}).some((types) => Object.values(types).some((screens) => Object.values(screens).some((acts) => acts.includes("VIEW"))));
}

/** Type ids this user may use in the company. Company-wide access keeps the union; a type grant keeps only those types. */
export function permittedTypeIds(company: Company, perms: PermissionsResponse): Set<string> {
  const companyTypes = new Set(company.types.map((t) => t.typeId));
  if (perms.superAdmin || perms.groupAdmin || company.scopedAll) return companyTypes;
  const typed = perms.branchTypePermissions ?? {};
  const typedIds = new Set<string>();
  for (const branch of company.branches) {
    for (const typeId of Object.keys(typed[branch.id] ?? {})) if (companyTypes.has(typeId)) typedIds.add(typeId);
  }
  if (typedIds.size) return typedIds;
  if (!company.allBranches) {
    const branchTypes = new Set(company.branches.flatMap((b) => b.types).filter((id) => companyTypes.has(id)));
    if (branchTypes.size) return branchTypes;
  }
  return companyTypes;
}

function moduleOn(perms: PermissionsResponse, company: Company, typeId: string, module?: string) {
  if (!module) return true;
  if (!perms.modules.includes(module)) return false;
  const typeModules = perms.businessMenus?.typeModules?.[typeId];
  return !typeModules || typeModules.includes(module);
}

function mappingRows(company: Company, perms: PermissionsResponse) {
  const contract = perms.businessMenus;
  if (!contract || contract.status !== "ready") return [];
  const allowed = permittedTypeIds(company, perms);
  return contract.mappings.filter((row) => allowed.has(row.typeId) && company.types.some((t) => t.typeId === row.typeId) && moduleOn(perms, company, row.typeId, row.module));
}

/** Whether a stable business group key is visible. Titles and translated labels are ignored. */
export function businessGroupVisible(key: string, company: Company, perms: PermissionsResponse, preview = previewOf(perms)): boolean {
  if (!BUSINESS_KEYS.has(key)) return true;
  if (key === "shared") {
    if (preview) return true;
    const godowns = BY_DEST.get("inventory.godowns");
    return !!godowns && mayOpen(perms, godowns.module, godowns);
  }
  if (preview) return true;
  if (!hasAnyView(perms) && !company.scopedAll) return false;
  return mappingRows(company, perms).some((row) => row.group === key);
}

function petroleumSetups(company: Company, perms: PermissionsResponse, preview: boolean) {
  if (preview) return new Set(["fixed", "moving"]);
  const setups = new Set<string>();
  for (const row of mappingRows(company, perms)) {
    if (row.group === "petroleum" && row.setup) setups.add(row.setup);
  }
  return setups;
}

function filterPetroleum(node: ProposedMenuNode, setups: Set<string>, preview: boolean): ProposedMenuNode {
  if (preview || setups.size === 0) return node;
  return {
    ...node,
    children: (node.children ?? []).filter((child) => {
      if (child.key === "petroleum.fixed") return setups.has("fixed");
      if (child.key === "petroleum.moving") return setups.has("moving");
      return true;
    }),
  };
}

/** Business master trees the user may see. Unmapped display-only groups stay in owner preview. */
export function visibleBusinessMenus(menus: ProposedMenuNode[], company: Company, perms: PermissionsResponse, preview = previewOf(perms)): ProposedMenuNode[] {
  const setups = petroleumSetups(company, perms, preview);
  return menus.flatMap((node) => {
    const key = node.key ?? "";
    if (!businessGroupVisible(key, company, perms, preview)) return [];
    if (key === "petroleum") return [filterPetroleum(node, setups, preview)];
    if (key === "shared" && !preview) {
      const children = (node.children ?? []).map((child) => ({
        ...child,
        children: (child.children ?? []).filter((leafNode) => {
          if (!leafNode.path || !leafNode.key) return false;
          const dest = BY_DEST.get(leafNode.key);
          return !!dest && mayOpen(perms, dest.module, dest);
        }),
      })).filter((child) => (child.children ?? []).length > 0);
      return children.length ? [{ ...node, children }] : [];
    }
    return [node];
  });
}

export function businessGroupKey(titleOrKey: string): BusinessGroupKey | null {
  if (BUSINESS_KEYS.has(titleOrKey)) return titleOrKey as BusinessGroupKey;
  return null;
}

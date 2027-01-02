/** Proposed Master Menu for owner review. Most leaves stay display-only. */
export type ProposedMenuNode = {
  title: string;
  /** Existing page path. Linked Proposed items open that page. */
  path?: string;
  /** Destination key used for the same open check as the old menu. */
  key?: string;
  children?: ProposedMenuNode[];
};

const leaf = (title: string): ProposedMenuNode => ({ title });
const link = (title: string, path: string, key: string): ProposedMenuNode => ({ title, path, key });
const group = (title: string, children: ProposedMenuNode[]): ProposedMenuNode => ({ title, children });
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
  ]),
  group("Petroleum Masters", [
    group("Fixed Pump Setup", [
      leaf("Petrol Pump"),
      leaf("Ust Tank"),
      leaf("Calibration"),
      leaf("Dispensers"),
      leaf("Nozzles"),
      leaf("Pump Godown"),
    ]),
    group("Moving Pump Setup", [
      leaf("Tanker Pump"),
      leaf("Tanker Tank"),
      leaf("Tanker Calibration"),
      leaf("Tanker Dispensers"),
      leaf("Tanker Nozzles"),
      leaf("Storange Tanker"),
    ]),
    group("Fuel Tanker Setup", [
      leaf("Tanker Vehicle"),
      leaf("Tanker Reading"),
      leaf("Tanker Totalizer"),
    ]),
    group("Pump Commercial Setup", [
      leaf("Operational Personnel"),
      leaf("MOP / MOR Mapping"),
      leaf("Fleet Card Master"),
      leaf("Pump Income"),
      leaf("Pump Expenses"),
      leaf("15°C Density Chart"),
    ]),
  ]),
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
  ]),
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
  ]),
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
  ]),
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

const BUSINESS_MATCH: Record<string, RegExp> = {
  "Petroleum Masters": /petrol|petroleum|\bpump\b/i,
  "Distribution Masters": /distribut/i,
  "H&T Masters": /h\s*&\s*t|handling/i,
  "Warehousing Masters": /warehous/i,
};

/** Customer menus hide a specific business group unless the company runs that business. Owner preview keeps every group. */
export function businessGroupVisible(title: string, company: { types: { category: string; subCategory: string; type: string }[] }, preview: boolean): boolean {
  if (title === "Shared Master" || preview) return true;
  const match = BUSINESS_MATCH[title];
  if (!match) return true;
  return company.types.some((t) => match.test(`${t.category} ${t.subCategory} ${t.type}`));
}

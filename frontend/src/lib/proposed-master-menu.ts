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
  group("Geographical Masters", [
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
    link("Branch Setting", "admin/branches", "admin.branches"),
    link("Business Module", "admin/modules", "admin.modules"),
  ]),
  group("User Management", [
    link("Roles", "admin/roles", "admin.roles"),
    link("Access Control", "admin/users", "admin.users"),
  ]),
  group("User Permission", [
    leaf("Company-wise Permissions"),
    leaf("Branch-wise Permissions"),
    leaf("Business-wise Permissions"),
    leaf("Module-wise Permissions"),
  ]),
  link("Audit log", "admin/audit", "admin.audit"),
  leaf("Change History"),
  link("Database Backup", "admin/backups", "admin.backups"),
  leaf("Device Registration"),
]);

export const PROPOSED_MASTER_MENU: ProposedMenuNode = group("Setup", [
  group("Common Masters", [
    group("Accounting Masters", [
      leaf("Group Category"),
      leaf("Primary Group"),
      leaf("Sub-Group"),
      leaf("Additional Group"),
      leaf("Child Group"),
      leaf("Duties and Taxes"),
      leaf("Common Ledger"),
      leaf("Cash in Hand"),
      leaf("Bank Accounts"),
      leaf("Virtual Payment Accounts"),
      leaf("Transaction Modes / MOP"),
      leaf("Income Heads"),
      leaf("Expense Heads"),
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
      link("Godowns", "inventory/godowns", "inventory.godowns"),
    ]),
    group("Party Masters", [
      link("Customers", "sales/customers", "sales.customers"),
      link("Suppliers", "purchase/suppliers", "purchase.suppliers"),
      link("Parties", "masters/parties", "masters.parties"),
      link("Group ledgers", "masters/ledgers", "masters.ledgers"),
      leaf("Transporter"),
    ]),
  ]),
  group("Opening & Verification", [
    group("Opening Balance", [
      leaf("Company Opening Balance"),
      leaf("Franchisee Opening Balance"),
      leaf("Customer Opening Balance"),
      leaf("H&T Warehousing Opening Balance"),
    ]),
    group("Opening Stock", [
      leaf("Company Opening Stock"),
      leaf("Franchisee Opening Stock"),
      leaf("Customer Opening Stock"),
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
]);

/** Specific business masters, shown one group at a time on Admin Dashboard. */
export const BUSINESS_MASTER_MENUS: ProposedMenuNode[] = [
  group("Shared Logistics Masters", [
    group("Storage Locations", [leaf("Warehouse"), leaf("Godown"), leaf("Vendor Centre")]),
    group("Transportation", [
      leaf("Vehicle / Truck"),
      leaf("Transporter"),
      leaf("Driver Assignment"),
      leaf("Distance / Route"),
    ]),
    group("Labour Management", [
      leaf("Labour Group"),
      leaf("Labour Method"),
      leaf("Labour Charges"),
      leaf("Labour Rate Agreements"),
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
      leaf("Mobile Fuel Unit"),
      leaf("Delivery Vehicle Mapping"),
      leaf("Mobile Tank Configuration"),
      leaf("Dispenser & Nozzle Mapping"),
      leaf("Meter / Totalizer Configuration"),
      leaf("Calibration"),
      leaf("Tanker Pump"),
      leaf("Tanker Tank"),
      leaf("Tanker Calibration"),
      leaf("Tanker Dispensers"),
      leaf("Tanker Nozzles"),
    ]),
    group("Fuel Tanker Setup", [
      leaf("Tanker Vehicle Mapping"),
      leaf("Tanker Reading"),
      leaf("Tanker Totalizer"),
    ]),
    group("Operational Personnel", [
      leaf("Pump Manager Assignment"),
      leaf("Shift Supervisor Assignment"),
      leaf("DSM Assignment"),
      leaf("Driver / Operator Assignment"),
    ]),
    group("Petroleum Commercial Settings", [
      leaf("Product Rate Master"),
      leaf("MOP of Receipt Configuration"),
      leaf("Fleet Card Master"),
      leaf("Pump Income Mapping"),
      leaf("Pump Expenses Mapping"),
      leaf("Expense Particulars"),
      leaf("15°C Density Chart"),
      leaf("Credit Customer Settings"),
      leaf("Credit Vendor Settings"),
    ]),
  ]),
  group("Distribution Masters", [
    group("Distribution Setup", [
      leaf("Distribution Centre"),
      leaf("Distribution Company Mapping"),
      leaf("Manufacturer Configuration"),
      leaf("Manufacturing Plant"),
    ]),
    group("Party Configuration", [
      leaf("Distribution Party / Dealer"),
      leaf("WMFMS Party"),
      leaf("Company Vendor Mapping"),
      leaf("Other Vendor Mapping"),
    ]),
    group("Additional Settings", [
      leaf("Product Distribution Mapping"),
      leaf("Territory / Area Mapping"),
      leaf("MFMS Configuration"),
      leaf("Dealer Authorization"),
    ]),
  ]),
  group("H&T Masters", [
    group("Rack Point Setup", [
      leaf("Rack Point"),
      leaf("Rack Point Warehouse Mapping"),
      leaf("Rack Point Godown Mapping"),
      leaf("Vendor Centre Mapping"),
    ]),
    group("Transport Configuration", [
      leaf("H&T Transporter"),
      leaf("Local Transporter"),
      leaf("Vehicle Assignment"),
      leaf("Distance Chart"),
    ]),
    group("Labour Configuration", [
      leaf("Labour Group Mapping"),
      leaf("Labour Method Mapping"),
      leaf("Labour Charges Configuration"),
    ]),
    group("Contract & Rate Setup", [
      leaf("Company Contract"),
      leaf("Admin Charges"),
      leaf("Demurrage Charges"),
      leaf("Handling Rate Configuration"),
      leaf("Transportation Rate Configuration"),
    ]),
  ]),
  group("Warehousing Masters", [
    group("Warehouse Setup", [
      leaf("Warehouse Business Mapping"),
      leaf("Godown Mapping"),
      leaf("Vendor Centre Mapping"),
    ]),
    group("Warehousing Party Settings", [leaf("Warehousing Customer"), leaf("Warehousing Vendor")]),
    group("Storage Contract Settings", [
      leaf("Warehousing Contract"),
      leaf("Reserved Storage Rate"),
      leaf("Over & Above Storage Rate"),
      leaf("Storage Capacity Configuration"),
    ]),
    group("Operational Configuration", [
      leaf("Loading Charges"),
      leaf("Unloading Charges"),
      leaf("Labour Rate Mapping"),
      leaf("Gate Pass Configuration"),
    ]),
  ]),
];

export function proposedMenuLeaves(node: ProposedMenuNode = PROPOSED_MASTER_MENU): string[] {
  if (!node.children?.length) return [node.title];
  return node.children.flatMap(proposedMenuLeaves);
}

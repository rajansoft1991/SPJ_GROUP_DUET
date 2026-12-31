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

/** Main-menu Administration Setting: the former Proposed Administration & System Settings tree. */
export const ADMINISTRATION_SETTING: ProposedMenuNode = group("Administration Setting", [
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
  group("Geographical Masters", [
    link("Countries", "masters/ref/countries", "masters.ref.countries"),
    link("States and union territories", "masters/ref/states", "masters.ref.states"),
    link("Districts", "masters/ref/districts", "masters.ref.districts"),
    link("Sub-districts", "masters/ref/sub-districts", "masters.ref.sub-districts"),
    link("Blocks", "masters/ref/blocks", "masters.ref.blocks"),
    link("Towns and cities", "masters/ref/towns", "masters.ref.towns"),
    link("Villages and panchayats", "masters/ref/villages", "masters.ref.villages"),
    link("Police stations", "masters/ref/police-stations", "masters.ref.police-stations"),
    link("Post offices", "masters/ref/post-offices", "masters.ref.post-offices"),
  ]),
  group("System Configuration", [
    leaf("Work Modules"),
    leaf("Module Branch Mapping"),
    leaf("Company Business Mapping"),
    leaf("Device Registration"),
  ]),
  group("User & Access Management", [
    link("Access Control", "admin/users", "admin.users"),
    link("Database Backup", "admin/backups", "admin.backups"),
    link("Roles", "admin/roles", "admin.roles"),
    link("Audit log", "admin/audit", "admin.audit"),
    leaf("Company-wise Permissions"),
    leaf("Branch-wise Permissions"),
    leaf("Business-wise Permissions"),
    leaf("Module-wise Permissions"),
  ]),
]);

export const PROPOSED_MASTER_MENU: ProposedMenuNode = group("Proposed Master Menu", [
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
    group("Party Masters", [
      leaf("Customers"),
      leaf("Suppliers / Vendors"),
      leaf("Company / Manufacturer"),
      leaf("Transporters"),
      leaf("Franchisees"),
      leaf("Other Parties"),
    ]),
    group("Inventory Masters", [
      leaf("Product Unit"),
      leaf("Product Group"),
      leaf("Product Subgroup"),
      leaf("Product / Item"),
      leaf("Product Business Mapping"),
      leaf("Inventory Location Classification"),
    ]),
    group("Human Resource Masters", [
      leaf("Employees"),
      leaf("Departments"),
      leaf("Designations"),
      leaf("Employee Business Assignment"),
      leaf("Employee Branch Assignment"),
    ]),
  ]),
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
      leaf("Petrol Pump / Retail Outlet"),
      leaf("Tanks"),
      leaf("Tank Calibration Chart"),
      leaf("Dispensers"),
      leaf("Nozzles"),
      leaf("Pump Godown Mapping"),
    ]),
    group("Moving Pump / Fuel On Call Setup", [
      leaf("Mobile Fuel Unit"),
      leaf("Delivery Vehicle Mapping"),
      leaf("Mobile Tank Configuration"),
      leaf("Dispenser & Nozzle Mapping"),
      leaf("Meter / Totalizer Configuration"),
      leaf("Calibration"),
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
  group("Master Audit", [
    group("Audit Register", [
      leaf("Master-wise Audit"),
      leaf("Ledger-wise Audit"),
      leaf("User-wise Audit"),
      leaf("Module-wise Audit"),
      leaf("Company-wise Audit"),
      leaf("Branch-wise Audit"),
    ]),
    leaf("Pending Approvals"),
    leaf("Change History"),
    link("Recycle Bin", "admin/recycle-bin", "admin.recycle-bin"),
  ]),
]);

export function proposedMenuLeaves(node: ProposedMenuNode = PROPOSED_MASTER_MENU): string[] {
  if (!node.children?.length) return [node.title];
  return node.children.flatMap(proposedMenuLeaves);
}

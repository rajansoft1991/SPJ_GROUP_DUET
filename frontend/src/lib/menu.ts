/**
 * The single source of navigation. Every page a user can open is defined once here (DESTINATIONS),
 * with a stable key, its route, the resource whose VIEW right shows it and the scope of the data it
 * shows. Every direct "create" entry point is defined once too (ACTIONS_NEW), pointing at the same
 * editor route the page's own Add button opens. The Modules menu (MENU), the Business menu
 * (lib/navigation.ts), the dashboard counts and search are all derived from these tables, so a page
 * never has two definitions and one menu can never open something the other cannot.
 *
 * The menu only shows what the user may open; the server stays authoritative for every action.
 */
import { HANDLING_DESTINATIONS, HANDLING_MASTERS, HANDLING_WORK_GROUPS } from "./menu-handling";
import { PUMP_DESTINATIONS, PUMP_MASTERS, PUMP_WORK_GROUPS } from "./menu-pump";
import { moduleBuilt } from "./modules-build";
import {
  ArrowLeftRight, Banknote, BookOpen, Boxes, Building2, CalendarCheck, CalendarDays, ChartColumn, ClipboardList,
  CreditCard, Database, DatabaseBackup, Factory, FileCheck2, FilePlus2, FileText, FolderTree, Hammer, HandCoins, Handshake, IdCard, Landmark, LayoutDashboard, ListChecks, MapPin, Network, Package, PackageCheck, PackageOpen, Percent, Puzzle, Receipt, Ruler,
  ScrollText, Settings, ShieldCheck, ShoppingBag, ShoppingCart, SlidersHorizontal, Store, Tags, Trash2, Truck, Undo2, UserRound, Users, BriefcaseBusiness,
  Fuel, Target, Wallet, Warehouse, type LucideIcon,
} from "lucide-react";
import { can, moduleEnabled } from "./permissions";
import type { PermissionsResponse } from "./types";

/**
 * The data a page shows, as the server filters it today (stated honestly in the Business menu).
 * - branch: rows follow the working branch; at company level, every branch the user may see.
 *   Never filtered by line of business (type).
 * - company: the whole company, whatever branch is chosen.
 * - company-master: a master owned by this company, shared by its branches and lines of business,
 *   not by other companies (not yet group-wide; see docs/MASTER_REGISTER.md).
 * - group-master: a group master (MASTER-02), one list shared by every company of the group;
 *   viewing needs its VIEW right, changing it needs the right given at the group itself.
 * - group: the whole group of companies (group administrators).
 * - platform: the whole database (super admins).
 */
export type DataScope = "branch" | "company" | "company-master" | "group-master" | "group" | "platform";

export const SCOPE_LABEL: Record<DataScope, string> = {
  branch: "Follows the working branch",
  company: "Whole company",
  "company-master": "This company only",
  "group-master": "Shared by the group's companies",
  group: "Whole group",
  platform: "Whole database",
};

/**
 * Where a new entry is made, from what its form and the server actually do (not from the list it
 * belongs to). Lists follow the working branch (DataScope); an entry may not. A working branch is
 * not always selected (company level, or a branch still to be chosen), so no hint promises one.
 * - branch-type (invoice, bill, quotation, sales order, purchase order). Branch: the working branch
 *   when one is selected and allows the entry; at company level, the user's only allowed branch;
 *   otherwise empty for the user to choose (a working branch that does not allow it is refused
 *   visibly). Type (form-context.ts startType, opscope.ResolveType): the working type when valid at
 *   that branch; else the branch's sole mapped type; else, rule off, the company's primary type is
 *   preselected, and rule enforced, it is left empty to choose. A pending branch or type is never
 *   filled in: the form waits for a deliberate choice. So the user checks both on the form.
 * - branch (receipt, payment, journal, stock transfer, stock adjustment): the same branch start,
 *   and no business type is recorded.
 * - source (credit note, debit note, goods receipt): takes the branch and business type of the
 *   invoice, bill or order it is made against, whatever the working context.
 * - cash-session (POS sale): the store of the cashier's own open cash session. A selected working
 *   branch filters which open sessions are offered (the counter query sends X-Branch-ID; pos/sales.go
 *   counter); the session supplies the posted store. No business type is recorded.
 */
export type EntryScope = "branch-type" | "branch" | "source" | "cash-session";

/** Short label shown beside a new-entry shortcut. */
export const ENTRY_LABEL: Record<EntryScope, string> = {
  "branch-type": "Branch and line of business",
  branch: "Branch only",
  source: "From its source document",
  "cash-session": "Your cash session's store",
};

/** Where the entry is made, in a line or two: horizontal menu, sidebar and search (screen readers too). */
export const ENTRY_HINT: Record<EntryScope, string> = {
  "branch-type": "Check the branch and business type on the form. A type may be preselected.",
  branch: "Check the branch on the form; it may be preselected. No business type is recorded.",
  source: "Takes the branch and business type of the invoice, bill or order it is made against.",
  "cash-session": "Uses your open cash session's store. A selected branch filters available sessions. No business type is recorded.",
};

/** Where a page sits in the Business menu (sections are built in lib/navigation.ts). */
export type BusinessSection = "vouchers" | "orders" | "registers" | "people" | "compliance" | "reports" | "masters" | "party" | "admin" | "group";

export type MenuItem = {
  /** Stable key, never reused for another page (menus, search and tests use it). */
  key: string;
  title: string;
  /** Path below /c/{companyId}/ */
  path: string;
  /** Resource whose VIEW permission shows the item (CREATE for a create entry point). */
  resource: string;
  icon: LucideIcon;
  description: string;
  /** Shown only to group administrators. */
  groupOnly?: boolean;
  /** Shown only to super admins. */
  superAdminOnly?: boolean;
  /** What the rows cover. */
  scope: DataScope;
  /**
   * Master Dashboard only: VIEW on any one of these group-master screens shows the item, instead of
   * VIEW on `resource` alone. The dashboard itself lists only the masters the user may view.
   */
  anyMaster?: readonly string[];
  /** A direct create entry point (opens the same editor as the page's own Add button). */
  create?: boolean;
  /** For a create entry point: where the new entry is made (may differ from the list's scope). */
  entry?: EntryScope;
  /** New-entry shortcuts shown as + beside this list. The list itself stays one menu row. */
  creates?: { key: string; title: string; path: string; entry: EntryScope }[];
};

/**
 * Sidebar sections. A section is a heading only: it never grants access or changes data. Ids are
 * stable and separate from the shown label, so two sections may share a label and a group can be
 * moved without breaking React keys. Shown in this order; a section with no groups is left out.
 */
export type SectionId = "daily" | "operations" | "modules" | "insights" | "setup" | "organisation" | "system";

export const NAV_SECTIONS: { id: SectionId; label: string }[] = [
  { id: "daily", label: "Daily work" },
  // Business operations: a plug-in business module's vouchers and reports, by the kind of work.
  // Empty, and so not shown, in a Common-only build or with no business module on.
  { id: "operations", label: "Business operations" },
  { id: "modules", label: "Modules" },
  { id: "insights", label: "Insights" },
  { id: "setup", label: "Setup" },
  { id: "organisation", label: "Organisation" },
  { id: "system", label: "System" },
];

export type MenuGroup = {
  key: string;
  title: string;
  module: string;
  icon: LucideIcon;
  items: MenuItem[];
  /** Stable id of the sidebar section the group sits under (a heading only, never a right). */
  sectionId: SectionId;
  /** One line on what the group's rows cover (Business menu). */
  note?: string;
};

export const DASHBOARD = { title: "Dashboard", path: "dashboard", icon: LayoutDashboard };
export const OPERATIONS_HOME = { title: "Business Dashboard", path: "operations", icon: BriefcaseBusiness };
export const ADMIN_HOME = { title: "Admin Dashboard", path: "admin", icon: Settings };
export const MASTER_HOME = { title: "Master Dashboard", path: "masters", icon: Database };

/** Where the page is listed: Master Dashboard, Business Operations, or Admin Dashboard. */
export type MenuArea = "masters" | "operations" | "admin";

/** `work` names the Business operations group of a plug-in business module's page (menu-pump.ts). */
export type Destination = Omit<MenuItem, "create"> & { module: string; business: BusinessSection; area: MenuArea; place?: "party" | "edocuments"; work?: string };

const d = (module: string, business: BusinessSection, scope: DataScope, x: Omit<MenuItem, "scope" | "create"> & { area?: MenuArea; place?: "party" | "edocuments" }): Destination => ({
  ...x, module, business, scope, area: x.area ?? "operations",
});

/**
 * Every group-master screen (Units of measure and the UM-01 product masters). VIEW on any one opens
 * the Master Dashboard; it is used for that item only and grants nothing.
 */
export const GROUP_MASTER_RESOURCES = [
  "master.uom", "master.product_group", "master.product_sub_group", "master.product_category", "master.manufacturer", "master.packing_size", "master.product", "master.party",
  "master.geography", "master.reference", "master.brand", "master.tax_reference", "master.people", "master.ledger",
] as const;

/** Every page, once. Order inside a module is the Modules menu order. */
const ALL_DESTINATIONS: Destination[] = [
  // Sales
  d("sales", "orders", "branch", { key: "sales.quotations", title: "Quotations", path: "sales/quotations", resource: "sales.quotation", icon: FileText, description: "Price offers sent to customers." }),
  d("sales", "orders", "branch", { key: "sales.orders", title: "Sales orders", path: "sales/orders", resource: "sales.order", icon: ClipboardList, description: "Confirmed customer orders to deliver." }),
  d("sales", "registers", "branch", { key: "sales.invoices", title: "Sales invoices", path: "sales/invoices", resource: "sales.invoice", icon: Receipt, description: "Tax invoices raised to customers." }),
  d("sales", "registers", "branch", { key: "sales.challans", title: "Delivery challans", path: "sales/delivery-challans", resource: "sales.invoice", icon: Truck, description: "Goods sent before the bill; the invoice made from it does not move stock again." }),
  d("sales", "registers", "branch", { key: "sales.credit-notes", title: "Credit notes", path: "sales/credit-notes", resource: "sales.credit_note", icon: Undo2, description: "Sales returns and price cuts after an invoice." }),
  d("sales", "reports", "branch", { key: "sales.einvoices", title: "E-invoices", path: "sales/einvoices", resource: "sales.invoice", icon: FileCheck2, place: "edocuments", description: "IRNs from the GST portal for B2B invoices and credit notes." }),
  d("sales", "reports", "branch", { key: "sales.ewaybills", title: "E-way bills", path: "sales/ewaybills", resource: "sales.invoice", icon: Truck, place: "edocuments", description: "E-way bills for invoices and stock transfers that move goods." }),
  d("sales", "party", "company-master", { key: "sales.customers", title: "Customers", path: "sales/customers", resource: "sales.customer", icon: Users, area: "masters", place: "party", description: "Customer master with credit terms." }),
  // Purchase
  d("purchase", "orders", "branch", { key: "purchase.orders", title: "Purchase orders", path: "purchase/orders", resource: "purchase.order", icon: ClipboardList, description: "Orders placed with suppliers." }),
  d("purchase", "orders", "branch", { key: "purchase.receipts", title: "Goods receipts", path: "purchase/receipts", resource: "purchase.goods_receipt", icon: PackageCheck, description: "Goods received against purchase orders." }),
  d("purchase", "registers", "branch", { key: "purchase.bills", title: "Purchase bills", path: "purchase/bills", resource: "purchase.bill", icon: Receipt, description: "Supplier bills to book and pay." }),
  d("purchase", "registers", "branch", { key: "purchase.debit-notes", title: "Debit notes", path: "purchase/debit-notes", resource: "purchase.debit_note", icon: Undo2, description: "Purchase returns and price cuts after a bill." }),
  d("purchase", "party", "company-master", { key: "purchase.suppliers", title: "Suppliers", path: "purchase/suppliers", resource: "purchase.supplier", icon: Truck, area: "masters", place: "party", description: "Supplier master with payment terms." }),
  // Inventory
  d("inventory", "masters", "company-master", { key: "inventory.items", title: "Items", path: "inventory/items", resource: "inventory.item", icon: Boxes, area: "masters", description: "Products, materials and services." }),
  d("inventory", "masters", "company-master", { key: "inventory.godowns", title: "Godowns", path: "inventory/godowns", resource: "inventory.godown", icon: Warehouse, area: "masters", description: "Storage places and bins inside a branch." }),
  d("inventory", "registers", "branch", { key: "inventory.transfers", title: "Stock transfers", path: "inventory/transfers", resource: "inventory.stock_transfer", icon: ArrowLeftRight, description: "Move stock between branches and warehouses." }),
  d("inventory", "registers", "branch", { key: "inventory.adjustments", title: "Stock adjustments", path: "inventory/adjustments", resource: "inventory.stock_adjustment", icon: SlidersHorizontal, description: "Correct stock after counts or damage." }),
  d("inventory", "registers", "branch", { key: "inventory.packs", title: "Open or count packs", path: "inventory/packs", resource: "inventory.stock_adjustment", icon: PackageOpen, description: "Open whole packs into loose stock, or count loose stock into packs." }),
  d("inventory", "registers", "branch", { key: "inventory.godown-transfers", title: "Godown transfers", path: "inventory/godown-transfers", resource: "inventory.stock_transfer", icon: ArrowLeftRight, description: "Move goods between two godowns of one branch." }),
  d("inventory", "registers", "branch", { key: "inventory.godown-stock", title: "Godown stock", path: "inventory/godown-stock", resource: "inventory.stock_ledger", icon: Warehouse, description: "Each item's stock at a branch by godown." }),
  d("inventory", "registers", "branch", { key: "inventory.ledger", title: "Stock ledger", path: "inventory/ledger", resource: "inventory.stock_ledger", icon: BookOpen, description: "Every stock movement by item and location." }),
  // Manufacturing
  d("manufacturing", "masters", "company-master", { key: "manufacturing.boms", title: "Bills of materials", path: "manufacturing/boms", resource: "manufacturing.bom", icon: ListChecks, area: "masters", description: "Components and quantities for each product." }),
  d("manufacturing", "orders", "branch", { key: "manufacturing.production", title: "Production orders", path: "manufacturing/production", resource: "manufacturing.production_order", icon: Hammer, description: "Plan and record production runs." }),
  // Point of sale
  d("pos", "registers", "branch", { key: "pos.sales", title: "POS sales", path: "pos/sales", resource: "pos.sale", icon: CreditCard, description: "Counter sales at stores." }),
  d("pos", "registers", "branch", { key: "pos.returns", title: "Counter returns", path: "pos/returns", resource: "pos.sale", icon: Undo2, description: "Goods taken back at the counter, with the money paid back." }),
  d("pos", "orders", "branch", { key: "pos.sessions", title: "Cash sessions", path: "pos/sessions", resource: "pos.session", icon: Wallet, description: "Open and close cash drawers." }),
  // Fuel station (Duet D3, plug-in module): left out of a build without it, code and all, because
  // next.config.ts inlines NEXT_PUBLIC_SPJ_MODULE_PUMP and the dead branch is dropped.
  ...(process.env.NEXT_PUBLIC_SPJ_MODULE_PUMP === "0" ? [] : [
    ...PUMP_DESTINATIONS.map(([business, work, x]) => ({ ...d("pump", business, "branch", { ...x, area: business === "masters" ? "masters" as const : "operations" as const }), ...(work ? { work } : {}) })),
  ]),
  // Handling & Transporting, H&T (local demo, plug-in module), the same way.
  ...(process.env.NEXT_PUBLIC_SPJ_MODULE_HANDLING !== "1" ? [] : [
    ...HANDLING_DESTINATIONS.map(([business, work, x]) => ({ ...d("handling", business, "branch", { ...x, area: business === "masters" ? "masters" as const : "operations" as const }), ...(work ? { work } : {}) })),
  ]),
  // Finance
  d("finance", "registers", "branch", { key: "finance.journals", title: "Journal entries", path: "finance/journals", resource: "finance.journal", icon: BookOpen, description: "Manual and system postings to the ledger." }),
  d("finance", "registers", "branch", { key: "finance.daybook", title: "Day Book", path: "finance/day-book", resource: "finance.journal", icon: BookOpen, description: "Every voucher posted on a day or over a period, day by day." }),
  d("finance", "masters", "company-master", { key: "finance.accounts", title: "Chart of accounts", path: "finance/accounts", resource: "finance.account", icon: ListChecks, area: "masters", description: "Ledger accounts and groups." }),
  d("finance", "masters", "company-master", { key: "finance.cost-centres", title: "Cost centres", path: "finance/cost-centres", resource: "finance.cost_centre", icon: Target, area: "masters", description: "Where income and costs are tracked inside the company." }),
  d("finance", "masters", "company", { key: "finance.years", title: "Financial years", path: "finance/years", resource: "finance.period", icon: CalendarDays, area: "masters", description: "Start any financial year from 2008 for this company. Close a year when it has ended." }),
  d("finance", "registers", "branch", { key: "finance.payments", title: "Payments and receipts", path: "finance/payments", resource: "finance.payment", icon: Banknote, description: "Money paid out and received." }),
  d("finance", "registers", "branch", { key: "finance.tds", title: "TDS register", path: "finance/tds", resource: "finance.payment", icon: Percent, description: "Tax deducted on payments to suppliers, by section." }),
  d("finance", "compliance", "company", { key: "finance.bank", title: "Bank reconciliation", path: "finance/bank", resource: "finance.bank", icon: Landmark, description: "Match bank statements to the books." }),
  d("finance", "compliance", "company", { key: "finance.closing", title: "Year-end closing", path: "finance/closing", resource: "finance.period", icon: CalendarCheck, description: "Close a financial year and lock its books." }),
  // HR
  d("hr", "masters", "branch", { key: "hr.employees", title: "Employees", path: "hr/employees", resource: "hr.employee", icon: IdCard, area: "masters", description: "Employee records, statutory numbers and pay." }),
  d("hr", "people", "branch", { key: "hr.attendance", title: "Attendance", path: "hr/attendance", resource: "hr.attendance", icon: CalendarCheck, description: "Daily attendance and the month at a glance." }),
  d("hr", "people", "branch", { key: "hr.leave", title: "Leave", path: "hr/leave", resource: "hr.leave", icon: CalendarDays, description: "Leave requests and balances." }),
  // Payroll
  d("payroll", "people", "branch", { key: "payroll.runs", title: "Payroll runs", path: "payroll/runs", resource: "payroll.run", icon: Banknote, description: "Monthly salary processing." }),
  d("payroll", "people", "branch", { key: "payroll.payslips", title: "Payslips", path: "payroll/payslips", resource: "payroll.payslip", icon: FileText, description: "Payslips for each employee and month." }),
  d("payroll", "masters", "company", { key: "payroll.settings", title: "Payroll rules", path: "payroll/settings", resource: "payroll.run", icon: SlidersHorizontal, area: "masters", description: "PF, ESI and professional tax rates." }),
  // Reports
  d("reports", "reports", "branch", { key: "reports.sales", title: "Sales reports", path: "reports/sales", resource: "reports.sales", icon: ChartColumn, description: "Sales by customer, item, branch and type of business." }),
  d("reports", "reports", "branch", { key: "reports.purchase", title: "Purchase reports", path: "reports/purchase", resource: "reports.purchase", icon: ChartColumn, description: "Purchases by supplier and item." }),
  d("reports", "reports", "branch", { key: "reports.receivable-ageing", title: "Receivable ageing", path: "reports/receivable-ageing", resource: "reports.sales", icon: ChartColumn, description: "What customers owe, by days overdue from the due date." }),
  d("reports", "reports", "branch", { key: "reports.payable-ageing", title: "Payable ageing", path: "reports/payable-ageing", resource: "reports.purchase", icon: ChartColumn, description: "What is owed to suppliers, by days overdue from the due date." }),
  d("reports", "reports", "branch", { key: "reports.mis", title: "MIS by month", path: "reports/mis", resource: "reports.sales", icon: ChartColumn, description: "Sales and purchases by month and the spread between them." }),
  d("reports", "reports", "branch", { key: "reports.inventory", title: "Inventory reports", path: "reports/inventory", resource: "reports.inventory", icon: Warehouse, description: "Stock levels, ageing and valuation." }),
  d("reports", "reports", "branch", { key: "reports.finance", title: "Financial statements", path: "reports/finance", resource: "reports.finance", icon: ScrollText, description: "Trial balance, profit and loss, balance sheet." }),
  d("reports", "reports", "branch", { key: "reports.gst", title: "GST returns", path: "reports/gst", resource: "reports.gst", icon: Receipt, description: "GSTR-1 and GSTR-3B for a month." }),
  d("reports", "reports", "group", { key: "reports.consolidated", title: "Consolidated report", path: "reports/consolidated", resource: "reports.sales", icon: ChartColumn, description: "Several companies, branches and lines of business at once (view 10, reports only)." }),
  // Group masters (MASTER-02): one list for every company of the group. No one holds these rights
  // until they are given; changing a list needs the right given at the group itself.
  d("admin", "masters", "group-master", { key: "masters.dashboard", title: "Master Dashboard", path: "masters", resource: "master.uom", anyMaster: GROUP_MASTER_RESOURCES, icon: Database, area: "masters", description: "The group's shared masters, with what each holds and what you may change." }),
  d("admin", "masters", "group-master", { key: "masters.units", title: "Units of measure", path: "masters/units", resource: "master.uom", icon: Ruler, area: "masters", description: "Units such as NOS, KGS and LTR, one list for every company of the group." }),
  d("admin", "masters", "group-master", { key: "masters.product-groups", title: "Product groups", path: "masters/product-groups", resource: "master.product_group", icon: FolderTree, area: "masters", description: "How products are grouped, one list for every company of the group." }),
  d("admin", "masters", "group-master", { key: "masters.product-sub-groups", title: "Product sub-groups", path: "masters/product-sub-groups", resource: "master.product_sub_group", icon: FolderTree, area: "masters", description: "Sub-groups, each under one product group." }),
  d("admin", "masters", "group-master", { key: "masters.product-categories", title: "Product categories", path: "masters/product-categories", resource: "master.product_category", icon: Tags, area: "masters", description: "Product categories, separate from product groups." }),
  d("admin", "masters", "group-master", { key: "masters.manufacturers", title: "Manufacturers", path: "masters/manufacturers", resource: "master.manufacturer", icon: Factory, area: "masters", description: "Who makes the goods: a directory, not a customer or supplier." }),
  d("admin", "masters", "group-master", { key: "masters.packing-sizes", title: "Packing sizes", path: "masters/packing-sizes", resource: "master.packing_size", icon: PackageOpen, area: "masters", description: "Named packs such as a 50 KGS bag, in the group's units." }),
  d("admin", "masters", "group-master", { key: "masters.products", title: "Products", path: "masters/products", resource: "master.product", icon: Package, area: "masters", description: "One product list for the group: name, HSN, GST and unit set once, linked to each company's items." }),
  d("admin", "party", "group-master", { key: "masters.parties", title: "Parties", path: "masters/parties", resource: "master.party", icon: Handshake, area: "masters", place: "party", description: "One record per business for the group: legal name, PAN and GST registrations, approved by a master approver." }),
  d("admin", "party", "group-master", { key: "masters.ledgers", title: "Group ledgers", path: "masters/ledgers", resource: "master.ledger", icon: BookOpen, area: "masters", place: "party", description: "Common and optional income and expense ledgers for the group, narrowed by each company." }),
  // Geography and the other shared reference lists. VIEW on the list opens it; the dashboard card uses the same right.
  d("admin", "masters", "group-master", { key: "masters.geography-import", title: "India geography import", path: "masters/geography-import", resource: "master.geography", icon: MapPin, area: "masters", description: "Preview and apply the India geography package." }),
  d("admin", "masters", "group-master", { key: "masters.ref.countries", title: "Countries", path: "masters/ref/countries", resource: "master.geography", icon: MapPin, area: "masters", description: "Countries, by their two-letter code." }),
  d("admin", "masters", "group-master", { key: "masters.ref.states", title: "States and union territories", path: "masters/ref/states", resource: "master.geography", icon: MapPin, area: "masters", description: "States and union territories under their country." }),
  d("admin", "masters", "group-master", { key: "masters.ref.districts", title: "Districts", path: "masters/ref/districts", resource: "master.geography", icon: MapPin, area: "masters", description: "Districts under their state." }),
  d("admin", "masters", "group-master", { key: "masters.ref.sub-districts", title: "Sub-districts", path: "masters/ref/sub-districts", resource: "master.geography", icon: MapPin, area: "masters", description: "Sub-districts under their district." }),
  d("admin", "masters", "group-master", { key: "masters.ref.blocks", title: "Blocks", path: "masters/ref/blocks", resource: "master.geography", icon: MapPin, area: "masters", description: "Rural development blocks under their district." }),
  d("admin", "masters", "group-master", { key: "masters.ref.towns", title: "Towns and cities", path: "masters/ref/towns", resource: "master.geography", icon: MapPin, area: "masters", description: "Towns and cities under their district." }),
  d("admin", "masters", "group-master", { key: "masters.ref.villages", title: "Villages and panchayats", path: "masters/ref/villages", resource: "master.geography", icon: MapPin, area: "masters", description: "Villages and panchayats under their block." }),
  d("admin", "masters", "group-master", { key: "masters.ref.police-stations", title: "Police stations", path: "masters/ref/police-stations", resource: "master.geography", icon: MapPin, area: "masters", description: "Police stations under their district." }),
  d("admin", "masters", "group-master", { key: "masters.ref.post-offices", title: "Post offices", path: "masters/ref/post-offices", resource: "master.geography", icon: MapPin, area: "masters", description: "Post offices with their PIN." }),
  d("admin", "masters", "group-master", { key: "masters.ref.payment-modes", title: "Payment modes", path: "masters/ref/payment-modes", resource: "master.reference", icon: Database, area: "masters", description: "How money is paid or received." }),
  d("admin", "masters", "group-master", { key: "masters.ref.adjustment-reasons", title: "Adjustment reasons", path: "masters/ref/adjustment-reasons", resource: "master.reference", icon: Database, area: "masters", description: "Reasons for stock adjustments, notes and write-offs." }),
  d("admin", "masters", "group-master", { key: "masters.ref.banks", title: "Banks", path: "masters/ref/banks", resource: "master.reference", icon: Landmark, area: "masters", description: "The bank directory." }),
  d("admin", "masters", "group-master", { key: "masters.ref.bank-branches", title: "Bank branches (IFSC)", path: "masters/ref/bank-branches", resource: "master.reference", icon: Landmark, area: "masters", description: "Bank branches by IFSC." }),
  d("admin", "masters", "group-master", { key: "masters.ref.brands", title: "Brands", path: "masters/ref/brands", resource: "master.brand", icon: Tags, area: "masters", description: "Brand names products are sold under." }),
  d("admin", "masters", "group-master", { key: "masters.ref.hsn-sac", title: "HSN and SAC codes", path: "masters/ref/hsn-sac", resource: "master.tax_reference", icon: Percent, area: "masters", description: "Goods and services codes." }),
  d("admin", "masters", "group-master", { key: "masters.ref.tds-sections", title: "TDS sections", path: "masters/ref/tds-sections", resource: "master.tax_reference", icon: Percent, area: "masters", description: "Income Tax TDS sections." }),
  d("admin", "masters", "group-master", { key: "masters.ref.tcs-sections", title: "TCS sections", path: "masters/ref/tcs-sections", resource: "master.tax_reference", icon: Percent, area: "masters", description: "Income Tax TCS sections." }),
  d("admin", "masters", "group-master", { key: "masters.ref.departments", title: "Departments", path: "masters/ref/departments", resource: "master.people", icon: Users, area: "masters", description: "Departments of the group." }),
  d("admin", "masters", "group-master", { key: "masters.ref.designations", title: "Designations", path: "masters/ref/designations", resource: "master.people", icon: Users, area: "masters", description: "Designations of the group." }),
  // Group Business (group administrators)
  d("admin", "group", "group", { key: "group.group", title: "Group Company", path: "admin/group", resource: "admin.company", icon: Network, groupOnly: true, area: "admin", description: "The group's name and the whole tree from categories down to branches." }),
  d("admin", "group", "group", { key: "group.categories", title: "Business Category", path: "admin/business-categories", resource: "admin.company", icon: FolderTree, groupOnly: true, area: "admin", description: "Top level such as Trading or Services, with default modules." }),
  d("admin", "group", "group", { key: "group.sub-categories", title: "Business Sub-Category", path: "admin/sub-categories", resource: "admin.company", icon: FolderTree, groupOnly: true, area: "admin", description: "Second level inside a business category." }),
  d("admin", "group", "group", { key: "group.types", title: "Type of Business", path: "admin/business-types", resource: "admin.company", icon: Tags, groupOnly: true, area: "admin", description: "Third level, such as Fixed Pump or Wholesale." }),
  d("admin", "group", "group", { key: "group.companies", title: "Company", path: "admin/group-companies", resource: "admin.company", icon: Building2, groupOnly: true, area: "admin", description: "Companies of the group, their types of business and locations." }),
  d("admin", "group", "group", { key: "group.branches", title: "Branch Location", path: "admin/group-branches", resource: "admin.company", icon: MapPin, groupOnly: true, area: "admin", description: "Branch locations of the companies, each kept by its own company." }),
  // Administration (company-wide rights only)
  d("admin", "admin", "company", { key: "admin.dashboard", title: "Admin Dashboard", path: "admin", resource: "admin.company", icon: Settings, area: "admin", description: "Organisation setup, users, roles, audit, backup and module control." }),
  d("admin", "admin", "company", { key: "admin.modules", title: "Business Modules", path: "admin/modules", resource: "admin.company", icon: LayoutDashboard, area: "admin", description: "Install, switch on or off, or remove a business module. A switch grants no right." }),
  d("admin", "admin", "company", { key: "admin.company", title: "Company settings", path: "admin/company", resource: "admin.company", icon: Building2, area: "admin", description: "Legal details, numbering and defaults." }),
  d("admin", "admin", "company", { key: "admin.branches", title: "This company's branches", path: "admin/branches", resource: "admin.branch", icon: MapPin, area: "admin", description: "Branches, plants, warehouses and stores." }),
  d("admin", "admin", "company", { key: "admin.users", title: "Users and access", path: "admin/users", resource: "admin.user", icon: Users, area: "admin", description: "Who can sign in, and their grants here." }),
  d("admin", "admin", "company", { key: "admin.roles", title: "Roles", path: "admin/roles", resource: "admin.role", icon: ShieldCheck, area: "admin", description: "Bundles of permissions given to users." }),
  d("admin", "admin", "company", { key: "admin.audit", title: "Audit log", path: "admin/audit", resource: "admin.audit", icon: ScrollText, area: "admin", description: "Who did what, and when." }),
  d("admin", "admin", "company", { key: "admin.recycle-bin", title: "Recycle Bin", path: "admin/recycle-bin", resource: "admin.recycle_bin", icon: Trash2, area: "admin", description: "Deleted vouchers and closed masters, ready to restore." }),
  d("admin", "admin", "platform", { key: "admin.backups", title: "Database Backup", path: "admin/backups", resource: "admin.company", icon: DatabaseBackup, superAdminOnly: true, area: "admin", description: "Make, download and restore backups of the whole database." }),
  d("admin", "admin", "company", { key: "admin.business-modules", title: "Business module branches", path: "admin/business-modules", resource: "admin.company", icon: Puzzle, area: "admin", description: "Switch an installed business module, such as the Fuel station, on at branches, and remove one with a checked backup." }),
];

/** The pages this build carries: a plug-in module not built (lib/modules-build.ts) has none. */
export const DESTINATIONS: Destination[] = ALL_DESTINATIONS.filter((x) => moduleBuilt(x.module));

/**
 * Direct create entry points: each opens exactly the editor route that its page's own Add button
 * opens (same form, validation, numbering and API). Shown when the user may CREATE there.
 */
export type CreateAction = MenuItem & { create: true; entry: EntryScope; module: string; business: BusinessSection; /** Key of the page it belongs to. */ of: string };

const n = (of: string, entry: EntryScope, x: Pick<MenuItem, "key" | "title" | "path" | "description"> & { icon?: LucideIcon; business?: BusinessSection }): CreateAction => {
  const page = DESTINATIONS.find((p) => p.key === of);
  if (!page) throw new Error(`menu: no page ${of}`);
  return {
    ...x, icon: x.icon ?? FilePlus2, resource: page.resource, scope: page.scope, module: page.module,
    business: x.business ?? "vouchers", of, create: true, entry,
  };
};

/** In the Business menu's order: the most frequent first. */
export const ACTIONS_NEW: CreateAction[] = [
  n("sales.invoices", "branch-type", { key: "new.sales-invoice", title: "Sales invoice", path: "sales/invoices/new", icon: Receipt, description: "New tax invoice (the same form as Sales invoices › New)." }),
  n("purchase.bills", "branch-type", { key: "new.purchase-bill", title: "Purchase bill", path: "purchase/bills/new", icon: Receipt, description: "New supplier bill (the same form as Purchase bills › New)." }),
  n("finance.payments", "branch", { key: "new.receipt", title: "Receipt", path: "finance/payments/new?kind=receipt", icon: HandCoins, description: "Money received (the same form as Payments and receipts › Record a receipt)." }),
  n("finance.payments", "branch", { key: "new.payment", title: "Payment", path: "finance/payments/new?kind=payment", icon: Banknote, description: "Money paid (the same form as Payments and receipts › Pay a supplier)." }),
  n("finance.journals", "branch", { key: "new.journal", title: "Journal", path: "finance/journals/new", icon: BookOpen, description: "New journal entry (the same form as Journal entries › New)." }),
  n("finance.journals", "branch", { key: "new.contra", title: "Contra", path: "finance/journals/new?type=contra", icon: ArrowLeftRight, description: "Cash deposited, cash withdrawn or a transfer between bank accounts (the same form as Journal entries › New contra)." }),
  n("finance.journals", "branch", { key: "new.refund", title: "Refund", path: "finance/journals/new?type=refund", icon: Undo2, description: "Money paid back to a customer or received back from a supplier (the same form as Journal entries › New refund)." }),
  n("inventory.transfers", "branch", { key: "new.stock-transfer", title: "Stock transfer", path: "inventory/transfers/new", icon: ArrowLeftRight, description: "Move stock from the working branch to another branch (the same form as Stock transfers › New)." }),
  n("inventory.adjustments", "branch", { key: "new.stock-adjustment", title: "Stock adjustment", path: "inventory/adjustments/new", icon: SlidersHorizontal, description: "Correct stock (the same form as Stock adjustments › New)." }),
  n("sales.credit-notes", "source", { key: "new.credit-note", title: "Credit note", path: "sales/credit-notes/new", icon: Undo2, description: "Sales return or price cut (the same form as Credit notes › New)." }),
  n("purchase.debit-notes", "source", { key: "new.debit-note", title: "Debit note", path: "purchase/debit-notes/new", icon: Undo2, description: "Purchase return or price cut (the same form as Debit notes › New)." }),
  n("pos.sales", "cash-session", { key: "new.pos-sale", title: "POS sale", path: "pos/sales/new", icon: Store, description: "Counter sale (the same screen as POS sales › New sale)." }),
  n("sales.quotations", "branch-type", { key: "new.quotation", title: "New quotation", path: "sales/quotations/new", business: "orders", description: "The same form as Quotations › New." }),
  n("sales.orders", "branch-type", { key: "new.sales-order", title: "New sales order", path: "sales/orders/new", business: "orders", description: "The same form as Sales orders › New." }),
  n("purchase.orders", "branch-type", { key: "new.purchase-order", title: "New purchase order", path: "purchase/orders/new", business: "orders", description: "The same form as Purchase orders › New." }),
  n("purchase.receipts", "source", { key: "new.goods-receipt", title: "New goods receipt", path: "purchase/receipts/new", business: "orders", description: "The same form as Goods receipts › New." }),
  n("sales.challans", "branch", { key: "new.delivery-challan", title: "Delivery challan", path: "sales/delivery-challans/new", icon: Truck, description: "New delivery challan (the same form as Delivery challans › New)." }),
  n("inventory.godown-transfers", "branch", { key: "new.godown-transfer", title: "Godown transfer", path: "inventory/godown-transfers/new", icon: ArrowLeftRight, description: "New godown transfer (the same form as Godown transfers › New)." }),
  n("inventory.packs", "branch", { key: "new.pack-conversion", title: "Pack conversion", path: "inventory/packs/new", icon: PackageOpen, description: "Open or count packs (the same form as Open or count packs)." }),
];

/** The Modules menu: module groups in their familiar order (routes and bookmarks unchanged). */
const MODULE_GROUPS: (Omit<MenuGroup, "items"> & { business?: BusinessSection; work?: string })[] = [
  { key: "sales", title: "Sales", module: "sales", icon: ShoppingCart, sectionId: "modules" },
  { key: "purchase", title: "Purchase", module: "purchase", icon: ShoppingBag, sectionId: "modules" },
  { key: "inventory", title: "Inventory", module: "inventory", icon: Package, sectionId: "modules" },
  { key: "reference", title: "Reference lists", module: "admin", icon: MapPin, sectionId: "setup" },
  { key: "manufacturing", title: "Manufacturing", module: "manufacturing", icon: Factory, sectionId: "modules" },
  { key: "pos", title: "Point of sale", module: "pos", icon: Store, sectionId: "modules" },
  { key: "finance", title: "Finance", module: "finance", icon: Landmark, sectionId: "modules" },
  { key: "hr", title: "HR", module: "hr", icon: UserRound, sectionId: "modules" },
  { key: "payroll", title: "Payroll", module: "payroll", icon: Wallet, sectionId: "modules" },
  { key: "reports", title: "Reports", module: "reports", icon: ChartColumn, sectionId: "insights" },
  { key: "party", title: "Party Masters", module: "sales", icon: Users, sectionId: "setup" },
  // Petroleum (plug-in): its work groups under Business operations, its masters under Setup.
  ...(process.env.NEXT_PUBLIC_SPJ_MODULE_PUMP === "0" ? [] : [
    ...PUMP_WORK_GROUPS.map(({ work, key, title, icon, sectionId, note }) => ({ key, title, module: "pump", icon, sectionId, note, work })),
    { key: "pump.masters", title: PUMP_MASTERS.title, module: "pump", icon: Fuel, business: "masters" as const, sectionId: "setup" as const },
  ]),
  ...(process.env.NEXT_PUBLIC_SPJ_MODULE_HANDLING !== "1" ? [] : [
    ...HANDLING_WORK_GROUPS.map(({ work, key, title, icon, sectionId, note }) => ({ key, title, module: "handling", icon, sectionId, note, work })),
    { key: "handling.masters", title: HANDLING_MASTERS.title, module: "handling", icon: HANDLING_WORK_GROUPS[0].icon, business: "masters" as const, sectionId: "setup" as const },
  ]),
  // Group Business sits under the Organisation heading: navigation only, the levels and rights are unchanged.
  { key: "group", title: "Group Business", module: "admin", icon: Network, business: "group", sectionId: "organisation" },
  { key: "admin", title: "Administration", module: "admin", icon: Settings, business: "admin", sectionId: "system" },
];

function strip(x: Destination): MenuItem {
  const { module: _module, business: _business, area: _area, place: _place, work: _work, ...item } = x;
  void _work;
  void _module;
  void _business;
  void _area;
  void _place;
  return item;
}

/** Inventory product masters, in the order they are entered: units first, products last. */
export const INVENTORY_MASTER_KEYS = [
  "masters.units", "masters.product-groups", "masters.product-sub-groups", "masters.product-categories",
  "masters.manufacturers", "masters.packing-sizes", "masters.products",
] as const;

const INVENTORY_MASTER = new Set<string>(INVENTORY_MASTER_KEYS);

/** Geography and the other shared reference lists, in dashboard order. */
export const REFERENCE_MASTER_KEYS = [
  "masters.geography-import",
  "masters.ref.countries", "masters.ref.states", "masters.ref.districts", "masters.ref.sub-districts",
  "masters.ref.blocks", "masters.ref.towns", "masters.ref.villages", "masters.ref.police-stations", "masters.ref.post-offices",
  "masters.ref.payment-modes", "masters.ref.adjustment-reasons", "masters.ref.banks", "masters.ref.bank-branches",
  "masters.ref.brands", "masters.ref.hsn-sac", "masters.ref.tds-sections", "masters.ref.tcs-sections",
  "masters.ref.departments", "masters.ref.designations",
] as const;

const REFERENCE_MASTER = new Set<string>(REFERENCE_MASTER_KEYS);

/** Master Dashboard card order: the same entry sequence, then Parties. */
export const MASTER_CARD_ORDER = ["uom", "product-groups", "product-sub-groups", "product-categories", "manufacturers", "packing-sizes", "products", "parties"] as const;

function inModuleGroup(x: Destination, g: { key: string; module: string; business?: BusinessSection; work?: string }) {
  // A plug-in module with its own work groups (Petroleum): each group holds the pages of its kind of work.
  if (g.work) return x.module === g.module && x.work === g.work;
  if (g.key === "party") return x.place === "party";
  if (g.key === "reports") return x.module === "reports" || x.place === "edocuments";
  if (g.key === "sales" || g.key === "purchase") return x.module === g.key && !x.place;
  if (g.key === "inventory") return x.module === "inventory" || INVENTORY_MASTER.has(x.key);
  if (g.key === "reference") return REFERENCE_MASTER.has(x.key);
  return x.module === g.module && (!g.business || x.business === g.business);
}

const INVENTORY_MENU_ORDER = [...INVENTORY_MASTER_KEYS, "inventory.items", "inventory.godowns", "inventory.transfers", "inventory.adjustments", "inventory.packs", "inventory.godown-transfers", "inventory.godown-stock", "inventory.ledger"];

/** Modules that already have a fixed menu group. A later business module is not in this list. */
export const COMMON_MODULES = ["sales", "purchase", "inventory", "manufacturing", "pos", "finance", "hr", "payroll", "reports", "admin"] as const;

const COMMON_MODULE = new Set<string>(COMMON_MODULES);

/** Plug-in modules whose pages already sit in their own menu groups (Petroleum's work groups and masters). */
const OWN_GROUP_MODULE = new Set<string>(MODULE_GROUPS.map((g) => g.module).filter((m) => !COMMON_MODULE.has(m)));

/**
 * Menu groups for a business module that is not one of the common modules. Each page keeps the
 * area it already declares, so Master, Business and Admin dashboards pick it up from DESTINATIONS.
 */
export function pluginMenuGroups(destinations: Destination[] = DESTINATIONS): MenuGroup[] {
  const byModule = new Map<string, Destination[]>();
  for (const x of destinations) {
    if (COMMON_MODULE.has(x.module) || OWN_GROUP_MODULE.has(x.module)) continue;
    const list = byModule.get(x.module) ?? [];
    list.push(x);
    byModule.set(x.module, list);
  }
  return [...byModule.entries()].map(([module, items]) => ({
    key: `plugin.${module}`,
    title: module.replaceAll("_", " "),
    module,
    icon: Package,
    sectionId: "modules" as const,
    items: items.map(strip),
  }));
}

export const MENU: MenuGroup[] = [...MODULE_GROUPS.filter((g) => moduleBuilt(g.module)).map(({ business, work, ...g }) => {
  const items = DESTINATIONS.filter((x) => inModuleGroup(x, { ...g, business, work }));
  // Reports first, then the E-Documents lists that sit under Reports.
  if (g.key === "reports") items.sort((a, b) => Number(a.place === "edocuments") - Number(b.place === "edocuments"));
  if (g.key === "inventory") items.sort((a, b) => INVENTORY_MENU_ORDER.indexOf(a.key) - INVENTORY_MENU_ORDER.indexOf(b.key));
  if (g.key === "reference") items.sort((a, b) => REFERENCE_MASTER_KEYS.indexOf(a.key as (typeof REFERENCE_MASTER_KEYS)[number]) - REFERENCE_MASTER_KEYS.indexOf(b.key as (typeof REFERENCE_MASTER_KEYS)[number]));
  return { ...g, items: items.map(strip) };
}), ...pluginMenuGroups()];

const BY_KEY = new Map(DESTINATIONS.map((x) => [x.key, x]));

const MASTER_PATHS = ["masters", "sales/customers", "purchase/suppliers", "inventory/items", "inventory/godowns", "manufacturing/boms", "finance/accounts", "finance/cost-centres", "finance/years", "hr/employees", "payroll/settings"];

/** Reporting registers that sit under Business Operations → Reports, with the other reports. */
export const REPORT_REGISTERS = ["finance.daybook", "finance.tds", "inventory.godown-stock", "inventory.ledger"] as const;

const REPORT_HEADING: Record<string, string> = {
  "reports.sales": "Sales",
  "reports.receivable-ageing": "Sales",
  "reports.purchase": "Purchase",
  "reports.payable-ageing": "Purchase",
  "reports.mis": "Purchase",
  "reports.inventory": "Stock",
  "inventory.godown-stock": "Stock",
  "inventory.ledger": "Stock",
  "reports.finance": "Finance",
  "reports.gst": "Finance",
  "finance.daybook": "Finance",
  "finance.tds": "Finance",
  "reports.consolidated": "Other reports",
};

/** Reports headings, including E-Documents, shown once above the first item of that group. */
export function menuHeading(items: MenuItem[], index: number, groupKey?: string): string | null {
  if (groupKey && groupKey !== "reports" && groupKey !== "business.reports") return null;
  const key = items[index]?.key ?? "";
  if (BY_KEY.get(key)?.place === "edocuments") {
    if (index > 0 && BY_KEY.get(items[index - 1].key)?.place === "edocuments") return null;
    return "E-Documents";
  }
  const heading = REPORT_HEADING[key];
  if (!heading) return null;
  if (index > 0 && REPORT_HEADING[items[index - 1].key] === heading) return null;
  return heading;
}

/** The menu a company path belongs to. */
export function areaOfPath(path: string): MenuArea {
  const clean = path.replace(/^\/+/, "").split("?")[0];
  if (clean === "admin" || clean.startsWith("admin/")) return "admin";
  if (MASTER_PATHS.some((p) => clean === p || clean.startsWith(`${p}/`))) return "masters";
  return "operations";
}

/** Admin Dashboard and Master Dashboard do not use the company or financial-year switch. */
export function hidesCompanyYearSwitch(path: string): boolean {
  const area = areaOfPath(path);
  return area === "masters" || area === "admin";
}

/** The Business operations work groups of the plug-in business modules this build carries. */
export const WORK_GROUPS: Omit<MenuGroup, "items">[] = MENU.filter((g) => g.sectionId === "operations").map(({ items: _i, ...g }) => {
  void _i;
  return g;
});

/** Masters of plug-in business modules, for the Master Dashboard (none in a Common-only build). */
export const MODULE_MASTERS: (typeof PUMP_MASTERS)[] = [
  ...(process.env.NEXT_PUBLIC_SPJ_MODULE_PUMP === "0" ? [] : [PUMP_MASTERS]),
  ...(process.env.NEXT_PUBLIC_SPJ_MODULE_HANDLING !== "1" ? [] : [HANDLING_MASTERS]),
];


/** Whether the user may open the page: module on, and VIEW where the rules say. */
export function mayOpen(p: PermissionsResponse, module: string, i: Pick<MenuItem, "key" | "resource" | "groupOnly" | "superAdminOnly" | "anyMaster">): boolean {
  // Party Masters stay on the sales and purchase rights. The dashboard also opens for those rights,
  // so a user who can see customers is not asked for a group-master or administration right.
  if (i.key === "masters.dashboard") {
    const group = moduleEnabled(p, "admin") && !!i.anyMaster?.some((r) => !!p.permissions[r]?.includes("VIEW"));
    const companyMaster = DESTINATIONS.some((d) => d.area === "masters" && d.key !== "masters.dashboard" && d.scope !== "group-master" && mayOpen(p, d.module, d));
    return group || companyMaster;
  }
  if (i.key === "admin.dashboard") {
    return moduleEnabled(p, "admin") && DESTINATIONS.some((d) => d.area === "admin" && d.key !== "admin.dashboard" && mayOpen(p, d.module, d));
  }
  if (!moduleEnabled(p, module)) return false;
  // Administration is company-wide only: a grant limited to one branch never opens it.
  if (i.superAdminOnly) return p.superAdmin;
  if (i.groupOnly) return p.groupAdmin;
  if (module === "admin" && i.anyMaster) return i.anyMaster.some((r) => !!p.permissions[r]?.includes("VIEW"));
  if (module === "admin") return !!p.permissions[i.resource]?.includes("VIEW");
  return can(p, i.resource, "VIEW");
}

function itemModule(i: MenuItem, fallback: string) {
  return BY_KEY.get(i.key)?.module ?? fallback;
}

/** The menu the user may see in this company: enabled modules, items with VIEW. */
export function visibleMenu(p: PermissionsResponse | undefined): MenuGroup[] {
  if (!p) return [];
  return MENU.map((g) => ({ ...g, items: g.items.filter((i) => mayOpen(p, itemModule(i, g.module), i)) })).filter((g) => g.items.length > 0);
}

/** Pages of one area, still grouped as the Modules menu groups them. */
export function visibleAreaMenu(p: PermissionsResponse | undefined, area: MenuArea): MenuGroup[] {
  if (!p) return [];
  return visibleMenu(p)
    .map((g) => ({ ...g, items: g.items.filter((i) => (BY_KEY.get(i.key)?.area ?? "operations") === area) }))
    .filter((g) => g.items.length > 0);
}

export function findMenuItem(path: string): { group: MenuGroup; item: MenuItem } | null {
  for (const group of MENU) {
    const item = group.items.find((i) => i.path === path);
    if (item) return { group, item };
  }
  return null;
}

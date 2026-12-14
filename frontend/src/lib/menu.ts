import {
  ArrowLeftRight, Banknote, BookOpen, Boxes, Building2, CalendarCheck, CalendarDays, ChartColumn, ClipboardList,
  CreditCard, DatabaseBackup, Factory, FileCheck2, FileText, FolderTree, Hammer, IdCard, Landmark, LayoutDashboard, ListChecks, MapPin, Network, Package, PackageCheck, Percent, Receipt,
  ScrollText, Settings, ShieldCheck, ShoppingBag, ShoppingCart, SlidersHorizontal, Store, Tags, Trash2, Truck, Undo2, UserRound, Users,
  Wallet, Warehouse, type LucideIcon,
} from "lucide-react";
import { can, moduleEnabled } from "./permissions";
import type { PermissionsResponse } from "./types";

export type MenuItem = {
  title: string;
  /** Path below /c/{companyId}/ */
  path: string;
  /** Resource whose VIEW permission shows the item. */
  resource: string;
  icon: LucideIcon;
  description: string;
  /** Shown only to group administrators. */
  groupOnly?: boolean;
  /** Shown only to super admins. */
  superAdminOnly?: boolean;
};

export type MenuGroup = {
  key: string;
  title: string;
  module: string;
  icon: LucideIcon;
  items: MenuItem[];
};

export const DASHBOARD = { title: "Dashboard", path: "dashboard", icon: LayoutDashboard };

export const MENU: MenuGroup[] = [
  {
    key: "sales", title: "Sales", module: "sales", icon: ShoppingCart,
    items: [
      { title: "Quotations", path: "sales/quotations", resource: "sales.quotation", icon: FileText, description: "Price offers sent to customers." },
      { title: "Sales orders", path: "sales/orders", resource: "sales.order", icon: ClipboardList, description: "Confirmed customer orders to deliver." },
      { title: "Sales invoices", path: "sales/invoices", resource: "sales.invoice", icon: Receipt, description: "Tax invoices raised to customers." },
      { title: "Credit notes", path: "sales/credit-notes", resource: "sales.credit_note", icon: Undo2, description: "Sales returns and price cuts after an invoice." },
      { title: "E-invoices", path: "sales/einvoices", resource: "sales.invoice", icon: FileCheck2, description: "IRNs from the GST portal for B2B invoices and credit notes." },
      { title: "E-way bills", path: "sales/ewaybills", resource: "sales.invoice", icon: Truck, description: "E-way bills for invoices and stock transfers that move goods." },
      { title: "Customers", path: "sales/customers", resource: "sales.customer", icon: Users, description: "Customer master with credit terms." },
    ],
  },
  {
    key: "purchase", title: "Purchase", module: "purchase", icon: ShoppingBag,
    items: [
      { title: "Purchase orders", path: "purchase/orders", resource: "purchase.order", icon: ClipboardList, description: "Orders placed with suppliers." },
      { title: "Goods receipts", path: "purchase/receipts", resource: "purchase.goods_receipt", icon: PackageCheck, description: "Goods received against purchase orders." },
      { title: "Purchase bills", path: "purchase/bills", resource: "purchase.bill", icon: Receipt, description: "Supplier bills to book and pay." },
      { title: "Debit notes", path: "purchase/debit-notes", resource: "purchase.debit_note", icon: Undo2, description: "Purchase returns and price cuts after a bill." },
      { title: "Suppliers", path: "purchase/suppliers", resource: "purchase.supplier", icon: Truck, description: "Supplier master with payment terms." },
    ],
  },
  {
    key: "inventory", title: "Inventory", module: "inventory", icon: Package,
    items: [
      { title: "Items", path: "inventory/items", resource: "inventory.item", icon: Boxes, description: "Products, materials and services." },
      { title: "Stock transfers", path: "inventory/transfers", resource: "inventory.stock_transfer", icon: ArrowLeftRight, description: "Move stock between branches and warehouses." },
      { title: "Stock adjustments", path: "inventory/adjustments", resource: "inventory.stock_adjustment", icon: SlidersHorizontal, description: "Correct stock after counts or damage." },
      { title: "Stock ledger", path: "inventory/ledger", resource: "inventory.stock_ledger", icon: BookOpen, description: "Every stock movement by item and location." },
    ],
  },
  {
    key: "manufacturing", title: "Manufacturing", module: "manufacturing", icon: Factory,
    items: [
      { title: "Bills of materials", path: "manufacturing/boms", resource: "manufacturing.bom", icon: ListChecks, description: "Components and quantities for each product." },
      { title: "Production orders", path: "manufacturing/production", resource: "manufacturing.production_order", icon: Hammer, description: "Plan and record production runs." },
    ],
  },
  {
    key: "pos", title: "Point of sale", module: "pos", icon: Store,
    items: [
      { title: "POS sales", path: "pos/sales", resource: "pos.sale", icon: CreditCard, description: "Counter sales at stores." },
      { title: "Counter returns", path: "pos/returns", resource: "pos.sale", icon: Undo2, description: "Goods taken back at the counter, with the money paid back." },
      { title: "Cash sessions", path: "pos/sessions", resource: "pos.session", icon: Wallet, description: "Open and close cash drawers." },
    ],
  },
  {
    key: "finance", title: "Finance", module: "finance", icon: Landmark,
    items: [
      { title: "Journal entries", path: "finance/journals", resource: "finance.journal", icon: BookOpen, description: "Manual and system postings to the ledger." },
      { title: "Chart of accounts", path: "finance/accounts", resource: "finance.account", icon: ListChecks, description: "Ledger accounts and groups." },
      { title: "Payments and receipts", path: "finance/payments", resource: "finance.payment", icon: Banknote, description: "Money paid out and received." },
      { title: "TDS register", path: "finance/tds", resource: "finance.payment", icon: Percent, description: "Tax deducted on payments to suppliers, by section." },
      { title: "Bank reconciliation", path: "finance/bank", resource: "finance.bank", icon: Landmark, description: "Match bank statements to the books." },
      { title: "Year-end closing", path: "finance/closing", resource: "finance.period", icon: CalendarCheck, description: "Close a financial year and lock its books." },
    ],
  },
  {
    key: "hr", title: "HR", module: "hr", icon: UserRound,
    items: [
      { title: "Employees", path: "hr/employees", resource: "hr.employee", icon: IdCard, description: "Employee records, statutory numbers and pay." },
      { title: "Attendance", path: "hr/attendance", resource: "hr.attendance", icon: CalendarCheck, description: "Daily attendance and the month at a glance." },
      { title: "Leave", path: "hr/leave", resource: "hr.leave", icon: CalendarDays, description: "Leave requests and balances." },
    ],
  },
  {
    key: "payroll", title: "Payroll", module: "payroll", icon: Wallet,
    items: [
      { title: "Payroll runs", path: "payroll/runs", resource: "payroll.run", icon: Banknote, description: "Monthly salary processing." },
      { title: "Payslips", path: "payroll/payslips", resource: "payroll.payslip", icon: FileText, description: "Payslips for each employee and month." },
      { title: "Payroll rules", path: "payroll/settings", resource: "payroll.run", icon: SlidersHorizontal, description: "PF, ESI and professional tax rates." },
    ],
  },
  {
    key: "reports", title: "Reports", module: "reports", icon: ChartColumn,
    items: [
      { title: "Sales reports", path: "reports/sales", resource: "reports.sales", icon: ChartColumn, description: "Sales by customer, item, branch and type of business." },
      { title: "Purchase reports", path: "reports/purchase", resource: "reports.purchase", icon: ChartColumn, description: "Purchases by supplier and item." },
      { title: "Inventory reports", path: "reports/inventory", resource: "reports.inventory", icon: Warehouse, description: "Stock levels, ageing and valuation." },
      { title: "Financial statements", path: "reports/finance", resource: "reports.finance", icon: ScrollText, description: "Trial balance, profit and loss, balance sheet." },
      { title: "GST returns", path: "reports/gst", resource: "reports.gst", icon: Receipt, description: "GSTR-1 and GSTR-3B for a month." },
    ],
  },
  {
    key: "group", title: "Group Business", module: "admin", icon: Network,
    items: [
      { title: "Group Company", path: "admin/group", resource: "admin.company", icon: Network, groupOnly: true, description: "The group's name and the whole tree from categories down to branches." },
      { title: "Business Category", path: "admin/business-categories", resource: "admin.company", icon: FolderTree, groupOnly: true, description: "Top level such as Trading or Services, with default modules." },
      { title: "Business Sub-Category", path: "admin/sub-categories", resource: "admin.company", icon: FolderTree, groupOnly: true, description: "Second level inside a business category." },
      { title: "Type of Business", path: "admin/business-types", resource: "admin.company", icon: Tags, groupOnly: true, description: "Third level, such as Fixed Pump or Wholesale." },
      { title: "Company", path: "admin/group-companies", resource: "admin.company", icon: Building2, groupOnly: true, description: "Companies of the group, their types of business and locations." },
      { title: "Branch Location", path: "admin/group-branches", resource: "admin.company", icon: MapPin, groupOnly: true, description: "Branches made once for the group and shared by companies." },
    ],
  },
  {
    key: "admin", title: "Administration", module: "admin", icon: Settings,
    items: [
      { title: "Company settings", path: "admin/company", resource: "admin.company", icon: Building2, description: "Legal details, numbering and defaults." },
      { title: "This company's branches", path: "admin/branches", resource: "admin.branch", icon: MapPin, description: "Branches, plants, warehouses and stores." },
      { title: "Users and access", path: "admin/users", resource: "admin.user", icon: Users, description: "Who can sign in, and their grants here." },
      { title: "Roles", path: "admin/roles", resource: "admin.role", icon: ShieldCheck, description: "Bundles of permissions given to users." },
      { title: "Audit log", path: "admin/audit", resource: "admin.audit", icon: ScrollText, description: "Who did what, and when." },
      { title: "Recycle Bin", path: "admin/recycle-bin", resource: "admin.recycle_bin", icon: Trash2, description: "Deleted vouchers and closed masters, ready to restore." },
      { title: "Database Backup", path: "admin/backups", resource: "admin.company", icon: DatabaseBackup, superAdminOnly: true, description: "Make, download and restore backups of the whole database." },
    ],
  },
];

/** The menu the user may see in this company: enabled modules, items with VIEW. */
export function visibleMenu(p: PermissionsResponse | undefined): MenuGroup[] {
  if (!p) return [];
  return MENU.filter((g) => moduleEnabled(p, g.module))
    .map((g) => ({
      ...g,
      // Administration is company-wide only: a grant limited to one branch never opens it.
      items: g.items.filter((i) =>
        i.superAdminOnly ? p.superAdmin : i.groupOnly ? p.groupAdmin : g.module === "admin" ? !!p.permissions[i.resource]?.includes("VIEW") : can(p, i.resource, "VIEW"),
      ),
    }))
    .filter((g) => g.items.length > 0);
}

export function findMenuItem(path: string): { group: MenuGroup; item: MenuItem } | null {
  for (const group of MENU) {
    const item = group.items.find((i) => i.path === path);
    if (item) return { group, item };
  }
  return null;
}

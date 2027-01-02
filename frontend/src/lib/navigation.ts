/**
 * The two interchangeable menus (Business and Modules) and search, all derived from the one table
 * of pages and create entry points in lib/menu.ts. A menu style changes navigation only: it never
 * grants access, changes the working context, the address or an open page.
 */
import { BriefcaseBusiness, ChartColumn, ClipboardList, Database, Factory, FilePlus2, Gavel, Landmark, Package, ScrollText, ShoppingBag, ShoppingCart, Store, Users, type LucideIcon } from "lucide-react";
import { ACTIONS_NEW, COMMON_MODULES, DESTINATIONS, ENTRY_LABEL, GEOGRAPHY_MENU_KEYS, INVENTORY_SETUP_KEYS, MENU, NAV_SECTIONS, PARTY_SETUP_KEYS, PROPOSED_MENU_KEYS, REPORT_REGISTERS, TAX_SETUP_KEYS, BANK_SETUP_KEYS, ACCOUNT_SETUP_KEYS, mayOpen, visibleAreaMenu, visibleMenu, type BusinessSection, type MenuArea, type MenuGroup, type MenuItem, type SectionId } from "./menu";
import { ADMINISTRATION_SETTING, MENU_LABELS, SETUP_MENUS, proposedMenuLinks } from "./proposed-master-menu";
import { resolveType, type OperationalContext } from "./operational-context";
import { can, moduleEnabled } from "./permissions";
import type { Company, PermissionsResponse } from "./types";

/** Former page names, keyed by the stable destination. Search uses these beside the current label. */
export const SEARCH_ALIASES: Record<string, string[]> = {
  "masters.ref.states": ["States and union territories"],
  "masters.ref.villages": ["Villages and panchayats"],
  "admin.users": ["Users and access"],
  "admin.modules": ["Business Modules"],
  "admin.branches": ["This company's branches"],
  "group.companies": ["Company"],
  "masters.ref.payment-modes": ["Payment modes", "MOP Of Receipt"],
  "finance.cost-centres": ["Cost Center", "Cost centres"],
  "masters.ref.bank-branches": ["Bank Ifsc Codes", "Bank branches (IFSC)"],
  "masters.ref.hsn-sac": ["HSN & SAC Codes", "HSN and SAC codes"],
};

const DASHBOARD_HOME = new Set(["masters.dashboard", "admin.dashboard"]);

/** Real pages the user may open, once each. Dashboards, create shortcuts and display-only labels are left out. */
export function authorizedScreenCount(p: PermissionsResponse | undefined): number {
  if (!p) return 0;
  const paths = new Set<string>();
  for (const dest of DESTINATIONS) {
    if (DASHBOARD_HOME.has(dest.key) || dest.path === "dashboard" || dest.path === "operations") continue;
    if (!mayOpen(p, dest.module, dest)) continue;
    paths.add(dest.path);
  }
  return paths.size;
}

/** Enabled modules against the installed common registry, plus any enabled business module. */
export function moduleCount(p: PermissionsResponse | undefined): { enabled: number; available: number } {
  const enabled = p?.modules.length ?? 0;
  const available = new Set<string>([...COMMON_MODULES, ...(p?.modules ?? [])]);
  return { enabled, available: available.size };
}

export type MenuStyle = "business" | "modules";

/** Default for anyone without a saved choice: the familiar module layout (account age is not known safely). */
export const DEFAULT_MENU_STYLE: MenuStyle = "modules";

export const MENU_STYLES: { id: MenuStyle; label: string; hint: string }[] = [
  { id: "business", label: "Business", hint: "Daily work for where you are working: vouchers, registers and reports. Recommended for daily entry work." },
  { id: "modules", label: "Modules", hint: "The familiar Sales, Purchase, Inventory, Finance and other module lists." },
];

type SectionDef = { key: BusinessSection; title: string; icon: LucideIcon; section: SectionId; note: string };

/** Business menu groups, in order, each under a sidebar section (NAV_SECTIONS). */
export const BUSINESS_SECTIONS: SectionDef[] = [
  { key: "vouchers", title: "Vouchers & transactions", icon: FilePlus2, section: "daily", note: "Each opens the module's own form. The label says where the entry is made: branch and line of business, branch only, from its source document, or your cash session's store." },
  { key: "orders", title: "Orders & workflows", icon: ClipboardList, section: "daily", note: "Quotations and orders take a branch and line of business; a goods receipt takes its order's. Lists follow the working branch." },
  { key: "registers", title: "Registers", icon: ScrollText, section: "daily", note: "Rows follow the working branch, not the line of business." },
  { key: "people", title: "HR & payroll", icon: Users, section: "daily", note: "Rows follow the working branch." },
  { key: "compliance", title: "Compliance & closing", icon: Gavel, section: "daily", note: "Bank reconciliation and year-end closing cover the whole company." },
  { key: "reports", title: "Reports", icon: ChartColumn, section: "insights", note: "Rows follow the working branch, not the line of business. E-Documents lists sit here; generate and cancel stay on the invoice." },
  { key: "masters", title: "Masters", icon: Database, section: "setup", note: "Company masters are shared by this company's branches and lines of business only, not yet by other companies." },
  { key: "party", title: "Party Masters", icon: Database, section: "setup", note: "Customers and suppliers stay this company's own records. Parties and Group ledgers are the group's. The same lists open from Master Dashboard." },
];

/** Whether the user may start a new entry of this kind in the working context. */
export function mayCreate(p: PermissionsResponse, a: (typeof ACTIONS_NEW)[number], branchId: string | null) {
  // Same path as Modules > list > Add: the list page must be open to the user, and CREATE must hold
  // at the working branch. A create right without VIEW offers no shortcut the Modules menu lacks.
  const page = DESTINATIONS.find((x) => x.key === a.of);
  return !!page && mayOpen(p, page.module, page) && moduleEnabled(p, a.module) && can(p, a.resource, "CREATE", branchId);
}

/**
 * The Business menu for the working context: the same pages as the Modules menu (same keys, same
 * rights), plus the create entry points the user may use at the working branch, grouped by purpose.
 * No group is empty; nothing appears that the Modules menu (or the page's own Add button) would not
 * also open.
 */
/** Attach each allowed new-entry shortcut to its list, so the menu shows the page once. */
export function withCreates(items: MenuItem[], p: PermissionsResponse, branchId: string | null): MenuItem[] {
  return items.map((item) => {
    const creates = ACTIONS_NEW.filter((a) => a.of === item.key && mayCreate(p, a, branchId)).map((a) => ({ key: a.key, title: a.title, path: a.path, entry: a.entry }));
    return creates.length ? { ...item, creates } : item;
  });
}

export function businessMenu(p: PermissionsResponse | undefined, ctx: Pick<OperationalContext, "branchId"> | null): MenuGroup[] {
  if (!p) return [];
  const branchId = ctx?.branchId ?? null;
  return BUSINESS_SECTIONS.map((s) => {
    const pages: MenuItem[] = DESTINATIONS.filter((x) => x.key !== "masters.dashboard" && !PROPOSED_MENU_KEYS.has(x.key) && x.business === s.key && mayOpen(p, x.module, x)).map((x) => {
      const { module: _m, business: _b, area: _a, place: _p, ...item } = x;
      void _m;
      void _b;
      void _a;
      void _p;
      return item;
    });
    return { key: `business.${s.key}`, title: s.title, module: "business", icon: s.icon, sectionId: s.section, note: s.note, items: withCreates(pages, p, branchId) };
  }).filter((g) => g.items.length > 0);
}

const REPORT_REGISTER = new Set<string>(REPORT_REGISTERS);
const REPORT_ORDER = [
  "reports.sales", "reports.receivable-ageing", "reports.purchase", "reports.payable-ageing",
  "reports.inventory", "inventory.godown-stock", "inventory.ledger",
  "reports.finance", "reports.gst", "finance.daybook", "finance.tds",
  "reports.consolidated", "sales.einvoices", "sales.ewaybills",
];

/** Business Operations groups, in daily-work order. Sales stays with sales, purchase with purchase. */
const BUSINESS_WORK: { key: string; title: string; icon: LucideIcon; sectionId: SectionId; note: string; keys: readonly string[] }[] = [
  { key: "business.sales", title: "Sales", icon: ShoppingCart, sectionId: "daily", note: "Quotations, orders, challans, invoices and credit notes. Lists follow the working branch.", keys: ["sales.quotations", "sales.orders", "sales.challans", "sales.invoices", "sales.credit-notes"] },
  { key: "business.purchase", title: "Purchase", icon: ShoppingBag, sectionId: "daily", note: "Orders, goods receipts, bills and debit notes. Lists follow the working branch.", keys: ["purchase.orders", "purchase.receipts", "purchase.bills", "purchase.debit-notes"] },
  { key: "business.stock", title: "Stock", icon: Package, sectionId: "daily", note: "Stock movements of this company. Lists follow the working branch.", keys: ["inventory.transfers", "inventory.adjustments", "inventory.packs", "inventory.godown-transfers"] },
  { key: "business.pos", title: "Point of sale", icon: Store, sectionId: "daily", note: "Cash sessions, counter sales and returns. Lists follow the working branch.", keys: ["pos.sessions", "pos.sales", "pos.returns"] },
  { key: "business.manufacturing", title: "Manufacturing", icon: Factory, sectionId: "daily", note: "Production orders of this company. Lists follow the working branch.", keys: ["manufacturing.production"] },
  { key: "business.finance", title: "Finance", icon: Landmark, sectionId: "daily", note: "Payments and journals. Lists follow the working branch.", keys: ["finance.payments", "finance.journals"] },
  { key: "business.people", title: "HR & payroll", icon: Users, sectionId: "daily", note: "Attendance, leave, payroll runs and payslips. Lists follow the working branch.", keys: ["hr.attendance", "hr.leave", "payroll.runs", "payroll.payslips"] },
  { key: "business.compliance", title: "Compliance & closing", icon: Gavel, sectionId: "daily", note: "Bank reconciliation and year-end closing cover the whole company.", keys: ["finance.bank", "finance.closing"] },
  { key: "business.reports", title: "Reports", icon: ChartColumn, sectionId: "insights", note: "Rows follow the working branch, not the line of business. E-Documents lists sit here; generate and cancel stay on the invoice.", keys: ["reports.sales", "reports.receivable-ageing", "reports.purchase", "reports.payable-ageing", "reports.inventory", "inventory.godown-stock", "inventory.ledger", "reports.finance", "reports.gst", "finance.daybook", "finance.tds", "reports.consolidated", "sales.einvoices", "sales.ewaybills"] },
];

const COMMON_MODULE = new Set<string>(COMMON_MODULES);

/** Business Operations pages of a module that is not one of the common modules. */
function pluginOperations(p: PermissionsResponse, branchId: string | null): MenuGroup[] {
  const byModule = new Map<string, MenuItem[]>();
  for (const x of DESTINATIONS) {
    if (x.area !== "operations" || COMMON_MODULE.has(x.module) || !mayOpen(p, x.module, x)) continue;
    const list = byModule.get(x.module) ?? [];
    list.push(pageItem(x));
    byModule.set(x.module, list);
  }
  return [...byModule.entries()].flatMap(([module, pages]) => {
    const items = withCreates(pages, p, branchId);
    return items.length ? [{ key: `business.plugin.${module}`, title: module.replaceAll("_", " "), module: "business", icon: Package, sectionId: "daily" as const, items }] : [];
  });
}

function pageItem(x: (typeof DESTINATIONS)[number]): MenuItem {
  const { module: _m, business: _b, area: _a, place: _p, ...item } = x;
  void _m;
  void _b;
  void _a;
  void _p;
  return item;
}

function labelled(item: MenuItem): MenuItem {
  const title = MENU_LABELS[item.key];
  return title && title !== item.title ? { ...item, title } : item;
}

function proposedHint(key: string) {
  if (GEOGRAPHY_MENU_KEYS.has(key)) return "Geographical Masters";
  if (key === "inventory.godowns") return "Storage Locations";
  if (INVENTORY_SETUP_KEYS.has(key)) return "Inventory Master";
  if (PARTY_SETUP_KEYS.has(key)) return "Party Masters";
  if (TAX_SETUP_KEYS.has(key)) return "Duties & Taxes Master";
  if (BANK_SETUP_KEYS.has(key) || ACCOUNT_SETUP_KEYS.has(key)) return "Accounting Masters";
  if (key === "admin.recycle-bin") return "Recycle Bin";
  if (key === "admin.users" || key === "admin.roles") return "User Management";
  if (key === "admin.audit" || key === "admin.backups") return "Admin Monitoring";
  if (key === "finance.years") return "Accounting & FY Master";
  return "Business Structure";
}

/** Business Operations menu: Business groups by the work, Modules by module. Reports keep the reporting registers. */
export function operationsMenu(style: MenuStyle, p: PermissionsResponse | undefined, ctx: Pick<OperationalContext, "branchId"> | null): MenuGroup[] {
  if (!p) return [];
  const branchId = ctx?.branchId ?? null;
  if (style === "business") {
    const byKey = new Map(DESTINATIONS.map((x) => [x.key, x]));
    return [...BUSINESS_WORK.flatMap((g) => {
      const pages = g.keys.flatMap((key) => {
        const x = byKey.get(key);
        return x && x.area === "operations" && mayOpen(p, x.module, x) ? [pageItem(x)] : [];
      });
      const items = withCreates(pages, p, branchId);
      return items.length ? [{ key: g.key, title: g.title, module: "business", icon: g.icon, sectionId: g.sectionId, note: g.note, items }] : [];
    }), ...pluginOperations(p, branchId)];
  }
  const registers: MenuItem[] = [];
  const groups = visibleAreaMenu(p, "operations").flatMap((g) => {
    const keep = g.items.filter((i) => {
      if (!REPORT_REGISTER.has(i.key)) return true;
      registers.push(i);
      return false;
    });
    return keep.length ? [{ ...g, items: keep }] : [];
  });
  const reports = groups.find((g) => g.key === "reports");
  if (reports || registers.length) {
    const items = [...(reports?.items ?? []), ...registers].sort((a, b) => REPORT_ORDER.indexOf(a.key) - REPORT_ORDER.indexOf(b.key));
    if (reports) reports.items = items;
    else groups.push({ key: "reports", title: "Reports", module: "reports", icon: MENU.find((g) => g.key === "reports")!.icon, sectionId: "insights", items });
  }
  return groups.map((g) => ({ ...g, items: withCreates(g.items, p, branchId) })).filter((g) => g.items.length > 0);
}

/** Master Dashboard menu: the group's shared masters. Party Masters open from Setup. */
export function masterMenu(p: PermissionsResponse | undefined): MenuGroup[] {
  return visibleAreaMenu(p, "masters");
}

/** Whether Master Dashboard may open. Setup and the moved masters no longer sit on its menu. */
export function masterDashboardOpen(p: PermissionsResponse | undefined): boolean {
  const dash = DESTINATIONS.find((x) => x.key === "masters.dashboard");
  return !!p && !!dash && mayOpen(p, dash.module, dash);
}

/** Whether Admin Dashboard may open. The Administration heading is gone; moved pages open from Administration Setting. */
export function adminDashboardOpen(p: PermissionsResponse | undefined): boolean {
  const dash = DESTINATIONS.find((x) => x.key === "admin.dashboard");
  return !!p && !!dash && mayOpen(p, dash.module, dash);
}

/** Admin Dashboard menu: Manufacturing, HR and Payroll masters, with the Administration heading removed. */
export function adminMenu(p: PermissionsResponse | undefined): MenuGroup[] {
  if (!p) return [];
  return visibleAreaMenu(p, "admin").filter((g) => g.key === "manufacturing" || g.key === "hr" || g.key === "payroll");
}

export type DashboardCard = { key: string; title: string; items: { key: string; title: string; path: string }[] };

const BY_DEST = new Map(DESTINATIONS.map((x) => [x.key, x]));

function authorizedLink(p: PermissionsResponse, key: string, title: string, path: string) {
  const dest = BY_DEST.get(key);
  if (!dest || dest.path !== path || !mayOpen(p, dest.module, dest)) return null;
  return { key, title, path };
}

/** Admin Dashboard cards: authorized Administration Setting links, Recycle Bin, then Manufacturing, HR and Payroll. */
export function adminDashboardCards(p: PermissionsResponse | undefined): DashboardCard[] {
  if (!p) return [];
  const seen = new Set<string>();
  const cards: DashboardCard[] = [];
  const add = (key: string, title: string, items: { key: string; title: string; path: string }[]) => {
    const kept = items.filter((item) => {
      if (item.path === "admin" || seen.has(item.key)) return false;
      seen.add(item.key);
      return true;
    });
    if (kept.length) cards.push({ key, title, items: kept });
  };
  for (const group of ADMINISTRATION_SETTING.children ?? []) {
    add(group.title, group.title, proposedMenuLinks(group).flatMap((row) => {
      const item = authorizedLink(p, row.key, row.title, row.path);
      return item ? [item] : [];
    }));
  }
  const recycle = SETUP_MENUS.find((node) => node.key === "admin.recycle-bin");
  if (recycle?.path && recycle.key) {
    const item = authorizedLink(p, recycle.key, recycle.title, recycle.path);
    if (item) add("recycle-bin", "Recycle Bin", [item]);
  }
  for (const group of adminMenu(p)) {
    add(group.key, group.title, group.items.map((item) => ({ key: item.key, title: MENU_LABELS[item.key] ?? item.title, path: item.path })));
  }
  return cards;
}

/** The menu shown for a style and area. A style never adds a page the other style cannot open. */
export function menuFor(style: MenuStyle, p: PermissionsResponse | undefined, ctx: Pick<OperationalContext, "branchId"> | null, area: MenuArea = "operations"): MenuGroup[] {
  if (area === "masters") return masterMenu(p);
  if (area === "admin") return adminMenu(p);
  return operationsMenu(style, p, ctx);
}

/** Search entries: every page and create entry point the user may use, once each, whatever the menu style. */
export function searchEntries(p: PermissionsResponse | undefined, ctx: Pick<OperationalContext, "branchId"> | null): { item: MenuItem; hint: string }[] {
  if (!p) return [];
  const out: { item: MenuItem; hint: string }[] = [];
  for (const g of visibleMenu(p)) for (const i of g.items) out.push({ item: i, hint: g.title });
  for (const x of DESTINATIONS) {
    if (x.business === "group" && mayOpen(p, x.module, x)) out.push({ item: labelled(pageItem(x)), hint: "Organization Structure" });
    else if (PROPOSED_MENU_KEYS.has(x.key) && mayOpen(p, x.module, x)) out.push({ item: labelled(pageItem(x)), hint: proposedHint(x.key) });
  }
  const masterHome = DESTINATIONS.find((x) => x.key === "masters.dashboard");
  if (masterHome && mayOpen(p, masterHome.module, masterHome)) {
    const { module: _m, business: _b, area: _a, place: _p, ...item } = masterHome;
    void _m; void _b; void _a; void _p;
    out.push({ item, hint: "Master Dashboard" });
  }
  const adminHome = DESTINATIONS.find((x) => x.key === "admin.dashboard");
  if (adminHome && mayOpen(p, adminHome.module, adminHome)) out.push({ item: pageItem(adminHome), hint: "Admin Dashboard" });
  for (const a of ACTIONS_NEW) if (mayCreate(p, a, ctx?.branchId ?? null)) out.push({ item: a, hint: ENTRY_LABEL[a.entry] });
  return out;
}

/**
 * The menu split into sidebar sections, grouped once by stable section id (never by label), in
 * NAV_SECTIONS order; within a section the groups keep the menu's order. Groups with no items and
 * sections with no groups are left out. A group whose section id is unknown is not hidden: it goes
 * under a final "Other" heading and is listed by unclassifiedGroups, which the tests keep empty.
 */
export type NavSection = { id: SectionId | "other"; label: string; groups: MenuGroup[] };

export function navSections(menu: MenuGroup[]): NavSection[] {
  const known = new Set<string>(NAV_SECTIONS.map((s) => s.id));
  const out: NavSection[] = NAV_SECTIONS.map((s) => ({ ...s, groups: [] }));
  const other: NavSection = { id: "other", label: "Other", groups: [] };
  for (const g of menu) {
    if (g.items.length === 0) continue;
    (known.has(g.sectionId) ? out.find((s) => s.id === g.sectionId)! : other).groups.push(g);
  }
  return [...out, other].filter((s) => s.groups.length > 0);
}

/** Groups without a known section (should be none). */
export function unclassifiedGroups(menu: MenuGroup[]): string[] {
  const known = new Set<string>(NAV_SECTIONS.map((s) => s.id));
  return menu.filter((g) => !known.has(g.sectionId)).map((g) => g.key);
}

/** The groups in the order the sidebar shows them; the horizontal menu uses the same order. */
export const orderedGroups = (menu: MenuGroup[]) => navSections(menu).flatMap((s) => s.groups);

// ---------- Which item is current ----------

/**
 * Query values a form reads with a default, normalised as the form reads them: the payments form
 * treats anything but kind=payment as a receipt (components/finance/payment-form.tsx).
 */
const QUERY_DEFAULTS: Record<string, Record<string, (v: string | null) => string>> = {
  "finance/payments/new": { kind: (v) => (v === "payment" ? "payment" : "receipt") },
};

/**
 * The one item of a rendered menu that matches the address, and its group. Used by every menu
 * (sidebar, collapsed flyout, horizontal bar, mobile drawer) so they always agree.
 *
 * - an item whose path is the address exactly wins, and its query values must match too (read with
 *   the form's own default); extra query values in the address are ignored
 * - otherwise the item whose path is the longest prefix of the address: a list stays current on its
 *   detail and edit pages, and on its New page when no shortcut for it is shown (Modules menu)
 * - create shortcuts match only exactly; ties keep the first item in menu order
 *
 * @param path the address below the company, without a leading slash, e.g. "sales/invoices/new"
 */
export function resolveActive(menu: MenuGroup[], path: string, search: URLSearchParams | string = ""): { groupKey: string; itemKey: string } | null {
  const params = typeof search === "string" ? new URLSearchParams(search) : search;
  const here = path.replace(/^\/+|\/+$/g, "");
  let best: { groupKey: string; itemKey: string; score: number } | null = null;
  for (const g of menu) {
    for (const i of g.items) {
      const [itemPath, itemQuery = ""] = i.path.split("?");
      let score = -1;
      if (here === itemPath) {
        const wanted = new URLSearchParams(itemQuery);
        const read = QUERY_DEFAULTS[itemPath] ?? {};
        let ok = true;
        wanted.forEach((v, k) => {
          const actual = read[k] ? read[k](params.get(k)) : params.get(k);
          if (actual !== v) ok = false;
        });
        if (ok) score = 10_000 + itemPath.length + [...wanted.keys()].length;
      } else if (!i.create && here.startsWith(`${itemPath}/`)) {
        score = itemPath.length;
      }
      if (score >= 0 && (!best || score > best.score)) best = { groupKey: g.key, itemKey: i.key, score };
    }
  }
  return best && { groupKey: best.groupKey, itemKey: best.itemKey };
}

/** Every page key in both menus, for coverage checks. */
export const ALL_PAGE_KEYS = DESTINATIONS.map((x) => x.key);
export const MODULE_GROUP_OF: Record<string, string> = Object.fromEntries(MENU.flatMap((g) => g.items.map((i) => [i.key, g.title])));

/**
 * What the Business menu says about the working context. Honest about company-level work: with no
 * branch or no line of business chosen it says so; it never takes the first row or the primary type.
 */
export type ContextSummary = {
  company: string;
  branch: string;
  /** Category › Sub-Category › Type, or why there is none. */
  business: string;
  /** True when entries can take a line of business from this context. */
  typed: boolean;
};

export function contextSummary(c: Company, ctx: Pick<OperationalContext, "branchId" | "typeId">): ContextSummary {
  const b = ctx.branchId ? c.branches.find((x) => x.id === ctx.branchId) : null;
  const branch = b ? `${b.name} (${b.code})` : c.branches.length ? "Company level · no branch chosen" : "No branch set up yet";
  const t = ctx.typeId ? c.types.find((x) => x.typeId === ctx.typeId) : null;
  if (t) return { company: c.name, branch, business: `${t.category} › ${t.subCategory} › ${t.type}`, typed: true };
  const r = resolveType(c, ctx.branchId, null);
  const business =
    r.state === "choose" ? "Line of business not chosen yet"
      : r.state === "review" ? "Access review needed at this branch"
        : r.state === "not-ready" ? "No line of business set up at this branch"
          : "Company-level work · no line of business";
  return { company: c.name, branch, business, typed: false };
}

// ---------- The user's choice ----------
// Kept in this browser per signed-in user and group of companies: not synchronised across devices
// in this step. Only the word "business" or "modules" is stored.

const styleKey = (userId: string, groupId: string) => `spj-menu-style:${userId}:${groupId}`;

export function loadMenuStyle(userId: string, groupId: string): MenuStyle | null {
  try {
    const v = localStorage.getItem(styleKey(userId, groupId));
    return v === "business" || v === "modules" ? v : null;
  } catch {
    return null;
  }
}

export function saveMenuStyle(userId: string, groupId: string, style: MenuStyle) {
  try {
    localStorage.setItem(styleKey(userId, groupId), style);
  } catch {}
}

export const BUSINESS_ICON = BriefcaseBusiness;

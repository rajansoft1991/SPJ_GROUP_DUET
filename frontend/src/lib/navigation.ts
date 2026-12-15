/**
 * The two interchangeable menus (Business and Modules) and search, all derived from the one table
 * of pages and create entry points in lib/menu.ts. A menu style changes navigation only: it never
 * grants access, changes the working context, the address or an open page.
 */
import { BriefcaseBusiness, ChartColumn, ClipboardList, Database, FilePlus2, Gavel, Network, ScrollText, Settings, Users, type LucideIcon } from "lucide-react";
import { ACTIONS_NEW, DESTINATIONS, MENU, mayOpen, visibleMenu, type BusinessSection, type MenuGroup, type MenuItem } from "./menu";
import { resolveType, type OperationalContext } from "./operational-context";
import { can, moduleEnabled } from "./permissions";
import type { Company, PermissionsResponse } from "./types";

export type MenuStyle = "business" | "modules";

/** Default for anyone without a saved choice: the familiar module layout (account age is not known safely). */
export const DEFAULT_MENU_STYLE: MenuStyle = "modules";

export const MENU_STYLES: { id: MenuStyle; label: string; hint: string }[] = [
  { id: "business", label: "Business", hint: "Daily work for where you are working: vouchers, registers and reports. Recommended for daily entry work." },
  { id: "modules", label: "Modules", hint: "The familiar Sales, Purchase, Inventory, Finance and other module lists." },
];

type SectionDef = { key: BusinessSection; title: string; icon: LucideIcon; label: string; note: string };

/** Business menu sections, in order. The label groups them in the sidebar. */
export const BUSINESS_SECTIONS: SectionDef[] = [
  { key: "vouchers", title: "Vouchers & transactions", icon: FilePlus2, label: "Daily work", note: "Opens the same entry form as the module page. The entry takes the working branch and line of business." },
  { key: "orders", title: "Orders & workflows", icon: ClipboardList, label: "Daily work", note: "Quotations, orders, receipts against orders, production and cash sessions." },
  { key: "registers", title: "Registers", icon: ScrollText, label: "Daily work", note: "Rows follow the working branch, not the line of business." },
  { key: "people", title: "HR & payroll", icon: Users, label: "Daily work", note: "Rows follow the working branch." },
  { key: "compliance", title: "Compliance & closing", icon: Gavel, label: "Daily work", note: "E-invoices and e-way bills follow the working branch; bank and closing cover the whole company." },
  { key: "reports", title: "Reports", icon: ChartColumn, label: "Insights", note: "Rows follow the working branch, not the line of business." },
  { key: "masters", title: "Masters", icon: Database, label: "Setup", note: "Company masters: shared by this company's branches and lines of business only, not yet by other companies." },
  { key: "admin", title: "Administration", icon: Settings, label: "System", note: "Company-wide settings." },
  { key: "group", title: "Group Business", icon: Network, label: "System", note: "The whole group of companies." },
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
export function businessMenu(p: PermissionsResponse | undefined, ctx: Pick<OperationalContext, "branchId"> | null): MenuGroup[] {
  if (!p) return [];
  const branchId = ctx?.branchId ?? null;
  return BUSINESS_SECTIONS.map((s) => {
    const creates: MenuItem[] = ACTIONS_NEW.filter((a) => a.business === s.key && mayCreate(p, a, branchId));
    const pages: MenuItem[] = DESTINATIONS.filter((x) => x.business === s.key && mayOpen(p, x.module, x)).map((x) => {
      const { module: _m, business: _b, ...item } = x;
      void _m;
      void _b;
      return item;
    });
    return { key: `business.${s.key}`, title: s.title, module: "business", icon: s.icon, section: s.label, note: s.note, items: [...creates, ...pages] };
  }).filter((g) => g.items.length > 0);
}

/** The menu shown for a style. Both come from the same table; only the grouping differs. */
export function menuFor(style: MenuStyle, p: PermissionsResponse | undefined, ctx: Pick<OperationalContext, "branchId"> | null): MenuGroup[] {
  return style === "business" ? businessMenu(p, ctx) : visibleMenu(p);
}

/** Search entries: every page and create entry point the user may use, once each, whatever the menu style. */
export function searchEntries(p: PermissionsResponse | undefined, ctx: Pick<OperationalContext, "branchId"> | null): { item: MenuItem; hint: string }[] {
  if (!p) return [];
  const out: { item: MenuItem; hint: string }[] = [];
  for (const g of visibleMenu(p)) for (const i of g.items) out.push({ item: i, hint: g.title });
  for (const a of ACTIONS_NEW) if (mayCreate(p, a, ctx?.branchId ?? null)) out.push({ item: a, hint: "New entry" });
  return out;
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

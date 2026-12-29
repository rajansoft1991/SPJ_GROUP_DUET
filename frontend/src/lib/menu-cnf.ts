import { BookOpenCheck, ClipboardCheck, PackageCheck, Receipt, Warehouse } from "lucide-react";

import type { BusinessSection, MenuItem, SectionId } from "./menu";

/**
 * Warehouse (CNF) (local draft, plug-in module "cnf"). Kept in its own file so that a build without
 * the module (next.config.ts, SPJ_MODULES) drops it entirely: menu.ts reads it only on a branch that
 * NEXT_PUBLIC_SPJ_MODULE_CNF makes dead in such a build.
 *
 * The work follows the C&F day: goods received into the godowns, the principal's orders and the gate
 * passes against them, the lifting certificates and packing slips on each gate pass, the reconciliation
 * of book against physical stock, and the fee bill to the principal. It is a business of its own, apart
 * from H&T. The server still checks the module and the right on every call; the menu only hides a page.
 */
export type CNFWork = "stock" | "dispatch" | "billing" | "reports";

export const CNF_WORK_GROUPS: { work: CNFWork; key: string; title: string; icon: typeof Warehouse; sectionId: SectionId; note: string }[] = [
  { work: "stock", key: "cnf.stock", title: "Warehouse Stock", icon: Warehouse, sectionId: "operations", note: "Principals' goods received into the godowns, and godown count adjustments." },
  { work: "dispatch", key: "cnf.dispatch", title: "C&F Dispatch", icon: PackageCheck, sectionId: "operations", note: "The principal's sale orders, gate passes, lifting certificates (book stock out) and packing slips (physical stock out)." },
  { work: "billing", key: "cnf.billing", title: "C&F Billing", icon: Receipt, sectionId: "operations", note: "Our handling fee to each principal, as a GST invoice." },
  { work: "reports", key: "cnf.reports", title: "Warehouse reports", icon: BookOpenCheck, sectionId: "operations", note: "Book against physical reconciliation, the stock statement and the voucher register." },
];

type Page = Omit<MenuItem, "scope" | "create">;

/** Every Warehouse page once: [Business menu section, work group or none for a master, page]. */
export const CNF_DESTINATIONS: [BusinessSection, CNFWork | null, Page][] = [
  ["vouchers", "stock", { key: "cnf.receipts", title: "Stock receipts", path: "cnf/receipts", resource: "cnf.stock", icon: Warehouse, description: "A principal's goods counted into a godown and signed for." }],
  ["vouchers", "stock", { key: "cnf.adjustments", title: "Stock adjustments", path: "cnf/adjustments", resource: "cnf.stock", icon: ClipboardCheck, description: "Godown count shortages and excesses, and the principal's book corrections." }],
  ["vouchers", "dispatch", { key: "cnf.orders", title: "Principal's sale orders", path: "cnf/orders", resource: "cnf.order", icon: PackageCheck, description: "The principal's orders to send goods to its parties, and their gate passes." }],
  ["vouchers", "dispatch", { key: "cnf.gate-passes", title: "Gate passes", path: "cnf/gate-passes", resource: "cnf.order", icon: PackageCheck, description: "Trucks let in, each with its lifting certificates and packing slips." }],
  ["vouchers", "billing", { key: "cnf.bills", title: "Handling fee bills", path: "cnf/bills", resource: "cnf.bill", icon: Receipt, description: "Our fee to a principal for a period, posted as a GST invoice." }],
  ["reports", "reports", { key: "cnf.reconciliation", title: "Book vs physical", path: "cnf/reconciliation", resource: "cnf.stock", icon: BookOpenCheck, description: "Lifting certificates without physical lifting, and physical lifting without certificates, gate pass by gate pass." }],
  ["reports", "reports", { key: "cnf.stock-statement", title: "Warehouse stock", path: "cnf/stock", resource: "cnf.stock", icon: BookOpenCheck, description: "Book and physical stock by godown, principal and product as on a day." }],
  ["reports", "reports", { key: "cnf.register", title: "Warehouse vouchers", path: "cnf/register", resource: "cnf.stock", icon: BookOpenCheck, description: "Every warehouse voucher in the dates." }],
  ["masters", null, { key: "cnf.setup", title: "Warehouse masters", path: "cnf/setup", resource: "cnf.setup", icon: Warehouse, description: "Principals, godowns, products, parties and handling fee agreements." }],
];

/** The Warehouse masters the Master Dashboard lists, each a part of the masters page. */
export const CNF_MASTERS = {
  module: "cnf",
  title: "Warehouse masters",
  resource: "cnf.setup",
  links: [
    { title: "Principals", path: "cnf/setup#principals" },
    { title: "Godowns", path: "cnf/setup#godowns" },
    { title: "Products", path: "cnf/setup#products" },
    { title: "Principals' parties", path: "cnf/setup#parties" },
    { title: "Handling fee agreements", path: "cnf/setup#agreements" },
  ],
};

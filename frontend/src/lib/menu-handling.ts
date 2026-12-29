import { BookOpenCheck, HandCoins, Receipt, TrainFront, Truck, Warehouse } from "lucide-react";

import type { BusinessSection, MenuItem, SectionId } from "./menu";

/**
 * Handling & Transporting, H&T (local demo, plug-in module "handling"). Kept in its own file so that
 * a build without the module (next.config.ts, SPJ_MODULES) drops it entirely: menu.ts reads it only
 * on a branch that NEXT_PUBLIC_SPJ_MODULE_HANDLING makes dead in such a build.
 *
 * Masters sit with the Masters (and on the Master Dashboard); Business operations hold the work,
 * grouped the way the business runs: rakes (unloading and truck loading), custody and deliveries,
 * billing the vendors, gang wages and reports. The server still checks the module and the right on
 * every call; the menu only hides a page.
 */
export type HandlingWork = "rakes" | "custody" | "billing" | "wages" | "reports";

export const HANDLING_WORK_GROUPS: { work: HandlingWork; key: string; title: string; icon: typeof Truck; sectionId: SectionId; note: string }[] = [
  { work: "rakes", key: "handling.rakes", title: "Rake Handling", icon: TrainFront, sectionId: "operations", note: "Vendor rakes, wagons, Direct and Indirect unloading by gang, and truck loading." },
  { work: "custody", key: "handling.custody", title: "Custody & Delivery", icon: Warehouse, sectionId: "operations", note: "The vendor's goods we hold on the platform and in warehouses and godowns, what we deliver, and storage charges." },
  { work: "billing", key: "handling.billing", title: "H&T Billing", icon: Receipt, sectionId: "operations", note: "Closed rakes billed to the vendor at the contract's rates, with GST, and warehouse loading and transport bills." },
  { work: "wages", key: "handling.wages", title: "Gang & Truck Bills", icon: HandCoins, sectionId: "operations", note: "Gang wage and truck hire bills made when a rake closes, posted to each party's ledger; a gang's week paid in one payment." },
  { work: "reports", key: "handling.reports", title: "H&T reports", icon: BookOpenCheck, sectionId: "operations", note: "Rake register, vendor billing, gangs, turnaround, vehicle trips, rake profit, custody statement, TDS 194C guide, railway charges and vouchers." },
];

type Page = Omit<MenuItem, "scope" | "create">;

/** Every H&T page once: [Business menu section, work group or none for a master, page]. */
export const HANDLING_DESTINATIONS: [BusinessSection, HandlingWork | null, Page][] = [
  ["vouchers", "rakes", { key: "handling.rake-list", title: "Rakes", path: "handling/rakes", resource: "handling.job", icon: TrainFront, description: "Open a rake, unload its wagons Direct or Indirect, load the trucks and close it." }],
  ["vouchers", "custody", { key: "handling.custody-list", title: "Custody and deliveries", path: "handling/custody", resource: "handling.job", icon: Warehouse, description: "Goods on the platform and in our warehouses and godowns; deliver on the vendor's word." }],
  ["vouchers", "custody", { key: "handling.claims", title: "Shortage claims", path: "handling/claims", resource: "handling.job", icon: Warehouse, description: "Goods short in transit or in custody: evidence, approval, the vendor's claim and the transporter's recovery apart." }],
  ["vouchers", "billing", { key: "handling.billing-list", title: "Rakes to bill", path: "handling/billing", resource: "handling.bill", icon: Receipt, description: "Closed rakes waiting for the vendor's bill." }],
  ["vouchers", "billing", { key: "handling.warehouse-bills", title: "Warehouse bills", path: "handling/warehouse-bills", resource: "handling.bill", icon: Receipt, description: "Warehouse loading and warehouse-to-party transport, each on its own bill, each delivery billed once." }],
  ["vouchers", "wages", { key: "handling.wage-list", title: "Gang and truck bills", path: "handling/wages", resource: "handling.labour", icon: HandCoins, description: "Gang wage and truck hire bills to each party's ledger, paid in Finance." }],
  ["vouchers", "wages", { key: "handling.gang-settlement", title: "Gang weekly settlement", path: "handling/gang-settlement", resource: "handling.labour", icon: HandCoins, description: "A gang's rake bills in a week, paid together in one Finance payment." }],
  ["reports", "reports", { key: "handling.register", title: "Rake register", path: "handling/register", resource: "handling.job", icon: BookOpenCheck, description: "Each rake: RR and unloaded tonnes, shortage, transport and its bill." }],
  ["reports", "reports", { key: "handling.vendor-billing", title: "Vendor billing", path: "handling/vendor-billing", resource: "handling.bill", icon: BookOpenCheck, description: "Each vendor's rakes, tonnes and billed amount." }],
  ["reports", "reports", { key: "handling.gang-report", title: "Gang report", path: "handling/gang-report", resource: "handling.labour", icon: BookOpenCheck, description: "Each gang's tonnes and wages earned, billed and not billed." }],
  ["reports", "reports", { key: "handling.turnaround", title: "Rake turnaround", path: "handling/turnaround", resource: "handling.job", icon: BookOpenCheck, description: "Hours at the siding against the contract's free hours." }],
  ["reports", "reports", { key: "handling.vehicle-trips", title: "Vehicle trips", path: "handling/vehicle-trips", resource: "handling.job", icon: Truck, description: "Trips, tonnes and tonne-km by truck." }],
  ["reports", "reports", { key: "handling.profit", title: "Rake profit", path: "handling/profit", resource: "handling.bill", icon: BookOpenCheck, description: "Each rake's billing less gang, truck, railway and other costs." }],
  ["reports", "reports", { key: "handling.custody-statement", title: "Custody statement", path: "handling/custody-statement", resource: "handling.job", icon: Warehouse, description: "Each vendor's goods held: opening, received, delivered, closing." }],
  ["reports", "reports", { key: "handling.tds", title: "TDS 194C guide", path: "handling/tds", resource: "handling.labour", icon: HandCoins, description: "What each gang, truck owner and transporter was billed, with the 194C rate by PAN and the limits." }],
  ["reports", "reports", { key: "handling.railway", title: "Railway charges", path: "handling/railway", resource: "handling.job", icon: TrainFront, description: "Demurrage and wharfage paid to the railway by rake." }],
  ["reports", "reports", { key: "handling.vouchers", title: "H&T vouchers", path: "handling/vouchers", resource: "handling.bill", icon: BookOpenCheck, description: "Invoices the rakes posted and the gang, truck and railway bills." }],
  ["masters", null, { key: "handling.setup", title: "H&T masters", path: "handling/setup", resource: "handling.setup", icon: TrainFront, description: "Rake points, warehouses, godowns, gangs, labour charges, transporters, vehicles, distances, truck rates, services and vendor rates." }],
];

/** The H&T masters the Master Dashboard lists, each a part of the masters page. */
export const HANDLING_MASTERS = {
  module: "handling",
  title: "H&T masters",
  resource: "handling.setup",
  links: [
    { title: "Rake points, warehouses and godowns", path: "handling/setup#sites" },
    { title: "Labour gang group types", path: "handling/setup#gang-types" },
    { title: "Labour gangs", path: "handling/setup#gangs" },
    { title: "Labour charges", path: "handling/setup#labour-charges" },
    { title: "Transporters", path: "handling/setup#transporters" },
    { title: "Vehicles", path: "handling/setup#vehicles" },
    { title: "Distances", path: "handling/setup#distances" },
    { title: "Truck rates", path: "handling/setup#truck-rates" },
    { title: "Services", path: "handling/setup#services" },
    { title: "Vendor contracts and rates", path: "handling/setup#contracts" },
    { title: "Expense bill settings", path: "handling/setup#expense-settings" },
  ],
};

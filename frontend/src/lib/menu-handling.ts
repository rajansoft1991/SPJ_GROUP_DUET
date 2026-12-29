import { BookOpenCheck, FileText, HandCoins, Receipt, ReceiptIndianRupee, TrainFront, Truck } from "lucide-react";

import type { BusinessSection, MenuItem, SectionId } from "./menu";

/**
 * Handling & Transporting, H&T (local demo, plug-in module "handling"). Kept in its own file so that
 * a build without the module (next.config.ts, SPJ_MODULES) drops it entirely: menu.ts reads it only
 * on a branch that NEXT_PUBLIC_SPJ_MODULE_HANDLING makes dead in such a build.
 *
 * Masters sit with the Masters (and on the Master Dashboard); Business operations hold the work,
 * grouped the way the business runs: rakes (unloading, truck loading and transit claims), billing the
 * vendors, gang wages and reports. H&T's work ends at the warehouse door; what the warehouse holds and
 * delivers is the Warehouse (CNF) module. The server still checks the module and the right on
 * every call; the menu only hides a page.
 */
export type HandlingWork = "rakes" | "billing" | "wages" | "reports";

export const HANDLING_WORK_GROUPS: { work: HandlingWork; key: string; title: string; icon: typeof Truck; sectionId: SectionId; note: string }[] = [
  { work: "rakes", key: "handling.rakes", title: "Rack Received", icon: TrainFront, sectionId: "operations", note: "Rack Record and the rack's Admin Charge, Wagon Entry, Distribution and Delivery Challan, and transit shortage claims." },
  { work: "billing", key: "handling.billing", title: "H&T Billing", icon: Receipt, sectionId: "operations", note: "Closed rakes billed to the vendor at the contract's rates, with GST." },
  { work: "wages", key: "handling.wages", title: "Gang & Truck Bills", icon: HandCoins, sectionId: "operations", note: "Gang wage and truck hire bills made when a rake closes, posted to each party's ledger; a gang's week paid in one payment." },
  { work: "reports", key: "handling.reports", title: "H&T reports", icon: BookOpenCheck, sectionId: "operations", note: "Rake register, vendor billing, gangs, turnaround, vehicle trips, rake profit, TDS 194C guide, railway charges and vouchers." },
];

type Page = Omit<MenuItem, "scope" | "create">;

/** Every H&T page once: [Business menu section, work group or none for a master, page]. */
export const HANDLING_DESTINATIONS: [BusinessSection, HandlingWork | null, Page][] = [
  ["vouchers", "rakes", { key: "handling.rake-list", title: "Rack Record", path: "handling/rakes", resource: "handling.job", icon: TrainFront, description: "The register of received racks; Receive New Rack, then open one to work it and close it." }],
  // The four entries of a rack: the register opens, a rack is chosen, and its entry opens on it.
  ["vouchers", "rakes", { key: "handling.rack-admin", title: "Admin Charge", path: "handling/rakes?popup=admin", resource: "handling.job", icon: ReceiptIndianRupee, description: "A rack's admin charges: particular, amount and remarks." }],
  ["vouchers", "rakes", { key: "handling.rack-wagon", title: "Wagon Entry", path: "handling/rakes?popup=wagon", resource: "handling.job", icon: TrainFront, description: "A rack's wagons: shortage, excess, Direct and Indirect by gang." }],
  ["vouchers", "rakes", { key: "handling.rack-distribution", title: "Distribution", path: "handling/rakes?popup=distribution", resource: "handling.job", icon: Truck, description: "A rack's goods by transporter and warehouse, split by godown." }],
  ["vouchers", "rakes", { key: "handling.rack-challan", title: "Delivery Challan", path: "handling/rakes?popup=challan", resource: "handling.job", icon: FileText, description: "A rack's Local and Rack Movement challans, matched to wagons." }],
  ["vouchers", "rakes", { key: "handling.claims", title: "Transit shortage claims", path: "handling/claims", resource: "handling.job", icon: Truck, description: "Trucks received short: evidence, approval, the vendor's claim and the transporter's recovery apart." }],
  ["vouchers", "billing", { key: "handling.billing-list", title: "Rakes to bill", path: "handling/billing", resource: "handling.bill", icon: Receipt, description: "Closed rakes waiting for the vendor's bill." }],
  ["vouchers", "wages", { key: "handling.wage-list", title: "Gang and truck bills", path: "handling/wages", resource: "handling.labour", icon: HandCoins, description: "Gang wage and truck hire bills to each party's ledger, paid in Finance." }],
  ["vouchers", "wages", { key: "handling.gang-settlement", title: "Gang weekly settlement", path: "handling/gang-settlement", resource: "handling.labour", icon: HandCoins, description: "A gang's rake bills in a week, paid together in one Finance payment." }],
  ["reports", "reports", { key: "handling.register", title: "Rake register", path: "handling/register", resource: "handling.job", icon: BookOpenCheck, description: "Each rake: RR and unloaded tonnes, shortage, transport and its bill." }],
  ["reports", "reports", { key: "handling.vendor-billing", title: "Vendor billing", path: "handling/vendor-billing", resource: "handling.bill", icon: BookOpenCheck, description: "Each vendor's rakes, tonnes and billed amount." }],
  ["reports", "reports", { key: "handling.gang-report", title: "Gang report", path: "handling/gang-report", resource: "handling.labour", icon: BookOpenCheck, description: "Each gang's tonnes and wages earned, billed and not billed." }],
  ["reports", "reports", { key: "handling.turnaround", title: "Rake turnaround", path: "handling/turnaround", resource: "handling.job", icon: BookOpenCheck, description: "Hours at the siding against the contract's free hours." }],
  ["reports", "reports", { key: "handling.vehicle-trips", title: "Vehicle trips", path: "handling/vehicle-trips", resource: "handling.job", icon: Truck, description: "Trips, tonnes and tonne-km by truck." }],
  ["reports", "reports", { key: "handling.profit", title: "Rake profit", path: "handling/profit", resource: "handling.bill", icon: BookOpenCheck, description: "Each rake's billing less gang, truck, railway and other costs." }],
  ["reports", "reports", { key: "handling.tds", title: "TDS 194C guide", path: "handling/tds", resource: "handling.labour", icon: HandCoins, description: "What each gang, truck owner and transporter was billed, with the 194C rate by PAN and the limits." }],
  ["reports", "reports", { key: "handling.railway", title: "Railway charges", path: "handling/railway", resource: "handling.job", icon: TrainFront, description: "Demurrage and wharfage paid to the railway by rake." }],
  ["reports", "reports", { key: "handling.vouchers", title: "H&T vouchers", path: "handling/vouchers", resource: "handling.bill", icon: BookOpenCheck, description: "Invoices the rakes posted and the gang, truck and railway bills." }],
  ["masters", null, { key: "handling.setup", title: "H&T masters", path: "handling/setup", resource: "handling.setup", icon: TrainFront, description: "Rake points, the warehouses and godowns trucks go to, gangs, labour charges, transporters, vehicles, distances, truck rates, services and vendor rates." }],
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

import { BookOpenCheck, CalendarClock, ClipboardCheck, Fuel, Gauge, Landmark, Scale, Truck } from "lucide-react";

import type { BusinessSection, MenuItem, SectionId } from "./menu";

/**
 * Petroleum (Fuel station) pages (Duet D3, plug-in module). Kept in their own file so that a build
 * without the module (next.config.ts, SPJ_MODULES) drops it entirely: menu.ts reads it only on a
 * branch that NEXT_PUBLIC_SPJ_MODULE_PUMP makes dead in such a build.
 *
 * Masters sit with the Masters (and on the Master Dashboard); Business operations hold only the
 * vouchers and reports, grouped by the kind of work. Every page keeps its own VIEW right, and the
 * menu only hides a page: the server still checks the module and the right on every call.
 */
export type PumpWork = "daily" | "fixed" | "closing" | "dip" | "foc" | "reports";

/** The work groups of Business operations, in menu order. */
export const PUMP_WORK_GROUPS: { work: PumpWork; key: string; title: string; icon: typeof Fuel; sectionId: SectionId; note: string }[] = [
  { work: "daily", key: "pump.daily", title: "Daily Update", icon: CalendarClock, sectionId: "operations", note: "Day Start, the morning tank position and meter reading, and the daily MIS of the pump." },
  { work: "fixed", key: "pump.fixed", title: "Fixed Pump", icon: Fuel, sectionId: "operations", note: "Pump days, shifts, meter readings and bills at the branch you are working at." },
  { work: "closing", key: "pump.closing", title: "Shift Closing", icon: ClipboardCheck, sectionId: "operations", note: "Cash handed over, shifts and days closed, and the vouchers they posted." },
  { work: "dip", key: "pump.dip", title: "Tank Dip", icon: Gauge, sectionId: "operations", note: "Dips, density, tanker receipts and their checks." },
  { work: "foc", key: "pump.foc", title: "Fuel On Call", icon: Truck, sectionId: "operations", note: "Delivery orders for the bowser; each trip is a shift of the Fuel On Call branch." },
  { work: "reports", key: "pump.reports", title: "Petroleum reports", icon: BookOpenCheck, sectionId: "operations", note: "DSR, settlements, stock reconciliation and MIS. A report row opens its shift and its source vouchers." },
];

type Page = Omit<MenuItem, "scope" | "create">;

/** Every Petroleum page once: [Business menu section, work group or none for a master, page]. */
export const PUMP_DESTINATIONS: [BusinessSection, PumpWork | null, Page][] = [
  ["vouchers", "daily", { key: "pump.day-start", title: "Day Start", path: "pump/day-start", resource: "pump.day", icon: CalendarClock, description: "Start the operating day: EOD number, manager in charge, hours, shifts and rates; Past Days Records." }],
  ["vouchers", "daily", { key: "pump.tank-position", title: "Tank Position", path: "pump/tank-position", resource: "pump.day", icon: Gauge, description: "Each tank's morning ATG reading, manual dip, stock and density." }],
  ["vouchers", "daily", { key: "pump.meter-reading", title: "Meter Reading", path: "pump/meter-reading", resource: "pump.day", icon: Gauge, description: "The morning opening of each nozzle, by dispenser." }],
  ["reports", "daily", { key: "pump.daily-mis", title: "MIS Report", path: "pump/daily-mis", resource: "pump.day", icon: BookOpenCheck, description: "Previous day sale, today's opening stock and rates of the RO." }],
  ["vouchers", "fixed", { key: "pump.days", title: "Pump days and shifts", path: "pump/days", resource: "pump.day", icon: Fuel, description: "Open the day and its shifts, enter meter readings, bills, tenders and credit slips." }],
  ["reports", "fixed", { key: "pump.shift-records", title: "Shift Sale Records", path: "pump/shift-records", resource: "pump.shift", icon: BookOpenCheck, description: "Every shift with its litres, nozzle sale, dues and payments; View opens the shift." }],
  ["vouchers", "closing", { key: "pump.closing", title: "Shift and day closing", path: "pump/closing", resource: "pump.day", icon: ClipboardCheck, description: "Close shifts and the day, accept cash handed over and see the vouchers each posted." }],
  ["vouchers", "dip", { key: "pump.dips", title: "Tank dips", path: "pump/dips", resource: "pump.dip", icon: Gauge, description: "Tank dips against the book, checked by a second person; density and tanker receipts." }],
  ["vouchers", "foc", { key: "pump.orders", title: "Delivery orders", path: "pump/orders", resource: "pump.shift", icon: Truck, description: "Fuel On Call deliveries booked before a trip." }],
  ["reports", "reports", { key: "pump.dsr", title: "Daily Stock Register (DSR)", path: "pump/dsr", resource: "pump.shift", icon: BookOpenCheck, description: "Each tank's opening, receipts, sales, book and closing dip by day." }],
  ["reports", "reports", { key: "pump.settlements", title: "Settlement", path: "pump/settlements", resource: "pump.day", icon: Landmark, description: "Card, UPI and fleet card settlements against what was tendered." }],
  ["reports", "reports", { key: "pump.stock-check", title: "Stock reconciliation", path: "pump/stock-check", resource: "pump.dip", icon: Scale, description: "Book stock against the last accepted dip of each tank." }],
  ["reports", "reports", { key: "pump.report", title: "Petroleum MIS", path: "pump/report", resource: "pump.shift", icon: BookOpenCheck, description: "Closed shifts by product, tank, tender, salesman and trip, margin and shortages; each row opens its shift and vouchers." }],
  ["masters", null, { key: "pump.mops", title: "Transaction modes", path: "pump/mops", resource: "pump.shift", icon: Landmark, description: "Sales By MOP: tenders, adjustment and allocation modes of a branch, with the standard list." }],
  ["masters", null, { key: "pump.staff-roles", title: "Pump staff roles", path: "pump/staff-roles", resource: "pump.shift", icon: Landmark, description: "Day managers, supervisors, DSMs and drivers of a branch, for the person categories." }],
  ["masters", null, { key: "pump.expense-items", title: "Expense heads", path: "pump/expense-items", resource: "pump.shift", icon: Landmark, description: "Expense heads and their particulars, each with its expense account." }],
  ["masters", null, { key: "pump.fleet-cards", title: "Fleet cards", path: "pump/fleet-cards", resource: "pump.shift", icon: Landmark, description: "Fleet customers' cards and your own (Own Party) cards of a branch." }],
  ["masters", null, { key: "pump.setup", title: "Petroleum masters", path: "pump/setup", resource: "pump.setup", icon: Fuel, description: "Tanks, nozzles, dispensers and pump rates of a branch." }],
];

/** The Petroleum masters the Master Dashboard lists, each a part of the masters page. */
export const PUMP_MASTERS = {
  module: "pump",
  title: "Petroleum masters",
  resource: "pump.setup",
  links: [
    { title: "Tanks", path: "pump/setup#tanks" },
    { title: "Nozzles", path: "pump/setup#nozzles" },
    { title: "Dispensers", path: "pump/setup#dispensers" },
    { title: "Pump rates", path: "pump/setup#rates" },
    { title: "Transaction modes (Sales By MOP)", path: "pump/mops" },
    { title: "Fleet cards", path: "pump/fleet-cards" },
    { title: "Pump staff roles", path: "pump/staff-roles" },
    { title: "Expense heads", path: "pump/expense-items" },
  ],
};

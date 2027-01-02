import { BookOpenCheck, CalendarClock, Fuel, Gauge, Truck } from "lucide-react";

import type { BusinessSection, MenuItem, SectionId } from "./menu";

/**
 * Petroleum Moving Pump (Fuel On Call Delivery) pages: a plug-in business module of its own, kept in
 * this file so that a build without it (SPJ_MODULES) drops it entirely. Every page keeps its own VIEW
 * right; the server checks the module and the right on every call.
 */
export type MpumpWork = "daily" | "shift" | "stock";

export const MPUMP_WORK_GROUPS: { work: MpumpWork; key: string; title: string; icon: typeof Truck; sectionId: SectionId; note: string }[] = [
  { work: "daily", key: "mpump.daily", title: "Moving Pump Daily Update", icon: CalendarClock, sectionId: "operations", note: "Fuel On Call Delivery: Day Start, tanker position, morning meters and the MIS." },
  { work: "shift", key: "mpump.shift", title: "Moving Pump Shift Update", icon: Fuel, sectionId: "operations", note: "Shift Sale Records, Tanker Detail and each tanker's test, transfer, sale and shortage/excess." },
  { work: "stock", key: "mpump.stock", title: "Moving Pump Stock", icon: Truck, sectionId: "operations", note: "What each tanker and storage tank holds, filled from the branch's stock." },
];

type Page = Omit<MenuItem, "scope" | "create">;

export const MPUMP_DESTINATIONS: [BusinessSection, MpumpWork | null, Page][] = [
  ["vouchers", "daily", { key: "mpump.day-start", title: "Moving Pump Day Start", path: "mpump/day-start", resource: "mpump.day", icon: CalendarClock, description: "Start the Fuel On Call day: EOD number, day manager and rates; Past Days Records." }],
  ["vouchers", "daily", { key: "mpump.tank-position", title: "Moving Pump Tank Position", path: "mpump/tank-position", resource: "mpump.day", icon: Gauge, description: "Each tanker's and storage tank's morning ATG reading, dip, stock and density." }],
  ["vouchers", "daily", { key: "mpump.meter-reading", title: "Moving Pump Meter Reading", path: "mpump/meter-reading", resource: "mpump.day", icon: Gauge, description: "The opening of each tanker's and metered unit's meter." }],
  ["reports", "daily", { key: "mpump.mis", title: "Moving Pump MIS Report", path: "mpump/mis", resource: "mpump.day", icon: BookOpenCheck, description: "Previous day sale, today's opening stock and rates of the Fuel On Call RO." }],
  ["vouchers", "shift", { key: "mpump.shifts", title: "Moving Pump Shift Sale Records", path: "mpump/shifts", resource: "mpump.shift", icon: Fuel, description: "Open the shift; each shift's sale litres and amount; View opens its Tanker Detail." }],
  ["vouchers", "stock", { key: "mpump.unit-stock", title: "Moving Pump unit stock", path: "mpump/stock", resource: "mpump.stock", icon: Truck, description: "Fill a tanker or storage tank from the branch stock; each unit's litres." }],
  ["masters", null, { key: "mpump.money-masters", title: "Moving Pump money masters", path: "mpump/money-masters", resource: "mpump.setup", icon: Truck, description: "Transaction modes, expense heads, fleet cards and the posting accounts." }],
  ["masters", null, { key: "mpump.setup", title: "Moving Pump masters", path: "mpump/setup", resource: "mpump.setup", icon: Truck, description: "RO and products, tankers and units with their charts, staff roles and rates." }],
];

export const MPUMP_MASTERS = {
  module: "mpump",
  title: "Moving Pump masters",
  resource: "mpump.setup",
  links: [
    { title: "RO and products", path: "mpump/setup#branch" },
    { title: "Tankers and units", path: "mpump/setup#units" },
    { title: "Staff roles", path: "mpump/setup#staff" },
    { title: "Rates", path: "mpump/setup#rates" },
    { title: "Posting accounts", path: "mpump/money-masters#accounts" },
    { title: "Transaction modes", path: "mpump/money-masters#modes" },
    { title: "Expense heads", path: "mpump/money-masters#expenses" },
    { title: "Fleet cards", path: "mpump/money-masters#cards" },
  ],
};

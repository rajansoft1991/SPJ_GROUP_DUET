import { Fuel } from "lucide-react";

import type { BusinessSection, MenuItem } from "./menu";

/**
 * Fuel station pages (Duet D3, plug-in module). Kept in their own file so that a build without the
 * module (next.config.ts, SPJ_MODULES) drops it entirely: menu.ts reads it only on a branch that
 * NEXT_PUBLIC_SPJ_MODULE_PUMP makes dead in such a build.
 */
export const PUMP_DESTINATIONS: [BusinessSection, Omit<MenuItem, "scope" | "create">][] = [
  ["registers", { key: "pump.days", title: "Pump days and shifts", path: "pump/days", resource: "pump.day", icon: Fuel, description: "Open and close pump days and shifts, with meter readings and the close check." }],
  ["registers", { key: "pump.orders", title: "Delivery orders", path: "pump/orders", resource: "pump.shift", icon: Fuel, description: "Fuel On Call deliveries booked before a trip." }],
  ["registers", { key: "pump.dips", title: "Tank dips", path: "pump/dips", resource: "pump.dip", icon: Fuel, description: "Tank dips against the book, checked by a second person." }],
  ["reports", { key: "pump.report", title: "Pump register", path: "pump/report", resource: "pump.shift", icon: Fuel, description: "Closed shifts by product, tank, tender and salesman." }],
  ["masters", { key: "pump.setup", title: "Pump setup", path: "pump/setup", resource: "pump.setup", icon: Fuel, description: "Tanks, nozzles and pump rates of a branch." }],
];

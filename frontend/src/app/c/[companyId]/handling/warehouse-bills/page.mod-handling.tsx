import type { Metadata } from "next";
import { HandlingWarehouseBillsView } from "@/components/handling/handling";

export const metadata: Metadata = { title: "Warehouse bills" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <HandlingWarehouseBillsView />;
}

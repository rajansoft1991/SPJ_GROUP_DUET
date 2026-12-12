import type { Metadata } from "next";
import { StockDocPrintRoute } from "@/components/inventory/routes";

export const metadata: Metadata = { title: "Print transfer" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <StockDocPrintRoute kind="transfer" />;
}

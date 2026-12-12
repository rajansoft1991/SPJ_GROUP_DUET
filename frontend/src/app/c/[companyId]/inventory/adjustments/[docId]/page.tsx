import type { Metadata } from "next";
import { StockDocDetailRoute } from "@/components/inventory/routes";

export const metadata: Metadata = { title: "Stock adjustment" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <StockDocDetailRoute kind="adjustment" />;
}

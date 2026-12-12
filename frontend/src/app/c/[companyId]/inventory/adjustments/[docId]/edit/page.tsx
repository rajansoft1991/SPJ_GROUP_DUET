import type { Metadata } from "next";
import { StockDocEditRoute } from "@/components/inventory/routes";

export const metadata: Metadata = { title: "Edit adjustment" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <StockDocEditRoute kind="adjustment" />;
}

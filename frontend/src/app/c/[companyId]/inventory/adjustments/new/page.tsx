import type { Metadata } from "next";
import { StockDocFormView } from "@/components/inventory/doc-form";

export const metadata: Metadata = { title: "New stock adjustment" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <StockDocFormView kind="adjustment" />;
}

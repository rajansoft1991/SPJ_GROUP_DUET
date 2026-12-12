import type { Metadata } from "next";
import { InvoicePrintRoute } from "@/components/sales/routes";

export const metadata: Metadata = { title: "Print invoice" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <InvoicePrintRoute />;
}

import type { Metadata } from "next";
import { InvoiceDetailRoute } from "@/components/sales/routes";

export const metadata: Metadata = { title: "Sales invoice" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <InvoiceDetailRoute />;
}

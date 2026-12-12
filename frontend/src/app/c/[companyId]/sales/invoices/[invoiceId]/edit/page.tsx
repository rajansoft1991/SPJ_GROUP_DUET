import type { Metadata } from "next";
import { InvoiceEditRoute } from "@/components/sales/routes";

export const metadata: Metadata = { title: "Edit invoice" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <InvoiceEditRoute />;
}

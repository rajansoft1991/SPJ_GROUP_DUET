import type { Metadata } from "next";
import { InvoiceFormView } from "@/components/sales/invoice-form";

export const metadata: Metadata = { title: "New sales invoice" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <InvoiceFormView />;
}

import type { Metadata } from "next";
import { InvoiceFormView } from "@/components/sales/invoice-form";

export const metadata: Metadata = { title: "New sales invoice" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

// ?challan=<id>: Create Invoice from a posted delivery challan (Duet D2.5).
export default async function Page({ searchParams }: { searchParams: Promise<{ challan?: string }> }) {
  const { challan } = await searchParams;
  return <InvoiceFormView challanId={challan} />;
}

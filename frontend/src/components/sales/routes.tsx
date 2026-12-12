"use client";

import { useParams } from "next/navigation";
import { InvoiceDetailView } from "./invoice-detail";
import { InvoiceFormView } from "./invoice-form";
import { InvoicePrintView } from "./invoice-print";

// The invoice id comes from the address; keyed on it so moving between invoices starts fresh.

export function InvoiceDetailRoute() {
  const { invoiceId } = useParams<{ invoiceId: string }>();
  return <InvoiceDetailView key={invoiceId} invoiceId={invoiceId} />;
}

export function InvoiceEditRoute() {
  const { invoiceId } = useParams<{ invoiceId: string }>();
  return <InvoiceFormView key={invoiceId} invoiceId={invoiceId} />;
}

export function InvoicePrintRoute() {
  const { invoiceId } = useParams<{ invoiceId: string }>();
  return <InvoicePrintView key={invoiceId} invoiceId={invoiceId} />;
}

"use client";

import { ModulePage } from "@/components/documents/shared";
import type { Crumb } from "@/components/shell/page-header";
import { Badge } from "@/components/ui/display";
import { BILLING_LABEL, RECEIPT_RESOURCE, type Billing } from "@/lib/receipts";

export { fieldErrors, formatDate, formError, Loaded, Segmented } from "@/components/admin/shared";
export { Lookup, Pager, StatusBadge } from "@/components/documents/shared";

/** Frame of every goods receipt page: needs the purchase module and View on receipts, here or at some branch. */
export function ReceiptPage(props: {
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
  bare?: boolean;
  /** An entry form: opens with View at any branch, because the form keeps its own branch. */
  entry?: boolean;
}) {
  return <ModulePage module="purchase" resource={RECEIPT_RESOURCE} {...props} />;
}

export function BillingBadge({ billing }: { billing: Billing }) {
  return <Badge tone={billing === "full" ? "success" : billing === "part" ? "warning" : "outline"}>{BILLING_LABEL[billing]}</Badge>;
}

export const addressText = (a: Partial<Record<string, string>> | undefined) =>
  [a?.line1, a?.line2, a?.city, a?.postalCode].filter(Boolean).join(", ");

"use client";

import { ModulePage } from "@/components/documents/shared";
import type { Crumb } from "@/components/shell/page-header";
import { Card } from "@/components/ui/display";

export { fieldErrors, formatDate, formError, Loaded, Segmented } from "@/components/admin/shared";
export { Lookup, Pager, useDebounced } from "@/components/documents/shared";
export { BranchFilter, useDefaultBranch } from "@/components/hr/shared";

/** Frame of every point-of-sale page: needs the module and View on the resource, here or at some branch. */
export function POSPage(props: {
  resource: string;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
  bare?: boolean;
}) {
  return <ModulePage module="pos" {...props} />;
}

export function Stat({ label, value, hint, tone }: { label: string; value: string; hint?: string; tone?: "danger" | "success" }) {
  return (
    <Card className="p-4">
      <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">{label}</p>
      <p className={`mt-1 text-lg font-semibold tabular-nums ${tone === "danger" ? "text-destructive" : tone === "success" ? "text-success" : ""}`}>{value}</p>
      {hint && <p className="text-[0.8125rem] text-muted-foreground">{hint}</p>}
    </Card>
  );
}

export function Info({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div>
      <dt className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 font-medium">{value}</dd>
    </div>
  );
}

/** How a sale was paid, in a few words: "Cash ₹300 · UPI ₹57". */
export function payments(s: { cash: string; upi: string; card: string }, money: (v: string) => string) {
  const parts: string[] = [];
  if (Number(s.cash) !== 0) parts.push(`Cash ₹${money(s.cash)}`);
  if (Number(s.upi) !== 0) parts.push(`UPI ₹${money(s.upi)}`);
  if (Number(s.card) !== 0) parts.push(`Card ₹${money(s.card)}`);
  return parts.join(" · ") || "—";
}

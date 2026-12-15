"use client";

import { ModulePage } from "@/components/documents/shared";
import type { Crumb } from "@/components/shell/page-header";
import { cn } from "@/lib/utils";
import { drCr, usualSide, type Nature } from "@/lib/finance";

export { fieldErrors, formatDate, formError, Loaded, Segmented } from "@/components/admin/shared";
export { Lookup, Pager, StatusBadge, useDebounced } from "@/components/documents/shared";

/** Frame of every finance page: needs the module and View on the resource, here or at some branch. */
export function FinancePage(props: {
  resource: string;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
  bare?: boolean;
  /** An entry form: opens with View at any branch, because the form keeps its own branch. */
  entry?: boolean;
}) {
  return <ModulePage module="finance" {...props} />;
}

/** Frame of the financial statements, under Reports. */
export function ReportsPage(props: {
  resource: string;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
  bare?: boolean;
}) {
  return <ModulePage module="reports" {...props} />;
}

/** A balance as "Dr" or "Cr", muted when nil and amber when on the unusual side for the account. */
export function Balance({ value, nature, className }: { value: string; nature?: Nature; className?: string }) {
  const nil = !/[1-9]/.test(value);
  const odd = !!nature && !usualSide(nature, value);
  return (
    <span
      className={cn("whitespace-nowrap tabular-nums", nil && "text-muted-foreground", odd && "underline decoration-warning decoration-2 underline-offset-4", className)}
      title={odd ? "On the unusual side for this kind of account" : undefined}
    >
      {drCr(value)}
    </span>
  );
}

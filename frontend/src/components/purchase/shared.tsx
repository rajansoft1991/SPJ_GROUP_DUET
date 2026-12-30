"use client";

import { ModulePage } from "@/components/documents/shared";
import type { Crumb } from "@/components/shell/page-header";

export { fieldErrors, formatDate, formError, Loaded, Segmented } from "@/components/admin/shared";
export { addDays, Lookup, Pager, StatusBadge, useDebounced } from "@/components/documents/shared";

/** Frame of every purchase page: needs the module and View on the resource, here or at some branch. */
export function PurchasePage(props: {
  resource: string;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
  /** No page header: the page draws its own. */
  bare?: boolean;
  /** An entry form: opens with View at any branch, because the form keeps its own branch. */
  entry?: boolean;
  root?: string;
}) {
  return <ModulePage module="purchase" {...props} />;
}

/** State 96 is "export" on a sale; for a supplier it means the supplier is abroad. */
export const supplierStateLabel = (code: string, name: string) => (code === "96" ? "Outside India" : name);

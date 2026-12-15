"use client";

import { ModulePage } from "@/components/documents/shared";
import type { Crumb } from "@/components/shell/page-header";
import type { OrderKind } from "@/lib/orders";

export { fieldErrors, formatDate, formError, Loaded, Segmented } from "@/components/admin/shared";
export { addDays, Lookup, Pager, StatusBadge } from "@/components/documents/shared";

/** Frame of every order page: needs the module and View on the kind's resource, here or at some branch. */
export function OrderPage(props: {
  kind: OrderKind;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
  bare?: boolean;
  /** An entry form: opens with View at any branch, because the form keeps its own branch. */
  entry?: boolean;
}) {
  const { kind, ...rest } = props;
  return <ModulePage module={kind.module} resource={kind.resource} {...rest} />;
}

export const moduleLabel = (k: OrderKind) => (k.module === "sales" ? "Sales" : "Purchase");

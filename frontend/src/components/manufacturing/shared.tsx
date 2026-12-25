"use client";

import { ModulePage } from "@/components/documents/shared";
import type { Crumb } from "@/components/shell/page-header";

export { fieldErrors, formatDate, formError, Loaded, Segmented, today } from "@/components/admin/shared";
export { Lookup, Pager, useDebounced } from "@/components/documents/shared";
export { BranchFilter, useDefaultBranch } from "@/components/hr/shared";
export { useSeesCost } from "@/components/inventory/shared";

/** Frame of every manufacturing page: needs the module and View on the resource, here or at some branch. */
export function MfgPage(props: {
  resource: string;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
  bare?: boolean;
}) {
  return <ModulePage module="manufacturing" {...props} />;
}

"use client";

import { ModulePage } from "@/components/documents/shared";
import type { Crumb } from "@/components/shell/page-header";
import type { NoteKind } from "@/lib/notes";

export { fieldErrors, formatDate, formError, Loaded, Segmented } from "@/components/admin/shared";
export { Lookup, Pager, StatusBadge } from "@/components/documents/shared";

/** Frame of every note page: needs the module and View on the kind's resource, here or at some branch. */
export function NotePage(props: {
  kind: NoteKind;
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

export const moduleLabel = (k: NoteKind) => (k.module === "sales" ? "Sales" : "Purchase");

export const addressText = (a: Partial<Record<string, string>> | undefined) =>
  [a?.line1, a?.line2, a?.city, a?.postalCode].filter(Boolean).join(", ");

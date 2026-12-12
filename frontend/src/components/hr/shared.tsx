"use client";

import { ModulePage } from "@/components/documents/shared";
import type { Crumb } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { Select } from "@/components/ui/controls";
import type { BranchRef } from "@/lib/hr";

export { fieldErrors, formatDate, formError, Loaded, Segmented, today } from "@/components/admin/shared";
export { Pager, useDebounced } from "@/components/documents/shared";

type PageProps = {
  resource: string;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
  bare?: boolean;
};

/** Frame of every HR page: needs the module and View on the resource, here or at some branch. */
export function HrPage(props: PageProps) {
  return <ModulePage module="hr" {...props} />;
}

/** Frame of every payroll page. */
export function PayrollPage(props: PageProps) {
  return <ModulePage module="payroll" {...props} />;
}

/**
 * Picks a branch to look at when the top bar shows all branches. With a working branch chosen,
 * the server answers for that branch only, so the picker is not shown.
 */
export function BranchFilter({
  branches,
  value,
  onChange,
  allLabel = "All branches",
  id = "branch-filter",
}: {
  branches: BranchRef[] | undefined;
  value: string;
  onChange: (v: string) => void;
  allLabel?: string | null;
  id?: string;
}) {
  const { branchId } = useCompany();
  if (branchId || !branches || branches.length < 2) return null;
  return (
    <Select id={id} aria-label="Branch" className="h-9 w-auto min-w-44" value={value} onChange={(e) => onChange(e.target.value)}>
      {allLabel !== null && <option value="">{allLabel}</option>}
      {branches.map((b) => (
        <option key={b.id} value={b.id}>
          {b.name}
        </option>
      ))}
    </Select>
  );
}

/** The branch a new record goes to: the working branch, or the only one allowed, or the user's pick. */
export function useDefaultBranch(allowed: BranchRef[]) {
  const { branchId } = useCompany();
  if (branchId && allowed.some((b) => b.id === branchId)) return branchId;
  return allowed.length === 1 ? allowed[0].id : (allowed[0]?.id ?? "");
}

"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Lock } from "lucide-react";
import { api } from "@/lib/api";
import { useCompany } from "@/components/shell/context";
import { Select } from "@/components/ui/controls";
import { EmptyState } from "@/components/ui/controls";
import { Card } from "@/components/ui/display";
import { Field } from "@/components/ui/form";

/** The Moving Pump screens' calls: every path is under /c/{companyId}/mpump. */
export function useMp<T>(path: string, enabled = true) {
  const { companyId } = useCompany();
  return useQuery({ queryKey: ["mpump", companyId, path], queryFn: ({ signal }) => api<T>(`/c/${companyId}/mpump/${path}`, { signal }), enabled });
}

export function useMpCall() {
  const { companyId } = useCompany();
  const qc = useQueryClient();
  return {
    call: <T,>(path: string, method: "POST" | "PUT", body?: unknown) => api<T>(`/c/${companyId}/mpump/${path}`, { method, body }),
    refresh: () => qc.invalidateQueries({ queryKey: ["mpump", companyId] }),
  };
}

export function useMpAllowed(res: string) {
  const { perms } = useCompany();
  return perms.modules.includes("mpump") && !!perms.permissions[res]?.includes("VIEW");
}

export function MpNoAccess() {
  return <Card className="mx-auto mt-10 max-w-lg"><EmptyState icon={<Lock />} title="No access">The Moving Pump module is off here, or you have no right to view it.</EmptyState></Card>;
}

export function MpBranchPick({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { company } = useCompany();
  return (
    <div className="max-w-xs">
      <Field label="Branch" htmlFor="mp-branch">
        <Select id="mp-branch" value={value} onChange={(e) => onChange(e.target.value)}>
          {company.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select>
      </Field>
    </div>
  );
}

export const UNIT_KIND_LABELS: Record<string, string> = { tanker: "Tanker", storage: "Storage tank", metered: "Metered point", logical: "Logical unit" };
export const ROLE_LABELS: Record<string, string> = { day_manager: "Day Manager", supervisor: "Supervisor", dsm: "DSM", driver: "Driver" };

"use client";

import { createContext, useContext, useEffect, useRef, useState } from "react";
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

/**
 * MP-01: the forms of a shift that hold unsaved input, kept by key (a money voucher's kind, or a
 * tanker's tab). A draft survives switching tanker, tab or voucher, and the shift does not close
 * while any draft is open. A form clears its draft only for what the server confirmed.
 */
export type MpDraft = { label: string; value: Record<string, string> };
export type MpDrafts = { get: (key: string) => Record<string, string> | undefined; put: (key: string, d: MpDraft | null) => void };
export const MpDraftContext = createContext<MpDrafts>({ get: () => undefined, put: () => {} });

const same = (a: Record<string, string>, b: Record<string, string>) => JSON.stringify(a) === JSON.stringify(b);

/**
 * A form's values as a draft: they start from the draft kept for the key, if any. set records them
 * as unsaved while they differ from the form's baseline; confirm, after a save the server accepted,
 * clears only the fields still holding what was sent (newer typing stays) and makes the rest the
 * new baseline.
 */
export function useDraft(key: string, label: string, initial: Record<string, string>) {
  const ctx = useContext(MpDraftContext);
  const [base, setBase] = useState(initial);
  const [f, setLocal] = useState<Record<string, string>>(() => ctx.get(key) ?? initial);
  const set = (next: Record<string, string>) => { setLocal(next); ctx.put(key, same(next, base) ? null : { label, value: next }); };
  // The latest values, so a late answer compares with what is typed now, not what was typed then.
  const latest = useRef(f);
  useEffect(() => { latest.current = f; }, [f]);
  const confirm = (sent: Record<string, string>, cleared: Record<string, string>) => {
    const cur = latest.current;
    const next = { ...cur };
    for (const [k, v] of Object.entries(cleared)) if (cur[k] === sent[k]) next[k] = v;
    const baseline = { ...sent, ...cleared };
    setBase(baseline);
    setLocal(next);
    ctx.put(key, same(next, baseline) ? null : { label, value: next });
  };
  return { f, set, confirm, dirty: !same(f, base) };
}

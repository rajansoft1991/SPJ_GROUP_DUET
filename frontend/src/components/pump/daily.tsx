"use client";

import Link from "next/link";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { Loaded, fieldErrors, formError } from "@/components/admin/shared";
import { can } from "@/lib/permissions";
import { BranchPick, NoAccess, useAllowed, usePump, usePumpCall } from "./pump";
import { RecordsTable, dmy, istClock, istTime, type RecordCol } from "./records";

/*
 * Petroleum Fixed Pump, Daily Update A1: Day Start and the Past Days Records register (Rajan's prompt
 * of 30 Dec 2026). The server checks every rule (EOD number once per pump, a manager working that
 * day, 1 to 5 shifts, rates equal to the rate master at the start, days in order); this screen only
 * shows its answer at the field it is about.
 */

export type DayRow = {
  id: string; day: string; status: string; openedBy: string | null; openedAt: string; closedBy: string | null; closedAt: string | null;
  shifts: { id: string; no: number; status: string }[];
  ref: string | null; eodNo: number | null; managerId: string | null; manager: string | null; startAt: string | null; endAt: string | null;
  shiftsPlanned: number | null; rates: { itemId: string; item: string; rate: string }[]; updatedBy: string | null; updatedAt: string | null;
};
type NewDay = { day: string; eodNo: number; managerId: string | null; startTime: string; endTime: string; shifts: number; rates: { itemId: string; item: string; rate: string }[] };
type Staff = { id: string; code: string; name: string; atBranch: boolean };

type Form = { id?: string; ref?: string | null; day: string; eodNo: string; managerId: string; startTime: string; endTime: string; shifts: string; rates: { itemId: string; item: string; rate: string }[]; readOnly?: boolean };

const fromRow = (d: DayRow, readOnly: boolean): Form => ({
  id: d.id, ref: d.ref, day: d.day, eodNo: d.eodNo ? String(d.eodNo) : "", managerId: d.managerId ?? "",
  startTime: istClock(d.startAt) || "06:00", endTime: istClock(d.endAt) || "05:59", shifts: String(d.shiftsPlanned ?? d.shifts.length ?? 1), rates: d.rates, readOnly,
});

export function DayStartView() {
  const { company, companyId, branchId, perms, href } = useCompany();
  const allowed = useAllowed("pump.day");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const days = usePump<{ days: DayRow[] }>(`days?branch=${branch}`, allowed && !!branch);
  const staff = usePump<{ staff: Staff[] }>(`staff?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = usePumpCall();
  const [form, setForm] = useState<Form | null>(null);
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const prefill = async () => {
    try {
      const n = await api<NewDay>(`/c/${companyId}/pump/days/new?branch=${branch}`);
      setForm({ day: n.day, eodNo: String(n.eodNo), managerId: n.managerId ?? "", startTime: n.startTime, endTime: n.endTime, shifts: String(n.shifts), rates: n.rates });
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };
  const save = useMutation({
    mutationFn: (f: Form) => {
      const body = { branchId: branch, day: f.day, eodNo: Number(f.eodNo), managerId: f.managerId, startTime: f.startTime, endTime: f.endTime, shifts: Number(f.shifts),
        rates: Object.fromEntries(f.rates.map((r) => [r.itemId, r.rate])) };
      return f.id ? call(`days/${f.id}`, "PUT", body) : call<{ id: string }>("days", "POST", body);
    },
    onSuccess: () => { toast.success(form?.id ? "Day Start saved." : "Day started."); setForm(null); refresh(); },
  });
  if (!allowed) return <NoAccess />;
  const mayCreate = can(perms, "pump.day", "CREATE");
  const mayEdit = can(perms, "pump.day", "EDIT");
  const fe = fieldErrors(save.error);
  const products = Array.from(new Map((days.data?.days ?? []).flatMap((d) => d.rates.map((r) => [r.itemId, r.item] as const))).entries());
  const cols: RecordCol<DayRow>[] = [
    { label: "EOD Status", cell: (d) => <Badge tone={d.status === "open" ? "warning" : "success"}>{d.status === "open" ? "Open" : "Closed"}</Badge>, text: (d) => (d.status === "open" ? "Open" : "Closed") },
    { label: "Day Update Ref No", cell: (d) => d.ref ?? "" },
    { label: "EOD No.", cell: (d) => (d.eodNo ? String(d.eodNo) : ""), sort: (d) => String(d.eodNo ?? 0).padStart(8, "0"), numeric: true },
    { label: "EOD Date", cell: (d) => dmy(d.day), sort: (d) => d.day },
    { label: "Start Time", cell: (d) => istTime(d.startAt), sort: (d) => d.startAt ?? "" },
    { label: "End Time", cell: (d) => istTime(d.endAt), sort: (d) => d.endAt ?? "" },
    { label: "Manager", cell: (d) => d.manager ?? "" },
    { label: "Total Shift", cell: (d) => (d.shiftsPlanned ? `${d.shifts.length} of ${d.shiftsPlanned}` : String(d.shifts.length)), numeric: true },
    ...products.map(([id, item]): RecordCol<DayRow> => ({ label: `${item} Rate`, cell: (d) => d.rates.find((r) => r.itemId === id)?.rate ?? "", numeric: true })),
    { label: "Entry User", cell: (d) => d.openedBy ?? "" },
    { label: "Entry Date & Time", cell: (d) => istTime(d.openedAt), sort: (d) => d.openedAt },
    { label: "Modified User", cell: (d) => d.updatedBy ?? "" },
    { label: "Modified Date & Time", cell: (d) => istTime(d.updatedAt), sort: (d) => d.updatedAt ?? "" },
  ];
  const set = (p: Partial<Form>) => form && setForm({ ...form, ...p });
  const overnight = form && form.endTime && form.startTime && form.endTime <= form.startTime;
  return (
    <div className="space-y-4">
      <PageHeader title="Day Start" description="Daily Update: start the pump's operating day with its EOD number, manager in charge, hours, shifts and the rate of each product. A day may run overnight."
        actions={mayCreate && !form ? <Button onClick={prefill}>New Day Start</Button> : undefined} />
      <BranchPick value={branch} onChange={(v) => { setBranch(v); setForm(null); }} />
      {form && (
        <Card className="space-y-3 p-4" data-day-start>
          <h2 className="font-medium">{form.readOnly ? "Day Start (view)" : form.id ? "Correct Day Start" : "New Day Start"}</h2>
          {save.error && formError(save.error, ["day", "eodNo", "managerId", "startTime", "endTime", "shifts", ...form.rates.map((r) => `rates.${r.itemId}`)]) &&
            <Alert tone="error" title="Not saved">{formError(save.error, ["day", "eodNo", "managerId", "startTime", "endTime", "shifts", ...form.rates.map((r) => `rates.${r.itemId}`)])}</Alert>}
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <Field label="Day Update Reference Number" htmlFor="ds-ref"><Input id="ds-ref" value={form.ref ?? "Given on save"} readOnly disabled /></Field>
            <Field label="EOD Number" htmlFor="ds-eod" error={fe.eodNo}><Input id="ds-eod" inputMode="numeric" value={form.eodNo} disabled={form.readOnly} onChange={(e) => set({ eodNo: e.target.value.replace(/\D/g, "") })} /></Field>
            <Field label="EOD Date" htmlFor="ds-day" error={fe.day}><Input id="ds-day" type="date" max={today} value={form.day} disabled={form.readOnly || !!form.id} onChange={(e) => set({ day: e.target.value })} /></Field>
            <Field label="Day Manager Incharge" htmlFor="ds-mgr" error={fe.managerId}>
              <Select id="ds-mgr" value={form.managerId} disabled={form.readOnly} onChange={(e) => set({ managerId: e.target.value })}>
                <option value="">Choose…</option>
                {(staff.data?.staff ?? []).map((s) => <option key={s.id} value={s.id}>{s.name} ({s.code})</option>)}
              </Select>
            </Field>
            <Field label="EOD Start Time" htmlFor="ds-start" error={fe.startTime}><Input id="ds-start" type="time" value={form.startTime} disabled={form.readOnly} onChange={(e) => set({ startTime: e.target.value })} /></Field>
            <Field label={overnight ? "EOD End Time (next date)" : "EOD End Time"} htmlFor="ds-end" error={fe.endTime}><Input id="ds-end" type="time" value={form.endTime} disabled={form.readOnly} onChange={(e) => set({ endTime: e.target.value })} /></Field>
            <Field label="Shift Operated in EOD" htmlFor="ds-shifts" error={fe.shifts}>
              <Select id="ds-shifts" value={form.shifts} disabled={form.readOnly} onChange={(e) => set({ shifts: e.target.value })}>
                {["1", "2", "3", "4", "5"].map((x) => <option key={x} value={x}>{x}</option>)}
              </Select>
            </Field>
            {form.rates.map((r, i) => (
              <Field key={r.itemId} label={`${r.item} Rate (₹/L)`} htmlFor={`ds-rate-${i}`} error={fe[`rates.${r.itemId}`]}>
                <Input id={`ds-rate-${i}`} inputMode="decimal" value={r.rate} disabled={form.readOnly || (!!form.id && (days.data?.days.find((d) => d.id === form.id)?.shifts.length ?? 0) > 0)}
                  onChange={(e) => set({ rates: form.rates.map((x, k) => (k === i ? { ...x, rate: e.target.value } : x)) })} />
              </Field>
            ))}
          </div>
          {form.rates.length === 0 && <p className="text-sm text-muted-foreground">No tank at this pump yet: add tanks and rates in Petroleum masters.</p>}
          <p className="text-xs text-muted-foreground">Rates come from the rate master in force at the start time. A new rate is set in Petroleum masters &gt; Rates, never here.</p>
          <div className="flex gap-2">
            {!form.readOnly && <Button loading={save.isPending} onClick={() => save.mutate(form)}>{form.id ? "Save" : "Start the day"}</Button>}
            <Button variant="outline" onClick={() => { setForm(null); save.reset(); }}>{form.readOnly ? "Close view" : "Cancel"}</Button>
          </div>
        </Card>
      )}
      <h2 className="text-lg font-medium">Past Days Records</h2>
      <Loaded query={days}>
        {(d) => (
          <RecordsTable name="Past Days Records" rows={d.days} cols={cols} rowKey={(x) => x.id} empty="No pump day yet."
            action={(x) => (
              <span className="flex gap-2">
                <button type="button" className="text-primary underline" onClick={() => setForm(fromRow(x, true))}>View</button>
                {x.status === "open" && mayEdit && <button type="button" className="text-primary underline" onClick={() => setForm(fromRow(x, false))}>Edit</button>}
                <Link className="text-primary underline" href={href(`pump/days?day=${x.day}`)}>Shifts</Link>
              </span>
            )} />
        )}
      </Loaded>
    </div>
  );
}

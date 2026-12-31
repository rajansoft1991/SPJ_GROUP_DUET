"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { api } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { Loaded, fieldErrors, formError } from "@/components/admin/shared";
import { can } from "@/lib/permissions";
import { RecordsTable, dmy, istTime, type RecordCol } from "@/components/pump/records";
import { STATE_TONE } from "@/components/pump/correction";
import { MpBranchPick, MpNoAccess, useMp, useMpAllowed, useMpCall } from "./shared";

/**
 * Moving Pump Daily Update (stage 1): Day Start with Past Days Records, Tank Position of each tanker and
 * storage tank, Morning Meter Reading of each metered unit and the MIS Report. A day runs 06:00:01 to
 * 05:59:59 the next date; one day of a branch is open at a time.
 */

export type MpDay = {
  id: string; ref: string; eodNo: number; day: string; status: string; correctionRound: number; state: string; managerId: string; manager: string;
  startAt: string; endAt: string; shiftsPlanned: number; shifts: number; rates: { itemId: string; item: string; rate: string }[];
  enteredBy: string | null; enteredAt: string; updatedBy: string | null; updatedAt: string | null; closedBy: string | null; closedAt: string | null;
};
export const mpDayEditable = (d?: { status: string }) => d?.status === "open" || d?.status === "correction";

type Form = { id?: string; ref?: string; day: string; eodNo: string; managerId: string; shifts: string; maxShifts: number; startAt?: string; endAt?: string;
  rates: { itemId: string; item: string; rate: string }[]; readOnly?: boolean };

export function MpDayStartView() {
  const { company, companyId, branchId, perms } = useCompany();
  const allowed = useMpAllowed("mpump.day");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const days = useMp<{ days: MpDay[] }>(`days?branch=${branch}`, allowed && !!branch);
  const managers = useMp<{ options: { id: string; name: string }[] }>(`people?branch=${branch}&role=day_manager`, allowed && !!branch);
  const { call, refresh } = useMpCall();
  const [form, setForm] = useState<Form | null>(null);
  const [blocked, setBlocked] = useState<string | null>(null);
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const prefill = async () => {
    try {
      const n = await api<{ day: string; eodNo: number; managerId: string | null; shifts: number; maxShifts: number; startAt: string; endAt: string; rates: Form["rates"]; openDay: string | null }>(`/c/${companyId}/mpump/days/new?branch=${branch}`);
      if (n.openDay) { setBlocked(`The day of ${dmy(n.openDay)} is still open. Close it before starting another day.`); return; }
      setBlocked(null);
      setForm({ day: n.day, eodNo: String(n.eodNo), managerId: n.managerId ?? "", shifts: String(n.shifts), maxShifts: n.maxShifts, startAt: n.startAt, endAt: n.endAt, rates: n.rates });
    } catch (e) {
      toast.error(e instanceof Error ? e.message : "Could not prepare Day Start.");
    }
  };
  const save = useMutation({
    mutationFn: (f: Form) => {
      const body = { branchId: branch, day: f.day, eodNo: Number(f.eodNo), managerId: f.managerId, shifts: Number(f.shifts), rates: Object.fromEntries(f.rates.map((r) => [r.itemId, r.rate])) };
      return f.id ? call(`days/${f.id}`, "PUT", body) : call<{ id: string }>("days", "POST", body);
    },
    onSuccess: () => { toast.success(form?.id ? "Day Start saved." : "Day started."); setForm(null); refresh(); },
  });
  const [correct, setCorrect] = useState<string | null>(null);
  const [reason, setReason] = useState("");
  const closeDay = useMutation({ mutationFn: (id: string) => call(`days/${id}/close`, "POST"), onSuccess: () => { toast.success("Day closed."); refresh(); },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Day not closed.") });
  const reopen = useMutation({ mutationFn: (id: string) => call(`days/${id}/reopen`, "POST", { reason }), onSuccess: () => { toast.success("Day opened for correction."); setCorrect(null); refresh(); } });
  if (!allowed) return <MpNoAccess />;
  const fe = fieldErrors(save.error);
  const products = Array.from(new Map((days.data?.days ?? []).flatMap((d) => d.rates.map((r) => [r.itemId, r.item] as const))).entries());
  const cols: RecordCol<MpDay>[] = [
    { label: "EOD Status", cell: (d) => <Badge tone={STATE_TONE[d.state] ?? "neutral"}>{d.state}{d.correctionRound ? ` (round ${d.correctionRound})` : ""}</Badge>, text: (d) => d.state },
    { label: "Day Update Ref No", cell: (d) => d.ref },
    { label: "EOD No.", cell: (d) => String(d.eodNo), sort: (d) => String(d.eodNo).padStart(8, "0"), numeric: true },
    { label: "EOD Date", cell: (d) => dmy(d.day), sort: (d) => d.day },
    { label: "Start Time", cell: (d) => istTime(d.startAt), sort: (d) => d.startAt },
    { label: "End Time", cell: (d) => istTime(d.endAt), sort: (d) => d.endAt },
    { label: "Manager", cell: (d) => d.manager },
    { label: "Total Shift", cell: (d) => `${d.shifts} of ${d.shiftsPlanned}`, numeric: true },
    ...products.map(([id, item]): RecordCol<MpDay> => ({ label: `${item} Rate`, cell: (d) => d.rates.find((r) => r.itemId === id)?.rate ?? "", numeric: true })),
    { label: "Entry User", cell: (d) => d.enteredBy ?? "" },
    { label: "Entry Date & Time", cell: (d) => istTime(d.enteredAt), sort: (d) => d.enteredAt },
    { label: "Modified User", cell: (d) => d.updatedBy ?? "" },
    { label: "Modified Date & Time", cell: (d) => istTime(d.updatedAt), sort: (d) => d.updatedAt ?? "" },
  ];
  const set = (p: Partial<Form>) => form && setForm({ ...form, ...p });
  const fromRow = (d: MpDay, readOnly: boolean): Form => ({ id: d.id, ref: d.ref, day: d.day, eodNo: String(d.eodNo), managerId: d.managerId, shifts: String(d.shiftsPlanned),
    maxShifts: d.shiftsPlanned, startAt: d.startAt, endAt: d.endAt, rates: d.rates, readOnly });
  const fields = ["day", "eodNo", "managerId", "shifts", ...(form?.rates ?? []).map((r) => `rates.${r.itemId}`)];
  return (
    <div className="space-y-4">
      <PageHeader title="Moving Pump Day Start" description="Daily Update of the Fuel On Call Delivery: the EOD number, the day manager in charge and each product's rate. The day runs 06:00:01 to 05:59:59 the next date."
        actions={can(perms, "mpump.day", "CREATE") && !form ? <Button onClick={prefill}>New Day Start</Button> : undefined} />
      <MpBranchPick value={branch} onChange={(v) => { setBranch(v); setForm(null); setBlocked(null); }} />
      {blocked && <Alert tone="info" title="Another day is open">{blocked}</Alert>}
      {form && (
        <Card className="space-y-3 p-4" data-day-start>
          <h2 className="font-medium">{form.readOnly ? "Day Start (view)" : form.id ? "Update Day" : "New Day Start"}</h2>
          {save.error && formError(save.error, fields) && <Alert tone="error" title="Not saved">{formError(save.error, fields)}</Alert>}
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <Field label="Day Update Reference Number" htmlFor="md-ref"><Input id="md-ref" value={form.ref ?? "Given on save"} readOnly disabled /></Field>
            <Field label="EOD Number" htmlFor="md-eod" error={fe.eodNo}><Input id="md-eod" inputMode="numeric" value={form.eodNo} disabled={form.readOnly} onChange={(e) => set({ eodNo: e.target.value.replace(/\D/g, "") })} /></Field>
            <Field label="EOD Date" htmlFor="md-day" error={fe.day}><Input id="md-day" type="date" max={today} value={form.day} disabled={form.readOnly || !!form.id} onChange={(e) => set({ day: e.target.value })} /></Field>
            <Field label="Day Manager Incharge" htmlFor="md-mgr" error={fe.managerId}>
              <Select id="md-mgr" value={form.managerId} disabled={form.readOnly} onChange={(e) => set({ managerId: e.target.value })}>
                <option value="">Choose…</option>
                {(managers.data?.options ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
              </Select>
            </Field>
            <Field label="EOD Start Time" htmlFor="md-start"><Input id="md-start" value={form.startAt ? istTime(form.startAt) : "06:00:01"} readOnly disabled /></Field>
            <Field label="EOD End Time (next date)" htmlFor="md-end"><Input id="md-end" value={form.endAt ? istTime(form.endAt) : "05:59:59"} readOnly disabled /></Field>
            <Field label="Shift Operated in EOD" htmlFor="md-shifts" error={fe.shifts}>
              <Select id="md-shifts" value={form.shifts} disabled={form.readOnly || form.maxShifts <= 1} onChange={(e) => set({ shifts: e.target.value })}>
                {Array.from({ length: Math.max(form.maxShifts, Number(form.shifts) || 1) }, (_, i) => String(i + 1)).map((x) => <option key={x} value={x}>{x}</option>)}
              </Select>
            </Field>
            {form.rates.map((r, i) => (
              <Field key={r.itemId} label={`${r.item} Rate (₹/L)`} htmlFor={`md-rate-${i}`} error={fe[`rates.${r.itemId}`]}>
                <Input id={`md-rate-${i}`} inputMode="decimal" value={r.rate} disabled={form.readOnly} onChange={(e) => set({ rates: form.rates.map((x, j) => (j === i ? { ...x, rate: e.target.value } : x)) })} />
              </Field>
            ))}
          </div>
          <div className="flex gap-2">
            {!form.readOnly && <Button loading={save.isPending} onClick={() => save.mutate(form)}>{form.id ? "Update Day" : "Start the day"}</Button>}
            <Button variant="outline" onClick={() => { setForm(null); save.reset(); }}>{form.readOnly ? "Close View Mode" : "Cancel"}</Button>
          </div>
        </Card>
      )}
      <h2 className="text-lg font-medium">Past Days Records</h2>
      {correct && (
        <Card className="space-y-2 p-3" data-day-correction>
          <h2 className="font-medium">Open the day for correction</h2>
          <p className="text-sm text-muted-foreground">The day opens as Correction; open each shift to change for correction, then close the shifts and the day again. Nothing posted is deleted: a correction reverses it and the reclose posts afresh.</p>
          {reopen.error && <Alert tone="error" title="Not opened">{formError(reopen.error, ["reason"]) ?? fieldErrors(reopen.error).reason}</Alert>}
          <Field label="Reason for the correction" htmlFor="day-reason" error={fieldErrors(reopen.error).reason}><Input id="day-reason" value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
          <div className="flex gap-2"><Button size="sm" loading={reopen.isPending} onClick={() => reopen.mutate(correct)}>Open for correction</Button><Button size="sm" variant="outline" onClick={() => setCorrect(null)}>Cancel</Button></div>
        </Card>
      )}
      <Loaded query={days}>
        {(d) => (
          <RecordsTable name="Moving Pump Past Days Records" rows={d.days} cols={cols} rowKey={(x) => x.id} empty="No Moving Pump day yet."
            action={(x) => (
              <span className="flex gap-2">
                <button type="button" className="text-primary underline" onClick={() => setForm(fromRow(x, true))}>View</button>
                {mpDayEditable(x) && can(perms, "mpump.day", "EDIT") && <button type="button" className="text-primary underline" onClick={() => setForm(fromRow(x, false))}>Update</button>}
                {mpDayEditable(x) && can(perms, "mpump.day", "APPROVE") && <button type="button" className="text-primary underline" onClick={() => closeDay.mutate(x.id)}>Close day</button>}
                {x.status === "closed" && can(perms, "mpump.day", "APPROVE") && <button type="button" className="text-primary underline" onClick={() => { setCorrect(x.id); setReason(""); }}>Correction</button>}
              </span>
            )} />
        )}
      </Loaded>
    </div>
  );
}

/** The day a Daily Update screen works on: the open day first, then the latest. */
function useMpDayPick(branch: string, enabled: boolean) {
  const days = useMp<{ days: MpDay[] }>(`days?branch=${branch}`, enabled && !!branch);
  const [picked, setPicked] = useState("");
  const list = days.data?.days ?? [];
  const id = picked && list.some((d) => d.id === picked) ? picked : (list.find((d) => mpDayEditable(d)) ?? list[0])?.id ?? "";
  const day = list.find((d) => d.id === id);
  const picker = (
    <Field label="Day" htmlFor="mdp-day">
      <Select id="mdp-day" value={id} onChange={(e) => setPicked(e.target.value)}>
        {list.length === 0 && <option value="">No day yet: start one on Day Start</option>}
        {list.map((d) => <option key={d.id} value={d.id}>{dmy(d.day)} · EOD {d.eodNo} · {d.state}</option>)}
      </Select>
    </Field>
  );
  return { day, picker };
}

type UnitPos = { unitId: string; code: string; name: string; kind: string; vehicle: string | null; item: string; capacity: string; hasChart: boolean;
  atgTemp: string | null; atgHeight: string | null; atgStock: string | null; dipCm: string | null; manualStock: string | null; atgWater: string | null; density: string | null; book: string };
type PosLine = { unitId: string; atgTemp: string; atgHeight: string; atgStock: string; dipCm: string; manualStock: string; atgWater: string; density: string };

export function MpTankPositionView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useMpAllowed("mpump.day");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const { day, picker } = useMpDayPick(branch, allowed);
  const q = useMp<{ units: UnitPos[] }>(`days/${day?.id}/units`, allowed && !!day);
  const { call, refresh } = useMpCall();
  const [lines, setLines] = useState<Record<string, PosLine>>({});
  const save = useMutation({ mutationFn: (body: PosLine[]) => call(`days/${day?.id}/units`, "PUT", { lines: body }), onSuccess: () => { toast.success("Tank position saved."); setLines({}); refresh(); } });
  if (!allowed) return <MpNoAccess />;
  const fe = fieldErrors(save.error);
  const edit = mpDayEditable(day) && can(perms, "mpump.day", "CREATE");
  const rows = q.data?.units ?? [];
  const line = (u: UnitPos): PosLine => lines[u.unitId] ?? { unitId: u.unitId, atgTemp: u.atgTemp ?? "", atgHeight: u.atgHeight ?? "", atgStock: u.atgStock ?? "", dipCm: u.dipCm ?? "",
    manualStock: u.manualStock ?? "", atgWater: u.atgWater ?? "", density: u.density ?? "" };
  const set = (u: UnitPos, p: Partial<PosLine>) => setLines({ ...lines, [u.unitId]: { ...line(u), ...p } });
  const cell = (u: UnitPos, i: number, k: keyof PosLine, label: string, calc = false) => (
    <TD>
      <Input aria-label={`${label} ${u.code}`} inputMode="decimal" className="w-24" value={line(u)[k]} disabled={!edit || (calc && u.hasChart)}
        placeholder={calc && u.hasChart ? "from chart" : ""} onChange={(e) => set(u, { [k]: e.target.value })} />
      {fe[`lines.${i}.${k}`] && <span className="block text-xs text-destructive">{fe[`lines.${i}.${k}`]}</span>}
    </TD>
  );
  return (
    <div className="space-y-4">
      <PageHeader title="Moving Pump Tank Position" description="Each tanker's and storage tank's morning ATG reading, manual dip and density. Stocks are read from the unit's own calibration chart; the book stock stands beside them." />
      <div className="flex flex-wrap items-end gap-3"><MpBranchPick value={branch} onChange={(v) => { setBranch(v); setLines({}); }} />{picker}</div>
      {day && (
        <Loaded query={q}>
          {() => rows.length === 0 ? <Card className="p-3 text-sm text-muted-foreground">No tanker or storage tank yet.</Card> : (
            <Card className="space-y-2 overflow-x-auto p-3" data-tank-position>
              {save.error && formError(save.error, []) && <Alert tone="error" title="Not saved">{formError(save.error, [])}</Alert>}
              <Table>
                <THead><tr><TH>Tank Position No.</TH><TH>Tank Product</TH><TH>ATG Temperature (°C)</TH><TH>ATG Height (mm)</TH><TH>ATG Stock (Ltr)</TH><TH>Manual Dip (cm)</TH><TH>Manual Stock (Ltr)</TH><TH>ATG Water Level</TH><TH>Morning Density</TH><TH>Book (Ltr)</TH></tr></THead>
                <tbody>
                  {rows.map((u, i) => (
                    <TR key={u.unitId} data-unit={u.code}>
                      <TD><code>{u.code}</code> {u.vehicle ?? u.name} <span className="text-xs text-muted-foreground">({u.capacity} L)</span></TD>
                      <TD>{u.item}</TD>
                      {cell(u, i, "atgTemp", "ATG temperature")}{cell(u, i, "atgHeight", "ATG height")}{cell(u, i, "atgStock", "ATG stock", true)}
                      {cell(u, i, "dipCm", "Manual dip")}{cell(u, i, "manualStock", "Manual stock", true)}{cell(u, i, "atgWater", "ATG water")}{cell(u, i, "density", "Morning density")}
                      <TD className="text-right tabular-nums">{u.book}</TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
              {edit && <div className="flex gap-2"><Button loading={save.isPending} onClick={() => save.mutate(rows.map(line))}>Save</Button><Button variant="outline" onClick={() => setLines({})}>Clear</Button></div>}
            </Card>
          )}
        </Loaded>
      )}
    </div>
  );
}

type MeterRow = { unitId: string; code: string; name: string; kind: string; vehicle: string | null; item: string; meterCode: string | null; opening: string | null; carried: string | null; event: string | null; reason: string | null };
type MeterLine = { unitId: string; opening: string; event: string; reason: string };

export function MpMeterReadingView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useMpAllowed("mpump.day");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const { day, picker } = useMpDayPick(branch, allowed);
  const q = useMp<{ meters: MeterRow[] }>(`days/${day?.id}/meters`, allowed && !!day);
  const { call, refresh } = useMpCall();
  const [vals, setVals] = useState<Record<string, MeterLine>>({});
  const save = useMutation({ mutationFn: (lines: MeterLine[]) => call(`days/${day?.id}/meters`, "PUT", { lines }), onSuccess: () => { toast.success("Meter reading saved."); setVals({}); refresh(); } });
  if (!allowed) return <MpNoAccess />;
  const fe = fieldErrors(save.error);
  const edit = mpDayEditable(day) && (day?.shifts ?? 0) === 0 && can(perms, "mpump.day", "CREATE");
  const rows = q.data?.meters ?? [];
  const val = (m: MeterRow): MeterLine => vals[m.unitId] ?? { unitId: m.unitId, opening: m.opening ?? m.carried ?? "", event: m.event ?? "", reason: m.reason ?? "" };
  const set = (m: MeterRow, p: Partial<MeterLine>) => setVals({ ...vals, [m.unitId]: { ...val(m), ...p } });
  return (
    <div className="space-y-4">
      <PageHeader title="Moving Pump Morning Meter Reading" description="The opening of each tanker's and metered unit's meter, carried from its last closing. A different opening needs its event and reason, kept in the meter's history." />
      <div className="flex flex-wrap items-end gap-3"><MpBranchPick value={branch} onChange={(v) => { setBranch(v); setVals({}); }} />{picker}</div>
      {day && (
        <Loaded query={q}>
          {() => (
            <Card className="space-y-2 p-3" data-meter-reading>
              {save.error && formError(save.error, []) && <Alert tone="error" title="Not saved">{formError(save.error, [])}</Alert>}
              <Table>
                <THead><tr><TH>Tanker No.</TH><TH>Product</TH><TH>Opening Meter Reading</TH><TH>Last closing</TH><TH>Event</TH><TH>Reason</TH></tr></THead>
                <tbody>
                  {rows.map((m, i) => {
                    const v = val(m);
                    const differs = m.carried !== null && v.opening !== "" && Number(v.opening) !== Number(m.carried);
                    return (
                      <TR key={m.unitId} data-unit={m.code}>
                        <TD><code>{m.code}</code> {m.vehicle ?? m.name} <span className="text-xs text-muted-foreground">{m.meterCode}</span></TD>
                        <TD>{m.item}</TD>
                        <TD><Input aria-label={`Opening ${m.code}`} inputMode="decimal" className="w-32" value={v.opening} disabled={!edit} onChange={(e) => set(m, { opening: e.target.value })} />
                          {fe[`lines.${i}.opening`] && <span className="block text-xs text-destructive">{fe[`lines.${i}.opening`]}</span>}</TD>
                        <TD className="tabular-nums">{m.carried ?? ""}</TD>
                        <TD>{differs && (
                          <Select aria-label={`Event ${m.code}`} value={v.event} disabled={!edit} onChange={(e) => set(m, { event: e.target.value })}>
                            <option value="">Choose…</option><option value="correction">Correction</option><option value="reset">Reset</option><option value="replacement">Replacement</option><option value="rollover">Rollover</option>
                          </Select>
                        )}{fe[`lines.${i}.event`] && <span className="block text-xs text-destructive">{fe[`lines.${i}.event`]}</span>}</TD>
                        <TD>{differs && <Input aria-label={`Reason ${m.code}`} maxLength={250} value={v.reason} disabled={!edit} onChange={(e) => set(m, { reason: e.target.value })} />}
                          {fe[`lines.${i}.reason`] && <span className="block text-xs text-destructive">{fe[`lines.${i}.reason`]}</span>}</TD>
                      </TR>
                    );
                  })}
                </tbody>
              </Table>
              {edit && <div className="flex gap-2"><Button loading={save.isPending} onClick={() => save.mutate(rows.map(val).filter((l) => l.opening !== ""))}>Save</Button><Button variant="outline" onClick={() => setVals({})}>Clear</Button></div>}
            </Card>
          )}
        </Loaded>
      )}
    </div>
  );
}

type MIS = { roCode: string | null; roName: string | null; day: string; eodNo: number; status: string; narration: string | null; remark: string | null;
  products: { item: string; previousDaySale: string; openingStock: string; openingFrom: string; rate: string | null }[] };

export function MpMisView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useMpAllowed("mpump.day");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const { day, picker } = useMpDayPick(branch, allowed);
  const q = useMp<MIS>(`days/${day?.id}/mis`, allowed && !!day);
  const { call, refresh } = useMpCall();
  const [text, setText] = useState<{ narration: string; remark: string } | null>(null);
  const save = useMutation({ mutationFn: (b: { narration: string; remark: string }) => call(`days/${day?.id}/mis`, "PUT", b), onSuccess: () => { toast.success("MIS saved."); setText(null); refresh(); window.print(); } });
  if (!allowed) return <MpNoAccess />;
  const fe = fieldErrors(save.error);
  const edit = mpDayEditable(day) && can(perms, "mpump.day", "EDIT");
  return (
    <div className="space-y-4">
      <PageHeader title="Moving Pump MIS Report" description="The previous day's customer sale of each product (no transfer or test), today's opening stock from the tank position and today's rates, with the day's narration and remark." />
      <div className="flex flex-wrap items-end gap-3"><MpBranchPick value={branch} onChange={(v) => { setBranch(v); setText(null); }} />{picker}</div>
      {day && (
        <Loaded query={q}>
          {(m) => {
            const t = text ?? { narration: m.narration ?? "", remark: m.remark ?? "" };
            const rows: [string, (p: MIS["products"][number]) => string][] = [["Previous Day Sale (Ltr)", (p) => p.previousDaySale], ["Today's Opening Stock (Ltr)", (p) => p.openingStock], ["Today's Sale Rate (₹/Ltr)", (p) => p.rate ?? ""]];
            return (
              <Card className="space-y-3 p-4" data-mp-mis>
                <div className="grid gap-2 sm:grid-cols-3">
                  <div><span className="text-muted-foreground">RO Code &amp; Location: </span>{m.roCode}</div>
                  <div><span className="text-muted-foreground">RO Name: </span>{m.roName}</div>
                  <div><span className="text-muted-foreground">EOD: </span>{dmy(m.day)} (No. {m.eodNo})</div>
                </div>
                <table className="w-full text-sm">
                  <thead><tr className="text-left"><th className="p-1 font-medium" />{m.products.map((p) => <th key={p.item} className="p-1 text-right font-medium">{p.item}</th>)}</tr></thead>
                  <tbody>{rows.map(([label, f]) => <tr key={label} className="border-t"><td className="p-1">{label}</td>{m.products.map((p) => <td key={p.item} className="p-1 text-right tabular-nums">{f(p)}</td>)}</tr>)}</tbody>
                </table>
                <p className="text-xs text-muted-foreground">Opening stock from: {m.products.map((p) => `${p.item} ${p.openingFrom}`).join(", ")}.</p>
                <Field label="Narration" htmlFor="mm-n" error={fe.narration}><Input id="mm-n" maxLength={250} value={t.narration} disabled={!edit} onChange={(e) => setText({ ...t, narration: e.target.value })} /></Field>
                <Field label="Any Other Remark" htmlFor="mm-r" error={fe.remark}><Input id="mm-r" maxLength={250} value={t.remark} disabled={!edit} onChange={(e) => setText({ ...t, remark: e.target.value })} /></Field>
                <div className="flex gap-2 print:hidden">
                  {edit && <Button loading={save.isPending} onClick={() => save.mutate(t)}>Save &amp; Generate PDF</Button>}
                  {edit && <Button variant="outline" onClick={() => setText({ narration: "", remark: "" })}>Clear</Button>}
                  <Button variant="outline" onClick={() => window.print()}>Print / PDF</Button>
                </div>
              </Card>
            );
          }}
        </Loaded>
      )}
    </div>
  );
}

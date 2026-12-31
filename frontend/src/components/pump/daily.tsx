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
import { DayCorrectionHistory, STATE_TONE } from "./correction";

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
  correctionRound?: number; state?: string;
};

/** A day's state as every Daily Update screen shows it: Open, Closed, Correction or Reclosed. */
export const dayStateOf = (d: { status: string; state?: string }) => d.state ?? (d.status === "open" ? "Open" : d.status === "correction" ? "Correction" : "Closed");
/** Open, or reopened for correction: the day's screens may be changed. */
export const dayEditable = (d?: { status: string }) => d?.status === "open" || d?.status === "correction";
type NewDay = { day: string; eodNo: number; managerId: string | null; startTime: string; endTime: string; shifts: number; rates: { itemId: string; item: string; rate: string }[] };
type Staff = { id: string; code: string; name: string; atBranch: boolean };

type Form = { id?: string; ref?: string | null; day: string; eodNo: string; managerId: string; startTime: string; endTime: string; shifts: string; rates: { itemId: string; item: string; rate: string }[]; readOnly?: boolean;
  /** A shift of the day has opened: its hours and rates are fixed (the server refuses a change). */
  locked?: boolean };

const fromRow = (d: DayRow, readOnly: boolean): Form => ({
  id: d.id, ref: d.ref, day: d.day, eodNo: d.eodNo ? String(d.eodNo) : "", managerId: d.managerId ?? "",
  startTime: istClock(d.startAt) || "06:00:00", endTime: istClock(d.endAt) || "06:00:00", shifts: String(d.shiftsPlanned ?? d.shifts.length ?? 1), rates: d.rates, readOnly,
  locked: d.shifts.length > 0,
});

export function DayStartView() {
  const { company, companyId, branchId, perms, href } = useCompany();
  const allowed = useAllowed("pump.day");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const days = usePump<{ days: DayRow[] }>(`days?branch=${branch}`, allowed && !!branch);
  const staff = usePump<{ staff: Staff[] }>(`staff?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = usePumpCall();
  const [form, setForm] = useState<Form | null>(null);
  const reopen = useMutation({
    mutationFn: ({ id, reason }: { id: string; reason: string }) => call(`days/${id}/reopen`, "POST", { reason }),
    onSuccess: () => { toast.success("Day reopened for correction. Correct it, then close it again on Shift and day closing."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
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
  const mayReopen = can(perms, "pump.day", "APPROVE");
  const fe = fieldErrors(save.error);
  const products = Array.from(new Map((days.data?.days ?? []).flatMap((d) => d.rates.map((r) => [r.itemId, r.item] as const))).entries());
  const cols: RecordCol<DayRow>[] = [
    { label: "EOD Status", cell: (d) => <Badge tone={d.status === "open" ? "warning" : STATE_TONE[dayStateOf(d)] ?? "success"}>{dayStateOf(d)}{d.correctionRound ? ` (round ${d.correctionRound})` : ""}</Badge>, text: (d) => dayStateOf(d) },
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
            <Field label="EOD Start Time" htmlFor="ds-start" error={fe.startTime}><Input id="ds-start" type="time" step={1} value={form.startTime} disabled={form.readOnly || form.locked} onChange={(e) => set({ startTime: e.target.value })} /></Field>
            <Field label={overnight ? "EOD End Time (next date)" : "EOD End Time"} htmlFor="ds-end" error={fe.endTime}><Input id="ds-end" type="time" step={1} value={form.endTime} disabled={form.readOnly || form.locked} onChange={(e) => set({ endTime: e.target.value })} /></Field>
            <Field label="Shift Operated in EOD" htmlFor="ds-shifts" error={fe.shifts}>
              <Select id="ds-shifts" value={form.shifts} disabled={form.readOnly} onChange={(e) => set({ shifts: e.target.value })}>
                {["1", "2", "3", "4", "5"].map((x) => <option key={x} value={x}>{x}</option>)}
              </Select>
            </Field>
            {form.rates.map((r, i) => (
              <Field key={r.itemId} label={`${r.item} Rate (₹/L)`} htmlFor={`ds-rate-${i}`} error={fe[`rates.${r.itemId}`]}>
                <Input id={`ds-rate-${i}`} inputMode="decimal" value={r.rate} disabled={form.readOnly || form.locked}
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
      {form?.id && <DayCorrectionHistory dayId={form.id} />}
      <h2 className="text-lg font-medium">Past Days Records</h2>
      <Loaded query={days}>
        {(d) => (
          <RecordsTable name="Past Days Records" rows={d.days} cols={cols} rowKey={(x) => x.id} empty="No pump day yet."
            action={(x) => (
              <span className="flex gap-2">
                <button type="button" className="text-primary underline" onClick={() => setForm(fromRow(x, true))}>View</button>
                {dayEditable(x) && mayEdit && <button type="button" className="text-primary underline" onClick={() => setForm(fromRow(x, false))}>{x.status === "correction" ? "Correct" : "Edit"}</button>}
                {x.status === "closed" && mayReopen && x.id === d.days[0]?.id && <button type="button" className="text-primary underline" onClick={() => {
                  const reason = window.prompt("What is to be corrected on this day? It reopens: its Day Start, tank position, MIS and latest shift can be corrected, and it closes again with the usual checks.");
                  if (reason) reopen.mutate({ id: x.id, reason });
                }}>Reopen for correction</button>}
                <Link className="text-primary underline" href={href(`pump/days?day=${x.day}`)}>Shifts</Link>
              </span>
            )} />
        )}
      </Loaded>
    </div>
  );
}

/** The day a Daily Update screen works on: the branch's open day first, then the latest. */
function useDayPick(branch: string, enabled: boolean) {
  const days = usePump<{ days: DayRow[] }>(`days?branch=${branch}`, enabled && !!branch);
  const [picked, setPicked] = useState("");
  const list = days.data?.days ?? [];
  const id = picked && list.some((d) => d.id === picked) ? picked : (list.find((d) => dayEditable(d)) ?? list[0])?.id ?? "";
  const day = list.find((d) => d.id === id);
  const picker = (
    <Field label="Day" htmlFor="dp-day">
      <Select id="dp-day" value={id} onChange={(e) => setPicked(e.target.value)}>
        {list.length === 0 && <option value="">No day yet: start one on Day Start</option>}
        {list.map((d) => <option key={d.id} value={d.id}>{dmy(d.day)}{d.eodNo ? ` · EOD ${d.eodNo}` : ""} · {dayStateOf(d)}</option>)}
      </Select>
    </Field>
  );
  return { day, picker, loading: days.isLoading };
}

type TankPos = { tankId: string; code: string; name: string; item: string; capacity: string; hasChart: boolean; atgTemp: string | null; atgHeight: string | null; atgStock: string | null;
  atgWater: string | null; dipCm: string | null; manualStock: string | null; density: string | null; book: string | null; dipStatus: string | null; enteredBy: string | null };
type TankLine = { tankId: string; atgTemp: string; atgHeight: string; atgStock: string; atgWater: string; dipCm: string; manualStock: string; density: string };

const num = (s?: string | null) => (s == null || s === "" ? NaN : Number(s));
const fmt3 = (n: number) => (Number.isFinite(n) ? n.toLocaleString("en-IN", { minimumFractionDigits: 3, maximumFractionDigits: 3 }) : "");

/** Daily Update A2: the morning position of every active tank. */
export function TankPositionView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useAllowed("pump.day");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const { day, picker } = useDayPick(branch, allowed);
  const q = usePump<{ tanks: TankPos[] }>(`days/${day?.id}/tanks`, allowed && !!day);
  const { call, refresh } = usePumpCall();
  const [lines, setLines] = useState<Record<string, TankLine>>({});
  const save = useMutation({
    mutationFn: (body: TankLine[]) => call(`days/${day?.id}/tanks`, "PUT", { lines: body }),
    onSuccess: () => { toast.success("Tank position saved."); setLines({}); refresh(); },
  });
  if (!allowed) return <NoAccess />;
  const fe = fieldErrors(save.error);
  const edit = dayEditable(day) && can(perms, "pump.dip", "CREATE");
  const rows = q.data?.tanks ?? [];
  const line = (t: TankPos): TankLine => lines[t.tankId] ?? { tankId: t.tankId, atgTemp: t.atgTemp ?? "", atgHeight: t.atgHeight ?? "", atgStock: t.atgStock ?? "", atgWater: t.atgWater ?? "",
    dipCm: t.dipCm ?? "", manualStock: t.manualStock ?? "", density: t.density ?? "" };
  const set = (t: TankPos, p: Partial<TankLine>) => setLines({ ...lines, [t.tankId]: { ...line(t), ...p } });
  const totals = new Map<string, { atg: number; manual: number }>();
  rows.forEach((t) => { const l = line(t); const x = totals.get(t.item) ?? { atg: 0, manual: 0 }; x.atg += num(l.atgStock) || 0; x.manual += num(l.manualStock) || 0; totals.set(t.item, x); });
  const fields: [keyof TankLine, string, string][] = [["atgTemp", "ATG Temp (°C)", "decimal"], ["atgHeight", "ATG Height (mm)", "decimal"], ["atgStock", "ATG Stock (Ltr)", "decimal"],
    ["dipCm", "Manual Dip (cm)", "decimal"], ["manualStock", "Manual Stock (Ltr)", "decimal"], ["atgWater", "ATG Water Level (mm)", "decimal"], ["density", "Morning Density (kg/m³)", "decimal"]];
  return (
    <div className="space-y-4">
      <PageHeader title="Tank Position" description="Daily Update: each tank's morning ATG reading, manual dip and density. The manual stock is the tank's dip: it is checked against the book, and a difference waits for a second person on Tank dips." />
      <div className="flex flex-wrap items-end gap-3"><BranchPick value={branch} onChange={setBranch} />{picker}</div>
      {day && (
        <Loaded query={q}>
          {() => (
            <Card className="space-y-3 overflow-x-auto p-3" data-tank-position>
              {save.error && formError(save.error, Object.keys(fe)) && <Alert tone="error" title="Not saved">{formError(save.error, Object.keys(fe))}</Alert>}
              <table className="w-full text-sm">
                <thead><tr className="text-left">{["Tank Position No", "Tank Product", "Capacity (Ltr)", ...fields.map((f) => f[1]), "ATG − Manual (Ltr)", "Book (Ltr)", "Dip check"].map((h) => <th key={h} className="whitespace-nowrap p-1 font-medium">{h}</th>)}</tr></thead>
                <tbody>
                  {rows.map((t, i) => {
                    const l = line(t);
                    const diff = num(l.atgStock) - num(l.manualStock);
                    return (
                      <tr key={t.tankId} className="border-t" data-tank={t.code}>
                        <td className="p-1 whitespace-nowrap">{t.code} · {t.name}</td>
                        <td className="p-1">{t.item}</td>
                        <td className="p-1 text-right tabular-nums">{fmt3(num(t.capacity))}</td>
                        {fields.map(([k, label, mode]) => (
                          <td key={k} className="p-1">
                            <Input aria-label={`${label} of ${t.code}`} inputMode={mode as "decimal"} className="w-28" disabled={!edit || (k === "manualStock" && t.hasChart && l.dipCm !== "")}
                              value={l[k]} onChange={(e) => set(t, { [k]: e.target.value } as Partial<TankLine>)} />
                            {fe[`lines.${i}.${k}`] && <p className="mt-1 text-xs text-destructive">{fe[`lines.${i}.${k}`]}</p>}
                          </td>
                        ))}
                        <td className={`p-1 text-right tabular-nums ${Math.abs(diff) > 0 ? "text-amber-600" : ""}`}>{fmt3(diff)}</td>
                        <td className="p-1 text-right tabular-nums">{fmt3(num(t.book))}</td>
                        <td className="p-1">{t.dipStatus ? <Badge tone={t.dipStatus === "pending" ? "warning" : t.dipStatus === "rejected" ? "danger" : "success"}>{t.dipStatus}</Badge> : ""}</td>
                      </tr>
                    );
                  })}
                </tbody>
                <tfoot>
                  {Array.from(totals.entries()).map(([item, x]) => (
                    <tr key={item} className="border-t font-medium"><td className="p-1" colSpan={2}>{item} total</td><td /><td /><td /><td className="p-1 text-right tabular-nums">{fmt3(x.atg)}</td><td /><td className="p-1 text-right tabular-nums">{fmt3(x.manual)}</td><td /><td /><td className="p-1 text-right tabular-nums">{fmt3(x.atg - x.manual)}</td><td /><td /></tr>
                  ))}
                </tfoot>
              </table>
              <p className="text-xs text-muted-foreground">With a calibration chart the manual stock comes from the dip (cm). Without one, type the manual stock. Negative readings and stock above capacity are refused.</p>
              {edit && <Button loading={save.isPending} onClick={() => save.mutate(rows.map(line))}>Save tank position</Button>}
            </Card>
          )}
        </Loaded>
      )}
    </div>
  );
}

type MeterRow = { nozzleId: string; nozzle: string; dispenser: string | null; item: string; lastClosing: string | null; opening: string | null };

/** Daily Update A3: the morning opening of every nozzle, by dispenser. */
export function MeterReadingView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useAllowed("pump.day");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const { day, picker } = useDayPick(branch, allowed);
  const q = usePump<{ meters: MeterRow[] }>(`days/${day?.id}/meters`, allowed && !!day);
  const { call, refresh } = usePumpCall();
  const [vals, setVals] = useState<Record<string, string>>({});
  const save = useMutation({
    mutationFn: (lines: { nozzleId: string; opening: string }[]) => call(`days/${day?.id}/meters`, "PUT", { lines }),
    onSuccess: () => { toast.success("Meter reading saved."); setVals({}); refresh(); },
  });
  if (!allowed) return <NoAccess />;
  const fe = fieldErrors(save.error);
  const started = (day?.shifts.length ?? 0) > 0;
  const edit = dayEditable(day) && !started && can(perms, "pump.shift", "CREATE");
  const rows = q.data?.meters ?? [];
  const val = (m: MeterRow) => vals[m.nozzleId] ?? m.opening ?? m.lastClosing ?? "";
  const groups = Array.from(new Map(rows.map((m) => [m.dispenser ?? "No dispenser", rows.filter((x) => (x.dispenser ?? "No dispenser") === (m.dispenser ?? "No dispenser"))])).entries());
  return (
    <div className="space-y-4">
      <PageHeader title="Meter Reading" description="Daily Update: the morning opening of each nozzle, grouped by dispenser. It starts from the last closing; a different reading is a meter change, recorded with its reason on the shift." />
      <div className="flex flex-wrap items-end gap-3"><BranchPick value={branch} onChange={setBranch} />{picker}</div>
      {started && <Alert tone="info" title="The first shift has opened">Its readings are on the shift now; this screen shows the morning readings as they were.</Alert>}
      {day && (
        <Loaded query={q}>
          {() => (
            <Card className="space-y-3 p-3" data-meter-reading>
              {save.error && formError(save.error, Object.keys(fe)) && <Alert tone="error" title="Not saved">{formError(save.error, Object.keys(fe))}</Alert>}
              {groups.map(([disp, list]) => (
                <div key={disp} className="space-y-1">
                  <h3 className="font-medium">Dispenser {disp}</h3>
                  <table className="w-full text-sm">
                    <thead><tr className="text-left"><th className="p-1 font-medium">Nozzle Sr. No.</th><th className="p-1 font-medium">Product</th><th className="p-1 font-medium">Last closing</th><th className="p-1 font-medium">Opening Meter Reading</th></tr></thead>
                    <tbody>
                      {list.map((m) => {
                        const i = rows.indexOf(m);
                        return (
                          <tr key={m.nozzleId} className="border-t" data-nozzle={m.nozzle}>
                            <td className="p-1">{disp} – {m.nozzle}</td>
                            <td className="p-1">{m.item}</td>
                            <td className="p-1 tabular-nums">{m.lastClosing ?? "Never read"}</td>
                            <td className="p-1">
                              <Input aria-label={`Opening of ${m.nozzle}`} inputMode="decimal" className="w-36" disabled={!edit} value={val(m)} onChange={(e) => setVals({ ...vals, [m.nozzleId]: e.target.value })} />
                              {fe[`lines.${i}.opening`] && <p className="mt-1 text-xs text-destructive">{fe[`lines.${i}.opening`]}</p>}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              ))}
              {edit && <Button loading={save.isPending} onClick={() => save.mutate(rows.map((m) => ({ nozzleId: m.nozzleId, opening: val(m) })))}>Save meter reading</Button>}
            </Card>
          )}
        </Loaded>
      )}
    </div>
  );
}

type MIS = { roCode: string; roName: string; day: string; eodNo: number | null; products: { item: string; previousDaySale: string; openingStock: string | null; rate: string | null }[]; narration: string | null; remark: string | null };

/** Daily Update A4: the daily MIS, read from the vouchers. */
export function DailyMisView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useAllowed("pump.day");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const { day, picker } = useDayPick(branch, allowed);
  const q = usePump<MIS>(`days/${day?.id}/mis`, allowed && !!day);
  const { call, refresh } = usePumpCall();
  const [text, setText] = useState<{ narration: string; remark: string } | null>(null);
  const save = useMutation({
    mutationFn: (b: { narration: string; remark: string }) => call(`days/${day?.id}/mis`, "PUT", b),
    onSuccess: () => { toast.success("MIS saved."); setText(null); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (!allowed) return <NoAccess />;
  const edit = dayEditable(day) && can(perms, "pump.day", "EDIT");
  return (
    <div className="space-y-4">
      <PageHeader title="MIS Report" description="Daily Update: the RO's previous day sale, today's opening stock and today's rates, read from the vouchers, with the day's narration and remark."
        actions={day ? <Button variant="outline" onClick={() => window.print()}>Print / PDF</Button> : undefined} />
      <div className="flex flex-wrap items-end gap-3"><BranchPick value={branch} onChange={setBranch} />{picker}</div>
      {day && (
        <Loaded query={q}>
          {(m) => {
            const t = text ?? { narration: m.narration ?? "", remark: m.remark ?? "" };
            const rows: [string, (p: MIS["products"][number]) => string][] = [["Previous Day Sale (Ltr)", (p) => p.previousDaySale], ["Today's Opening Stock (Ltr)", (p) => p.openingStock ?? "Not recorded"], ["Today's Sale Rate (₹/Ltr)", (p) => p.rate ?? ""]];
            return (
              <Card className="space-y-3 p-4" data-daily-mis>
                <div className="grid gap-2 sm:grid-cols-3">
                  <div><span className="text-muted-foreground">RO Code &amp; Location: </span>{m.roCode}</div>
                  <div><span className="text-muted-foreground">RO Name: </span>{m.roName}</div>
                  <div><span className="text-muted-foreground">EOD: </span>{dmy(m.day)}{m.eodNo ? ` (No. ${m.eodNo})` : ""}</div>
                </div>
                <table className="w-full text-sm">
                  <thead><tr className="text-left"><th className="p-1 font-medium" />{m.products.map((p) => <th key={p.item} className="p-1 text-right font-medium">{p.item}</th>)}</tr></thead>
                  <tbody>{rows.map(([label, f]) => <tr key={label} className="border-t"><td className="p-1">{label}</td>{m.products.map((p) => <td key={p.item} className="p-1 text-right tabular-nums">{f(p)}</td>)}</tr>)}</tbody>
                </table>
                <Field label="Narration" htmlFor="mis-n"><Input id="mis-n" value={t.narration} disabled={!edit} onChange={(e) => setText({ ...t, narration: e.target.value })} /></Field>
                <Field label="Any Other Remark" htmlFor="mis-r"><Input id="mis-r" value={t.remark} disabled={!edit} onChange={(e) => setText({ ...t, remark: e.target.value })} /></Field>
                {edit && <Button loading={save.isPending} onClick={() => save.mutate(t)}>Save</Button>}
              </Card>
            );
          }}
        </Loaded>
      )}
    </div>
  );
}

type ShiftRec = { id: string; dayId: string; status: string; state?: string; correctionRound?: number; ref: string | null; eodNo: number | null; no: number; day: string; startAt: string | null; endAt: string | null; supervisor: string | null;
  products: { item: string; litres: string }[]; nozzleSale: string; cashLoading: string; duesReceipt: string; paymentMade: string; entryUser: string | null; entryAt: string; modifiedUser: string | null; modifiedAt: string | null };

/** Shift Sale Records: one row a shift, each opening its shift (and so its child entries). */
export function ShiftRecordsView() {
  const { company, branchId, href } = useCompany();
  const allowed = useAllowed("pump.shift");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const [today] = useState(() => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date()));
  const [from, setFrom] = useState(() => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date(new Date().getTime() - 30 * 86400000)));
  const [to, setTo] = useState(today);
  const [sup, setSup] = useState("");
  const q = usePump<{ shifts: ShiftRec[] }>(`shift-records?branch=${branch}&from=${from}&to=${to}`, allowed && !!branch);
  if (!allowed) return <NoAccess />;
  const all = q.data?.shifts ?? [];
  const rows = all.filter((r) => !sup || r.supervisor === sup);
  const products = Array.from(new Set(all.flatMap((r) => r.products.map((p) => p.item)))).sort();
  // The server names the state (Open, Closed, Correction, Reclosed, Reversed, Recovery required) with its correction round.
  const status = (r: ShiftRec) => (r.state ?? (r.status === "open" ? "Open" : r.status === "closed" ? "Closed" : r.status === "reversed" ? "Reversed" : r.status)) + (r.correctionRound ? ` (round ${r.correctionRound})` : "");
  const cols: RecordCol<ShiftRec>[] = [
    { label: "Shift Status", cell: (r) => <Badge tone={r.status === "recovery" ? "danger" : r.status === "open" || r.status === "correction" ? "warning" : r.status === "closed" ? "success" : "neutral"}>{status(r)}</Badge>, text: (r) => status(r) },
    { label: "Shift Sale Ref No", cell: (r) => r.ref ?? "" },
    { label: "EOD No.", cell: (r) => (r.eodNo ? String(r.eodNo) : ""), numeric: true },
    { label: "Shift No.", cell: (r) => String(r.no), numeric: true },
    { label: "Shift Date", cell: (r) => dmy(r.day), sort: (r) => r.day },
    { label: "Start Time", cell: (r) => istTime(r.startAt), sort: (r) => r.startAt ?? "" },
    { label: "End Time", cell: (r) => istTime(r.endAt), sort: (r) => r.endAt ?? "" },
    { label: "Supervisor", cell: (r) => r.supervisor ?? "" },
    ...products.map((p): RecordCol<ShiftRec> => ({ label: `${p} Sale Ltr`, cell: (r) => r.products.find((x) => x.item === p)?.litres ?? "", numeric: true })),
    { label: "Nozzle Sale", cell: (r) => r.nozzleSale, numeric: true },
    { label: "Cash Loading", cell: (r) => r.cashLoading, numeric: true },
    { label: "Dues Receipt", cell: (r) => r.duesReceipt, numeric: true },
    { label: "Payment Made", cell: (r) => r.paymentMade, numeric: true },
    { label: "Entry User", cell: (r) => r.entryUser ?? "" },
    { label: "Entry Date & Time", cell: (r) => istTime(r.entryAt), sort: (r) => r.entryAt },
    { label: "Modified User", cell: (r) => r.modifiedUser ?? "" },
    { label: "Modified Date & Time", cell: (r) => istTime(r.modifiedAt), sort: (r) => r.modifiedAt ?? "" },
  ];
  return (
    <div className="space-y-4">
      <PageHeader title="Shift Sale Records" description="Every shift of the pump with its litres, nozzle sale, dues received and payments made. View opens the shift with all its entries." />
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="From" htmlFor="sr-from"><Input id="sr-from" type="date" max={today} value={from} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label="To" htmlFor="sr-to"><Input id="sr-to" type="date" max={today} value={to} onChange={(e) => setTo(e.target.value)} /></Field>
        <Field label="Supervisor" htmlFor="sr-sup">
          <Select id="sr-sup" value={sup} onChange={(e) => setSup(e.target.value)}>
            <option value="">All</option>
            {Array.from(new Set(all.map((r) => r.supervisor).filter(Boolean))).map((s) => <option key={s!} value={s!}>{s}</option>)}
          </Select>
        </Field>
      </div>
      <RecordsTable name="Shift Sale Records" rows={rows} cols={cols} rowKey={(r) => r.id} empty="No shift in these dates." loading={q.isLoading}
        action={(r) => <Link className="text-primary underline" href={href(`pump/shifts/${r.id}`)}>View</Link>} />
    </div>
  );
}

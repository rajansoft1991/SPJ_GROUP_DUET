"use client";

import { Fragment, useEffect, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { fieldErrors } from "@/components/admin/shared";
import { can } from "@/lib/permissions";
import { Lock } from "lucide-react";
import { usePump, usePumpCall, useAllowed } from "./shared";

/*
 * Fixed Pump Correction Mode rework (Rajan's prompt of 31 Dec 2026): the person categories and their
 * dependent particulars, the four rate types with litres and amount worked out from each other, the
 * declared Shift Details totals, the correction history, and the staff role and expense head masters.
 * The server checks and posts; these screens only help fill the forms.
 */

// ---------- Rate types, and litres from the amount ----------

export const RATE_TYPES: [string, string][] = [["day", "Day Rate"], ["up", "Upward Rounding"], ["down", "Downward Rounding"], ["manual", "Manual Rate"]];

/** paise of a rupee figure, or NaN. */
const paise = (s: string) => (/^\d+(\.\d{1,2})?$/.test(s.trim()) ? Math.round(Number(s.trim()) * 100) : NaN);
const thousandths = (s: string) => (/^\d+(\.\d{1,3})?$/.test(s.trim()) ? Math.round(Number(s.trim()) * 1000) : NaN);

/** The rate a rate type gives from the day rate: rounded up or down to a whole rupee, or as typed. */
export function rateFor(rateType: string, dayRate: string, manual: string): string {
  if (rateType === "manual") return manual;
  const p = paise(dayRate);
  if (Number.isNaN(p)) return "";
  if (rateType === "up") return ((p % 100 === 0 ? p : (Math.floor(p / 100) + 1) * 100) / 100).toFixed(2);
  if (rateType === "down") return (Math.floor(p / 100)).toFixed(2);
  return (p / 100).toFixed(2);
}

/** The amount of litres at a rate, rounded half up to the paisa (the server's rule). */
export function amountOf(litres: string, rate: string): string {
  const l = thousandths(litres), r = paise(rate);
  if (Number.isNaN(l) || Number.isNaN(r) || l <= 0 || r <= 0) return "";
  return (Math.round((l * r) / 1000) / 100).toFixed(2);
}

/** The litres an amount buys at a rate, rounded half up to 0.001 L (the server's rule). */
export function litresOf(amount: string, rate: string): string {
  const a = paise(amount), r = paise(rate);
  if (Number.isNaN(a) || Number.isNaN(r) || a <= 0 || r <= 0) return "";
  return (Math.round((a * 1000) / r) / 1000).toFixed(3);
}

export type RateRow = { rateType: string; rate: string; litres: string; amount: string; basis?: "litres" | "amount" };

/**
 * Rate type, rate (read only unless Manual Rate), litres and amount. Typing the litres works out the
 * amount and typing the amount works out the litres; what the person typed is what is sent.
 */
export function RateQtyFields({ label, row, dayRate, onChange, disabled }: { label: string; row: RateRow; dayRate: string; onChange: (r: RateRow) => void; disabled?: boolean }) {
  const rt = row.rateType || "day";
  const rate = rt === "manual" ? row.rate : rateFor(rt, dayRate, row.rate);
  const set = (r: Partial<RateRow>) => {
    const next = { ...row, ...r };
    const nr = (next.rateType || "day") === "manual" ? next.rate : rateFor(next.rateType || "day", dayRate, next.rate);
    if (next.basis === "amount") next.litres = litresOf(next.amount, nr);
    else next.amount = amountOf(next.litres, nr);
    onChange(next);
  };
  return (<>
    <Select aria-label={`${label} rate type`} disabled={disabled} value={rt} onChange={(e) => set({ rateType: e.target.value })}>
      {RATE_TYPES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
    </Select>
    <Input aria-label={`${label} rate`} className="w-24" inputMode="decimal" placeholder="Rate" readOnly={rt !== "manual"} disabled={disabled}
      value={rate} onChange={(e) => set({ rate: e.target.value })} />
    <Input aria-label={`${label} litres`} className="w-24" inputMode="decimal" placeholder="Qty (L)" disabled={disabled} value={row.litres}
      onChange={(e) => set({ litres: e.target.value, basis: "litres" })} />
    <Input aria-label={`${label} amount`} className="w-28" inputMode="decimal" placeholder="Amount ₹" disabled={disabled} value={row.amount}
      onChange={(e) => set({ amount: e.target.value, basis: "amount" })} />
  </>);
}

/** What the server takes of a rate row: the rate type, a manual rate, and the figure typed. */
export const rateBody = (r: RateRow) => ({ rateType: r.rateType || "day", rate: (r.rateType || "day") === "manual" ? r.rate : "",
  ...(r.basis === "amount" ? { amount: r.amount, litres: "" } : { litres: r.litres, amount: "" }) });

// ---------- Person categories ----------

export const CATEGORY_LABELS: Record<string, string> = { customer: "Credit Customer Party Name", supplier: "Party (supplier)", manager: "Day Manager Name", supervisor: "Supervisor Name",
  dsm: "DSM Name", driver: "Driver Name", employee: "Employee Name", mode: "Transaction Mode" };

/**
 * Category, then its Particular. The Particular list waits for a category and clears when the
 * category changes, so a line never keeps a person of another category.
 */
export function PersonPick({ label, branch, day, categories, category, partyId, use, onChange, disabled }: {
  label: string; branch: string; day?: string; categories: string[]; category: string; partyId: string; use?: "receipt" | "payment";
  onChange: (category: string, partyId: string, name: string) => void; disabled?: boolean;
}) {
  const q = usePump<{ options: { id: string; name: string }[] }>(`people?branch=${branch}&category=${category}${day ? `&day=${day}` : ""}${use ? `&use=${use}` : ""}`, !!category && !disabled);
  return (<>
    <Select aria-label={`${label} category`} disabled={disabled} value={category} onChange={(e) => onChange(e.target.value, "", "")}>
      <option value="">Category…</option>
      {categories.map((c) => <option key={c} value={c}>{CATEGORY_LABELS[c]}</option>)}
    </Select>
    <Select aria-label={`${label} particular`} disabled={disabled || !category} value={partyId}
      onChange={(e) => onChange(category, e.target.value, q.data?.options.find((o) => o.id === e.target.value)?.name ?? "")}>
      <option value="">{category ? "Particular…" : "Choose a category first"}</option>
      {(q.data?.options ?? []).map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
    </Select>
  </>);
}

// ---------- Shift Details: declared totals, and the correction state ----------

type Declared = { field: string; label: string; amount: string; calculated: string; difference: string; reason: string; setBy: string; setAt: string };
type Recon = { nozzleSale: string; cashLoading: string; duesReceipt: string; collectionTotal: string; paymentMade: string; grandTotal: string };

const FIELDS: [string, string, keyof Recon][] = [["nozzle_sale", "Nozzle Sale", "nozzleSale"], ["cash_loading", "Cash Loading", "cashLoading"],
  ["dues_receipt", "Dues Receipt", "duesReceipt"], ["payment_made", "Payment Made", "paymentMade"]];

export const STATE_TONE: Record<string, "success" | "warning" | "neutral" | "danger"> = { Open: "neutral", Closed: "success", Correction: "warning", Reclosed: "success", Reversed: "danger" };

/**
 * The four Shift Details totals: calculated from the entries, with a declared figure where the paper
 * or the oil company says otherwise. A declared figure needs a reason, is audited with the value it
 * replaced, and holds the close until the entries meet it. Collection and Grand Total are calculated.
 */
export function DeclaredTotalsCard({ shift, recon, onSaved, onSaving, onDirty }: { shift: { id: string; status: string; version?: number; declared?: Declared[] }; recon?: Recon;
  onSaved?: (from: number, to: number) => void; onSaving?: (saving: boolean) => void; onDirty?: (dirty: boolean) => void }) {
  const { perms } = useCompany();
  const { call, refresh } = usePumpCall();
  const editable = (shift.status === "open" || shift.status === "correction") && can(perms, "pump.shift", "APPROVE");
  const start = () => Object.fromEntries(FIELDS.map(([f]) => {
    const d = shift.declared?.find((x) => x.field === f);
    return [f, { amount: d?.amount ?? "", reason: d?.reason ?? "" }];
  }));
  const [form, setForm] = useState<Record<string, { amount: string; reason: string }>>(start);
  // The saved figures, as the newest shift holds them: the form follows them while it holds no
  // unsaved change of its own, and keeps its own edits when another section is saved.
  // The form holds the figures and the version it was read at (FPR-10): it follows the newest shift
  // only while it holds no unsaved change, and adopts only the version the server answers for its save.
  const savedText = JSON.stringify(start());
  const [loaded, setLoaded] = useState({ text: savedText, version: shift.version ?? 0 });
  const declaredDirty = JSON.stringify(form) !== loaded.text;
  const save = useMutation({
    mutationFn: (x: { totals: { field: string; amount: string; reason: string }[]; version: number }) =>
      call<{ version: number }>(`shifts/${shift.id}/declared`, "PUT", { totals: x.totals, version: x.version }),
    onSuccess: (r, x) => {
      toast.success("Shift Details totals updated.");
      const next = JSON.stringify(Object.fromEntries(x.totals.map((t) => [t.field, { amount: t.amount, reason: t.reason }])));
      setLoaded({ text: next, version: r.version });
      onSaved?.(x.version, r.version);
      refresh();
    },
    onError: () => refresh(),
  });
  if (!declaredDirty && !save.isPending && (savedText !== loaded.text || (shift.version ?? 0) !== loaded.version)) { setForm(JSON.parse(savedText)); setLoaded({ text: savedText, version: shift.version ?? 0 }); }
  const declaredStale = declaredDirty && (shift.version ?? 0) !== loaded.version;
  useEffect(() => { onDirty?.(declaredDirty); }, [declaredDirty, onDirty]);
  useEffect(() => { onSaving?.(save.isPending); }, [save.isPending, onSaving]);
  const fe = fieldErrors(save.error);
  return (
    <Card className="space-y-2 p-3" data-declared>
      <h2 className="font-medium">Shift totals</h2>
      <Table>
        <THead><tr><TH>Total</TH><TH className="text-right">From the entries ₹</TH><TH>Declared ₹</TH><TH>Reason</TH><TH className="text-right">Difference ₹</TH></tr></THead>
        <tbody>
          {FIELDS.map(([f, label, key], i) => {
            const d = shift.declared?.find((x) => x.field === f);
            return (
              <TR key={f} data-total={f}>
                <TD>{label}</TD><TD className="text-right tabular-nums">{recon?.[key] ?? ""}</TD>
                <TD><Input aria-label={`Declared ${label}`} className="w-28" inputMode="decimal" disabled={!editable} placeholder="—" value={form[f].amount}
                  onChange={(e) => setForm({ ...form, [f]: { ...form[f], amount: e.target.value } })} /></TD>
                <TD><Input aria-label={`Reason ${label}`} disabled={!editable} placeholder={d ? `${d.setBy}` : "Why it differs"} value={form[f].reason}
                  onChange={(e) => setForm({ ...form, [f]: { ...form[f], reason: e.target.value } })} />
                  {fe[`totals.${i}`] && <p className="text-xs text-destructive">{fe[`totals.${i}`]}</p>}</TD>
                <TD className={`text-right tabular-nums ${d && d.difference !== "0.00" ? "text-amber-600" : ""}`}>{d?.difference ?? ""}</TD>
              </TR>
            );
          })}
          <TR><TD className="font-medium">Collection Total</TD><TD className="text-right font-medium tabular-nums">{recon?.collectionTotal ?? ""}</TD><TD colSpan={3} className="text-xs text-muted-foreground">Calculated: Nozzle Sale + Cash Loading + Dues Receipt</TD></TR>
          <TR><TD className="font-medium">Grand Shift Total</TD><TD className="text-right font-medium tabular-nums">{recon?.grandTotal ?? ""}</TD><TD colSpan={3} className="text-xs text-muted-foreground">Calculated: Collection Total − Payment Made</TD></TR>
        </tbody>
      </Table>
      {save.error && !Object.keys(fe).length && <Alert tone="error" title="Not updated">{errorMessage(save.error)}</Alert>}
      {declaredStale && <p className="text-xs text-destructive" data-declared-stale="">Someone saved this shift after you changed these totals. Your figures are kept; updating them is refused until you open the shift again.</p>}
      {editable && <div className="flex gap-2 print:hidden">
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate({ totals: FIELDS.map(([f]) => ({ field: f, amount: form[f].amount, reason: form[f].reason })), version: loaded.version })}>Update</Button>
        <Button size="sm" variant="ghost" onClick={() => setForm(JSON.parse(loaded.text))}>Cancel</Button>
        <Button size="sm" variant="ghost" onClick={() => setForm(Object.fromEntries(FIELDS.map(([f]) => [f, { amount: "", reason: "" }])))}>Clear</Button>
      </div>}
    </Card>
  );
}

type Round = { round: number; reason: string; openedBy: string; openedAt: string; closedBy: string | null; closedAt: string | null;
  before: Record<string, unknown> | null; after: Record<string, unknown> | null };

type RowChange = { section: string; line: number; id?: string; action: "added" | "deleted" | "changed"; fields?: Record<string, [unknown, unknown]>; row?: Record<string, unknown> };

const SECTION_NAMES: Record<string, string> = {
  header: "Shift Details", readings: "Meter readings", bills: "Bills", resolutions: "Unbilled litres", counterSales: "Counter sales", slips: "Credit slips",
  allocations: "Tank allocations", tenders: "Sales by MOP", cashLines: "Cash lines", cash: "Cash lines", adjustments: "Adjustments", fleetLines: "Fleet lines",
  rateReadings: "Rate change readings", trip: "Trip", rateChanges: "Rate changes", declared: "Declared totals and reasons", settlement: "Salesman settlement", handovers: "Cash handovers",
};
const shown = (v: unknown) => (v === null || v === undefined || v === "" ? "—" : typeof v === "object" ? JSON.stringify(v) : String(v));
const listOf = (v: unknown) => (Array.isArray(v) && v.length > 0 ? v.map(String).join(", ") : "none");
const rowText = (row?: Record<string, unknown>) => Object.entries(row ?? {}).filter(([k]) => k !== "id").map(([k, v]) => `${k} ${shown(v)}`).join("; ");

/** What a round did to the shift's vouchers, read from its own record: kept (FPR-01 on), cancelled by
 * the earlier cancel-and-repost version, or unproven. */
function RoundVouchers({ r }: { r: Round }) {
  const b = r.before ?? {};
  const kept = b.vouchersKept === true;
  const legacy = !kept && b.cancelled && typeof b.cancelled === "object" ? (b.cancelled as { invoices?: unknown; receipts?: unknown }) : null;
  if (kept) {
    return (
      <span data-vouchers="kept">Kept as posted: invoices {listOf(b.invoices)}; receipts {listOf(b.receipts)}; journals {listOf(b.journals)}.
        {r.after ? " The reclose posted nothing." : ""}</span>
    );
  }
  if (legacy) {
    return (
      <span data-vouchers="legacy">Cancelled by the earlier version: invoices {listOf(legacy.invoices)}; receipts {listOf(legacy.receipts)}.
        {r.after ? ` Posted at its reclose: invoices ${listOf(r.after.invoices)}; receipts ${listOf(r.after.receipts)}.` : " Not reclosed: the shift needs recovery."}</span>
    );
  }
  return <span data-vouchers="unproven">No record that the postings were kept: the shift needs recovery before it is trusted.</span>;
}

/** The round's changes, section by section and row by row, with old and new values. */
function RoundChanges({ r }: { r: Round }) {
  if (!r.after) return <p className="text-xs text-muted-foreground">In correction: the changes show once the shift closes again.</p>;
  const changes = r.after.changes as RowChange[] | undefined;
  if (!Array.isArray(changes)) return <p className="text-xs text-muted-foreground">This round was recorded by an earlier version, without row-by-row changes.</p>;
  if (changes.length === 0) return <p className="text-xs text-muted-foreground">No row changed in this round.</p>;
  const bySection = changes.reduce<Record<string, RowChange[]>>((m, c) => ((m[c.section] ??= []).push(c), m), {});
  return (
    <div className="space-y-2" data-changes>
      {Object.entries(bySection).map(([sec, list]) => (
        <div key={sec} data-section={sec}>
          <div className="text-xs font-medium">{SECTION_NAMES[sec] ?? sec}</div>
          <ul className="ml-4 list-disc text-xs">
            {list.map((c, i) => (
              <li key={i} data-change={c.action}>
                {c.action === "changed" && <>Line {c.line}: {Object.entries(c.fields ?? {}).map(([f, [o, n]]) => `${f} ${shown(o)} → ${shown(n)}`).join("; ")}</>}
                {c.action === "added" && <>Line {c.line} added: {rowText(c.row)}</>}
                {c.action === "deleted" && <>Line {c.line} deleted: {rowText(c.row)}</>}
              </li>
            ))}
          </ul>
        </div>
      ))}
    </div>
  );
}

/** Each correction round of a shift: why, who and when, the totals before and after, what happened to
 * its vouchers, and its changes row by row. */
export function CorrectionHistory({ rounds }: { rounds?: Round[] }) {
  if (!rounds || rounds.length === 0) return null;
  return (
    <Card className="space-y-2 p-3" data-corrections>
      <h2 className="font-medium">Correction history</h2>
      <Table>
        <THead><tr><TH>Round</TH><TH>Reason</TH><TH>Reopened</TH><TH>Reclosed</TH><TH className="text-right">Grand total before → after ₹</TH><TH>Vouchers</TH></tr></THead>
        <tbody>
          {rounds.map((r) => (
            <Fragment key={r.round}>
              <TR data-round={r.round}>
                <TD>{r.round}</TD><TD>{r.reason}</TD><TD className="text-sm">{r.openedBy}, {r.openedAt}</TD>
                <TD className="text-sm">{r.closedBy ? `${r.closedBy}, ${r.closedAt}` : <Badge tone="warning">In correction</Badge>}</TD>
                <TD className="text-right tabular-nums">{String(r.before?.grandTotal ?? "")} → {r.after ? String(r.after.grandTotal ?? "") : "…"}</TD>
                <TD className="text-xs"><RoundVouchers r={r} /></TD>
              </TR>
              <TR><TD colSpan={6}><details><summary className="cursor-pointer text-xs">Changes in round {r.round}</summary><RoundChanges r={r} /></details></TD></TR>
            </Fragment>
          ))}
        </tbody>
      </Table>
    </Card>
  );
}

// ---------- Masters: staff roles, expense heads ----------

function NoAccessHere() {
  return <Card className="mx-auto mt-10 max-w-lg"><EmptyState icon={<Lock />} title="No access">The fuel station module is off here, or you have no right to view it.</EmptyState></Card>;
}

function Branch({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { company } = useCompany();
  return (
    <div className="max-w-xs">
      <Field label="Branch" htmlFor="pump-branch">
        <Select id="pump-branch" value={value} onChange={(e) => onChange(e.target.value)}>
          {company.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select>
      </Field>
    </div>
  );
}

const ROLES: [string, string][] = [["manager", "Day Manager"], ["supervisor", "Supervisor"], ["dsm", "DSM"], ["driver", "Driver"]];

/** Which employees are a branch's day managers, supervisors, DSMs and drivers (the person categories). */
export function StaffRolesView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useAllowed("pump.shift");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const q = usePump<{ roles: { employeeId: string; employee: string; role: string }[] }>(`staff-roles?branch=${branch}`, allowed && !!branch);
  const staff = usePump<{ staff: { id: string; code: string; name: string }[] }>(`staff?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = usePumpCall();
  const [rows, setRows] = useState<{ employeeId: string; role: string }[] | null>(null);
  const list = rows ?? (q.data?.roles ?? []).map((r) => ({ employeeId: r.employeeId, role: r.role }));
  const save = useMutation({ mutationFn: () => call(`staff-roles?branch=${branch}`, "PUT", { roles: list.filter((r) => r.employeeId) }),
    onSuccess: () => { toast.success("Staff roles saved."); setRows(null); refresh(); } });
  const fe = fieldErrors(save.error);
  const edit = can(perms, "pump.setup", "EDIT");
  if (!allowed) return <NoAccessHere />;
  return (
    <div className="space-y-4">
      <PageHeader title="Pump staff roles" description="The employees each person category lists on the shift screens: Day Manager, Supervisor, DSM and Driver. Employee lists every working employee." />
      <Branch value={branch} onChange={(b) => { setBranch(b); setRows(null); }} />
      <Card className="space-y-2 p-3">
        {list.length === 0 && <p className="text-sm text-muted-foreground">No role yet.</p>}
        {list.map((r, i) => (
          <fieldset key={i} disabled={!edit} className="flex flex-wrap items-center gap-2" data-role={r.role}>
            <Select aria-label="Employee" value={r.employeeId} onChange={(e) => setRows(list.map((x, j) => (j === i ? { ...x, employeeId: e.target.value } : x)))}>
              <option value="">Employee…</option>
              {(staff.data?.staff ?? []).map((s) => <option key={s.id} value={s.id}>{s.name} ({s.code})</option>)}
            </Select>
            <Select aria-label="Role" value={r.role} onChange={(e) => setRows(list.map((x, j) => (j === i ? { ...x, role: e.target.value } : x)))}>
              {ROLES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
            </Select>
            <Button variant="ghost" size="sm" onClick={() => setRows(list.filter((_, j) => j !== i))}>Remove</Button>
            {fe[`roles.${i}`] && <span className="text-sm text-destructive">{fe[`roles.${i}`]}</span>}
          </fieldset>
        ))}
        {edit && <div className="flex gap-2">
          <Button variant="ghost" size="sm" onClick={() => setRows([...list, { employeeId: "", role: "dsm" }])}>Add</Button>
          <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save</Button>
        </div>}
      </Card>
    </div>
  );
}

type ExpenseItem = { id: string; head: string; particular: string; accountId: string; account: string | null; active: boolean };

/** Expense heads and their particulars, each with the expense account it posts to (Shift Expenses). */
export function ExpenseItemsView() {
  const { perms } = useCompany();
  const allowed = useAllowed("pump.shift");
  const q = usePump<{ items: ExpenseItem[]; accounts: { id: string; name: string }[] }>("expense-items", allowed);
  const { call, refresh } = usePumpCall();
  const [rows, setRows] = useState<ExpenseItem[] | null>(null);
  const list = rows ?? q.data?.items ?? [];
  const save = useMutation({ mutationFn: () => call("expense-items", "PUT", { items: list.filter((x) => x.active || x.id).map((x) => ({ id: x.id, head: x.head, particular: x.particular, accountId: x.accountId, active: x.active })) }),
    onSuccess: () => { toast.success("Expense heads saved."); setRows(null); refresh(); } });
  const fe = fieldErrors(save.error);
  const edit = can(perms, "pump.setup", "EDIT");
  if (!allowed) return <NoAccessHere />;
  const set = (i: number, x: Partial<ExpenseItem>) => setRows(list.map((y, j) => (j === i ? { ...y, ...x } : y)));
  return (
    <div className="space-y-4">
      <PageHeader title="Expense heads" description="Shift Expenses pick an expense head, then one of its particulars; each particular posts to its own expense account." />
      <Card className="space-y-2 p-3">
        {list.length === 0 && <p className="text-sm text-muted-foreground">No expense head yet.</p>}
        {list.map((x, i) => (
          <fieldset key={x.id || i} disabled={!edit} className="flex flex-wrap items-center gap-2" data-expense={`${x.head}:${x.particular}`}>
            <Input aria-label="Expense head" className="w-48" value={x.head} onChange={(e) => set(i, { head: e.target.value })} />
            <Input aria-label="Particular" className="w-48" value={x.particular} onChange={(e) => set(i, { particular: e.target.value })} />
            <Select aria-label="Expense account" value={x.accountId} onChange={(e) => set(i, { accountId: e.target.value })}>
              <option value="">Expense account…</option>
              {(q.data?.accounts ?? []).map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
            </Select>
            <label className="flex items-center gap-1 text-sm"><input type="checkbox" checked={x.active} onChange={(e) => set(i, { active: e.target.checked })} /> Active</label>
            {fe[`items.${i}`] && <span className="text-sm text-destructive">{fe[`items.${i}`]}</span>}
          </fieldset>
        ))}
        {edit && <div className="flex gap-2">
          <Button variant="ghost" size="sm" onClick={() => setRows([...list, { id: "", head: "", particular: "", accountId: "", account: null, active: true }])}>Add particular</Button>
          <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save</Button>
        </div>}
      </Card>
    </div>
  );
}

/** Expense head, then a particular of it (Shift Expenses). */
export function ExpensePick({ value, onChange, disabled }: { value: string; onChange: (id: string, name: string) => void; disabled?: boolean }) {
  const q = usePump<{ items: ExpenseItem[] }>("expense-items", !disabled);
  const items = (q.data?.items ?? []).filter((x) => x.active || x.id === value);
  const current = items.find((x) => x.id === value);
  const [head, setHead] = useState(current?.head ?? "");
  const h = head || current?.head || "";
  const heads = [...new Set(items.map((x) => x.head))];
  return (<>
    <Select aria-label="Expense head" disabled={disabled} value={h} onChange={(e) => { setHead(e.target.value); onChange("", ""); }}>
      <option value="">Expense head…</option>
      {heads.map((x) => <option key={x} value={x}>{x}</option>)}
    </Select>
    <Select aria-label="Expense particular" disabled={disabled || !h} value={value} onChange={(e) => onChange(e.target.value, items.find((x) => x.id === e.target.value)?.particular ?? "")}>
      <option value="">{h ? "Particular…" : "Choose a head first"}</option>
      {items.filter((x) => x.head === h).map((x) => <option key={x.id} value={x.id}>{x.particular}</option>)}
    </Select>
  </>);
}

/** A day's correction rounds: why, who and when, and the Day Start header, MIS, tanks, meters and
 * rates before and after (what a round's record holds; older records show what they kept). */
export function DayCorrectionHistory({ dayId }: { dayId: string }) {
  const q = usePump<{ state: string; corrections: Round[] }>(`days/${dayId}/corrections`, !!dayId);
  const rounds = q.data?.corrections ?? [];
  if (rounds.length === 0) return null;
  const v = (r: Record<string, unknown> | null, k: string) => (r && r[k] != null ? String(r[k]) : "—");
  const rows = (r: Record<string, unknown> | null, k: string, name: string, fields: string[]) => {
    const list = r && Array.isArray(r[k]) ? (r[k] as Record<string, unknown>[]) : null;
    if (!list) return "not recorded";
    if (list.length === 0) return "none";
    return list.map((x) => `${String(x[name] ?? "")}: ${fields.map((f) => `${f} ${shown(x[f])}`).join(", ")}`).join("; ");
  };
  const detail: [string, (r: Record<string, unknown> | null) => string][] = [
    ["Day hours", (r) => `${v(r, "startAt")} to ${v(r, "endAt")}, ${v(r, "shiftsPlanned")} shift(s)`],
    ["MIS narration", (r) => v(r, "narration")], ["MIS remark", (r) => v(r, "remark")],
    ["Tank position", (r) => rows(r, "tanks", "tank", ["manualStock", "atgStock", "density"])],
    ["Meter openings", (r) => rows(r, "meters", "nozzle", ["opening"])],
    ["Rates", (r) => rows(r, "rates", "item", ["rate"])],
  ];
  return (
    <Card className="space-y-2 p-3" data-day-corrections>
      <h2 className="font-medium">Day correction history</h2>
      <Table>
        <THead><tr><TH>Round</TH><TH>Reason</TH><TH>Reopened</TH><TH>Reclosed</TH><TH>Manager before → after</TH><TH>EOD No. before → after</TH><TH>MIS narration after</TH></tr></THead>
        <tbody>
          {rounds.map((r) => (
            <Fragment key={r.round}>
              <TR data-round={r.round}>
                <TD>{r.round}</TD><TD>{r.reason}</TD><TD className="text-sm">{r.openedBy}, {r.openedAt}</TD>
                <TD className="text-sm">{r.closedBy ? `${r.closedBy}, ${r.closedAt}` : <Badge tone="warning">In correction</Badge>}</TD>
                <TD className="text-sm">{v(r.before, "manager")} → {r.after ? v(r.after, "manager") : "…"}</TD>
                <TD className="text-sm">{v(r.before, "eodNo")} → {r.after ? v(r.after, "eodNo") : "…"}</TD>
                <TD className="text-sm">{r.after ? v(r.after, "narration") : ""}</TD>
              </TR>
              <TR><TD colSpan={7}><details><summary className="cursor-pointer text-xs">Details of round {r.round}</summary>
                <Table data-day-round-detail={r.round}><THead><tr><TH>Part</TH><TH>Before</TH><TH>After</TH></tr></THead><tbody>
                  {detail.map(([label, f]) => <TR key={label}><TD className="text-xs">{label}</TD><TD className="text-xs">{f(r.before)}</TD><TD className="text-xs">{r.after ? f(r.after) : "in correction"}</TD></TR>)}
                </tbody></Table>
              </details></TD></TR>
            </Fragment>
          ))}
        </tbody>
      </Table>
    </Card>
  );
}

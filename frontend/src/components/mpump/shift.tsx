"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { useParams } from "next/navigation";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { Loaded, fieldErrors, formError } from "@/components/admin/shared";
import { can } from "@/lib/permissions";
import { RecordsTable, dmy, istTime, type RecordCol } from "@/components/pump/records";
import { RATE_TYPES, STATE_TONE, rateFor } from "@/components/pump/correction";
import { type MpAttempt, type MpCorrection, MpBranchPick, MpDraftContext, MpNoAccess, SubmitBar, CancelState, correctionKey, ownCorrections, readCorrections, setCorrection, unsavedOf, useGuardedCancel, useDraft, useMp, useMpAllowed, useMpCall, useMpClose, useMpCloseRelease, useMpCorrections, useMpDraftStore } from "./shared";
import type { MpDay } from "./daily";
import { MpShiftClose, MpShiftMoney } from "./money";

/**
 * Moving Pump Shift Update (stage 2): Shift Sale Records with the shift opening, Shift Details and the
 * Tanker Detail grid, each tanker's transfer voucher with its four tabs (Pump Test, Transfer Qty, Net
 * Sale Qty, Shortage/Excess) and the Total Transfer Breakdown. Every total is the server's, from the lines.
 */

type ShiftRec = { id: string; dayId: string; state: string; status: string; eodNo: number; no: number; day: string; startAt: string; endAt: string; supervisor: string;
  litres: Record<string, string>; nozzleSaleAmount: string; enteredBy: string | null; enteredAt: string; updatedBy: string | null; updatedAt: string | null };

export function MpShiftRecordsView() {
  const { company, branchId, perms, href } = useCompany();
  const allowed = useMpAllowed("mpump.shift");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const q = useMp<{ shifts: ShiftRec[] }>(`shifts?branch=${branch}`, allowed && !!branch);
  const days = useMp<{ days: MpDay[] }>(`days?branch=${branch}`, allowed && !!branch);
  const sups = useMp<{ options: { id: string; name: string }[] }>(`people?branch=${branch}&role=supervisor`, allowed && !!branch);
  const { call, refresh } = useMpCall();
  const [sup, setSup] = useState("");
  const [endTime, setEndTime] = useState("");
  const open = (days.data?.days ?? []).find((d) => d.status === "open");
  const openShift = useMutation({ mutationFn: () => call<{ id: string }>(`days/${open?.id}/shifts`, "POST", { supervisorId: sup, endTime }),
    onSuccess: () => { toast.success("Shift opened."); setSup(""); refresh(); } });
  if (!allowed) return <MpNoAccess />;
  const fe = fieldErrors(openShift.error);
  const products = Array.from(new Set((q.data?.shifts ?? []).flatMap((s) => Object.keys(s.litres))));
  const cols: RecordCol<ShiftRec>[] = [
    { label: "Shift Status", cell: (r) => <Badge tone={STATE_TONE[r.state] ?? "neutral"}>{r.state}</Badge>, text: (r) => r.state },
    { label: "EOD No.", cell: (r) => String(r.eodNo), numeric: true },
    { label: "Shift No.", cell: (r) => String(r.no), numeric: true },
    { label: "Shift Date", cell: (r) => dmy(r.day), sort: (r) => r.day },
    { label: "Start Time", cell: (r) => istTime(r.startAt), sort: (r) => r.startAt },
    { label: "End Time", cell: (r) => istTime(r.endAt), sort: (r) => r.endAt },
    { label: "Supervisor", cell: (r) => r.supervisor },
    ...products.map((p): RecordCol<ShiftRec> => ({ label: `${p} Sale Ltr`, cell: (r) => r.litres[p] ?? "0.000", numeric: true })),
    { label: "Nozzle Sale Amount", cell: (r) => r.nozzleSaleAmount, numeric: true },
    { label: "Entry User", cell: (r) => r.enteredBy ?? "" },
    { label: "Entry Date & Time", cell: (r) => istTime(r.enteredAt), sort: (r) => r.enteredAt },
    { label: "Modified User", cell: (r) => r.updatedBy ?? "" },
    { label: "Modified Date & Time", cell: (r) => istTime(r.updatedAt), sort: (r) => r.updatedAt ?? "" },
  ];
  const lastShift = open ? open.shifts + 1 >= open.shiftsPlanned : true;
  return (
    <div className="space-y-4">
      <PageHeader title="Moving Pump Shift Sale Records" description="Each shift of the Fuel On Call Delivery with its sale litres by product (deliveries only) and amount; View opens the shift's Tanker Detail." />
      <MpBranchPick value={branch} onChange={setBranch} />
      {open && can(perms, "mpump.shift", "CREATE") && open.shifts < open.shiftsPlanned && (
        <Card className="flex flex-wrap items-end gap-3 p-3" data-open-shift>
          <span className="text-sm">Day {dmy(open.day)} (EOD {open.eodNo}): shift {open.shifts + 1} of {open.shiftsPlanned}</span>
          <Field label="Shift Supervisor Incharge" htmlFor="ms-sup" error={fe.supervisorId}>
            <Select id="ms-sup" value={sup} onChange={(e) => setSup(e.target.value)}>
              <option value="">Choose…</option>
              {(sups.data?.options ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
            </Select>
          </Field>
          {!lastShift && <Field label="Shift End Time" htmlFor="ms-end" error={fe.endTime}><Input id="ms-end" type="time" step={1} value={endTime} onChange={(e) => setEndTime(e.target.value)} /></Field>}
          <Button loading={openShift.isPending} onClick={() => openShift.mutate()}>Open shift</Button>
          {openShift.error && !fe.supervisorId && <span className="text-sm text-destructive">{errorMessage(openShift.error)}</span>}
        </Card>
      )}
      <Loaded query={q}>
        {(d) => <RecordsTable name="Moving Pump Shift Sale Records" rows={d.shifts} cols={cols} rowKey={(x) => x.id} empty="No Moving Pump shift yet."
          action={(x) => <Link className="text-primary underline" href={href(`mpump/shifts/${x.id}`)}>View</Link>} />}
      </Loaded>
    </div>
  );
}

export type Tanker = { unitId: string; code: string; name: string; kind: string; vehicle: string | null; itemId: string; item: string; opening: string; closing: string | null;
  dispensed: string; pumpTest: string; transfer: string; netSales: string; delivered: string; shortage: string; excess: string; difference: string; amount: string; billedQty: string;
  billedAmount: string; differenceAmount: string; driverId: string | null; driver: string | null; lines: number; transferIn: string; book: string };
export type MpShift = { id: string; ref: string; dayId: string; branchId: string; no: number; status: string; correctionRound: number; state: string; version: number; eodNo: number; day: string;
  manager: string; dayStart: string; dayEnd: string; supervisorId: string; supervisor: string; startAt: string; endAt: string; rates: { itemId: string; item: string; rate: string }[];
  tankers: Tanker[]; totals: Record<string, string>;
  /** MP-15: in a correction that keeps the shift's postings, what a correction can change on this build. */
  correctionSave?: { supported: boolean; reason?: string } };

export function MpShiftRoute() {
  const { shiftId } = useParams<{ shiftId: string }>();
  return <MpShiftView shiftId={shiftId} />;
}

export function MpShiftView({ shiftId }: { shiftId: string }) {
  const { perms } = useCompany();
  const allowed = useMpAllowed("mpump.shift");
  const q = useMp<MpShift>(`shifts/${shiftId}`, allowed);
  const drivers = useMp<{ options: { id: string; name: string }[] }>(`people?branch=${q.data?.branchId}&role=driver`, allowed && !!q.data);
  const { call, refresh } = useMpCall();
  // MP-13: while a close of this shift is on its way, being read back or unknown, nothing on the
  // shift is edited, on any tab, even where the close panel is not shown (a tanker's voucher).
  const closeHold = useMpClose(shiftId).hold;
  useMpCloseRelease(q.data);
  const [edits, setEditsRaw] = useState<Record<string, { closing: string; driverId: string }>>({});
  // MP-01: Tanker Detail edits are bound to the version they were typed against; a save sends that
  // version (the server refuses it if someone saved meanwhile) and adopts only the version it answers.
  const [editBase, setEditBase] = useState<number | null>(null);
  const setEdits = (next: Record<string, { closing: string; driverId: string }>) => {
    if (editBase === null && q.data) setEditBase(q.data.version);
    setEditsRaw(next);
    if (Object.keys(next).length === 0) setEditBase(null);
  };
  const latestEdits = useRef(edits);
  useEffect(() => { latestEdits.current = edits; }, [edits]);
  const [voucher, setVoucher] = useState<string | null>(null);
  const [breakdown, setBreakdown] = useState(false);
  // The money and tanker line forms' unsaved input and unanswered submissions (MP-01, MP-06, MP-07):
  // kept here across tabs and tankers, keyed by shift, and they hold the close. Opening a draft's
  // key shows its tanker and tab, or its money voucher.
  const [voucherTab, setVoucherTab] = useState("test");
  const [moneyTab, setMoneyTab] = useState("mop");
  const [focusLine, setFocusLine] = useState<string | null>(null);
  const openDraft = useCallback((key: string) => {
    const [, kind, a, b, c] = key.split("|");
    if (kind === "line") { setVoucher(a); setVoucherTab(b); }
    if (kind === "entry") { setVoucher(null); setMoneyTab(a); }
    // MP-23: a correction opens its tanker, the Net Sale Qty tab and its own row.
    if (kind === "correct") { setVoucher(a); setVoucherTab(b); setFocusLine(c); }
  }, []);
  const draftCtx = useMpDraftStore(openDraft);
  const { companyId, me } = useCompany();
  const actor = me?.user?.id ?? "";
  // MP-23: another operator's correction, kept in this page's memory, neither holds this operator's
  // close nor shows; it stays as it is.
  const mine = ownCorrections(draftCtx.store.corrections ?? {}, companyId, actor);
  const held = unsavedOf({ ...draftCtx.store, corrections: mine }).filter((d) => d.key.startsWith(`${shiftId}|`));
  const save = useMutation({
    mutationFn: (x: { s: MpShift; sent: Record<string, { closing: string; driverId: string }>; version: number }) => call<{ version: number }>(`shifts/${shiftId}/tankers`, "PUT", { version: x.version,
      lines: x.s.tankers.map((t) => ({ unitId: t.unitId, closing: x.sent[t.unitId]?.closing ?? t.closing ?? "", driverId: x.sent[t.unitId]?.driverId ?? t.driverId ?? "" })) }),
    // Only the edits the server confirmed are cleared; anything typed since stays, on the confirmed version.
    onSuccess: (r, x) => {
      toast.success("Tanker Detail saved.");
      const left = Object.fromEntries(Object.entries(latestEdits.current).filter(([u, e]) => JSON.stringify(e) !== JSON.stringify(x.sent[u])));
      setEditsRaw(left);
      setEditBase(Object.keys(left).length > 0 ? r.version : null);
      refresh();
    },
  });
  if (!allowed) return <MpNoAccess />;
  const fe = fieldErrors(save.error);
  return (
    <Loaded query={q}>
      {(s) => {
        // MP-23: the rights are the ones at the shift's branch, as the server checks them.
        const edit = (s.status === "open" || s.status === "correction") && can(perms, "mpump.shift", "CREATE", s.branchId) && closeHold === null;
        const v = (t: Tanker) => edits[t.unitId] ?? { closing: t.closing ?? "", driverId: t.driverId ?? "" };
        const tankerDirty = Object.keys(edits).length > 0;
        const stale = tankerDirty && editBase !== null && s.version > editBase;
        const unsaved = [...(tankerDirty ? ["Tanker Detail"] : []), ...held.map((d) => `${d.label} (${d.what})`)];
        const blocked = save.isPending ? "Wait until the Tanker Detail save finishes."
          : stale ? "Someone saved this shift after you changed Tanker Detail. Reload it first; your values are kept here."
          : unsaved.length > 0 ? `Save or clear your unsaved entries first: ${unsaved.join(", ")}.` : null;
        return (
          <MpDraftContext.Provider value={draftCtx}>
          <div className="space-y-4">
            <PageHeader title={`Moving Pump shift ${s.no} · ${dmy(s.day)}`} description="Shift Details and the Tanker Detail of each tanker and metered unit. Transfer opens the tanker's Pump Test, Transfer Qty, Net Sale Qty and Shortage/Excess." />
            <Card className="grid gap-2 p-3 text-sm sm:grid-cols-3 lg:grid-cols-4" data-shift-details>
              <div><span className="text-muted-foreground">Shift Sale Reference Number: </span>{s.ref}</div>
              <div><span className="text-muted-foreground">EOD Number: </span>{s.eodNo}</div>
              <div><span className="text-muted-foreground">EOD Date: </span>{dmy(s.day)}</div>
              <div><span className="text-muted-foreground">Day Manager Incharge: </span>{s.manager}</div>
              <div><span className="text-muted-foreground">EOD Start / End: </span>{istTime(s.dayStart)} to {istTime(s.dayEnd)}</div>
              <div><span className="text-muted-foreground">Shift Sequence: </span>{s.no}</div>
              {s.rates.map((r) => <div key={r.itemId}><span className="text-muted-foreground">{r.item} Rate: </span>₹{r.rate}</div>)}
              <div><span className="text-muted-foreground">Shift Supervisor Incharge: </span>{s.supervisor}</div>
              <div><span className="text-muted-foreground">Shift Start / End: </span>{istTime(s.startAt)} to {istTime(s.endAt)}</div>
              <div><Badge tone={STATE_TONE[s.state] ?? "neutral"}>{s.state}</Badge></div>
            </Card>
            <Card className="grid gap-2 p-3 text-sm sm:grid-cols-4" data-shift-totals>
              <div><span className="text-muted-foreground">Total Nozzle Sale Amount: </span><b className="tabular-nums">₹{s.totals.nozzleSaleAmount}</b></div>
              <div><span className="text-muted-foreground">Total Pump Test / Flush Litre: </span><b className="tabular-nums">{s.totals.pumpTest}</b></div>
              <div><span className="text-muted-foreground">Total Stock Transfer Litre: </span><b className="tabular-nums">{s.totals.transfer}</b></div>
              <div><span className="text-muted-foreground">Total Sale Litre: </span><b className="tabular-nums">{s.totals.sale}</b></div>
            </Card>
            <Card className="space-y-2 overflow-x-auto p-3" data-tanker-detail>
              <div className="flex items-center justify-between"><h2 className="font-medium">Tanker Detail</h2>
                <Button variant="outline" size="sm" onClick={() => setBreakdown(!breakdown)}>{breakdown ? "Hide Total Transfer Breakdown" : "Total Transfer Breakdown"}</Button></div>
              {save.error && formError(save.error, []) && <Alert tone="error" title="Not saved">{formError(save.error, [])}</Alert>}
              <Table>
                <THead><tr><TH>Tanker No.</TH><TH>Product</TH><TH>Opening Meter</TH><TH>Closing Meter</TH><TH>Total Dispensed Qty</TH><TH>Transfer</TH><TH>Pump Test Qty</TH>
                  <TH>Total Transfer Qty</TH><TH>Net Sales Qty</TH><TH>Difference Qty</TH><TH>Total Amount</TH><TH>Driver Name</TH></tr></THead>
                <tbody>
                  {s.tankers.map((t, i) => (
                    <TR key={t.unitId} data-unit={t.code}>
                      <TD><code>{t.code}</code> {t.vehicle ?? t.name}</TD><TD>{t.item}</TD><TD className="tabular-nums">{t.opening}</TD>
                      <TD><Input aria-label={`Closing ${t.code}`} inputMode="decimal" className="w-28" disabled={!edit} value={v(t).closing}
                        onChange={(e) => setEdits({ ...edits, [t.unitId]: { ...v(t), closing: e.target.value } })} />
                        {fe[`lines.${i}.closing`] && <span className="block text-xs text-destructive">{fe[`lines.${i}.closing`]}</span>}</TD>
                      <TD className="text-right tabular-nums">{t.dispensed}</TD>
                      <TD><Button variant="ghost" size="sm" disabled={Number(t.dispensed) === 0 && t.lines === 0 && t.kind !== "storage" && Number(t.transferIn) === 0}
                        onClick={() => setVoucher(voucher === t.unitId ? null : t.unitId)}>Transfer</Button></TD>
                      <TD className="text-right tabular-nums">{t.pumpTest}</TD><TD className="text-right tabular-nums">{t.transfer}</TD>
                      <TD className="text-right tabular-nums">{t.netSales}</TD>
                      <TD className="text-right tabular-nums">{Number(t.difference) !== 0 ? <Badge tone="warning">{t.difference}</Badge> : t.difference}</TD>
                      <TD className="text-right tabular-nums">{t.amount}</TD>
                      <TD><Select aria-label={`Driver ${t.code}`} disabled={!edit} value={v(t).driverId} onChange={(e) => setEdits({ ...edits, [t.unitId]: { ...v(t), driverId: e.target.value } })}>
                        <option value="">Choose…</option>
                        {(drivers.data?.options ?? []).map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}
                      </Select></TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
              {stale && <p className="text-xs text-destructive" data-tanker-stale="">Someone saved this shift after you changed Tanker Detail here. Your values are kept; saving them is refused until you reload.</p>}
              {edit && <div className="flex gap-2"><Button loading={save.isPending} onClick={() => save.mutate({ s, sent: edits, version: editBase ?? s.version })}>Save</Button><Button variant="outline" onClick={() => setEdits({})}>Clear</Button></div>}
            </Card>
            {s.status === "correction" && s.correctionSave && <div data-correction-guard={s.correctionSave.supported ? "amend" : "kept"}>
              <Alert tone="info" title={s.correctionSave.supported ? "Corrected in place" : "What this shift posted stays posted"}>{s.correctionSave.reason}</Alert></div>}
            {closeHold && <p className="text-xs text-muted-foreground" data-close-held="">{closeHold === "unknown" ? "Close status unknown: nothing on this shift can be changed until Check status on Shift Final Reconciliation settles it." : "A close of this shift is waiting for its answer; nothing on it can be changed meanwhile."}</p>}
            <CorrectionRecovery shift={s} corrections={mine} />
            {voucher && <TankerVoucher shift={s} unitId={voucher} edit={edit} tab={voucherTab} setTab={setVoucherTab} focusLine={focusLine} onClose={() => { setVoucher(null); setFocusLine(null); }} />}
            {breakdown && <Breakdown shiftId={s.id} />}
            {!voucher && <MpShiftMoney shift={s} edit={edit} tab={moneyTab} setTab={setMoneyTab} />}
            {!voucher && <MpShiftClose shift={s} blocked={blocked} held={held} onOpen={openDraft} />}
          </div>
          </MpDraftContext.Provider>
        );
      }}
    </Loaded>
  );
}

type Line = { id: string; kind: string; unitId: string; unit: string; to: string | null; opening: string | null; closing: string | null; qty: string; qtyReason: string | null;
  disposal: string | null; category: string | null; particular: string | null; vehicleNo: string | null; item: string; rateType: string | null; rate: string | null; amount: string | null;
  billedRateType: string | null; billedRate: string | null; billedQty: string | null; billedAmount: string | null; differenceAmount: string | null; challan: string | null; remarks: string | null;
  status: string; cancelReason: string | null; by: string | null; at: string };
type Voucher = { tanker: Tanker; lines: Line[]; available: string; categories: Record<string, string>;
  shift: { ref: string; eodNo: number; day: string; startAt: string; endAt: string; status: string; rates: { itemId: string; item: string; rate: string }[]; version?: number; correctionRound?: number } };

const TABS: [string, string][] = [["test", "Pump Test"], ["transfer", "Transfer Qty"], ["delivery", "Net Sale Qty"], ["variance", "Shortage/Excess"]];
const RATE_LABEL = Object.fromEntries(RATE_TYPES);

/** A tanker's transfer voucher: its meter and what is allocated, then the four tabs. */
/**
 * MP-15: in a correction that keeps the shift's postings (and where this build amends them in place),
 * a posted delivery's rate and billed figures are corrected on the same line in one step. The litres
 * stay; the server refuses a change of the billed quantity while Common cannot amend posted stock.
 */
type CorrectLine = { id: string; rateType?: string | null; rate?: string | null; billedRateType?: string | null; billedRate?: string | null; billedQty?: string | null; vehicleNo?: string | null };
const lineSnap = (l: CorrectLine) => ({ rateType: l.rateType ?? "day", rate: l.rate ?? "", billedRateType: l.billedRateType ?? "day", billedRate: l.billedRate ?? "", billedQty: l.billedQty ?? "" });

/**
 * MP-21: a posted delivery's rate correction is bound to one snapshot, taken when editing starts: the
 * shift's version and round (which the voucher read must agree with) and the line's figures. A first
 * Save on a shift saved since is refused here, before anything is sent. The first send freezes the
 * whole request (body, version, round and key); a lost answer is sent again exactly, also after a
 * refresh, a tab change, Back or reopening. Editing, sending and unknown corrections hold the shift's
 * close and take no change while a close is held.
 *
 * MP-22: rights are checked for the shift's branch. Without APPROVE a manual rate already on the line
 * is kept as it is (shown, not changeable) and the other side may be corrected; a new or changed manual
 * rate needs APPROVE, and day pricing is never put in its place silently. Billed litres stay locked.
 */
function DeliveryCorrect({ line, shift, unitId, unitCode, voucherAt, closeHold }: { line: CorrectLine; shift: MpShift; unitId: string; unitCode: string; voucherAt: { version?: number; correctionRound?: number }; closeHold: string | null }) {
  const { call, refresh } = useMpCall();
  const { perms, me, companyId } = useCompany();
  const actor = me?.user?.id ?? "";
  const key = correctionKey({ shiftId: shift.id, unitId, tab: "delivery", lineId: line.id, company: companyId, actor, round: shift.correctionRound });
  const all = useMpCorrections();
  const op = all[key] ?? null;
  const approver = can(perms, "mpump.shift", "APPROVE", shift.branchId);
  const mayEdit = can(perms, "mpump.shift", "EDIT", shift.branchId);
  const agree = voucherAt.version === shift.version && voucherAt.correctionRound === shift.correctionRound;
  const startEdit = () => {
    if (!mayEdit || closeHold || !agree || op) return;
    const l = lineSnap(line);
    setCorrection(key, { label: `Delivery rate correction, ${unitCode} ${line.vehicleNo ?? ""}`.trim(), actor, state: "editing", version: shift.version, round: shift.correctionRound, line: l,
      f: { rateType: l.rateType, rate: l.rate, billedRateType: l.billedRateType, billedRate: l.billedRate, reason: "" },
      company: companyId, branch: shift.branchId, unitId, tab: "delivery", lineId: line.id });
  };
  if (!op) {
    return <span className="flex flex-col items-start gap-1">
      <Button variant="ghost" size="sm" disabled={!mayEdit || closeHold !== null || !agree} onClick={startEdit}>Correct rate</Button>
      {!agree && <span className="text-xs text-muted-foreground" data-correct-wait="">The voucher and the shift were read at different versions; wait for the screen to refresh.</span>}
    </span>;
  }
  const l = op.line, f = op.f;
  // A manual side already on the line stays as it was unless the operator may approve a manual rate.
  const manualLocked = (k: "rateType" | "billedRateType") => l[k] === "manual" && !approver;
  const typesFor = (k: "rateType" | "billedRateType") => RATE_TYPES.filter(([t]) => t !== "manual" || approver || manualLocked(k));
  const stale = op.state === "editing" && (op.version !== shift.version || op.round !== shift.correctionRound);
  const frozen = op.state !== "editing" || closeHold !== null;
  const edit = (patch: Record<string, string>) => { if (!frozen) setCorrection(key, { ...op, f: { ...f, ...patch }, error: undefined }); };
  const send = async (body: Record<string, unknown>) => {
    const cur = readCorrections()[key];
    if (!cur || cur.state === "sending" || closeHold) return;
    setCorrection(key, { ...cur, state: "sending", sent: body, error: undefined });
    const mine = () => readCorrections()[key]?.sent?.requestKey === body.requestKey;
    try {
      await call(`lines/${line.id}/correct`, "POST", body);
      if (!mine()) return;
      setCorrection(key, null);
      toast.success("Delivery corrected; the reclose amends its invoice in place.");
      refresh();
    } catch (e) {
      if (!mine()) return;
      const now = readCorrections()[key]!;
      // A lost answer keeps the frozen request to send again; a refusal saved nothing and returns to editing on the same snapshot.
      if (!(e instanceof ApiError) || e.status >= 500) setCorrection(key, { ...now, state: "unknown" });
      // MP-24: a key saved in an earlier round is that round's outcome, not an edit now: nothing changed.
      else if (e.code === "earlier_round") { setCorrection(key, null); toast.error(errorMessage(e)); refresh(); }
      else setCorrection(key, { ...now, state: "editing", sent: undefined, error: errorMessage(e) });
    }
  };
  const save = () => {
    if (op.state !== "editing" || stale || closeHold || !mayEdit || f.reason.trim().length < 3) return;
    const manual = (k: "rateType" | "billedRateType", r: "rate" | "billedRate") => (f[k] === "manual" ? (manualLocked(k) ? l[r] : f[r]) : "");
    void send({ rateType: manualLocked("rateType") ? "manual" : f.rateType, rate: manual("rateType", "rate"), billedRateType: manualLocked("billedRateType") ? "manual" : f.billedRateType,
      billedRate: manual("billedRateType", "billedRate"), billedQty: l.billedQty, reason: f.reason, version: op.version, round: op.round, requestKey: crypto.randomUUID() });
  };
  const back = () => { if (op.state === "editing") setCorrection(key, null); };
  return (
    <div className="space-y-1" data-delivery-correct={line.id} data-correct-state={op.state}>
      {(["rateType", "billedRateType"] as const).map((k) => (
        <Select key={k} aria-label={k === "rateType" ? "Corrected rate type" : "Corrected billed rate type"} value={manualLocked(k) ? "manual" : f[k]} disabled={frozen || manualLocked(k)}
          onChange={(e) => edit({ [k]: e.target.value })}>
          {typesFor(k).map(([t, lb]) => <option key={t} value={t}>{lb}</option>)}</Select>
      ))}
      {(["rateType", "billedRateType"] as const).some(manualLocked) && <p className="text-xs text-muted-foreground" data-manual-kept="">The manual rate already on this delivery is kept as it is: changing a manual rate needs the right to approve shift entries at this branch.</p>}
      {(f.rateType === "manual" || manualLocked("rateType")) && <Input aria-label="Corrected rate" placeholder="Rate" className="w-28" inputMode="decimal" value={manualLocked("rateType") ? l.rate : f.rate} disabled={frozen || manualLocked("rateType")} onChange={(e) => edit({ rate: e.target.value })} />}
      {(f.billedRateType === "manual" || manualLocked("billedRateType")) && <Input aria-label="Corrected billed rate" placeholder="Billed rate" className="w-28" inputMode="decimal" value={manualLocked("billedRateType") ? l.billedRate : f.billedRate} disabled={frozen || manualLocked("billedRateType")} onChange={(e) => edit({ billedRate: e.target.value })} />}
      <Input aria-label="Billed litres" className="w-28" value={l.billedQty} disabled readOnly />
      <p className="text-xs text-muted-foreground" data-qty-locked="">Billed litres stay: changing them changes the stock the shift posted, which Common cannot amend yet.</p>
      <Input aria-label="Correction reason" placeholder="Why" className="w-28" value={f.reason} disabled={frozen} onChange={(e) => edit({ reason: e.target.value })} />
      {stale && <p className="text-xs text-destructive" data-correct-stale="">The shift was saved after this correction was started (version {op.version} → {shift.version}). Nothing was sent: go Back and start it again on the newer figures.</p>}
      {op.error && <p className="text-xs text-destructive" data-correct-error="">{op.error}</p>}
      {op.state === "unknown" && <p className="text-xs text-destructive" data-correct-error="">No answer came. Send again sends the same correction with the same key; the server answers it once.</p>}
      {closeHold && <p className="text-xs text-muted-foreground" data-correct-held="">A close of this shift is held: the correction waits until it is settled.</p>}
      <div className="flex gap-1">
        {op.state === "unknown" ? <Button size="sm" disabled={closeHold !== null} onClick={() => { if (op.sent) void send(op.sent); }}>Send again</Button>
          : <Button size="sm" loading={op.state === "sending"} disabled={op.state !== "editing" || stale || closeHold !== null || !mayEdit || f.reason.trim().length < 3} onClick={save}>Save</Button>}
        <Button size="sm" variant="ghost" disabled={op.state !== "editing"} onClick={back}>Back</Button></div>
    </div>
  );
}

/**
 * MP-23: a correction of this operator that cannot be reached on screen (an earlier correction round,
 * a line no longer active, the edit right withdrawn, or no answer received) is settled here by its
 * exact key: the server's record says it was saved, a moved version or round or an inactive line says
 * it was not and cannot be, otherwise it is not known yet and keeps holding the close. A correction
 * never sent is simply discarded. The status read needs only the view right at the shift's branch.
 */
function CorrectionRecovery({ shift, corrections }: { shift: MpShift; corrections: Record<string, MpCorrection> }) {
  const { read, refresh } = useMpCall();
  const { perms } = useCompany();
  const mayEdit = can(perms, "mpump.shift", "EDIT", shift.branchId);
  const [notes, setNotes] = useState<Record<string, string>>({});
  const stuck = Object.entries(corrections).filter(([k, c]) => k.startsWith(`${shift.id}|`) && c.state !== "sending"
    && (c.state === "unknown" || c.round !== shift.correctionRound || !mayEdit || shift.status !== "correction"));
  if (stuck.length === 0 && Object.keys(notes).length === 0) return null;
  const check = async (k: string, c: MpCorrection) => {
    if (!c.sent) { setCorrection(k, null); setNotes((n) => ({ ...n, [k]: "Nothing of it was sent; it was discarded." })); return; }
    try {
      const r = await read<{ found: boolean; savedRound?: number; version: number; round: number; lineActive: boolean }>(`lines/${c.lineId}/correction-status?requestKey=${encodeURIComponent(String(c.sent.requestKey))}`);
      if (readCorrections()[k]?.sent?.requestKey !== c.sent.requestKey) return;
      if (r.found) { setCorrection(k, null); setNotes((n) => ({ ...n, [k]: `It was saved, in correction round ${r.savedRound ?? c.round}.` })); refresh(); }
      else if (r.version !== c.version || r.round !== c.round || !r.lineActive) { setCorrection(k, null); setNotes((n) => ({ ...n, [k]: "It was not saved, and it can no longer be: the shift or the line moved on." })); refresh(); }
      else setNotes((n) => ({ ...n, [k]: "Not known yet: the shift is still at the version it was sent at." }));
    } catch {
      setNotes((n) => ({ ...n, [k]: "The status could not be read. Check again." }));
    }
  };
  return (
    <Card className="space-y-2 p-3" data-correction-recovery="">
      <h2 className="font-medium">Delivery corrections to settle</h2>
      {stuck.map(([k, c]) => <div key={k} className="flex flex-wrap items-center gap-2 text-sm" data-recover={k}>
        <span>{c.label}, round {c.round}: {c.state === "unknown" ? "no answer came" : c.sent ? "sent" : "not sent"}.</span>
        <Button size="sm" variant="outline" onClick={() => void check(k, c)}>{c.sent ? "Check status" : "Discard"}</Button>
        {notes[k] && <span className="text-xs text-muted-foreground">{notes[k]}</span>}</div>)}
      {Object.entries(notes).filter(([k]) => !stuck.some(([x]) => x === k)).map(([k, n]) => <p key={k} className="text-xs text-muted-foreground" data-recovered="">{n}</p>)}
    </Card>
  );
}

function TankerVoucher({ shift, unitId, edit, tab, setTab, focusLine, onClose }: { shift: MpShift; unitId: string; edit: boolean; tab: string; setTab: (t: string) => void; focusLine?: string | null; onClose: () => void }) {
  const q = useMp<Voucher>(`shifts/${shift.id}/units/${unitId}`);
  const { call, read } = useMpCall();
  // MP-19: correcting a posted delivery is an edit of the shift (branch EDIT), as the server asks.
  const { perms } = useCompany();
  const mayCorrect = can(perms, "mpump.shift", "EDIT", shift.branchId);
  const closeHold = useMpClose(shift.id).hold;
  // MP-07, MP-09, MP-10: one guarded cancel per line; an unknown answer keeps holding the close.
  const cancel = useGuardedCancel(shift.id, "Line cancel", "line", (id, reason) => call(`lines/${id}/cancel`, "POST", { reason }),
    (id) => read<Voucher>(`shifts/${shift.id}/units/${unitId}`).then((v) => v.lines.find((l) => l.id === id)?.status));
  return (
    <Card className="space-y-3 p-3" data-tanker-voucher={unitId}>
      <Loaded query={q}>
        {(v) => {
          const t = v.tanker;
          const remaining = t.difference;
          const lines = v.lines.filter((l) => (tab === "variance" ? l.kind === "shortage" || l.kind === "excess" : l.kind === tab));
          const total = lines.filter((l) => l.status === "active").reduce((a, l) => a + Number(l.qty) * (l.kind === "excess" ? -1 : 1), 0);
          return (<>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="font-medium">Transfer: <code>{t.code}</code> {t.vehicle ?? t.name} · {t.item}</h2>
              <Button variant="outline" size="sm" onClick={onClose}>Close</Button>
            </div>
            <div className="grid gap-1 text-sm sm:grid-cols-4">
              <div>EOD {v.shift.eodNo} · {dmy(v.shift.day)}</div><div>Shift {istTime(v.shift.startAt)} to {istTime(v.shift.endAt)}</div>
              <div>Meter {t.opening} to {t.closing ?? "(closing not saved)"}</div><div>Available stock: <b className="tabular-nums">{v.available}</b> L</div>
              <div>Dispensed {t.dispensed} L</div><div>Allocated: test {t.pumpTest}, transfer {t.transfer}, delivered {t.delivered}</div>
              <div>Unreconciled: <b className="tabular-nums">{remaining}</b> L</div>
            </div>
            <div className="flex gap-1" role="tablist">
              {TABS.map(([k, l]) => <Button key={k} role="tab" aria-selected={tab === k} variant={tab === k ? "primary" : "outline"} size="sm" onClick={() => setTab(k)}>{l}</Button>)}
            </div>
            {edit && <LineForm key={tab} tab={tab} shift={shift} tanker={t} voucher={v} />}
            <Table>
              <THead><tr><TH>S.No.</TH>{tab === "delivery" ? <><TH>Particular</TH><TH>Vehicle No.</TH><TH>Product</TH><TH>Rate Type</TH><TH>Rate</TH></> : <><TH>From</TH><TH>{tab === "variance" ? "Status" : "To"}</TH></>}
                {tab !== "variance" && <><TH>Opening Meter</TH><TH>Closing Meter</TH></>}<TH>Qty</TH>{tab === "delivery" && <><TH>Amount</TH><TH>Billed</TH><TH>Difference</TH><TH>Challan No.</TH></>}
                <TH>Remarks</TH><TH>Action</TH></tr></THead>
              <tbody>
                {lines.map((l, i) => (
                  <TR key={l.id} data-line={l.kind} data-line-id={l.id} data-focus={focusLine === l.id ? "" : undefined} ref={focusLine === l.id ? (el: HTMLTableRowElement | null) => el?.scrollIntoView?.({ block: "center" }) : undefined}
                    className={`${l.status === "cancelled" ? "opacity-50 line-through" : ""} ${focusLine === l.id ? "ring-2 ring-amber-400" : ""}`}>
                    <TD>{i + 1}</TD>
                    {tab === "delivery" ? <><TD>{l.particular}</TD><TD>{l.vehicleNo}</TD><TD>{l.item}</TD><TD>{RATE_LABEL[l.rateType ?? ""]}</TD><TD className="tabular-nums">{l.rate}</TD></>
                      : <><TD>{l.unit}</TD><TD>{tab === "variance" ? (l.kind === "shortage" ? "Shortage" : "Excess") : l.to ?? l.unit}</TD></>}
                    {tab !== "variance" && <><TD className="tabular-nums">{l.opening}</TD><TD className="tabular-nums">{l.closing}</TD></>}
                    <TD className="text-right tabular-nums">{l.qty}</TD>
                    {tab === "delivery" && <><TD className="text-right tabular-nums">{l.amount}</TD>
                      <TD className="text-right text-xs tabular-nums">{l.billedQty} L × ₹{l.billedRate} ({RATE_LABEL[l.billedRateType ?? ""]}) = ₹{l.billedAmount}</TD>
                      <TD className="text-right tabular-nums">{l.differenceAmount}</TD><TD>{l.challan}</TD></>}
                    <TD>{l.remarks}{l.qtyReason ? ` (quantity: ${l.qtyReason})` : ""}{l.cancelReason ? ` · Cancelled: ${l.cancelReason}` : ""}</TD>
                    <TD>{mayCorrect && l.status === "active" && l.kind === "delivery" && shift.status === "correction" && shift.correctionSave?.supported && <DeliveryCorrect line={l} shift={shift} unitId={unitId} unitCode={t.code} voucherAt={v.shift} closeHold={closeHold} />}
                      {edit && l.status === "active" && cancel.state(l.id) === null && <Button variant="ghost" size="sm" onClick={() => { const reason = window.prompt("Why is this line cancelled?"); if (reason) cancel.start(l.id, reason); }}>Cancel</Button>}
                      <CancelState state={cancel.state(l.id)} onCheck={() => void cancel.check(l.id)} /></TD>
                  </TR>
                ))}
              </tbody>
            </Table>
            <p className="text-sm">Total: <b className="tabular-nums">{total.toFixed(3)}</b> L</p>
          </>);
        }}
      </Loaded>
    </Card>
  );
}

function LineForm({ tab, shift, tanker, voucher }: { tab: string; shift: MpShift; tanker: Tanker; voucher: Voucher }) {
  const { perms } = useCompany();
  const { call, refresh } = useMpCall();
  // MP-01: the typed line is a draft of the shift, kept by tanker and tab.
  const { f, set: setF, submit, retry, confirm, fail, discard, pending } = useDraft(`${shift.id}|line|${tanker.unitId}|${tab}`, `${tanker.code} ${TABS.find(([k]) => k === tab)?.[1] ?? tab}`, { opening: "", closing: "", qty: "", qtyReason: "",
    toUnitId: "", category: "customer", partyId: "", vehicleNo: "", rateType: "day", rate: "", billedRateType: "day", billedRate: "", billedQty: "", billedAmount: "", challan: "", remarks: "",
    status: "shortage", disposal: "returned" });
  const people = useMp<{ options: { id: string; name: string }[] }>(`people?branch=${shift.branchId}&role=${f.category === "customer" ? "customer" : f.category}`, tab === "delivery");
  const setup = useMp<{ units: { id: string; code: string; name: string; kind: string; itemId: string | null; active: boolean }[] }>(`setup?branch=${shift.branchId}`, tab === "transfer" && can(perms, "mpump.setup", "VIEW"));
  const stock = useMp<{ units: { id: string; code: string; name: string; kind: string; itemId: string | null; active: boolean }[] }>(`stock?branch=${shift.branchId}`, tab === "transfer" && !can(perms, "mpump.setup", "VIEW"));
  // MP-07: one logical Add is one request key; a retry of an unconfirmed Add resends it with the same
  // key, so the server saves it once. The answer works on the shift's store, not on this form.
  const add = useMutation({
    mutationFn: ({ sent: f, at }: { sent: Record<string, string>; at: MpAttempt }) => {
      const kind = tab === "variance" ? f.status : tab;
      const body: Record<string, unknown> = { kind, unitId: tanker.unitId, remarks: f.remarks };
      if (tab !== "variance") Object.assign(body, { opening: f.opening, closing: f.closing });
      if (tab === "test" || tab === "transfer" || tab === "variance") Object.assign(body, { qty: f.qty, qtyReason: f.qtyReason });
      if (tab === "test") Object.assign(body, { disposal: f.disposal, toUnitId: tanker.unitId });
      if (tab === "transfer") body.toUnitId = f.toUnitId;
      if (tab === "delivery") Object.assign(body, { category: f.category, partyId: f.partyId, vehicleNo: f.vehicleNo, itemId: tanker.itemId, rateType: f.rateType, rate: f.rateType === "manual" ? f.rate : "",
        billedRateType: f.billedRateType, billedRate: f.billedRateType === "manual" ? f.billedRate : "", billedQty: f.billedQty, billedAmount: f.billedAmount, challan: f.challan });
      return call("shifts/" + shift.id + "/lines", "POST", body, { "Idempotency-Key": at.key });
    },
    onSuccess: (_r, { sent, at }) => { toast.success("Line added."); refresh(); confirm(at, sent, { opening: sent.closing, closing: "", qty: "", qtyReason: "", vehicleNo: "", billedQty: "", billedAmount: "", challan: "", remarks: "" }); },
    onError: (e, { at }) => fail(at, e),
  });
  const fe = fieldErrors(add.error);
  const set = (p: Record<string, string>) => setF({ ...f, ...p });
  const metered = f.opening !== "" && f.closing !== "" ? (Number(f.closing) - Number(f.opening)).toFixed(3) : "";
  const dayRate = shift.rates.find((r) => r.itemId === tanker.itemId)?.rate ?? "";
  const rate = f.rateType === "manual" ? f.rate : rateFor(f.rateType, dayRate, "");
  const bRate = f.billedRateType === "manual" ? f.billedRate : rateFor(f.billedRateType, dayRate, "");
  const actualAmount = metered && rate ? (Number(metered) * Number(rate)).toFixed(2) : "";
  const billedQty = f.billedQty || (f.billedAmount && bRate ? (Number(f.billedAmount) / Number(bRate)).toFixed(3) : metered);
  const billedAmount = f.billedAmount || (billedQty && bRate ? (Number(billedQty) * Number(bRate)).toFixed(2) : "");
  const diff = actualAmount && billedAmount ? (Number(actualAmount) - Number(billedAmount)).toFixed(2) : "";
  const units = (setup.data ?? stock.data)?.units ?? [];
  const fields = ["opening", "closing", "qty", "qtyReason", "toUnitId", "category", "partyId", "vehicleNo", "rateType", "billedRateType", "billedQty", "remarks", "disposal", "itemId", "challan"];
  return (
    <div className="space-y-2 rounded-md border p-2" data-line-form={tab}>
      {add.error && formError(add.error, fields) && <Alert tone="error" title="Not added">{formError(add.error, fields)}</Alert>}
      <div className="grid gap-2 sm:grid-cols-3 lg:grid-cols-6">
        {tab === "variance" ? (<>
          <Field label="From Tanker" htmlFor="lf-from"><Input id="lf-from" value={tanker.code} readOnly disabled /></Field>
          <Field label="Status" htmlFor="lf-status"><Select id="lf-status" value={f.status} onChange={(e) => set({ status: e.target.value })}><option value="shortage">Shortage</option><option value="excess">Excess</option></Select></Field>
          <Field label="Quantity" htmlFor="lf-qty" error={fe.qty}><Input id="lf-qty" inputMode="decimal" value={f.qty} onChange={(e) => set({ qty: e.target.value })} /></Field>
        </>) : (<>
          <Field label={tab === "transfer" ? "From Tanker" : "From"} htmlFor="lf-from"><Input id="lf-from" value={tanker.code} readOnly disabled /></Field>
          {tab === "test" && <Field label="To" htmlFor="lf-to"><Input id="lf-to" value={tanker.code} readOnly disabled /></Field>}
          {tab === "test" && <Field label="Fuel" htmlFor="lf-disp"><Select id="lf-disp" value={f.disposal} onChange={(e) => set({ disposal: e.target.value })}>
            <option value="returned">Returned to {tanker.code}</option><option value="flush">Used up in a flush</option></Select></Field>}
          {tab === "transfer" && (
            <Field label="To Tanker" htmlFor="lf-to" error={fe.toUnitId}>
              <Select id="lf-to" value={f.toUnitId} onChange={(e) => set({ toUnitId: e.target.value })}>
                <option value="">Choose…</option>
                {units.filter((u) => u.id !== tanker.unitId && u.active && (u.kind === "tanker" || u.kind === "storage") && u.itemId === tanker.itemId).map((u) => <option key={u.id} value={u.id}>{u.code} {u.name}</option>)}
              </Select>
            </Field>
          )}
          <Field label="Opening Meter" htmlFor="lf-open" error={fe.opening}><Input id="lf-open" inputMode="decimal" value={f.opening} onChange={(e) => set({ opening: e.target.value })} /></Field>
          <Field label="Closing Meter" htmlFor="lf-close" error={fe.closing}><Input id="lf-close" inputMode="decimal" value={f.closing} onChange={(e) => set({ closing: e.target.value })} /></Field>
          {tab === "delivery" ? <Field label="Quantity" htmlFor="lf-qty"><Input id="lf-qty" value={metered} readOnly disabled /></Field>
            : <Field label="Quantity" htmlFor="lf-qty" error={fe.qty}><Input id="lf-qty" inputMode="decimal" placeholder={metered} value={f.qty} onChange={(e) => set({ qty: e.target.value })} /></Field>}
          {tab !== "delivery" && f.qty !== "" && metered !== "" && Number(f.qty) !== Number(metered) && (
            <Field label="Reason for the quantity" htmlFor="lf-qr" error={fe.qtyReason}><Input id="lf-qr" maxLength={250} value={f.qtyReason} onChange={(e) => set({ qtyReason: e.target.value })} /></Field>
          )}
        </>)}
        {tab === "delivery" && (<>
          <Field label="Category Type" htmlFor="lf-cat" error={fe.category}>
            <Select id="lf-cat" value={f.category} onChange={(e) => set({ category: e.target.value, partyId: "" })}>
              {Object.entries(voucher.categories).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
            </Select>
          </Field>
          <Field label="Particular" htmlFor="lf-party" error={fe.partyId}>
            <Select id="lf-party" value={f.partyId} onChange={(e) => set({ partyId: e.target.value })}>
              <option value="">Choose…</option>
              {(people.data?.options ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </Select>
          </Field>
          <Field label="Vehicle No." htmlFor="lf-veh" error={fe.vehicleNo}><Input id="lf-veh" maxLength={15} value={f.vehicleNo} onChange={(e) => set({ vehicleNo: e.target.value.toUpperCase() })} /></Field>
          <Field label="Product" htmlFor="lf-item"><Input id="lf-item" value={tanker.item} readOnly disabled /></Field>
          <Field label="Rate Type" htmlFor="lf-rt" error={fe.rateType}><Select id="lf-rt" value={f.rateType} onChange={(e) => set({ rateType: e.target.value })}>{RATE_TYPES.map(([k, l]) => <option key={k} value={k}>{l}</option>)}</Select></Field>
          <Field label="Rate" htmlFor="lf-rate"><Input id="lf-rate" inputMode="decimal" readOnly={f.rateType !== "manual"} value={rate} onChange={(e) => set({ rate: e.target.value })} /></Field>
          <Field label="Amount" htmlFor="lf-amt"><Input id="lf-amt" value={actualAmount} readOnly disabled /></Field>
          <Field label="Billed Rate Type" htmlFor="lf-brt" error={fe.billedRateType}><Select id="lf-brt" value={f.billedRateType} onChange={(e) => set({ billedRateType: e.target.value })}>{RATE_TYPES.map(([k, l]) => <option key={k} value={k}>{l}</option>)}</Select></Field>
          <Field label="Billed Rate" htmlFor="lf-brate"><Input id="lf-brate" inputMode="decimal" readOnly={f.billedRateType !== "manual"} value={bRate} onChange={(e) => set({ billedRate: e.target.value })} /></Field>
          <Field label="Billed Quantity" htmlFor="lf-bq" error={fe.billedQty}><Input id="lf-bq" inputMode="decimal" placeholder={billedQty} value={f.billedQty} onChange={(e) => set({ billedQty: e.target.value, billedAmount: "" })} /></Field>
          <Field label="Billed Amount" htmlFor="lf-ba"><Input id="lf-ba" inputMode="decimal" placeholder={billedAmount} value={f.billedAmount} onChange={(e) => set({ billedAmount: e.target.value, billedQty: "" })} /></Field>
          <Field label="Difference Amount" htmlFor="lf-diff"><Input id="lf-diff" value={diff} readOnly disabled /></Field>
          <Field label="Challan No." htmlFor="lf-ch" error={fe.challan}><Input id="lf-ch" maxLength={50} value={f.challan} onChange={(e) => set({ challan: e.target.value })} /></Field>
        </>)}
        <Field label="Remarks" htmlFor="lf-rem" error={fe.remarks}><Input id="lf-rem" maxLength={250} value={f.remarks} onChange={(e) => set({ remarks: e.target.value })} /></Field>
      </div>
      <SubmitBar pending={pending} what="line" onAdd={() => { const at = submit(f); if (at) add.mutate({ sent: f, at }); }} onRetry={() => { const p = pending; const at = retry(); if (p && at) add.mutate({ sent: p.sent, at }); }} onDiscard={discard} />
    </div>
  );
}

type Breakdown = { units: { tanker: Tanker; groups: Record<string, { lines: Line[]; total: string }> }[]; products: Record<string, Record<string, string>> };
const GROUPS: [string, string][] = [["test", "Total Pump Test"], ["transfer", "Total Transfer Qty"], ["delivery", "Total Net Sale Transfer"], ["shortage", "Total Shortage"], ["excess", "Total Excess"]];

/** Total Transfer Breakdown: every unit's four groups, read only. */
function Breakdown({ shiftId }: { shiftId: string }) {
  const q = useMp<Breakdown>(`shifts/${shiftId}/breakdown`);
  return (
    <Card className="space-y-3 p-3" data-breakdown>
      <h2 className="font-medium">Total Transfer Breakdown</h2>
      <Loaded query={q}>
        {(b) => (<>
          {b.units.map((u) => (
            <details key={u.tanker.unitId} className="rounded-md border p-2" data-breakdown-unit={u.tanker.code}>
              <summary className="cursor-pointer text-sm"><code>{u.tanker.code}</code> {u.tanker.vehicle ?? u.tanker.name}: dispensed {u.tanker.dispensed} L, test {u.groups.test.total}, transfer {u.groups.transfer.total},
                sale {u.groups.delivery.total}, shortage {u.groups.shortage.total}, excess {u.groups.excess.total}; actual ₹{u.tanker.amount}, billed ₹{u.tanker.billedAmount}</summary>
              {GROUPS.map(([k, l]) => u.groups[k].lines.length > 0 && (
                <div key={k} className="mt-2">
                  <p className="text-sm font-medium">{l}: {u.groups[k].total} L</p>
                  <ul className="text-sm text-muted-foreground">{u.groups[k].lines.map((x) => <li key={x.id}>{x.opening ? `${x.opening} to ${x.closing}: ` : ""}{x.qty} L{x.to ? ` to ${x.to}` : ""}{x.particular ? ` · ${x.particular}` : ""}{x.amount ? ` · ₹${x.amount} (billed ₹${x.billedAmount})` : ""}{x.remarks ? ` · ${x.remarks}` : ""}</li>)}</ul>
                </div>
              ))}
            </details>
          ))}
          <div className="text-sm">{Object.entries(b.products).map(([p, m]) => <div key={p}><b>{p}</b>: test {m.test ?? "0.000"}, transfer {m.transfer ?? "0.000"}, sale {m.delivery ?? "0.000"} L</div>)}</div>
        </>)}
      </Loaded>
    </Card>
  );
}

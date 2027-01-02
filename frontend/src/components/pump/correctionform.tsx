"use client";

import { useEffect, useMemo, useState } from "react";
import { ApiError, errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { usePumpCall } from "./shared";
import { amountOf } from "./correction";

/*
 * FP-28: correcting a closed shift's posted sale, money and meters in place (Rajan's rule C-AMEND-1:
 * the same posted vouchers are amended, not cancelled and issued again). The form names each posted
 * row by its id (a summary sale's invoice, a tender's receipt, a cash line, a nozzle, a tank), shows
 * what was posted next to what it becomes and the totals worked out again, and sends only the rows
 * that change. The server checks and amends; this form never predicts a version or a posting.
 *
 * The save is offered only where the server says it is supported (correctionSave). On a build without
 * Common's amendment it is not: the form stays read only with the server's reason, and nothing is sent.
 *
 * A save whose answer never arrived is kept, with its key, version and body, until it is sent again
 * exactly as it was: the server recognises it as the correction it already saved and answers that,
 * before it checks the version (FP-29). Nothing in the form can change while that answer is unknown.
 */

export type CorrectionShift = {
  id: string; version: number; status: string; metersLocked?: boolean;
  correctionSave?: { supported: boolean; reason?: string };
  amended?: { replay: boolean; result: unknown } | null;
  readings: { nozzleId: string; nozzle: string; tankId: string; itemId: string; item: string; opening: string; closing: string | null; testing: string }[];
  bills: { itemId: string; litres: string }[];
  resolutions: { itemId: string; kind: string; litres: string; rate: string | null; invoiceId?: string | null; invoiceNo?: string | null }[];
  allocations: { tankId: string; litres: string }[];
  tenders: { receiptId?: string | null; mode: string; mop?: string | null; amount: string; receiptNo?: string | null }[];
  cashLines: { id?: string; kind: string; amount: string; note: string; expense?: string | null; receiptNo?: string | null }[];
  countedCash: string | null;
};

type Values = { ss: Record<string, { litres: string; rate: string }>; rc: Record<string, string>; ex: Record<string, string>; rd: Record<string, string>; al: Record<string, string>; cash: string };
type Sent = { version: number; body: Record<string, unknown>; rows: Record<string, string[]>; values: Values; reason: string };
type Outcome = { kind: "saved" | "replay"; count: number };
type Attempt = Sent & { state: "sending" | "unknown" };

// Kept outside the form, by shift, so that an answer lost before a remount is still sent again as it
// was, and the outcome of a save survives the form starting again from the saved shift.
const attempts = new Map<string, Attempt>();
const outcomes = new Map<string, Outcome>();
const newKey = () => (globalThis.crypto?.randomUUID ? globalThis.crypto.randomUUID() : `${Date.now()}-${Math.random().toString(16).slice(2)}`);

const milli = (s: string) => (/^-?\d+(\.\d{1,3})?$/.test(s.trim()) ? Math.round(Number(s.trim()) * 1000) : NaN);
const paiseOf = (s: string) => (/^-?\d+(\.\d{1,2})?$/.test(s.trim()) ? Math.round(Number(s.trim()) * 100) : NaN);
const litres = (m: number) => (Number.isNaN(m) ? "—" : (m / 1000).toFixed(3));
const rupees = (p: number) => (Number.isNaN(p) ? "—" : (p / 100).toFixed(2));
const sum = (xs: number[]) => xs.reduce((a, b) => a + b, 0);
const same = (a: string, b: string, scale: (s: string) => number) => { const x = scale(a), y = scale(b); return Number.isNaN(x) || Number.isNaN(y) ? a.trim() === b.trim() : x === y; };

function posted(shift: CorrectionShift): Values {
  const ss: Values["ss"] = {}, rc: Values["rc"] = {}, ex: Values["ex"] = {}, rd: Values["rd"] = {}, al: Values["al"] = {};
  for (const r of shift.resolutions) if (r.kind === "summary_sale" && r.invoiceId) ss[r.invoiceId] = { litres: r.litres, rate: r.rate ?? "" };
  for (const t of shift.tenders) if (t.receiptId) rc[t.receiptId] = t.amount;
  for (const l of shift.cashLines) if (l.kind === "expense" && l.id) ex[l.id] = l.amount;
  for (const r of shift.readings) rd[r.nozzleId] = r.closing ?? "";
  for (const a of shift.allocations) al[a.tankId] = a.litres;
  return { ss, rc, ex, rd, al, cash: shift.countedCash ?? "" };
}

/** The correction to send: only the rows that change, and the ids each list names in the order sent. */
export function correctionBody(shift: CorrectionShift, v: Values, reason: string, key: string) {
  const was = posted(shift);
  const rows: Record<string, string[]> = { summarySales: [], receipts: [], expenses: [], readings: [], allocations: [] };
  const summarySales = Object.entries(v.ss).filter(([id, x]) => !same(x.litres, was.ss[id].litres, milli) || !same(x.rate, was.ss[id].rate, paiseOf))
    .map(([id, x]) => { rows.summarySales.push(id); return { invoiceId: id, litres: x.litres.trim(), rate: x.rate.trim() }; });
  const receipts = Object.entries(v.rc).filter(([id, a]) => !same(a, was.rc[id], paiseOf)).map(([id, a]) => { rows.receipts.push(id); return { receiptId: id, amount: a.trim() }; });
  const expenses = Object.entries(v.ex).filter(([id, a]) => !same(a, was.ex[id], paiseOf)).map(([id, a]) => { rows.expenses.push(id); return { id, amount: a.trim() }; });
  const readings = Object.entries(v.rd).filter(([id, c]) => !same(c, was.rd[id], milli)).map(([id, c]) => { rows.readings.push(id); return { nozzleId: id, closing: c.trim() }; });
  const allocations = Object.entries(v.al).filter(([id, l]) => !same(l, was.al[id], milli)).map(([id, l]) => { rows.allocations.push(id); return { tankId: id, litres: l.trim() }; });
  const body: Record<string, unknown> = { requestKey: key, reason: reason.trim() };
  if (summarySales.length) body.summarySales = summarySales;
  if (receipts.length) body.receipts = receipts;
  if (expenses.length) body.expenses = expenses;
  if (readings.length) body.readings = readings;
  if (allocations.length) body.allocations = allocations;
  if (!same(v.cash, was.cash, paiseOf)) body.countedCash = v.cash.trim();
  const changes = summarySales.length + receipts.length + expenses.length + readings.length + allocations.length + ("countedCash" in body ? 1 : 0);
  return { body, rows, changes };
}

/** The totals a correction gives, worked out here only to show them; the server works them out again. */
export function correctionTotals(shift: CorrectionShift, v: Values) {
  const amount = (x: { litres: string; rate: string }) => paiseOf(amountOf(x.litres, x.rate) || "x");
  const tankItem = new Map(shift.readings.map((r) => [r.tankId, r.itemId]));
  const products = [...new Map(shift.readings.map((r) => [r.itemId, r.item])).entries()].map(([itemId, item]) => {
    const meter = sum(shift.readings.filter((r) => r.itemId === itemId).map((r) => milli(v.rd[r.nozzleId] ?? "") - milli(r.opening) - (milli(r.testing) || 0)));
    const other = sum(shift.resolutions.filter((r) => r.itemId === itemId && !(r.kind === "summary_sale" && r.invoiceId)).map((r) => milli(r.litres)))
      + sum(shift.bills.filter((b) => b.itemId === itemId).map((b) => milli(b.litres)));
    const summary = sum(shift.resolutions.filter((r) => r.itemId === itemId && r.kind === "summary_sale" && r.invoiceId).map((r) => milli(v.ss[r.invoiceId!]?.litres ?? "")));
    const tanks = sum(Object.entries(v.al).filter(([t]) => tankItem.get(t) === itemId).map(([, l]) => milli(l)));
    return { itemId, item, meter, accounted: other + summary, tanks, agrees: meter === other + summary && meter === tanks };
  });
  return {
    summarySales: sum(Object.values(v.ss).map(amount)),
    receipts: sum(Object.values(v.rc).map(paiseOf)),
    expenses: sum(Object.values(v.ex).map(paiseOf)),
    products,
  };
}

export function CorrectionForm({ shift, onSaved, onDirty, onSaving }: {
  shift: CorrectionShift; onSaved: (saved: CorrectionShift) => void; onDirty?: (dirty: boolean) => void; onSaving?: (saving: boolean) => void;
}) {
  const { call, refresh } = usePumpCall();
  const was = useMemo(() => posted(shift), [shift]);
  const kept = attempts.get(shift.id);
  const [values, setValues] = useState<Values>(kept?.values ?? was);
  const [reason, setReason] = useState(kept?.reason ?? "");
  const [attempt, setAttempt] = useState<Attempt | null>(kept ?? null);
  const [failure, setFailure] = useState<{ message: string; fields: Record<string, string> } | null>(null);
  const [outcome] = useState<Outcome | null>(() => { const o = outcomes.get(shift.id) ?? null; outcomes.delete(shift.id); return o; });
  const supported = !!shift.correctionSave?.supported;
  const locked = !!shift.metersLocked;
  const { changes } = correctionBody(shift, values, reason, "");
  const dirty = changes > 0 || attempt !== null;
  useEffect(() => { onDirty?.(dirty); }, [dirty, onDirty]);
  useEffect(() => { onSaving?.(attempt?.state === "sending"); }, [attempt, onSaving]);
  const totalsWas = correctionTotals(shift, was), totalsNow = correctionTotals(shift, values);

  const send = async (a: Sent) => {
    const going: Attempt = { ...a, state: "sending" };
    attempts.set(shift.id, going);
    setAttempt(going);
    setFailure(null);
    try {
      const saved = await call<CorrectionShift>(`shifts/${shift.id}`, "PUT", { version: a.version, corrections: a.body });
      attempts.delete(shift.id);
      const result = saved.amended?.result as { amendments?: unknown[] } | undefined;
      outcomes.set(shift.id, { kind: saved.amended?.replay ? "replay" : "saved", count: Array.isArray(result?.amendments) ? result.amendments.length : 0 });
      setAttempt(null);
      onSaved(saved);
      refresh();
    } catch (e) {
      // No answer, or the server failed: the save may have committed. Keep it to send again as it was.
      if (!(e instanceof ApiError) || e.status >= 500) {
        const unknown: Attempt = { ...a, state: "unknown" };
        attempts.set(shift.id, unknown);
        setAttempt(unknown);
        return;
      }
      // Refused: nothing was saved. Show why, next to the row it names, and keep what was typed.
      attempts.delete(shift.id);
      setAttempt(null);
      const fields: Record<string, string> = {};
      for (const [k, m] of Object.entries(e.fields ?? {})) {
        const [list, i, attr] = k.split(".");
        const id = a.rows[list]?.[Number(i)];
        fields[id ? `${list}:${id}${attr ? `:${attr}` : ""}` : k] = m;
      }
      setFailure({ message: e.code === "changed_meanwhile" ? "Someone saved this shift after you opened it. Nothing of this correction was saved. Open the shift again and repeat it." : errorMessage(e), fields });
    }
  };
  const save = () => {
    // A second press before the first is answered sends nothing: the kept attempt is the guard.
    if (!supported || attempt || attempts.has(shift.id) || changes === 0 || !reason.trim()) return;
    const key = newKey();
    const sent = correctionBody(shift, values, reason, key);
    void send({ version: shift.version, body: sent.body, rows: sent.rows, values, reason });
  };
  const err = (k: string) => failure?.fields[k];
  const frozen = !supported || attempt !== null;
  const row = (changed: boolean) => (changed ? "bg-amber-50 dark:bg-amber-950/30" : "");

  const summary = shift.resolutions.filter((r) => r.kind === "summary_sale" && r.invoiceId);
  const receipts = shift.tenders.filter((t) => t.receiptId);
  const expenses = shift.cashLines.filter((l) => l.kind === "expense" && l.id);
  return (
    <Card className="space-y-3 p-3" data-correction-form="">
      <h2 className="font-medium">Correct the posted entries</h2>
      {!supported && <div data-amend-pending="" data-correction-guard=""><Alert tone="info" title="Posted entries stay as posted">
        {shift.correctionSave?.reason ?? "The sale, money and meters of this shift are posted. They are corrected on the same vouchers once Common can amend a posted voucher (C-AMEND-1)."}
        {" "}Shift Details, declared reasons and handovers can still be corrected here, and the shift recloses.</Alert></div>}
      {supported && locked && <p className="text-xs text-muted-foreground" data-meters-locked="">Later shifts follow this one, so only its money is corrected: its meter readings, tank litres and sold litres stay.</p>}
      {outcome && <div data-correction-outcome={outcome.kind}><Alert tone="success" title={outcome.kind === "replay" ? "Already saved" : "Correction saved"}>
        {outcome.kind === "replay" ? "This correction had already been saved. The server answered the saved result and saved nothing twice." : `The posted vouchers were amended in place${outcome.count ? ` (${outcome.count})` : ""}. The shift shows the saved figures.`}</Alert></div>}
      {attempt?.state === "unknown" && <div data-correction-unknown=""><Alert tone="error" title="Answer not received">
        The server did not answer this save, so it may or may not have been saved. Send it again: it goes exactly as it was, and the server answers what it already saved instead of saving it twice.
        <div className="mt-2"><Button size="sm" data-correction-resend="" onClick={() => void send(attempt)}>Send again</Button></div></Alert></div>}
      {failure && <div data-correction-refused=""><Alert tone="error" title="Not saved">{failure.message}</Alert></div>}
      <fieldset disabled={frozen} aria-busy={attempt?.state === "sending"} className="m-0 min-w-0 space-y-3 border-0 p-0">
        {summary.length > 0 && <Table>
          <THead><tr><TH>Summary sale</TH><TH>Litres posted</TH><TH>Litres</TH><TH>Rate posted</TH><TH>Rate</TH><TH>Amount posted</TH><TH>Amount</TH></tr></THead>
          <tbody>{summary.map((r) => {
            const id = r.invoiceId!, v = values.ss[id], w = was.ss[id];
            const changed = !same(v.litres, w.litres, milli) || !same(v.rate, w.rate, paiseOf);
            return <TR key={id} className={row(changed)} data-correction-row={`summarySales:${id}`}>
              <TD>{r.invoiceNo ?? "Invoice"}</TD><TD className="tabular-nums">{w.litres}</TD>
              <TD><Input aria-label={`Litres ${r.invoiceNo ?? id}`} inputMode="decimal" disabled={locked} value={v.litres} onChange={(e) => setValues({ ...values, ss: { ...values.ss, [id]: { ...v, litres: e.target.value } } })} />
                {err(`summarySales:${id}:litres`) && <p className="text-xs text-red-600">{err(`summarySales:${id}:litres`)}</p>}</TD>
              <TD className="tabular-nums">{w.rate}</TD>
              <TD><Input aria-label={`Rate ${r.invoiceNo ?? id}`} inputMode="decimal" value={v.rate} onChange={(e) => setValues({ ...values, ss: { ...values.ss, [id]: { ...v, rate: e.target.value } } })} />
                {(err(`summarySales:${id}:rate`) || err(`summarySales:${id}:invoiceId`) || err(`summarySales:${id}`)) && <p className="text-xs text-red-600">{err(`summarySales:${id}:rate`) ?? err(`summarySales:${id}:invoiceId`) ?? err(`summarySales:${id}`)}</p>}</TD>
              <TD className="tabular-nums">{amountOf(w.litres, w.rate)}</TD><TD className="tabular-nums" data-amount-after="">{amountOf(v.litres, v.rate) || "—"}</TD>
            </TR>;
          })}</tbody>
        </Table>}
        {(receipts.length > 0 || expenses.length > 0) && <Table>
          <THead><tr><TH>Money</TH><TH>Posted ₹</TH><TH>Corrected ₹</TH></tr></THead>
          <tbody>
            {receipts.map((t) => { const id = t.receiptId!; const changed = !same(values.rc[id], was.rc[id], paiseOf); return <TR key={id} className={row(changed)} data-correction-row={`receipts:${id}`}>
              <TD>{t.receiptNo ?? "Receipt"} ({t.mop ?? t.mode})</TD><TD className="tabular-nums">{was.rc[id]}</TD>
              <TD><Input aria-label={`Receipt ${t.receiptNo ?? id}`} inputMode="decimal" value={values.rc[id]} onChange={(e) => setValues({ ...values, rc: { ...values.rc, [id]: e.target.value } })} />
                {(err(`receipts:${id}:amount`) || err(`receipts:${id}:receiptId`)) && <p className="text-xs text-red-600">{err(`receipts:${id}:amount`) ?? err(`receipts:${id}:receiptId`)}</p>}</TD></TR>; })}
            {expenses.map((l) => { const id = l.id!; const changed = !same(values.ex[id], was.ex[id], paiseOf); return <TR key={id} className={row(changed)} data-correction-row={`expenses:${id}`}>
              <TD>Expense: {l.expense ?? l.note}</TD><TD className="tabular-nums">{was.ex[id]}</TD>
              <TD><Input aria-label={`Expense ${l.expense ?? l.note}`} inputMode="decimal" value={values.ex[id]} onChange={(e) => setValues({ ...values, ex: { ...values.ex, [id]: e.target.value } })} />
                {(err(`expenses:${id}:amount`) || err(`expenses:${id}:id`)) && <p className="text-xs text-red-600">{err(`expenses:${id}:amount`) ?? err(`expenses:${id}:id`)}</p>}</TD></TR>; })}
          </tbody>
        </Table>}
        <Table>
          <THead><tr><TH>Meter or tank</TH><TH>Posted</TH><TH>Corrected</TH></tr></THead>
          <tbody>
            {shift.readings.map((r) => { const id = r.nozzleId; const changed = !same(values.rd[id], was.rd[id], milli); return <TR key={id} className={row(changed)} data-correction-row={`readings:${id}`}>
              <TD>Closing {r.nozzle} ({r.item})</TD><TD className="tabular-nums">{was.rd[id]}</TD>
              <TD><Input aria-label={`Corrected closing ${r.nozzle}`} inputMode="decimal" disabled={locked} value={values.rd[id]} onChange={(e) => setValues({ ...values, rd: { ...values.rd, [id]: e.target.value } })} />
                {(err(`readings:${id}:closing`) || err(`readings:${id}:nozzleId`)) && <p className="text-xs text-red-600">{err(`readings:${id}:closing`) ?? err(`readings:${id}:nozzleId`)}</p>}</TD></TR>; })}
            {shift.allocations.map((a) => { const id = a.tankId; const changed = !same(values.al[id], was.al[id], milli); return <TR key={id} className={row(changed)} data-correction-row={`allocations:${id}`}>
              <TD>Tank {shift.readings.find((r) => r.tankId === id)?.item ?? ""} litres</TD><TD className="tabular-nums">{was.al[id]}</TD>
              <TD><Input aria-label={`Corrected tank litres ${id}`} inputMode="decimal" disabled={locked} value={values.al[id]} onChange={(e) => setValues({ ...values, al: { ...values.al, [id]: e.target.value } })} />
                {(err(`allocations:${id}:litres`) || err(`allocations:${id}:tankId`)) && <p className="text-xs text-red-600">{err(`allocations:${id}:litres`) ?? err(`allocations:${id}:tankId`)}</p>}</TD></TR>; })}
            <TR className={row(!same(values.cash, was.cash, paiseOf))} data-correction-row="countedCash"><TD>Counted cash</TD><TD className="tabular-nums">{was.cash}</TD>
              <TD><Input aria-label="Corrected counted cash" inputMode="decimal" value={values.cash} onChange={(e) => setValues({ ...values, cash: e.target.value })} />
                {err("countedCash") && <p className="text-xs text-red-600">{err("countedCash")}</p>}</TD></TR>
          </tbody>
        </Table>
        <div className="grid gap-1 text-sm sm:grid-cols-3" data-correction-totals="">
          <div data-total="summarySales">Summary sales ₹{rupees(totalsWas.summarySales)} → ₹{rupees(totalsNow.summarySales)}</div>
          <div data-total="receipts">Receipts ₹{rupees(totalsWas.receipts)} → ₹{rupees(totalsNow.receipts)}</div>
          <div data-total="expenses">Expenses ₹{rupees(totalsWas.expenses)} → ₹{rupees(totalsNow.expenses)}</div>
          {totalsNow.products.map((p) => <div key={p.itemId} className={p.agrees ? "" : "text-amber-600"} data-product={p.item} data-agrees={p.agrees ? "yes" : "no"}>
            {p.item}: meters {litres(p.meter)} L, billed and summary {litres(p.accounted)} L, tanks {litres(p.tanks)} L{p.agrees ? "" : " (these must agree before it can save)"}</div>)}
        </div>
        <Field label="Why the posted entries are corrected" htmlFor={`correction-reason-${shift.id}`} error={err("reason")}>
          <Input id={`correction-reason-${shift.id}`} aria-label="Correction reason" value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      </fieldset>
      {supported && <div className="flex items-center gap-2">
        <Button data-correction-save="" loading={attempt?.state === "sending"} disabled={attempt !== null || changes === 0 || !reason.trim()} onClick={save}
          title={changes === 0 ? "Change a posted figure first" : !reason.trim() ? "Say why it is corrected" : undefined}>Save correction</Button>
        {attempt === null && changes > 0 && <Button variant="ghost" onClick={() => { setValues(was); setFailure(null); }}>Discard</Button>}
        <span className="text-xs text-muted-foreground">{changes} {changes === 1 ? "change" : "changes"}</span>
      </div>}
    </Card>
  );
}

/** For tests: forget kept attempts and outcomes. */
export function resetCorrectionAttempts() { attempts.clear(); outcomes.clear(); }

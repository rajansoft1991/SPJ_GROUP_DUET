"use client";

import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { ApiError, errorMessage } from "@/lib/api";
import { useCompany } from "@/components/shell/context";
import { can } from "@/lib/permissions";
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
 *
 * FP-31: the form keeps the figures it was opened at (ids, values, version and correction round) as
 * its baseline and sends only what differs from that baseline. A newer version read while the form
 * holds changes is never adopted silently: saving is blocked, the changes stay on screen, and the
 * operator either discards them or reviews them on the newer figures (rows they did not change take
 * the newer figure; rows both changed are named). The server refuses a version or round that moved.
 *
 * FP-32: an attempt belongs to one company, branch, operator, shift and correction round, and only
 * that attempt's answer settles it; a late answer for an attempt that was replaced changes nothing.
 * Every send checks the operator's EDIT right and the server's support again. Attempts live in this
 * page's memory only; after a hard reload a marker (key, version and round, never the figures) says
 * that an earlier answer was not received.
 *
 * FP-33: an attempt keeps the baseline it was made from (version, round, rows and figures) with its
 * draft, in memory only. A form opened again, even on a newer version, shows that baseline's rows and
 * compares the draft with them, so a refusal for a stale version keeps exactly the operator's edit for
 * review on the newer figures. Attempts of another operator are dropped from memory when this one opens
 * the form, so figures are never carried across operators or rounds.
 *
 * FP-34: what became of a save whose answer was lost is read from the server by its exact request key
 * (correction-status): the record with that key proves it saved; a newer version without it proves it
 * was not (a save carries its version); at the same version the outcome is not known yet, and the
 * operator checks again or sets it aside (a later save at that version is then refused by the
 * version check if the old one commits first). Only the marker of the same key is cleared. The form
 * takes no press while the shift closes, its close status is unknown, or another part of it saves; the
 * EDIT right is checked for the shift's own branch.
 *
 * FP-35: an unanswered save is a hold on the whole shift, not only on this form: while an attempt is
 * on its way or unknown, or a marker of this operator's lost save is in the tab, the shift neither
 * closes, recloses nor approves, its other parts take no input, and no second save starts
 * (correctionHold, read by the shift's screen from the first render). Dismissing a note never erases
 * that evidence: only the server settles it, by the status read (found, or a newer version without
 * it) or by Release, which under the shift's lock either finds the save committed or moves the version
 * on so the lost save can never commit. The lookup starts again by itself once the shift is no longer
 * held and the operator has the EDIT right at its branch; a newer marker that arrives meanwhile is
 * checked in its turn. A confirmed save holds the shift until the saved version is on screen.
 *
 * FP-36: a save confirmed by Check status finishes like an answered one, once: the attempt of that
 * exact key is dropped at once (a late answer to Send again settles nothing), the current shift is
 * read and handed to the screen, and the form starts from it with the confirmed edit acknowledged, so
 * it never shows as a competing edit. If the read fails the hold stays and the read can be repeated.
 * A refusal because the shift moved asks for the newer figures and offers no save until they are in.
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
type Base = { version: number; round: number; values: Values; shift: CorrectionShift };
type Sent = { version: number; round: number; body: Record<string, unknown>; rows: Record<string, string[]>; values: Values; reason: string; base: Base };
type Outcome = { kind: "saved" | "replay"; count: number };
type Attempt = Sent & { state: "sending" | "unknown" };
type Status = { state: "checking" | "saved" | "not_saved" | "unknown"; key: string; version: number; now?: number; reread?: boolean };
type Confirmed = { version: number; baseVersion: number; values: Values };

// Kept outside the form, by scope (company, branch, operator, shift, round), so that an answer lost
// before a remount is still sent again as it was, and the outcome of a save survives the form starting
// again from the saved shift. Memory only: the figures are never written to browser storage.
const attempts = new Map<string, Attempt>();
const outcomes = new Map<string, Outcome>();
// FP-36: a save confirmed by its status whose saved shift is not on screen yet, by scope.
const confirmed = new Map<string, Confirmed>();
// FP-35: what the server said of a lost save, kept while the screen starts again from the newer shift.
const notes = new Map<string, Status>();
const listeners = new Set<() => void>();
let tick = 0;
const changed = () => { tick += 1; for (const l of listeners) l(); };
const onStorage = () => changed();
const subscribe = (l: () => void) => {
  listeners.add(l);
  // A marker written or cleared by another tab of this page is read again at once (FP-35).
  if (listeners.size === 1 && typeof window !== "undefined") window.addEventListener("storage", onStorage);
  return () => { listeners.delete(l); if (listeners.size === 0 && typeof window !== "undefined") window.removeEventListener("storage", onStorage); };
};
const MARK = "pump.correction-pending.";
const mark = {
  set(scope: string, a: Sent) { try { sessionStorage.setItem(MARK + scope, JSON.stringify({ key: a.body.requestKey, version: a.version, round: a.round })); } catch { /* storage unavailable: memory still holds it */ } },
  get(scope: string): { key: string; version: number; round: number } | null { try { const v = sessionStorage.getItem(MARK + scope); return v ? JSON.parse(v) : null; } catch { return null; } },
  /** Clears the marker only while it is still this save's (FP-34): a newer save's marker stays. */
  clear(scope: string, key: unknown) { try { const v = sessionStorage.getItem(MARK + scope); if (v && JSON.parse(v).key === key) sessionStorage.removeItem(MARK + scope); } catch { /* nothing */ } },
};
// FP-33: an operator's kept attempts leave memory when another operator opens a correction form here.
const keepOnly = (actor: string) => { if (!actor) return; for (const k of [...attempts.keys()]) if (k.split(":")[2] !== actor) attempts.delete(k); };
const scopeOf = (companyId: string, branchId: string | undefined, actor: string, shiftId: string, round: number) => `${companyId}:${branchId ?? ""}:${actor}:${shiftId}:${round}`;

/**
 * FP-35: why the shift may not close, reclose, approve or take another save because of a correction
 * save whose outcome is not settled, or null. It reads the same memory and marker as the form, at
 * once, so the shift's screen holds from its first render, whether or not the form is showing.
 */
export function correctionHold(x: { companyId: string; branchId?: string; actor: string; shiftId: string; round: number; version: number }): string | null {
  if (!x.actor) return null;
  const scope = scopeOf(x.companyId, x.branchId, x.actor, x.shiftId, x.round);
  const a = attempts.get(scope);
  if (a) return a.state === "sending" ? "Wait until the correction save is answered." : "A correction save got no answer: send it again or check its status first.";
  if (mark.get(scope)) return "An earlier correction save was not answered: its outcome is settled first.";
  const c = confirmed.get(scope);
  if (c && x.version < c.version) return "Loading the saved correction…";
  return null;
}
/** The same hold, kept current as attempts, markers (this tab or another) and confirmations change. */
export function useCorrectionHold(x: Parameters<typeof correctionHold>[0]) {
  useSyncExternalStore(subscribe, () => tick, () => tick);
  return correctionHold(x);
}
const newKey = () => (globalThis.crypto?.randomUUID ? globalThis.crypto.randomUUID() : `${Date.now()}-${Math.random().toString(16).slice(2)}`);

const milli = (s: string) => (/^-?\d+(\.\d{1,3})?$/.test(s.trim()) ? Math.round(Number(s.trim()) * 1000) : NaN);
const paiseOf = (s: string) => (/^-?\d+(\.\d{1,2})?$/.test(s.trim()) ? Math.round(Number(s.trim()) * 100) : NaN);
const litres = (m: number) => (Number.isNaN(m) ? "—" : (m / 1000).toFixed(3));
const rupees = (p: number) => (Number.isNaN(p) ? "—" : (p / 100).toFixed(2));
const sum = (xs: number[]) => xs.reduce((a, b) => a + b, 0);
const same = (a: string | undefined, b: string | undefined, scale: (s: string) => number) => {
  if (a === undefined || b === undefined) return a === b;
  const x = scale(a), y = scale(b); return Number.isNaN(x) || Number.isNaN(y) ? a.trim() === b.trim() : x === y;
};

/** The posted figures of a shift, by row id: what a correction is compared with. */
export function postedValues(shift: CorrectionShift): Values {
  const ss: Values["ss"] = {}, rc: Values["rc"] = {}, ex: Values["ex"] = {}, rd: Values["rd"] = {}, al: Values["al"] = {};
  for (const r of shift.resolutions) if (r.kind === "summary_sale" && r.invoiceId) ss[r.invoiceId] = { litres: r.litres, rate: r.rate ?? "" };
  for (const t of shift.tenders) if (t.receiptId) rc[t.receiptId] = t.amount;
  for (const l of shift.cashLines) if (l.kind === "expense" && l.id) ex[l.id] = l.amount;
  for (const r of shift.readings) rd[r.nozzleId] = r.closing ?? "";
  for (const a of shift.allocations) al[a.tankId] = a.litres;
  return { ss, rc, ex, rd, al, cash: shift.countedCash ?? "" };
}

/**
 * The correction to send: only the rows that differ from the baseline the form was opened at, and the
 * ids each list names in the order sent. A row the baseline does not have is not sent.
 */
export function correctionBody(was: Values, v: Values, reason: string, key: string) {
  const rows: Record<string, string[]> = { summarySales: [], receipts: [], expenses: [], readings: [], allocations: [] };
  const summarySales = Object.entries(v.ss).filter(([id, x]) => was.ss[id] && (!same(x.litres, was.ss[id].litres, milli) || !same(x.rate, was.ss[id].rate, paiseOf)))
    .map(([id, x]) => { rows.summarySales.push(id); return { invoiceId: id, litres: x.litres.trim(), rate: x.rate.trim() }; });
  const pick = <T,>(list: string, cur: Record<string, string>, base: Record<string, string>, scale: (s: string) => number, make: (id: string, x: string) => T) =>
    Object.entries(cur).filter(([id, x]) => id in base && !same(x, base[id], scale)).map(([id, x]) => { rows[list].push(id); return make(id, x.trim()); });
  const receipts = pick("receipts", v.rc, was.rc, paiseOf, (id, a) => ({ receiptId: id, amount: a }));
  const expenses = pick("expenses", v.ex, was.ex, paiseOf, (id, a) => ({ id, amount: a }));
  const readings = pick("readings", v.rd, was.rd, milli, (id, c) => ({ nozzleId: id, closing: c }));
  const allocations = pick("allocations", v.al, was.al, milli, (id, l) => ({ tankId: id, litres: l }));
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

/**
 * FP-31: the operator's changes (mine against base) put on newer posted figures (next). A row the
 * operator did not change takes the newer figure; a row they changed keeps theirs, and is named as a
 * conflict when the newer save changed it too; a row the newer figures no longer have is dropped and
 * named; a row only the newer figures have takes its figure.
 */
export function reconcile(base: Values, mine: Values, next: Values) {
  const conflicts: string[] = [], dropped: string[] = [];
  const one = (list: string, b: Record<string, string>, m: Record<string, string>, n: Record<string, string>, scale: (s: string) => number) => {
    const out: Record<string, string> = {};
    for (const [id, nv] of Object.entries(n)) {
      const edited = id in b && !same(m[id], b[id], scale);
      out[id] = edited ? m[id] : nv;
      if (edited && !same(nv, b[id], scale)) conflicts.push(`${list}:${id}`);
    }
    for (const id of Object.keys(b)) if (!(id in n) && !same(m[id], b[id], scale)) dropped.push(`${list}:${id}`);
    return out;
  };
  const ss: Values["ss"] = {};
  for (const [id, nv] of Object.entries(next.ss)) {
    const b = base.ss[id], m = mine.ss[id];
    const el = !!b && !!m && !same(m.litres, b.litres, milli), er = !!b && !!m && !same(m.rate, b.rate, paiseOf);
    ss[id] = { litres: el ? m!.litres : nv.litres, rate: er ? m!.rate : nv.rate };
    if ((el && !same(nv.litres, b!.litres, milli)) || (er && !same(nv.rate, b!.rate, paiseOf))) conflicts.push(`summarySales:${id}`);
  }
  for (const id of Object.keys(base.ss)) if (!(id in next.ss) && mine.ss[id] && (!same(mine.ss[id].litres, base.ss[id].litres, milli) || !same(mine.ss[id].rate, base.ss[id].rate, paiseOf))) dropped.push(`summarySales:${id}`);
  const cashEdited = !same(mine.cash, base.cash, paiseOf);
  if (cashEdited && !same(next.cash, base.cash, paiseOf)) conflicts.push("countedCash");
  const values: Values = { ss, rc: one("receipts", base.rc, mine.rc, next.rc, paiseOf), ex: one("expenses", base.ex, mine.ex, next.ex, paiseOf),
    rd: one("readings", base.rd, mine.rd, next.rd, milli), al: one("allocations", base.al, mine.al, next.al, milli), cash: cashEdited ? mine.cash : next.cash };
  return { values, conflicts, dropped };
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

export function CorrectionForm({ shift, onSaved, onDirty, onSaving, held = false }: {
  shift: CorrectionShift & { branchId?: string; correctionRound?: number }; onSaved: (saved: CorrectionShift) => void; onDirty?: (dirty: boolean) => void; onSaving?: (saving: boolean) => void;
  /** The shift is closing, its close status is unknown, or another part of it is saving: nothing is sent. */
  held?: boolean;
}) {
  const { call, read, refresh } = usePumpCall();
  const { companyId, perms, me } = useCompany();
  const actor = me?.user?.id ?? "";
  const round = shift.correctionRound ?? 0;
  const scope = scopeOf(companyId, shift.branchId, actor, shift.id, round);
  useSyncExternalStore(subscribe, () => tick, () => tick);
  keepOnly(actor);
  const kept = attempts.get(scope) ?? null;
  // FP-31: the baseline is what the form was opened at; a newer shift never replaces it while the
  // form holds changes. FP-33: a kept attempt brings the baseline it was made from.
  const [base, setBase] = useState<Base>(() => (kept && kept.round === round ? kept.base : { version: shift.version, round, values: postedValues(shift), shift }));
  const [values, setValues] = useState<Values>(kept?.values ?? base.values);
  const [reason, setReason] = useState(kept?.reason ?? "");
  const [failure, setFailure] = useState<{ message: string; fields: Record<string, string> } | null>(null);
  const [review, setReview] = useState<{ conflicts: string[]; dropped: string[] } | null>(null);
  // A marker for the attempt this page still holds in memory is that attempt, not a lost one. It is read
  // on every render, so a marker another tab writes or clears is seen at once (FP-35).
  const stored = mark.get(scope);
  const pending = stored && kept && stored.key === kept.body.requestKey ? null : stored;
  const [status, setStatus] = useState<Status | null>(null);
  const [settled, setSettledState] = useState<Status | null>(() => notes.get(scope) ?? null);
  const setSettled = (n: Status | null | ((p: Status | null) => Status | null)) => setSettledState((p) => {
    const v = typeof n === "function" ? n(p) : n;
    if (v) notes.set(scope, v); else notes.delete(scope);
    return v;
  });
  // FP-36: a refusal because the shift moved waits for the newer figures before another save.
  const [awaitFresh, setAwaitFresh] = useState<number | null>(null);
  const [first] = useState<Outcome | null>(() => { const o = outcomes.get(scope) ?? null; outcomes.delete(scope); return o; });
  const outcome = first ?? outcomes.get(scope) ?? null; // also when the saved shift keeps this form mounted
  const attempt = kept && kept.round === round ? kept : null;
  const supported = !!shift.correctionSave?.supported;
  const mayEdit = can(perms, "pump.shift", "EDIT", shift.branchId ?? null);
  const locked = !!shift.metersLocked;
  const was = base.values;
  const { changes } = correctionBody(was, values, reason, "");
  const dirty = changes > 0 || attempt !== null;
  const stale = shift.version !== base.version || round !== base.round;
  let conf = confirmed.get(scope);
  let adopted = false;
  if (conf && shift.version >= conf.version) {
    // FP-36: the shift now holds this operator's confirmed save: it becomes the baseline, with the
    // confirmed edit acknowledged (the newer figures carry it) and any edit made since kept.
    if (stale && conf.baseVersion === base.version && round === base.round) {
      const fresh = postedValues(shift);
      setBase({ version: shift.version, round, values: fresh, shift });
      setValues(reconcile(conf.values, values, fresh).values);
      setReview(null);
      setFailure(null);
      adopted = true;
    }
    confirmed.delete(scope);
    conf = undefined;
  }
  if (!adopted && stale && !dirty) {
    // With nothing changed, a newer shift simply becomes the baseline.
    const fresh = postedValues(shift);
    setBase({ version: shift.version, round, values: fresh, shift });
    setValues(fresh);
    setReview(null);
  }
  useEffect(() => { onDirty?.(dirty); }, [dirty, onDirty]);
  useEffect(() => { onSaving?.(attempt?.state === "sending"); }, [attempt, onSaving]);
  const sending = useRef(false);
  const totalsWas = correctionTotals(base.shift, was), totalsNow = correctionTotals(base.shift, values);

  const send = async (a: Sent) => {
    // A press while this attempt is already on its way sends nothing; so does one without the right
    // or where the server no longer supports the save.
    if (sending.current || checking.current || attempts.get(scope)?.state === "sending" || held) return;
    if (!mayEdit || !shift.correctionSave?.supported) {
      setFailure({ message: !mayEdit ? "You no longer have the right to edit this shift. Nothing was sent." : (shift.correctionSave?.reason ?? "The server does not save this correction now. Nothing was sent."), fields: {} });
      return;
    }
    sending.current = true;
    const going: Attempt = { ...a, state: "sending" };
    attempts.set(scope, going);
    mark.set(scope, a);
    changed();
    setFailure(null);
    const mine = () => attempts.get(scope)?.body.requestKey === a.body.requestKey;
    try {
      const saved = await call<CorrectionShift>(`shifts/${shift.id}`, "PUT", { version: a.version, correctionRound: a.round, corrections: a.body });
      if (!mine()) return; // replaced meanwhile: this late answer settles nothing
      attempts.delete(scope);
      mark.clear(scope, a.body.requestKey);
      const result = saved.amended?.result as { amendments?: unknown[] } | undefined;
      outcomes.set(scope, { kind: saved.amended?.replay ? "replay" : "saved", count: Array.isArray(result?.amendments) ? result.amendments.length : 0 });
      changed();
      onSaved(saved);
      refresh();
    } catch (e) {
      if (!mine()) return;
      // No answer, or the server failed: the save may have committed. Keep it to send again as it was.
      if (!(e instanceof ApiError) || e.status >= 500) {
        attempts.set(scope, { ...a, state: "unknown" });
        changed();
        return;
      }
      // Refused: nothing was saved. Show why, next to the row it names, and keep what was typed with
      // the baseline it was made from (FP-33).
      attempts.delete(scope);
      mark.clear(scope, a.body.requestKey);
      changed();
      const fields: Record<string, string> = {};
      for (const [k, m] of Object.entries(e.fields ?? {})) {
        const [list, i, attr] = k.split(".");
        const id = a.rows[list]?.[Number(i)];
        fields[id ? `${list}:${id}${attr ? `:${attr}` : ""}` : k] = m;
      }
      if (e.code === "changed_meanwhile") { setAwaitFresh(a.version); refresh(); }
      setFailure({ message: e.code === "changed_meanwhile" ? "Someone saved this shift after you opened it. Nothing of this correction was saved. Your changes are still here: the newer figures are read first, then review them on those or discard them." : errorMessage(e), fields });
    } finally {
      sending.current = false;
    }
  };
  const waitingFresh = awaitFresh !== null && shift.version <= awaitFresh;
  const save = () => {
    // A second press before the first is answered sends nothing: the kept attempt is the guard.
    if (!supported || stale || held || attempt || attempts.has(scope) || changes === 0 || !reason.trim() || unresolved || waitingFresh || !!conf) return;
    const key = newKey();
    const sent = correctionBody(was, values, reason, key);
    void send({ version: base.version, round: base.round, body: sent.body, rows: sent.rows, values, reason, base });
  };
  // FP-31: put the operator's changes on the newer figures, for them to check before saving.
  const reviewOnNewer = () => {
    const next = postedValues(shift);
    const r = reconcile(was, values, next);
    setBase({ version: shift.version, round, values: next, shift });
    setValues(r.values);
    setReview({ conflicts: r.conflicts, dropped: r.dropped });
    setFailure(null);
  };
  const discard = () => { const next = postedValues(shift); setBase({ version: shift.version, round, values: next, shift }); setValues(next); setReview(null); setFailure(null); };
  // FP-34: what became of a save whose answer was lost, asked by its exact key. The version alone is
  // no proof: the same version can be read before the save commits, and a newer one may be another
  // operator's.
  const checking = useRef(false);
  // FP-36: the saved shift is read and handed to the screen; the hold stays until it is on screen.
  const reread = async (key: string, version: number, now: number) => {
    try {
      const fresh = await read<CorrectionShift>(`shifts/${shift.id}`);
      if (fresh.id !== shift.id || fresh.version < now) throw new Error("not the saved shift");
      onSaved(fresh);
      refresh();
    } catch {
      setStatus({ state: "saved", key, version, now, reread: true });
      setSettled((s2) => (s2 && s2.key === key ? { ...s2, reread: true } : s2));
    }
  };
  const check = async (key: string, version: number, fromMarker: boolean) => {
    if (checking.current || held || !mayEdit) return;
    if (!fromMarker && attempts.get(scope)?.state === "sending") return; // Send again is on its way: its answer settles it
    checking.current = true;
    setStatus({ state: "checking", key, version });
    try {
      const r = await read<{ found: boolean; version: number; result?: { amendments?: unknown[] } }>(`shifts/${shift.id}/correction-status?requestKey=${encodeURIComponent(key)}`);
      const held2 = attempts.get(scope);
      if (!fromMarker && held2?.body.requestKey !== key) return; // set aside, answered or replaced meanwhile
      if (r.found) {
        // Finished here, once: the attempt of this key leaves memory before anything else, so the answer
        // to a Send again that arrives later settles nothing.
        if (!fromMarker && held2) attempts.delete(scope);
        confirmed.set(scope, held2 ? { version: r.version, baseVersion: held2.base.version, values: held2.values } : { version: r.version, baseVersion: base.version, values: base.values });
        mark.clear(scope, key);
        outcomes.set(scope, { kind: "saved", count: Array.isArray(r.result?.amendments) ? r.result.amendments.length : 0 });
        const st: Status = { state: "saved", key, version, now: r.version };
        setStatus(st);
        if (fromMarker) setSettled(st);
        changed();
        await reread(key, version, r.version);
      } else if (r.version > version) {
        if (!fromMarker) { attempts.delete(scope); changed(); }
        mark.clear(scope, key);
        const st: Status = { state: "not_saved", key, version, now: r.version };
        setStatus(st);
        if (fromMarker) setSettled(st);
        changed();
        refresh();
      } else {
        setStatus({ state: "unknown", key, version, now: r.version });
      }
    } catch {
      setStatus({ state: "unknown", key, version });
    } finally {
      checking.current = false;
    }
  };
  // FP-35: the way out when the status stays at the same version (the save may never have reached the
  // server): the server either finds it committed or moves the version on so it never can.
  const release = async (key: string, version: number) => {
    if (checking.current || held || !mayEdit) return;
    checking.current = true;
    setStatus({ state: "checking", key, version });
    try {
      const r = await call<{ found: boolean; version: number; released?: boolean }>(`shifts/${shift.id}/correction-release`, "POST", { requestKey: key, version });
      mark.clear(scope, key);
      const st: Status = { state: r.found ? "saved" : "not_saved", key, version, now: r.version };
      setStatus(st);
      setSettled(st);
      changed();
      if (r.found) {
        confirmed.set(scope, { version: r.version, baseVersion: base.version, values: base.values });
        outcomes.set(scope, { kind: "saved", count: 0 });
        changed();
        await reread(key, version, r.version);
      } else refresh();
    } catch {
      setStatus({ state: "unknown", key, version });
    } finally {
      checking.current = false;
    }
  };
  const markerKey = !attempt && pending ? pending.key : null;
  // The lookup runs once the marker is there and nothing holds it: it starts again by itself when a
  // hold ends or the EDIT right comes back, and for a newer marker that replaced the one being read.
  useEffect(() => {
    if (!(markerKey && pending && mayEdit && !held)) return;
    if (status?.key === markerKey && status.state !== "checking") return;
    const t = setTimeout(() => void check(markerKey, pending.version, true), 0);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [markerKey, mayEdit, held]);
  const unresolved = !attempt && !!pending;
  const err = (k: string) => failure?.fields[k];
  const frozen = !supported || !mayEdit || attempt !== null || stale || held || !!conf;
  const row = (changed: boolean) => (changed ? "bg-amber-50 dark:bg-amber-950/30" : "");
  const currentVersion = shift.version;
  const view = base.shift; // the rows shown are the baseline's, so the figures and ids always match

  const summary = view.resolutions.filter((r) => r.kind === "summary_sale" && r.invoiceId);
  const receipts = view.tenders.filter((t) => t.receiptId);
  const expenses = view.cashLines.filter((l) => l.kind === "expense" && l.id);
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
        <div className="mt-2 flex gap-2"><Button size="sm" data-correction-resend="" disabled={held || !mayEdit || status?.state === "checking"} onClick={() => void send(attempt)}>Send again</Button>
          <Button size="sm" variant="ghost" data-correction-check="" disabled={held || !mayEdit || status?.state === "checking"} onClick={() => void check(String(attempt.body.requestKey), attempt.version, false)}>Check status</Button></div>
        {status && status.key === attempt.body.requestKey && status.state === "unknown" && <p className="mt-1 text-xs" data-correction-status="unknown">The outcome is not known yet: the shift is still at version {attempt.version}, so the save may still be on its way. Check again, or send it again exactly as it was.</p>}</Alert></div>}
      {held && <p className="text-xs text-muted-foreground" data-correction-held="">The shift is closing or another part of it is saving: the correction waits until the server answers.</p>}
      {conf && <div data-correction-confirmed=""><Alert tone="success" title="Correction saved">
        {status?.reread ? "The server has this correction, but the saved shift could not be read. Nothing more is sent; load the saved figures." : "The server has this correction. Loading the saved figures…"}
        {status?.reread && <div className="mt-2"><Button size="sm" data-correction-reread="" onClick={() => void reread(status.key, status.version, conf.version)}>Load the saved figures</Button></div>}</Alert></div>}
      {waitingFresh && <p className="text-xs text-muted-foreground" data-correction-await-fresh="">Reading the newer figures before another save…{" "}
        <Button size="sm" variant="ghost" data-correction-read-fresh="" onClick={() => refresh()}>Read them again</Button></p>}
      {status && status.state === "not_saved" && !pending && !settled && <div data-correction-status="not_saved"><Alert tone="info" title="The earlier save was not saved">
        The shift moved to version {status.now} without it, so it was not saved and can no longer be. Your changes are kept: review them on the newer figures or discard them.</Alert></div>}
      {failure && <div data-correction-refused=""><Alert tone="error" title="Not saved">{failure.message}</Alert></div>}
      {stale && dirty && !attempt && <div data-correction-stale=""><Alert tone="error" title="Saved by someone else meanwhile">
        This shift was saved after you started this correction (version {base.version} → {currentVersion}). Your changes are kept here and nothing was saved. Saving waits until you choose.
        <div className="mt-2 flex gap-2"><Button size="sm" data-correction-review="" onClick={reviewOnNewer}>Review my changes on the newer figures</Button>
          <Button size="sm" variant="ghost" data-correction-discard="" onClick={discard}>Discard my changes</Button></div></Alert></div>}
      {review && (review.conflicts.length > 0 || review.dropped.length > 0) && <div data-correction-conflicts=""><Alert tone="info" title="Check these rows before saving">
        {review.conflicts.length > 0 && <>Changed in the newer save and by you; your figure is kept: {review.conflicts.join(", ")}. </>}
        {review.dropped.length > 0 && <>No longer on the shift, so your change to it is dropped: {review.dropped.join(", ")}.</>}</Alert></div>}
      {!attempt && pending && <div data-correction-pending="" data-correction-status={status?.key === pending.key ? status.state : "checking"}><Alert tone="info" title="An earlier save was not answered">
        Before the page reloaded, a correction was sent at version {pending.version} and no answer came. {!mayEdit ? "Checking what became of it needs the right to edit this shift at its branch; it is checked as soon as you have it. Until then the shift does not close." :
          status?.key !== pending.key || status.state === "checking" ? (held ? "It is checked once the shift is no longer busy." : "Checking with the server what became of it.") :
          "Its outcome is not known yet: the shift is still at that version, so it may still be on its way. The shift does not close until this is settled. Check again, or release it: the server then either finds it saved or makes sure it can never be saved."}
        {mayEdit && status?.key === pending.key && status.state === "unknown" && <div className="mt-2 flex gap-2">
          <Button size="sm" variant="ghost" data-correction-check-again="" disabled={held} onClick={() => void check(pending.key, pending.version, true)}>Check again</Button>
          <Button size="sm" variant="ghost" data-correction-release="" disabled={held} onClick={() => void release(pending.key, pending.version)}>Release the earlier save</Button></div>}</Alert></div>}
      {settled && settled.key !== pending?.key && <div data-correction-settled={settled.state}><Alert tone={settled.state === "saved" ? "success" : "info"} title="What became of the earlier save">
        {settled.state === "saved" ? (settled.reread ? "It was saved, but the saved shift could not be read." : "It was saved: the shift shows the saved figures.") : `It was not saved: the shift is now at version ${settled.now} without it, and it can no longer be saved.`}
        <div className="mt-2 flex gap-2">{settled.reread && <Button size="sm" data-correction-reread="" onClick={() => void reread(settled.key, settled.version, settled.now ?? settled.version + 1)}>Load the saved figures</Button>}
          <Button size="sm" variant="ghost" data-correction-pending-ok="" onClick={() => setSettled(null)}>Understood</Button></div></Alert></div>}
      <fieldset disabled={frozen} aria-busy={attempt?.state === "sending"} className="m-0 min-w-0 space-y-3 border-0 p-0">
        {summary.length > 0 && <Table>
          <THead><tr><TH>Summary sale</TH><TH>Litres posted</TH><TH>Litres</TH><TH>Rate posted</TH><TH>Rate</TH><TH>Amount posted</TH><TH>Amount</TH></tr></THead>
          <tbody>{summary.map((r) => {
            const id = r.invoiceId!, w = was.ss[id] ?? { litres: r.litres, rate: r.rate ?? "" }, v = values.ss[id] ?? w;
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
              <TD><Input aria-label={`Receipt ${t.receiptNo ?? id}`} inputMode="decimal" value={values.rc[id] ?? ""} onChange={(e) => setValues({ ...values, rc: { ...values.rc, [id]: e.target.value } })} />
                {(err(`receipts:${id}:amount`) || err(`receipts:${id}:receiptId`)) && <p className="text-xs text-red-600">{err(`receipts:${id}:amount`) ?? err(`receipts:${id}:receiptId`)}</p>}</TD></TR>; })}
            {expenses.map((l) => { const id = l.id!; const changed = !same(values.ex[id], was.ex[id], paiseOf); return <TR key={id} className={row(changed)} data-correction-row={`expenses:${id}`}>
              <TD>Expense: {l.expense ?? l.note}</TD><TD className="tabular-nums">{was.ex[id]}</TD>
              <TD><Input aria-label={`Expense ${l.expense ?? l.note}`} inputMode="decimal" value={values.ex[id] ?? ""} onChange={(e) => setValues({ ...values, ex: { ...values.ex, [id]: e.target.value } })} />
                {(err(`expenses:${id}:amount`) || err(`expenses:${id}:id`)) && <p className="text-xs text-red-600">{err(`expenses:${id}:amount`) ?? err(`expenses:${id}:id`)}</p>}</TD></TR>; })}
          </tbody>
        </Table>}
        <Table>
          <THead><tr><TH>Meter or tank</TH><TH>Posted</TH><TH>Corrected</TH></tr></THead>
          <tbody>
            {view.readings.map((r) => { const id = r.nozzleId; const changed = !same(values.rd[id], was.rd[id], milli); return <TR key={id} className={row(changed)} data-correction-row={`readings:${id}`}>
              <TD>Closing {r.nozzle} ({r.item})</TD><TD className="tabular-nums">{was.rd[id]}</TD>
              <TD><Input aria-label={`Corrected closing ${r.nozzle}`} inputMode="decimal" disabled={locked} value={values.rd[id] ?? ""} onChange={(e) => setValues({ ...values, rd: { ...values.rd, [id]: e.target.value } })} />
                {(err(`readings:${id}:closing`) || err(`readings:${id}:nozzleId`)) && <p className="text-xs text-red-600">{err(`readings:${id}:closing`) ?? err(`readings:${id}:nozzleId`)}</p>}</TD></TR>; })}
            {view.allocations.map((a) => { const id = a.tankId; const changed = !same(values.al[id], was.al[id], milli); return <TR key={id} className={row(changed)} data-correction-row={`allocations:${id}`}>
              <TD>Tank {view.readings.find((r) => r.tankId === id)?.item ?? ""} litres</TD><TD className="tabular-nums">{was.al[id]}</TD>
              <TD><Input aria-label={`Corrected tank litres ${id}`} inputMode="decimal" disabled={locked} value={values.al[id] ?? ""} onChange={(e) => setValues({ ...values, al: { ...values.al, [id]: e.target.value } })} />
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
        <Field label="Why the posted entries are corrected" htmlFor={`correction-reason-${view.id}`} error={err("reason")}>
          <Input id={`correction-reason-${view.id}`} aria-label="Correction reason" value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      </fieldset>
      {supported && <div className="flex items-center gap-2">
        <Button data-correction-save="" loading={attempt?.state === "sending"} disabled={attempt !== null || stale || held || unresolved || waitingFresh || !!conf || !mayEdit || changes === 0 || !reason.trim()} onClick={save}
          title={changes === 0 ? "Change a posted figure first" : !reason.trim() ? "Say why it is corrected" : undefined}>Save correction</Button>
        {attempt === null && changes > 0 && !stale && <Button variant="ghost" onClick={() => { setValues(was); setFailure(null); setReview(null); }}>Discard</Button>}
        <span className="text-xs text-muted-foreground">{changes} {changes === 1 ? "change" : "changes"}</span>
      </div>}
    </Card>
  );
}

/** For tests: forget kept attempts and outcomes. */
export function resetCorrectionAttempts() { attempts.clear(); outcomes.clear(); confirmed.clear(); notes.clear(); changed(); }

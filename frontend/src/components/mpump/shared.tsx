"use client";

import { createContext, useContext, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Lock } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, errorMessage } from "@/lib/api";
import { useCompany } from "@/components/shell/context";
import { Select } from "@/components/ui/controls";
import { EmptyState } from "@/components/ui/controls";
import { Alert, Card } from "@/components/ui/display";
import { Button } from "@/components/ui/button";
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
    call: <T,>(path: string, method: "POST" | "PUT", body?: unknown, headers?: Record<string, string>) => api<T>(`/c/${companyId}/mpump/${path}`, { method, body, headers }),
    refresh: () => qc.invalidateQueries({ queryKey: ["mpump", companyId] }),
    /** Reads straight from the server, never from the cache (MP-09). */
    read: <T,>(path: string) => api<T>(`/c/${companyId}/mpump/${path}`),
    /** Puts what the server answered into the cache, so every view shows that revision at once (MP-17). */
    put: <T,>(path: string, data: T) => qc.setQueryData(["mpump", companyId, path], data),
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
 * MP-01, MP-06 and MP-07: the forms of a shift that hold unsaved input, kept by key (the shift, then a
 * money voucher's kind, or a tanker's unit and tab). The shift screen holds the store, so a draft,
 * its baseline and a submission still on its way survive switching tanker, tab or voucher, and a
 * late answer works on what is typed now, not on the form that sent it. The shift does not close
 * while any draft is open or any submission is unanswered.
 */
export type MpDraft = { label: string; value: Record<string, string> };
/** A submission sent and not yet answered (or answered with no proof it was saved): its values and its one request key. */
export type MpPending = { label: string; sent: Record<string, string>; key: string; unconfirmed?: boolean; attempt: string };
/** One send of a submission (MP-09): its request key and this send's own identity. */
export type MpAttempt = { key: string; attempt: string };
export type MpStore = { drafts: Record<string, MpDraft>; bases: Record<string, Record<string, string>>; pending: Record<string, MpPending>; cancelling: Record<string, string>;
  /** MP-10: a cancel being read back (checking) or whose outcome could not be read (unknown); it keeps holding the close. */
  cancelState: Record<string, "checking" | "unknown">;
  /** MP-21: delivery corrections being edited, sent or not confirmed; each holds the close. */
  corrections?: Record<string, MpCorrection> };
/**
 * MP-21: one delivery correction, bound to the snapshot it was started on (the shift version and
 * round, the line's figures) and, from its first send, to one frozen request (body and key) that a
 * retry sends again exactly. Kept outside the screen by shift and line, in page memory only, so a tab
 * change, Back or a remount keeps an unresolved one.
 */
export type MpCorrection = { label: string; actor: string; state: "editing" | "sending" | "unknown"; version: number; round: number;
  line: Record<string, string>; f: Record<string, string>; sent?: Record<string, unknown>; error?: string;
  /** MP-23: where it belongs and where it is opened: company, branch, tanker, tab and line. */
  company: string; branch: string; unitId: string; tab: string; lineId: string };
/**
 * MP-23: one correction's key, by shift, tanker, tab, line, company, operator and correction round, so
 * a correction of another operator or round is never taken for this one, nor replaced by starting one.
 */
export const correctionKey = (c: { shiftId: string; unitId: string; tab: string; lineId: string; company: string; actor: string; round: number }) =>
  `${c.shiftId}|correct|${c.unitId}|${c.tab}|${c.lineId}|${c.company}|${c.actor}|${c.round}`;
/** The corrections that are this operator's in this company: only these hold this operator's close or show. */
export const ownCorrections = (all: Record<string, MpCorrection>, company: string, actor: string) =>
  Object.fromEntries(Object.entries(all).filter(([, c]) => c.actor === actor && c.company === company));
let corrections: Record<string, MpCorrection> = {};
const corrSubs = new Set<() => void>();
const subscribeCorrections = (f: () => void) => { corrSubs.add(f); return () => { corrSubs.delete(f); }; };
export const readCorrections = () => corrections;
export const setCorrection = (key: string, c: MpCorrection | null) => {
  const next = { ...corrections };
  if (c) next[key] = c; else if (key in next) delete next[key]; else return;
  corrections = next;
  corrSubs.forEach((f) => f());
};
export function useMpCorrections() { return useSyncExternalStore(subscribeCorrections, readCorrections, readCorrections); }
export type MpDrafts = {
  store: MpStore;
  get: (key: string) => Record<string, string> | undefined;
  put: (key: string, d: MpDraft | null) => void;
  update: (fn: (s: MpStore) => MpStore) => void;
  open?: (key: string) => void;
  /** Forms with a send on its way, claimed synchronously so two presses in one render send once. */
  inflight: Set<string>;
  /** The context's default, when no shift screen holds the store. */
  none?: boolean;
};
export const emptyStore: MpStore = { drafts: {}, bases: {}, pending: {}, cancelling: {}, cancelState: {} };
export const MpDraftContext = createContext<MpDrafts>({ store: emptyStore, get: () => undefined, put: () => {}, update: () => {}, inflight: new Set(), none: true });

/** The shift screen's store, or a store of its own for a part shown without one. */
export function useMpDrafts(): MpDrafts {
  const outer = useContext(MpDraftContext);
  const own = useMpDraftStore();
  return outer.none ? own : outer;
}

const same = (a: Record<string, string>, b: Record<string, string>) => JSON.stringify(a) === JSON.stringify(b);

type CancelHolds = Pick<MpStore, "cancelling" | "cancelState">;
/**
 * MP-10: cancels on their way, being read back or unknown are kept outside the screen, by shift and
 * row, so a tab change or a remount of the shift screen keeps holding the close, and an answer that
 * arrives after the screen closed still settles the hold. A reload starts empty: each row then shows
 * its saved status, read afresh.
 */
let cancelHolds: CancelHolds = { cancelling: {}, cancelState: {} };
const cancelSubs = new Set<() => void>();
const setCancelHolds = (v: CancelHolds) => { cancelHolds = v; cancelSubs.forEach((f) => f()); };
const subscribeCancels = (f: () => void) => { cancelSubs.add(f); return () => { cancelSubs.delete(f); }; };
const readCancels = () => cancelHolds;
/**
 * MP-10, MP-13: a close on its way, being read back or unknown, and its note, kept by shift outside
 * the screen and subscribed to, so a tab change to Tanker Detail, a remount or a second view of the
 * same shift sees the close held from the press until its answer or read-back settles it, and an
 * answer that arrives while the close panel is not shown still settles it everywhere.
 */
/** confirming (MP-17): the close's outcome is known (a closed shift, or a newer revision) but the screen still
 * shows the revision it was pressed on; nothing is offered again until the screen shows the verified one. */
export type MpCloseHold = "sending" | "checking" | "unknown" | "confirming";
export type MpVerified = { status: string; version: number | null };
type CloseEntry = { hold: MpCloseHold | null; note: string | null; attempt: number; verified?: MpVerified | null };
let closeStore: Record<string, CloseEntry> = {};
const closeSubs = new Set<() => void>();
const noClose: CloseEntry = { hold: null, note: null, attempt: 0 };
const subscribeCloses = (f: () => void) => { closeSubs.add(f); return () => { closeSubs.delete(f); }; };
export const readClose = (shiftId: string): CloseEntry => closeStore[shiftId] ?? noClose;
export const setClose = (shiftId: string, patch: Partial<CloseEntry>) => {
  const cur = readClose(shiftId);
  const next = { ...cur, ...patch };
  if (next.hold === cur.hold && next.note === cur.note && next.attempt === cur.attempt && next.verified === cur.verified) return;
  closeStore = { ...closeStore, [shiftId]: next };
  closeSubs.forEach((f) => f());
};
/** The close state of one shift, re-read whenever any view of it changes. */
export function useMpClose(shiftId: string): CloseEntry {
  return useSyncExternalStore(subscribeCloses, () => readClose(shiftId), () => readClose(shiftId));
}
/**
 * MP-17: a confirming close is released once the screen shows the revision the server answered (a
 * closed shift, or the newer open revision). The shift screen calls this on every tab, so the hold ends
 * even while the close panel is not shown; until then nothing is closed again or called Ready.
 */
export function useMpCloseRelease(shift: { id: string; status: string; version: number } | undefined) {
  const c = useMpClose(shift?.id ?? "");
  const v = c.verified;
  useEffect(() => {
    if (!shift || c.hold !== "confirming" || !v) return;
    if (shift.status === v.status && (v.version === null || shift.version >= v.version)) setClose(shift.id, { hold: null, verified: null });
  }, [shift, c.hold, v]);
}
/** For tests: forget every cancel and close hold, as a reload does. */
export const resetMpCancelHolds = () => { setCancelHolds({ cancelling: {}, cancelState: {} }); closeStore = {}; closeSubs.forEach((f) => f()); corrections = {}; corrSubs.forEach((f) => f()); };

/** The shift screen's draft store. */
export function useMpDraftStore(open?: (key: string) => void): MpDrafts {
  const [local, setLocal] = useState<MpStore>(emptyStore);
  const holds = useSyncExternalStore(subscribeCancels, readCancels, readCancels);
  const corr = useMpCorrections();
  const [inflight] = useState(() => new Set<string>());
  return useMemo<MpDrafts>(() => {
    const store: MpStore = { ...local, cancelling: holds.cancelling, cancelState: holds.cancelState, corrections: corr };
    return {
      store,
      get: (k) => store.drafts[k]?.value,
      put: (k, d) => setLocal((cur) => {
        if (!d && !(k in cur.drafts)) return cur;
        const drafts = { ...cur.drafts };
        if (d) drafts[k] = d; else delete drafts[k];
        return { ...cur, drafts };
      }),
      update: (fn) => {
        // The cancel part is applied once, against the latest holds; the rest is the screen's own state.
        const probe = fn({ ...emptyStore, cancelling: cancelHolds.cancelling, cancelState: cancelHolds.cancelState });
        if (probe.cancelling !== cancelHolds.cancelling || probe.cancelState !== cancelHolds.cancelState)
          setCancelHolds({ cancelling: probe.cancelling, cancelState: probe.cancelState });
        setLocal((cur) => {
          const next = fn({ ...cur, cancelling: cancelHolds.cancelling, cancelState: cancelHolds.cancelState });
          return next.drafts === cur.drafts && next.bases === cur.bases && next.pending === cur.pending ? cur
            : { ...cur, drafts: next.drafts, bases: next.bases, pending: next.pending };
        });
      },
      open,
      inflight,
    };
  }, [local, holds, corr, open, inflight]);
}

/** What holds the shift's close: each open draft and each unanswered submission or cancel, with its key. */
export function unsavedOf(s: MpStore): { key: string; label: string; what: string }[] {
  return [
    ...Object.entries(s.drafts).map(([key, d]) => ({ key, label: d.label, what: "unsaved" })),
    ...Object.entries(s.pending).map(([key, p]) => ({ key, label: p.label, what: p.unconfirmed ? "not confirmed" : "being added" })),
    ...Object.entries(s.cancelling).map(([key, label]) => ({ key, label, what: s.cancelState?.[key] === "unknown" ? "cancel not confirmed" : "being cancelled" })),
    ...Object.entries(s.corrections ?? {}).map(([key, c]) => ({ key, label: c.label, what: c.state === "unknown" ? "correction not confirmed" : c.state === "sending" ? "being corrected" : "correction unsaved" })),
  ];
}

/**
 * MP-09, MP-10: after a cancel whose answer is unknown, the saved status is read back. Cancelled and
 * active are what the server holds; a failed read, or a row that is not there, is unknown, and the
 * cancel keeps holding the close until a later read settles it.
 */
export async function settleCancel(readStatus: () => Promise<string | undefined>, what: string): Promise<"cancelled" | "active" | "unknown"> {
  try {
    const st = await readStatus();
    if (st === "cancelled") { toast.success(`The ${what} was cancelled; nothing more to do.`); return "cancelled"; }
    if (st === "active") { toast.error(`The cancel got no answer and the ${what} is still active; cancel it again if it is wrong.`); return "active"; }
  } catch { /* fall through */ }
  toast.error(`The cancel got no answer and the ${what} could not be read back. It keeps holding the close: use Check status.`);
  return "unknown";
}

/**
 * MP-10: one cancel for a money entry or a tanker line. It is held in the shift's store from the
 * press until the server's answer, or a read of the row, settles it: a second press sends nothing; a
 * lost answer is read back by this shift and this row only; cancelled refreshes the totals once;
 * active lets a deliberate retry; unknown keeps holding the close, with Check status.
 */
export function useGuardedCancel(prefix: string, label: string, what: string, send: (id: string, reason: string) => Promise<unknown>,
  readStatus: (id: string) => Promise<string | undefined>) {
  const drafts = useContext(MpDraftContext);
  const { refresh } = useMpCall();
  const key = (id: string) => `${prefix}|cancel|${id}`;
  const release = (id: string) => {
    drafts.inflight.delete(key(id));
    drafts.update((s) => {
      const c = { ...s.cancelling }, st = { ...s.cancelState };
      delete c[key(id)]; delete st[key(id)];
      return { ...s, cancelling: c, cancelState: st };
    });
  };
  const mark = (id: string, v: "checking" | "unknown") => drafts.update((s) => ({ ...s, cancelState: { ...s.cancelState, [key(id)]: v } }));
  const check = async (id: string) => {
    mark(id, "checking");
    const r = await settleCancel(() => readStatus(id), what);
    if (r === "unknown") { mark(id, "unknown"); return; }
    release(id);
    if (r === "cancelled") refresh();
  };
  const m = useMutation({
    mutationFn: ({ id, reason }: { id: string; reason: string }) => send(id, reason),
    onSuccess: (_r, { id }) => { toast.success(`${what[0].toUpperCase()}${what.slice(1)} cancelled.`); release(id); refresh(); },
    onError: (e, { id }) => {
      if (!unconfirmedError(e)) { toast.error(errorMessage(e)); release(id); return; }
      void check(id);
    },
  });
  const start = (id: string, reason: string) => {
    if (drafts.inflight.has(key(id)) || key(id) in drafts.store.cancelling) return;
    drafts.inflight.add(key(id));
    drafts.update((s) => ({ ...s, cancelling: { ...s.cancelling, [key(id)]: label } }));
    m.mutate({ id, reason });
  };
  const state = (id: string): "sending" | "checking" | "unknown" | null =>
    drafts.store.cancelState?.[key(id)] ?? (key(id) in drafts.store.cancelling ? "sending" : null);
  return { start, check, state };
}

/** MP-10: a row's cancel as it stands: on its way, being read back, or not confirmed with Check status. */
export function CancelState({ state, onCheck }: { state: "sending" | "checking" | "unknown" | null; onCheck: () => void }) {
  if (state === null) return null;
  if (state === "unknown") return <span className="flex items-center gap-1 text-xs" data-cancel-state="unknown">Cancel not confirmed
    <Button size="sm" variant="outline" data-check-cancel="" onClick={onCheck}>Check status</Button></span>;
  return <span className="text-xs text-muted-foreground" data-cancel-state={state}>{state === "checking" ? "Checking the cancel…" : "Cancelling…"}</span>;
}

/** A network failure or a server error leaves it unknown whether the request was saved. */
export const unconfirmedError = (e: unknown) => !(e instanceof ApiError) || e.status >= 500;

/**
 * A form's values as a draft (MP-06, MP-07). They start from the draft kept for the key, if any,
 * else from the key's baseline (what the last confirmed save left), else from the form's defaults.
 * submit records the values sent under one request key, reused for a retry of the same submission;
 * confirm, once the server answered, clears only the fields still holding what was sent, on what
 * the store holds now, and makes the rest the new baseline; fail forgets a refused submission and
 * keeps an unconfirmed one for a retry; discard drops the draft and returns the form to its
 * baseline, touching no other draft and no saved voucher.
 */
export function useDraft(key: string, label: string, initial: Record<string, string>) {
  const ctx = useContext(MpDraftContext);
  const [defaults] = useState(initial);
  const base = ctx.store.bases[key] ?? defaults;
  const f = ctx.store.drafts[key]?.value ?? base;
  const pending = ctx.store.pending[key];
  const inflight = ctx.inflight;
  const set = (next: Record<string, string>) => ctx.put(key, same(next, base) ? null : { label, value: next });
  // MP-09: one send at a time per form. A claim is taken at once (not on the next render), so a
  // double press sends once; each send carries its own attempt id, and an answer updates the form
  // only while that send is still the latest one.
  const submit = (sent: Record<string, string>): MpAttempt | null => {
    if (inflight.has(key) || (pending && !pending.unconfirmed)) return null;
    inflight.add(key);
    const reuse = pending && same(pending.sent, sent) ? pending.key : newKey();
    const attempt = newKey();
    ctx.update((s) => ({ ...s, pending: { ...s.pending, [key]: { label, sent, key: reuse, attempt } } }));
    return { key: reuse, attempt };
  };
  /** Resends an unconfirmed submission with its own key, as a new attempt. */
  const retry = (): MpAttempt | null => (pending?.unconfirmed ? submit(pending.sent) : null);
  const confirm = (at: MpAttempt, sent: Record<string, string>, cleared: Record<string, string>) => ctx.update((s) => {
    if (s.pending[key]?.attempt !== at.attempt) return s;
    inflight.delete(key);
    const cur = s.drafts[key]?.value ?? s.bases[key] ?? defaults;
    const next = { ...cur };
    for (const [k, v] of Object.entries(cleared)) if (cur[k] === sent[k]) next[k] = v;
    const baseline = { ...sent, ...cleared };
    const drafts = { ...s.drafts };
    if (same(next, baseline)) delete drafts[key]; else drafts[key] = { label, value: next };
    const pend = { ...s.pending };
    delete pend[key];
    return { ...s, drafts, bases: { ...s.bases, [key]: baseline }, pending: pend };
  });
  const fail = (at: MpAttempt, e: unknown) => ctx.update((s) => {
    const p = s.pending[key];
    if (!p || p.attempt !== at.attempt) return s;
    inflight.delete(key);
    const pend = { ...s.pending };
    if (unconfirmedError(e)) pend[key] = { ...p, unconfirmed: true }; else delete pend[key];
    return { ...s, pending: pend };
  });
  const discard = () => ctx.put(key, null);
  return { f, set, submit, retry, confirm, fail, discard, pending, dirty: !same(f, base) };
}

const newKey = () => crypto.randomUUID();


/**
 * A draft form's buttons (MP-06, MP-07): Add, disabled while the same submission is on its way; after
 * an answer that does not show whether it was saved, Retry resends that very submission with its key;
 * Discard drops this form's draft and returns it to its baseline, touching no saved voucher.
 */
export function SubmitBar({ pending, what, onAdd, onRetry, onDiscard }: { pending?: MpPending; what: string; onAdd: () => void; onRetry: () => void; onDiscard: () => void }) {
  return (
    <div className="space-y-2">
      {pending?.unconfirmed && <Alert tone="error" title="Not confirmed">The last Add of this {what} got no answer, so it may or may not be saved. Retry sends the same {what} again with the same request key: the server saves it once.</Alert>}
      <div className="flex gap-2">
        {pending?.unconfirmed ? <Button size="sm" onClick={onRetry}>Retry</Button>
          : <Button size="sm" loading={!!pending} disabled={!!pending} onClick={onAdd}>{pending ? "Adding…" : "Add"}</Button>}
        <Button size="sm" variant="outline" onClick={onDiscard}>Discard</Button>
      </div>
    </div>
  );
}

"use client";

import { createContext, useContext, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Lock } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/lib/api";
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
export type MpStore = { drafts: Record<string, MpDraft>; bases: Record<string, Record<string, string>>; pending: Record<string, MpPending>; cancelling: Record<string, string> };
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
export const emptyStore: MpStore = { drafts: {}, bases: {}, pending: {}, cancelling: {} };
export const MpDraftContext = createContext<MpDrafts>({ store: emptyStore, get: () => undefined, put: () => {}, update: () => {}, inflight: new Set(), none: true });

/** The shift screen's store, or a store of its own for a part shown without one. */
export function useMpDrafts(): MpDrafts {
  const outer = useContext(MpDraftContext);
  const own = useMpDraftStore();
  return outer.none ? own : outer;
}

const same = (a: Record<string, string>, b: Record<string, string>) => JSON.stringify(a) === JSON.stringify(b);

/** The shift screen's draft store. */
export function useMpDraftStore(open?: (key: string) => void): MpDrafts {
  const [store, setStore] = useState<MpStore>(emptyStore);
  const [inflight] = useState(() => new Set<string>());
  return useMemo<MpDrafts>(() => ({
    store,
    get: (k) => store.drafts[k]?.value,
    put: (k, d) => setStore((cur) => {
      if (!d && !(k in cur.drafts)) return cur;
      const drafts = { ...cur.drafts };
      if (d) drafts[k] = d; else delete drafts[k];
      return { ...cur, drafts };
    }),
    update: (fn) => setStore(fn),
    open,
    inflight,
  }), [store, open, inflight]);
}

/** What holds the shift's close: each open draft and each unanswered submission or cancel, with its key. */
export function unsavedOf(s: MpStore): { key: string; label: string; what: string }[] {
  return [
    ...Object.entries(s.drafts).map(([key, d]) => ({ key, label: d.label, what: "unsaved" })),
    ...Object.entries(s.pending).map(([key, p]) => ({ key, label: p.label, what: p.unconfirmed ? "not confirmed" : "being added" })),
    ...Object.entries(s.cancelling).map(([key, label]) => ({ key, label, what: "being cancelled" })),
  ];
}

/**
 * MP-09: after a cancel whose answer is unknown, the cancel stays held (the close waits) while the
 * saved status is read back; the answer says what the server holds, never a guess.
 */
export async function settleCancel(readStatus: () => Promise<string | undefined>, what: string): Promise<"cancelled" | "active" | "unknown"> {
  try {
    const st = await readStatus();
    if (st === "cancelled") { toast.success(`The ${what} was cancelled; nothing more to do.`); return "cancelled"; }
    if (st === "active") { toast.error(`The cancel got no answer and the ${what} is still active; cancel it again if it is wrong.`); return "active"; }
  } catch { /* fall through */ }
  toast.error(`The cancel got no answer and the ${what} could not be read back; open the shift again before closing.`);
  return "unknown";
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

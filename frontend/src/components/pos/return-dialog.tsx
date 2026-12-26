"use client";

import Link from "next/link";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { makeRequestIdentity, REQUEST_IDENTITY_ERROR } from "@/lib/request-identity";
import {
  formatAmount, formatFixed, parseFixed, refundDue, returnShare, trimZeros, usePOS, usePOSCall,
  type CounterResponse, type SaleResponse,
} from "@/lib/pos";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { FormDialog, Select, Textarea } from "@/components/ui/controls";
import { Alert } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { fieldErrors, formError } from "./shared";

const N = (n: number) => BigInt(n);
const ZERO = N(0);
type Mode = "cash" | "upi" | "card" | "split";

function returnIdentity() {
  try {
    return { key: makeRequestIdentity(), error: "" };
  } catch {
    return { key: "", error: REQUEST_IDENTITY_ERROR };
  }
}

/**
 * Takes goods of a counter sale back: the quantities that came back, why, and how the money goes
 * back. The money is paid from the user's own open cash session at the store that made the sale.
 */
export function ReturnDialog({ data, onClose, onDone }: { data: SaleResponse; onClose: () => void; onDone: (id: string) => void }) {
  const { sale: s, lines } = data;
  const { href } = useCompany();
  const counter = usePOS<CounterResponse>("sales/counter");
  const sessions = (counter.data?.sessions ?? []).filter((x) => x.branchId === s.branchId);
  const [sessionId, setSessionId] = useState("");
  const session = sessions.find((x) => x.id === sessionId) ?? sessions[0];
  const [qty, setQty] = useState<Record<number, string>>({});
  const [reason, setReason] = useState("");
  const [mode, setMode] = useState<Mode>(Number(s.cash) > 0 ? "cash" : Number(s.upi) > 0 ? "upi" : "card");
  const [split, setSplit] = useState({ cash: "", upi: "", card: "" });
  const [ref, setRef] = useState("");
  const [identity, setIdentity] = useState(returnIdentity);
  const { call, refresh } = usePOSCall();

  // The refund as the server works it out: the sale's own price, discount and rate for the
  // quantity; the last of a line takes what is left of it; rupee rounding is applied to the
  // cumulative entitlement, less refunds already paid. A sale coming back whole pays back what
  // it cost less earlier returns.
  const left = (l: (typeof lines)[number]) => (parseFixed(l.qty, 3) ?? ZERO) - (parseFixed(l.returned || "0", 3) ?? ZERO);
  let sum = ZERO;
  let priorLines = ZERO;
  let bad = false;
  let whole = true;
  let any = false;
  for (const l of lines) {
    priorLines += parseFixed(l.returnedTotal || "0", 2) ?? ZERO;
    const raw = (qty[l.lineNo] ?? "").trim();
    const q = raw === "" ? ZERO : parseFixed(raw, 3);
    if (q === null || q < ZERO || q > left(l)) {
      bad = true;
      continue;
    }
    if (q !== left(l)) whole = false;
    if (q === ZERO) continue;
    any = true;
    const sold = parseFixed(l.qty, 3) ?? ZERO;
    const already = parseFixed(l.returnedTotal || "0", 2) ?? ZERO;
    const lineTotal = parseFixed(l.total, 2) ?? ZERO;
    if (q === left(l) || sold === ZERO) {
      // The rest of the line: its total less what came back of it before.
      sum += lineTotal - already;
    } else {
      // Each posted component of the sale line, allocated on its own.
      sum += returnShare(l, q);
    }
  }
  const refund = refundDue(priorLines, sum, parseFixed(s.returned, 2) ?? ZERO, parseFixed(s.total, 2) ?? ZERO, whole);
  const overRefunded = refund < ZERO;
  const pay =
    mode === "split"
      ? { cash: parseFixed(split.cash || "0", 2), upi: parseFixed(split.upi || "0", 2), card: parseFixed(split.card || "0", 2) }
      : { cash: mode === "cash" ? refund : ZERO, upi: mode === "upi" ? refund : ZERO, card: mode === "card" ? refund : ZERO };
  const paid = (pay.cash ?? ZERO) + (pay.upi ?? ZERO) + (pay.card ?? ZERO);

  const save = useMutation({
    mutationFn: () => {
      if (!identity.key) throw new Error(REQUEST_IDENTITY_ERROR);
      return call<{ id: string; number: string; total: string }>(`sales/${s.id}/returns`, "POST", {
        idempotencyKey: identity.key,
        sessionId: session?.id,
        reason,
        lines: lines.map((l) => ({ saleLineNo: l.lineNo, qty: qty[l.lineNo] ?? "" })),
        cash: formatFixed(pay.cash ?? ZERO, 2),
        upi: formatFixed(pay.upi ?? ZERO, 2),
        card: formatFixed(pay.card ?? ZERO, 2),
        paymentRef: mode === "cash" ? "" : ref,
      });
    },
    onSuccess: (r) => {
      toast.success(`Return ${r.number} saved: pay back ₹${formatAmount(r.total)}.`);
      refresh();
      onDone(r.id);
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["reason", "cash", "upi", "card", "paymentRef", "lines", ...lines.map((_, i) => `lines.${i}.qty`)]);
  const ready = identity.key !== "" && !!session && any && !bad && !overRefunded && reason.trim().length >= 3 && pay.cash !== null && pay.upi !== null && pay.card !== null && paid === refund;

  return (
    <FormDialog
      open
      onOpenChange={(v) => !v && onClose()}
      title={`Take goods back from ${s.number}`}
      description="The goods come back into stock at this store, the GST and the accounting entry are reversed for what comes back, and the money goes back from your cash session."
      className="max-w-2xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Close
          </Button>
          <Button form="pos-return" type="submit" loading={save.isPending} disabled={!ready}>
            Pay back ₹{formatAmount(refund)}
          </Button>
        </>
      }
    >
      {counter.isLoading ? (
        <p className="text-sm text-muted-foreground">Looking for your cash session…</p>
      ) : !session ? (
        <Alert title={`Open a cash session at ${s.branch} first`}>
          The money goes back from the drawer of your own open session at the store that made the sale.{" "}
          <Link href={href("pos/sessions")} className={buttonClass("outline", "sm", "mt-2")}>
            Cash sessions
          </Link>
        </Alert>
      ) : (
        <form
          id="pos-return"
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (ready) save.mutate();
          }}
        >
          {identity.error && (
            <Alert tone="error" title="This return cannot be saved yet">
              <p>{identity.error}</p>
              <Button type="button" variant="outline" size="sm" className="mt-2" onClick={() => setIdentity(returnIdentity())}>
                Try again
              </Button>
            </Alert>
          )}
          {general && <Alert tone="error">{general}</Alert>}
          {save.error && !general && Object.keys(errors).length === 0 && <Alert tone="error">{errorMessage(save.error)}</Alert>}
          {overRefunded && (
            <Alert tone="error" title="This sale needs manual reconciliation">
              Earlier returns already paid back more than the sale cost. No further return is saved until that is reconciled.
            </Alert>
          )}
          <div className="overflow-x-auto rounded-md border">
            <table className="w-full text-sm">
              <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-3 py-2 font-medium">Item</th>
                  <th className="px-2 py-2 text-right font-medium">Sold</th>
                  <th className="px-2 py-2 text-right font-medium">Can come back</th>
                  <th className="w-28 px-3 py-2 text-right font-medium">Coming back</th>
                </tr>
              </thead>
              <tbody>
                {lines.map((l, i) => {
                  const can = left(l);
                  const err = errors[`lines.${i}.qty`];
                  return (
                    <tr key={l.lineNo} className="border-t align-top">
                      <td className="px-3 py-2">
                        {l.name}
                        <div className="text-[0.75rem] text-muted-foreground">
                          ₹{formatAmount(l.price)}
                          {l.discountPct !== "0" && ` less ${l.discountPct}%`}
                        </div>
                        {err && <p className="text-[0.75rem] text-destructive">{err}</p>}
                      </td>
                      <td className="whitespace-nowrap px-2 py-2 text-right tabular-nums">
                        {trimZeros(l.qty)} {l.unit}
                      </td>
                      <td className="whitespace-nowrap px-2 py-2 text-right tabular-nums">{trimZeros(formatFixed(can, 3))}</td>
                      <td className="px-3 py-1.5">
                        <Input
                          aria-label={`Quantity of ${l.name} coming back`}
                          inputMode="decimal"
                          className="h-8 text-right tabular-nums"
                          placeholder="0"
                          disabled={can === ZERO}
                          value={qty[l.lineNo] ?? ""}
                          aria-invalid={!!err}
                          onChange={(e) => setQty((x) => ({ ...x, [l.lineNo]: e.target.value }))}
                        />
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <Field label="Why did the goods come back?" htmlFor="pos-return-reason" error={errors.reason}>
            <Textarea id="pos-return-reason" required minLength={3} maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} />
          </Field>
          {sessions.length > 1 && (
            <Field label="Pay back from session" htmlFor="pos-return-session">
              <Select id="pos-return-session" value={session.id} onChange={(e) => setSessionId(e.target.value)}>
                {sessions.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.number}
                  </option>
                ))}
              </Select>
            </Field>
          )}
          <div role="radiogroup" aria-label="Pay back by" className="grid grid-cols-4 gap-1 rounded-lg bg-muted p-1">
            {(["cash", "upi", "card", "split"] as const).map((m) => (
              <button
                key={m}
                type="button"
                role="radio"
                aria-checked={mode === m}
                onClick={() => setMode(m)}
                className={cn("rounded-md px-2 py-1.5 text-sm font-medium", mode === m ? "bg-card shadow-sm" : "text-muted-foreground hover:text-foreground")}
              >
                {m === "cash" ? "Cash" : m === "upi" ? "UPI" : m === "card" ? "Card" : "Split"}
              </button>
            ))}
          </div>
          {mode === "split" && (
            <div className="grid grid-cols-3 gap-2">
              {(["cash", "upi", "card"] as const).map((k) => (
                <Field key={k} label={k === "cash" ? "Cash" : k === "upi" ? "UPI" : "Card"} htmlFor={`pos-return-${k}`}>
                  <Input
                    id={`pos-return-${k}`}
                    inputMode="decimal"
                    className="text-right tabular-nums"
                    placeholder="0"
                    value={split[k]}
                    onChange={(e) => setSplit((x) => ({ ...x, [k]: e.target.value }))}
                  />
                </Field>
              ))}
            </div>
          )}
          {errors.cash && <p className="text-[0.8125rem] text-destructive">{errors.cash}</p>}
          {mode !== "cash" && (
            <Field label="UPI or card reference" htmlFor="pos-return-ref" error={errors.paymentRef} hint="Optional.">
              <Input id="pos-return-ref" maxLength={60} value={ref} onChange={(e) => setRef(e.target.value)} />
            </Field>
          )}
          <p className="text-sm">
            Refund: <span className="font-semibold tabular-nums">₹{formatAmount(refund)}</span>
            {mode === "split" && paid !== refund && any && (
              <span className="text-warning"> · the split adds up to ₹{formatAmount(paid)}</span>
            )}
          </p>
        </form>
      )}
    </FormDialog>
  );
}

"use client";

import Link from "next/link";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { CheckCircle2, Printer, ShoppingCart, Trash2, Wallet } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { canOverrideNegative, isShortStock } from "@/lib/negative-stock";
import { makeRequestIdentity, REQUEST_IDENTITY_ERROR } from "@/lib/request-identity";
import { taxLabel, usesGST } from "@/lib/documents";
import {
  formatAmount, formatFixed, lineMath, parseFixed, roundRupee, STATES, stateName, trimZeros, usePOS, usePOSCall,
  type CounterItem, type CounterResponse, type Session,
} from "@/lib/pos";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Select } from "@/components/ui/controls";
import { Alert, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { fieldErrors, formError, Loaded, Lookup, POSPage } from "./shared";
import { OpenSessionDialog, SessionsLink } from "./sessions";

const N = (n: number) => BigInt(n);
const ZERO = N(0);

type CartLine = { key: string; item: CounterItem; qty: string; price: string; discount: string };
type Mode = "cash" | "upi" | "card" | "split";

let lineSeq = 0;
const newLineKey = () => `l${++lineSeq}`;
const rupees = (paise: bigint) => formatFixed(paise, 2);

function saleIdentity() {
  try {
    return { key: makeRequestIdentity(), error: "" };
  } catch {
    return { key: "", error: REQUEST_IDENTITY_ERROR };
  }
}

/** The billing screen: pick goods, take payment, save the bill. Works inside the cashier's open session. */
export function BillingView() {
  const { href } = useCompany();
  const counter = usePOS<CounterResponse>("sales/counter");
  return (
    <POSPage
      resource="pos.sale"
      title="Bill at the counter"
      description="Prices include tax. Scan or type an item code, or search by name."
      crumbs={[{ label: "POS sales", href: href("pos/sales") }, { label: "Bill at the counter" }]}
      actions={<SessionsLink />}
    >
      <Loaded query={counter} rows={6}>
        {(d) => (d.sessions.length === 0 ? <NoSession data={d} /> : <Counter key={d.sessions.map((s) => s.id).join()} sessions={d.sessions} storeStates={d.storeStates ?? {}} />)}
      </Loaded>
    </POSPage>
  );
}

function NoSession({ data }: { data: CounterResponse }) {
  const [opening, setOpening] = useState(false);
  return (
    <Card className="mx-auto max-w-lg">
      <div className="flex flex-col items-center gap-3 px-6 py-12 text-center text-sm text-muted-foreground">
        <span className="flex size-12 items-center justify-center rounded-full bg-muted">
          <Wallet className="size-6" />
        </span>
        <p className="text-base font-medium text-foreground">Open a cash session to start billing</p>
        <p>Count the cash in the drawer and open your session. Every bill you make goes into it until you close it.</p>
        {data.openBranches.length > 0 ? (
          <Button onClick={() => setOpening(true)}>Open a session</Button>
        ) : (
          <p>You may not open a cash session at any store. Ask a store manager.</p>
        )}
      </div>
      {opening && <OpenSessionDialog branches={data.openBranches} stay onClose={() => setOpening(false)} />}
    </Card>
  );
}

function Counter({ sessions, storeStates }: { sessions: Session[]; storeStates: Record<string, string> }) {
  const { href, perms } = useCompany();
  const { call, refresh } = usePOSCall();
  const [override, setOverride] = useState(false);
  const [overrideReason, setOverrideReason] = useState("");
  const [sessionId, setSessionId] = useState(sessions[0].id);
  const session = sessions.find((s) => s.id === sessionId) ?? sessions[0];
  const [lines, setLines] = useState<CartLine[]>([]);
  const [search, setSearch] = useState("");
  const [name, setName] = useState("");
  const [phone, setPhone] = useState("");
  const [gstin, setGstin] = useState("");
  const [sendTo, setSendTo] = useState("");
  const [mode, setMode] = useState<Mode>("cash");
  const [tendered, setTendered] = useState("");
  const [split, setSplit] = useState({ cash: "", upi: "", card: "" });
  const [ref, setRef] = useState("");
  const [identity, setIdentity] = useState(saleIdentity);
  const [done, setDone] = useState<{ id: string; number: string; total: string; change: string } | null>(null);

  const store = storeStates[session.branchId] ?? "";
  const inter = sendTo !== "" && sendTo !== store;
  const maths = lines.map((l) => lineMath(l.qty, l.price, l.discount, l.item.gstRate, inter, session.date));
  const sum = maths.reduce((s, m) => s + (m?.total ?? ZERO), ZERO);
  const taxable = maths.reduce((s, m) => s + (m?.taxable ?? ZERO), ZERO);
  const gst = sum - taxable;
  const total = roundRupee(sum);
  const roundOff = total - sum;
  const invalidLine = maths.some((m) => m === null);

  const pay = (() => {
    if (mode === "split") {
      return { cash: parseFixed(split.cash || "0", 2), upi: parseFixed(split.upi || "0", 2), card: parseFixed(split.card || "0", 2) };
    }
    return { cash: mode === "cash" ? total : ZERO, upi: mode === "upi" ? total : ZERO, card: mode === "card" ? total : ZERO };
  })();
  const paid = (pay.cash ?? ZERO) + (pay.upi ?? ZERO) + (pay.card ?? ZERO);
  const given = tendered.trim() === "" ? (pay.cash ?? ZERO) : parseFixed(tendered, 2);
  const change = given !== null && pay.cash !== null ? given - pay.cash : null;

  const add = (item: CounterItem) => {
    setDone(null);
    setLines((ls) => {
      const i = ls.findIndex((l) => l.item.id === item.id && l.discount === "");
      if (i >= 0) {
        const q = parseFixed(ls[i].qty, 3);
        if (q !== null) return ls.map((l, j) => (j === i ? { ...l, qty: trimZeros(formatFixed(q + N(1000), 3)) } : l));
      }
      return [...ls, { key: newLineKey(), item, qty: "1", price: trimZeros(item.price), discount: "" }];
    });
    setSearch("");
  };
  const update = (k: string, patch: Partial<CartLine>) => setLines((ls) => ls.map((l) => (l.key === k ? { ...l, ...patch } : l)));

  const save = useMutation({
    mutationFn: () => {
      if (!identity.key) throw new Error(REQUEST_IDENTITY_ERROR);
      return call<{ id: string; number: string; total: string; change: string }>("sales", "POST", {
        idempotencyKey: identity.key,
        sessionId: session.id,
        customerName: name,
        customerPhone: phone,
        customerGstin: gstin,
        placeOfSupply: sendTo,
        lines: lines.map((l) => ({ itemId: l.item.id, qty: l.qty, price: l.price, discountPct: l.discount })),
        cash: rupees(pay.cash ?? ZERO),
        upi: rupees(pay.upi ?? ZERO),
        card: rupees(pay.card ?? ZERO),
        tendered: mode === "cash" || mode === "split" ? tendered : "",
        paymentRef: mode === "cash" ? "" : ref,
        overrideNegativeStock: override,
        negativeStockReason: override ? overrideReason.trim() : "",
      });
    },
    onSuccess: (r) => {
      setDone(r);
      setOverride(false);
      setOverrideReason("");
      toast.success(`Bill ${r.number} saved.`);
      setLines([]);
      setName("");
      setPhone("");
      setGstin("");
      setSendTo("");
      setTendered("");
      setSplit({ cash: "", upi: "", card: "" });
      setRef("");
      setMode("cash");
      setIdentity(saleIdentity());
      refresh();
    },
    onError: (e) => {
      if (isShortStock(e) && canOverrideNegative(perms, session.branchId) && !override) {
        setOverride(true);
        setIdentity(saleIdentity());
        return;
      }
      toast.error(errorMessage(e));
      setOverride(false);
      setOverrideReason("");
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, [
    "sessionId", "customerName", "customerPhone", "customerGstin", "placeOfSupply", "lines", "cash", "upi", "card", "tendered", "paymentRef",
    ...lines.flatMap((_, i) => [`lines.${i}.itemId`, `lines.${i}.qty`, `lines.${i}.price`, `lines.${i}.discountPct`]),
  ]);
  const ready = identity.key !== "" && lines.length > 0 && !invalidLine && pay.cash !== null && pay.upi !== null && pay.card !== null && paid === total && (change === null || change >= ZERO);

  return (
    <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_24rem]">
      <div className="space-y-4">
        {done && (
          <Alert tone="success" title={`Bill ${done.number} saved: ₹${formatAmount(done.total)}`}>
            <div className="flex flex-wrap items-center gap-3">
              {Number(done.change) > 0 && <span className="text-base font-semibold">Give back ₹{formatAmount(done.change)} change.</span>}
              <Link href={href(`pos/sales/${done.id}/print`)} className={buttonClass("outline", "sm")}>
                <Printer />
                Print receipt
              </Link>
              <Link href={href(`pos/sales/${done.id}`)} className={buttonClass("ghost", "sm")}>
                View bill
              </Link>
            </div>
          </Alert>
        )}
        <Card className="overflow-visible">
          <div className="flex flex-wrap items-end gap-3 border-b p-4">
            <div className="min-w-64 flex-1">
              <label htmlFor="pos-item" className="mb-1.5 block text-[0.8125rem] font-medium">
                Add item
              </label>
              <Lookup<CounterItem>
                module="pos"
                id="pos-item"
                autoFocus
                value={search}
                onValueChange={setSearch}
                placeholder="Item code or name"
                path={(q) => `sales/items?${new URLSearchParams({ q, branchId: session.branchId })}`}
                onPick={add}
                empty="No active item matches."
                render={(it) => (
                  <div className="flex items-center justify-between gap-3">
                    <div className="min-w-0">
                      <div className="truncate font-medium">{it.name}</div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        <code>{it.code}</code> · GST {trimZeros(it.gstRate)}%{it.onHand !== null && ` · ${trimZeros(it.onHand)} ${it.unit} in stock`}
                      </div>
                    </div>
                    <span className="shrink-0 tabular-nums">₹{formatAmount(it.price)}</span>
                  </div>
                )}
              />
            </div>
            {sessions.length > 1 ? (
              <Field label="Session" htmlFor="pos-session">
                <Select id="pos-session" value={sessionId} onChange={(e) => setSessionId(e.target.value)}>
                  {sessions.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.number} · {s.branch}
                    </option>
                  ))}
                </Select>
              </Field>
            ) : (
              <p className="pb-2 text-[0.8125rem] text-muted-foreground">
                Session <Link href={href(`pos/sessions/${session.id}`)} className="font-medium text-primary hover:underline">{session.number}</Link> · {session.branch}
              </p>
            )}
          </div>
          {lines.length === 0 ? (
            <div className="flex flex-col items-center gap-2 px-6 py-14 text-center text-sm text-muted-foreground">
              <ShoppingCart className="size-8" />
              <p>The cart is empty. Scan a barcode or search for an item to add it.</p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[40rem] text-sm">
                <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                  <tr>
                    <th className="px-4 py-2.5 font-medium">Item</th>
                    <th className="w-24 px-2 py-2.5 text-right font-medium">Qty</th>
                    <th className="w-28 px-2 py-2.5 text-right font-medium">Price</th>
                    <th className="w-20 px-2 py-2.5 text-right font-medium">Disc %</th>
                    <th className="w-28 px-2 py-2.5 text-right font-medium">Amount</th>
                    <th className="w-10" />
                  </tr>
                </thead>
                <tbody>
                  {lines.map((l, i) => {
                    const m = maths[i];
                    const q = parseFixed(l.qty, 3);
                    const short = l.item.onHand !== null && q !== null && (parseFixed(l.item.onHand, 3) ?? ZERO) < q;
                    return (
                      <tr key={l.key} className="border-t align-top">
                        <td className="px-4 py-2.5">
                          <div className="font-medium">{l.item.name}</div>
                          <div className="text-[0.75rem] text-muted-foreground">
                            <code>{l.item.code}</code> · GST {trimZeros(l.item.gstRate)}%
                            {short && <span className="text-warning"> · only {trimZeros(l.item.onHand ?? "0")} in stock</span>}
                          </div>
                          {errors[`lines.${i}.itemId`] && <p className="text-[0.75rem] text-destructive">{errors[`lines.${i}.itemId`]}</p>}
                        </td>
                        <td className="px-2 py-2">
                          <Input
                            aria-label={`Quantity of ${l.item.name}`}
                            inputMode="decimal"
                            className="h-8 text-right tabular-nums"
                            value={l.qty}
                            aria-invalid={!!errors[`lines.${i}.qty`] || q === null || q <= ZERO}
                            onChange={(e) => update(l.key, { qty: e.target.value })}
                          />
                        </td>
                        <td className="px-2 py-2">
                          <Input
                            aria-label={`Price of ${l.item.name}`}
                            inputMode="decimal"
                            className="h-8 text-right tabular-nums"
                            value={l.price}
                            aria-invalid={!!errors[`lines.${i}.price`]}
                            onChange={(e) => update(l.key, { price: e.target.value })}
                          />
                        </td>
                        <td className="px-2 py-2">
                          <Input
                            aria-label={`Discount on ${l.item.name}`}
                            inputMode="decimal"
                            className="h-8 text-right tabular-nums"
                            placeholder="0"
                            value={l.discount}
                            aria-invalid={!!errors[`lines.${i}.discountPct`]}
                            onChange={(e) => update(l.key, { discount: e.target.value })}
                          />
                        </td>
                        <td className="px-2 py-3 text-right font-medium tabular-nums">{m ? formatAmount(m.total) : "—"}</td>
                        <td className="py-2 pr-2">
                          <Button variant="ghost" size="icon" aria-label={`Remove ${l.item.name}`} onClick={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}>
                            <Trash2 />
                          </Button>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </Card>
        <Card>
          <CardBody className="grid gap-4 sm:grid-cols-2">
            <Field label="Customer name" htmlFor="pos-name" error={errors.customerName} hint={gstin ? "As on the buyer's GST registration." : "Optional."}>
              <Input id="pos-name" maxLength={100} value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field label="Mobile" htmlFor="pos-phone" error={errors.customerPhone} hint="Optional.">
              <Input id="pos-phone" inputMode="tel" maxLength={15} value={phone} onChange={(e) => setPhone(e.target.value)} />
            </Field>
            <Field label="Buyer's GSTIN" htmlFor="pos-gstin" error={errors.customerGstin} hint={usesGST(session.date) ? "Optional. For a business buyer who claims input credit: the bill goes into GSTR-1 as B2B." : "Optional. GSTIN applies from 1 July 2017."}>
              <Input id="pos-gstin" maxLength={15} className="uppercase" value={gstin} onChange={(e) => setGstin(e.target.value.toUpperCase())} />
            </Field>
            <Field
              label="Goods delivered to"
              htmlFor="pos-send-to"
              error={errors.placeOfSupply}
              hint={inter ? `Another state: the bill charges ${taxLabel(session.date, false)}.` : `A buyer who takes the goods at the counter pays ${taxLabel(session.date, true)}, whatever their state.`}
            >
              <Select id="pos-send-to" value={sendTo} onChange={(e) => setSendTo(e.target.value)}>
                <option value="">Taken at the counter{store ? ` (${stateName(store)})` : ""}</option>
                {STATES.filter((st) => st.code !== "96" && st.code !== store).map((st) => (
                  <option key={st.code} value={st.code}>
                    Sent to {st.name}
                  </option>
                ))}
              </Select>
            </Field>
          </CardBody>
        </Card>
      </div>

      <Card className="h-fit xl:sticky xl:top-4">
        <CardHeader title="Payment" />
        <CardBody className="space-y-4">
          <dl className="space-y-1.5 text-sm">
            <Row label={`Items (${lines.length})`} value={formatAmount(sum)} />
            <Row label="Taxable value" value={formatAmount(taxable)} muted />
            <Row label={taxLabel(session.date, !inter)} value={formatAmount(gst)} muted />
            {roundOff !== ZERO && <Row label="Round off" value={formatAmount(roundOff)} muted />}
            <div className="flex items-baseline justify-between border-t pt-2">
              <dt className="font-semibold">Total</dt>
              <dd className="text-2xl font-bold tabular-nums">₹{formatAmount(total)}</dd>
            </div>
          </dl>
          {general && <Alert tone="error">{general}</Alert>}
          {override && (
            <Alert tone="error" title="Not enough stock">
              {save.error instanceof ApiError ? save.error.message : "This bill would take stock below zero."} Save again to post anyway. The override is recorded.
              <label className="mt-2 block text-sm">
                Reason
                <input className="mt-1 w-full rounded border px-2 py-1" value={overrideReason} onChange={(e) => setOverrideReason(e.target.value)} />
              </label>
            </Alert>
          )}
          <div role="radiogroup" aria-label="Paid by" className="grid grid-cols-4 gap-1 rounded-lg bg-muted p-1">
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
                <Field key={k} label={k === "cash" ? "Cash" : k === "upi" ? "UPI" : "Card"} htmlFor={`pos-split-${k}`} error={errors[k]}>
                  <Input
                    id={`pos-split-${k}`}
                    inputMode="decimal"
                    className="text-right tabular-nums"
                    placeholder="0"
                    value={split[k]}
                    onChange={(e) => setSplit((s) => ({ ...s, [k]: e.target.value }))}
                  />
                </Field>
              ))}
              {paid !== total && lines.length > 0 && (
                <p className="col-span-3 text-[0.8125rem] text-warning">
                  {paid < total ? `₹${formatAmount(total - paid)} still to collect.` : `₹${formatAmount(paid - total)} more than the bill.`}
                </p>
              )}
            </div>
          )}
          {mode !== "split" && errors.cash && <p className="text-[0.8125rem] text-destructive">{errors.cash}</p>}
          {(mode === "cash" || (mode === "split" && (pay.cash ?? ZERO) > ZERO)) && (
            <Field label="Cash handed over" htmlFor="pos-tendered" error={errors.tendered}>
              <Input
                id="pos-tendered"
                inputMode="decimal"
                className="text-right tabular-nums"
                placeholder={formatAmount(pay.cash ?? ZERO)}
                value={tendered}
                onChange={(e) => setTendered(e.target.value)}
              />
            </Field>
          )}
          {change !== null && change !== ZERO && (
            <p className={cn("text-sm font-medium", change < ZERO ? "text-destructive" : "")}>
              {change < ZERO ? `₹${formatAmount(-change)} short of the cash due.` : `Change to give back: ₹${formatAmount(change)}`}
            </p>
          )}
          {mode !== "cash" && (
            <Field label="UPI or card reference" htmlFor="pos-ref" error={errors.paymentRef} hint="Optional: transaction id or last 4 digits.">
              <Input id="pos-ref" maxLength={60} value={ref} onChange={(e) => setRef(e.target.value)} />
            </Field>
          )}
          {identity.error && (
            <Alert tone="error" title="This bill cannot be saved yet">
              <p>{identity.error}</p>
              <Button type="button" variant="outline" size="sm" className="mt-2" onClick={() => setIdentity(saleIdentity())}>
                Try again
              </Button>
            </Alert>
          )}
          <Button className="w-full" size="lg" loading={save.isPending} disabled={!ready || (override && overrideReason.trim() === "")} onClick={() => save.mutate()}>
            <CheckCircle2 />
            Save bill · ₹{formatAmount(total)}
          </Button>
          {lines.length > 0 && (
            <Button
              variant="ghost"
              className="w-full"
              onClick={() => {
                setLines([]);
                save.reset();
              }}
            >
              Clear the cart
            </Button>
          )}
        </CardBody>
      </Card>
    </div>
  );
}

function Row({ label, value, muted }: { label: string; value: string; muted?: boolean }) {
  return (
    <div className={cn("flex justify-between", muted && "text-muted-foreground")}>
      <dt>{label}</dt>
      <dd className="tabular-nums">{value}</dd>
    </div>
  );
}

"use client";

import { useEffect, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { Loaded, fieldErrors, formError } from "@/components/admin/shared";
import { can } from "@/lib/permissions";
import { RATE_TYPES } from "@/components/pump/correction";
import { type MpAttempt, MpBranchPick, MpDraftContext, MpNoAccess, SubmitBar, CancelState, readClose, setClose, unconfirmedError, useMpClose, useDraft, useGuardedCancel, useMpDrafts, useMp, useMpAllowed, useMpCall } from "./shared";
import type { MpShift } from "./shift";

/**
 * Moving Pump stage 3: the money masters (transaction modes, expense heads, fleet cards and the branch's
 * posting accounts) and the shift's nine money vouchers with the monetary summary and the posting
 * preview, by Rajan's six rules of 31 Dec 2026. No voucher here moves stock.
 */

type Mop = { id: string; name: string; kind: string; source: string | null; accountId: string | null; account: string | null; receipt: boolean; payment: boolean; active: boolean };
type Expense = { id: string; head: string; particular: string; accountId: string | null; account: string | null; active: boolean };
type CardRow = { id: string; cardNo: string; cardName: string; own: boolean; customerId: string | null; active: boolean };
export type MoneyMasters = { mops: Mop[]; expenseItems: Expense[]; fleetCards: CardRow[]; mopKinds: Record<string, string>; mopSources: Record<string, string>;
  accounts: { id: string; name: string; cashBank: boolean }[]; postingAccounts: Record<string, string | null>; postingLabels: { field: string; label: string }[] };

export function MpMoneyMastersView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useMpAllowed("mpump.setup");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const q = useMp<MoneyMasters>(`money-masters?branch=${branch}`, allowed && !!branch);
  if (!allowed) return <MpNoAccess />;
  const edit = can(perms, "mpump.setup", "EDIT");
  return (
    <div className="space-y-4">
      <PageHeader title="Moving Pump money masters" description="Transaction modes for Sales By MOP, expense heads, fleet cards, and the summary party and accounts each shift posts to." />
      <MpBranchPick value={branch} onChange={setBranch} />
      <Loaded query={q}>
        {(d) => (
          <div className="space-y-4">
            <AccountsCard key={`a-${branch}`} branch={branch} d={d} edit={edit} />
            <ModesCard key={`m-${branch}`} branch={branch} d={d} edit={edit} />
            <ExpenseCard key={`e-${branch}`} branch={branch} d={d} edit={edit} />
            <CardsCard key={`c-${branch}`} branch={branch} d={d} edit={edit} />
          </div>
        )}
      </Loaded>
    </div>
  );
}

function AccountsCard({ branch, d, edit }: { branch: string; d: MoneyMasters; edit: boolean }) {
  const { companyId } = useCompany();
  const { call, refresh } = useMpCall();
  const customers = useQuery({ queryKey: ["mp-customers", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string }[] }>(`/c/${companyId}/sales/customers?pageSize=200`) });
  const [f, setF] = useState<Record<string, string>>(() => Object.fromEntries(Object.entries(d.postingAccounts).map(([k, v]) => [k, v ?? ""])));
  const save = useMutation({ mutationFn: () => call(`branches/${branch}/accounts`, "PUT", f), onSuccess: () => { toast.success("Posting accounts saved."); refresh(); } });
  const fe = fieldErrors(save.error);
  const pick = (field: string, label: string, list: { id: string; name: string }[]) => (
    <Field key={field} label={label} htmlFor={`mpa-${field}`} error={fe[field]}>
      <Select id={`mpa-${field}`} value={f[field] ?? ""} onChange={(e) => setF({ ...f, [field]: e.target.value })}>
        <option value="">Not set</option>
        {list.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
      </Select>
    </Field>
  );
  const cashBank = d.accounts.filter((a) => a.cashBank);
  return (
    <Card className="space-y-3 p-3" id="accounts" data-master="accounts">
      <h2 className="font-medium">Summary party and posting accounts</h2>
      <p className="text-sm text-muted-foreground">A Net Sale is invoiced at its billed quantity and rate; the actual less billed amount goes to Invoice Rate Difference; shortage, excess and flush are stock adjustments at cost; Net Loading comes from the oil company less 0.10% TDS.</p>
      {save.error && formError(save.error, Object.keys(f)) && <Alert tone="error" title="Not saved">{formError(save.error, Object.keys(f))}</Alert>}
      <fieldset disabled={!edit} className="grid gap-3 sm:grid-cols-3">
        {pick("customerId", "Summary party", (customers.data?.items ?? []).map((c) => ({ id: c.id, name: `${c.code} · ${c.name}` })))}
        {pick("cashAccountId", "Cash account", cashBank)}
        {pick("bankAccountId", "Bank account", cashBank)}
        {d.postingLabels.map((l) => pick(l.field, l.label, d.accounts))}
      </fieldset>
      {edit && <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save accounts</Button>}
    </Card>
  );
}

function ModesCard({ branch, d, edit }: { branch: string; d: MoneyMasters; edit: boolean }) {
  const { call, refresh } = useMpCall();
  const [rows, setRows] = useState<Mop[]>(d.mops);
  const save = useMutation({ mutationFn: () => call(`mops?branch=${branch}`, "PUT", { mops: rows }), onSuccess: () => { toast.success("Transaction modes saved."); refresh(); } });
  const std = useMutation({ mutationFn: () => call<{ added: number }>(`mops/standard?branch=${branch}`, "POST"), onSuccess: (r) => { toast.success(`${r.added} standard modes added.`); refresh(); },
    onError: (e) => toast.error(errorMessage(e)) });
  const fe = fieldErrors(save.error);
  const set = (i: number, p: Partial<Mop>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...p } : r)));
  return (
    <Card className="space-y-2 overflow-x-auto p-3" id="modes" data-master="modes">
      <div className="flex items-center justify-between"><h2 className="font-medium">Transaction modes (Sales By MOP)</h2>
        {edit && <Button size="sm" variant="outline" loading={std.isPending} onClick={() => std.mutate()}>Add standard modes</Button>}</div>
      <Table>
        <THead><tr><TH>Name</TH><TH>Kind</TH><TH>Filled from</TH><TH>Account</TH><TH>Receipts</TH><TH>Payments</TH><TH>On</TH></tr></THead>
        <tbody>
          {rows.map((m, i) => (
            <TR key={m.id || i} data-mop={m.name}>
              <TD><Input aria-label={`Mode name ${i + 1}`} disabled={!edit} value={m.name} onChange={(e) => set(i, { name: e.target.value })} />
                {fe[`mops.${i}.name`] && <span className="block text-xs text-destructive">{fe[`mops.${i}.name`]}</span>}</TD>
              <TD><Select aria-label={`Mode kind ${i + 1}`} disabled={!edit} value={m.kind} onChange={(e) => set(i, { kind: e.target.value })}>
                {Object.entries(d.mopKinds).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</Select></TD>
              <TD>{m.kind === "allocation" ? <Select aria-label={`Mode source ${i + 1}`} disabled={!edit} value={m.source ?? ""} onChange={(e) => set(i, { source: e.target.value })}>
                <option value="">Choose…</option>{Object.entries(d.mopSources).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</Select> : "—"}</TD>
              <TD><Select aria-label={`Mode account ${i + 1}`} disabled={!edit} value={m.accountId ?? ""} onChange={(e) => set(i, { accountId: e.target.value || null })}>
                <option value="">Branch cash or bank account</option>{d.accounts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</Select>
                {fe[`mops.${i}.accountId`] && <span className="block text-xs text-destructive">{fe[`mops.${i}.accountId`]}</span>}</TD>
              <TD><input type="checkbox" aria-label={`Receipts ${m.name}`} disabled={!edit} checked={m.receipt} onChange={(e) => set(i, { receipt: e.target.checked })} /></TD>
              <TD><input type="checkbox" aria-label={`Payments ${m.name}`} disabled={!edit} checked={m.payment} onChange={(e) => set(i, { payment: e.target.checked })} /></TD>
              <TD><input type="checkbox" aria-label={`On ${m.name}`} disabled={!edit} checked={m.active} onChange={(e) => set(i, { active: e.target.checked })} /></TD>
            </TR>
          ))}
        </tbody>
      </Table>
      {edit && <div className="flex gap-2">
        <Button size="sm" variant="outline" onClick={() => setRows([...rows, { id: "", name: "", kind: "cash", source: null, accountId: null, account: null, receipt: true, payment: false, active: true }])}>Add mode</Button>
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save modes</Button></div>}
    </Card>
  );
}

function ExpenseCard({ branch, d, edit }: { branch: string; d: MoneyMasters; edit: boolean }) {
  const { call, refresh } = useMpCall();
  const [rows, setRows] = useState<Expense[]>(d.expenseItems.filter((x) => x.active));
  const save = useMutation({ mutationFn: () => call(`expense-items?branch=${branch}`, "PUT", { items: rows }), onSuccess: () => { toast.success("Expense heads saved."); refresh(); } });
  const fe = fieldErrors(save.error);
  const set = (i: number, p: Partial<Expense>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...p } : r)));
  return (
    <Card className="space-y-2 overflow-x-auto p-3" id="expenses" data-master="expenses">
      <h2 className="font-medium">Expense heads and particulars</h2>
      <Table>
        <THead><tr><TH>Expense Head</TH><TH>Particular</TH><TH>Account</TH><TH /></tr></THead>
        <tbody>
          {rows.map((x, i) => (
            <TR key={x.id || i}>
              <TD><Input aria-label={`Expense head ${i + 1}`} disabled={!edit} value={x.head} onChange={(e) => set(i, { head: e.target.value })} />{fe[`items.${i}.head`] && <span className="block text-xs text-destructive">{fe[`items.${i}.head`]}</span>}</TD>
              <TD><Input aria-label={`Particular ${i + 1}`} disabled={!edit} value={x.particular} onChange={(e) => set(i, { particular: e.target.value })} /></TD>
              <TD><Select aria-label={`Expense account ${i + 1}`} disabled={!edit} value={x.accountId ?? ""} onChange={(e) => set(i, { accountId: e.target.value || null })}>
                <option value="">Not set</option>{d.accounts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</Select></TD>
              <TD>{edit && <Button size="sm" variant="ghost" onClick={() => setRows(rows.filter((_, j) => j !== i))}>Remove</Button>}</TD>
            </TR>
          ))}
        </tbody>
      </Table>
      {edit && <div className="flex gap-2">
        <Button size="sm" variant="outline" onClick={() => setRows([...rows, { id: "", head: "", particular: "", accountId: null, account: null, active: true }])}>Add particular</Button>
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save expense heads</Button></div>}
    </Card>
  );
}

function CardsCard({ branch, d, edit }: { branch: string; d: MoneyMasters; edit: boolean }) {
  const { call, refresh } = useMpCall();
  const [rows, setRows] = useState<CardRow[]>(d.fleetCards.filter((x) => x.active));
  const save = useMutation({ mutationFn: () => call(`fleet-cards?branch=${branch}`, "PUT", { cards: rows }), onSuccess: () => { toast.success("Fleet cards saved."); refresh(); } });
  const fe = fieldErrors(save.error);
  const set = (i: number, p: Partial<CardRow>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...p } : r)));
  return (
    <Card className="space-y-2 overflow-x-auto p-3" id="cards" data-master="cards">
      <h2 className="font-medium">Fleet cards</h2>
      <p className="text-sm text-muted-foreground">Oil company cards of customers, and cards the business holds itself (Fleet Sale Own Party).</p>
      <Table>
        <THead><tr><TH>Card No.</TH><TH>Card Name</TH><TH>Own card</TH><TH /></tr></THead>
        <tbody>
          {rows.map((c, i) => (
            <TR key={c.id || i}>
              <TD><Input aria-label={`Card number ${i + 1}`} disabled={!edit} value={c.cardNo} onChange={(e) => set(i, { cardNo: e.target.value })} />{fe[`cards.${i}.cardNo`] && <span className="block text-xs text-destructive">{fe[`cards.${i}.cardNo`]}</span>}</TD>
              <TD><Input aria-label={`Card name ${i + 1}`} disabled={!edit} value={c.cardName} onChange={(e) => set(i, { cardName: e.target.value })} /></TD>
              <TD><input type="checkbox" aria-label={`Own card ${i + 1}`} disabled={!edit} checked={c.own} onChange={(e) => set(i, { own: e.target.checked })} /></TD>
              <TD>{edit && <Button size="sm" variant="ghost" onClick={() => setRows(rows.filter((_, j) => j !== i))}>Remove</Button>}</TD>
            </TR>
          ))}
        </tbody>
      </Table>
      {edit && <div className="flex gap-2">
        <Button size="sm" variant="outline" onClick={() => setRows([...rows, { id: "", cardNo: "", cardName: "", own: false, customerId: null, active: true }])}>Add card</Button>
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save fleet cards</Button></div>}
    </Card>
  );
}

// The shift's money vouchers.

type Entry = { id: string; kind: string; amount: string; mop: string | null; cardNo: string | null; cardName: string | null; vehicleNo: string | null; item: string | null; rate: string | null; qty: string | null;
  category: string | null; particular: string | null; expenseHead: string | null; sourceEntryId: string | null; deliveryLineId: string | null; reconciled: string; challan: string | null; remarks: string | null;
  status: string; cancelReason: string | null; by: string | null; at: string };
type Delivery = { id: string; unit: string; vehicleNo: string | null; particular: string | null; billedAmount: string | null };
export type ShiftMoney = { entries: Entry[]; totals: Record<string, string>; money: Record<string, string>; deliveries: Delivery[]; kinds: Record<string, string>;
  categories: Record<string, string>; categoriesFor: Record<string, string[]> };

export const ENTRY_TABS: [string, string][] = [["mop", "Sales By MOP"], ["fleet_customer", "Fleet Sale Customer"], ["fleet_own", "Fleet Sale Own Party"], ["apna", "Apna Card Reconcile"],
  ["dsm_shortage", "DSM Shortage"], ["expense", "Shift Expenses"], ["credit_receipt", "Credit Receipt"], ["payment", "Payment Made"], ["net_loading", "Net Loading"]];

const SUMMARY: [string, string][] = [["nozzleSale", "Nozzle Sale (actual)"], ["billedSale", "Billed"], ["rateDifference", "Invoice Rate Difference"], ["cashLoading", "Cash Loading"],
  ["duesReceipt", "Dues Receipt"], ["collection", "Collection Total"], ["paymentMade", "Payment Made"], ["grandTotal", "Shift Grand Total"], ["netLoading", "Net Loading"]];

export function MpShiftMoney({ shift, edit, tab: shown, setTab: setShown }: { shift: MpShift; edit: boolean; tab?: string; setTab?: (t: string) => void }) {
  const q = useMp<ShiftMoney>(`shifts/${shift.id}/entries`);
  const mm = useMp<MoneyMasters>(`money-masters?branch=${shift.branchId}`);
  // The shift screen may hold the tab, so a close blocker can open the voucher that holds a draft.
  const [own, setOwn] = useState("mop");
  const tab = shown ?? own;
  const setTab = setShown ?? setOwn;
  const [preview, setPreview] = useState(false);
  const drafts = useMpDrafts();
  return (
    <MpDraftContext.Provider value={drafts}>
    <Card className="space-y-3 p-3" data-shift-money>
      <div className="flex items-center justify-between"><h2 className="font-medium">Shift money</h2>
        <Button variant="outline" size="sm" onClick={() => setPreview(!preview)}>{preview ? "Hide posting preview" : "Posting preview"}</Button></div>
      <Loaded query={q}>
        {(d) => (
          <div className="space-y-3">
            <div className="grid gap-2 text-sm sm:grid-cols-3 lg:grid-cols-5" data-money-summary>
              {SUMMARY.map(([k, l]) => <div key={k}><span className="text-muted-foreground">{l}: </span><b className="tabular-nums">₹{d.money[k]}</b></div>)}
            </div>
            <div className="flex flex-wrap gap-1" role="tablist">
              {ENTRY_TABS.map(([k, l]) => <Button key={k} role="tab" aria-selected={tab === k} size="sm" variant={tab === k ? "primary" : "outline"} onClick={() => setTab(k)}>{l} · ₹{d.totals[k]}</Button>)}
            </div>
            {edit && mm.data && <EntryForm key={tab} kind={tab} shift={shift} money={d} masters={mm.data} />}
            <EntryList kind={tab} shiftId={shift.id} entries={d.entries.filter((e) => e.kind === tab)} edit={edit} />
          </div>
        )}
      </Loaded>
      {preview && <PostingPreview shiftId={shift.id} />}
    </Card>
    </MpDraftContext.Provider>
  );
}

function EntryForm({ kind, shift, money, masters }: { kind: string; shift: MpShift; money: ShiftMoney; masters: MoneyMasters }) {
  const { call, refresh } = useMpCall();
  // MP-01: the typed entry is a draft of the shift: it survives switching tab or tanker and holds the close.
  const { f, set: setF, submit, retry, confirm, fail, discard, pending } = useDraft(`${shift.id}|entry|${kind}`, ENTRY_TABS.find(([k]) => k === kind)?.[1] ?? kind, { amount: "", mopId: "", cardNo: "", cardName: "", vehicleNo: "",
    itemId: shift.rates[0]?.itemId ?? "", rateType: "day", rate: "", qty: "", category: money.categoriesFor[kind]?.[0] ?? "", partyId: "", expenseItemId: "", sourceEntryId: "",
    deliveryLineId: "", challan: "", remarks: "" });
  const set = (p: Record<string, string>) => setF({ ...f, ...p });
  const cats = money.categoriesFor[kind];
  const people = useMp<{ options: { id: string; name: string }[] }>(`people?branch=${shift.branchId}&role=${f.category}`, !!cats && f.category !== "" && f.category !== "mode");
  // MP-07: one logical Add is one request key, reused by a retry of the same entry; the answer clears
  // only what the server confirmed, on what the shift's store holds now (typing since stays).
  const add = useMutation({ mutationFn: ({ sent, at }: { sent: Record<string, string>; at: MpAttempt }) => call(`shifts/${shift.id}/entries`, "POST", { kind, ...sent }, { "Idempotency-Key": at.key }),
    onSuccess: (_r, { sent, at }) => { toast.success("Entry added."); refresh(); confirm(at, sent, { amount: "", qty: "", vehicleNo: "", cardNo: kind === "net_loading" ? "" : sent.cardNo, challan: "", remarks: "", partyId: "" }); },
    onError: (e, { at }) => fail(at, e) });
  const fe = fieldErrors(add.error);
  const fuel = kind === "fleet_customer" || kind === "fleet_own" || kind === "apna";
  const needMop = kind === "mop" || kind === "credit_receipt" || kind === "payment" || kind === "net_loading";
  const mops = masters.mops.filter((m) => m.active && (kind === "mop" ? m.kind !== "allocation" || m.source === "cash_loading" : kind === "credit_receipt" ? m.receipt : kind === "payment" ? m.payment : m.kind !== "allocation" && m.kind !== "adjustment"));
  const cards = masters.fleetCards.filter((c) => c.active && (kind === "fleet_own" ? c.own : !c.own));
  const fields = Object.keys(f);
  return (
    <div className="space-y-2 rounded-md border p-2" data-entry-form={kind}>
      {add.error && formError(add.error, fields) && <Alert tone="error" title="Not added">{formError(add.error, fields)}</Alert>}
      <div className="grid gap-2 sm:grid-cols-3 lg:grid-cols-6">
        {needMop && <Field label="Transaction Mode" htmlFor="ef-mop" error={fe.mopId}>
          <Select id="ef-mop" value={f.mopId} onChange={(e) => set({ mopId: e.target.value })}><option value="">Choose…</option>{mops.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}</Select></Field>}
        {(kind === "fleet_customer" || kind === "fleet_own" || kind === "net_loading") && (<>
          <Field label="Card No." htmlFor="ef-card" error={fe.cardNo}>
            <Input id="ef-card" list="ef-cards" value={f.cardNo} onChange={(e) => { const c = cards.find((x) => x.cardNo === e.target.value.toUpperCase()); set({ cardNo: e.target.value, cardName: c?.cardName ?? f.cardName }); }} />
            <datalist id="ef-cards">{cards.map((c) => <option key={c.id} value={c.cardNo}>{c.cardName}</option>)}</datalist></Field>
          <Field label="Card Name" htmlFor="ef-cname" error={fe.cardName}><Input id="ef-cname" value={f.cardName} onChange={(e) => set({ cardName: e.target.value })} /></Field>
        </>)}
        {kind === "apna" && <Field label="Own card line" htmlFor="ef-src" error={fe.sourceEntryId}>
          <Select id="ef-src" value={f.sourceEntryId} onChange={(e) => set({ sourceEntryId: e.target.value })}><option value="">Choose…</option>
            {money.entries.filter((e) => e.kind === "fleet_own" && e.status === "active").map((e) => <option key={e.id} value={e.id}>{e.cardNo} · {e.vehicleNo} · ₹{e.amount} (₹{e.reconciled} done)</option>)}</Select></Field>}
        {fuel && (<>
          <Field label="Vehicle No." htmlFor="ef-veh" error={fe.vehicleNo}><Input id="ef-veh" value={f.vehicleNo} onChange={(e) => set({ vehicleNo: e.target.value })} /></Field>
          <Field label="Product" htmlFor="ef-item" error={fe.itemId}><Select id="ef-item" value={f.itemId} onChange={(e) => set({ itemId: e.target.value })}>{shift.rates.map((r) => <option key={r.itemId} value={r.itemId}>{r.item} (₹{r.rate})</option>)}</Select></Field>
          <Field label="Rate Type" htmlFor="ef-rt" error={fe.rateType}><Select id="ef-rt" value={f.rateType} onChange={(e) => set({ rateType: e.target.value })}>{RATE_TYPES.map(([k, l]) => <option key={k} value={k}>{l}</option>)}</Select></Field>
          {f.rateType === "manual" && <Field label="Rate" htmlFor="ef-rate"><Input id="ef-rate" inputMode="decimal" value={f.rate} onChange={(e) => set({ rate: e.target.value })} /></Field>}
          <Field label="Quantity" htmlFor="ef-qty" error={fe.qty}><Input id="ef-qty" inputMode="decimal" value={f.qty} onChange={(e) => set({ qty: e.target.value })} /></Field>
        </>)}
        {cats && <Field label="Category Type" htmlFor="ef-cat" error={fe.category}>
          <Select id="ef-cat" value={f.category} onChange={(e) => set({ category: e.target.value, partyId: "" })}>{cats.map((c) => <option key={c} value={c}>{money.categories[c]}</option>)}</Select></Field>}
        {cats && <Field label="Particular" htmlFor="ef-party" error={fe.partyId}>
          <Select id="ef-party" value={f.partyId} onChange={(e) => set({ partyId: e.target.value })}><option value="">Choose…</option>
            {(f.category === "mode" ? masters.mops.filter((m) => m.active && m.kind !== "allocation").map((m) => ({ id: m.id, name: m.name })) : people.data?.options ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</Select></Field>}
        {kind === "expense" && <Field label="Expense Head / Particular" htmlFor="ef-exp" error={fe.expenseItemId}>
          <Select id="ef-exp" value={f.expenseItemId} onChange={(e) => set({ expenseItemId: e.target.value })}><option value="">Choose…</option>
            {masters.expenseItems.filter((x) => x.active).map((x) => <option key={x.id} value={x.id}>{x.head} / {x.particular}</option>)}</Select></Field>}
        <Field label={fuel ? "Amount (or quantity)" : "Amount"} htmlFor="ef-amt" error={fe.amount}><Input id="ef-amt" inputMode="decimal" value={f.amount} onChange={(e) => set({ amount: e.target.value })} /></Field>
        {(kind === "fleet_customer" || kind === "fleet_own") && (<>
          <Field label="Net Sale settled (optional)" htmlFor="ef-del" error={fe.deliveryLineId}>
            <Select id="ef-del" value={f.deliveryLineId} onChange={(e) => set({ deliveryLineId: e.target.value })}><option value="">None</option>
              {money.deliveries.map((l) => <option key={l.id} value={l.id}>{l.unit} · {l.vehicleNo} · {l.particular} · ₹{l.billedAmount}</option>)}</Select></Field>
          <Field label="Challan No." htmlFor="ef-ch" error={fe.challan}><Input id="ef-ch" value={f.challan} onChange={(e) => set({ challan: e.target.value })} /></Field>
        </>)}
        <Field label="Remarks" htmlFor="ef-rem" error={fe.remarks}><Input id="ef-rem" value={f.remarks} onChange={(e) => set({ remarks: e.target.value })} /></Field>
      </div>
      <SubmitBar pending={pending} what="entry" onAdd={() => { const at = submit(f); if (at) add.mutate({ sent: f, at }); }} onRetry={() => { const p = pending; const at = retry(); if (p && at) add.mutate({ sent: p.sent, at }); }} onDiscard={discard} />
    </div>
  );
}

function EntryList({ kind, shiftId, entries, edit }: { kind: string; shiftId: string; entries: Entry[]; edit: boolean }) {
  const { call, read } = useMpCall();
  const [reason, setReason] = useState<Record<string, string>>({});
  // MP-07, MP-09, MP-10: one guarded cancel per entry; an unknown answer keeps holding the close.
  const cancel = useGuardedCancel(shiftId, "Entry cancel", "entry", (id, why) => call(`entries/${id}/cancel`, "POST", { reason: why }),
    (id) => read<{ entries: Entry[] }>(`shifts/${shiftId}/entries`).then((r) => r.entries.find((x) => x.id === id)?.status));
  if (entries.length === 0) return <p className="text-sm text-muted-foreground">No {ENTRY_TABS.find(([k]) => k === kind)?.[1]} entries yet.</p>;
  return (
    <Table data-entries={kind}>
      <THead><tr><TH>Mode / Card</TH><TH>Vehicle / Product</TH><TH>Particular</TH><TH>Qty</TH><TH>Rate</TH><TH>Amount</TH><TH>Remarks</TH><TH>Status</TH><TH /></tr></THead>
      <tbody>
        {entries.map((e) => (
          <TR key={e.id} className={e.status === "cancelled" ? "opacity-60" : undefined}>
            <TD>{e.mop ?? [e.cardNo, e.cardName].filter(Boolean).join(" · ")}</TD>
            <TD>{[e.vehicleNo, e.item].filter(Boolean).join(" · ")}</TD>
            <TD>{e.particular ?? e.expenseHead ?? ""}</TD>
            <TD className="text-right tabular-nums">{e.qty ?? ""}</TD><TD className="text-right tabular-nums">{e.rate ?? ""}</TD>
            <TD className="text-right tabular-nums">{e.amount}</TD><TD>{e.cancelReason ?? e.remarks ?? ""}</TD>
            <TD><Badge tone={e.status === "active" ? "success" : "neutral"}>{e.status}</Badge></TD>
            <TD>{edit && e.status === "active" && <div className="flex gap-1">
              <Input aria-label={`Reason to cancel ${e.id}`} className="w-32" placeholder="Reason" value={reason[e.id] ?? ""} onChange={(x) => setReason({ ...reason, [e.id]: x.target.value })} />
              {cancel.state(e.id) === null && <Button size="sm" variant="ghost" onClick={() => cancel.start(e.id, reason[e.id] ?? "")}>Cancel</Button>}
              <CancelState state={cancel.state(e.id)} onCheck={() => void cancel.check(e.id)} /></div>}
              {!(edit && e.status === "active") && <CancelState state={cancel.state(e.id)} onCheck={() => void cancel.check(e.id)} />}</TD>
          </TR>
        ))}
      </tbody>
    </Table>
  );
}

type Voucher = { kind: string; what: string; qty?: string; amount: string; lines: { account: string; debit?: string; credit?: string; narration: string }[]; missing: string[] };

function PostingPreview({ shiftId }: { shiftId: string }) {
  const q = useMp<{ vouchers: Voucher[] }>(`shifts/${shiftId}/posting-preview`);
  return (
    <Loaded query={q}>
      {(d) => (
        <div className="space-y-2" data-posting-preview>
          <p className="text-sm text-muted-foreground">What this shift posts when it closes. Nothing is posted yet.</p>
          {d.vouchers.length === 0 && <p className="text-sm">Nothing to post yet.</p>}
          {d.vouchers.map((v, i) => (
            <div key={i} className="rounded-md border p-2 text-sm" data-voucher={v.kind}>
              <div className="flex flex-wrap items-center gap-2"><Badge tone="neutral">{v.kind.replace("_", " ")}</Badge><b>{v.what}</b>{v.qty && <span>{v.qty} L</span>}<span className="tabular-nums">₹{v.amount}</span>
                {v.missing.length > 0 && <Badge tone="warning">Set first: {v.missing.join(", ")}</Badge>}</div>
              <Table><tbody>{v.lines.map((l, j) => <TR key={j}><TD>{l.account}</TD><TD className="text-right tabular-nums">{l.debit ?? ""}</TD><TD className="text-right tabular-nums">{l.credit ?? ""}</TD><TD>{l.narration}</TD></TR>)}</tbody></Table>
            </div>
          ))}
        </div>
      )}
    </Loaded>
  );
}

// Stage 4: the shift's Final Reconciliation, close and Shift Correction Mode.

type Recon = { blockers: string[]; missing: string[]; unaccounted: string; money: Record<string, string>; totals: Record<string, string>;
  postings: { round: number; kind: string; docNo: string | null; what: string; amount: string | null; reversedAt: string | null }[];
  corrections: { round: number; reason: string; by: string | null; at: string; reclosedAt: string | null }[]; version?: number };

export function MpShiftClose({ shift, blocked = null, held = [], onOpen }: { shift: MpShift; blocked?: string | null; held?: { key: string; label: string; what: string }[]; onOpen?: (key: string) => void }) {
  const { perms } = useCompany();
  const q = useMp<Recon>(`shifts/${shift.id}/reconciliation`);
  const { call, refresh } = useMpCall();
  const [reason, setReason] = useState("");
  const { read, put } = useMpCall();
  // MP-10, MP-13: a close whose answer is lost is read back from this shift; only its status says
  // closed. From the press until its answer or read-back, the close is held in a store kept by shift
  // outside this panel, so leaving for Tanker Detail and coming back, or a second view of this shift,
  // still holds it; the answer, whenever it comes, settles it for every view. Only the latest attempt
  // settles it. It is never called Not closed while unknown.
  const cs = useMpClose(shift.id);
  const closeState = cs.hold;
  const closeNote = cs.note;
  // MP-17: whatever the read-back or the answer shows is put into the shift's cache at once, and the
  // close stays held (confirming) until this screen shows that revision and its reconciliation agrees,
  // so a slow or failed refresh never leaves the older, open revision closable or called Ready.
  const adopt = (now: MpShift, note: string | null) => {
    put(`shifts/${shift.id}`, now);
    setClose(shift.id, { hold: "confirming", note, verified: { status: now.status, version: now.version } });
    refresh();
  };
  const settleClose = async (from: string, attempt: number) => {
    setClose(shift.id, { hold: "checking" });
    try {
      const now = await read<MpShift>(`shifts/${shift.id}`);
      if (now.id !== shift.id) throw new Error("another shift");
      if (readClose(shift.id).attempt !== attempt) return;
      if (now.status === "closed") { toast.success(`The shift was ${from === "correction" ? "reclosed" : "closed"}; nothing more to do.`); adopt(now, null); }
      else if (now.status === from) adopt(now, `Not closed: the shift is still ${from === "correction" ? "in correction" : "open"}. Close it again when ready.`);
      else adopt(now, `The shift is ${now.status} now; check it before closing again.`);
    } catch { if (readClose(shift.id).attempt === attempt) setClose(shift.id, { hold: "unknown" }); }
  };
  // A closed answer says closed but not the revision: read the shift back, and hold until it is shown.
  const confirmClosed = async (attempt: number) => {
    setClose(shift.id, { hold: "confirming", verified: { status: "closed", version: null } });
    try {
      const now = await read<MpShift>(`shifts/${shift.id}`);
      if (now.id === shift.id && readClose(shift.id).attempt === attempt) adopt(now, null);
    } catch { refresh(); }
  };
  // The hold ends in the shift screen (useMpCloseRelease), which is shown on every tab; the Close button
  // and Ready also wait for the reconciliation of the same revision (MP-08).
  const close = useMutation({ mutationFn: (v: { version: number; from: string; attempt: number }) => call<{ posted: string[] }>(`shifts/${shift.id}/close`, "POST", { version: v.version }),
    onMutate: (v) => setClose(shift.id, { hold: "sending", note: null, attempt: v.attempt }),
    onSuccess: (r, v) => { toast.success(`Shift closed; ${r.posted.length} documents posted.`); if (readClose(shift.id).attempt === v.attempt) void confirmClosed(v.attempt); else refresh(); },
    onError: (e, v) => { if (readClose(shift.id).attempt !== v.attempt) return; if (unconfirmedError(e)) void settleClose(v.from, v.attempt); else { setClose(shift.id, { hold: null, note: `Not closed: ${errorMessage(e)}` }); refresh(); } } });
  const closeBlocked = closeState === "sending" ? "The close is on its way; wait for its answer."
    : closeState === "checking" ? "Checking whether the last close went through…"
    : closeState === "unknown" ? "Close status unknown: the last close got no answer and the shift could not be read back. Use Check status."
    : closeState === "confirming" ? "The close has an answer; the screen is showing the shift as the server has it now." : null;
  const holdClose = blocked ?? closeBlocked;
  const reopen = useMutation({ mutationFn: () => call(`shifts/${shift.id}/reopen`, "POST", { reason }), onSuccess: () => { toast.success("Shift opened for correction."); setReason(""); refresh(); } });
  const approve = can(perms, "mpump.shift", "APPROVE", shift.branchId); // MP-23: at the shift's branch
  const open = shift.status === "open" || shift.status === "correction";
  // MP-08: when the reconciliation and the shift answer different revisions, read both again.
  const reconVersion = q.data?.version;
  useEffect(() => {
    if (reconVersion === undefined || reconVersion === shift.version) return;
    const t = setTimeout(() => refresh(), q.dataUpdatedAt && Date.now() - q.dataUpdatedAt < 200 ? 1000 : 0);
    return () => clearTimeout(t);
  }, [reconVersion, shift.version, q.dataUpdatedAt]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <Card className="space-y-3 p-3" data-final-reconciliation>
      <h2 className="font-medium">Shift Final Reconciliation</h2>
      <Loaded query={q}>
        {(d) => (
          <div className="space-y-3">
            <div className="grid gap-2 text-sm sm:grid-cols-3">
              <div><span className="text-muted-foreground">Not yet accounted for: </span><b className="tabular-nums">₹{d.unaccounted}</b></div>
              <div><span className="text-muted-foreground">Collection Total: </span><b className="tabular-nums">₹{d.money.collection}</b></div>
              <div><span className="text-muted-foreground">Shift Grand Total: </span><b className="tabular-nums">₹{d.money.grandTotal}</b></div>
            </div>
            {open && (d.blockers.length > 0
              ? <Alert tone="info" title="Before the shift closes"><ul className="list-disc pl-4">{d.blockers.map((b) => <li key={b}>{b}</li>)}</ul></Alert>
              // MP-10: Ready only when nothing holds the close and the figures are this revision's.
              : holdClose === null && d.version === shift.version && <Alert tone="success" title="Ready to close">Every tanker is reconciled and every rupee is accounted for.</Alert>)}
            {closeNote && <Alert tone="info" title="Close" data-close-note="">{closeNote}</Alert>}
            {/* MP-01: no close while anything typed on this shift is unsaved, saving or stale. */}
            {open && holdClose && <p className="text-xs text-muted-foreground" data-close-blocked="">{holdClose}</p>}
            {open && closeState === "unknown" && <Button size="sm" variant="outline" data-check-close="" onClick={() => void settleClose(shift.status, readClose(shift.id).attempt)}>Check status</Button>}
            {/* MP-06: each draft that holds the close opens its own tanker and tab, or money voucher. */}
            {open && onOpen && held.some((h) => !h.key.includes("|cancel|")) && <div className="flex flex-wrap gap-1" data-close-drafts="">
              {held.filter((h) => !h.key.includes("|cancel|")).map((h) => <Button key={h.key} size="sm" variant="outline" onClick={() => onOpen(h.key)}>Open {h.label}</Button>)}</div>}
            {/* MP-08: the figures shown and the shift must be one revision; a close names that revision. */}
            {open && d.version !== shift.version && <p className="text-xs text-muted-foreground" data-recon-revision="">The reconciliation is from another revision of this shift; it is being read again.</p>}
            {open && approve && <Button disabled={d.blockers.length > 0 || holdClose !== null || d.version !== shift.version} title={holdClose ?? undefined} loading={closeState === "sending" || closeState === "checking"}
              onClick={() => { if (holdClose === null && d.blockers.length === 0 && d.version === shift.version && readClose(shift.id).hold === null) close.mutate({ version: d.version, from: shift.status, attempt: readClose(shift.id).attempt + 1 }); }}>{shift.status === "correction" ? "Reclose shift" : "Close shift"}</Button>}
            {shift.status === "closed" && approve && (
              <div className="space-y-2 rounded-md border p-2" data-shift-correction>
                <p className="text-sm text-muted-foreground">Correction opens the shift again and keeps what it posted: the same invoices and journal stand, and the reclose corrects them in place where this build can. The day must be open or in correction.</p>
                {reopen.error && <Alert tone="error" title="Not opened">{errorMessage(reopen.error)}</Alert>}
                <Field label="Reason for the correction" htmlFor="shift-reason"><Input id="shift-reason" value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
                <Button size="sm" variant="outline" loading={reopen.isPending} onClick={() => reopen.mutate()}>Open for correction</Button>
              </div>
            )}
            {d.postings.length > 0 && (
              <Table data-postings>
                <THead><tr><TH>Round</TH><TH>Document</TH><TH>What</TH><TH>Amount</TH><TH>State</TH></tr></THead>
                <tbody>{d.postings.map((p, i) => (
                  <TR key={i}><TD>{p.round}</TD><TD>{p.docNo ?? p.kind}</TD><TD>{p.what}</TD><TD className="text-right tabular-nums">{p.amount ?? ""}</TD>
                    <TD><Badge tone={p.reversedAt ? "neutral" : "success"}>{p.reversedAt ? "Reversed" : "Posted"}</Badge></TD></TR>
                ))}</tbody>
              </Table>
            )}
            {d.corrections.length > 0 && <div className="text-sm" data-corrections>{d.corrections.map((c) => <p key={c.round}>Correction round {c.round}: {c.reason}{c.by ? ` (${c.by})` : ""}{c.reclosedAt ? ", reclosed" : ", open"}</p>)}</div>}
          </div>
        )}
      </Loaded>
    </Card>
  );
}

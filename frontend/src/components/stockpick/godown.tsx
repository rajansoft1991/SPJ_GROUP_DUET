"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Boxes, Truck, Warehouse } from "lucide-react";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import type { Customer } from "@/lib/sales";
import { Button, buttonClass } from "@/components/ui/button";
import { can } from "@/lib/permissions";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { fieldErrors } from "@/components/admin/shared";
import { Lookup } from "@/components/documents/shared";
import { StockPicker, type Picked } from "./stock-picker";

/*
 * Duet D2.5 screens on Cursor's verified routes (docs/DUET_UAT_CONTRACT.md, #122):
 *   - Delivery challans (DC): create, approve, cancel; approval moves stock, a linked invoice does
 *     not move it again, and billing hold and stock are checked by the server.
 *   - Godown transfers (GT): two godowns of one branch; the branch quantity stays the same.
 *   - Godown stock: the branch total by godown, with what no move has placed yet.
 * These screens decide nothing about stock or numbering; they show what the server answers.
 */

type Godown = { id: string; branchId: string; code: string; name: string; active: boolean };
type Line = { itemId: string; label: string; quantity: string; godownId: string; manufacturerId: string | null; packId: string | null };
const ddmmyyyy = (d: string) => d.split("-").reverse().join("/");
const today = () => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());

function useGodowns(branch: string) {
  const { companyId } = useCompany();
  return useQuery({
    queryKey: ["godowns", companyId, branch],
    queryFn: ({ signal }) => api<{ godowns: Godown[] }>(`/c/${companyId}/places/godowns?branch=${branch}`, { signal }),
    enabled: !!branch,
  });
}

function BranchField({ value, onChange, id }: { value: string; onChange: (v: string) => void; id: string }) {
  const { company } = useCompany();
  return (
    <Field label="Branch" htmlFor={id}>
      <Select id={id} value={value} onChange={(e) => onChange(e.target.value)}>
        {company.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
      </Select>
    </Field>
  );
}

function LinesTable({ lines, godowns, onChange }: { lines: Line[]; godowns?: Godown[]; onChange: (l: Line[]) => void }) {
  if (lines.length === 0) return <p className="text-sm text-muted-foreground">No line yet. Pick from stock.</p>;
  return (
    <Table>
      <THead><tr><TH>Item</TH><TH className="text-right">Quantity</TH>{godowns && <TH>Godown</TH>}<TH /></tr></THead>
      <tbody>
        {lines.map((l, i) => (
          <TR key={l.itemId + i} data-line={l.label}>
            <TD>{l.label}</TD>
            <TD className="text-right tabular-nums">{l.quantity}</TD>
            {godowns && (
              <TD>
                <Select aria-label={`Godown of ${l.label}`} value={l.godownId} onChange={(e) => onChange(lines.map((x, j) => (j === i ? { ...x, godownId: e.target.value } : x)))}>
                  <option value="">Not placed</option>
                  {godowns.filter((g) => g.active).map((g) => <option key={g.id} value={g.id}>{g.code} · {g.name}</option>)}
                </Select>
              </TD>
            )}
            <TD><Button variant="ghost" size="sm" onClick={() => onChange(lines.filter((_, j) => j !== i))}>Remove</Button></TD>
          </TR>
        ))}
      </tbody>
    </Table>
  );
}

// ---------- Delivery challans ----------

type Challan = { id: string; status: string; number: string | null; version: number; branchId: string; customerId: string; customerName?: string; challanDate: string };

export function DeliveryChallansView({ fresh = false }: { fresh?: boolean }) {
  const { company, companyId, branchId: working, href, perms } = useCompany();
  const router = useRouter();
  const qc = useQueryClient();
  const list = useQuery({ queryKey: ["challans", companyId], queryFn: ({ signal }) => api<{ challans: Challan[] }>(`/c/${companyId}/sales/delivery-challans`, { signal }) });
  const [branch, setBranch] = useState(working ?? company.branches[0]?.id ?? "");
  const godowns = useGodowns(branch);
  const [customer, setCustomer] = useState<Customer | null>(null);
  const [date, setDate] = useState(today());
  const [lines, setLines] = useState<Line[]>([]);
  const [picking, setPicking] = useState(false);
  const [key, setKey] = useState(() => crypto.randomUUID());
  const names = new Map<string, string>(customer ? [[customer.id, customer.name]] : []);
  const refresh = () => qc.invalidateQueries({ queryKey: ["challans", companyId] });
  const create = useMutation({
    mutationFn: () => api<{ id: string }>(`/c/${companyId}/sales/delivery-challans`, { method: "POST", headers: { "Idempotency-Key": key },
      body: { branchId: branch, customerId: customer?.id, challanDate: date, lines: lines.map((l) => ({ itemId: l.itemId, quantity: l.quantity, godownId: l.godownId || null, manufacturerId: l.manufacturerId, packId: l.packId })) } }),
    onSuccess: () => { toast.success("Delivery challan saved as a draft."); setLines([]); setKey(crypto.randomUUID()); refresh(); if (fresh) router.push(href("sales/delivery-challans")); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const act = useMutation({
    mutationFn: ({ c, what }: { c: Challan; what: "approve" | "cancel" }) => api(`/c/${companyId}/sales/delivery-challans/${c.id}/${what}`, { method: "POST", body: what === "approve" ? { version: c.version } : {} }),
    onSuccess: (_, v) => { toast.success(v.what === "approve" ? "Challan approved; the goods left stock." : "Challan cancelled."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(create.error);
  const branchName = (id: string) => company.branches.find((b) => b.id === id)?.name ?? id;
  const onPick = (p: Picked) => {
    setLines([...lines, { itemId: p.row.itemId, label: `${p.row.itemCode} · ${p.row.itemName}${p.note ? ` (${p.note})` : ""}`, quantity: p.quantity, godownId: p.godownId ?? "", manufacturerId: p.manufacturerId, packId: p.packId }]);
    setPicking(false);
  };
  return (
    <div className="space-y-4">
      <PageHeader title={fresh ? "New delivery challan" : "Delivery challans"} description="Goods sent to a customer before the bill. Approval moves the stock; the invoice made from the challan later does not move it again." />
      <Card className="grid gap-3 p-4 sm:grid-cols-3">
        <BranchField id="dc-branch" value={branch} onChange={(v) => { setBranch(v); setLines([]); }} />
        <Field label="Customer" htmlFor="dc-customer" error={fe.customerId}>
          <Lookup<Customer> module="sales" id="dc-customer" placeholder="Search by name, code or GSTIN…" path={(q) => `invoices/customers?q=${encodeURIComponent(q)}`}
            onPick={(c) => setCustomer(c)} render={(c) => <div className="font-medium">{c.name}</div>} value={customer?.name ?? ""} />
        </Field>
        <Field label="Challan date" htmlFor="dc-date" error={fe.challanDate}><Input id="dc-date" type="date" max={today()} value={date} onChange={(e) => setDate(e.target.value)} /></Field>
        <div className="sm:col-span-3 space-y-2">
          <div className="flex justify-between"><span className="text-sm font-medium">Lines</span>
            <Button type="button" variant="outline" size="sm" disabled={!branch} onClick={() => setPicking(true)}><Boxes />Pick from stock</Button></div>
          <LinesTable lines={lines} godowns={godowns.data?.godowns} onChange={setLines} />
          {fe.lines && <p className="text-sm text-destructive">{fe.lines}</p>}
        </div>
        {create.error && !Object.keys(fe).length && <Alert tone="error" className="sm:col-span-3">{errorMessage(create.error)}</Alert>}
        <div className="sm:col-span-3"><Button loading={create.isPending} disabled={!customer || lines.length === 0} onClick={() => create.mutate()}>Save challan</Button></div>
      </Card>
      {picking && <StockPicker branchId={branch} asOf={date} purpose="sale" onPick={onPick} onClose={() => setPicking(false)} />}
      {!fresh && <Card className="overflow-x-auto">
        {(list.data?.challans ?? []).length === 0 ? (
          <EmptyState icon={<Truck />} title="No delivery challan yet">Saved challans show here.</EmptyState>
        ) : (
          <Table>
            <THead><tr><TH>Number</TH><TH>Date</TH><TH>Branch</TH><TH>Customer</TH><TH>Status</TH><TH /></tr></THead>
            <tbody>
              {(list.data?.challans ?? []).map((c) => (
                <TR key={c.id} data-challan={c.number ?? c.id}>
                  <TD className="font-mono">{c.number ?? "Draft"}</TD><TD>{ddmmyyyy(c.challanDate)}</TD><TD>{branchName(c.branchId)}</TD>
                  <TD>{c.customerName || names.get(c.customerId) || "Customer on the challan"}</TD>
                  <TD><Badge tone={c.status === "posted" ? "success" : c.status === "cancelled" ? "neutral" : "warning"}>{c.status === "posted" ? "Approved" : c.status === "cancelled" ? "Cancelled" : "Draft"}</Badge></TD>
                  <TD>
                    {c.status === "draft" && <Button variant="ghost" size="sm" onClick={() => act.mutate({ c, what: "approve" })}>Approve</Button>}
                    {c.status === "posted" && can(perms, "sales.invoice", "CREATE", c.branchId) && (
                      <Link className={buttonClass("outline", "sm")} href={href(`sales/invoices/new?challan=${c.id}`)}>Create invoice</Link>
                    )}
                    {c.status === "posted" && <Button variant="ghost" size="sm" onClick={() => act.mutate({ c, what: "cancel" })}>Cancel</Button>}
                  </TD>
                </TR>
              ))}
            </tbody>
          </Table>
        )}
      </Card>}
    </div>
  );
}

// ---------- Godown transfers ----------

type GodownTransfer = { id: string; status: string; number: string | null; version: number; branchId: string; fromGodownId: string; toGodownId: string; date: string };

export function GodownTransfersView({ fresh = false }: { fresh?: boolean }) {
  const { company, companyId, branchId: working, href } = useCompany();
  const router = useRouter();
  const qc = useQueryClient();
  const [branch, setBranch] = useState(working ?? company.branches[0]?.id ?? "");
  const godowns = useGodowns(branch);
  const list = useQuery({ queryKey: ["godown-transfers", companyId], queryFn: ({ signal }) => api<{ transfers: GodownTransfer[] }>(`/c/${companyId}/inventory/godown-transfers`, { signal }) });
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [date, setDate] = useState(today());
  const [lines, setLines] = useState<Line[]>([]);
  const [picking, setPicking] = useState(false);
  const [key, setKey] = useState(() => crypto.randomUUID());
  const refresh = () => { qc.invalidateQueries({ queryKey: ["godown-transfers", companyId] }); qc.invalidateQueries({ queryKey: ["godown-stock", companyId] }); };
  const create = useMutation({
    mutationFn: () => api(`/c/${companyId}/inventory/godown-transfers`, { method: "POST", headers: { "Idempotency-Key": key },
      body: { branchId: branch, date, fromGodownId: from, toGodownId: to, lines: lines.map((l) => ({ itemId: l.itemId, quantity: l.quantity, manufacturerId: l.manufacturerId, packId: l.packId })) } }),
    onSuccess: () => { toast.success("Godown transfer saved as a draft."); setLines([]); setKey(crypto.randomUUID()); refresh(); if (fresh) router.push(href("inventory/godown-transfers")); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const approve = useMutation({
    mutationFn: (t: GodownTransfer) => api(`/c/${companyId}/inventory/godown-transfers/${t.id}/approve`, { method: "POST", body: { version: t.version } }),
    onSuccess: () => { toast.success("Godown transfer approved."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(create.error);
  const gname = (id: string) => (godowns.data?.godowns ?? []).find((g) => g.id === id)?.code ?? "Godown";
  const active = (godowns.data?.godowns ?? []).filter((g) => g.active);
  return (
    <div className="space-y-4">
      <PageHeader title={fresh ? "New godown transfer" : "Godown transfers"} description="Move goods between two godowns of one branch. The branch's total stays the same." />
      <Card className="grid gap-3 p-4 sm:grid-cols-4">
        <BranchField id="gt-branch" value={branch} onChange={(v) => { setBranch(v); setFrom(""); setTo(""); setLines([]); }} />
        <Field label="From godown" htmlFor="gt-from" error={fe.fromGodownId}>
          <Select id="gt-from" value={from} onChange={(e) => setFrom(e.target.value)}><option value="">Choose</option>{active.map((g) => <option key={g.id} value={g.id}>{g.code} · {g.name}</option>)}</Select>
        </Field>
        <Field label="To godown" htmlFor="gt-to" error={fe.toGodownId}>
          <Select id="gt-to" value={to} onChange={(e) => setTo(e.target.value)}><option value="">Choose</option>{active.filter((g) => g.id !== from).map((g) => <option key={g.id} value={g.id}>{g.code} · {g.name}</option>)}</Select>
        </Field>
        <Field label="Date" htmlFor="gt-date" error={fe.date}><Input id="gt-date" type="date" max={today()} value={date} onChange={(e) => setDate(e.target.value)} /></Field>
        {godowns.isSuccess && active.length < 2 && <Alert tone="info" className="sm:col-span-4">This branch needs two active godowns. Add them under Inventory › Godowns.</Alert>}
        <div className="sm:col-span-4 space-y-2">
          <div className="flex justify-between"><span className="text-sm font-medium">Lines</span>
            <Button type="button" variant="outline" size="sm" disabled={!branch} onClick={() => setPicking(true)}><Boxes />Pick from stock</Button></div>
          <LinesTable lines={lines} onChange={setLines} />
        </div>
        {create.error && !Object.keys(fe).length && <Alert tone="error" className="sm:col-span-4">{errorMessage(create.error)}</Alert>}
        <div className="sm:col-span-4"><Button loading={create.isPending} disabled={!from || !to || lines.length === 0} onClick={() => create.mutate()}>Save transfer</Button></div>
      </Card>
      {picking && <StockPicker branchId={branch} asOf={date} purpose="transfer" godownId={from || undefined} onPick={(p) => { setLines([...lines, { itemId: p.row.itemId, label: `${p.row.itemCode} · ${p.row.itemName}${p.note ? ` (${p.note})` : ""}`, quantity: p.quantity, godownId: "", manufacturerId: p.manufacturerId, packId: p.packId }]); setPicking(false); }} onClose={() => setPicking(false)} />}
      {!fresh && <Card className="overflow-x-auto">
        {(list.data?.transfers ?? []).length === 0 ? (
          <EmptyState icon={<Warehouse />} title="No godown transfer yet">Saved transfers show here.</EmptyState>
        ) : (
          <Table>
            <THead><tr><TH>Number</TH><TH>Date</TH><TH>From</TH><TH>To</TH><TH>Status</TH><TH /></tr></THead>
            <tbody>
              {(list.data?.transfers ?? []).map((t) => (
                <TR key={t.id}><TD className="font-mono">{t.number ?? "Draft"}</TD><TD>{ddmmyyyy(t.date)}</TD><TD>{gname(t.fromGodownId)}</TD><TD>{gname(t.toGodownId)}</TD>
                  <TD><Badge tone={t.status === "posted" ? "success" : "warning"}>{t.status === "posted" ? "Approved" : "Draft"}</Badge></TD>
                  <TD>{t.status === "draft" && <Button variant="ghost" size="sm" onClick={() => approve.mutate(t)}>Approve</Button>}</TD></TR>
              ))}
            </tbody>
          </Table>
        )}
      </Card>}
    </div>
  );
}

// ---------- Godown stock ----------

type GodownStockRow = { itemId: string; itemCode: string; itemName: string; godownId: string | null; godownCode: string | null; quantity: string; unassigned: boolean };

export function GodownStockView() {
  const { company, companyId, branchId: working } = useCompany();
  const [branch, setBranch] = useState(working ?? company.branches[0]?.id ?? "");
  const [asOf, setAsOf] = useState(today());
  const q = useQuery({
    queryKey: ["godown-stock", companyId, branch, asOf],
    queryFn: ({ signal }) => api<{ branchId: string; asOf: string; rows: GodownStockRow[] }>(`/c/${companyId}/inventory/godown-stock?branch=${branch}&asOf=${asOf}`, { signal }),
    enabled: !!branch,
  });
  return (
    <div className="space-y-4">
      <PageHeader title="Godown stock" description="Each item's stock at the branch by godown. Stock that no move has placed in a godown shows as not placed." />
      <div className="flex flex-wrap items-end gap-3">
        <BranchField id="gs-branch" value={branch} onChange={setBranch} />
        <Field label="As on" htmlFor="gs-asof"><Input id="gs-asof" type="date" max={today()} value={asOf} onChange={(e) => setAsOf(e.target.value)} /></Field>
      </div>
      {q.isError && <Alert tone="error">{errorMessage(q.error)}</Alert>}
      <Card className="overflow-x-auto">
        {q.isSuccess && q.data.rows.length === 0 ? (
          <EmptyState icon={<Warehouse />} title="No stock at this branch">Nothing was in stock on this date.</EmptyState>
        ) : (
          <Table>
            <THead><tr><TH>Item</TH><TH>Godown</TH><TH className="text-right">Quantity</TH></tr></THead>
            <tbody>
              {(q.data?.rows ?? []).map((r) => (
                <TR key={r.itemId + (r.godownId ?? "none")} data-row={`${r.itemCode}/${r.godownCode ?? "none"}`}>
                  <TD>{r.itemCode} · {r.itemName}</TD>
                  <TD>{r.unassigned || !r.godownCode ? <Badge tone="neutral">Not placed</Badge> : r.godownCode}</TD>
                  <TD className="text-right tabular-nums">{r.quantity}</TD>
                </TR>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
    </div>
  );
}

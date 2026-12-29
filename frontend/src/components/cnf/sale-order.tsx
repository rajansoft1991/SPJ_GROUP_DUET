"use client";

import Link from "next/link";
import { useParams, useRouter, useSearchParams } from "next/navigation";
import { useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, ArrowUpDown, ChevronDown, Lock, X } from "lucide-react";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import { downloadFile } from "@/lib/documents";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { Dialog, DialogContent } from "@/components/ui/overlay";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { Loaded, fieldErrors } from "@/components/admin/shared";
import { can } from "@/lib/permissions";

/*
 * Warehouse Sale Order (Warehouse (CNF), local demo; Rajan's acceptance list, 29 Dec). Sale Order Records
 * is the entry point; a saved order opens with its Warehousing Details and Sale Order Products, and four
 * children: Gate Pass (with its Issue Charge and GP Info), Lift Certificate, Delivery Challan and
 * Reconciliation. A gate pass moves no stock; the lifting certificate takes the book stock out and the
 * packing slip (its own screen, as before) the physical stock; the delivery challan is the dispatch paper
 * and moves no stock. The screens show the server's checks and never decide them.
 */

type Party = { id: string; principalId: string; code: string; name: string; gstin: string | null; place: string | null; active: boolean; partyType: string;
  address: string | null; email: string | null; mobile: string | null; state: string | null; district: string | null; block: string | null; foArea: string | null };
type Choices = {
  branches: { id: string; code: string; name: string }[];
  principals: { id: string; code: string; name: string; active: boolean }[];
  godowns: { id: string; branchId: string; code: string; name: string; active: boolean; cashAccountId: string | null; cashAccount: string | null; creditAccountId: string | null; creditAccount: string | null }[];
  products: { id: string; principalId: string; code: string; name: string; bagKg: string | null; active: boolean }[];
  parties: Party[];
  transporters: { id: string; branchId: string; code: string; name: string; mobile: string | null; active: boolean }[];
  trucks: { id: string; branchId: string; transporterId: string; truckNo: string; active: boolean }[];
  gpRates: { id: string; godownId: string; productId: string; validFrom: string; rate: string }[];
};
type Transport = { source?: string; transporterId?: string; transporterName?: string; transporterMobile?: string; truckMode?: string; truckId?: string; truckNo?: string;
  driverName?: string; driverMobile?: string; receivedBy?: string; receiverMobile?: string };
type Line = { id: string; productId: string; product: string; productCode: string; bagKg: string | null; batchDate: string | null; godownId: string | null; godown: string | null;
  quantity: string; bags: number | null; issued: string; issuedBags: number; gatePasses: number };
type GatePass = { id: string; gpNo: string; docNo: string | null; gpDate: string; status: string; lineId: string | null; productId: string; product: string; bagKg: string | null;
  godownId: string; godown: string; quantity: string; bags: number | null; remarks: string | null; transport: Transport | null; truckNo: string; issueMode: string | null;
  issueDate: string | null; gpRate: string | null; gpAmount: string | null; mailReceipt: string | null; ewayReceipt: string | null; discount: string | null; totalReceipt: string | null;
  chargeRemarks: string | null; lifted: string; liftedBags: number; packed: string; dispatched: string; dispatchedBags: number; children: number };
type Lifting = { id: string; lcNo: string; docNo: string | null; lcDate: string; gatePassId: string; gpNo: string; gpDocNo: string | null; gpDate: string; product: string; bagKg: string | null;
  quantity: string; bags: number | null; remarks: string | null; transport: Transport | null; billed: boolean; cancelled: boolean; cancelReason: string | null };
type Challan = { id: string; dcNo: string; docNo: string; dcDate: string; gatePassId: string; gpNo: string; gpDocNo: string | null; gpDate: string; product: string; bagKg: string | null;
  quantity: string; bags: number | null; whPartyName: string; whPartyAddress: string | null; consigneeId: string; consigneeName: string; consigneeAddress: string | null;
  consignorId: string; consignorName: string; consignorAddress: string | null; remarks: string | null; transport: Transport | null; cancelled: boolean; cancelReason: string | null };
type Order = {
  id: string; refNo: string; receiptNo: string; receivedDate: string; branchId: string; status: string; closeReason: string | null; orderType: string; reconApplicable: boolean;
  orderNo: string; orderDate: string; invoiceNo: string | null; invoiceDate: string | null; principalId: string; principal: string; godownId: string | null; godownCode: string | null;
  godown: string | null; partyId: string; partyName: string; partyAddress: string | null; partyCode: string; partyActive: boolean; attachmentName: string | null;
  attachmentSize: number | null; quantity: string; updatedAtRaw: string | null; createdBy: string | null; createdAt: string | null; updatedBy: string | null; updatedAt: string | null;
  lines: Line[]; gatePasses: GatePass[]; liftings: Lifting[]; packingSlips: { id: string; psNo: string; gatePassId: string; quantity: string; bags: number | null; cancelled: boolean }[];
  challans: Challan[];
};
type Record_ = {
  id: string; refNo: string; receiptNo: string; receivedDate: string; status: string; orderType: string; reconApplicable: boolean; orderNo: string; orderDate: string;
  invoiceNo: string | null; invoiceDate: string | null; partyName: string; partyCode: string; godownCode: string | null; godown: string | null; principal: string; product: string | null;
  quantity: string; lines: number; createdBy: string | null; createdAt: string | null; updatedBy: string | null; updatedAt: string | null;
};

export const ORDER_TYPES: [string, string][] = [["manual_release", "Manual Release Order No."], ["delivery_order", "Delivery Order No."], ["stock_transfer", "Stock Transfer Order No."]];
const TYPE_LABEL = Object.fromEntries(ORDER_TYPES);
/** The observed default: Manual Release is not reconciled; Delivery and Stock Transfer orders are. */
export const reconDefault = (t: string) => (t === "manual_release" ? "no" : t ? "yes" : "");
const STATUS: Record<string, string> = { open: "Open", closed: "Closed", cancelled: "Cancelled" };
const PARTY_TYPES: [string, string][] = [["registered_firm", "Registered Firm"], ["warehouse_party", "Warehouse Party"], ["distribution_party", "Distribution Party"]];
const GP_STATUS: Record<string, string> = { open: "Open", done: "Complete", short: "Closed short", cancelled: "Cancelled" };

const today = () => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
const dmy = (v: string | null | undefined) => (v ? v.slice(0, 10).split("-").reverse().join("/") : "");
/** A server time already in India time (YYYY-MM-DDTHH:MI): DD/MM/YYYY HH:MI, 24-hour. */
const ist = (v: string | null | undefined) => (v ? `${dmy(v)} ${v.slice(11, 16)}` : "");
const n3 = (v: string | number | null | undefined) => Math.round(Number(v ?? 0) * 1000);
const f3 = (t: number) => (t / 1000).toFixed(3);
const unitOf = (bagKg: string | null | undefined) => (bagKg ? "Bag" : "MT");
/** Qty (A. Unit) in MT from a quantity in the product's unit: bags x bag weight, or the MT itself. */
export function aUnit(q: string, bagKg: string | null | undefined): string {
  const v = Number(q);
  if (!q.trim() || !Number.isFinite(v) || v <= 0) return "0.000";
  if (!bagKg) return v.toFixed(3);
  return ((Math.round(v) * n3(bagKg)) / 1_000_000).toFixed(3);
}
/** Bags from MT for a bag product (whole bags). */
const bagsOf = (mt: string | number, bagKg: string | null | undefined) => (bagKg ? Math.round((n3(mt) * 1000 / n3(bagKg)) * 1000) / 1000 : 0);
const unitQty = (mt: string | number, bags: number | null | undefined, bagKg: string | null | undefined) =>
  bagKg ? String(bags ?? Math.round(bagsOf(mt, bagKg))) : Number(mt).toFixed(3);
const unitText = (mt: string | number, bags: number | null | undefined, bagKg: string | null | undefined) =>
  bagKg ? `${unitQty(mt, bags, bagKg)} Bag` : `${Number(mt).toFixed(3)} MT`;
const money = (v: string | number | null | undefined) => Number(v ?? 0).toFixed(2);
const newKey = () => (globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random()}`);

function useCNF<T>(path: string, enabled = true) {
  const { companyId } = useCompany();
  return useQuery({ queryKey: ["cnf", companyId, path], queryFn: ({ signal }) => api<T>(`/c/${companyId}/cnf/${path}`, { signal }), enabled });
}
function useCall() {
  const { companyId } = useCompany();
  const qc = useQueryClient();
  return {
    call: <T,>(path: string, method: "POST" | "PUT" | "DELETE", body?: unknown, key?: string) =>
      api<T>(`/c/${companyId}/cnf/${path}`, { method, body, headers: key ? { "Idempotency-Key": key } : undefined }),
    upload: (path: string, file: File) => api<void>(`/c/${companyId}/cnf/${path}?filename=${encodeURIComponent(file.name)}`, { method: "PUT", rawBody: file }),
    refresh: () => qc.invalidateQueries({ queryKey: ["cnf", companyId] }),
    base: `/c/${companyId}/cnf/`,
  };
}
function useAllowed() {
  const { perms } = useCompany();
  return perms.modules.includes("cnf") && !!perms.permissions["cnf.order"]?.includes("VIEW");
}
function NoAccess() {
  return <Card className="mx-auto mt-10 max-w-lg"><EmptyState icon={<Lock />} title="No access">Warehouse (CNF) is off here, or you have no right to view sale orders.</EmptyState></Card>;
}

/** Puts focus back where it was when a dialog closes. */
function useReturnFocus(open: boolean) {
  const at = useRef<HTMLElement | null>(null);
  useEffect(() => {
    if (!open) return;
    at.current = document.activeElement as HTMLElement | null;
    // Closed or taken off the page: focus goes back to the button that opened it.
    return () => { const el = at.current; at.current = null; if (el) setTimeout(() => el.focus?.(), 0); };
  }, [open]);
}

/** A wide child panel: header with the order's context and X, body, footer with Close. */
function Panel({ open, title, context, onClose, children, footer, wide = true }: {
  open: boolean; title: string; context?: React.ReactNode; onClose: () => void; children: React.ReactNode; footer?: React.ReactNode; wide?: boolean;
}) {
  useReturnFocus(open);
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={title} className={wide ? "top-[3vh] max-w-6xl" : "top-[8vh] max-w-3xl"}>
        <div className="flex flex-wrap items-center justify-between gap-3 bg-primary px-4 py-2 text-sm text-primary-foreground" data-panel-bar>
          <span className="font-semibold">{title}</span>
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1">{context}</div>
          <button type="button" className="rounded p-1 hover:bg-white/15" aria-label={`Close ${title}`} onClick={onClose}><X className="size-4" /></button>
        </div>
        <div className="max-h-[78vh] space-y-3 overflow-y-auto p-4">{children}</div>
        <div className="flex flex-wrap items-center justify-end gap-2 border-t bg-card px-4 py-2">{footer}<Button variant="outline" onClick={onClose}>Close</Button></div>
      </DialogContent>
    </Dialog>
  );
}

function Why({ text, id }: { text: string; id?: string }) {
  return text ? <p className="text-[0.8125rem] text-muted-foreground" data-why id={id}>{text}</p> : null;
}
function Divider() {
  return <hr className="my-2 border-t" data-divider />;
}
function Ro({ id, label, value, hint }: { id: string; label: string; value: string; hint?: string }) {
  return <Field label={label} htmlFor={id} hint={hint}><Input id={id} value={value} readOnly className="bg-muted/40" /></Field>;
}
function DateField({ id, label, value, onChange, error, disabled, hint }: { id: string; label: string; value: string; onChange: (v: string) => void; error?: string; disabled?: boolean; hint?: string }) {
  return (
    <Field label={`${label} (DD/MM/YYYY)`} htmlFor={id} error={error} hint={hint}>
      <Input id={id} type="date" value={value} max={today()} disabled={disabled} onChange={(e) => onChange(e.target.value)} />
    </Field>
  );
}

// ---------- Sorting, paging and search for the lists ----------

type Col<T> = { key: string; label: string; value: (r: T) => string | number; sort?: boolean };

function useList<T>(rows: T[], cols: Col<T>[], defaults = { size: 10 }) {
  const [search, setSearch] = useState("");
  const [sort, setSort] = useState<{ key: string; dir: 1 | -1 } | null>(null);
  const [size, setSize] = useState<number>(defaults.size);
  const [custom, setCustom] = useState("");
  const [page, setPage] = useState(0);
  const filtered = useMemo(() => {
    const s = search.trim().toLowerCase();
    let v = s ? rows.filter((r) => cols.some((c) => String(c.value(r)).toLowerCase().includes(s))) : rows;
    if (sort) {
      const c = cols.find((x) => x.key === sort.key);
      if (c) v = [...v].sort((a, b) => { const x = c.value(a), y = c.value(b); return (typeof x === "number" && typeof y === "number" ? x - y : String(x).localeCompare(String(y), "en", { numeric: true })) * sort.dir; });
    }
    return v;
  }, [rows, cols, search, sort]);
  const pageSize = size === 0 ? Math.max(filtered.length, 1) : size;
  const pages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const at = Math.min(page, pages - 1);
  const shown = filtered.slice(at * pageSize, at * pageSize + pageSize);
  const [epoch, setEpoch] = useState(0); // a Reset starts the Show box afresh
  const reset = () => { setSearch(""); setSort(null); setSize(defaults.size); setCustom(""); setPage(0); setEpoch((e) => e + 1); };
  const head = (c: Col<T>) => {
    if (c.sort === false) return c.label;
    const on = sort?.key === c.key;
    return (
      <button type="button" className="inline-flex items-center gap-1" onClick={() => setSort(on && sort?.dir === 1 ? { key: c.key, dir: -1 } : on ? null : { key: c.key, dir: 1 })}>
        {c.label}{on ? (sort?.dir === 1 ? <ArrowUp className="size-3" /> : <ArrowDown className="size-3" />) : <ArrowUpDown className="size-3 opacity-40" />}
      </button>
    );
  };
  const ariaSort = (c: Col<T>) => (sort?.key === c.key ? (sort.dir === 1 ? "ascending" : "descending") : "none") as "ascending" | "descending" | "none";
  return { search, setSearch: (v: string) => { setSearch(v); setPage(0); }, size, setSize: (v: number) => { setSize(v); setPage(0); }, custom, setCustom, page: at, setPage, pages, filtered, shown, pageSize, reset, head, ariaSort, epoch };
}

function Pager({ l, noun }: { l: { page: number; pages: number; pageSize: number; filtered: unknown[]; shown: unknown[]; setPage: (n: number) => void }; noun: string }) {
  const from = l.filtered.length ? l.page * l.pageSize + 1 : 0;
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 text-[0.8125rem] text-muted-foreground" data-pager>
      <span data-range>Showing {from} to {from ? from + l.shown.length - 1 : 0} of {l.filtered.length} {noun}</span>
      <div className="flex items-center gap-2">
        <Button size="sm" variant="outline" disabled={l.page === 0} onClick={() => l.setPage(l.page - 1)}>Previous</Button>
        <span>Page {l.page + 1} of {l.pages}</span>
        <Button size="sm" variant="outline" disabled={l.page >= l.pages - 1} onClick={() => l.setPage(l.page + 1)}>Next</Button>
      </div>
    </div>
  );
}

function ShowSize({ id, l, sizes }: { id: string; l: { size: number; setSize: (n: number) => void; custom: string; setCustom: (s: string) => void }; sizes: number[] }) {
  const isCustom = l.size > 0 && !sizes.includes(l.size);
  const [mode, setMode] = useState(isCustom ? "custom" : String(l.size));
  const n = Number(l.custom);
  const bad = mode === "custom" && (!Number.isInteger(n) || n < 1 || n > 500);
  return (
    <div className="flex items-end gap-2">
      <Field label="Show" htmlFor={id}>
        <Select id={id} value={mode} onChange={(e) => { setMode(e.target.value); if (e.target.value !== "custom") l.setSize(Number(e.target.value)); }}>
          {sizes.map((s) => <option key={s} value={s}>{s}</option>)}
          <option value="0">All Records</option>
          <option value="custom">Custom No.</option>
        </Select>
      </Field>
      {mode === "custom" && (
        <>
          <Field label="Custom No." htmlFor={`${id}-n`} error={bad && l.custom ? "Give 1 to 500." : undefined}>
            <Input id={`${id}-n`} inputMode="numeric" className="w-24" value={l.custom} onChange={(e) => l.setCustom(e.target.value.replace(/\D/g, ""))} />
          </Field>
          <Button variant="outline" disabled={bad} onClick={() => l.setSize(n)}>Apply</Button>
        </>
      )}
    </div>
  );
}

function csv(name: string, header: string[], rows: (string | number)[][]) {
  const q = (v: string | number) => `"${String(v).replace(/"/g, '""')}"`;
  const blob = new Blob([[header, ...rows].map((r) => r.map(q).join(",")).join("\r\n")], { type: "text/csv" });
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = name;
  a.click();
  URL.revokeObjectURL(a.href);
}

// ---------- Sale Order Records ----------

const CHILD: Record<string, string> = { gp: "Gate Pass", lc: "Lift Certificate", dc: "Delivery Challan", recon: "Reconciliation" };

export function CNFSaleOrdersView() {
  const { perms, href, company, branchId } = useCompany();
  const allowed = useAllowed();
  const params = useSearchParams();
  const router = useRouter();
  const child = params.get("popup") ?? "";
  const branch = branchId ?? company.branches[0]?.id ?? "";
  const q = useCNF<Record_[]>(`sale-orders?branch=${branch}`, allowed && !!branch);
  const [creating, setCreating] = useState(false);
  const cols: Col<Record_>[] = useMemo(() => [
    { key: "sr", label: "Sr. No.", value: () => 0, sort: false },
    { key: "action", label: "Action / View", value: () => "", sort: false },
    { key: "status", label: "Status", value: (r) => STATUS[r.status] ?? r.status },
    { key: "refNo", label: "Sale Order Reference No.", value: (r) => r.refNo },
    { key: "godownCode", label: "Warehouse Code", value: (r) => r.godownCode ?? "" },
    { key: "receiptNo", label: "Order Received No.", value: (r) => r.receiptNo },
    { key: "receivedDate", label: "Received Date", value: (r) => r.receivedDate },
    { key: "orderType", label: "Type Of Order", value: (r) => TYPE_LABEL[r.orderType] ?? r.orderType },
    { key: "recon", label: "Recon Applicable", value: (r) => (r.reconApplicable ? "Yes" : "No") },
    { key: "orderNo", label: "Order No.", value: (r) => r.orderNo },
    { key: "orderDate", label: "Order Date", value: (r) => r.orderDate },
    { key: "invoiceNo", label: "Com. Invoice No.", value: (r) => r.invoiceNo ?? "" },
    { key: "invoiceDate", label: "Invoice Date", value: (r) => r.invoiceDate ?? "" },
    { key: "party", label: "Consignee Name / Party ID", value: (r) => `${r.partyName} / ${r.partyCode}` },
    { key: "product", label: "Product Name", value: (r) => r.product ?? "" },
    { key: "quantity", label: "Quantity (A. Unit)", value: (r) => Number(r.quantity) },
    { key: "createdBy", label: "Entry User", value: (r) => r.createdBy ?? "" },
    { key: "createdAt", label: "Entry Date & Time", value: (r) => r.createdAt ?? "" },
    { key: "updatedBy", label: "Modified User", value: (r) => r.updatedBy ?? "" },
    { key: "updatedAt", label: "Modified Date & Time", value: (r) => r.updatedAt ?? "" },
  ], []);
  const l = useList(q.data ?? [], cols);
  if (!allowed) return <NoAccess />;
  const cell = (r: Record_, k: string) => {
    switch (k) {
      case "receivedDate": case "orderDate": case "invoiceDate": return dmy(String(cols.find((c) => c.key === k)!.value(r)));
      case "createdAt": case "updatedAt": return ist(String(cols.find((c) => c.key === k)!.value(r)));
      case "quantity": return `${Number(r.quantity).toFixed(3)} MT`;
      default: return String(cols.find((c) => c.key === k)!.value(r));
    }
  };
  const exportRows = () => csv("warehousing-records.csv", cols.slice(2).map((c) => c.label), l.filtered.map((r) => cols.slice(2).map((c) => cell(r, c.key))));
  return (
    <div className="space-y-4">
      <PageHeader title="Warehousing Details" description="Sale orders received for the warehouse. Open one to issue its gate passes, lift certificates and delivery challans, and to reconcile it."
        actions={can(perms, "cnf.order", "CREATE") ? <Button onClick={() => setCreating(true)}>New Sale Order</Button> : undefined} />
      {child && CHILD[child] && <div data-choose-order><Alert tone="info">Select a sale order below to open its {CHILD[child]}. A {CHILD[child]} is always entered on a saved order.</Alert></div>}
      <Card className="space-y-3 p-3">
        <h2 className="font-medium">Warehousing Records</h2>
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div className="flex flex-wrap items-end gap-2">
            <Button variant="outline" onClick={exportRows} disabled={!l.filtered.length}>Export</Button>
            <Button variant="outline" onClick={l.reset}>Reset</Button>
            <ShowSize key={l.epoch} id="so-show" l={l} sizes={[10, 25, 50, 100]} />
          </div>
          <Field label="Search" htmlFor="so-search"><Input id="so-search" value={l.search} placeholder="Search" onChange={(e) => l.setSearch(e.target.value)} /></Field>
        </div>
        <Loaded query={q}>
          {() => l.filtered.length === 0 ? <EmptyState icon={<Lock />} title="No sale orders">No sale order matches here yet.</EmptyState> : (
            <div className="overflow-x-auto">
              <Table data-records>
                <THead><TR>{cols.map((c) => <TH key={c.key} aria-sort={c.sort === false ? undefined : l.ariaSort(c)} className={c.key === "action" ? "sticky left-0 bg-card" : undefined}>{l.head(c)}</TH>)}</TR></THead>
                <tbody>
                  {l.shown.map((r, i) => (
                    <TR key={r.id} data-order={r.refNo}>
                      {cols.map((c) => c.key === "sr" ? <TD key="sr">{l.page * l.pageSize + i + 1}</TD>
                        : c.key === "action" ? <TD key="a" className="sticky left-0 bg-card"><Link className="underline" aria-label={`View ${r.refNo}`} href={href(`cnf/sale-orders/${r.id}${child ? `?popup=${child}` : ""}`)}>View</Link></TD>
                          : <TD key={c.key} className={c.key === "quantity" ? "text-right tabular-nums" : undefined}>{cell(r, c.key)}</TD>)}
                    </TR>
                  ))}
                </tbody>
              </Table>
            </div>
          )}
        </Loaded>
        <Pager l={l} noun="sale order(s)" />
      </Card>
      {creating && <NewOrderDialog branch={branch} onClose={() => setCreating(false)} onSaved={(id) => { setCreating(false); router.push(href(`cnf/sale-orders/${id}`)); }} />}
    </div>
  );
}

// ---------- The receiving form (header) ----------

type HeaderForm = { principalId: string; godownId: string; receivedDate: string; orderType: string; reconApplicable: string; orderNo: string; orderDate: string;
  invoiceNo: string; invoiceDate: string; partyId: string };
const blankHeader = (): HeaderForm => ({ principalId: "", godownId: "", receivedDate: today(), orderType: "manual_release", reconApplicable: "no", orderNo: "", orderDate: "",
  invoiceNo: "", invoiceDate: "", partyId: "" });
const headerOf = (o: Order): HeaderForm => ({ principalId: o.principalId, godownId: o.godownId ?? "", receivedDate: o.receivedDate, orderType: o.orderType,
  reconApplicable: o.reconApplicable ? "yes" : "no", orderNo: o.orderNo, orderDate: o.orderDate, invoiceNo: o.invoiceNo ?? "", invoiceDate: o.invoiceDate ?? "", partyId: o.partyId });

function useChoices(enabled = true) {
  return useCNF<Choices>("choices", enabled);
}

function HeaderFields({ f, set, errors, ch, order, readOnly, file, setFile, preview }: {
  f: HeaderForm; set: (p: Partial<HeaderForm>) => void; errors: Record<string, string>; ch: Choices; order?: Order; readOnly: boolean; file: File | null;
  setFile: (f: File | null) => void; preview: string;
}) {
  const { base } = useCall();
  const { company } = useCompany();
  const [pick, setPick] = useState(false);
  const party = ch.parties.find((p) => p.id === f.partyId);
  const principals = ch.principals.filter((p) => p.active || p.id === f.principalId);
  const godowns = ch.godowns.filter((g) => g.active || g.id === f.godownId);
  const locked = !!order && order.gatePasses.some((g) => g.status !== "cancelled");
  const lockWhy = locked ? "Gate passes are issued on this order, so this stays." : "";
  const fileBad = file ? (file.type !== "application/pdf" && !file.name.toLowerCase().endsWith(".pdf") ? "Attach the order copy as a PDF." : file.size > 100 * 1024 ? "The order copy can be at most 100 KB." : "") : "";
  const onType = (t: string) => {
    const def = reconDefault(t);
    if (f.reconApplicable && f.reconApplicable !== reconDefault(f.orderType) && f.reconApplicable !== def && !window.confirm(`Recon Applicable was set to ${f.reconApplicable === "yes" ? "Yes" : "No"} by hand. Reset it to ${def === "yes" ? "Yes" : "No"} for this type?`)) {
      set({ orderType: t });
      return;
    }
    set({ orderType: t, reconApplicable: def });
  };
  return (
    <div className="space-y-3" data-header-form>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
        <Ro id="so-ref" label="Sale Order Reference No." value={order?.refNo ?? "Made on Order Receive"} />
        <Field label="Principal" htmlFor="so-principal" error={errors.principalId} hint={locked ? lockWhy : "Whose goods and order these are."}>
          <Select id="so-principal" value={f.principalId} disabled={readOnly || locked} onChange={(e) => set({ principalId: e.target.value, partyId: "" })}>
            <option value="">Select Principal</option>
            {principals.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </Select>
        </Field>
        <Field label="Sale Order Received For Warehouse Name" htmlFor="so-godown" error={errors.godownId} hint={locked ? lockWhy : undefined}>
          <Select id="so-godown" value={f.godownId} disabled={readOnly || locked} onChange={(e) => set({ godownId: e.target.value })}>
            <option value="">Select Warehouse</option>
            {godowns.map((g) => { const b = company.branches.length > 1 ? company.branches.find((x) => x.id === g.branchId) : undefined; return <option key={g.id} value={g.id}>{g.name} ({g.code}){b ? ` · ${b.name}` : ""}</option>; })}
          </Select>
        </Field>
        <Ro id="so-receipt" label="Order Received No." value={order?.receiptNo ?? (f.godownId ? preview || "…" : "Select Warehouse first")}
          hint={order ? undefined : f.godownId ? "Preview: the number is given when you press Order Receive." : undefined} />
        <DateField id="so-received" label="Received Date" value={f.receivedDate} disabled={readOnly} error={errors.receivedDate} onChange={(v) => set({ receivedDate: v })} />
      </div>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-6">
        <Field label="Type Of Order" htmlFor="so-type" error={errors.orderType}>
          <Select id="so-type" value={f.orderType} disabled={readOnly} onChange={(e) => onType(e.target.value)}>
            <option value="">Select Type Of Order</option>
            {ORDER_TYPES.map(([v, t]) => <option key={v} value={v}>{t}</option>)}
          </Select>
        </Field>
        <Field label="Recon Applicable" htmlFor="so-recon" error={errors.reconApplicable} hint={f.orderType && f.reconApplicable !== reconDefault(f.orderType) ? "Changed from the type's default." : undefined}>
          <Select id="so-recon" value={f.reconApplicable} disabled={readOnly} onChange={(e) => set({ reconApplicable: e.target.value })}>
            <option value="">Select</option><option value="yes">Yes</option><option value="no">No</option>
          </Select>
        </Field>
        <Field label="Order No." htmlFor="so-orderno" error={errors.orderNo}>
          <Input id="so-orderno" value={f.orderNo} placeholder="Enter Order No." disabled={readOnly} maxLength={40} onChange={(e) => set({ orderNo: e.target.value })} />
        </Field>
        <DateField id="so-orderdate" label="Order Date" value={f.orderDate} disabled={readOnly} error={errors.orderDate} onChange={(v) => set({ orderDate: v })} />
        <Field label="Com. Invoice No." htmlFor="so-inv" error={errors.invoiceNo}>
          <Input id="so-inv" value={f.invoiceNo} placeholder="Enter Invoice No." disabled={readOnly} maxLength={40} onChange={(e) => set({ invoiceNo: e.target.value })} />
        </Field>
        <DateField id="so-invdate" label="Invoice Date" value={f.invoiceDate} disabled={readOnly} error={errors.invoiceDate} onChange={(v) => set({ invoiceDate: v })} />
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label="Consignee Name / Party Name" htmlFor="so-party" error={errors.partyId} hint={locked ? lockWhy : !f.principalId ? "Select the principal first." : undefined}>
          <div className="flex gap-2">
            <Input id="so-party" readOnly value={party ? `${party.name} (${party.code})` : order && order.partyId === f.partyId ? `${order.partyName} (${order.partyCode})` : "No consignee selected"} className="bg-muted/40" />
            {!readOnly && <Button variant="outline" disabled={!f.principalId || locked} onClick={() => setPick(true)} aria-label="Select consignee">Select</Button>}
          </div>
        </Field>
        <Field label="Consignee Address / Party Address" htmlFor="so-party-addr">
          <Textarea id="so-party-addr" readOnly rows={2} className="bg-muted/40" value={party ? party.address ?? "" : order && order.partyId === f.partyId ? order.partyAddress ?? "" : ""} />
        </Field>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label="Attach Order Copy" htmlFor="so-file" error={fileBad || errors.file} hint={order?.attachmentName && !file ? "The saved copy stays unless you choose a new PDF." : "PDF, at most 100 KB."}>
          <Input id="so-file" type="file" accept="application/pdf,.pdf" disabled={readOnly} onChange={(e) => setFile(e.target.files?.[0] ?? null)} />
        </Field>
        {order?.attachmentName && (
          <div className="flex items-end">
            <Button variant="link" onClick={() => downloadFile(`${base}sale-orders/${order.id}/attachment`, null).catch((e) => toast.error(errorMessage(e)))}>View order copy ({order.attachmentName})</Button>
          </div>
        )}
      </div>
      {pick && <PartyLookup role="consignee" parties={ch.parties.filter((p) => p.principalId === f.principalId)} onPick={(p) => { set({ partyId: p.id }); setPick(false); }} onClose={() => setPick(false)} />}
    </div>
  );
}

function headerBody(f: HeaderForm, branchId: string, updatedAt?: string | null) {
  return { branchId, principalId: f.principalId, godownId: f.godownId, receivedDate: f.receivedDate, orderType: f.orderType,
    reconApplicable: f.reconApplicable === "" ? null : f.reconApplicable === "yes", orderNo: f.orderNo, orderDate: f.orderDate, invoiceNo: f.invoiceNo, invoiceDate: f.invoiceDate,
    partyId: f.partyId, updatedAt: updatedAt ?? "" };
}

function headerWhy(f: HeaderForm, file: File | null): string {
  if (!f.principalId) return "Select the principal.";
  if (!f.godownId) return "Select Warehouse.";
  if (!f.receivedDate) return "Give the received date.";
  if (!f.orderType) return "Select Type Of Order.";
  if (!f.reconApplicable) return "Select Recon Applicable.";
  if (!f.orderNo.trim()) return "Enter Order No.";
  if (!f.orderDate) return "Give the order date.";
  if (f.orderDate > f.receivedDate) return "The order date cannot be after the received date.";
  if (!!f.invoiceNo.trim() !== !!f.invoiceDate) return "Give the invoice number and its date together, or neither.";
  if (!f.partyId) return "Select the consignee.";
  if (file && (file.size > 100 * 1024 || !file.name.toLowerCase().endsWith(".pdf"))) return "Attach the order copy as a PDF of at most 100 KB.";
  return "";
}

function NewOrderDialog({ branch, onClose, onSaved }: { branch: string; onClose: () => void; onSaved: (id: string) => void }) {
  const ch = useChoices();
  const { call, upload, refresh } = useCall();
  const [f, setF] = useState(blankHeader);
  const [file, setFile] = useState<File | null>(null);
  const [key] = useState(newKey);
  const dirty = JSON.stringify(f) !== JSON.stringify(blankHeader()) || !!file;
  const godownBranch = ch.data?.godowns.find((g) => g.id === f.godownId)?.branchId ?? branch;
  const preview = useCNF<{ receiptNo: string }>(`sale-orders/next-no?godown=${f.godownId}&date=${f.receivedDate}`, !!f.godownId && !!f.receivedDate);
  const save = useMutation({
    mutationFn: async () => {
      const r = await call<{ id: string; refNo: string; receiptNo: string }>("sale-orders", "POST", headerBody(f, godownBranch), key);
      if (file) {
        try { await upload(`sale-orders/${r.id}/attachment`, file); } catch (e) { toast.error(`The order was received, but its copy was not attached: ${errorMessage(e)}`); }
      }
      return r;
    },
    onSuccess: (r) => { toast.success(`Sale order ${r.refNo} received as ${r.receiptNo}.`); refresh(); onSaved(r.id); },
  });
  const close = () => { if (!dirty || window.confirm("Throw away this unsaved sale order?")) onClose(); };
  const why = headerWhy(f, file);
  return (
    <Panel open title="New Sale Order" onClose={close} footer={<Button disabled={!!why || save.isPending} data-why-for={why} onClick={() => save.mutate()}>Order Receive</Button>}>
      {ch.data ? <HeaderFields f={f} set={(p) => setF((v) => ({ ...v, ...p }))} errors={fieldErrors(save.error)} ch={ch.data} readOnly={false} file={file} setFile={setFile} preview={preview.data?.receiptNo ?? ""} />
        : <p className="text-sm text-muted-foreground">Loading…</p>}
      {save.error && !Object.keys(fieldErrors(save.error)).length && <Alert tone="error">{errorMessage(save.error)}</Alert>}
      <Why text={why} />
    </Panel>
  );
}

// ---------- Party lookup ----------

type LookupRole = "consignee" | "dc";
const LOOKUP: Record<LookupRole, { title: string; type: string; geo: boolean; cols: [string, string][] }> = {
  consignee: { title: "Consignee", type: "registered_firm", geo: false,
    cols: [["code", "Company Code"], ["name", "Company Name"], ["email", "Email"], ["mobile", "Mobile No."], ["state", "State"], ["district", "District"], ["status", "Status"]] },
  dc: { title: "Party", type: "warehouse_party", geo: true,
    cols: [["code", "Party Code"], ["name", "Party Name"], ["address", "Address"], ["foArea", "FO Area"], ["state", "State"], ["district", "District"], ["block", "Block"], ["mobile", "Mobile No."], ["status", "Status"]] },
};

export function PartyLookup({ role, parties, onPick, onClose, title }: { role: LookupRole; parties: Party[]; onPick: (p: Party) => void; onClose: () => void; title?: string }) {
  const v = LOOKUP[role];
  const [type, setType] = useState(v.type);
  const [status, setStatus] = useState("active");
  const [geo, setGeo] = useState({ foArea: "", state: "", district: "", block: "" });
  const pool = parties.filter((p) => (!type || p.partyType === type) && (status === "active" ? p.active : !p.active));
  const opts = (k: keyof typeof geo, within: Party[]) => [...new Set(within.map((p) => p[k]).filter(Boolean) as string[])].sort();
  const byState = pool.filter((p) => (!geo.foArea || p.foArea === geo.foArea) && (!geo.state || p.state === geo.state));
  const byDistrict = byState.filter((p) => !geo.district || p.district === geo.district);
  const rows = byDistrict.filter((p) => !geo.block || p.block === geo.block);
  const cols: Col<Party>[] = v.cols.map(([k, label]) => ({ key: k, label, value: (p: Party) => (k === "status" ? (p.active ? "Active" : "Closed") : String((p as Record<string, unknown>)[k] ?? "")) }));
  const l = useList(rows, cols, { size: 5 });
  const setG = (p: Partial<typeof geo>) => {
    // A narrower filter that no longer fits the broader one is cleared.
    setGeo((g) => {
      const n = { ...g, ...p };
      if ("foArea" in p || "state" in p) { n.district = ""; n.block = ""; }
      if ("district" in p) n.block = "";
      return n;
    });
  };
  const reset = () => { setType(v.type); setStatus("active"); setGeo({ foArea: "", state: "", district: "", block: "" }); l.reset(); };
  return (
    <Panel open title={title ?? `${v.title} lookup`} onClose={onClose} wide>
      <div className="flex flex-wrap items-end gap-2" data-lookup={role}>
        <Field label="Party Type" htmlFor={`lk-${role}-type`}>
          <Select id={`lk-${role}-type`} value={type} onChange={(e) => setType(e.target.value)}>
            <option value="">All party types</option>
            {PARTY_TYPES.map(([k, t]) => <option key={k} value={k}>{t}</option>)}
          </Select>
        </Field>
        <Field label="Active / Closed" htmlFor={`lk-${role}-status`}>
          <Select id={`lk-${role}-status`} value={status} onChange={(e) => setStatus(e.target.value)}><option value="active">Active</option><option value="closed">Closed</option></Select>
        </Field>
        {v.geo && (["foArea", "state", "district", "block"] as const).map((k) => {
          const within = k === "foArea" || k === "state" ? pool : k === "district" ? byState : byDistrict;
          return (
            <Field key={k} label={{ foArea: "FO Area", state: "State", district: "District", block: "Block" }[k]} htmlFor={`lk-${role}-${k}`}>
              <Select id={`lk-${role}-${k}`} value={geo[k]} onChange={(e) => setG({ [k]: e.target.value })}>
                <option value="">All</option>
                {opts(k, within).map((o) => <option key={o} value={o}>{o}</option>)}
              </Select>
            </Field>
          );
        })}
        <Button variant="outline" onClick={reset}>Reset</Button>
        <ShowSize key={l.epoch} id={`lk-${role}-show`} l={l} sizes={[5, 10, 25, 50]} />
        <Field label="Search" htmlFor={`lk-${role}-search`}><Input id={`lk-${role}-search`} placeholder="Search" value={l.search} onChange={(e) => l.setSearch(e.target.value)} /></Field>
      </div>
      {status === "closed" && <p className="text-[0.8125rem] text-muted-foreground">Closed parties are shown for reference; they cannot be selected.</p>}
      <div className="overflow-x-auto">
        <Table>
          <THead><TR>{cols.map((c) => <TH key={c.key} aria-sort={l.ariaSort(c)}>{l.head(c)}</TH>)}<TH className="sticky right-0 bg-card">Action</TH></TR></THead>
          <tbody>
            {l.shown.length === 0 && <TR><TD colSpan={cols.length + 1}>No results found.</TD></TR>}
            {l.shown.map((p) => (
              <TR key={p.id} data-party-row={p.name}>
                {cols.map((c) => <TD key={c.key}>{String(c.value(p))}</TD>)}
                <TD className="sticky right-0 bg-card"><Button size="sm" disabled={!p.active} title={p.active ? undefined : "A closed party cannot be selected."} onClick={() => onPick(p)}>Select</Button></TD>
              </TR>
            ))}
          </tbody>
        </Table>
      </div>
      <Pager l={l} noun="parties" />
    </Panel>
  );
}

// ---------- The selected order ----------

export function CNFSaleOrderRoute() {
  const { orderId } = useParams<{ orderId: string }>();
  return <CNFSaleOrderView orderId={orderId} />;
}

export function CNFSaleOrderView({ orderId }: { orderId: string }) {
  const { perms, href } = useCompany();
  const allowed = useAllowed();
  const params = useSearchParams();
  const router = useRouter();
  const q = useCNF<Order>(`sale-orders/${orderId}`, allowed);
  const ch = useChoices(allowed);
  const [popup, setPopup] = useState(params.get("popup") ?? "");
  const [viewMode, setViewMode] = useState(params.get("mode") === "view");
  if (!allowed) return <NoAccess />;
  return (
    <Loaded query={q}>
      {(o) => {
        const canEdit = can(perms, "cnf.order", "EDIT", o.branchId) && o.status === "open" && !viewMode;
        const canCreate = can(perms, "cnf.order", "CREATE", o.branchId);
        const ctx = (
          <>
            <span>Warehouse: {o.godown ?? "—"}</span><span>Order Received No.: {o.receiptNo}</span><span>Received Date: {dmy(o.receivedDate)}</span>
            <span>Order No.: {o.orderNo}</span><span>Status: {STATUS[o.status] ?? o.status}</span>
          </>
        );
        const noLines = o.lines.length === 0 ? "Add a product line first." : "";
        const shortcuts: [string, string, string][] = [
          ["gp", "Gate Pass", o.status !== "open" && !o.gatePasses.length ? `This order is ${STATUS[o.status]?.toLowerCase()}.` : noLines],
          ["lc", "Lift Certificate", o.gatePasses.filter((g) => g.status !== "cancelled").length ? "" : "Issue a gate pass first."],
          ["dc", "Delivery Challan", o.gatePasses.filter((g) => g.status !== "cancelled").length ? "" : "Issue a gate pass first."],
          ["recon", "Reconciliation", ""],
        ];
        return (
          <div className="space-y-4">
            <PageHeader title="Sale Order" description={<span data-context className="flex flex-wrap gap-x-4 gap-y-1">{ctx}</span>}
              actions={
                <div className="flex flex-wrap gap-2">
                  <Badge tone={o.status === "open" ? "warning" : "outline"}>{STATUS[o.status]}</Badge>
                  {can(perms, "cnf.order", "EDIT", o.branchId) && o.status === "open" && (
                    <Button variant="outline" onClick={() => setViewMode((v) => !v)}>{viewMode ? "Close View Mode" : "View Mode"}</Button>
                  )}
                  <Button variant="outline" onClick={() => router.push(href("cnf/sale-orders"))}>Back to Sale Order Records</Button>
                </div>
              } />
            {viewMode && <Alert tone="info">View mode: nothing on this order can change until you press Close View Mode.</Alert>}
            <div className="grid gap-2 sm:grid-cols-4" data-shortcuts>
              {shortcuts.map(([k, label, why]) => (
                <div key={k}>
                  <Button className="w-full" variant="outline" disabled={!!why} onClick={() => setPopup(k)}>{label}</Button>
                  <Why text={why} />
                </div>
              ))}
            </div>
            <Accordion title="Warehousing Details" open>
              {ch.data && <HeaderEditor key={`${o.updatedAtRaw ?? ""}${o.attachmentName ?? ""}`} o={o} ch={ch.data} canEdit={canEdit} />}
            </Accordion>
            <Accordion title="Sale Order Products" open>
              {ch.data && <LinesEditor o={o} ch={ch.data} canEdit={canEdit} canCreate={canCreate && o.status === "open" && !viewMode} />}
            </Accordion>
            <p className="text-[0.8125rem] text-muted-foreground" data-audit>
              Entered by {o.createdBy ?? "—"} on {ist(o.createdAt)}{o.updatedBy ? `; modified by ${o.updatedBy} on ${ist(o.updatedAt)}` : ""}. Times are India time.
            </p>
            {ch.data && popup === "gp" && <GatePassPanel o={o} ch={ch.data} ctx={ctx} readOnly={viewMode} onClose={() => setPopup("")} />}
            {ch.data && popup === "lc" && <LiftPanel o={o} ch={ch.data} ctx={ctx} readOnly={viewMode} onClose={() => setPopup("")} />}
            {ch.data && popup === "dc" && <ChallanPanel o={o} ch={ch.data} ctx={ctx} readOnly={viewMode} onClose={() => setPopup("")} />}
            {popup === "recon" && <ReconPanel o={o} ctx={ctx} readOnly={viewMode || !can(perms, "cnf.order", "EDIT", o.branchId)} onClose={() => setPopup("")} />}
          </div>
        );
      }}
    </Loaded>
  );
}

function Accordion({ title, open, children }: { title: string; open?: boolean; children: React.ReactNode }) {
  return (
    <details open={open} className="group rounded-xl border bg-card" data-accordion={title}>
      <summary className="flex cursor-pointer list-none items-center justify-between px-4 py-3 font-medium">
        {title}<ChevronDown className="size-4 transition group-open:rotate-180" />
      </summary>
      <div className="border-t p-4">{children}</div>
    </details>
  );
}

function HeaderEditor({ o, ch, canEdit }: { o: Order; ch: Choices; canEdit: boolean }) {
  const { call, upload, refresh } = useCall();
  const [f, setF] = useState(() => headerOf(o));
  const [file, setFile] = useState<File | null>(null);
  const save = useMutation({
    mutationFn: async () => {
      await call("sale-orders/" + o.id, "PUT", headerBody(f, o.branchId, o.updatedAtRaw));
      if (file) await upload(`sale-orders/${o.id}/attachment`, file);
    },
    onSuccess: () => { toast.success("Sale order updated."); refresh(); },
  });
  const dirty = JSON.stringify(f) !== JSON.stringify(headerOf(o)) || !!file;
  const why = !dirty ? "Nothing changed yet." : headerWhy(f, file);
  return (
    <div className="space-y-3">
      <HeaderFields f={f} set={(p) => setF((v) => ({ ...v, ...p }))} errors={fieldErrors(save.error)} ch={ch} order={o} readOnly={!canEdit} file={file} setFile={setFile} preview="" />
      {save.error && !Object.keys(fieldErrors(save.error)).length && <Alert tone="error">{errorMessage(save.error)}</Alert>}
      {canEdit && (
        <div className="flex flex-wrap items-center justify-end gap-2">
          <Why text={dirty ? why : ""} />
          <Button variant="outline" disabled={!dirty} onClick={() => { setF(headerOf(o)); setFile(null); save.reset(); }}>Clear</Button>
          <Button disabled={!!why || save.isPending} onClick={() => save.mutate()}>Update Order</Button>
        </div>
      )}
      {!canEdit && <p className="text-[0.8125rem] text-muted-foreground">{o.status !== "open" ? `This order is ${STATUS[o.status]?.toLowerCase()}; its header no longer changes.` : "Read only here."}</p>}
    </div>
  );
}

// ---------- Sale Order Products ----------

type LineForm = { id: string; productId: string; batchDate: string; godownId: string; quantity: string };

function LinesEditor({ o, ch, canEdit, canCreate }: { o: Order; ch: Choices; canEdit: boolean; canCreate: boolean }) {
  const { call, refresh } = useCall();
  const blank = (): LineForm => ({ id: "", productId: "", batchDate: o.receivedDate, godownId: o.godownId ?? "", quantity: "" });
  const [f, setF] = useState(blank);
  const [key, setKey] = useState(newKey);
  const products = ch.products.filter((p) => p.principalId === o.principalId && (p.active || p.id === f.productId));
  const product = ch.products.find((p) => p.id === f.productId);
  const editing = o.lines.find((l) => l.id === f.id);
  const used = editing ? n3(editing.issued) : 0;
  const godowns = ch.godowns.filter((g) => g.branchId === o.branchId && (g.active || g.id === f.godownId));
  const save = useMutation({
    mutationFn: () => call(f.id ? `sale-orders/${o.id}/lines/${f.id}` : `sale-orders/${o.id}/lines`, f.id ? "PUT" : "POST",
      { productId: f.productId, batchDate: f.batchDate, godownId: f.godownId, quantity: f.quantity }, f.id ? undefined : key),
    onSuccess: () => { toast.success(f.id ? "Product line updated." : "Product line added."); setF(blank()); setKey(newKey()); refresh(); },
  });
  const del = useMutation({ mutationFn: (id: string) => call(`sale-orders/${o.id}/lines/${id}`, "DELETE"), onSuccess: () => { toast.success("Product line removed."); refresh(); } });
  const err = fieldErrors(save.error);
  const qv = Number(f.quantity);
  const why = !(f.id ? canEdit : canCreate) ? "" : !f.productId ? "Select Product." : !f.godownId ? "Select the warehouse." : !f.quantity.trim() || !(qv > 0) ? "Enter Quantity."
    : product?.bagKg && !Number.isInteger(qv) ? "Give whole bags." : editing && n3(aUnit(f.quantity, product?.bagKg)) < used ? `Gate passes hold ${unitText(editing.issued, editing.issuedBags, editing.bagKg)} of this line; it cannot go below that.` : "";
  const totals = useMemo(() => {
    const bags = o.lines.filter((l) => l.bagKg).reduce((a, l) => a + (l.bags ?? 0), 0);
    const mt = o.lines.reduce((a, l) => a + n3(l.quantity), 0);
    return { bags, mt };
  }, [o.lines]);
  const locked = !!editing && used > 0;
  return (
    <div className="space-y-3" data-lines>
      {(canEdit || canCreate) && (
        <>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5" data-line-form>
            <Field label="Product Name" htmlFor="ln-product" error={err.productId} hint={locked ? "Gate passes are issued on this line, so its product stays." : undefined}>
              <Select id="ln-product" value={f.productId} disabled={locked} onChange={(e) => setF((v) => ({ ...v, productId: e.target.value }))}>
                <option value="">Select Product</option>
                {products.map((p) => <option key={p.id} value={p.id}>{p.name}{p.bagKg ? ` · Bag ${Number(p.bagKg)} kg` : " · MT"}</option>)}
              </Select>
            </Field>
            <DateField id="ln-batch" label="Batch No." value={f.batchDate} error={err.batchDate} onChange={(v) => setF((x) => ({ ...x, batchDate: v }))}
              hint="Defaults to the received date; change it to the batch date on the bags." />
            <Field label="Warehouse Name" htmlFor="ln-godown" error={err.godownId}
              hint={locked ? "Gate passes are issued on this line, so its warehouse stays." : godowns.length === 0 ? "No warehouse of this branch is assigned to you." : "Defaults to the order's warehouse; only warehouses you are assigned to are listed."}>
              <Select id="ln-godown" value={f.godownId} disabled={locked} onChange={(e) => setF((v) => ({ ...v, godownId: e.target.value }))}>
                <option value="">Select Warehouse</option>
                {godowns.map((g) => <option key={g.id} value={g.id}>{g.name}</option>)}
              </Select>
            </Field>
            <Field label={`Qty (${unitOf(product?.bagKg)})`} htmlFor="ln-qty" error={err.quantity}>
              <Input id="ln-qty" inputMode="decimal" placeholder="Enter Quantity" value={f.quantity} onChange={(e) => setF((v) => ({ ...v, quantity: e.target.value }))} />
            </Field>
            <Ro id="ln-aqty" label="Qty (A. Unit)" value={`${aUnit(f.quantity, product?.bagKg)} MT`} />
          </div>
          <div className="flex flex-wrap items-center justify-end gap-2">
            <Why text={why} />
            <Button variant="outline" onClick={() => { setF(blank()); save.reset(); }}>{f.id ? "Cancel Edit" : "Clear"}</Button>
            <Button disabled={!!why || save.isPending} onClick={() => save.mutate()}>{f.id ? "Update" : "Add"}</Button>
          </div>
          {save.error && !Object.keys(err).length && <Alert tone="error">{errorMessage(save.error)}</Alert>}
          <Divider />
        </>
      )}
      <div className="overflow-x-auto">
        <Table>
          <THead><TR><TH>Sr. No.</TH><TH>Product Name</TH><TH>Batch No.</TH><TH>Warehouse Name</TH><TH className="text-right">Qty (Unit)</TH><TH className="text-right">Qty (A. Unit)</TH><TH>Gate passes</TH><TH className="sticky right-0 bg-card">Action</TH></TR></THead>
          <tbody>
            {o.lines.length === 0 && <TR><TD colSpan={8}>No product line yet.</TD></TR>}
            {o.lines.map((l, i) => (
              <TR key={l.id} data-line={i + 1} aria-selected={f.id === l.id} className={f.id === l.id ? "bg-primary/10" : undefined}>
                <TD>{i + 1}</TD><TD>{l.product}</TD><TD>{dmy(l.batchDate)}</TD><TD>{l.godown ?? "Gate pass picks it"}</TD>
                <TD className="text-right tabular-nums">{unitText(l.quantity, l.bags, l.bagKg)}</TD><TD className="text-right tabular-nums">{Number(l.quantity).toFixed(3)} MT</TD>
                <TD className="tabular-nums">{unitText(l.issued, l.issuedBags, l.bagKg)}</TD>
                <TD className="sticky right-0 bg-card">
                  <div className="flex gap-1">
                    {canEdit && <Button size="sm" variant="outline" onClick={() => {
                      if (f.productId && f.id !== l.id && !window.confirm("Leave the line you were entering?")) return;
                      setF({ id: l.id, productId: l.productId, batchDate: l.batchDate ?? "", godownId: l.godownId ?? "", quantity: unitQty(l.quantity, l.bags, l.bagKg) });
                    }}>Edit</Button>}
                    {canEdit && <Button size="sm" variant="outline" disabled={l.gatePasses > 0 || del.isPending} title={l.gatePasses > 0 ? "Gate passes were issued on this line, so it cannot be removed." : undefined}
                      onClick={() => window.confirm(`Remove ${l.product}?`) && del.mutate(l.id)}>Remove</Button>}
                  </div>
                </TD>
              </TR>
            ))}
          </tbody>
          {o.lines.length > 0 && (
            <tfoot><TR data-line-total><TD colSpan={4} className="font-medium">Total</TD><TD className="text-right tabular-nums">{totals.bags ? `${totals.bags} Bag` : ""}</TD><TD className="text-right tabular-nums font-medium">{f3(totals.mt)} MT</TD><TD colSpan={2} /></TR></tfoot>
          )}
        </Table>
      </div>
      {del.error && <Alert tone="error">{errorMessage(del.error)}</Alert>}
    </div>
  );
}

// ---------- Transport information (GP Info, LC Info, DC Info) ----------

const MOBILE = /^[6-9][0-9]{9}$/;
const TRUCK = /^[A-Z]{2}[0-9]{1,2}[A-Z]{0,3}[0-9]{1,4}$/;
export function transportWhy(t: Transport | null, needTruck: boolean): string {
  if (!t || !t.source) return needTruck ? "Fill GP Info: the truck is needed." : "";
  if (t.source === "warehouse" && !t.transporterId) return "Select Transporter.";
  if (t.source === "self_party" && (t.transporterName ?? "").trim().length < 2) return "Enter the party's transporter name.";
  for (const [k, label] of [["transporterMobile", "Transporter Mobile No."], ["driverMobile", "Driver Mobile No."], ["receiverMobile", "Receiver Mobile No."]] as const) {
    if (t[k] && !MOBILE.test(t[k]!)) return `${label}: give 10 digits starting 6 to 9.`;
  }
  if (t.truckMode === "master") return t.truckId ? "" : "Select Truck No.";
  const no = (t.truckNo ?? "").toUpperCase().replace(/\s/g, "");
  if (!no) return needTruck ? "Enter the truck number." : "";
  return TRUCK.test(no) ? "" : "Give a truck number like JH01AB1234.";
}

/** Only the active truck input goes to the server. */
function cleanTransport(t: Transport | null): Transport | null {
  if (!t || !t.source) return null;
  const out: Transport = { ...t };
  if (t.source === "self_party") { delete out.transporterId; out.truckMode = "manual"; delete out.truckId; }
  if (out.truckMode === "master") delete out.truckNo; else { delete out.truckId; out.truckNo = (out.truckNo ?? "").toUpperCase().replace(/\s/g, ""); }
  return out;
}

function TransportDialog({ title, value, branchId, ch, onSave, onClose, readOnly, partyName }: {
  title: string; value: Transport | null; branchId: string; ch: Choices; onSave: (t: Transport | null) => void; onClose: () => void; readOnly?: boolean; partyName?: string;
}) {
  const [t, setT] = useState<Transport>(value ?? { source: "", truckMode: "master" });
  const transporters = ch.transporters.filter((x) => x.branchId === branchId && (x.active || x.id === t.transporterId));
  const trucks = ch.trucks.filter((x) => x.transporterId === t.transporterId && (x.active || x.id === t.truckId));
  const why = transportWhy(t, false);
  const set = (p: Partial<Transport>) => setT((v) => ({ ...v, ...p }));
  return (
    <Panel open title={title} onClose={onClose} wide={false} footer={!readOnly && <>
      <Button variant="outline" onClick={() => setT({ source: "", truckMode: "master" })}>Clear</Button>
      <Button disabled={!!why} onClick={() => { onSave(cleanTransport(t)); onClose(); }}>Keep on this line</Button>
    </>}>
      <div className="flex flex-wrap gap-4" role="radiogroup" aria-label="Transport source" data-transport-source>
        {[["warehouse", "Warehouse Transport"], ["self_party", "Self Party Transport"]].map(([k, label]) => (
          <label key={k} className="flex items-center gap-2 text-sm">
            <input type="radio" name={`${title}-src`} value={k} checked={t.source === k} disabled={readOnly}
              onChange={() => set(k === "self_party" ? { source: k, transporterId: undefined, transporterName: partyName ?? "", truckMode: "manual", truckId: undefined }
                : { source: k, transporterName: undefined, truckMode: "master", truckNo: undefined })} />{label}
          </label>
        ))}
      </div>
      <div className="grid gap-3 sm:grid-cols-3">
        {t.source === "self_party" ? (
          <Field label="Transporter Name" htmlFor="tp-name"><Input id="tp-name" placeholder="Enter Transporter Name" disabled={readOnly} value={t.transporterName ?? ""} onChange={(e) => set({ transporterName: e.target.value })} /></Field>
        ) : (
          <Field label="Transporter Name" htmlFor="tp-transporter" hint={!t.source ? "Choose Warehouse Transport or Self Party Transport." : transporters.length === 0 ? "No active transporter in Warehouse masters for this branch." : undefined}>
            <Select id="tp-transporter" value={t.transporterId ?? ""} disabled={readOnly || t.source !== "warehouse"} onChange={(e) => {
              const x = ch.transporters.find((y) => y.id === e.target.value);
              set({ transporterId: e.target.value, transporterMobile: x?.mobile ?? t.transporterMobile, truckId: undefined });
            }}>
              <option value="">Select Transporter</option>
              {transporters.map((x) => <option key={x.id} value={x.id}>{x.name}{x.active ? "" : " (closed)"}</option>)}
            </Select>
          </Field>
        )}
        <Field label="Transporter Mobile No." htmlFor="tp-tmobile"><Input id="tp-tmobile" inputMode="numeric" maxLength={10} placeholder="Enter Transporter Mobile No" disabled={readOnly || !t.source} value={t.transporterMobile ?? ""} onChange={(e) => set({ transporterMobile: e.target.value.replace(/\D/g, "") })} /></Field>
        <Field label="Truck No." htmlFor={t.truckMode === "master" ? "tp-truck" : "tp-truckno"}
          action={t.source === "warehouse" && !readOnly ? <button type="button" className="text-[0.8125rem] underline" onClick={() => set(t.truckMode === "master" ? { truckMode: "manual", truckId: undefined } : { truckMode: "master", truckNo: undefined })}>{t.truckMode === "master" ? "Enter Truck Number" : "Select from master"}</button> : undefined}
          hint={t.source === "warehouse" && t.truckMode === "master" && t.transporterId && trucks.length === 0 ? "This transporter has no truck in the master; enter the number." : undefined}>
          {t.truckMode === "master" && t.source === "warehouse" ? (
            <Select id="tp-truck" value={t.truckId ?? ""} disabled={readOnly || !t.transporterId} onChange={(e) => set({ truckId: e.target.value })}>
              <option value="">Select Truck No</option>
              {trucks.map((x) => <option key={x.id} value={x.id}>{x.truckNo}{x.active ? "" : " (closed)"}</option>)}
            </Select>
          ) : (
            <Input id="tp-truckno" placeholder="Enter Truck Number" disabled={readOnly || !t.source} value={t.truckNo ?? ""} onChange={(e) => set({ truckNo: e.target.value.toUpperCase() })} />
          )}
        </Field>
      </div>
      <div className="grid gap-3 sm:grid-cols-4">
        <Field label="Driver Name" htmlFor="tp-driver"><Input id="tp-driver" placeholder="Enter Driver Name" disabled={readOnly || !t.source} value={t.driverName ?? ""} onChange={(e) => set({ driverName: e.target.value })} /></Field>
        <Field label="Driver Mobile No." htmlFor="tp-dmobile"><Input id="tp-dmobile" inputMode="numeric" maxLength={10} placeholder="Enter Driver Mobile No" disabled={readOnly || !t.source} value={t.driverMobile ?? ""} onChange={(e) => set({ driverMobile: e.target.value.replace(/\D/g, "") })} /></Field>
        <Field label="Document Received By" htmlFor="tp-recv"><Input id="tp-recv" placeholder="Enter Receiver Name" disabled={readOnly || !t.source} value={t.receivedBy ?? ""} onChange={(e) => set({ receivedBy: e.target.value })} /></Field>
        <Field label="Receiver Mobile No." htmlFor="tp-rmobile"><Input id="tp-rmobile" inputMode="numeric" maxLength={10} placeholder="Enter Mobile No" disabled={readOnly || !t.source} value={t.receiverMobile ?? ""} onChange={(e) => set({ receiverMobile: e.target.value.replace(/\D/g, "") })} /></Field>
      </div>
      <Why text={why} />
    </Panel>
  );
}

const transportLine = (t: Transport | null | undefined) =>
  t?.source ? `${t.source === "warehouse" ? "Warehouse" : "Self party"}: ${t.transporterName ?? ""}${t.truckNo ? `, ${t.truckNo}` : ""}${t.driverName ? `, ${t.driverName}` : ""}` : "";

// ---------- Gate Pass ----------

type Charge = { issueMode: string; issueDate: string; mailReceipt: string; ewayReceipt: string; discount: string; remarks: string };
const blankCharge = (): Charge => ({ issueMode: "", issueDate: today(), mailReceipt: "0.00", ewayReceipt: "0.00", discount: "0.00", remarks: "" });

/** The rate in force for a product at a godown on a day, as the server finds it. */
export function rateOn(rates: Choices["gpRates"], godownId: string, productId: string, day: string): string | null {
  const r = rates.filter((x) => x.godownId === godownId && x.productId === productId && x.validFrom <= day).sort((a, b) => b.validFrom.localeCompare(a.validFrom))[0];
  return r ? r.rate : null;
}
export function chargeTotals(units: string, rate: string | null, c: Charge) {
  const u = n3(units);
  const amount = rate ? Math.floor((u * Math.round(Number(rate) * 100) + 500) / 1000) : 0; // paise
  const p = (v: string) => Math.round(Number(v || 0) * 100);
  const base = amount + p(c.mailReceipt) + p(c.ewayReceipt);
  return { amount, base, total: base - p(c.discount), discountOver: p(c.discount) > base };
}

function ChargeDialog({ value, units, unit, rate, godown, onSave, onClose, readOnly }: {
  value: Charge | null; units: string; unit: string; rate: string | null; godown: Choices["godowns"][number] | undefined; onSave: (c: Charge | null) => void; onClose: () => void; readOnly?: boolean;
}) {
  const [c, setC] = useState<Charge>(value ?? blankCharge());
  const t = chargeTotals(units, rate, c);
  const modes: [string, string][] = [];
  if (godown?.cashAccountId) modes.push(["cash", `Cash (${godown.cashAccount})`]);
  if (godown?.creditAccountId) modes.push(["credit", `Credit (${godown.creditAccount})`]);
  const neg = ["mailReceipt", "ewayReceipt", "discount"].find((k) => Number(c[k as keyof Charge]) < 0 || Number.isNaN(Number(c[k as keyof Charge] || 0)));
  const why = !rate ? "No gate pass issue rate is set for this product at this warehouse on that date; ask the warehouse manager to add it in Warehouse masters, or leave the charge out."
    : neg ? "Amounts cannot be negative." : t.discountOver ? `The discount cannot be more than the charge, ${money(t.base / 100)}.` : t.total > 0 && !c.issueMode ? (modes.length ? "Select Issue Mode." : "No Cash or Credit ledger is set for this warehouse in Warehouse masters.") : "";
  const set = (p: Partial<Charge>) => setC((v) => ({ ...v, ...p }));
  return (
    <Panel open title="Issue Charge" context={<span>GP Quantity: {units || "0"} {unit}</span>} onClose={onClose} wide={false} footer={!readOnly && <>
      <Button variant="outline" onClick={() => setC(blankCharge())}>Clear</Button>
      {value && <Button variant="outline" onClick={() => { onSave(null); onClose(); }}>Remove charge</Button>}
      <Button disabled={!!why} onClick={() => { onSave(c); onClose(); }}>Keep on this gate pass</Button>
    </>}>
      <div className="grid gap-3 sm:grid-cols-5" data-charge>
        <Field label="Issue Mode" htmlFor="ch-mode"><Select id="ch-mode" value={c.issueMode} disabled={readOnly} onChange={(e) => set({ issueMode: e.target.value })}><option value="">Select Issue Mode</option>{modes.map(([k, l]) => <option key={k} value={k}>{l}</option>)}</Select></Field>
        <DateField id="ch-date" label="Issue Date" value={c.issueDate} disabled={readOnly} onChange={(v) => set({ issueDate: v })} />
        <Ro id="ch-qty" label="GP Quantity" value={`${units || "0"} ${unit}`} />
        <Ro id="ch-rate" label="GP Rate" value={rate ? money(rate) : "Not set"} />
        <Ro id="ch-amount" label="GP Amount" value={money(t.amount / 100)} />
      </div>
      <div className="grid gap-3 sm:grid-cols-5">
        {([["mailReceipt", "Mail Receipt"], ["ewayReceipt", "Eway Receipt"], ["discount", "Less Discount"]] as const).map(([k, label]) => (
          <Field key={k} label={label} htmlFor={`ch-${k}`}><Input id={`ch-${k}`} inputMode="decimal" disabled={readOnly} value={c[k]} onFocus={(e) => e.target.select()} onChange={(e) => set({ [k]: e.target.value })} /></Field>
        ))}
        <Ro id="ch-total" label="Total Receipt" value={money(t.total / 100)} />
        <Field label="Remarks" htmlFor="ch-remarks"><Input id="ch-remarks" placeholder="Enter Remarks" disabled={readOnly} value={c.remarks} onChange={(e) => set({ remarks: e.target.value })} /></Field>
      </div>
      <p className="text-[0.8125rem] text-muted-foreground">Amount = quantity × rate; Total = amount + mail receipt + e-way receipt − discount. Recorded on the gate pass only: nothing posts here; the handling fee bills on the fee bill as before.</p>
      <Why text={why} />
    </Panel>
  );
}

type GPForm = { id: string; docNo: string; gpDate: string; lineId: string; quantity: string; remarks: string; transport: Transport | null; charge: Charge | null };
const blankGP = (): GPForm => ({ id: "", docNo: "", gpDate: today(), lineId: "", quantity: "", remarks: "", transport: null, charge: null });

function GatePassPanel({ o, ch, ctx, readOnly, onClose }: { o: Order; ch: Choices; ctx: React.ReactNode; readOnly: boolean; onClose: () => void }) {
  const { perms } = useCompany();
  const { call, refresh } = useCall();
  const [f, setF] = useState(blankGP);
  const [key, setKey] = useState(newKey);
  const [dlg, setDlg] = useState<"" | "charge" | "info">("");
  const canCreate = !readOnly && o.status === "open" && can(perms, "cnf.order", "CREATE", o.branchId);
  const canEdit = !readOnly && can(perms, "cnf.order", "EDIT", o.branchId);
  const editing = o.gatePasses.find((g) => g.id === f.id);
  const line = o.lines.find((l) => l.id === f.lineId);
  const own = editing && editing.lineId === f.lineId ? n3(editing.quantity) : 0;
  const ownBags = editing && editing.lineId === f.lineId ? editing.bags ?? 0 : 0;
  const leftMt = line ? n3(line.quantity) - n3(line.issued) + own : 0;
  const leftBags = line?.bagKg ? (line.bags ?? 0) - line.issuedBags + ownBags : 0;
  const unit = unitOf(line?.bagKg);
  const godown = ch.godowns.find((g) => g.id === line?.godownId);
  const rate = line && line.godownId ? rateOn(ch.gpRates, line.godownId, line.productId, f.charge?.issueDate || f.gpDate) : null;
  const dirty = JSON.stringify(f) !== JSON.stringify(blankGP());
  const setLine = (id: string) => {
    if ((f.quantity || f.charge) && f.lineId && id !== f.lineId && !window.confirm("Changing the product clears its quantity and issue charge. Go on?")) return;
    setF((v) => ({ ...v, lineId: id, quantity: id === v.lineId ? v.quantity : "", charge: id === v.lineId ? v.charge : null }));
  };
  const save = useMutation({
    mutationFn: () => call(f.id ? `sale-orders/${o.id}/gate-passes/${f.id}` : `sale-orders/${o.id}/gate-passes`, f.id ? "PUT" : "POST",
      { lineId: f.lineId, docNo: f.docNo, gpDate: f.gpDate, quantity: f.quantity, remarks: f.remarks, transport: f.transport, charge: f.charge }, f.id ? undefined : key),
    onSuccess: () => { toast.success(f.id ? "Gate pass updated." : "Gate pass issued. No stock moved."); setF(blankGP()); setKey(newKey()); refresh(); },
  });
  const cancel = useMutation({
    mutationFn: ({ id, reason }: { id: string; reason: string }) => call(`gate-passes/${id}/cancel`, "POST", { reason }),
    onSuccess: () => { toast.success("Gate pass cancelled."); refresh(); },
  });
  const err = fieldErrors(save.error);
  const q = Number(f.quantity);
  const lockedChild = !!editing && editing.children > 0;
  const maxText = line ? (line.bagKg ? `${leftBags} Bag (${f3(leftMt)} MT)` : `${f3(leftMt)} MT`) : "";
  const lineWhy = !f.lineId ? "Select Product." : "";
  const qtyWhy = lineWhy || (!f.quantity.trim() || !(q > 0) ? "Enter the quantity." : line?.bagKg && !Number.isInteger(q) ? "Give whole bags."
    : n3(aUnit(f.quantity, line?.bagKg)) > leftMt ? `This line has ${maxText} left for gate passes.` : "");
  const why = !(f.id ? canEdit : canCreate) ? (readOnly ? "View mode." : "You may not issue gate passes here.") : !f.docNo.trim() ? "Enter GP Number." : !f.gpDate ? "Give the GP date."
    : f.gpDate < o.receivedDate ? `The GP date cannot be before the order was received, ${dmy(o.receivedDate)}.` : qtyWhy || transportWhy(f.transport, true);
  const chargeWhy = qtyWhy ? `Issue Charge waits: ${qtyWhy}` : "";
  const infoWhy = lineWhy ? `GP Info waits: ${lineWhy}` : "";
  const gps = o.gatePasses;
  const tot = { order: o.lines.reduce((a, l) => a + n3(l.quantity), 0), issued: gps.filter((g) => g.status !== "cancelled").reduce((a, g) => a + (g.status === "short" ? n3(g.lifted) : n3(g.quantity)), 0) };
  const sameBag = o.lines.every((l) => l.bagKg) ? "" : "";
  void sameBag;
  return (
    <Panel open title="Gate Pass" context={ctx} onClose={() => { if (!dirty || window.confirm("Throw away the gate pass you were entering?")) onClose(); }}>
      {(canCreate || canEdit) && (
        <>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-6" data-gp-form>
            <Field label="GP Number" htmlFor="gp-doc" error={err.docNo}><Input id="gp-doc" placeholder="Enter GP Number" maxLength={40} value={f.docNo} onChange={(e) => setF((v) => ({ ...v, docNo: e.target.value }))} /></Field>
            <DateField id="gp-date" label="GP Date" value={f.gpDate} error={err.gpDate} disabled={lockedChild} onChange={(v) => setF((x) => ({ ...x, gpDate: v }))} />
            <Field label="Product" htmlFor="gp-line" error={err.lineId} hint={lockedChild ? "Lifted, packed or dispatched: the product, quantity and date stay." : o.lines.length === 0 ? "No product line on this order." : undefined}>
              <Select id="gp-line" value={f.lineId} disabled={lockedChild} onChange={(e) => setLine(e.target.value)}>
                <option value="">Select Product</option>
                {o.lines.map((l) => {
                  const lm = n3(l.quantity) - n3(l.issued) + (editing?.lineId === l.id ? n3(editing.quantity) : 0);
                  const lb = (l.bags ?? 0) - l.issuedBags + (editing?.lineId === l.id ? editing.bags ?? 0 : 0);
                  return <option key={l.id} value={l.id} disabled={lm <= 0 && l.id !== f.lineId}>{l.product}{l.bagKg ? ` · Bag ${Number(l.bagKg)} kg` : ""} · {l.godown ?? ""} (available {l.bagKg ? `${lb} Bag` : `${f3(lm)} MT`})</option>;
                })}
              </Select>
            </Field>
            <Field label={`Qty (${unit})`} htmlFor="gp-qty" error={err.quantity} hint={line ? <span data-max>Max {maxText}</span> : undefined}>
              <Input id="gp-qty" inputMode="decimal" placeholder="Enter Quantity" disabled={!f.lineId || lockedChild} value={f.quantity} onChange={(e) => setF((v) => ({ ...v, quantity: e.target.value }))} />
            </Field>
            <Ro id="gp-aqty" label="Qty (A. Unit)" value={`${aUnit(f.quantity, line?.bagKg)} MT`} />
            <Field label="Remarks" htmlFor="gp-remarks" error={err.remarks}><Input id="gp-remarks" placeholder="Enter Remarks" value={f.remarks} onChange={(e) => setF((v) => ({ ...v, remarks: e.target.value }))} /></Field>
          </div>
          <div className="flex flex-wrap items-start gap-2">
            <div><Button variant="outline" id="gp-charge" disabled={!!chargeWhy} onClick={() => setDlg("charge")}>Issue Charge{f.charge ? ` (${money(chargeTotals(f.quantity, rate, f.charge).total / 100)})` : ""}</Button><Why text={chargeWhy} /></div>
            <div><Button variant="outline" id="gp-info" disabled={!!infoWhy} onClick={() => setDlg("info")}>GP Info{f.transport?.source ? ` (${f.transport.truckNo ?? ch.trucks.find((x) => x.id === f.transport?.truckId)?.truckNo ?? "set"})` : ""}</Button><Why text={infoWhy} /></div>
            <div className="ml-auto flex flex-wrap items-center gap-2">
              <Why text={why} id="gp-why" />
              <Button variant="outline" onClick={() => { setF(blankGP()); save.reset(); }}>{f.id ? "Cancel Edit" : "Clear"}</Button>
              <Button disabled={!!why || save.isPending} onClick={() => save.mutate()}>{f.id ? "Update" : "Add"}</Button>
            </div>
          </div>
          {Object.keys(err).filter((k) => k.startsWith("charge.") || k.startsWith("transport.")).map((k) => <Alert key={k} tone="error">{err[k]}</Alert>)}
          {save.error && !Object.keys(err).length && <Alert tone="error">{errorMessage(save.error)}</Alert>}
          <Divider />
        </>
      )}
      <div className="overflow-x-auto">
        <Table>
          <THead><TR><TH>Sr. No.</TH><TH>GP Number</TH><TH>GP Date</TH><TH>Product Name</TH><TH className="text-right">Qty (Unit)</TH><TH className="text-right">Qty (A. Unit)</TH><TH>Remarks</TH><TH>Charge</TH><TH>Transport</TH><TH>Status</TH><TH className="sticky right-0 bg-card">Action</TH></TR></THead>
          <tbody>
            {gps.length === 0 && <TR><TD colSpan={11}>No gate pass yet.</TD></TR>}
            {gps.map((g, i) => (
              <TR key={g.id} data-gp={g.docNo ?? g.gpNo} aria-selected={f.id === g.id} className={f.id === g.id ? "bg-primary/10" : undefined}>
                <TD>{i + 1}</TD><TD>{g.docNo ?? "—"}<div className="text-[0.75rem] text-muted-foreground">{g.gpNo}</div></TD><TD>{dmy(g.gpDate)}</TD><TD>{g.product}</TD>
                <TD className="text-right tabular-nums">{unitText(g.quantity, g.bags, g.bagKg)}</TD><TD className="text-right tabular-nums">{Number(g.quantity).toFixed(3)} MT</TD>
                <TD>{g.remarks ?? ""}</TD>
                <TD className="tabular-nums" data-gp-charge>{g.totalReceipt ? `${g.issueMode === "cash" ? "Cash" : g.issueMode === "credit" ? "Credit" : ""} ${money(g.totalReceipt)} (${money(g.gpRate)} × qty = ${money(g.gpAmount)})` : "—"}</TD>
                <TD>{transportLine(g.transport)}</TD><TD>{GP_STATUS[g.status] ?? g.status}</TD>
                <TD className="sticky right-0 bg-card">
                  <div className="flex gap-1">
                    {canEdit && g.status === "open" && <Button size="sm" variant="outline" onClick={() => {
                      if (dirty && f.id !== g.id && !window.confirm("Leave the gate pass you were entering?")) return;
                      setF({ id: g.id, docNo: g.docNo ?? "", gpDate: g.gpDate, lineId: g.lineId ?? "", quantity: unitQty(g.quantity, g.bags, g.bagKg), remarks: g.remarks ?? "", transport: g.transport,
                        charge: g.totalReceipt ? { issueMode: g.issueMode ?? "", issueDate: g.issueDate ?? g.gpDate, mailReceipt: money(g.mailReceipt), ewayReceipt: money(g.ewayReceipt), discount: money(g.discount), remarks: g.chargeRemarks ?? "" } : null });
                    }}>Edit</Button>}
                    {!readOnly && g.status === "open" && can(perms, "cnf.order", "APPROVE", o.branchId) && (
                      <Button size="sm" variant="outline" disabled={g.children > 0} title={g.children > 0 ? "Goods were lifted, packed or dispatched on it; close it short on its gate pass page instead." : undefined}
                        onClick={() => { const reason = window.prompt("Why cancel this gate pass?"); if (reason) cancel.mutate({ id: g.id, reason }); }}>Cancel</Button>
                    )}
                  </div>
                </TD>
              </TR>
            ))}
          </tbody>
        </Table>
      </div>
      {cancel.error && <Alert tone="error">{errorMessage(cancel.error)}</Alert>}
      <div className="grid gap-2 sm:grid-cols-3" data-gp-totals>
        <Total label="Release Order Total Qty" value={`${f3(tot.order)} MT`} />
        <Total label="Gate Pass Issued Qty" value={`${f3(tot.issued)} MT`} />
        <Total label="Gate Pass Remaining Qty" value={`${f3(tot.order - tot.issued)} MT`} />
      </div>
      <p className="text-[0.8125rem] text-muted-foreground">A gate pass lets the truck in and reserves the quantity on the order; it moves no stock. The lifting certificate takes the book stock out and the packing slip the physical stock.</p>
      {dlg === "charge" && line && <ChargeDialog value={f.charge} units={f.quantity} unit={unit} rate={rate} godown={godown} readOnly={!(f.id ? canEdit : canCreate)}
        onSave={(c) => setF((v) => ({ ...v, charge: c }))} onClose={() => setDlg("")} />}
      {dlg === "info" && <TransportDialog title="GP Info" value={f.transport} branchId={o.branchId} ch={ch} partyName={o.partyName} readOnly={!(f.id ? canEdit : canCreate)}
        onSave={(t) => setF((v) => ({ ...v, transport: t }))} onClose={() => setDlg("")} />}
    </Panel>
  );
}

function Total({ label, value }: { label: string; value: string }) {
  return <div className="rounded-lg border px-3 py-2"><div className="text-[0.75rem] text-muted-foreground">{label}</div><div className="font-medium tabular-nums">{value}</div></div>;
}

// ---------- Lift Certificate ----------

type LCForm = { id: string; gatePassId: string; docNo: string; lcDate: string; quantity: string; remarks: string; transport: Transport | null };
const blankLC = (): LCForm => ({ id: "", gatePassId: "", docNo: "", lcDate: today(), quantity: "", remarks: "", transport: null });

function LiftPanel({ o, ch, ctx, readOnly, onClose }: { o: Order; ch: Choices; ctx: React.ReactNode; readOnly: boolean; onClose: () => void }) {
  const { perms, href } = useCompany();
  const { call, refresh } = useCall();
  const [f, setF] = useState(blankLC);
  const [info, setInfo] = useState(false);
  const canCreate = !readOnly && can(perms, "cnf.stock", "CREATE", o.branchId);
  const canEdit = !readOnly && can(perms, "cnf.stock", "EDIT", o.branchId);
  const editing = o.liftings.find((l) => l.id === f.id);
  const gp = o.gatePasses.find((g) => g.id === f.gatePassId);
  const pending = o.gatePasses.filter((g) => (g.status === "open" && n3(g.lifted) < n3(g.quantity)) || g.id === editing?.gatePassId);
  const leftMt = gp ? n3(gp.quantity) - n3(gp.lifted) : 0;
  const leftBags = gp?.bagKg ? (gp.bags ?? Math.round(bagsOf(gp.quantity, gp.bagKg))) - gp.liftedBags : 0;
  const dirty = JSON.stringify(f) !== JSON.stringify(blankLC());
  const pickGP = (id: string) => {
    if (f.quantity && f.gatePassId && id !== f.gatePassId && !window.confirm("Changing the gate pass clears the quantity and the LC Info carried from it. Go on?")) return;
    const g = o.gatePasses.find((x) => x.id === id);
    setF((v) => ({ ...v, gatePassId: id, quantity: id === v.gatePassId ? v.quantity : "", transport: g?.transport ?? null }));
  };
  const save = useMutation({
    mutationFn: () => f.id ? call(`liftings/${f.id}`, "PUT", { docNo: f.docNo, remarks: f.remarks, transport: f.transport })
      : call(`gate-passes/${f.gatePassId}/liftings`, "POST", { lcDate: f.lcDate, unitQuantity: f.quantity, docNo: f.docNo, remarks: f.remarks, transport: f.transport }),
    onSuccess: () => { toast.success(f.id ? "Lift certificate updated." : "Lift certificate entered: the book stock went down."); setF(blankLC()); refresh(); },
  });
  const cancel = useMutation({ mutationFn: ({ id, reason }: { id: string; reason: string }) => call(`liftings/${id}/cancel`, "POST", { reason }), onSuccess: () => { toast.success("Lift certificate cancelled."); refresh(); } });
  const err = fieldErrors(save.error);
  const q = Number(f.quantity);
  const maxText = gp ? (gp.bagKg ? `${leftBags} Bag (${f3(leftMt)} MT)` : `${f3(leftMt)} MT`) : "";
  const gpWhy = pending.length === 0 && !f.id ? "No gate pass of this order has anything left to lift." : !f.gatePassId ? "Select Gate Pass." : "";
  const why = !(f.id ? canEdit : canCreate) ? (readOnly ? "View mode." : "You may not enter lift certificates here.") : gpWhy || (!f.docNo.trim() ? "Enter LC Number." : f.id ? transportWhy(f.transport, false)
    : !f.lcDate ? "Give the LC date." : gp && f.lcDate < gp.gpDate ? `The LC date cannot be before the gate pass, ${dmy(gp.gpDate)}.` : !(q > 0) ? "Enter the quantity."
      : gp?.bagKg && !Number.isInteger(q) ? "Give whole bags." : n3(aUnit(f.quantity, gp?.bagKg)) > leftMt ? `This gate pass has ${maxText} left to lift.` : transportWhy(f.transport, false));
  const live = o.liftings.filter((l) => !l.cancelled);
  const tot = { gp: o.gatePasses.filter((g) => g.status !== "cancelled").reduce((a, g) => a + n3(g.quantity), 0), lc: live.reduce((a, l) => a + n3(l.quantity), 0) };
  return (
    <Panel open title="Lift Certificate" context={ctx} onClose={() => { if (!dirty || window.confirm("Throw away the lift certificate you were entering?")) onClose(); }}>
      {(canCreate || canEdit) && (
        <>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-6" data-lc-form>
            <Field label="Pending GP No. and Date" htmlFor="lc-gp" error={err.gatePassId} hint={f.id ? "Saved: the gate pass stays." : undefined}>
              <Select id="lc-gp" value={f.gatePassId} disabled={!!f.id} onChange={(e) => pickGP(e.target.value)}>
                <option value="">Select Gate Pass</option>
                {pending.map((g) => <option key={g.id} value={g.id}>{g.docNo ?? g.gpNo} · {dmy(g.gpDate)} · {g.product} (left {g.bagKg ? `${(g.bags ?? 0) - g.liftedBags} Bag` : `${f3(n3(g.quantity) - n3(g.lifted))} MT`})</option>)}
              </Select>
            </Field>
            <Field label="LC No." htmlFor="lc-doc" error={err.docNo}><Input id="lc-doc" placeholder="Enter LC Number" maxLength={40} value={f.docNo} onChange={(e) => setF((v) => ({ ...v, docNo: e.target.value }))} /></Field>
            <DateField id="lc-date" label="LC Date" value={f.lcDate} error={err.lcDate} disabled={!!f.id} hint={f.id ? "Took the book stock out on this date; cancel and enter again to change it." : undefined} onChange={(v) => setF((x) => ({ ...x, lcDate: v }))} />
            <Ro id="lc-product" label="Product" value={gp ? `${gp.product}${gp.bagKg ? ` · Bag ${Number(gp.bagKg)} kg` : ""}` : editing ? editing.product : "Select Gate Pass first"} />
            <Field label={`Qty (${unitOf(gp?.bagKg ?? editing?.bagKg)})`} htmlFor="lc-qty" error={err.quantity} hint={f.id ? "Took the book stock out; cancel and enter again to change it." : gp ? <span data-max>Max {maxText}</span> : undefined}>
              <Input id="lc-qty" inputMode="decimal" placeholder="Enter Quantity" disabled={!f.gatePassId || !!f.id} value={f.quantity} onChange={(e) => setF((v) => ({ ...v, quantity: e.target.value }))} />
            </Field>
            <Ro id="lc-aqty" label="Qty (A. Unit)" value={`${aUnit(f.quantity, gp?.bagKg ?? editing?.bagKg)} MT`} />
          </div>
          <div className="flex flex-wrap items-start gap-2">
            <div><Button variant="outline" id="lc-info" disabled={!f.gatePassId} onClick={() => setInfo(true)}>LC Info{f.transport?.source ? " (set)" : ""}</Button><Why text={f.gatePassId ? "" : "LC Info waits: Select Gate Pass."} /></div>
            <Field label="Remarks" htmlFor="lc-remarks" error={err.remarks}><Input id="lc-remarks" placeholder="Enter Remarks" value={f.remarks} onChange={(e) => setF((v) => ({ ...v, remarks: e.target.value }))} /></Field>
            <div className="ml-auto flex flex-wrap items-center gap-2">
              <Why text={why} />
              <Button variant="outline" onClick={() => { setF(blankLC()); save.reset(); }}>{f.id ? "Cancel Edit" : "Clear"}</Button>
              <Button disabled={!!why || save.isPending} onClick={() => save.mutate()}>{f.id ? "Update" : "Add"}</Button>
            </div>
          </div>
          {Object.keys(err).filter((k) => k.startsWith("transport.")).map((k) => <Alert key={k} tone="error">{err[k]}</Alert>)}
          {save.error && !Object.keys(err).length && <Alert tone="error">{errorMessage(save.error)}</Alert>}
          <Divider />
        </>
      )}
      <div className="overflow-x-auto">
        <Table>
          <THead><TR><TH>Sr. No.</TH><TH>Pending GP No. and Date</TH><TH>LC No.</TH><TH>LC Date</TH><TH>Product Name</TH><TH className="text-right">Qty (Unit)</TH><TH className="text-right">Qty (A. Unit)</TH><TH>Remarks</TH><TH>Status</TH><TH className="sticky right-0 bg-card">Action</TH></TR></THead>
          <tbody>
            {o.liftings.length === 0 && <TR><TD colSpan={10}>No lift certificate yet.</TD></TR>}
            {o.liftings.map((l, i) => (
              <TR key={l.id} data-lc={l.docNo ?? l.lcNo} aria-selected={f.id === l.id} className={f.id === l.id ? "bg-primary/10" : l.cancelled ? "opacity-60" : undefined}>
                <TD>{i + 1}</TD><TD>{l.gpDocNo ?? l.gpNo} · {dmy(l.gpDate)}</TD><TD>{l.docNo ?? "—"}<div className="text-[0.75rem] text-muted-foreground">{l.lcNo}</div></TD><TD>{dmy(l.lcDate)}</TD>
                <TD>{l.product}</TD><TD className="text-right tabular-nums">{unitText(l.quantity, l.bags, l.bagKg)}</TD><TD className="text-right tabular-nums">{Number(l.quantity).toFixed(3)} MT</TD>
                <TD>{l.remarks ?? ""}</TD><TD>{l.cancelled ? `Cancelled: ${l.cancelReason}` : l.billed ? "Billed" : "Active"}</TD>
                <TD className="sticky right-0 bg-card">
                  <div className="flex gap-1">
                    {canEdit && !l.cancelled && <Button size="sm" variant="outline" onClick={() => setF({ id: l.id, gatePassId: l.gatePassId, docNo: l.docNo ?? "", lcDate: l.lcDate, quantity: unitQty(l.quantity, l.bags, l.bagKg), remarks: l.remarks ?? "", transport: l.transport })}>Edit</Button>}
                    {!readOnly && !l.cancelled && can(perms, "cnf.stock", "APPROVE", o.branchId) && <Button size="sm" variant="outline" disabled={l.billed} title={l.billed ? "On a fee bill; correct the bill with a credit note." : undefined}
                      onClick={() => { const reason = window.prompt("Why cancel this lift certificate?"); if (reason) cancel.mutate({ id: l.id, reason }); }}>Cancel</Button>}
                  </div>
                </TD>
              </TR>
            ))}
          </tbody>
        </Table>
      </div>
      {cancel.error && <Alert tone="error">{errorMessage(cancel.error)}</Alert>}
      <div className="grid gap-2 sm:grid-cols-3" data-lc-totals>
        <Total label="Gate Pass Total Qty" value={`${f3(tot.gp)} MT`} />
        <Total label="Lifting Certificate Qty" value={`${f3(tot.lc)} MT`} />
        <Total label="Remaining Qty" value={`${f3(tot.gp - tot.lc)} MT`} />
      </div>
      <p className="text-[0.8125rem] text-muted-foreground">A partial lift leaves the rest of the gate pass to lift. Packing slips (physical loading) stay a step of their own on each <Link className="underline" href={href("cnf/gate-passes")}>gate pass</Link>.</p>
      {info && <TransportDialog title="LC Info" value={f.transport} branchId={o.branchId} ch={ch} partyName={o.partyName} readOnly={!(f.id ? canEdit : canCreate)}
        onSave={(t) => setF((v) => ({ ...v, transport: t }))} onClose={() => setInfo(false)} />}
    </Panel>
  );
}

// ---------- Delivery Challan ----------

type DCForm = { id: string; gatePassId: string; docNo: string; dcDate: string; quantity: string; remarks: string; transport: Transport | null; consigneeId: string; consignorId: string };

function ChallanPanel({ o, ch, ctx, readOnly, onClose }: { o: Order; ch: Choices; ctx: React.ReactNode; readOnly: boolean; onClose: () => void }) {
  const { perms } = useCompany();
  const { call, refresh } = useCall();
  const blank = (): DCForm => ({ id: "", gatePassId: "", docNo: "", dcDate: today(), quantity: "", remarks: "", transport: null, consigneeId: o.partyId, consignorId: o.partyId });
  const [f, setF] = useState(blank);
  const [key, setKey] = useState(newKey);
  const [dlg, setDlg] = useState<"" | "info" | "consignee" | "consignor">("");
  const canCreate = !readOnly && can(perms, "cnf.stock", "CREATE", o.branchId);
  const canEdit = !readOnly && can(perms, "cnf.stock", "EDIT", o.branchId);
  const editing = o.challans.find((c) => c.id === f.id);
  const room = (g: GatePass) => Math.min(n3(g.lifted), n3(g.packed)) - n3(g.dispatched) + (editing?.gatePassId === g.id ? n3(editing.quantity) : 0);
  const gp = o.gatePasses.find((g) => g.id === f.gatePassId);
  const live = o.gatePasses.filter((g) => g.status !== "cancelled");
  const leftMt = gp ? room(gp) : 0;
  const parties = ch.parties.filter((p) => p.principalId === o.principalId);
  const party = (id: string, name?: string, addr?: string | null) => { const p = parties.find((x) => x.id === id); return { name: p ? `${p.name} (${p.code})` : name ?? "", addr: p ? p.address ?? "" : addr ?? "" }; };
  const dirty = JSON.stringify(f) !== JSON.stringify(blank());
  const pre = (g: GatePass) => n3(g.lifted) === 0 && n3(g.packed) === 0 ? "needs its lift certificate and packing slip" : n3(g.lifted) === 0 ? "needs its lift certificate" : n3(g.packed) === 0 ? "needs its packing slip" : "";
  const pickGP = (id: string) => {
    if (f.quantity && f.gatePassId && id !== f.gatePassId && !window.confirm("Changing the gate pass clears the quantity and the DC Info carried from it. Go on?")) return;
    const g = o.gatePasses.find((x) => x.id === id);
    setF((v) => ({ ...v, gatePassId: id, quantity: id === v.gatePassId ? v.quantity : "", transport: g?.transport ?? null }));
  };
  const save = useMutation({
    mutationFn: () => call(f.id ? `challans/${f.id}` : `gate-passes/${f.gatePassId}/challans`, f.id ? "PUT" : "POST",
      { docNo: f.docNo, dcDate: f.dcDate, quantity: f.quantity, remarks: f.remarks, consigneeId: f.consigneeId, consignorId: f.consignorId, transport: f.transport }, f.id ? undefined : key),
    onSuccess: () => { toast.success(f.id ? "Delivery challan updated." : "Delivery challan entered. No stock moved."); setF(blank()); setKey(newKey()); refresh(); },
  });
  const cancel = useMutation({ mutationFn: ({ id, reason }: { id: string; reason: string }) => call(`challans/${id}/cancel`, "POST", { reason }), onSuccess: () => { toast.success("Delivery challan cancelled."); refresh(); } });
  const err = fieldErrors(save.error);
  const q = Number(f.quantity);
  const maxText = gp ? (gp.bagKg ? `${Math.floor(bagsOf(f3(Math.max(leftMt, 0)), gp.bagKg))} Bag (${f3(leftMt)} MT)` : `${f3(leftMt)} MT`) : "";
  const gpWhy = !f.gatePassId ? "Select Gate Pass." : gp && pre(gp) && leftMt <= 0 ? `This gate pass ${pre(gp)} first.` : leftMt <= 0 ? "Everything lifted and loaded on this gate pass is already on a delivery challan." : "";
  const why = !(f.id ? canEdit : canCreate) ? (readOnly ? "View mode." : "You may not enter delivery challans here.") : gpWhy || (!f.docNo.trim() ? "Enter DC Number." : !f.dcDate ? "Give the DC date."
    : gp && f.dcDate < gp.gpDate ? `The DC date cannot be before the gate pass, ${dmy(gp.gpDate)}.` : !(q > 0) ? "Enter the quantity." : gp?.bagKg && !Number.isInteger(q) ? "Give whole bags."
      : n3(aUnit(f.quantity, gp?.bagKg)) > leftMt ? `This gate pass has ${maxText} lifted and loaded but not on a delivery challan.` : !f.consigneeId ? "Select the consignee." : !f.consignorId ? "Select the consignor." : transportWhy(f.transport, false));
  const liveDC = o.challans.filter((c) => !c.cancelled);
  const tot = { gp: live.reduce((a, g) => a + n3(g.quantity), 0), dc: liveDC.reduce((a, c) => a + n3(c.quantity), 0) };
  const ce = party(f.consigneeId, editing?.consigneeName, editing?.consigneeAddress), cr = party(f.consignorId, editing?.consignorName, editing?.consignorAddress);
  return (
    <Panel open title="Delivery Challan" context={ctx} onClose={() => { if (!dirty || window.confirm("Throw away the delivery challan you were entering?")) onClose(); }}>
      {(canCreate || canEdit) && (
        <>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-6" data-dc-form>
            <Field label="Pending GP No. and Date" htmlFor="dc-gp" error={err.gatePassId} hint={gp && pre(gp) ? <span data-precondition>This gate pass {pre(gp)}.</span> : undefined}>
              <Select id="dc-gp" value={f.gatePassId} disabled={!!f.id} onChange={(e) => pickGP(e.target.value)}>
                <option value="">Select Gate Pass</option>
                {live.filter((g) => room(g) > 0 || g.id === f.gatePassId || pre(g)).map((g) => <option key={g.id} value={g.id}>{g.docNo ?? g.gpNo} · {dmy(g.gpDate)} · {g.product} ({pre(g) || `ready ${g.bagKg ? `${Math.floor(bagsOf(f3(room(g)), g.bagKg))} Bag` : `${f3(room(g))} MT`}`})</option>)}
              </Select>
            </Field>
            <Field label="DC No." htmlFor="dc-doc" error={err.docNo}><Input id="dc-doc" placeholder="Enter DC Number" maxLength={40} value={f.docNo} onChange={(e) => setF((v) => ({ ...v, docNo: e.target.value }))} /></Field>
            <DateField id="dc-date" label="DC Date" value={f.dcDate} error={err.dcDate} onChange={(v) => setF((x) => ({ ...x, dcDate: v }))} />
            <Ro id="dc-product" label="Product" value={gp ? `${gp.product}${gp.bagKg ? ` · Bag ${Number(gp.bagKg)} kg` : ""}` : "Select Gate Pass first"} />
            <Field label={`Qty (${unitOf(gp?.bagKg)})`} htmlFor="dc-qty" error={err.quantity} hint={gp ? <span data-max>Max {maxText}</span> : undefined}>
              <Input id="dc-qty" inputMode="decimal" placeholder="Enter Quantity" disabled={!f.gatePassId} value={f.quantity} onChange={(e) => setF((v) => ({ ...v, quantity: e.target.value }))} />
            </Field>
            <Ro id="dc-aqty" label="Qty (A. Unit)" value={`${aUnit(f.quantity, gp?.bagKg)} MT`} />
          </div>
          <div className="flex flex-wrap items-start gap-2">
            <div><Button variant="outline" id="dc-info" disabled={!f.gatePassId} onClick={() => setDlg("info")}>DC Info{f.transport?.source ? " (set)" : ""}</Button><Why text={f.gatePassId ? "" : "DC Info waits: Select Gate Pass."} /></div>
            <Field label="Remarks" htmlFor="dc-remarks" error={err.remarks}><Input id="dc-remarks" placeholder="Enter Remarks" value={f.remarks} onChange={(e) => setF((v) => ({ ...v, remarks: e.target.value }))} /></Field>
          </div>
          <Divider />
          <div className="grid gap-3 lg:grid-cols-3" data-dc-parties>
            <div className="space-y-2" data-role="warehousing">
              <Ro id="dc-wh" label="Warehousing Party Name" value={`${o.partyName} (${o.partyCode})`} hint="From the order." />
              <Field label="Warehousing Party Address" htmlFor="dc-wh-addr"><Textarea id="dc-wh-addr" readOnly rows={2} className="bg-muted/40" value={o.partyAddress ?? ""} /></Field>
            </div>
            {([["consignee", "Consignee", ce, err.consigneeId], ["consignor", "Consignor", cr, err.consignorId]] as const).map(([k, label, p, e]) => (
              <div key={k} className="space-y-2" data-role={k}>
                <Field label={`${label} Name`} htmlFor={`dc-${k}`} error={e}>
                  <div className="flex gap-2"><Input id={`dc-${k}`} readOnly className="bg-muted/40" value={p.name || `No ${k} selected`} /><Button variant="outline" aria-label={`Select ${k}`} onClick={() => setDlg(k)}>Select</Button></div>
                </Field>
                <Field label={`${label} Address`} htmlFor={`dc-${k}-addr`}><Textarea id={`dc-${k}-addr`} readOnly rows={2} className="bg-muted/40" value={p.addr} /></Field>
              </div>
            ))}
          </div>
          <div className="flex flex-wrap items-center justify-end gap-2">
            <Why text={why} />
            <Button variant="outline" onClick={() => { setF(blank()); save.reset(); }}>{f.id ? "Cancel Edit" : "Clear"}</Button>
            <Button disabled={!!why || save.isPending} onClick={() => save.mutate()}>{f.id ? "Update" : "Add"}</Button>
          </div>
          {Object.keys(err).filter((k) => k.startsWith("transport.")).map((k) => <Alert key={k} tone="error">{err[k]}</Alert>)}
          {save.error && !Object.keys(err).length && <Alert tone="error">{errorMessage(save.error)}</Alert>}
          <Divider />
        </>
      )}
      <div className="overflow-x-auto">
        <Table>
          <THead><TR><TH>Sr. No.</TH><TH>Pending GP No. and Date</TH><TH>DC No.</TH><TH>DC Date</TH><TH>Product Name</TH><TH className="text-right">Qty (Unit)</TH><TH className="text-right">Qty (A. Unit)</TH><TH>Warehousing Party</TH><TH>Consignee Name</TH><TH>Consignor Name</TH><TH>Remarks</TH><TH className="sticky right-0 bg-card">Action</TH></TR></THead>
          <tbody>
            {o.challans.length === 0 && <TR><TD colSpan={12}>No delivery challan yet.</TD></TR>}
            {o.challans.map((c, i) => (
              <TR key={c.id} data-dc={c.docNo} aria-selected={f.id === c.id} className={f.id === c.id ? "bg-primary/10" : c.cancelled ? "opacity-60" : undefined}>
                <TD>{i + 1}</TD><TD>{c.gpDocNo ?? c.gpNo} · {dmy(c.gpDate)}</TD><TD>{c.docNo}<div className="text-[0.75rem] text-muted-foreground">{c.dcNo}</div></TD><TD>{dmy(c.dcDate)}</TD><TD>{c.product}</TD>
                <TD className="text-right tabular-nums">{unitText(c.quantity, c.bags, c.bagKg)}</TD><TD className="text-right tabular-nums">{Number(c.quantity).toFixed(3)} MT</TD>
                <TD>{c.whPartyName}</TD><TD>{c.consigneeName}</TD><TD>{c.consignorName}</TD><TD>{c.cancelled ? `Cancelled: ${c.cancelReason}` : c.remarks ?? ""}</TD>
                <TD className="sticky right-0 bg-card">
                  <div className="flex gap-1">
                    {canEdit && !c.cancelled && <Button size="sm" variant="outline" onClick={() => setF({ id: c.id, gatePassId: c.gatePassId, docNo: c.docNo, dcDate: c.dcDate, quantity: unitQty(c.quantity, c.bags, c.bagKg), remarks: c.remarks ?? "", transport: c.transport, consigneeId: c.consigneeId, consignorId: c.consignorId })}>Edit</Button>}
                    {!readOnly && !c.cancelled && can(perms, "cnf.stock", "APPROVE", o.branchId) && <Button size="sm" variant="outline" onClick={() => { const reason = window.prompt("Why cancel this delivery challan?"); if (reason) cancel.mutate({ id: c.id, reason }); }}>Cancel</Button>}
                  </div>
                </TD>
              </TR>
            ))}
          </tbody>
        </Table>
      </div>
      {cancel.error && <Alert tone="error">{errorMessage(cancel.error)}</Alert>}
      <div className="grid gap-2 sm:grid-cols-3" data-dc-totals>
        <Total label="Gate Pass Total Qty" value={`${f3(tot.gp)} MT`} />
        <Total label="Delivery Challan Qty" value={`${f3(tot.dc)} MT`} />
        <Total label="Delivery Challan Remaining Qty" value={`${f3(tot.gp - tot.dc)} MT`} />
      </div>
      <p className="text-[0.8125rem] text-muted-foreground">A delivery challan moves no stock: it stays within what was both lifted (lift certificate, book stock) and loaded (packing slip, physical stock) on its gate pass.</p>
      {dlg === "info" && <TransportDialog title="DC Info" value={f.transport} branchId={o.branchId} ch={ch} partyName={o.partyName} readOnly={!(f.id ? canEdit : canCreate)}
        onSave={(t) => setF((v) => ({ ...v, transport: t }))} onClose={() => setDlg("")} />}
      {(dlg === "consignee" || dlg === "consignor") && <PartyLookup role="dc" title={dlg === "consignee" ? "Consignee lookup" : "Consignor lookup"} parties={parties}
        onPick={(p) => { setF((v) => ({ ...v, [dlg === "consignee" ? "consigneeId" : "consignorId"]: p.id })); setDlg(""); }} onClose={() => setDlg("")} />}
    </Panel>
  );
}

// ---------- Reconciliation ----------

function ReconPanel({ o, ctx, readOnly, onClose }: { o: Order; ctx: React.ReactNode; readOnly: boolean; onClose: () => void }) {
  const { perms } = useCompany();
  const { call, refresh } = useCall();
  const init = { orderType: o.orderType, reconApplicable: o.reconApplicable ? "yes" : "no", orderNo: o.orderNo, orderDate: o.orderDate, invoiceNo: o.invoiceNo ?? "", invoiceDate: o.invoiceDate ?? "" };
  const [f, setF] = useState(init);
  const save = useMutation({
    mutationFn: () => call(`sale-orders/${o.id}/recon`, "PUT", { ...f, reconApplicable: f.reconApplicable === "yes", updatedAt: o.updatedAtRaw ?? "" }),
    onSuccess: () => { toast.success("Reconciliation saved."); refresh(); onClose(); },
  });
  const close = useMutation({
    mutationFn: (reason: string) => call(`orders/${o.id}/close`, "POST", { reason }),
    onSuccess: () => { toast.success("Sale order closed short."); refresh(); },
  });
  const err = fieldErrors(save.error);
  const set = (p: Partial<typeof f>) => setF((v) => ({ ...v, ...p }));
  const why = readOnly ? "Read only." : !f.orderType ? "Select Type Of Order." : !f.reconApplicable ? "Select Recon Applicable." : !f.orderNo.trim() ? "Enter Order No." : !f.orderDate ? "Give the order date."
    : f.orderDate > o.receivedDate ? "The order date cannot be after the received date." : !!f.invoiceNo.trim() !== !!f.invoiceDate ? "Give the invoice number and its date together, or neither." : "";
  const lines = o.lines.map((l) => {
    const gps = o.gatePasses.filter((g) => g.lineId === l.id && g.status !== "cancelled");
    const ids = new Set(gps.map((g) => g.id));
    const sum = (rows: { gatePassId: string; quantity: string; cancelled: boolean }[]) => rows.filter((r) => ids.has(r.gatePassId) && !r.cancelled).reduce((a, r) => a + n3(r.quantity), 0);
    return { l, ordered: n3(l.quantity), gp: n3(l.issued), lc: sum(o.liftings), ps: sum(o.packingSlips), dc: sum(o.challans) };
  });
  const openGP = o.gatePasses.filter((g) => g.status === "open").length;
  const shortWhy = o.status !== "open" ? `This order is ${STATUS[o.status]?.toLowerCase()}.` : openGP ? `Finish, close short or cancel its ${openGP} open gate pass(es) first.` : "";
  return (
    <Panel open title="Reconciliation" context={ctx} onClose={onClose} footer={!readOnly && <Button disabled={!!why || save.isPending} onClick={() => save.mutate()}>Save & Close</Button>}>
      <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-6" data-recon>
        <Field label="Type Of Order" htmlFor="rc-type" error={err.orderType}>
          <Select id="rc-type" value={f.orderType} disabled={readOnly} onChange={(e) => set({ orderType: e.target.value })}><option value="">Select Type Of Order</option>{ORDER_TYPES.map(([v, t]) => <option key={v} value={v}>{t}</option>)}</Select>
        </Field>
        <Field label="Recon Applicable" htmlFor="rc-recon" error={err.reconApplicable}>
          <Select id="rc-recon" value={f.reconApplicable} disabled={readOnly} onChange={(e) => set({ reconApplicable: e.target.value })}><option value="">Select</option><option value="yes">Yes</option><option value="no">No</option></Select>
        </Field>
        <Field label="Order No." htmlFor="rc-no" error={err.orderNo}><Input id="rc-no" value={f.orderNo} disabled={readOnly} placeholder="Enter Order No." onChange={(e) => set({ orderNo: e.target.value })} /></Field>
        <DateField id="rc-date" label="Order Date" value={f.orderDate} disabled={readOnly} error={err.orderDate} onChange={(v) => set({ orderDate: v })} />
        <Field label="Com. Invoice No." htmlFor="rc-inv" error={err.invoiceNo}><Input id="rc-inv" value={f.invoiceNo} disabled={readOnly} placeholder="Enter Invoice No." onChange={(e) => set({ invoiceNo: e.target.value })} /></Field>
        <DateField id="rc-invdate" label="Invoice Date" value={f.invoiceDate} disabled={readOnly} error={err.invoiceDate} onChange={(v) => set({ invoiceDate: v })} />
      </div>
      <Why text={why === "Read only." ? "" : why} />
      {save.error && !Object.keys(err).length && <Alert tone="error">{errorMessage(save.error)}</Alert>}
      <Divider />
      <h3 className="font-medium">Balances</h3>
      <div className="overflow-x-auto">
        <Table data-recon-balances>
          <THead><TR><TH>Product</TH><TH className="text-right">Ordered</TH><TH className="text-right">Gate passes</TH><TH className="text-right">Lift certificates (book out)</TH><TH className="text-right">Packing slips (physical out)</TH><TH className="text-right">Delivery challans</TH><TH className="text-right">Left on the order</TH></TR></THead>
          <tbody>
            {lines.map(({ l, ordered, gp, lc, ps, dc }) => (
              <TR key={l.id}><TD>{l.product}</TD>{[ordered, gp, lc, ps, dc, ordered - gp].map((v, i) => <TD key={i} className="text-right tabular-nums">{f3(v)} MT</TD>)}</TR>
            ))}
          </tbody>
        </Table>
      </div>
      {lines.some((x) => x.lc !== x.ps) && <p className="text-[0.8125rem] text-warning-foreground" data-recon-gap>Book and physical stock differ on this order: a lift certificate or a packing slip is still pending.</p>}
      {o.status === "open" && can(perms, "cnf.order", "APPROVE", o.branchId) && !readOnly && (
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" disabled={!!shortWhy || close.isPending} onClick={() => { const reason = window.prompt("Why close this order short? The rest will not be lifted."); if (reason) close.mutate(reason); }}>Close order short</Button>
          <Why text={shortWhy} />
        </div>
      )}
      {o.closeReason && <p className="text-[0.8125rem] text-muted-foreground">Closed: {o.closeReason}</p>}
      {close.error && <Alert tone="error">{errorMessage(close.error)}</Alert>}
    </Panel>
  );
}

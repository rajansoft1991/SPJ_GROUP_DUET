"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Lock, Warehouse } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { Loaded, fieldErrors } from "@/components/admin/shared";
import { can } from "@/lib/permissions";

/*
 * Warehouse (CNF), a plug-in business module (local draft, module "cnf"). A C&F agent keeps a
 * principal's goods in its godowns and sends them to the principal's parties against the principal's
 * sale orders. A gate pass lets the party's truck in and moves no stock. The lifting certificate tells
 * the principal the goods went and takes the book (virtual) stock down; the packing slip records the
 * physical loading and takes the physical stock down. The reconciliation shows, gate pass by gate pass,
 * where one was done and the other is pending. The screens show the server's checks and never decide them.
 */

type Row = Record<string, unknown>;
type Setup = {
  branches: { id: string; code: string; name: string }[];
  principals: { id: string; code: string; name: string; customerId: string; customerName: string; active: boolean }[];
  godowns: { id: string; branchId: string; code: string; name: string; capacityMt: string | null; active: boolean; cashAccount?: string | null; creditAccount?: string | null }[];
  products: { id: string; principalId: string; code: string; name: string; bagKg: string | null; active: boolean }[];
  parties: { id: string; principalId: string; code: string; name: string; gstin: string | null; place: string | null; active: boolean; partyType?: string; address?: string | null;
    state?: string | null; district?: string | null; block?: string | null; foArea?: string | null; mobile?: string | null; email?: string | null }[];
  transporters?: { id: string; branchId: string; code: string; name: string; mobile: string | null; active: boolean }[];
  trucks?: { id: string; transporterId: string; truckNo: string; active: boolean }[];
  gpRates?: { id: string; godownId: string; productId: string; validFrom: string; rate: string }[];
  accounts?: { id: string; code: string; name: string; group: string }[];
  agreements: { id: string; branchId: string; principalId: string; validFrom: string; receiptRate: string; dispatchRate: string; itemName: string }[];
  customers: { id: string; code: string; name: string }[];
  serviceItems: { id: string; code: string; name: string; hsn: string | null }[];
  staff?: { id: string; name: string; email: string }[];
  godownStaff?: { godownId: string; userId: string }[];
};
type GatePass = {
  id: string; gpNo: string; gpDate: string; branchId: string; status: string; orderId: string; orderNo: string; principal: string; party: string; product: string;
  godown: string; truckNo: string; driver: string | null; quantity: string; bags: number | null; closeReason: string | null; lifted: string; packed: string;
};
type Voucher = { id: string; no: string; date: string; quantity: string; bags: number | null; cancelled: boolean; cancelReason: string | null; billed?: boolean; invoiceNo?: string | null; ewayBillNo?: string | null; loadedBy?: string };

const today = () => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
const dmy = (v: unknown) => (typeof v === "string" && v ? v.split("-").reverse().join("/") : "—");
const num = (v: string | null | undefined) => Number(v ?? 0);
const mt = (v: number) => v.toFixed(3);
const PARTY_TYPE: Record<string, string> = { registered_firm: "Registered Firm", warehouse_party: "Warehouse Party", distribution_party: "Distribution Party" };
const GP_STATUS: Record<string, { label: string; tone: "warning" | "success" | "outline" | "neutral" }> = {
  open: { label: "Open", tone: "warning" }, done: { label: "Complete", tone: "success" }, short: { label: "Closed short", tone: "outline" }, cancelled: { label: "Cancelled", tone: "neutral" },
};

function useCNF<T>(path: string, enabled = true) {
  const { companyId } = useCompany();
  return useQuery({ queryKey: ["cnf", companyId, path], queryFn: ({ signal }) => api<T>(`/c/${companyId}/cnf/${path}`, { signal }), enabled });
}
function useCNFCall() {
  const { companyId } = useCompany();
  const qc = useQueryClient();
  return {
    call: <T,>(path: string, method: "POST" | "PUT", body?: unknown) => api<T>(`/c/${companyId}/cnf/${path}`, { method, body }),
    // CNF-10: a read that must reach the server now, never a cached copy.
    read: <T,>(path: string) => api<T>(`/c/${companyId}/cnf/${path}`),
    refresh: () => qc.invalidateQueries({ queryKey: ["cnf", companyId] }),
  };
}
function useAllowed(res: string) {
  const { perms } = useCompany();
  return perms.modules.includes("cnf") && !!perms.permissions[res]?.includes("VIEW");
}
function NoAccess() {
  return <Card className="mx-auto mt-10 max-w-lg"><EmptyState icon={<Lock />} title="No access">Warehouse (CNF) is off here, or you have no right to view it.</EmptyState></Card>;
}
function useBranch() {
  const { company, branchId } = useCompany();
  return useState(branchId ?? company.branches[0]?.id ?? "");
}
function BranchPick({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { company } = useCompany();
  return (
    <div className="max-w-xs">
      <Field label="Branch" htmlFor="cnf-branch">
        <Select id="cnf-branch" value={value} onChange={(e) => onChange(e.target.value)}>
          {company.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select>
      </Field>
    </div>
  );
}

/** The four business defaults of this demo are Duet's, not approved: shown where they apply. */
function DemoDefaults() {
  return (
    <p className="mb-2 rounded border border-dashed px-2 py-1 text-xs text-muted-foreground" data-demo-defaults>
      Demo only, pending Rajan&apos;s approval: (1) the fee is a tonne received and a tonne dispatched, dispatch counted on lifting
      certificates, no godown rent; (2) vouchers may be backdated to their order or gate pass date, with the stock checked on that
      date and every later day; (3) a gate pass closes short only when its lifting certificates and packing slips are equal, the rest
      going back to the order; (4) a book adjustment needs the same approve right as a count adjustment. Voucher codes WR, GP, LC, PK
      and WA are demo codes.
    </p>
  );
}

/** Who works a godown: a manager (masters right) works every godown; anyone else only the godowns assigned here. */
function GodownStaff({ godownId, staff, assigned, edit }: { godownId: string; staff: { id: string; name: string; email: string }[]; assigned: string[]; edit: boolean }) {
  const { call, refresh } = useCNFCall();
  const [open, setOpen] = useState(false);
  const [pick, setPick] = useState<string[]>(assigned);
  const save = useMutation({ mutationFn: () => call(`godowns/${godownId}/staff`, "PUT", { userIds: pick }), onSuccess: () => { setOpen(false); refresh(); }, onError: (e) => toast.error(errorMessage(e)) });
  const names = staff.filter((u) => assigned.includes(u.id)).map((u) => u.name);
  return (
    <div className="ml-4 text-xs text-muted-foreground">
      Staff: {names.length ? names.join(", ") : "none (managers only)"}
      {edit && !open && <Button size="sm" variant="ghost" className="ml-1 h-6 px-2 text-xs" onClick={() => { setPick(assigned); setOpen(true); }}>Change</Button>}
      {open && (
        <div className="mt-1 space-y-1">
          {staff.map((u) => (
            <label key={u.id} className="flex items-center gap-2">
              <input type="checkbox" checked={pick.includes(u.id)} onChange={(e) => setPick(e.target.checked ? [...pick, u.id] : pick.filter((x) => x !== u.id))} />
              {u.name} <span>({u.email})</span>
            </label>
          ))}
          <Button size="sm" className="h-7" loading={save.isPending} onClick={() => save.mutate()}>Save staff</Button>
        </div>
      )}
    </div>
  );
}

// ---------- A small form posted as one body ----------

type FormField = { name: string; label: string; type?: "text" | "number" | "date" | "select"; options?: { value: string; label: string }[]; upper?: boolean; int?: boolean; initial?: string };

function QuickForm({ id, fields, button, submit, onDone, extra }: {
  id: string; fields: FormField[]; button: string; submit: (body: Row) => Promise<unknown>; onDone?: (r: unknown) => void; extra?: Row;
}) {
  const blank = () => Object.fromEntries(fields.map((f) => [f.name, f.initial ?? ""]));
  const [v, setV] = useState<Record<string, string>>(blank);
  const save = useMutation({
    mutationFn: () => {
      const body: Row = { ...extra };
      for (const f of fields) {
        const x = v[f.name] ?? "";
        body[f.name] = f.int ? (x === "" ? null : Number(x)) : x;
      }
      return submit(body);
    },
    onSuccess: (r) => { setV(blank()); onDone?.(r); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <div className="mt-3 grid gap-2 border-t pt-3 sm:grid-cols-2">
      {fields.map((f) => (
        <Field key={f.name} label={f.label} htmlFor={`${id}-${f.name}`} error={fe[f.name]}>
          {f.type === "select" ? (
            <Select id={`${id}-${f.name}`} value={v[f.name]} onChange={(e) => setV({ ...v, [f.name]: e.target.value })}>
              <option value="">Choose</option>
              {(f.options ?? []).map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
            </Select>
          ) : (
            <Input id={`${id}-${f.name}`} type={f.type ?? "text"} value={v[f.name]} onChange={(e) => setV({ ...v, [f.name]: f.upper ? e.target.value.toUpperCase() : e.target.value })} />
          )}
        </Field>
      ))}
      <div className="flex items-end sm:col-span-2">
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>{button}</Button>
      </div>
    </div>
  );
}

/** A cancel or close that asks for the reason first. */
function ReasonButton({ label, path, done }: { label: string; path: string; done?: () => void }) {
  const { call, refresh } = useCNFCall();
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const go = useMutation({
    mutationFn: () => call(path, "POST", { reason }),
    onSuccess: () => { setOpen(false); setReason(""); refresh(); done?.(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (!open) return <Button size="sm" variant="ghost" className="h-6 px-2 text-xs" onClick={() => setOpen(true)}>{label}</Button>;
  return (
    <span className="inline-flex items-center gap-1">
      <Input aria-label="Reason" placeholder="Reason" className="h-7 w-48" value={reason} onChange={(e) => setReason(e.target.value)} />
      <Button size="sm" className="h-7" loading={go.isPending} onClick={() => go.mutate()}>{label}</Button>
      <Button size="sm" variant="ghost" className="h-7" onClick={() => setOpen(false)}>Back</Button>
    </span>
  );
}

function ActiveToggle({ kind, id, active, edit }: { kind: string; id: string; active: boolean; edit: boolean }) {
  const { call, refresh } = useCNFCall();
  const set = useMutation({ mutationFn: () => call(`masters/${kind}/${id}/active`, "PUT", { active: !active }), onSuccess: () => refresh(), onError: (e) => toast.error(errorMessage(e)) });
  return (
    <span className="ml-1 inline-flex items-center gap-1">
      {!active && <Badge tone="outline">Inactive</Badge>}
      {edit && <Button size="sm" variant="ghost" className="h-6 px-2 text-xs" loading={set.isPending} onClick={() => set.mutate()}>{active ? "Deactivate" : "Activate"}</Button>}
    </span>
  );
}

function Rows({ cols, rows, empty, cell }: { cols: [string, string][]; rows: Row[]; empty: string; cell?: (row: Row, k: string) => React.ReactNode }) {
  const show = (row: Row, k: string) => {
    const c = cell?.(row, k);
    if (c !== undefined) return c;
    const v = row[k];
    if (v === null || v === undefined || v === "") return "—";
    if (typeof v === "boolean") return v ? "Yes" : "No";
    if (/Date$|^date$|^day$/.test(k)) return dmy(v);
    return String(v);
  };
  return (
    <Card className="overflow-x-auto">
      <Table>
        <THead><tr>{cols.map(([, l]) => <TH key={l}>{l}</TH>)}</tr></THead>
        <tbody>{rows.length === 0
          ? <TR><TD colSpan={cols.length} className="text-muted-foreground"><Warehouse className="mr-1 inline size-4" />{empty}</TD></TR>
          : rows.map((row, i) => <TR key={String(row.id ?? i)} className={row.cancelled ? "text-muted-foreground line-through" : ""}>{cols.map(([k]) => <TD key={k} className="tabular-nums">{show(row, k)}</TD>)}</TR>)}
        </tbody>
      </Table>
    </Card>
  );
}

// ---------- Masters ----------

export function CNFSetupView() {
  const { perms } = useCompany();
  const allowed = useAllowed("cnf.setup");
  const q = useCNF<Setup>("setup", allowed);
  const { call, refresh } = useCNFCall();
  const create = can(perms, "cnf.setup", "CREATE");
  const edit = can(perms, "cnf.setup", "EDIT");
  if (!allowed) return <NoAccess />;
  const post = (path: string) => (body: Row) => call(path, "POST", body);
  return (
    <div className="space-y-4">
      <PageHeader title="Warehouse masters" description="Principals whose goods we keep, our godowns and who works each, their products and parties, and our handling fee." />
      <DemoDefaults />
      <Loaded query={q}>
        {(d) => {
          const principals = d.principals.filter((p) => p.active).map((p) => ({ value: p.id, label: `${p.code} · ${p.name}` }));
          const branches = d.branches.map((b) => ({ value: b.id, label: `${b.code} · ${b.name}` }));
          const pname = (id: string) => d.principals.find((p) => p.id === id)?.name ?? "—";
          const bname = (id: string) => d.branches.find((b) => b.id === id)?.code ?? "—";
          return (
            <div className="grid gap-4 lg:grid-cols-2">
              <Card className="p-3" id="principals">
                <h2 className="mb-2 font-medium">Principals</h2>
                <p className="mb-2 text-xs text-muted-foreground">The companies whose goods we keep. Each is billed our fee through its party ledger (a customer).</p>
                <ul className="space-y-1 text-sm">{d.principals.map((p) => <li key={p.id}>{p.code} · {p.name} <span className="text-muted-foreground">(bills to {p.customerName})</span><ActiveToggle kind="principals" id={p.id} active={p.active} edit={edit} /></li>)}</ul>
                {create && <QuickForm id="cp" button="Add principal" submit={post("principals")} onDone={refresh} fields={[
                  { name: "code", label: "Code", upper: true }, { name: "name", label: "Name" },
                  { name: "customerId", label: "Party ledger (customer)", type: "select", options: d.customers.map((c) => ({ value: c.id, label: `${c.code} · ${c.name}` })) },
                ]} />}
              </Card>
              <Card className="p-3" id="godowns">
                <h2 className="mb-2 font-medium">Godowns</h2>
                <p className="mb-2 text-xs text-muted-foreground">A gate or stock clerk sees and enters only the godowns they are assigned to; a warehouse manager works every godown of the branch.</p>
                <ul className="space-y-1 text-sm">{d.godowns.map((g) => <li key={g.id}>{bname(g.branchId)} · {g.code} · {g.name}{g.capacityMt ? ` · ${g.capacityMt} MT` : ""}<ActiveToggle kind="godowns" id={g.id} active={g.active} edit={edit} />
                  <GodownStaff godownId={g.id} staff={d.staff ?? []} assigned={(d.godownStaff ?? []).filter((x) => x.godownId === g.id).map((x) => x.userId)} edit={edit} /></li>)}</ul>
                {edit && <QuickForm id="cgl" button="Set issue ledgers" submit={(b) => call(`godowns/${b.godownId}/issue-ledgers`, "PUT", b)} onDone={refresh} fields={[
                  { name: "godownId", label: "Godown (gate pass Issue Mode ledgers)", type: "select", options: d.godowns.map((g) => ({ value: g.id, label: `${g.code} · ${g.name} (Cash: ${g.cashAccount ?? "none"}, Credit: ${g.creditAccount ?? "none"})` })) },
                  { name: "cashAccountId", label: "Cash ledger", type: "select", options: (d.accounts ?? []).filter((a) => a.group === "cash_bank").map((a) => ({ value: a.id, label: `${a.code} · ${a.name}` })) },
                  { name: "creditAccountId", label: "Credit ledger", type: "select", options: (d.accounts ?? []).filter((a) => a.group === "receivables").map((a) => ({ value: a.id, label: `${a.code} · ${a.name}` })) },
                ]} />}
                {create && <QuickForm id="cg" button="Add godown" submit={post("godowns")} onDone={refresh} fields={[
                  { name: "branchId", label: "Branch", type: "select", options: branches }, { name: "code", label: "Code", upper: true }, { name: "name", label: "Name" },
                  { name: "capacityMt", label: "Capacity (MT, optional)", type: "number" },
                ]} />}
              </Card>
              <Card className="p-3" id="products">
                <h2 className="mb-2 font-medium">Products</h2>
                <ul className="space-y-1 text-sm">{d.products.map((p) => <li key={p.id}>{pname(p.principalId)} · {p.code} · {p.name}{p.bagKg ? ` · bag ${num(p.bagKg)} kg` : ""}<ActiveToggle kind="products" id={p.id} active={p.active} edit={edit} /></li>)}</ul>
                {create && <QuickForm id="cpr" button="Add product" submit={post("products")} onDone={refresh} fields={[
                  { name: "principalId", label: "Principal", type: "select", options: principals }, { name: "code", label: "Code", upper: true }, { name: "name", label: "Name" },
                  { name: "bagKg", label: "Bag weight (kg)", type: "number" },
                ]} />}
              </Card>
              <Card className="p-3" id="parties">
                <h2 className="mb-2 font-medium">Principals&apos; parties</h2>
                <p className="mb-2 text-xs text-muted-foreground">The dealers the principal sells to; its sale orders name them.</p>
                <ul className="space-y-1 text-sm">{d.parties.map((p) => <li key={p.id}>{pname(p.principalId)} · {p.code} · {p.name}{p.place ? `, ${p.place}` : ""}{p.partyType ? ` · ${PARTY_TYPE[p.partyType] ?? p.partyType}` : ""}{p.district ? ` · ${p.district}` : ""}<ActiveToggle kind="parties" id={p.id} active={p.active} edit={edit} /></li>)}</ul>
                {create && <QuickForm id="cpa" button="Add party" submit={post("parties")} onDone={refresh} fields={[
                  { name: "principalId", label: "Principal", type: "select", options: principals }, { name: "code", label: "Code", upper: true }, { name: "name", label: "Name" },
                  { name: "gstin", label: "GSTIN (optional)", upper: true }, { name: "place", label: "Place" },
                  { name: "partyType", label: "Party type", type: "select", options: Object.entries(PARTY_TYPE).map(([value, label]) => ({ value, label })) },
                  { name: "address", label: "Address" }, { name: "email", label: "Email" }, { name: "mobile", label: "Mobile No." },
                  { name: "foArea", label: "FO Area" }, { name: "state", label: "State" }, { name: "district", label: "District" }, { name: "block", label: "Block" },
                ]} />}
              </Card>
              <Card className="p-3" id="transporters">
                <h2 className="mb-2 font-medium">Transporters and trucks</h2>
                <p className="mb-2 text-xs text-muted-foreground">The Warehouse Transport choices on GP, LC and DC Info. Warehouse (CNF) keeps its own list, apart from H&amp;T.</p>
                <ul className="space-y-1 text-sm">{(d.transporters ?? []).map((t) => <li key={t.id}>{bname(t.branchId)} · {t.code} · {t.name}{t.mobile ? ` · ${t.mobile}` : ""}<ActiveToggle kind="transporters" id={t.id} active={t.active} edit={edit} />
                  <span className="text-muted-foreground"> Trucks: {(d.trucks ?? []).filter((x) => x.transporterId === t.id).map((x) => x.truckNo + (x.active ? "" : " (closed)")).join(", ") || "none"}</span></li>)}</ul>
                {create && <QuickForm id="ct" button="Add transporter" submit={post("transporters")} onDone={refresh} fields={[
                  { name: "branchId", label: "Branch", type: "select", options: branches }, { name: "code", label: "Code", upper: true }, { name: "name", label: "Name" }, { name: "mobile", label: "Mobile No." },
                ]} />}
                {create && <QuickForm id="ctk" button="Add truck" submit={post("trucks")} onDone={refresh} fields={[
                  { name: "transporterId", label: "Transporter", type: "select", options: (d.transporters ?? []).filter((t) => t.active).map((t) => ({ value: t.id, label: `${t.code} · ${t.name}` })) },
                  { name: "truckNo", label: "Truck No.", upper: true },
                ]} />}
              </Card>
              <Card className="p-3" id="gp-rates">
                <h2 className="mb-2 font-medium">Gate pass issue rates</h2>
                <p className="mb-2 text-xs text-muted-foreground">The rate a unit (bag, or tonne without a bag weight) the Issue Charge uses, by godown and product, from a date. Recorded on the gate pass; nothing posts.</p>
                <Rows cols={[["godown", "Godown"], ["product", "Product"], ["validFrom", "From"], ["rate", "Rate ₹"]]} empty="No issue rate set."
                  rows={(d.gpRates ?? []).map((r) => ({ ...r, godown: d.godowns.find((g) => g.id === r.godownId)?.code ?? "—", product: d.products.find((p) => p.id === r.productId)?.name ?? "—" }))} />
                {create && <QuickForm id="cr" button="Add rate" submit={post("gp-rates")} onDone={refresh} fields={[
                  { name: "godownId", label: "Godown", type: "select", options: d.godowns.filter((g) => g.active).map((g) => ({ value: g.id, label: `${g.code} · ${g.name}` })) },
                  { name: "productId", label: "Product", type: "select", options: d.products.filter((p) => p.active).map((p) => ({ value: p.id, label: `${p.code} · ${p.name}` })) },
                  { name: "validFrom", label: "From", type: "date" }, { name: "rate", label: "Rate ₹ a unit", type: "number" },
                ]} />}
              </Card>
              <Card className="p-3 lg:col-span-2" id="agreements">
                <h2 className="mb-2 font-medium">Handling fee agreements</h2>
                <p className="mb-2 text-xs text-muted-foreground">Our fee a tonne received and a tonne dispatched (on lifting certificates), from a date. A later agreement takes over from its date.</p>
                <Rows cols={[["branch", "Branch"], ["principal", "Principal"], ["validFrom", "From"], ["receiptRate", "Receipt ₹/MT"], ["dispatchRate", "Dispatch ₹/MT"], ["itemName", "Billed as"]]}
                  rows={d.agreements.map((a) => ({ ...a, branch: bname(a.branchId), principal: pname(a.principalId) }))} empty="No fee agreed yet." />
                {create && <QuickForm id="ca" button="Add agreement" submit={post("agreements")} onDone={refresh} fields={[
                  { name: "branchId", label: "Branch", type: "select", options: branches }, { name: "principalId", label: "Principal", type: "select", options: principals },
                  { name: "validFrom", label: "From", type: "date" }, { name: "receiptRate", label: "Receipt fee ₹ a tonne", type: "number" },
                  { name: "dispatchRate", label: "Dispatch fee ₹ a tonne", type: "number" },
                  { name: "itemId", label: "Service item (SAC and GST)", type: "select", options: d.serviceItems.map((i) => ({ value: i.id, label: `${i.code} · ${i.name}${i.hsn ? ` (SAC ${i.hsn})` : ""}` })) },
                ]} />}
              </Card>
            </div>
          );
        }}
      </Loaded>
    </div>
  );
}

/** The masters as choice lists for the voucher forms of one branch. */
function useChoices(branch: string) {
  const q = useCNF<Setup>("choices");
  const d = q.data;
  return {
    ready: !!d,
    principals: (d?.principals ?? []).filter((p) => p.active).map((p) => ({ value: p.id, label: `${p.code} · ${p.name}` })),
    godowns: (d?.godowns ?? []).filter((g) => g.active && g.branchId === branch).map((g) => ({ value: g.id, label: `${g.code} · ${g.name}` })),
    products: (principal?: string) => (d?.products ?? []).filter((p) => p.active && (!principal || p.principalId === principal)).map((p) => ({ value: p.id, label: `${p.code} · ${p.name}` })),
    parties: (principal?: string) => (d?.parties ?? []).filter((p) => p.active && (!principal || p.principalId === principal)).map((p) => ({ value: p.id, label: `${p.code} · ${p.name}${p.place ? `, ${p.place}` : ""}` })),
  };
}

function PrincipalPick({ value, onChange, options }: { value: string; onChange: (v: string) => void; options: { value: string; label: string }[] }) {
  return (
    <div className="max-w-xs">
      <Field label="Principal" htmlFor="cnf-principal">
        <Select id="cnf-principal" value={value} onChange={(e) => onChange(e.target.value)}>
          <option value="">Choose</option>
          {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
        </Select>
      </Field>
    </div>
  );
}

// ---------- Stock receipts ----------

export function CNFReceiptsView() {
  const { perms } = useCompany();
  const allowed = useAllowed("cnf.stock");
  const [branch, setBranch] = useBranch();
  const [principal, setPrincipal] = useState("");
  const ch = useChoices(branch);
  const q = useCNF<Row[]>(`receipts?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = useCNFCall();
  if (!allowed) return <NoAccess />;
  const approve = can(perms, "cnf.stock", "APPROVE");
  return (
    <div className="space-y-4">
      <PageHeader title="Stock receipts" description="A principal's goods counted into a godown and signed for: both the book and the physical stock go up." />
      <div className="flex flex-wrap items-end gap-3"><BranchPick value={branch} onChange={setBranch} /><PrincipalPick value={principal} onChange={setPrincipal} options={ch.principals} /></div>
      {can(perms, "cnf.stock", "CREATE") && principal && (
        <Card className="p-3">
          <h2 className="font-medium">Receive goods</h2>
          <QuickForm key={principal} id="cr" button="Save receipt" extra={{ branchId: branch, principalId: principal }} submit={(b) => call("receipts", "POST", b)}
            onDone={(r) => { toast.success(`Receipt ${(r as { receiptNo: string }).receiptNo} saved.`); refresh(); }} fields={[
              { name: "godownId", label: "Godown", type: "select", options: ch.godowns }, { name: "productId", label: "Product", type: "select", options: ch.products(principal) },
              { name: "receiptDate", label: "Date", type: "date", initial: today() }, { name: "quantity", label: "Quantity (MT)", type: "number" },
              { name: "bags", label: "Bags", type: "number", int: true }, { name: "damagedBags", label: "Damaged bags", type: "number", int: true },
              { name: "source", label: "Came from (H&T rake and challan, transfer note)" }, { name: "sourceDoc", label: "Document no" },
              { name: "truckNo", label: "Truck no", upper: true }, { name: "receivedBy", label: "Counted and signed by" },
            ]} />
        </Card>
      )}
      <Loaded query={q}>
        {(rows) => <Rows rows={rows} empty="No receipts yet." cols={[["receiptNo", "No"], ["receiptDate", "Date"], ["principal", "Principal"], ["godown", "Godown"], ["product", "Product"],
          ["quantity", "MT"], ["bags", "Bags"], ["damagedBags", "Damaged"], ["source", "From"], ["receivedBy", "Signed by"], ["act", ""]]}
          cell={(row, k) => k === "act" ? (row.cancelled ? <span title={String(row.cancelReason)}>Cancelled</span> : row.billed ? <Badge tone="outline">Billed</Badge> : approve ? <ReasonButton label="Cancel" path={`receipts/${row.id}/cancel`} /> : null) : undefined} />}
      </Loaded>
    </div>
  );
}

// ---------- Orders ----------

function GatePassRows({ rows, href }: { rows: GatePass[]; href: (p: string) => string }) {
  return <Rows rows={rows} empty="No gate passes yet." cols={[["gpNo", "Gate pass"], ["gpDate", "Date"], ["orderNo", "Order"], ["party", "Party"], ["product", "Product"], ["godown", "Godown"],
    ["truckNo", "Truck"], ["quantity", "MT"], ["lifted", "LC"], ["packed", "Packing slip"], ["status", "Status"]]}
    cell={(row, k) => {
      if (k === "gpNo") return <Link className="underline" href={href(`cnf/gate-passes/${row.id}`)}>{String(row.gpNo)}</Link>;
      if (k === "orderNo") return <Link className="underline" href={href(`cnf/sale-orders/${row.orderId}`)}>{String(row.orderNo)}</Link>;
      if (k === "status") { const s = GP_STATUS[String(row.status)]; return <Badge tone={s?.tone}>{s?.label ?? String(row.status)}</Badge>; }
      return undefined;
    }} />;
}

// ---------- Gate passes ----------

export function CNFGatePassesView() {
  const { href } = useCompany();
  const allowed = useAllowed("cnf.order");
  const [branch, setBranch] = useBranch();
  const [status, setStatus] = useState("open");
  const q = useCNF<GatePass[]>(`gate-passes?branch=${branch}&status=${status}`, allowed && !!branch);
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Gate passes" description="Trucks let in against the principal's orders, each with its lifting certificates and packing slips." />
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="Status" htmlFor="cg-status"><Select id="cg-status" value={status} onChange={(e) => setStatus(e.target.value)}>
          <option value="open">Open</option><option value="done">Complete</option><option value="short">Closed short</option><option value="">All</option>
        </Select></Field>
      </div>
      <Loaded query={q}>{(rows) => <GatePassRows rows={rows} href={href} />}</Loaded>
    </div>
  );
}

export function CNFGatePassView({ gpId }: { gpId: string }) {
  const { perms, href, company } = useCompany();
  const allowed = useAllowed("cnf.order");
  const q = useCNF<GatePass & { liftings: Voucher[]; packingSlips: Voucher[] }>(`gate-passes/${gpId}`, allowed);
  const { call, refresh } = useCNFCall();
  if (!allowed) return <NoAccess />;
  const stock = can(perms, "cnf.stock", "CREATE");
  const approve = can(perms, "cnf.stock", "APPROVE");
  return (
    <Loaded query={q}>
      {(g) => {
        const qty = num(g.quantity), lifted = num(g.lifted), packed = num(g.packed);
        const s = GP_STATUS[g.status];
        return (
          <div className="space-y-4">
            <PageHeader title={`Gate pass ${g.gpNo}`} description={`${g.principal}: ${g.product} for ${g.party}, order ${g.orderNo}. Truck ${g.truckNo}${g.driver ? ` (${g.driver})` : ""} to ${g.godown}, ${g.quantity} MT, dated ${dmy(g.gpDate)}.`} />
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <Badge tone={s?.tone}>{s?.label}</Badge>
              <span>Lifting certificates {g.lifted} MT · Packing slips {g.packed} MT of {g.quantity} MT</span>
              <Link className="underline" href={href(`cnf/sale-orders/${g.orderId}`)}>Order {g.orderNo}</Link>
              <Button size="sm" variant="ghost" onClick={() => window.print()}>Print gate pass</Button>
            </div>
            {lifted !== packed && (
              <Alert tone="error" title={lifted > packed ? "Lifting certificate done, physical lifting pending" : "Physical lifting done, lifting certificate pending"}>
                {lifted > packed
                  ? `${mt(lifted - packed)} MT is out of the book stock but still in the godown. Make the packing slip when it is loaded.`
                  : `${mt(packed - lifted)} MT has left the godown with no lifting certificate. Issue the certificate so the principal is told.`}
              </Alert>
            )}
            {g.status === "open" && can(perms, "cnf.order", "APPROVE") && (
              <div className="flex gap-2"><ReasonButton label="Close short" path={`gate-passes/${g.id}/close`} /><ReasonButton label="Cancel gate pass" path={`gate-passes/${g.id}/cancel`} /></div>
            )}
            <div className="grid gap-4 lg:grid-cols-2">
              <Card className="p-3">
                <h2 className="font-medium">Lifting certificates (book stock out)</h2>
                <p className="mb-2 text-xs text-muted-foreground">Tells the principal the goods went to its party; its books and our book stock take them out.</p>
                <Rows rows={g.liftings} empty="None yet." cols={[["no", "No"], ["date", "Date"], ["quantity", "MT"], ["invoiceNo", "Principal's invoice"], ["ewayBillNo", "E-way bill"], ["act", ""]]}
                  cell={(row, k) => k === "act" ? (row.cancelled ? <span title={String(row.cancelReason)}>Cancelled</span> : row.billed ? <Badge tone="outline">Billed</Badge> : approve && g.status !== "short" ? <ReasonButton label="Cancel" path={`liftings/${row.id}/cancel`} /> : null) : undefined} />
                {g.status === "open" && stock && qty > lifted && (
                  <QuickForm id="clc" button="Issue lifting certificate" submit={(b) => call(`gate-passes/${g.id}/liftings`, "POST", b)}
                    onDone={(r) => { toast.success(`Lifting certificate ${(r as { no: string }).no} issued.`); refresh(); }} fields={[
                      { name: "lcDate", label: "Date", type: "date", initial: today() }, { name: "quantity", label: "Quantity (MT)", type: "number", initial: mt(qty - lifted) },
                      { name: "bags", label: "Bags", type: "number", int: true }, { name: "invoiceNo", label: "Principal's invoice no" }, { name: "ewayBillNo", label: "E-way bill no" },
                    ]} />
                )}
              </Card>
              <Card className="p-3">
                <h2 className="font-medium">Packing slips (physical stock out)</h2>
                <p className="mb-2 text-xs text-muted-foreground">The goods loaded on this truck; the godown&apos;s physical stock goes down.</p>
                <Rows rows={g.packingSlips} empty="None yet." cols={[["no", "No"], ["date", "Date"], ["quantity", "MT"], ["bags", "Bags"], ["loadedBy", "Loaded by"], ["act", ""]]}
                  cell={(row, k) => k === "act" ? (row.cancelled ? <span title={String(row.cancelReason)}>Cancelled</span> : approve && g.status !== "short" ? <ReasonButton label="Cancel" path={`packing-slips/${row.id}/cancel`} /> : null) : undefined} />
                {g.status === "open" && stock && qty > packed && (
                  <QuickForm id="cps" button="Make packing slip" submit={(b) => call(`gate-passes/${g.id}/packing-slips`, "POST", b)}
                    onDone={(r) => { toast.success(`Packing slip ${(r as { no: string }).no} made.`); refresh(); }} fields={[
                      { name: "psDate", label: "Date", type: "date", initial: today() }, { name: "quantity", label: "Quantity (MT)", type: "number", initial: mt(qty - packed) },
                      { name: "bags", label: "Bags", type: "number", int: true }, { name: "loadedBy", label: "Loaded by (gang or staff)" },
                    ]} />
                )}
              </Card>
            </div>
            <p className="hidden text-xs print:block">{company.name} · Gate pass {g.gpNo} · Not a stock voucher: the lifting certificate and the packing slip move the stock.</p>
          </div>
        );
      }}
    </Loaded>
  );
}

export function CNFGatePassRoute() {
  const { gpId } = useParams<{ gpId: string }>();
  return <CNFGatePassView gpId={gpId} />;
}

// ---------- Reconciliation ----------

export function CNFReconciliationView() {
  const { href } = useCompany();
  const allowed = useAllowed("cnf.stock");
  const [branch, setBranch] = useBranch();
  const [pending, setPending] = useState("");
  const q = useCNF<{ gatePasses: Row[]; stock: Row[] }>(`reports/reconciliation?branch=${branch}&pending=${pending}`, allowed && !!branch);
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Book and physical stock reconciliation" description="Where a lifting certificate was cut but the goods still lie, and where goods went with no certificate yet, gate pass by gate pass, oldest first." />
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="Show" htmlFor="crc-pending"><Select id="crc-pending" value={pending} onChange={(e) => setPending(e.target.value)}>
          <option value="">Both</option><option value="physical">LC done, physical pending</option><option value="lc">Physical done, LC pending</option>
        </Select></Field>
      </div>
      <Loaded query={q}>
        {(d) => (
          <div className="space-y-4">
            <Rows rows={d.gatePasses} empty="Nothing pending: every gate pass has its lifting certificates and packing slips equal."
              cols={[["gpNo", "Gate pass"], ["gpDate", "Date"], ["ageDays", "Days"], ["orderNo", "Order"], ["party", "Party"], ["product", "Product"], ["godown", "Godown"], ["truckNo", "Truck"],
                ["lifted", "LC MT"], ["packed", "Packing slip MT"], ["difference", "Difference"], ["pending", "Pending"], ["todo", "To do"]]}
              cell={(row, k) => {
                if (k === "gpNo") return <Link className="underline" href={href(`cnf/gate-passes/${row.id}`)}>{String(row.gpNo)}</Link>;
                if (k === "pending") return row.pending === "physical" ? <Badge tone="warning">Physical lifting</Badge> : <Badge tone="danger">Lifting certificate</Badge>;
                if (k === "todo") return row.pending === "physical" ? "Make the packing slip when loaded" : "Issue the lifting certificate";
                return undefined;
              }} />
            <h2 className="font-medium">Book against physical stock</h2>
            <Rows rows={d.stock} empty="No stock." cols={[["godown", "Godown"], ["principal", "Principal"], ["product", "Product"], ["book", "Book MT"], ["physical", "Physical MT"],
              ["difference", "Physical - book"], ["byGatePasses", "Pending on gate passes"], ["byAdjustments", "Count adjustments"]]} />
            <p className="text-xs text-muted-foreground">Physical less book equals what is pending on gate passes (certificates less packing slips) plus stock counts of one side only.</p>
          </div>
        )}
      </Loaded>
    </div>
  );
}

// ---------- Stock statement ----------

export function CNFStockView() {
  const allowed = useAllowed("cnf.stock");
  const [branch, setBranch] = useBranch();
  const [on, setOn] = useState(today());
  const q = useCNF<{ on: string; lines: Row[] }>(`reports/stock?branch=${branch}&on=${on}`, allowed && !!branch);
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Warehouse stock statement" description="Each principal's goods by godown and product as on a day: received, out on lifting certificates and packing slips, counts, and both stocks." />
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="As on" htmlFor="cst-on"><Input id="cst-on" type="date" value={on} max={today()} onChange={(e) => setOn(e.target.value)} /></Field>
      </div>
      <Loaded query={q}>
        {(d) => <Rows rows={d.lines} empty="No stock on this day." cols={[["godown", "Godown"], ["principal", "Principal"], ["product", "Product"], ["received", "Received"], ["lifted", "LC out"],
          ["packed", "Packing slips out"], ["bookAdj", "Book adj"], ["physAdj", "Count adj"], ["book", "Book MT"], ["bookBags", "Book bags"], ["physical", "Physical MT"], ["physBags", "Physical bags"], ["difference", "Difference MT"]]} />}
      </Loaded>
    </div>
  );
}

// ---------- Stock adjustments ----------

export function CNFAdjustmentsView() {
  const { perms } = useCompany();
  const allowed = useAllowed("cnf.stock");
  const [branch, setBranch] = useBranch();
  const [principal, setPrincipal] = useState("");
  const ch = useChoices(branch);
  const q = useCNF<Row[]>(`adjustments?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = useCNFCall();
  if (!allowed) return <NoAccess />;
  const approve = can(perms, "cnf.stock", "APPROVE");
  return (
    <div className="space-y-4">
      <PageHeader title="Stock adjustments" description="A godown count's shortage or excess changes the physical stock; the principal's own correction changes the book stock. Approved by the right holder, with a reason." />
      <div className="flex flex-wrap items-end gap-3"><BranchPick value={branch} onChange={setBranch} /><PrincipalPick value={principal} onChange={setPrincipal} options={ch.principals} /></div>
      {approve && principal && (
        <Card className="p-3">
          <h2 className="font-medium">Record an adjustment</h2>
          <QuickForm key={principal} id="cadj" button="Approve adjustment" extra={{ branchId: branch, principalId: principal }} submit={(b) => call("adjustments", "POST", b)} onDone={refresh} fields={[
            { name: "godownId", label: "Godown", type: "select", options: ch.godowns }, { name: "productId", label: "Product", type: "select", options: ch.products(principal) },
            { name: "adjDate", label: "Date", type: "date", initial: today() },
            { name: "side", label: "Stock", type: "select", options: [{ value: "physical", label: "Physical (godown count)" }, { value: "book", label: "Book (principal's correction)" }] },
            { name: "kind", label: "Shortage or excess", type: "select", options: [{ value: "shortage", label: "Shortage" }, { value: "excess", label: "Excess" }] },
            { name: "quantity", label: "Quantity (MT)", type: "number" }, { name: "bags", label: "Bags", type: "number", int: true }, { name: "reason", label: "Reason" },
          ]} />
        </Card>
      )}
      <Loaded query={q}>
        {(rows) => <Rows rows={rows} empty="No adjustments." cols={[["adjNo", "No"], ["adjDate", "Date"], ["godown", "Godown"], ["principal", "Principal"], ["product", "Product"], ["side", "Stock"],
          ["kind", "Kind"], ["quantity", "MT"], ["reason", "Reason"], ["approvedBy", "Approved by"], ["act", ""]]}
          cell={(row, k) => k === "act" ? (row.cancelled ? <span title={String(row.cancelReason)}>Cancelled</span> : approve ? <ReasonButton label="Cancel" path={`adjustments/${row.id}/cancel`} /> : null) : undefined} />}
      </Loaded>
    </div>
  );
}

// ---------- Fee bills ----------

type FeeSource = { kind: string; id: string; no: string; date: string; quantity: string; rate?: string; agreement?: string; agreementFrom?: string; item?: string };
type Preview = { lines: { kind: string; agreementFrom: string; quantity: string; entries: number; earlier: number; rate: string; amount: string }[]; taxable: string; token: string; postable: boolean;
  zeroSources: FeeSource[]; sources?: FeeSource[] };

/** CNF-09: what changed between the preview reviewed and the one the server holds now, entry by entry. */
export function previewChanges(was: Preview, now: Preview): string[] {
  const name = (x: FeeSource) => `${x.kind === "receipt" ? "Receipt" : "Lifting certificate"} ${x.no || "(no number)"}`;
  const a = new Map((was.sources ?? []).map((x) => [x.id, x]));
  const b = new Map((now.sources ?? []).map((x) => [x.id, x]));
  const out: string[] = [];
  for (const [id, x] of b) if (!a.has(id)) out.push(`${name(x)} (${x.quantity} MT) was added`);
  for (const [id, x] of a) if (!b.has(id)) out.push(`${name(x)} (${x.quantity} MT) was cancelled or billed`);
  for (const [id, x] of a) {
    const y = b.get(id);
    if (!y) continue;
    if (x.no !== y.no) out.push(`${name(x)} was renamed ${y.no || "(no number)"}`);
    if (x.date !== y.date) out.push(`${name(y)}'s date changed`);
    if (x.quantity !== y.quantity) out.push(`${name(y)}: ${x.quantity} MT became ${y.quantity} MT`);
    if ((x.rate ?? "") !== (y.rate ?? "")) out.push(`${name(y)}: fee ₹${x.rate}/MT became ₹${y.rate}/MT`);
    else if ((x.agreement ?? "") !== (y.agreement ?? "") || (x.agreementFrom ?? "") !== (y.agreementFrom ?? "")) out.push(`${name(y)} is now priced by the agreement from ${y.agreementFrom ? dmy(y.agreementFrom) : "another day"}`);
    else if ((x.item ?? "") !== (y.item ?? "")) out.push(`${name(y)}'s fee item changed`);
  }
  if (out.length === 0 && was.taxable !== now.taxable) out.push(`the total before GST is ₹${now.taxable} (was ₹${was.taxable})`);
  if (out.length === 0) out.push("the principal's invoice details changed");
  return out;
}

/**
 * CNF-10: one Post attempt per branch, principal and dates, with its own request key. After a Post
 * with no answer the attempt is "unknown" and Post is held; only the server's answer for that very
 * key settles it: posted (its invoice shown) or not posted (Retry sends the same key, so it can post
 * once at most). A new preview, an empty bills list or an equal amount never settles it. Kept in this
 * page's memory and, where the browser allows, its storage, so a remount or reload keeps it.
 */
type BillAttempt = { key: string; token: string; state: "sending" | "unknown" | "checking" | "not_posted"; taxable: string; actor?: string };
const memoryAttempts = new Map<string, BillAttempt>();
/**
 * CNF-12: the requests this page itself has on their way (a Post or a status check). An attempt read
 * from storage as sending or checking that this page is not running was cut off (a reload, a closed
 * tab, another tab): it reads as unknown, with Check status. Nothing is ever sent again by itself.
 */
const inflightAttempts = new Set<string>();
/**
 * CNF-15: storage, where this browser gives it, is the record every tab shares; this page's memory
 * stands in only where storage cannot be read, or where this page could not write an attempt to it.
 * A storage read that succeeds and finds nothing means another tab cleared it: the memory copy is
 * stale and is dropped, so an attempt settled elsewhere never shows again here.
 */
const memoryOnly = new Set<string>();
/**
 * CNF-24: one ownership rule for read, reserve, settle and clear. A readable stored attempt is the
 * shared record. Where this page could not write its attempt (A, memory only) and another tab has
 * stored a different one since (B), B is the record and survives; A is kept here only as this page's
 * local uncertainty (localOnly), never clearing or replacing B. A successful read that finds nothing
 * drops a memory copy that was written to storage. The shared slot is removed only on a verified
 * match: a successful read showing that very attempt there.
 */
const slotOf = (k: string): { readable: boolean; stored: BillAttempt | null; cur: BillAttempt | null } => {
  let stored: BillAttempt | null = null;
  let readable = true;
  try { stored = JSON.parse(localStorage.getItem(k) ?? "null") as BillAttempt | null; } catch { readable = false; }
  const mem = memoryAttempts.get(k) ?? null;
  if (!readable) return { readable, stored: null, cur: mem };
  if (memoryOnly.has(k)) return { readable, stored, cur: stored && mem && stored.key !== mem.key ? stored : mem ?? stored };
  if (stored === null) { memoryAttempts.delete(k); return { readable, stored, cur: null }; }
  return { readable, stored, cur: stored };
};
const attemptStore = {
  read: (k: string, actor?: string): BillAttempt | null => {
    const v = slotOf(k).cur;
    if (!v || typeof v.key !== "string" || typeof v.token !== "string") return null;
    // CNF-12: another operator's attempt, or one kept before operators were recorded, is never shown.
    if (actor !== undefined && v.actor !== actor) return null;
    if ((v.state === "sending" || v.state === "checking") && !inflightAttempts.has(v.key)) return { ...v, state: "unknown" };
    return v;
  },
  write: (k: string, v: BillAttempt) => {
    memoryAttempts.set(k, v);
    try { localStorage.setItem(k, JSON.stringify(v)); memoryOnly.delete(k); } catch { memoryOnly.add(k); /* memory keeps it */ }
  },
  /** Clears the attempt named by key: this page's memory of it, and the shared slot only on a verified match. */
  clear: (k: string, key: string) => {
    const mem = memoryAttempts.get(k);
    if (mem && mem.key === key) { memoryAttempts.delete(k); memoryOnly.delete(k); }
    let stored: BillAttempt | null = null;
    try { stored = JSON.parse(localStorage.getItem(k) ?? "null") as BillAttempt | null; } catch { return; }
    if (stored && stored.key === key) { try { localStorage.removeItem(k); } catch { /* the slot stays; a later read settles it */ } }
  },
  /** An attempt only this page knows of (its storage write failed) that another tab's stored attempt now stands beside. */
  localOnly: (k: string, actor: string): BillAttempt | null => {
    const mem = memoryAttempts.get(k) ?? null;
    const { readable, stored } = slotOf(k);
    return memoryOnly.has(k) && mem && mem.actor === actor && readable && stored && stored.key !== mem.key ? mem : null;
  },
  /**
   * CNF-15, CNF-18: settles or replaces the attempt under k only while it is still there and is the
   * operation that finished: the same operator, request key and token. An attempt another tab removed
   * (a storage read that succeeds and finds nothing) stays removed: a late answer never brings it back.
   * Where storage cannot be read, this page's memory is the record.
   */
  /**
   * CNF-22: the move into sending. It goes through only while the slot holds exactly what the
   * operator acted on: nothing (a first Post) or that very not-posted attempt (a Retry, same key,
   * token and operator). A replacement written meanwhile, by another tab or by this one, is never
   * overwritten; the caller sends nothing then.
   */
  reserve: (k: string, expect: { key: string; token: string } | null, actor: string, next: BillAttempt): boolean => {
    const cur = slotOf(k).cur;
    if (expect === null ? cur !== null : (!cur || cur.key !== expect.key || cur.token !== expect.token || cur.actor !== actor || cur.state !== "not_posted")) return false;
    if (inflightAttempts.has(next.key)) return false;
    inflightAttempts.add(next.key);
    attemptStore.write(k, next);
    return true;
  },
  settle: (k: string, key: string, token: string, actor: string, next: BillAttempt | null): boolean => {
    const { cur } = slotOf(k);
    const mem = memoryAttempts.get(k);
    if (!cur || cur.key !== key || cur.token !== token || cur.actor !== actor) {
      // Settled or cleared elsewhere, or a newer operation owns the slot. This page's own memory-only
      // copy of the finished attempt is dropped when it ends; the shared record is left as it is.
      if (mem && mem.key === key && !next) { memoryAttempts.delete(k); memoryOnly.delete(k); }
      return false;
    }
    if (next) attemptStore.write(k, next); else attemptStore.clear(k, key);
    return true;
  },
};
/** For tests: forget this page's memory of Post attempts (storage is cleared by the test). */
export const resetBillAttempts = () => { memoryAttempts.clear(); inflightAttempts.clear(); memoryOnly.clear(); };

export function CNFBillsView() {
  const { perms, companyId, me } = useCompany();
  const allowed = useAllowed("cnf.bill");
  const [branch, setBranch] = useBranch();
  const [principal, setPrincipal] = useState("");
  const [from, setFrom] = useState(today().slice(0, 8) + "01");
  const [to, setTo] = useState(today());
  const ch = useChoices(branch);
  const preview = useCNF<Preview>(`bills/preview?branchId=${branch}&principalId=${principal}&periodFrom=${from}&periodTo=${to}`, allowed && !!branch && !!principal);
  const list = useCNF<Row[]>(`bills?branch=${branch}`, allowed && !!branch);
  const { call, read, refresh } = useCNFCall();
  // CNF-05: the post names the preview it was made from; if the entries, fees or dates behind it
  // changed meanwhile, the server refuses it and answers the fresh preview, which must be reviewed
  // and posted again. CNF-09: every answer belongs to the branch, principal and dates it was sent
  // with; the controls are locked while a post is on its way; after a refused or unanswered post,
  // Post waits for a preview read after it, so a failed refresh never leaves a stale Post.
  const params = `${branch}|${principal}|${from}|${to}`;
  const [changed, setChanged] = useState<{ params: string; text: string[]; at: number } | null>(null);
  // CNF-12: kept per company, operator, branch, principal and dates; read only for this operator.
  const actor = me?.user?.id ?? "";
  const attemptKey = (ps: string) => `cnf.bill-attempt.${companyId}.${actor}.${ps}`;
  const [, bumpAttempt] = useState(0);
  const attempt = actor ? attemptStore.read(attemptKey(params), actor) : null;
  // CNF-15: a finishing request settles its own attempt only: by the storage key it was made under
  // (company, operator, branch, principal, dates) and its request key and token; anything newer stays.
  const settleOwn = (sk: string, key: string, token: string, next: BillAttempt | null) => { const done = attemptStore.settle(sk, key, token, actor, next); bumpAttempt((n) => n + 1); return done; };
  // Another tab's attempt changes show here too.
  useEffect(() => {
    const on = (e: StorageEvent) => { if (e.key?.startsWith("cnf.bill-attempt.")) bumpAttempt((n) => n + 1); };
    window.addEventListener("storage", on);
    return () => window.removeEventListener("storage", on);
  }, []);
  const [confirmed, setConfirmed] = useState<{ params: string; text: string } | null>(null);
  const bodyOf = (ps: string) => { const [b, pr, f, t] = ps.split("|"); return { branchId: b, principalId: pr, periodFrom: f, periodTo: t }; };
  // Ask the server what this very request did. Only its answer settles an unknown Post.
  const checkAttempt = async (ps: string) => {
    const sk = attemptKey(ps);
    const a = attemptStore.read(sk, actor);
    if (!a || inflightAttempts.has(a.key)) return;
    // CNF-18: a check starts only for the live attempt of this operator (key and token as stored now).
    if (!settleOwn(sk, a.key, a.token, { ...a, state: "checking", actor })) return;
    inflightAttempts.add(a.key);
    const b = bodyOf(ps);
    try {
      const r = await read<{ status: string; bill?: { invoiceNo: string; total: string } }>(
        `bills/requests/${a.key}?branchId=${b.branchId}&principalId=${b.principalId}&periodFrom=${b.periodFrom}&periodTo=${b.periodTo}`);
      inflightAttempts.delete(a.key);
      if (r.status === "posted" && r.bill) {
        if (settleOwn(sk, a.key, a.token, null)) setConfirmed({ params: ps, text: `Invoice ${r.bill.invoiceNo} was posted, ₹${r.bill.total}. Nothing more to do.` });
        refresh();
        preview.refetch();
      } else if (r.bill) {
        // CNF-13: that request posted an invoice which has since been cancelled; nothing is sent again.
        if (settleOwn(sk, a.key, a.token, null)) setConfirmed({ params: ps, text: `Invoice ${r.bill.invoiceNo} (₹${r.bill.total}) was posted by that request and is now ${r.status}. Nothing more was posted; check the preview before billing again.` });
        refresh();
        preview.refetch();
      } else if (r.status === "not_posted") settleOwn(sk, a.key, a.token, { ...a, state: "not_posted", actor });
      else settleOwn(sk, a.key, a.token, { ...a, state: "unknown", actor });
    } catch {
      inflightAttempts.delete(a.key);
      settleOwn(sk, a.key, a.token, { ...a, state: "unknown", actor });
    }
  };
  const bill = useMutation({
    mutationFn: (v: { params: string; token: string; shown: Preview; key: string; sk: string }) =>
      call<{ invoiceNo: string; total: string; invoiceStatus?: string }>("bills", "POST", { ...bodyOf(v.params), previewToken: v.token, requestKey: v.key }),
    // CNF-22: the attempt is reserved (into sending) before the request is made, by start(); nothing is written here.
    onMutate: () => { setConfirmed(null); bumpAttempt((n) => n + 1); },
    onSuccess: (r, v) => {
      inflightAttempts.delete(v.key);
      if (!settleOwn(v.sk, v.key, v.token, null)) { refresh(); return; } // a newer attempt owns these dates now
      if (v.params === paramsRef.current) setChanged(null);
      if (r.invoiceStatus && r.invoiceStatus !== "posted") setConfirmed({ params: v.params, text: `Invoice ${r.invoiceNo} (₹${r.total}) was posted by this request earlier and is now ${r.invoiceStatus}. Nothing more was posted.` });
      else toast.success(`Invoice ${r.invoiceNo} posted, ₹${r.total}.`);
      refresh();
    },
    onError: (e, v) => {
      inflightAttempts.delete(v.key);
      const at = Date.now();
      if (!(e instanceof ApiError) || e.status >= 500) {
        // No answer: it may or may not have posted. Held until the server answers for this key.
        if (settleOwn(v.sk, v.key, v.token, { key: v.key, token: v.token, state: "unknown", taxable: v.shown.taxable, actor }) && v.sk === attemptKey(v.params)) void checkAttempt(v.params);
        return;
      }
      if (!settleOwn(v.sk, v.key, v.token, null)) { refresh(); return; }
      if (e.code === "preview_changed") {
        const now = e.details as Preview | undefined;
        setChanged({ params: v.params, at, text: now ? previewChanges(v.shown, now) : ["the entries or fees behind it changed"] });
      } else {
        toast.error(errorMessage(e));
        return;
      }
      refresh();
      preview.refetch();
    },
  });
  // CNF-22: a Post or Retry is sent only once its attempt is reserved into sending (see reserve): with
  // the APPROVE right at the selected branch, on a preview read now, postable, with no change pending.
  const mayPost = can(perms, "cnf.bill", "APPROVE", branch || null);
  const start = (v: { params: string; token: string; shown: Preview; key: string; sk: string }, expect: { key: string; token: string } | null) => {
    if (bill.isPending || !can(perms, "cnf.bill", "APPROVE", bodyOf(v.params).branchId || null)) return;
    if (!attemptStore.reserve(v.sk, expect, actor, { key: v.key, token: v.token, state: "sending", taxable: v.shown.taxable, actor })) { bumpAttempt((n) => n + 1); return; }
    bill.mutate(v);
  };
  // CNF-23: one readiness for Post and Retry, at the button and in the handler: the APPROVE right at the
  // selected branch now, a preview of these very branch, principal and dates read successfully after
  // any refusal, not being read again and without error, and the preview the button was drawn for.
  const previewReady = (p: Preview) => mayPost && preview.isSuccess && !preview.isFetching && !preview.isError && freshEnough && preview.data?.token === p.token;
  const post = (p: Preview) => {
    if (!previewReady(p) || !p.postable) return;
    start({ params, token: p.token, shown: p, key: crypto.randomUUID(), sk: attemptKey(params) }, null);
  };
  // CNF-19, CNF-21: Retry acts on the attempt it was drawn for (rendered): the same company, operator,
  // branch, principal, dates, key, token and state as stored now. If another tab replaced it (a newer
  // attempt B, even one with the same preview token), nothing is cleared or sent: the screen is drawn
  // again. Only for that very attempt does a changed preview set it aside (the server said it posted
  // nothing) and show the change; a new Post is a deliberate step.
  const retry = (p: Preview, rendered: { sk: string; params: string; key: string; token: string; state: string }) => {
    if (bill.isPending) return;
    const sk = attemptKey(params);
    const cur = attemptStore.read(sk, actor);
    if (sk !== rendered.sk || params !== rendered.params || !cur || cur.key !== rendered.key || cur.token !== rendered.token || cur.state !== rendered.state
      || cur.state !== "not_posted" || inflightAttempts.has(cur.key)) { bumpAttempt((n) => n + 1); return; }
    // CNF-23: the same readiness as Post; a preview being read, stale or failed sends nothing.
    if (!previewReady(p)) return;
    if (p.token !== cur.token) {
      // A confirmed change (a preview read now, with another token): that request is set aside, not sent.
      if (settleOwn(sk, cur.key, cur.token, null)) setChanged({ params, at: preview.dataUpdatedAt, text: ["the entries or fees changed since that Post, so it was not sent again"] });
      preview.refetch();
      return;
    }
    if (!p.postable) return;
    start({ params, token: cur.token, shown: p, key: cur.key, sk }, { key: cur.key, token: cur.token });
  };
  const held = attempt !== null && attempt.state !== "not_posted";
  const paramsRef = useRef(params);
  useEffect(() => { paramsRef.current = params; }, [params]);
  const shownChange = changed && changed.params === params ? changed : null;
  // Post only from a preview read after the last refused or unanswered post of these parameters.
  const freshEnough = !shownChange || (preview.isSuccess && !preview.isError && preview.dataUpdatedAt > shownChange.at);
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Handling fee bills" description="Our fee to a principal for a period: receipts at the receipt fee, lifting certificates at the dispatch fee, each at the fee in force on its own date, as a GST sales invoice. Each entry is billed once." />
      <DemoDefaults />
      <div className="flex flex-wrap items-end gap-3">
        <fieldset disabled={bill.isPending} aria-busy={bill.isPending} className="contents">
          <BranchPick value={branch} onChange={setBranch} />
          <PrincipalPick value={principal} onChange={setPrincipal} options={ch.principals} />
          <Field label="From" htmlFor="cb-from"><Input id="cb-from" type="date" value={from} max={to} onChange={(e) => setFrom(e.target.value)} /></Field>
          <Field label="To" htmlFor="cb-to"><Input id="cb-to" type="date" value={to} min={from} max={today()} onChange={(e) => setTo(e.target.value)} /></Field>
        </fieldset>
      </div>
      {/* CNF-15: an unknown Post is shown, and can be checked, whatever the preview's state: a preview
          that fails to load never hides Check status. */}
      {principal && actor && attemptStore.localOnly(attemptKey(params), actor) && <p className="text-xs text-amber-700" data-local-attempt="">An earlier Post from this page could not be kept in browser storage, and another tab has posted or tried since. This page leaves that one as it is; check the bills list for an invoice of these dates.</p>}
      {principal && <>{attempt && (attempt.state === "unknown" || attempt.state === "checking") && <Alert tone="error" title="Posting status unknown"><span data-post-unknown="">The last Post of ₹{attempt.taxable} before GST got no answer, so it may or may not have made an invoice. Post waits until the server says what that request did.</span>
                {attempt.state === "unknown" ? <Button size="sm" variant="outline" className="ml-2" data-check-post="" onClick={() => void checkAttempt(params)}>Check status</Button> : <span className="ml-2 text-xs">Checking…</span>}</Alert>}</>}
      {principal && (
        <Loaded query={preview}>
          {(p) => (
            <Card className="p-3">
              <h2 className="mb-2 font-medium">Not yet billed in these dates</h2>
              <Rows rows={p.lines.map((l, i) => ({ ...l, id: i, kind: l.kind === "receipt" ? "Receipt handling" : "Dispatch handling (LC)" }))} empty="Nothing left to bill."
                cols={[["kind", "Fee"], ["agreementFrom", "Agreement from"], ["entries", "Entries"], ["earlier", "Dated earlier"], ["quantity", "MT"], ["rate", "₹/MT"], ["amount", "Amount ₹"]]} />
              {p.lines.some((l) => l.earlier > 0) && <p className="mt-1 text-xs text-muted-foreground">Some entries are dated before these dates and were entered after their period was billed; this bill takes them.</p>}
              {/* CNF-07: zero-fee entries are explained. Alone they make no invoice and stay free to cancel;
                  beside charged entries the bill links them too (demo policy) and they can no longer be cancelled. */}
              {p.zeroSources.length > 0 && (p.postable
                ? <Alert tone="info" title="No-charge entries this bill also takes">These are at a zero fee. Posting links them to this bill, and after that they can no longer be cancelled:
                    <ul className="mt-1 list-disc pl-5" data-zero-sources="">{p.zeroSources.map((z) => <li key={z.id}>{z.kind === "receipt" ? "Receipt" : "Lifting certificate"} {z.no || "(no number)"}, {dmy(z.date)}, {z.quantity} MT</li>)}</ul></Alert>
                : <Alert tone="info" title="Nothing to invoice">Every entry in these dates is at a zero fee, so there is no invoice to post. The entries stay unbilled and can still be cancelled.</Alert>)}
              {attempt?.state === "not_posted" && <Alert tone="info" title="Not posted"><span data-post-not-posted="">The server has no invoice from the last Post. Retry sends that same request, so it can post once at most; if the entries changed meanwhile, it is refused and the new preview is shown.</span>
                {mayPost && <Button size="sm" className="ml-2" data-retry-post="" loading={bill.isPending} disabled={bill.isPending || !previewReady(p)}
                  onClick={() => retry(p, { sk: attemptKey(params), params, key: attempt.key, token: attempt.token, state: attempt.state })}>Retry post</Button>}</Alert>}
              {confirmed && confirmed.params === params && <Alert tone="success" title="Posted"><span data-post-confirmed="">{confirmed.text}</span></Alert>}
              {shownChange && <Alert tone="error" title="Nothing was posted"><span data-preview-changed="">Since you reviewed this bill: {shownChange.text.join("; ")}. Check the preview below and post again.</span></Alert>}
              {shownChange && !freshEnough && <p className="mt-1 text-xs text-muted-foreground" data-preview-stale="">{preview.isError ? "The preview could not be read again, so Post waits until it loads." : "Reading the preview again…"}</p>}
              <div className="mt-2 flex items-center gap-3"><span className="text-sm">Before GST ₹{p.taxable}</span>
                {mayPost && p.postable && attempt === null && <Button size="sm" loading={bill.isPending} disabled={bill.isPending || !previewReady(p) || held}
                  onClick={() => post(p)}>Post fee invoice</Button>}</div>
            </Card>
          )}
        </Loaded>
      )}
      <Loaded query={list}>
        {(rows) => <Rows rows={rows} empty="No fee bills yet." cols={[["invoiceNo", "Invoice"], ["principal", "Principal"], ["periodFrom", "From"], ["periodTo", "To"], ["receiptMt", "Received MT"],
          ["dispatchMt", "LC MT"], ["taxable", "Before GST ₹"], ["total", "Total ₹"]]} cell={(row, k) => (k === "periodFrom" || k === "periodTo" ? dmy(row[k]) : undefined)} />}
      </Loaded>
    </div>
  );
}

// ---------- Voucher register ----------

export function CNFRegisterView() {
  const allowed = useAllowed("cnf.stock");
  const [branch, setBranch] = useBranch();
  const [from, setFrom] = useState(today().slice(0, 8) + "01");
  const [to, setTo] = useState(today());
  const q = useCNF<Row[]>(`reports/register?branch=${branch}&from=${from}&to=${to}`, allowed && !!branch);
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Warehouse vouchers" description="Every receipt, gate pass, lifting certificate, packing slip and adjustment in the dates, newest first." />
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="From" htmlFor="crg-from"><Input id="crg-from" type="date" value={from} max={to} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label="To" htmlFor="crg-to"><Input id="crg-to" type="date" value={to} min={from} onChange={(e) => setTo(e.target.value)} /></Field>
      </div>
      <Loaded query={q}>{(rows) => <Rows rows={rows} empty="Nothing in these dates." cols={[["day", "Date"], ["kind", "Voucher"], ["no", "No"], ["quantity", "MT"], ["detail", "Detail"]]} />}</Loaded>
    </div>
  );
}

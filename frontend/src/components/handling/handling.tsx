"use client";

import Link from "next/link";
import { useParams, useRouter, useSearchParams } from "next/navigation";
import { createContext, useContext, useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowUpRight, ChevronDown, FileText, Lock, Pencil, Plus, ReceiptIndianRupee, TrainFront, Trash2, Truck, X } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, errorMessage } from "@/lib/api";
import { downloadFile } from "@/lib/documents";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { Loaded, fieldErrors } from "@/components/admin/shared";
import { can } from "@/lib/permissions";
import { Dialog, DialogContent } from "@/components/ui/overlay";
import { MakerSelect, convertQuantity, packQuantity, type PickOptions } from "@/components/stockpick/stock-picker";

/*
 * Handling & Transporting, H&T (local demo, plug-in module "handling"). A vendor's material comes by rake;
 * labour gangs unload each wagon Direct (straight into trucks) or Indirect (dumped on the railway
 * platform, then loaded into trucks). Trucks carry it to the local warehouse or godown, which signs for
 * it and takes it over (the warehouse is its own business: the Warehouse (CNF) module), or straight to
 * the vendor's party. The business sells only the
 * service: the vendor is billed at the contract's rate (a tonne, a bag, a tonne-km or a trip, as the
 * place bills) and the gangs earn the Labour Charges Master rate. This screen shows the server's
 * checks and never decides them.
 */

type Opt = { id: string; name: string };
type Site = { id: string; code: string; name: string; kind: "rake_point" | "warehouse" | "godown"; active: boolean; railwayFreeHours?: number | null; parentId?: string | null };
type Setup = {
  services: { id: string; code: string; name: string; kind: string; itemId: string; item: string; sac: string; gstRate: string; active: boolean }[];
  sites: Site[];
  gangTypes: { id: string; code: string; name: string; active: boolean }[];
  gangs: { id: string; code: string; name: string; gangTypeId: string; gangType: string; party: string; leader: string | null; headcount: number; active: boolean; pan?: string | null }[];
  labourRates: { id: string; gangTypeId: string; gangType: string; operation: string; siteId: string | null; site: string; basis: string; rate: string; validFrom: string }[];
  vehicles: { id: string; vehicleNo: string; kind: string; owner: string | null; capacity: string | null; active: boolean; transporter: string | null; transporterId: string | null; party: string | null;
    insuranceUpto?: string | null; fitnessUpto?: string | null; permitUpto?: string | null; pucUpto?: string | null }[];
  transporters: { id: string; code: string; name: string; phone: string | null; party: string; active: boolean; pan?: string | null; gstMode?: string; tdsDeclaredOn?: string | null }[];
  truckRates: { id: string; distanceId: string; route: string; transporterId: string | null; transporter: string; basis: string; rate: string; validFrom: string }[];
  suppliers: Opt[];
  serviceItems: Opt[];
  distances: { id: string; fromSiteId: string; from: string; toSiteId: string | null; to: string; km: string; active: boolean }[];
  contracts: { id: string; code: string; name: string; customerId: string; customer: string; customerAddress?: string; validFrom: string; validTo: string | null; freeHours: number; transportGst: string; active: boolean; transportExempt?: boolean; handlingExempt?: boolean; workOrderNo?: string | null;
    rates: { serviceId: string; service: string; kind: string; basis: string; clientRate: string }[] }[];
  rakeLookups?: { id: string; kind: "rake_type" | "demurrage_type" | "admin_charge"; name: string; active: boolean }[];
  goodsItems?: Opt[];
  settings: { labourItemId: string | null; hireItemId: string | null; demurrageItemId: string | null; wharfageItemId: string | null; railwaySupplierId: string | null; railwaySupplier: string | null } | null;
};
type Job = {
  id: string; no: number; branchId: string; contractId: string; contract: string; customer: string; customerGstin?: string; siteId: string; site: string; rrNo: string;
  placedAt: string; releasedAt: string | null; freeHours: number; hoursAtSiding: string | null; lateHours: string | null; status: string; cancelReason: string | null;
  closedBy: string | null; invoiceId: string | null; invoiceNo: string | null; invoiceTotal: string | null; version: number;
  wagons: { id: string; wagonNo: string; goods: string; rrQty: string; rrBags: number | null; direct: string; indirect: string; balance: string }[];
  unloads: { id: string; date: string; wagonNo: string; goods: string; gang: string; operation: string; quantity: string; bags: number | null; damagedBags?: number; wages: string; wageRate: string | null; wageBasis: string | null; labourEntryNo: string | null }[];
  loads: { id: string; date: string; truckNo: string; vehicleId?: string | null; goods: string; source: string; quantity: string; bags: number | null; toKind: string; to: string; transport: boolean; km: string | null; challanNo: string | null;
    hire: string | null; hiredFrom: string | null; hireEntryNo: string | null; hireBasis?: string | null; grossWt?: string | null; tareWt?: string | null; driver?: string | null;
    ewayBillNo?: string | null; goodsValue?: string | null; consigneeGstin?: string | null; receivedOn?: string | null; receivedQty?: string | null; receivedBags?: number | null; receiptNote?: string | null; transitShort?: string | null }[];
  position: { goods: string; rrQty: string; direct: string; indirect: string; inWagons: string; fromWagon: string; fromPlatform: string; onPlatform: string; directOpen: string; toGodown: string; toParty: string }[];
  bill: { kind: string; service: string; basis: string; quantity: string; rate: string; amount: string; rcm: boolean; exempt?: boolean }[];
  workOrderNo?: string | null; ratesFrozen?: boolean;
  transportInvoiceId: string | null; transportInvoiceNo: string | null; transportInvoiceTotal: string | null; transportGst: string;
  railwayCharges: { id: string; kind: string; date: string; units: string; period: string; rate: string; amount: string; circular: string | null; receiptNo: string | null; purchaseBillNo: string | null; entryNo: string; cancelReason?: string | null }[];
  railwayAmount: string;
  extras?: { id: string; service: string; quantity: string; note: string | null }[];
  otherExpenses?: { id: string; date: string; party: string; item: string; description: string; quantity: string; rate: string; amount: string; purchaseBillNo: string | null; entryNo: string; cancelReason: string | null;
    loadId?: string | null; costKind?: string | null }[];
  otherExpensesAmount?: string; hire?: string; damagedBags?: number; transitShort?: string; railwayFreeHours?: number | null; railwayOverHours?: string | null;
  amount: string; wages: string; problems: string[];
  customerId?: string; rack?: Rack | null;
};
type RackLine = { id: string; itemId: string; item: string; manufacturerId: string | null; manufacturer: string | null; packingSizeId: string | null; pack: string | null; unit: string; unitLabel: string;
  batchDate: string; quantity: string; altQuantity: string | null; wagons: number; version: number };
type Paper = { daNo: string | null; daDate: string | null; rrNo: string; rrDate: string | null; crrNo: string | null; crrDate: string | null };
type Rack = {
  refNo: string | null; seqNo: string; rakeDate: string | null; daNo: string | null; daDate: string | null; rrDate: string | null; crrNo: string | null; crrDate: string | null;
  wagonCount: number | null; rakeTypeId: string | null; rakeType: string | null; demurrageTypeId: string | null; demurrageType: string | null;
  demurrageHours: string; wharfageHours: string; demurrageAmount: string; wharfageAmount: string; customerAddress: string; crrFile: string | null;
  papers: Paper[]; createdBy?: string | null; createdAt?: string | null; updatedBy?: string | null; updatedAt?: string | null;
  products: RackLine[]; productTotal: { unit: string; quantity: string; altQuantity: string; wagons: number };
  adminCharges?: { id: string; particularId: string; particular: string; amount: string; remarks: string | null }[];
  wagonEntries?: WagonEntry[]; distributions?: Distribution[]; challans?: Challan[];
  totals?: { received: string; handled: string; handledNet: string; distributed: string; moved: string; movedNet: string; adminAmount: string };
  problems?: string[];
  allocations?: Allocation[];
};
type WagonEntry = { id: string; wagonNo: string; productId: string | null; product: string; quantity: string | null; altQuantity: string | null; shortage: string; excess: string; total: string;
  direct: string; indirect: string; gangId: string | null; gang: string | null; remarks: string | null; billed: boolean; matched: string };
type Distribution = { id: string; productId: string; product: string; wagons: number; quantity: string; altQuantity: string | null; shortage: string; excess: string; total: string;
  transporterId: string; transporter: string; warehouseId: string; warehouse: string; remarks: string | null; version: number;
  godowns: { warehouseId: string; warehouse: string; godownId: string; godown: string; quantity: string }[] };
type Challan = { id: string; movement: "local" | "rack"; challanNo: string; manualNo: string; date: string; productId: string; product: string; quantity: string; altQuantity: string | null;
  vehicleId: string | null; truckNo: string; transporterId: string; transporter: string; warehouseId: string; warehouse: string; godownId: string; godown: string;
  shortage: string; excess: string; total: string; gangId: string | null; gang: string | null; remarks: string | null; whPartyId: string | null; whParty: string | null;
  consigneeId: string | null; consignee: string | null; consignorId: string | null; consignor: string | null; status: "active" | "cancelled"; version: number;
  wagons: { wagonId: string; wagonNo: string; quantity: string }[]; matched: string };
type Allocation = { productId: string; transporterId: string; transporter: string; warehouseId: string; warehouse: string; godownId: string; godown: string; allocated: string; moved: string };
type Party = { id: string; name: string; address: string | null; gstin: string | null; warehousing: boolean; consignee: boolean; consignor: boolean; active: boolean;
  // From the group Party master when the H&T party is linked to one (contact and PAN only with its view right).
  partyId?: string | null; code?: string | null; pan?: string | null; mobile?: string | null; email?: string | null;
  stateId?: string | null; state?: string | null; districtId?: string | null; district?: string | null; blockId?: string | null; block?: string | null; pin?: string | null };
type Tile = "admin" | "wagon" | "distribution" | "challan";

const KIND: Record<string, string> = { rake_point: "Rake point", warehouse: "Warehouse", godown: "Godown" };
const OP: Record<string, string> = { direct: "Direct", indirect: "Indirect" };
const BASIS: Record<string, string> = { MT: "a tonne", BAG: "a bag", MTKM: "a tonne-km", TRIP: "a trip", NOS: "a unit" };
const UNIT: Record<string, string> = { MT: "MT", BAG: "bags", MTKM: "MT-km", TRIP: "trips", NOS: "units" };
const addDays = (iso: string, n: number) => { const d = new Date(`${iso}T00:00:00Z`); d.setUTCDate(d.getUTCDate() + n); return d.toISOString().slice(0, 10); };
const dmy = (v: string | null | undefined) => (v ? v.split("-").reverse().join("/") : "—");
const VKIND: Record<string, string> = { own: "Own", transporter: "Local transporter's", direct: "Direct (owner)", vendor: "Vendor's" };
const RLY: Record<string, string> = { demurrage: "Demurrage", wharfage: "Wharfage" };
const TRIP_COST: Record<string, string> = { diesel: "Diesel", driver: "Driver", toll: "Toll", repair: "Repair", other: "Other trip cost" };
const today = () => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
const istInput = (v: string) => (v ? `${v}:00+05:30` : "");
const showTime = (v: string | null) => (v ? new Date(v).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false }) : "—");
/** DD/MM/YYYY HH:MM, 24-hour IST. */
const istTime = (v: string | null | undefined) => (v ? new Date(v).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false, day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" }).replace(",", "") : "");

function useHandling<T>(path: string, enabled = true) {
  const { companyId } = useCompany();
  return useQuery({ queryKey: ["handling", companyId, path], queryFn: ({ signal }) => api<T>(`/c/${companyId}/handling/${path}`, { signal }), enabled });
}
function useHandlingCall() {
  const { companyId } = useCompany();
  const qc = useQueryClient();
  return {
    call: <T,>(path: string, method: "POST" | "PUT" | "DELETE", body?: unknown) => api<T>(`/c/${companyId}/handling/${path}`, { method, body }),
    refresh: () => qc.invalidateQueries({ queryKey: ["handling", companyId] }),
  };
}
function useAllowed(res: string) {
  const { perms } = useCompany();
  return perms.modules.includes("handling") && !!perms.permissions[res]?.includes("VIEW");
}
/** Why a truck needs no e-way bill when no goods value is given (a demo list; the company confirms which apply). */
const EWAY_EXEMPT = [
  { value: "annexure", label: "Goods in the Annexure to Rule 138(14)" },
  { value: "non_motorised", label: "Non-motorised conveyance" },
  { value: "customs", label: "Under customs control or seal" },
  { value: "other", label: "Other (write the reason)" },
];

/** GST rates, RCM and exemptions in this demo are Duet's defaults, not approved for production. */
function DemoDefaults() {
  return <p className="mb-2 rounded border border-dashed px-2 py-1 text-xs text-muted-foreground" data-demo-defaults>Demo defaults: the GST rate, GTA reverse charge and the exemption options here are Duet&apos;s assumptions for the demo, not an approval for production. Confirm them with your tax adviser before live use.</p>;
}

/** GST on a transporter's hire (a demo default list; see DemoDefaults). */
const GST_MODE: Record<string, string> = { none: "Not a GTA: no GST", rcm: "GTA, GST 5% paid by us (reverse charge)", forward: "GTA charging GST on its bill" };

function NoAccess() {
  return <Card className="mx-auto mt-10 max-w-lg"><EmptyState icon={<Lock />} title="No access">H&T is off here, or you have no right to view it.</EmptyState></Card>;
}
function BranchPick({ value, onChange, disabled = false }: { value: string; onChange: (v: string) => void; disabled?: boolean }) {
  const { company } = useCompany();
  return (
    <div className="max-w-xs">
      <Field label="Branch" htmlFor="hd-branch">
        <Select id="hd-branch" value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
          {company.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select>
      </Field>
    </div>
  );
}
function useBranch() {
  const { company, branchId } = useCompany();
  return useState(branchId ?? company.branches[0]?.id ?? "");
}

// ---------- A small form: text, number, date and choice fields posted as one body ----------

type FormField = { name: string; label: string; type?: "text" | "number" | "date" | "datetime-local" | "select"; options?: { value: string; label: string }[]; upper?: boolean; int?: boolean; bool?: boolean; initial?: string };

function QuickForm({ id, fields, button, submit, onDone, extra }: {
  id: string; fields: FormField[]; button: string; submit: (body: Record<string, unknown>) => Promise<unknown>; onDone?: () => void; extra?: Record<string, unknown>;
}) {
  const blank = () => Object.fromEntries(fields.map((f) => [f.name, f.initial ?? ""]));
  const [v, setV] = useState<Record<string, string>>(blank);
  const save = useMutation({
    mutationFn: () => {
      const body: Record<string, unknown> = { ...extra };
      for (const f of fields) {
        const x = v[f.name] ?? "";
        body[f.name] = f.bool ? x === "yes" : f.int ? (x === "" ? null : Number(x)) : f.type === "datetime-local" ? istInput(x) : x;
      }
      return submit(body);
    },
    onSuccess: () => { setV(blank()); onDone?.(); },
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
        {fe.rates && <span className="ml-3 text-sm text-destructive">{fe.rates}</span>}
      </div>
    </div>
  );
}

// A master switched off stays on old records but cannot be chosen for new work.
const LOOKUP: Record<string, string> = { rake_type: "Rack type", demurrage_type: "Demurrage type", admin_charge: "Admin charge particular" };

/** The vendor's parties a Rack Movement challan names: warehousing party, consignee (bill to), consignor (ship to).
 * Each may point to an approved Party of the group's Party master, from which the pickers read its code, PAN,
 * mobile, email and place; the link needs the Party master's view right. */
function PartiesCard({ edit, change }: { edit: boolean; change: boolean }) {
  const { companyId, perms } = useCompany();
  const q = useHandling<{ parties: Party[] }>("parties");
  const { call, refresh } = useHandlingCall();
  const mayLink = can(perms, "master.party", "VIEW");
  const masters = useQuery({
    queryKey: ["handling", companyId, "party-masters"], enabled: mayLink && (edit || change),
    queryFn: () => api<{ parties: { id: string; code: string; legalName: string }[] }>(`/c/${companyId}/masters/parties?approval=approved&pageSize=500`),
  });
  const options = (masters.data?.parties ?? []).map((m) => ({ value: m.id, label: `${m.code} · ${m.legalName}` }));
  const link = useMutation({ mutationFn: ({ id, partyId }: { id: string; partyId: string }) => call(`parties/${id}/master`, "PUT", { partyId }),
    onSuccess: refresh, onError: (e) => toast.error(errorMessage(e)) });
  const yesNo = [{ value: "no", label: "No" }, { value: "yes", label: "Yes" }];
  const roles = (p: Party) => [p.warehousing && "Warehousing party", p.consignee && "Consignee", p.consignor && "Consignor"].filter(Boolean).join(", ");
  return (
    <Card className="p-3" id="parties" data-master="parties">
      <h2 className="mb-2 font-medium">Parties for Rack Movement</h2>
      {(q.data?.parties ?? []).length === 0 ? <p className="text-sm text-muted-foreground">None yet.</p> : (q.data?.parties ?? []).map((p) => (
        <div key={p.id} className="flex flex-wrap items-center gap-2 text-sm" data-party-master={p.name}>
          <span>{p.name} · {roles(p)}{p.gstin ? ` · ${p.gstin}` : ""}{p.code ? ` · Party master ${p.code}` : " · not linked to the Party master"}
            {p.district ? ` · ${[p.block, p.district, p.state].filter(Boolean).join(", ")}` : ""}</span>
          {change && mayLink && <Select aria-label={`Party master of ${p.name}`} className="h-8 w-60" value={p.partyId ?? ""} onChange={(e) => link.mutate({ id: p.id, partyId: e.target.value })}>
            <option value="">Not linked</option>{options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}</Select>}
          <ActiveToggle kind="parties" id={p.id} active={p.active} edit={change} />
        </div>
      ))}
      {edit && <QuickForm id="hs-party" button="Add party" submit={(b) => call("parties", "POST", b)} onDone={refresh} fields={[
        { name: "name", label: "Name" }, { name: "address", label: "Address" }, { name: "gstin", label: "GSTIN", upper: true },
        { name: "warehousing", label: "Warehousing party", type: "select", bool: true, options: yesNo },
        { name: "consignee", label: "Consignee (bill to)", type: "select", bool: true, options: yesNo },
        { name: "consignor", label: "Consignor (ship to)", type: "select", bool: true, options: yesNo },
        ...(mayLink ? [{ name: "partyId", label: "Party master (approved)", type: "select" as const, options }] : []),
      ]} />}
      {(edit || change) && !mayLink && <p className="mt-2 text-xs text-muted-foreground">Linking a party to the Party master needs the right to view the Party master.</p>}
    </Card>
  );
}

function ActiveToggle({ kind, id, active, edit }: { kind: string; id: string; active: boolean; edit: boolean }) {
  const { call, refresh } = useHandlingCall();
  const set = useMutation({
    mutationFn: () => call(`masters/${kind}/${id}/active`, "PUT", { active: !active }),
    onSuccess: () => refresh(),
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <span className="ml-1 inline-flex items-center gap-1">
      {!active && <Badge tone="outline">Inactive</Badge>}
      {edit && <Button size="sm" variant="ghost" className="h-6 px-2 text-xs" loading={set.isPending} onClick={() => set.mutate()}>{active ? "Deactivate" : "Activate"}</Button>}
    </span>
  );
}

// ---------- Masters ----------

export function HandlingSetupView() {
  const { perms } = useCompany();
  const allowed = useAllowed("handling.setup");
  const [branch, setBranch] = useBranch();
  const q = useHandling<Setup>(`setup?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = useHandlingCall();
  const edit = can(perms, "handling.setup", "CREATE");
  const change = can(perms, "handling.setup", "EDIT");
  if (!allowed) return <NoAccess />;
  const post = (path: string) => (body: Record<string, unknown>) => call(path, "POST", body);
  return (
    <div className="space-y-4">
      <PageHeader title="H&T masters" description="Rake points, warehouses and godowns, labour gangs and what they earn, transporters, vehicles, distances and truck rates, services and each vendor's rates." />
      <BranchPick value={branch} onChange={setBranch} />
      <Loaded query={q}>
        {(d) => {
          const rakePoints = d.sites.filter((s) => s.kind === "rake_point");
          const stores = d.sites.filter((s) => s.kind !== "rake_point");
          const siteOpt = (s: Site) => ({ value: s.id, label: `${s.code} · ${s.name}` });
          return (
            <div className="grid gap-4 lg:grid-cols-2">
              <Card className="p-3" id="sites" data-master="sites">
                <h2 className="mb-2 font-medium">Rake points, warehouses and godowns</h2>
                {d.sites.length === 0 ? <p className="text-sm text-muted-foreground">No place yet.</p> : d.sites.map((s) => (
                  <div key={s.id} className="text-sm" data-site={s.code}><code>{s.code}</code> · {s.name} <Badge tone="outline">{KIND[s.kind]}</Badge>{s.railwayFreeHours != null ? ` · railway free time ${s.railwayFreeHours} h` : ""}{s.parentId ? ` · under ${d.sites.find((x) => x.id === s.parentId)?.name ?? ""}` : ""}<ActiveToggle kind="sites" id={s.id} active={s.active} edit={change} /></div>
                ))}
                {edit && <QuickForm id="hs-site" button="Add place" extra={{ branchId: branch }} submit={post("sites")} onDone={refresh} fields={[
                  { name: "code", label: "Code", upper: true }, { name: "name", label: "Name" },
                  { name: "kind", label: "Kind", type: "select", options: [{ value: "rake_point", label: "Rake point" }, { value: "warehouse", label: "Warehouse" }, { value: "godown", label: "Godown" }] },
                  { name: "railwayFreeHours", label: "Railway free hours (rake point)", type: "number", int: true },
                  { name: "parentId", label: "Under warehouse (godown)", type: "select", options: d.sites.filter((x) => x.kind === "warehouse" && x.active).map((x) => ({ value: x.id, label: x.name })) },
                ]} />}
              </Card>
              <Card className="p-3" id="gang-types" data-master="gang-types">
                <h2 className="mb-2 font-medium">Labour gang group types</h2>
                {d.gangTypes.length === 0 ? <p className="text-sm text-muted-foreground">No group type yet.</p> : d.gangTypes.map((t) => (
                  <div key={t.id} className="text-sm"><code>{t.code}</code> · {t.name}<ActiveToggle kind="gang-types" id={t.id} active={t.active} edit={change} /></div>
                ))}
                {edit && <QuickForm id="hs-gt" button="Add group type" submit={post("gang-types")} onDone={refresh} fields={[{ name: "code", label: "Code", upper: true }, { name: "name", label: "Name" }]} />}
              </Card>
              <Card className="p-3" id="rake-lookups" data-master="rake-lookups">
                <h2 className="mb-2 font-medium">Rack types, demurrage types and admin charge particulars</h2>
                {(d.rakeLookups ?? []).length === 0 ? <p className="text-sm text-muted-foreground">None yet.</p> : (d.rakeLookups ?? []).map((t) => (
                  <div key={t.id} className="text-sm">{LOOKUP[t.kind]} · {t.name}<ActiveToggle kind="rake-lookups" id={t.id} active={t.active} edit={change} /></div>
                ))}
                {edit && <QuickForm id="hs-rl" button="Add" submit={post("rake-lookups")} onDone={refresh} fields={[
                  { name: "kind", label: "List", type: "select", options: Object.entries(LOOKUP).map(([value, label]) => ({ value, label })) }, { name: "name", label: "Name" }]} />}
              </Card>
              <PartiesCard edit={edit} change={change} />
              <Card className="p-3" id="gangs" data-master="gangs">
                <h2 className="mb-2 font-medium">Labour gangs</h2>
                {d.gangs.length === 0 ? <p className="text-sm text-muted-foreground">No gang yet.</p> : d.gangs.map((g) => (
                  <div key={g.id} className="text-sm" data-gang={g.code}><code>{g.code}</code> · {g.name} · {g.gangType} · {g.headcount} people{g.leader ? ` · ${g.leader}` : ""}{g.pan ? ` · PAN ${g.pan}` : " · no PAN"} · ledger {g.party}<ActiveToggle kind="gangs" id={g.id} active={g.active} edit={change} /></div>
                ))}
                {edit && <QuickForm id="hs-gang" button="Add gang" extra={{ branchId: branch }} submit={post("gangs")} onDone={refresh} fields={[
                  { name: "code", label: "Code", upper: true }, { name: "name", label: "Name" },
                  { name: "gangTypeId", label: "Group type", type: "select", options: d.gangTypes.filter((t) => t.active).map((t) => ({ value: t.id, label: t.name })) },
                  { name: "supplierId", label: "Party ledger (wages billed to)", type: "select", options: d.suppliers.map((x) => ({ value: x.id, label: x.name })) },
                  { name: "leader", label: "Leader (sardar)" }, { name: "headcount", label: "Headcount", type: "number", int: true }, { name: "pan", label: "Sardar's PAN (for TDS)", upper: true },
                ]} />}
              </Card>
              <Card className="p-3" id="labour-charges" data-master="labour-charges">
                <h2 className="mb-2 font-medium">Labour charges</h2>
                <p className="mb-2 text-xs text-muted-foreground">What a gang type earns for Direct or Indirect unloading, a tonne or a bag, from a date. A rake point&apos;s own rate comes before the branch&apos;s.</p>
                {d.labourRates.length === 0 ? <p className="text-sm text-muted-foreground">No labour charge yet.</p> : (
                  <Table>
                    <THead><tr><TH>Gang type</TH><TH>Work</TH><TH>Where</TH><TH>Rate</TH><TH>From</TH></tr></THead>
                    <tbody>{d.labourRates.map((r) => (
                      <TR key={r.id}><TD>{r.gangType}</TD><TD>{OP[r.operation]}</TD><TD>{r.site}</TD><TD className="tabular-nums">₹{r.rate} {BASIS[r.basis]}</TD><TD>{r.validFrom.split("-").reverse().join("/")}</TD></TR>
                    ))}</tbody>
                  </Table>
                )}
                {edit && <QuickForm id="hs-lr" button="Add labour charge" extra={{ branchId: branch }} submit={post("labour-rates")} onDone={refresh} fields={[
                  { name: "gangTypeId", label: "Gang type", type: "select", options: d.gangTypes.filter((t) => t.active).map((t) => ({ value: t.id, label: t.name })) },
                  { name: "operation", label: "Work", type: "select", options: [{ value: "direct", label: "Direct (wagon to truck)" }, { value: "indirect", label: "Indirect (platform dump, then truck)" }] },
                  { name: "siteId", label: "Rake point (blank: all)", type: "select", options: rakePoints.map(siteOpt) },
                  { name: "basis", label: "Paid", type: "select", options: [{ value: "MT", label: "A tonne (MT)" }, { value: "BAG", label: "A bag" }] },
                  { name: "rate", label: "Rate ₹" }, { name: "validFrom", label: "From", type: "date", initial: today() },
                ]} />}
              </Card>
              <Card className="p-3" id="transporters" data-master="transporters">
                <h2 className="mb-2 font-medium">Transporters</h2>
                <p className="mb-2 text-xs text-muted-foreground">Local transporters who give trucks at the rake point. Our own trucks need no transporter; a truck hired straight from its owner is a Direct vehicle.</p>
                {d.transporters.length === 0 ? <p className="text-sm text-muted-foreground">No transporter yet.</p> : d.transporters.map((x) => (
                  <div key={x.id} className="text-sm" data-transporter={x.code}><code>{x.code}</code> · {x.name}{x.phone ? ` · ${x.phone}` : ""} · {GST_MODE[x.gstMode ?? "none"]}{x.pan ? ` · PAN ${x.pan}` : " · no PAN"}{x.tdsDeclaredOn ? ` · 194C(6) declaration ${dmy(x.tdsDeclaredOn)}` : ""} · ledger {x.party}<ActiveToggle kind="transporters" id={x.id} active={x.active} edit={change} /></div>
                ))}
                {edit && <QuickForm id="hs-tr" button="Add transporter" extra={{ branchId: branch }} submit={post("transporters")} onDone={refresh} fields={[
                  { name: "code", label: "Code", upper: true }, { name: "name", label: "Name" }, { name: "phone", label: "Phone" },
                  { name: "supplierId", label: "Party ledger (hire billed to)", type: "select", options: d.suppliers.map((x) => ({ value: x.id, label: x.name })) },
                  { name: "gstMode", label: "GST on its hire", type: "select", options: Object.entries(GST_MODE).map(([value, label]) => ({ value, label })) },
                  { name: "pan", label: "PAN (for TDS)", upper: true }, { name: "tdsDeclaredOn", label: "194C(6) declaration (10 trucks or fewer) on", type: "date" },
                ]} />}
              </Card>
              <Card className="p-3" id="vehicles" data-master="vehicles">
                <h2 className="mb-2 font-medium">Vehicles</h2>
                {d.vehicles.length === 0 ? <p className="text-sm text-muted-foreground">No vehicle yet.</p> : d.vehicles.map((x) => (
                  <div key={x.id} className="text-sm" data-vehicle={x.vehicleNo}><code>{x.vehicleNo}</code> · {VKIND[x.kind] ?? x.kind}{x.transporter ? ` · ${x.transporter}` : ""}{x.owner ? ` · ${x.owner}` : ""}{x.capacity ? ` · ${x.capacity} MT` : ""}<ActiveToggle kind="vehicles" id={x.id} active={x.active} edit={change} />
                    {x.kind !== "vendor" && <Papers v={x} />}</div>
                ))}
                {edit && <QuickForm id="hs-veh" button="Add vehicle" extra={{ branchId: branch }} submit={post("vehicles")} onDone={refresh} fields={[
                  { name: "vehicleNo", label: "Vehicle no", upper: true },
                  { name: "kind", label: "Kind", type: "select", options: Object.entries(VKIND).map(([value, label]) => ({ value, label })) },
                  { name: "transporterId", label: "Transporter (local transporter's truck)", type: "select", options: d.transporters.filter((t) => t.active).map((t) => ({ value: t.id, label: `${t.code} · ${t.name}` })) },
                  { name: "supplierId", label: "Owner's party ledger (Direct truck)", type: "select", options: d.suppliers.map((x) => ({ value: x.id, label: x.name })) },
                  { name: "owner", label: "Owner name" }, { name: "capacity", label: "Capacity (MT)" },
                  { name: "insuranceUpto", label: "Insurance valid to", type: "date" }, { name: "fitnessUpto", label: "Fitness valid to", type: "date" },
                  { name: "permitUpto", label: "Permit valid to", type: "date" }, { name: "pucUpto", label: "PUC valid to", type: "date" },
                ]} />}
                {change && d.vehicles.length > 0 && <QuickForm id="hs-papers" button="Save renewed papers" submit={({ vehicleId, ...b }) => call(`vehicles/${String(vehicleId)}/papers`, "PUT", b)} onDone={refresh} fields={[
                  { name: "vehicleId", label: "Vehicle", type: "select", options: d.vehicles.filter((x) => x.kind !== "vendor").map((x) => ({ value: x.id, label: x.vehicleNo })) },
                  { name: "insuranceUpto", label: "Insurance valid to", type: "date" }, { name: "fitnessUpto", label: "Fitness valid to", type: "date" },
                  { name: "permitUpto", label: "Permit valid to", type: "date" }, { name: "pucUpto", label: "PUC valid to", type: "date" },
                ]} />}
              </Card>
              <Card className="p-3" id="distances" data-master="distances">
                <h2 className="mb-2 font-medium">Distances</h2>
                {d.distances.length === 0 ? <p className="text-sm text-muted-foreground">No route yet.</p> : d.distances.map((x) => (
                  <div key={x.id} className="text-sm">{x.from} → {x.to}: {x.km} km<ActiveToggle kind="distances" id={x.id} active={x.active} edit={change} /></div>
                ))}
                {edit && <QuickForm id="hs-dist" button="Add route" extra={{ branchId: branch }} submit={post("distances")} onDone={refresh} fields={[
                  { name: "fromSiteId", label: "From rake point", type: "select", options: rakePoints.map(siteOpt) },
                  { name: "toSiteId", label: "To warehouse or godown", type: "select", options: stores.map(siteOpt) },
                  { name: "toPlace", label: "Or to a place (party)" }, { name: "km", label: "Km" },
                ]} />}
              </Card>
              <Card className="p-3 lg:col-span-2" id="truck-rates" data-master="truck-rates">
                <h2 className="mb-2 font-medium">Truck rates</h2>
                <p className="mb-2 text-xs text-muted-foreground">What a hired truck earns on a Distance Master route, a tonne, a bag or a trip, from a date. A transporter&apos;s own rate comes before the general one. Closing a rake bills the hire to the transporter or owner.</p>
                {d.truckRates.length === 0 ? <p className="text-sm text-muted-foreground">No truck rate yet.</p> : (
                  <Table>
                    <THead><tr><TH>Route</TH><TH>Transporter</TH><TH>Rate</TH><TH>From</TH></tr></THead>
                    <tbody>{d.truckRates.map((r) => (
                      <TR key={r.id} data-truck-rate={r.id}><TD>{r.route}</TD><TD>{r.transporter}</TD><TD className="tabular-nums">₹{r.rate} {BASIS[r.basis]}</TD><TD>{r.validFrom.split("-").reverse().join("/")}</TD></TR>
                    ))}</tbody>
                  </Table>
                )}
                {edit && <QuickForm id="hs-trate" button="Add truck rate" extra={{ branchId: branch }} submit={post("truck-rates")} onDone={refresh} fields={[
                  { name: "distanceId", label: "Route", type: "select", options: d.distances.filter((x) => x.active).map((x) => ({ value: x.id, label: `${x.from} → ${x.to} (${x.km} km)` })) },
                  { name: "transporterId", label: "Transporter (blank: any hired truck)", type: "select", options: d.transporters.filter((t) => t.active).map((t) => ({ value: t.id, label: `${t.code} · ${t.name}` })) },
                  { name: "basis", label: "Paid", type: "select", options: [{ value: "MT", label: "A tonne (MT)" }, { value: "BAG", label: "A bag" }, { value: "TRIP", label: "A trip" }] },
                  { name: "rate", label: "Rate ₹" }, { name: "validFrom", label: "From", type: "date", initial: today() },
                ]} />}
              </Card>
              <Services setup={d} edit={edit} change={change} />
              <Contracts setup={d} branch={branch} edit={edit} change={change} />
              <BranchSettings setup={d} branch={branch} edit={change} />
            </div>
          );
        }}
      </Loaded>
    </div>
  );
}

function Services({ setup: d, edit, change }: { setup: Setup; edit: boolean; change: boolean }) {
  const { companyId } = useCompany();
  const { call, refresh } = useHandlingCall();
  const items = useQuery({ queryKey: ["handling-items", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string; kind: string }[] }>(`/c/${companyId}/inventory/items`), enabled: edit });
  return (
    <Card className="p-3" id="services" data-master="services">
      <h2 className="mb-2 font-medium">Services</h2>
      <p className="mb-2 text-xs text-muted-foreground">Each service is billed as a service item of Items; the bill takes its SAC and GST rate.</p>
      {d.services.length === 0 ? <p className="text-sm text-muted-foreground">No service yet.</p> : d.services.map((s) => (
        <div key={s.id} className="text-sm"><code>{s.code}</code> · {s.name} · {s.kind} · SAC {s.sac || "missing"} · GST {s.gstRate}%<ActiveToggle kind="services" id={s.id} active={s.active} edit={change} /></div>
      ))}
      {edit && <QuickForm id="hs-svc" button="Add service" submit={(b) => call("services", "POST", b)} onDone={refresh} fields={[
        { name: "code", label: "Code", upper: true }, { name: "name", label: "Name" },
        { name: "kind", label: "Work", type: "select", options: [{ value: "direct", label: "Direct unloading" }, { value: "indirect", label: "Indirect unloading" }, { value: "transport", label: "Transport" },
          { value: "other", label: "Other (stitching, tarpaulin, weighment)" }] },
        { name: "itemId", label: "Service item", type: "select", options: (items.data?.items ?? []).filter((i) => i.kind === "service").map((i) => ({ value: i.id, label: `${i.code} · ${i.name}` })) },
      ]} />}
    </Card>
  );
}

function Contracts({ setup: d, branch, edit, change }: { setup: Setup; branch: string; edit: boolean; change: boolean }) {
  const { companyId } = useCompany();
  const { call, refresh } = useHandlingCall();
  const customers = useQuery({ queryKey: ["handling-customers", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string }[] }>(`/c/${companyId}/sales/customers?pageSize=200`), enabled: edit });
  const [f, setF] = useState({ customerId: "", code: "", name: "", validFrom: today(), validTo: "", freeHours: "9", transportGst: "forward", workOrderNo: "", transportExempt: false, handlingExempt: false });
  const [rates, setRates] = useState<Record<string, { basis: string; clientRate: string }>>({});
  const save = useMutation({
    mutationFn: () => call("contracts", "POST", { ...f, branchId: branch, freeHours: Number(f.freeHours || "9"),
      rates: Object.entries(rates).filter(([, r]) => r.clientRate).map(([serviceId, r]) => ({ serviceId, ...r })) }),
    onSuccess: () => { setF({ customerId: "", code: "", name: "", validFrom: today(), validTo: "", freeHours: "9", transportGst: "forward", workOrderNo: "", transportExempt: false, handlingExempt: false }); setRates({}); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <Card className="p-3 lg:col-span-2" id="contracts" data-master="contracts">
      <h2 className="mb-2 font-medium">Vendor contracts and rates</h2>
      <p className="mb-2 text-xs text-muted-foreground">Each place bills its own way: a tonne or a bag for unloading; a tonne, a tonne-km, a bag or a trip for transport; a unit, tonne, bag or trip for other services. Rates are before GST.</p>
      <DemoDefaults />
      {d.contracts.length === 0 ? <p className="text-sm text-muted-foreground">No contract yet.</p> : d.contracts.map((c) => (
        <div key={c.id} className="mb-2 text-sm" data-contract={c.code}>
          <div><code>{c.code}</code> · {c.name} · {c.customer} · from {c.validFrom.split("-").reverse().join("/")}{c.validTo ? ` to ${c.validTo.split("-").reverse().join("/")}` : ""} · {c.freeHours} free hours · transport {c.transportExempt ? "exempt from GST" : c.transportGst === "rcm" ? "GTA under RCM (separate bill, no tax)" : "GST charged"}{c.handlingExempt ? " · handling exempt" : ""}{c.workOrderNo ? ` · WO ${c.workOrderNo}` : ""}<ActiveToggle kind="contracts" id={c.id} active={c.active} edit={change} /></div>
          <div className="text-muted-foreground">{c.rates.map((r) => `${r.service}: ₹${r.clientRate} ${BASIS[r.basis]}`).join(" · ")}</div>
        </div>
      ))}
      {change && d.contracts.some((c) => c.active && !c.validTo) && (
        <div className="border-t pt-2">
          <h3 className="text-sm font-medium">Give a contract its last day (before a renewal)</h3>
          <QuickForm id="hc-end" button="Save last day" submit={({ contractId, ...b }) => call(`contracts/${String(contractId)}/end`, "PUT", b)} onDone={refresh} fields={[
            { name: "contractId", label: "Contract", type: "select", options: d.contracts.filter((c) => c.active && !c.validTo).map((c) => ({ value: c.id, label: `${c.code} · ${c.customer}` })) },
            { name: "validTo", label: "Last day", type: "date", initial: today() },
          ]} />
          <p className="mt-1 text-xs text-muted-foreground">One contract is in force for a vendor at a branch on any day, so a renewal starts after the old one&apos;s last day.</p>
        </div>
      )}
      {edit && (
        <div className="mt-3 grid gap-2 border-t pt-3 sm:grid-cols-3">
          <Field label="Vendor (customer)" htmlFor="hc-cust" error={fe.customerId}>
            <Select id="hc-cust" value={f.customerId} onChange={(e) => setF({ ...f, customerId: e.target.value })}>
              <option value="">Choose</option>
              {(customers.data?.items ?? []).map((c) => <option key={c.id} value={c.id}>{c.code} · {c.name}</option>)}
            </Select>
          </Field>
          <Field label="Code" htmlFor="hc-code" error={fe.code}><Input id="hc-code" value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} /></Field>
          <Field label="Name" htmlFor="hc-name" error={fe.name}><Input id="hc-name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
          <Field label="Valid from" htmlFor="hc-from" error={fe.validFrom}><Input id="hc-from" type="date" value={f.validFrom} onChange={(e) => setF({ ...f, validFrom: e.target.value })} /></Field>
          <Field label="Valid to" htmlFor="hc-to" error={fe.validTo}><Input id="hc-to" type="date" value={f.validTo} onChange={(e) => setF({ ...f, validTo: e.target.value })} /></Field>
          <Field label="Free hours at the siding" htmlFor="hc-free" error={fe.freeHours}><Input id="hc-free" type="number" value={f.freeHours} onChange={(e) => setF({ ...f, freeHours: e.target.value })} /></Field>
          <Field label="Vendor's work order / PO no" htmlFor="hc-wo" error={fe.workOrderNo}><Input id="hc-wo" value={f.workOrderNo} onChange={(e) => setF({ ...f, workOrderNo: e.target.value })} /></Field>
          <Field label="Transport exempt (food grains, agricultural produce, organic manure)" htmlFor="hc-tex">
            <Select id="hc-tex" value={f.transportExempt ? "yes" : "no"} onChange={(e) => setF({ ...f, transportExempt: e.target.value === "yes" })}><option value="no">No</option><option value="yes">Yes, no GST</option></Select>
          </Field>
          <Field label="Handling exempt (agricultural produce)" htmlFor="hc-hex">
            <Select id="hc-hex" value={f.handlingExempt ? "yes" : "no"} onChange={(e) => setF({ ...f, handlingExempt: e.target.value === "yes" })}><option value="no">No</option><option value="yes">Yes, no GST</option></Select>
          </Field>
          <Field label="Transport GST" htmlFor="hc-gst" error={fe.transportGst}>
            <Select id="hc-gst" value={f.transportGst} onChange={(e) => setF({ ...f, transportGst: e.target.value })}>
              <option value="forward">GST charged on the bill (service item rate)</option>
              <option value="rcm">GTA under reverse charge (vendor pays 5%; vendor must have a GSTIN)</option>
            </Select>
          </Field>
          {d.services.filter((s) => s.active).map((s) => {
            const r = rates[s.id] ?? { basis: s.kind === "transport" ? "MTKM" : s.kind === "other" ? "NOS" : "MT", clientRate: "" };
            const bases = s.kind === "direct" || s.kind === "indirect" ? ["MT", "BAG"] : s.kind === "other" ? ["NOS", "MT", "BAG", "TRIP"] : ["MT", "MTKM", "BAG", "TRIP"];
            return (
              <div key={s.id} className="flex items-end gap-2 sm:col-span-3" data-rate={s.code}>
                <span className="w-48 pb-2 text-sm">{s.name}</span>
                <Field label="Rate ₹" htmlFor={`hc-r-${s.id}`}><Input id={`hc-r-${s.id}`} value={r.clientRate} onChange={(e) => setRates({ ...rates, [s.id]: { ...r, clientRate: e.target.value } })} /></Field>
                <Field label="Billed" htmlFor={`hc-b-${s.id}`}>
                  <Select id={`hc-b-${s.id}`} value={r.basis} onChange={(e) => setRates({ ...rates, [s.id]: { ...r, basis: e.target.value } })}>
                    {bases.map((b) => <option key={b} value={b}>{BASIS[b]}</option>)}
                  </Select>
                </Field>
              </div>
            );
          })}
          <div className="sm:col-span-3">
            {fe.rates && <p className="mb-1 text-sm text-destructive">{fe.rates}</p>}
            <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Add contract</Button>
          </div>
        </div>
      )}
    </Card>
  );
}

// A vehicle's papers: the dates they are valid to, and any that ran out.
function Papers({ v }: { v: Setup["vehicles"][number] }) {
  const now = today();
  const soon = addDays(now, 15);
  const list: [string, string | null | undefined][] = [["Insurance", v.insuranceUpto], ["Fitness", v.fitnessUpto], ["Permit", v.permitUpto], ["PUC", v.pucUpto]];
  const given = list.filter(([, d]) => d);
  if (given.length === 0) return <div className="text-xs text-muted-foreground">Papers not entered.</div>;
  return (
    <div className="text-xs text-muted-foreground" data-papers={v.vehicleNo}>
      {given.map(([k, d]) => <span key={k} className={`mr-2 ${d! < now ? "font-medium text-destructive" : d! <= soon ? "font-medium text-amber-600" : ""}`}>{k} to {dmy(d)}{d! < now ? " (ran out)" : d! <= soon ? " (renew soon)" : ""}</span>)}
    </div>
  );
}

// The expense items H&T's own bills use, and the railway's party ledger.
function BranchSettings({ setup: d, branch, edit }: { setup: Setup; branch: string; edit: boolean }) {
  const { call, refresh } = useHandlingCall();
  const st = d.settings;
  const [f, setF] = useState({ labourItemId: st?.labourItemId ?? "", hireItemId: st?.hireItemId ?? "", demurrageItemId: st?.demurrageItemId ?? "", wharfageItemId: st?.wharfageItemId ?? "", railwaySupplierId: st?.railwaySupplierId ?? "" });
  const save = useMutation({
    mutationFn: () => call(`branches/${branch}`, "PUT", f),
    onSuccess: () => { toast.success("Expense bill settings saved."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  const item = (id: string | null | undefined) => d.serviceItems.find((x) => x.id === id)?.name ?? "not chosen";
  const pick = (name: keyof typeof f, label: string, opts: Opt[]) => (
    <Field label={label} htmlFor={`hb-${name}`} error={fe[name]}>
      <Select id={`hb-${name}`} value={f[name]} onChange={(e) => setF({ ...f, [name]: e.target.value })}>
        <option value="">Choose</option>{opts.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
      </Select>
    </Field>
  );
  return (
    <Card className="p-3 lg:col-span-2" id="expense-settings" data-master="expense-settings">
      <h2 className="mb-2 font-medium">Expense bills</h2>
      <p className="mb-2 text-xs text-muted-foreground">Closing a rake makes a purchase bill to each gang and each transporter or truck owner at the rate masters; a railway charge makes one to the railway. Each posts to the party&apos;s ledger, and a payment in Finance settles it. Cancel these bills here in H&amp;T, not from Purchase, so the rake follows.</p>
      <p className="text-sm">Labour: {item(st?.labourItemId)} · Truck hire: {item(st?.hireItemId)} · Demurrage: {item(st?.demurrageItemId)} · Wharfage: {item(st?.wharfageItemId)} · Railway: {st?.railwaySupplier ?? "not chosen"}</p>
      {edit && (
        <div className="mt-3 grid gap-2 border-t pt-3 sm:grid-cols-3">
          {pick("labourItemId", "Gang wages item", d.serviceItems)}
          {pick("hireItemId", "Truck hire item", d.serviceItems)}
          {pick("demurrageItemId", "Demurrage item", d.serviceItems)}
          {pick("wharfageItemId", "Wharfage item", d.serviceItems)}
          {pick("railwaySupplierId", "Railway (party ledger)", d.suppliers)}
          <div className="flex items-end"><Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save</Button></div>
        </div>
      )}
    </Card>
  );
}

// ---------- Rakes ----------

type JobRow = { id: string; no: number; rrNo: string; customer: string; site: string; goods: string; wagons: number; rrQty: string; unloaded: string; placedAt: string; status: string; invoiceNo: string | null; billBy?: string | null;
  releasedAt?: string | null; refNo?: string | null; seqNo?: string; crrNo?: string | null; crrDate?: string | null; product?: string | null; altQuantity?: string | null; rakeDate?: string | null;
  wagonCount?: number | null; createdBy?: string | null; createdAt?: string; updatedBy?: string | null; updatedAt?: string | null };

const STATUS_TONE: Record<string, "primary" | "success" | "warning" | "neutral"> = { open: "primary", closed: "warning", billed: "success", cancelled: "neutral" };

export function HandlingRakesView({ mode = "work" }: { mode?: "work" | "bill" }) {
  const { href } = useCompany();
  const allowed = useAllowed(mode === "bill" ? "handling.bill" : "handling.job");
  const [branch, setBranch] = useBranch();
  const [status, setStatus] = useState(mode === "bill" ? "closed" : "open");
  const q = useHandling<{ jobs: JobRow[] }>(`jobs?branch=${branch}&status=${status}`, allowed && !!branch);
  const setup = useHandling<Setup>(`setup?branch=${branch}`, allowed && !!branch && mode === "work");
  const { perms } = useCompany();
  const [receiving, setReceiving] = useState(false);
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      {mode === "bill" ? (
        <PageHeader title="H&T billing" description="Closed rakes waiting for the vendor's bill. A rake opens its work and the bill it will make: unloading and transport at the contract's rates, with GST." />
      ) : (
        <PageHeader title="Rack Record" description="Racks received at the rack points. Open one to enter its Admin Charge, Wagon Entry, Distribution and Delivery Challan."
          actions={can(perms, "handling.job", "CREATE") ? <Button size="sm" disabled={!branch} onClick={() => setReceiving(true)}>Receive New Rack</Button> : undefined} />
      )}
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="Status" htmlFor="hr-status">
          <Select id="hr-status" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="">All</option><option value="open">Open</option><option value="closed">Closed, to bill</option><option value="billed">Billed</option><option value="cancelled">Cancelled</option>
          </Select>
        </Field>
      </div>
      {mode === "work" ? <RackRecords rows={q.data?.jobs} loading={q.isLoading} branch={branch} setup={setup.data} receiving={receiving} onReceiving={setReceiving} /> : (
        <Loaded query={q}>
        {(d) => (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Rake</TH><TH>RR no</TH><TH>Vendor</TH><TH>Rake point</TH><TH>Goods</TH><TH>Wagons</TH><TH>RR MT</TH><TH>Unloaded MT</TH><TH>Placed</TH><TH>Status</TH><TH>Invoice</TH><TH>Bill by</TH></tr></THead>
              <tbody>
                {d.jobs.length === 0 ? <TR><TD colSpan={12} className="text-muted-foreground">No rake here.</TD></TR> : d.jobs.map((j) => (
                  <TR key={j.id} data-rake={j.rrNo}>
                    <TD><Link className="underline" href={href(`handling/rakes/${j.id}`)}>{j.no}</Link></TD><TD>{j.rrNo}</TD><TD>{j.customer}</TD><TD>{j.site}</TD><TD>{j.goods}</TD>
                    <TD className="tabular-nums">{j.wagons}</TD><TD className="tabular-nums">{j.rrQty}</TD><TD className="tabular-nums">{j.unloaded}</TD><TD>{showTime(j.placedAt)}</TD>
                    <TD><Badge tone={STATUS_TONE[j.status]}>{j.status}</Badge></TD><TD>{j.invoiceNo ?? "—"}</TD>
                    <TD>{j.billBy ? <span className={j.billBy < today() ? "font-medium text-destructive" : ""}>{dmy(j.billBy)}{j.billBy < today() ? " (late)" : ""}</span> : "—"}</TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
      )}

    </div>
  );
}

/** Rack Record: the register of received racks. View opens a rack in view mode, which changes nothing. */
function RackRecords({ rows, loading, branch, setup: d, receiving, onReceiving }: {
  rows?: JobRow[]; loading: boolean; branch: string; setup?: Setup; receiving: boolean; onReceiving: (v: boolean) => void;
}) {
  const { href } = useCompany();
  const params = useSearchParams();
  const popup = TILES.find((t) => t.key === params?.get("popup"));
  const [search, setSearch] = useState("");
  const [size, setSize] = useState("10");
  const [custom, setCustom] = useState("20");
  const [per, setPer] = useState(10);
  const [page, setPage] = useState(0);
  const [sort, setSort] = useState<{ col: number; asc: boolean }>({ col: -1, asc: true });
  const all = rows ?? [];
  const cols = ["Status", "Rack Receive Ref No", "Rack Sequence No", "Rack Point", "Company Name", "C.R.R. No", "C.R.R. Date", "Product Name", "Quantity (A. Unit)", "Rack Date", "Rack Arrival Date", "Arrival Time",
    "Rack Departure Date", "Departure Time", "No. of Wagon", "Entry User", "Entry Date & Time", "Modified User", "Modified Date & Time"];
  const dt = (v: string | null | undefined) => { const x = istTime(v); return x ? x.split(" ") : ["", ""]; };
  const cells = (j: JobRow) => [RACK_STATUS[j.status] ?? j.status, j.refNo ?? "", j.seqNo ?? "", j.site, j.customer, j.crrNo ?? "", j.crrDate ? dmy(j.crrDate) : "", j.product ?? "",
    j.altQuantity ? `${j.altQuantity} MT` : "", j.rakeDate ? dmy(j.rakeDate) : "", dt(j.placedAt)[0], dt(j.placedAt)[1], dt(j.releasedAt)[0], dt(j.releasedAt)[1], String(j.wagonCount ?? j.wagons),
    j.createdBy ?? "", istTime(j.createdAt), j.updatedBy ?? "", istTime(j.updatedAt)];
  // Sort keys: dates by their stored value, not by their DD/MM/YYYY display.
  const key = (j: JobRow, c: number): string => [j.status, j.refNo ?? "", j.seqNo ?? "", j.site, j.customer, j.crrNo ?? "", j.crrDate ?? "", j.product ?? "", (j.altQuantity ?? "").padStart(16, "0"),
    j.rakeDate ?? "", j.placedAt, j.placedAt, j.releasedAt ?? "", j.releasedAt ?? "", String(j.wagonCount ?? j.wagons).padStart(4, "0"), j.createdBy ?? "", j.createdAt ?? "", j.updatedBy ?? "", j.updatedAt ?? ""][c];
  const text = (j: JobRow) => [...cells(j), j.rrNo].join(" ").toLowerCase();
  const shown = all.filter((j) => !search || text(j).includes(search.toLowerCase()));
  if (sort.col >= 0) shown.sort((a, b) => (sort.asc ? 1 : -1) * key(a, sort.col).localeCompare(key(b, sort.col)));
  const n = per || shown.length || 1;
  const pages = Math.max(1, Math.ceil(shown.length / n));
  const from = shown.length ? page * n + 1 : 0, to = Math.min(shown.length, page * n + n);
  const MAX = 500;
  return (
    <Card className="space-y-3 p-3" data-rack-records>
      {popup && <Alert tone="info" title={`Choose the rack for ${popup.label}`}>Open opens the rack with its {popup.label} entry. Each entry works on the rack you open here.</Alert>}
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" variant="outline" onClick={() => csvDownload("rack-records", [["Sr. No.", ...cols], ...shown.map((j, i) => [i + 1, ...cells(j)])])}>Export</Button>
        <Button size="sm" variant="secondary" onClick={() => { setSearch(""); setPage(0); setSort({ col: -1, asc: true }); setSize("10"); setPer(10); }}>Reset</Button>
      </div>
      <div className="flex flex-wrap items-end gap-2">
        <Field label="Show" htmlFor="rr-show">
          <Select id="rr-show" value={size} onChange={(e) => { setSize(e.target.value); if (e.target.value !== "custom") { setPer(Number(e.target.value)); setPage(0); } }}>
            {["10", "25", "50", "100"].map((x) => <option key={x} value={x}>{x}</option>)}<option value="0">All Records</option><option value="custom">Custom No.</option>
          </Select>
        </Field>
        {size === "custom" && (<>
          <Field label={`No. (1 to ${MAX})`} htmlFor="rr-custom"><Num id="rr-custom" className="w-24" value={custom} onChange={(e) => setCustom(e.target.value)} /></Field>
          <Button size="sm" onClick={() => { const x = Math.min(MAX, Math.max(1, Math.floor(Number(custom) || 1))); setCustom(String(x)); setPer(x); setPage(0); }}>Apply</Button>
        </>)}
        <Input aria-label="Search racks" placeholder="Search…" className="ml-auto w-56" value={search} onChange={(e) => { setSearch(e.target.value); setPage(0); }} />
      </div>
      <div className="max-h-[70vh] overflow-auto rounded-md border">
        <Table>
          <THead><tr><TH className="whitespace-nowrap">Sr. No.</TH><TH className="sticky left-0 z-10 bg-card">Action</TH>{cols.map((c, i) => (
            <TH key={c} className="whitespace-nowrap" aria-sort={sort.col === i ? (sort.asc ? "ascending" : "descending") : "none"}>
              <button type="button" className="inline-flex items-center gap-1" onClick={() => setSort({ col: i, asc: sort.col === i ? !sort.asc : true })}>{c}{sort.col === i && <ChevronDown className={`size-3 ${sort.asc ? "" : "rotate-180"}`} />}</button>
            </TH>))}</tr></THead>
          <tbody>
            {loading ? <TR><TD colSpan={21} className="text-muted-foreground">Loading…</TD></TR> : shown.length === 0 ? <TR><TD colSpan={21} className="text-muted-foreground">No rack here.</TD></TR>
              : shown.slice(page * n, page * n + n).map((j, i) => (
                <TR key={j.id} data-rake={j.rrNo}>
                  <TD className="tabular-nums">{page * n + i + 1}</TD>
                  <TD className="sticky left-0 z-10 bg-card">{popup && j.status === "open"
                    ? <Link className="text-primary underline" href={href(`handling/rakes/${j.id}?popup=${popup.key}`)} aria-label={`Open ${popup.label} of rack ${j.seqNo ?? j.no}`}>Open</Link>
                    : <Link className="text-primary underline" href={href(`handling/rakes/${j.id}?mode=view`)} aria-label={`View rack ${j.seqNo ?? j.no}`}>View</Link>}</TD>
                  <TD><Badge tone={STATUS_TONE[j.status]}>{RACK_STATUS[j.status] ?? j.status}</Badge></TD>
                  {cells(j).slice(1).map((v, k) => <TD key={k} className={`whitespace-nowrap ${k === 7 ? "tabular-nums" : ""}`} title={k === 6 && v === "Multiple" ? "More than one product on this rack; open it to see each line." : undefined}>{v}</TD>)}
                </TR>
              ))}
          </tbody>
        </Table>
      </div>
      <div className="flex items-center justify-end gap-2 text-sm">
        <span className="text-muted-foreground" data-row-count>Showing {from} to {to} of {shown.length} rack(s)</span>
        <Button size="sm" variant="outline" disabled={page === 0} onClick={() => setPage(page - 1)}>Previous</Button>
        <span>Page {page + 1} of {pages}</span>
        <Button size="sm" variant="outline" disabled={page + 1 >= pages} onClick={() => setPage(page + 1)}>Next</Button>
      </div>
      <ReceiveRackDialog open={receiving} onClose={() => onReceiving(false)} branch={branch} setup={d} />
    </Card>
  );
}

export function HandlingRakeView({ jobId }: { jobId: string }) {
  const { perms, href } = useCompany();
  const allowed = useAllowed("handling.job");
  const q = useHandling<Job>(`jobs/${jobId}`, allowed);
  const { call, refresh } = useHandlingCall();
  const act = useMutation({
    mutationFn: ({ path, body, method = "POST" }: { path: string; body?: unknown; method?: "POST" | "DELETE" }) => call<{ invoiceNo?: string; transportInvoiceNo?: string; bills?: string[]; ewayNote?: string }>(`jobs/${jobId}/${path}`, method, body),
    onSuccess: (r) => {
      if (r && r.ewayNote) toast.info(r.ewayNote, { duration: 15000 });
      if (r && r.invoiceNo) toast.success(`Invoice ${r.invoiceNo}${r.transportInvoiceNo ? ` and transport bill ${r.transportInvoiceNo}` : ""} posted.`);
      if (r && r.bills) toast.success(r.bills.length ? `${r.bills.length} expense bill(s) posted.` : "No gang or truck work left to bill.");
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const [reason, setReason] = useState("");
  const params = useSearchParams();
  const asked = params?.get("popup") as Tile | null;
  const [tile, setTile] = useState<Tile | null>(asked && TILES.some((t) => t.key === asked) ? asked : null);
  // Opened from the register: view mode, so looking changes nothing until Close View Mode.
  const [viewMode, setViewMode] = useState(params?.get("mode") === "view");
  const setup = useHandling<Setup>(`setup?branch=${q.data?.branchId ?? ""}`, allowed && !!q.data?.branchId);
  if (!allowed) return <NoAccess />;
  return (
    <Loaded query={q}>
      {(j) => {
        const open = j.status === "open";
        const edit = open && can(perms, "handling.job", "EDIT") && !viewMode;
        return (
          <div className="space-y-4">
            <RackHeader job={j} viewMode={viewMode} onViewMode={() => setViewMode(!viewMode)} onTile={setTile} />
            <div className="flex flex-wrap items-center gap-2">
              {j.invoiceNo && <span className="text-sm">Invoice {j.invoiceNo} · ₹{j.invoiceTotal}</span>}
              {j.transportInvoiceNo && <span className="text-sm">Transport bill (RCM) {j.transportInvoiceNo} · ₹{j.transportInvoiceTotal}</span>}
              <Link className="text-sm underline" href={href(`handling/rakes/${j.id}/statement`)}>Rake statement for the vendor</Link>
            </div>
            {open && j.problems.length > 0 && <Alert tone="info" title="Before the rake can close">{j.problems.map((p) => <div key={p}>{p}</div>)}</Alert>}
            <RackPanels key={String(viewMode)} job={j} setup={setup.data} edit={edit} />
            {/* Rajan, 29 Dec: the rack page stays compact; everything else of the rake, folded and working as before. */}
            <details className="group rounded-lg border bg-card" data-more-sections>
              <summary className="flex cursor-pointer list-none items-center justify-between gap-3 px-4 py-2.5 text-sm font-medium hover:bg-hover">
                <span>Billing &amp; Cost Details: Other Services, Vendor Bill, Gang Wages, Cost/Margin</span>
                <span className="text-xs font-normal text-muted-foreground">Bill ₹{j.amount} · Wages ₹{j.wages} · Railway ₹{j.railwayAmount} · Other ₹{j.otherExpensesAmount ?? "0.00"}</span>
              </summary>
              <div className="space-y-4 border-t p-3">
            <Card className="overflow-x-auto p-3">
              <h2 className="mb-2 font-medium">Where the goods stand (MT)</h2>
              <Table>
                <THead><tr><TH>Goods</TH><TH>RR</TH><TH>Direct</TH><TH>Indirect</TH><TH>In wagons</TH><TH>Direct not on truck</TH><TH>On platform</TH><TH>To warehouse/godown</TH><TH>To party</TH></tr></THead>
                <tbody>{j.position.map((p) => (
                  <TR key={p.goods} data-position={p.goods}><TD>{p.goods}</TD><TD className="tabular-nums">{p.rrQty}</TD><TD className="tabular-nums">{p.direct}</TD><TD className="tabular-nums">{p.indirect}</TD>
                    <TD className="tabular-nums">{p.inWagons}</TD><TD className="tabular-nums">{p.directOpen}</TD><TD className="tabular-nums">{p.onPlatform}</TD><TD className="tabular-nums">{p.toGodown}</TD><TD className="tabular-nums">{p.toParty}</TD></TR>
                ))}</tbody>
              </Table>
            </Card>
            <ExtraServices jobId={jobId} job={j} edit={edit} />
            <Card className="overflow-x-auto p-3">
              <h2 className="mb-2 font-medium">The vendor&apos;s bill (before GST) and gang wages</h2>
              <DemoDefaults />
              <Table>
                <THead><tr><TH>Service</TH><TH>Quantity</TH><TH>Rate</TH><TH>Amount ₹</TH></tr></THead>
                <tbody>
                  {j.bill.map((b) => (
                    <TR key={b.kind} data-bill={b.kind}><TD>{b.service}{b.rcm && <Badge tone="outline" className="ml-2">RCM, separate bill</Badge>}{b.exempt && <Badge tone="outline" className="ml-2">Exempt</Badge>}</TD><TD className="tabular-nums">{b.quantity} {UNIT[b.basis] ?? b.basis}</TD>
                      <TD className="tabular-nums">₹{b.rate} {BASIS[b.basis]}</TD><TD className="tabular-nums">{b.amount}</TD></TR>
                  ))}
                  <TR><TD colSpan={3} className="font-medium">Total before GST</TD><TD className="tabular-nums font-medium">{j.amount}</TD></TR>
                  <TR><TD colSpan={3}>Gang wages (Labour Charges Master)</TD><TD className="tabular-nums">{j.wages}</TD></TR>
                  <TR><TD colSpan={3}>Truck hire to transporters and owners</TD><TD className="tabular-nums">{j.hire ?? "0.00"}</TD></TR>
                  <TR><TD colSpan={3}>Railway demurrage and wharfage paid (not billed to the vendor)</TD><TD className="tabular-nums">{j.railwayAmount}</TD></TR>
                  <TR><TD colSpan={3}>Other costs of the rake</TD><TD className="tabular-nums">{j.otherExpensesAmount ?? "0.00"}</TD></TR>
                  <TR data-profit><TD colSpan={3} className="font-medium">Margin before tax</TD><TD className="tabular-nums font-medium">{(Number(j.amount) - Number(j.wages) - Number(j.hire ?? 0) - Number(j.railwayAmount) - Number(j.otherExpensesAmount ?? 0)).toFixed(2)}</TD></TR>
                </tbody>
              </Table>
              {j.transportGst === "rcm" && <p className="mt-2 text-xs text-muted-foreground">Transport goes on its own bill with no tax: GTA under reverse charge, the vendor pays GST at 5%.</p>}
              {j.ratesFrozen && <p className="mt-1 text-xs text-muted-foreground">Billed at the contract&apos;s rates as they stood when the rake closed.</p>}
              {j.workOrderNo && <p className="mt-1 text-xs text-muted-foreground">Vendor&apos;s work order {j.workOrderNo} goes on the bill.</p>}
            </Card>
            <details className="rounded-lg border bg-card p-3" data-detail-entries>
              <summary className="cursor-pointer text-sm font-medium">Detailed entries: wagons, gang unloading, trucks, receipts, railway charges and other costs</summary>
              <div className="mt-3 space-y-3">
            <Card className="overflow-x-auto p-3">
              <h2 className="mb-2 font-medium">Wagons</h2>
              <Table>
                <THead><tr><TH>Wagon</TH><TH>Goods</TH><TH>RR MT</TH><TH>RR bags</TH><TH>Direct</TH><TH>Indirect</TH><TH>Left in wagon</TH></tr></THead>
                <tbody>{j.wagons.map((w) => (
                  <TR key={w.id} data-wagon={w.wagonNo}><TD>{w.wagonNo}</TD><TD>{w.goods}</TD><TD className="tabular-nums">{w.rrQty}</TD><TD className="tabular-nums">{w.rrBags ?? "—"}</TD>
                    <TD className="tabular-nums">{w.direct}</TD><TD className="tabular-nums">{w.indirect}</TD><TD className="tabular-nums">{w.balance}</TD></TR>
                ))}</tbody>
              </Table>
              {edit && <AddWagon jobId={jobId} />}
            </Card>
            <Card className="overflow-x-auto p-3">
              <h2 className="mb-2 font-medium">Unloading by gang</h2>
              <Table>
                <THead><tr><TH>Date</TH><TH>Wagon</TH><TH>Gang</TH><TH>Work</TH><TH>MT</TH><TH>Bags</TH><TH>Rate</TH><TH>Wages</TH><TH>Wage entry</TH><TH /></tr></THead>
                <tbody>{j.unloads.length === 0 ? <TR><TD colSpan={10} className="text-muted-foreground">Nothing unloaded yet.</TD></TR> : j.unloads.map((u) => (
                  <TR key={u.id}><TD>{u.date.split("-").reverse().join("/")}</TD><TD>{u.wagonNo} · {u.goods}</TD><TD>{u.gang}</TD><TD>{OP[u.operation]}</TD><TD className="tabular-nums">{u.quantity}</TD>
                    <TD className="tabular-nums">{u.bags ?? "—"}{u.damagedBags ? ` (${u.damagedBags} damaged)` : ""}</TD><TD>{u.wageRate ? `₹${u.wageRate} ${BASIS[u.wageBasis ?? "MT"]}` : "No rate"}</TD><TD className="tabular-nums">{u.wages}</TD><TD>{u.labourEntryNo ?? "—"}</TD>
                    <TD>{edit && !u.labourEntryNo && <Button size="sm" variant="ghost" onClick={() => act.mutate({ path: `unloads/${u.id}`, method: "DELETE" })}>Remove</Button>}</TD></TR>
                ))}</tbody>
              </Table>
              {edit && <AddUnload jobId={jobId} job={j} />}
            </Card>
            <Card className="overflow-x-auto p-3">
              <h2 className="mb-2 font-medium">Truck loading</h2>
              <Table>
                <THead><tr><TH>Date</TH><TH>Truck</TH><TH>Goods</TH><TH>From</TH><TH>MT</TH><TH>Bags</TH><TH>To</TH><TH>Km</TH><TH>Received</TH><TH>Hire ₹</TH><TH>Challan</TH><TH /></tr></THead>
                <tbody>{j.loads.length === 0 ? <TR><TD colSpan={12} className="text-muted-foreground">No truck loaded yet.</TD></TR> : j.loads.map((l) => (
                  <TR key={l.id} data-load={l.truckNo}><TD>{l.date.split("-").reverse().join("/")}</TD><TD>{l.truckNo}</TD><TD>{l.goods}</TD><TD>{l.source === "wagon" ? "Wagon (Direct)" : "Platform"}</TD>
                    <TD className="tabular-nums">{l.quantity}</TD><TD className="tabular-nums">{l.bags ?? "—"}</TD><TD>{l.to}{!l.transport && " (vendor's truck)"}</TD><TD className="tabular-nums">{l.km ?? "—"}</TD>
                    <TD className="tabular-nums" data-received={l.truckNo}>{l.receivedOn ? `${l.receivedQty} on ${dmy(l.receivedOn)}${l.transitShort && Number(l.transitShort) > 0 ? ` (short ${l.transitShort})` : ""}` : "—"}</TD>
                    <TD className="tabular-nums" data-hire={l.truckNo}>{l.hire ? `${l.hire} · ${l.hiredFrom ?? ""}${l.hireEntryNo ? ` (${l.hireEntryNo})` : ""}` : "—"}</TD>
                    <TD><Link className="underline" href={href(`handling/rakes/${jobId}/challan/${l.id}`)}>{l.challanNo ?? "Challan"}</Link></TD>
                    <TD>{edit && !l.hireEntryNo && <Button size="sm" variant="ghost" onClick={() => act.mutate({ path: `loads/${l.id}`, method: "DELETE" })}>Remove</Button>}</TD></TR>
                ))}</tbody>
              </Table>
              {edit && <AddLoad jobId={jobId} job={j} />}
              {j.status !== "cancelled" && can(perms, "handling.job", "EDIT") && j.loads.some((l) => !l.hireEntryNo) && (
                <div className="mt-3 border-t pt-3">
                  <h3 className="text-sm font-medium">Receipt at the destination (signed challan)</h3>
                  <QuickForm id="rk-rcv" button="Save receipt" submit={({ loadId, ...b }) => call(`jobs/${jobId}/loads/${String(loadId)}/receipt`, "PUT", b)} onDone={refresh} fields={[
                    { name: "loadId", label: "Truck", type: "select", options: j.loads.filter((l) => !l.hireEntryNo).map((l) => ({ value: l.id, label: `${l.challanNo ?? ""} · ${l.truckNo} · ${l.quantity} MT to ${l.to}${l.receivedOn ? " (received)" : ""}` })) },
                    { name: "receivedOn", label: "Reached on", type: "date", initial: today() }, { name: "receivedQty", label: "MT received" },
                    { name: "receivedBags", label: "Bags received", type: "number", int: true }, { name: "receivedBy", label: "Signed by (at the godown)" }, { name: "note", label: "Note (shortage, damage)" },
                  ]} />
                  <p className="mt-1 text-xs text-muted-foreground">Goods on a truck to the warehouse or godown are on the way until this signed receipt; with it the warehouse takes them over.</p>
                </div>
              )}
            </Card>
            <RailwayCharges jobId={jobId} job={j} />
            <OtherExpenses jobId={jobId} job={j} />
              </div>
            </details>
              </div>
            </details>
            <TilePopup open={tile === "admin"} onClose={() => setTile(null)} title="Admin Charge" job={j}><AdminChargePopup job={j} setup={setup.data} edit={edit} /></TilePopup>
            <TilePopup open={tile === "wagon"} onClose={() => setTile(null)} title="Wagon Entry" job={j}><WagonEntryPopup job={j} setup={setup.data} edit={edit} /></TilePopup>
            <TilePopup open={tile === "distribution"} onClose={() => setTile(null)} title="Distribution" job={j}><DistributionPopup job={j} setup={setup.data} edit={edit} /></TilePopup>
            <TilePopup open={tile === "challan"} onClose={() => setTile(null)} title="Delivery Challan" job={j}><ChallanPopup job={j} setup={setup.data} edit={edit} /></TilePopup>
            <div className="flex flex-wrap items-end gap-3">
              {j.status === "closed" && can(perms, "handling.bill", "APPROVE") && <Button size="sm" loading={act.isPending} onClick={() => act.mutate({ path: "bill" })}>Bill the vendor</Button>}
              {j.status === "closed" && can(perms, "handling.job", "APPROVE") && can(perms, "handling.labour", "APPROVE") && (<>
                <Field label="Reopen reason" htmlFor="rk-reopen"><Input id="rk-reopen" value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
                <Button size="sm" variant="outline" loading={act.isPending} onClick={() => act.mutate({ path: "reopen", body: { reason } })}>Reopen rake</Button>
              </>)}
              {(j.status === "closed" || j.status === "billed") && can(perms, "handling.labour", "APPROVE") && <Button size="sm" variant="outline" loading={act.isPending} onClick={() => act.mutate({ path: "expenses" })}>Make gang and truck bills</Button>}
              {edit && j.unloads.length === 0 && j.loads.length === 0 && (<>
                <Field label="Cancel reason" htmlFor="rk-cancel"><Input id="rk-cancel" value={reason} onChange={(e) => setReason(e.target.value)} /></Field>
                <Button size="sm" variant="destructive" loading={act.isPending} onClick={() => act.mutate({ path: "cancel", body: { reason } })}>Cancel rake</Button>
              </>)}
            </div>
          </div>
        );
      }}
    </Loaded>
  );
}

// Rajan's Rack Receive voucher (his screens and brief, 29 Dec 2026), in our style: the Rack Record
// register with Receive New Rack; Rack Details with its status, Close Rack, Close View Mode, the four
// entries (Admin Charge, Wagon Entry, Distribution, Delivery Challan) as popups, and the Rack Update
// and Rack Received Products panels. The server checks every save; this shows its answers.
const TILES: { key: Tile; label: string; icon: React.ReactNode }[] = [
  { key: "admin", label: "Admin Charge", icon: <ReceiptIndianRupee className="size-5" /> },
  { key: "wagon", label: "Wagon Entry", icon: <TrainFront className="size-5" /> },
  { key: "distribution", label: "Distribution", icon: <Truck className="size-5" /> },
  { key: "challan", label: "Delivery Challan", icon: <FileText className="size-5" /> },
];
const RACK_STATUS: Record<string, string> = { open: "Open", closed: "Closed", billed: "Billed", cancelled: "Cancelled" };

const n3 = (v: string | number | null | undefined) => Number(v ?? 0);
const fmt3 = (v: number) => (Math.round(v * 1000) / 1000).toString();
const dash = (v: string | null | undefined) => (v && Number(v) !== 0 ? fmt3(Number(v)) : "-");
const newKey = () => (typeof crypto !== "undefined" && "randomUUID" in crypto ? crypto.randomUUID() : `${Date.now()}-${Math.random()}`);

/** A request key for one draft: the same Add pressed twice, or retried, saves once. */
function useDraftKey() {
  const [key, setKey] = useState(newKey);
  return { headers: { "Idempotency-Key": key }, reset: () => setKey(newKey()) };
}

function useRackCall() {
  const { companyId } = useCompany();
  const qc = useQueryClient();
  return {
    call: <T,>(path: string, method: "POST" | "PUT" | "DELETE", body?: unknown, headers?: Record<string, string>) =>
      api<T>(`/c/${companyId}/handling/${path}`, { method, body, headers }),
    refresh: () => qc.invalidateQueries({ queryKey: ["handling", companyId] }),
  };
}

/** A popup's unsaved work: closing asks before it is thrown away. */
const DirtyCtx = createContext<(dirty: boolean) => void>(() => {});
function useDirty(dirty: boolean) {
  const set = useContext(DirtyCtx);
  useEffect(() => { set(dirty); }, [dirty, set]);
}
const confirmDiscard = () => window.confirm("Throw away the changes you have not saved?");

function RackHeader({ job: j, viewMode, onViewMode, onTile }: { job: Job; viewMode: boolean; onViewMode: () => void; onTile: (t: Tile) => void }) {
  const { perms, href } = useCompany();
  const { call, refresh } = useRackCall();
  const close = useMutation({
    mutationFn: () => call(`jobs/${j.id}/close`, "POST"),
    onSuccess: () => { toast.success("Rack closed."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const canEdit = j.status === "open" && can(perms, "handling.job", "EDIT");
  return (
    <div className="space-y-3">
      <PageHeader title="Rack Details" description={`${j.customer} at ${j.site}.`} actions={
        <div className="flex flex-wrap items-center gap-2">
          <Badge tone={STATUS_TONE[j.status]} data-rack-status>Rack Status: {RACK_STATUS[j.status] ?? j.status}</Badge>
          {j.status === "open" && can(perms, "handling.job", "APPROVE") && (
            <Button size="sm" loading={close.isPending} disabled={j.problems.length > 0} title={j.problems.length ? "Reconcile the rack first: see the list below." : undefined}
              onClick={() => close.mutate()}>Close Rack</Button>
          )}
          {canEdit && <Button size="sm" variant="outline" onClick={onViewMode} title={viewMode ? "Open the rack for entries" : "Look without changing"}>{viewMode ? "Close View Mode" : "View Mode"}</Button>}
          <Link className="inline-flex h-8 items-center rounded-md border px-3 text-[0.8125rem] font-medium hover:bg-hover" href={href("handling/rakes")}>Back to Rack Records</Link>
        </div>
      } />
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {TILES.map((t) => (
          <button key={t.key} type="button" data-tile={t.key} onClick={() => onTile(t.key)}
            className="flex items-center gap-3 rounded-lg border bg-card p-3 text-left text-sm font-medium shadow-xs transition-colors hover:bg-hover">
            <span className="rounded-md bg-primary/10 p-2 text-primary">{t.icon}</span>{t.label}
          </button>
        ))}
      </div>
      <ContextBar job={j} title="Rack Update" />
    </div>
  );
}

function ContextBar({ job: j, title }: { job: Job; title: string }) {
  const k = j.rack;
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-1 rounded-lg bg-primary px-4 py-2 text-sm text-primary-foreground" data-rack-bar>
      <span className="font-semibold">{title}</span>
      <span>Rack Point: {j.site}</span>
      <span>Rack Seq No: {k?.seqNo ?? "—"}</span>
      <span>Date: {dmy(k?.rakeDate)}</span>
      <span>Wagon Qty: {k?.wagonCount ?? j.wagons.length}</span>
    </div>
  );
}

/** Gives focus back to the control that opened a dialog once it closes (the dialogs here open without a trigger). */
function useReturnFocus(open: boolean) {
  const from = useRef<HTMLElement | null>(null);
  useEffect(() => {
    if (open) {
      from.current = document.activeElement as HTMLElement | null;
      return;
    }
    const el = from.current;
    if (el) window.setTimeout(() => { if (el.isConnected) el.focus(); }, 0);
  }, [open]);
}

function TilePopup({ open, onClose, title, job: j, children }: { open: boolean; onClose: () => void; title: string; job: Job; children: React.ReactNode }) {
  const [dirty, setDirty] = useState(false);
  useReturnFocus(open);
  const close = () => { if (!dirty || confirmDiscard()) { setDirty(false); onClose(); } };
  return (
    <Dialog open={open} onOpenChange={(o) => { if (!o) close(); }}>
      <DialogContent title={title} description={`${title} of rack ${j.rack?.seqNo ?? j.no}`} className="top-[4vh] max-w-[min(96vw,110rem)]">
        <div className="relative [&>div]:rounded-none [&>div]:pr-12" data-popup-bar>
          <ContextBar job={j} title={title} />
          <button type="button" aria-label={`Close ${title}`} onClick={close} className="absolute right-2 top-1/2 -translate-y-1/2 rounded-md p-1.5 text-primary-foreground hover:bg-white/15 focus-visible:outline-2 focus-visible:outline-white"><X className="size-4" /></button>
        </div>
        <DirtyCtx.Provider value={setDirty}>
          <div className="max-h-[78vh] space-y-3 overflow-y-auto p-4">{children}</div>
        </DirtyCtx.Provider>
        <div className="flex justify-center border-t p-3"><Button size="sm" variant="destructive" onClick={close}>Close</Button></div>
      </DialogContent>
    </Dialog>
  );
}

/** A dialog over a popup (Transfer, Wagon Match, a party list); Escape or Close shuts this layer only and returns to the popup's draft. */
function NestedDialog({ open, onClose, title, head, children, wide, footer }: {
  open: boolean; onClose: () => void; title: string; head?: React.ReactNode; children: React.ReactNode; wide?: boolean; footer?: React.ReactNode;
}) {
  useReturnFocus(open);
  return (
    <Dialog open={open} onOpenChange={(o) => { if (!o) onClose(); }}>
      <DialogContent title={title} className={`top-[6vh] ${wide ? "max-w-[min(94vw,90rem)]" : "max-w-3xl"}`}>
        <div className="relative flex flex-wrap items-center justify-between gap-3 bg-primary py-2 pl-4 pr-12 text-sm text-primary-foreground" data-nested-bar>
          <span className="font-semibold">{title}</span>{head}
          <button type="button" aria-label={`Close ${title}`} onClick={onClose} className="absolute right-2 top-1/2 -translate-y-1/2 rounded-md p-1.5 hover:bg-white/15 focus-visible:outline-2 focus-visible:outline-white"><X className="size-4" /></button>
        </div>
        <div className="max-h-[68vh] space-y-3 overflow-y-auto p-4">{children}</div>
        <div className="sticky bottom-0 flex justify-center gap-2 border-t bg-popover p-3">{footer}<Button size="sm" variant="destructive" onClick={onClose}>Close</Button></div>
      </DialogContent>
    </Dialog>
  );
}

// ---------- Receive New Rack and Rack Update ----------

/** A stable lookup keeps its stored name; the display corrects the reference's spelling. */
const lookupLabel = (name: string) => name.replace(/^Pennal\b/i, "Penal");

const istParts = (v: string | null) => {
  if (!v) return { d: "", t: "" };
  const p = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).formatToParts(new Date(v));
  const g = (k: string) => p.find((x) => x.type === k)?.value ?? "";
  return { d: `${g("year")}-${g("month")}-${g("day")}`, t: `${g("hour")}:${g("minute")}` };
};
type PaperRow = { daNo: string; daDate: string; rrNo: string; rrDate: string; crrNo: string; crrDate: string };
const blankPaper = (): PaperRow => ({ daNo: "", daDate: "", rrNo: "", rrDate: "", crrNo: "", crrDate: "" });
type RackFormState = {
  siteId: string; customerId: string; rakeDate: string; papers: PaperRow[]; arrDate: string; arrTime: string; depDate: string; depTime: string; wagonCount: string;
  rakeTypeId: string; demurrageTypeId: string; demurrageHours: string; wharfageHours: string; demurrageAmount: string; wharfageAmount: string;
};
function rackForm(j?: Job): RackFormState {
  const k = j?.rack;
  const a = istParts(j?.placedAt ?? null), r = istParts(j?.releasedAt ?? null);
  const papers = k?.papers?.length ? k.papers.map((p) => ({ daNo: p.daNo ?? "", daDate: p.daDate ?? "", rrNo: p.rrNo, rrDate: p.rrDate ?? "", crrNo: p.crrNo ?? "", crrDate: p.crrDate ?? "" }))
    : j ? [{ ...blankPaper(), rrNo: j.rrNo }] : [blankPaper()];
  return {
    siteId: j?.siteId ?? "", customerId: j?.customerId ?? "", rakeDate: k?.rakeDate ?? (j ? "" : today()), papers, arrDate: a.d, arrTime: a.t, depDate: r.d, depTime: r.t,
    wagonCount: k?.wagonCount ? String(k.wagonCount) : "0", rakeTypeId: k?.rakeTypeId ?? "", demurrageTypeId: k?.demurrageTypeId ?? "",
    demurrageHours: k?.demurrageHours ?? "0.00", wharfageHours: k?.wharfageHours ?? "0.00", demurrageAmount: k?.demurrageAmount ?? "0.00", wharfageAmount: k?.wharfageAmount ?? "0.00",
  };
}
const ist = (d: string, t: string) => (d && t ? `${d}T${t}:00+05:30` : "");
function rackBody(f: RackFormState) {
  return { siteId: f.siteId, customerId: f.customerId, rakeDate: f.rakeDate, papers: f.papers, placedAt: ist(f.arrDate, f.arrTime), releasedAt: ist(f.depDate, f.depTime) || null,
    wagonCount: Number(f.wagonCount) > 0 ? Number(f.wagonCount) : null, rakeTypeId: f.rakeTypeId, demurrageTypeId: f.demurrageTypeId, demurrageHours: f.demurrageHours,
    wharfageHours: f.wharfageHours, demurrageAmount: f.demurrageAmount, wharfageAmount: f.wharfageAmount };
}
function handlingHours(f: RackFormState) {
  const a = ist(f.arrDate, f.arrTime), d = ist(f.depDate, f.depTime);
  if (!a || !d) return "";
  const h = (new Date(d).getTime() - new Date(a).getTime()) / 3600000;
  return h >= 0 ? h.toFixed(2) : "";
}

/** The Rack Details fields, in Rajan's order: numbers, papers, times, types and charges, the company and the CRR copy. */
function RackFields({ f, setF, d, ro, fe, job: j, file, setFile, id }: {
  f: RackFormState; setF: (f: RackFormState) => void; d?: Setup; ro: boolean; fe: Record<string, string>; job?: Job; file: File | null; setFile: (f: File | null) => void; id: string;
}) {
  const { companyId } = useCompany();
  const k = j?.rack;
  const set = (key: keyof RackFormState) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF({ ...f, [key]: e.target.value });
  const lookups = (kind: "rake_type" | "demurrage_type", cur: string) => (d?.rakeLookups ?? []).filter((x) => x.kind === kind && (x.active || x.id === cur));
  const companies = [...new Map((d?.contracts ?? []).filter((c) => c.active || c.customerId === f.customerId).map((c) => [c.customerId, c])).values()];
  const address = companies.find((c) => c.customerId === f.customerId)?.customerAddress ?? k?.customerAddress ?? "";
  const field = (key: keyof RackFormState, label: string, type = "text", err?: string, ph?: string) => (
    <Field label={label} htmlFor={`${id}-${key}`} error={err ?? fe[key]}>
      {type === "number"
        ? <Num id={`${id}-${key}`} value={f[key] as string} disabled={ro} placeholder={ph} onChange={set(key)} />
        : <Input id={`${id}-${key}`} type={type} value={f[key] as string} disabled={ro} placeholder={ph} onChange={set(key)} />}
    </Field>
  );
  const order = handlingHours(f) === "" && f.arrDate && f.arrTime && f.depDate && f.depTime ? "Departure must be after arrival." : undefined;
  const paper = (i: number, key: keyof PaperRow, label: string, type = "text") => (
    <Field label={label} htmlFor={`${id}-p${i}-${key}`} error={fe[i === 0 ? key : `papers.${i}.${key}`]}>
      <Input id={`${id}-p${i}-${key}`} type={type} value={f.papers[i][key]} disabled={ro}
        placeholder={key.endsWith("No") ? `Enter ${label}` : undefined} pattern={key.endsWith("No") ? "[A-Z0-9/-]*" : undefined} title={key.endsWith("No") ? "Capital letters, numbers, slash and hyphen" : undefined}
        onChange={(e) => setF({ ...f, papers: f.papers.map((p, x) => (x === i ? { ...p, [key]: key.endsWith("No") ? e.target.value.toUpperCase().replace(/[^A-Z0-9/-]/g, "") : e.target.value } : p)) })} />
    </Field>
  );
  return (
    <div className="space-y-4" data-rack-fields>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Field label="Rack Receive Reference No" htmlFor={`${id}-ref`}><Input id={`${id}-ref`} value={k?.refNo ?? "Made on Receive"} disabled readOnly /></Field>
        <Field label="Rack Received On Rack Point Name" htmlFor={`${id}-siteId`} error={fe.siteId}>
          <Select id={`${id}-siteId`} value={f.siteId} disabled={ro} onChange={set("siteId")}>
            <option value="">Select Rack Point</option>
            {(d?.sites ?? []).filter((s) => s.kind === "rake_point" && (s.active || s.id === f.siteId)).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
            {!d && j && <option value={j.siteId}>{j.site}</option>}
          </Select>
        </Field>
        {field("rakeDate", "Rack Date", "date")}
        <Field label="Rack Sequence No" htmlFor={`${id}-seq`}><Input id={`${id}-seq`} value={k?.seqNo ?? "Made on Receive"} disabled readOnly /></Field>
      </div>
      <div className="space-y-2" data-papers>
        {f.papers.map((p, i) => (
          <div key={i} className="grid items-end gap-3 sm:grid-cols-3 lg:grid-cols-[repeat(6,minmax(0,1fr))_auto]" data-paper-row={i}>
            {paper(i, "daNo", "D.A. No")}{paper(i, "daDate", "D.A. Date", "date")}
            {paper(i, "rrNo", "R.R. No")}{paper(i, "rrDate", "R.R. Date", "date")}
            {paper(i, "crrNo", "C.R.R. No")}{paper(i, "crrDate", "C.R.R. Date", "date")}
            {!ro && (i === 0
              ? <Button size="icon-sm" variant="outline" aria-label="Add another DA, RR and CRR set" onClick={() => setF({ ...f, papers: [...f.papers, blankPaper()] })}><Plus /></Button>
              : <Button size="icon-sm" variant="ghost" aria-label={`Remove D.A./R.R./C.R.R. set ${i + 1}`} title="Remove this set" onClick={() => setF({ ...f, papers: f.papers.filter((_, x) => x !== i) })}><Trash2 /></Button>)}
          </div>
        ))}
      </div>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {field("arrDate", "Rack Arrival Date", "date", fe.placedAt)}
        {field("arrTime", "Arrival Time", "time", fe.placedAt)}
        {field("depDate", "Rack Departure Date", "date", fe.releasedAt)}
        {field("depTime", "Departure Time", "time", fe.releasedAt ?? order)}
        <Field label="Handling Hours" htmlFor={`${id}-hh`}><Input id={`${id}-hh`} className="tabular-nums" value={handlingHours(f)} disabled readOnly placeholder="Departure less arrival" /></Field>
        {field("wagonCount", "No. of Wagons", "number")}
        <Field label="Rack Type" htmlFor={`${id}-rakeTypeId`} error={fe.rakeTypeId}>
          <Select id={`${id}-rakeTypeId`} value={f.rakeTypeId} disabled={ro} onChange={set("rakeTypeId")}>
            <option value="">Select Rack Type</option>{lookups("rake_type", f.rakeTypeId).map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
          </Select>
        </Field>
        <Field label="Demurrage Type" htmlFor={`${id}-demurrageTypeId`} error={fe.demurrageTypeId}>
          <Select id={`${id}-demurrageTypeId`} value={f.demurrageTypeId} disabled={ro} onChange={set("demurrageTypeId")}>
            <option value="">Select Demurrage Type</option>{lookups("demurrage_type", f.demurrageTypeId).map((x) => <option key={x.id} value={x.id}>{lookupLabel(x.name)}</option>)}
          </Select>
        </Field>
        {field("demurrageHours", "Demurrage Hour", "number", undefined, "Enter Demurrage Hour")}
        {field("wharfageHours", "Wharfage Hour", "number", undefined, "Enter Wharfage Hour")}
        {field("demurrageAmount", "Demurrage Amount (₹)", "number", undefined, "Enter Amount")}
        {field("wharfageAmount", "Wharfage Amount (₹)", "number", undefined, "Enter Amount")}
      </div>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <Field label="Company Name / Party Name" htmlFor={`${id}-customerId`} error={fe.customerId ?? fe.contractId}>
          <Select id={`${id}-customerId`} value={f.customerId} disabled={ro} onChange={set("customerId")}>
            <option value="">Select Company Name / Party Name</option>
            {companies.map((c) => <option key={c.customerId} value={c.customerId}>{c.customer}</option>)}
            {!d && j && <option value={f.customerId}>{j.customer}</option>}
          </Select>
        </Field>
        <Field label="Company Address" htmlFor={`${id}-addr`}><textarea id={`${id}-addr`} className="min-h-16 w-full rounded-md border border-input bg-muted px-3 py-2 text-sm" value={address} disabled readOnly /></Field>
        <Field label="Attach CRR Copy in PDF (max 100 KB)" htmlFor={`${id}-crr`} error={fe.file}>
          <Input id={`${id}-crr`} type="file" accept="application/pdf" disabled={ro} onChange={(e) => setFile(e.target.files?.[0] ?? null)} />
          {file && <span className="mt-1 block text-xs text-muted-foreground">{file.name}, attached on save</span>}
          {j && k?.crrFile && <button type="button" className="mt-1 text-left text-sm text-primary underline"
            onClick={() => downloadFile(`/c/${companyId}/handling/jobs/${j.id}/crr`, j.branchId).catch((e) => toast.error(errorMessage(e)))}>View Uploaded PDF</button>}
        </Field>
      </div>
    </div>
  );
}

function uploadCRR(companyId: string, jobId: string, file: File | null) {
  if (!file) return Promise.resolve();
  if (file.size > 100 * 1024) return Promise.reject(new Error("The CRR copy can be at most 100 KB."));
  return api(`/c/${companyId}/handling/jobs/${jobId}/crr?filename=${encodeURIComponent(file.name)}`, { method: "PUT", rawBody: file });
}

function ReceiveRackDialog({ open, onClose, branch, setup: d }: { open: boolean; onClose: () => void; branch: string; setup?: Setup }) {
  const { companyId, href } = useCompany();
  const router = useRouter();
  const { call, refresh } = useRackCall();
  const key = useDraftKey();
  const [f, setF] = useState(() => rackForm());
  const [file, setFile] = useState<File | null>(null);
  const dirty = JSON.stringify(f) !== JSON.stringify(rackForm()) || !!file;
  const save = useMutation({
    mutationFn: async () => {
      const r = await call<{ id: string; no: number }>("jobs", "POST", { ...rackBody(f), branchId: branch }, key.headers);
      await uploadCRR(companyId, r.id, file);
      return r;
    },
    onSuccess: (r) => {
      toast.success(`Rack ${r.no} received.`);
      setF(rackForm()); setFile(null); key.reset(); refresh(); onClose();
      router.push(href(`handling/rakes/${r.id}`));
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const close = () => { if (!dirty || confirmDiscard()) { setF(rackForm()); setFile(null); onClose(); } };
  return (
    <Dialog open={open} onOpenChange={(o) => { if (!o) close(); }}>
      <DialogContent title="Receive New Rack" description="Receive a new rack" className="top-[4vh] max-w-[min(96vw,90rem)]">
        <div className="bg-primary px-4 py-2.5 text-sm font-semibold text-primary-foreground" data-receive-bar>Receive New Rack</div>
        <div className="max-h-[78vh] overflow-y-auto p-4">
          <RackFields f={f} setF={setF} d={d} ro={false} fe={fieldErrors(save.error)} file={file} setFile={setFile} id="rr" />
        </div>
        <div className="flex justify-center gap-2 border-t p-3">
          <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Rack Receive</Button>
          <Button size="sm" variant="destructive" onClick={close}>Close</Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

/** Rack Update and Rack Received Products, one open at a time. */
function RackPanels({ job: j, setup: d, edit }: { job: Job; setup?: Setup; edit: boolean }) {
  const [panel, setPanel] = useState<"update" | "products">("update");
  const head = (key: "update" | "products", title: string, note: string) => (
    <button type="button" aria-expanded={panel === key} data-panel={key} onClick={() => setPanel(key)}
      className="flex w-full items-center justify-between gap-3 rounded-t-lg px-4 py-2.5 text-left text-sm font-medium hover:bg-hover">
      <span>{title}</span><span className="text-xs font-normal text-muted-foreground">{note}</span>
    </button>
  );
  const k = j.rack;
  return (
    <div className="space-y-2">
      <Card className="overflow-hidden">
        {head("update", "Rack Update", `${k?.refNo ?? ""} · R.R. ${j.rrNo}${(k?.papers?.length ?? 0) > 1 ? ` and ${(k?.papers?.length ?? 1) - 1} more` : ""}`)}
        {panel === "update" && <div className="border-t p-3"><RackUpdate key={j.version} job={j} setup={d} edit={edit} /></div>}
      </Card>
      <Card className="overflow-hidden">
        {head("products", "Rack Received Products", `${k?.products.length ?? 0} line(s)`)}
        {panel === "products" && <div className="border-t p-3"><RackProducts job={j} setup={d} edit={edit} /></div>}
      </Card>
    </div>
  );
}

function RackUpdate({ job: j, setup: d, edit }: { job: Job; setup?: Setup; edit: boolean }) {
  const { companyId } = useCompany();
  const { call, refresh } = useRackCall();
  const [f, setF] = useState(() => rackForm(j));
  const [file, setFile] = useState<File | null>(null);
  const save = useMutation({
    mutationFn: async () => {
      await call(`jobs/${j.id}/rack`, "PUT", { ...rackBody(f), version: j.version });
      await uploadCRR(companyId, j.id, file);
    },
    onSuccess: () => { toast.success("Rack updated."); setFile(null); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <div data-rack-details>
      <RackFields f={f} setF={setF} d={d} ro={!edit} fe={fieldErrors(save.error)} job={j} file={file} setFile={setFile} id="rd" />
      <p className="mt-2 text-xs text-muted-foreground">Demurrage and wharfage here are as the CRR shows them. The reference format (RR and 8 digits) is a demo default, pending Rajan&apos;s approval.</p>
      {edit && (
        <div className="mt-3 flex gap-2">
          <Button size="sm" variant="outline" onClick={() => { setF(rackForm(j)); setFile(null); }}>Clear</Button>
          <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Update Rack</Button>
        </div>
      )}
    </div>
  );
}

// A pack weighed in a unit of mass gives the alternate quantity in MT; the server works it out and
// keeps it, this only shows it while typing.
const KG: Record<string, string> = { KGS: "1", KG: "1", GMS: "0.001", QTL: "100", TON: "1000", MT: "1000" };
function altPreview(o: PickOptions | undefined, maker: string, pack: string, qty: string): string | null {
  const p = o?.manufacturers.find((m) => m.id === maker)?.packs.find((x) => x.id === pack);
  if (!p || !KG[p.unit] || !qty) return null;
  const kg = packQuantity(p.quantity, qty);
  return kg ? convertQuantity(kg, String(Number(KG[p.unit]) / 1000)) : null;
}

const blankLine = () => ({ id: "", version: 0, itemId: "", manufacturerId: "", packingSizeId: "", batchDate: today(), quantity: "", wagons: "" });

function RackProducts({ job: j, setup: d, edit }: { job: Job; setup?: Setup; edit: boolean }) {
  const { companyId } = useCompany();
  const { call, refresh } = useRackCall();
  const key = useDraftKey();
  // A new line's batch date starts at the rack date.
  const blank = { ...blankLine(), batchDate: j.rack?.rakeDate ?? today(), quantity: "0.000", wagons: "0" };
  const dr = useDraft(blank);
  const { f, setF } = dr;
  const opts = useQuery({
    queryKey: ["pick-options", companyId, f.itemId],
    queryFn: ({ signal }) => api<PickOptions>(`/c/${companyId}/pick-options/${f.itemId}`, { signal }),
    enabled: !!f.itemId,
  });
  const save = useMutation({
    mutationFn: () => call(f.id ? `jobs/${j.id}/products/${f.id}` : `jobs/${j.id}/products`, f.id ? "PUT" : "POST", { ...f, wagons: f.wagons ? Number(f.wagons) : 0 }, key.headers),
    onSuccess: () => { toast.success(f.id ? "Product line updated." : "Product line added."); dr.reset(); key.reset(); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const del = useMutation({
    mutationFn: (id: string) => call(`jobs/${j.id}/products/${id}`, "DELETE"),
    onSuccess: () => { toast.success("Product line removed."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  const k = j.rack;
  const lines = k?.products ?? [];
  const items = d?.goodsItems ?? [];
  const alt = altPreview(opts.data, f.manufacturerId, f.packingSizeId, f.quantity);
  const unit = k?.productTotal.unit;
  return (
    <div className="overflow-x-auto" data-rack-products>
      {edit && (
        <div className="mb-3 grid items-start gap-2 sm:grid-cols-2 lg:grid-cols-6">
          <Field label="Product Name" htmlFor="rp-item" error={fe.itemId}>
            <Select id="rp-item" value={f.itemId} onChange={(e) => setF({ ...f, itemId: e.target.value, manufacturerId: "", packingSizeId: "" })}>
              <option value="">Select Product</option>{items.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
            </Select>
            {f.itemId && <MakerSelect itemId={f.itemId} maker={f.manufacturerId || null} pack={f.packingSizeId || null} locked={false} label="Product"
              onChange={(m, p) => setF({ ...f, manufacturerId: m ?? "", packingSizeId: p ?? "" })} />}
            {fe.manufacturerId && <p className="mt-1 text-xs text-destructive">{fe.manufacturerId}</p>}
          </Field>
          <Field label="Batch No. (date)" htmlFor="rp-batch" error={fe.batchDate}><Input id="rp-batch" type="date" value={f.batchDate} onChange={(e) => setF({ ...f, batchDate: e.target.value })} /></Field>
          <Field label="Quantity (Unit)" htmlFor="rp-qty" error={fe.quantity}><Num id="rp-qty" placeholder="Enter Quantity" value={f.quantity} onChange={(e) => setF({ ...f, quantity: e.target.value })} /></Field>
          <Field label="Quantity (A. Unit, MT)" htmlFor="rp-alt"><Input id="rp-alt" value={alt ?? ""} disabled readOnly placeholder={f.packingSizeId ? "On Add" : "Choose the pack"} /></Field>
          <Field label="No. of Wagon" htmlFor="rp-wag" error={fe.wagons}><Num id="rp-wag" inputMode="numeric" value={f.wagons} onChange={(e) => setF({ ...f, wagons: e.target.value.replace(/\D/g, "") })} /></Field>
          <EntryActions className="pt-5" editing={dr.editing} onClear={dr.clear} onCancel={() => dr.load(blank)} onSave={() => save.mutate()} saving={save.isPending}
            why={!f.itemId ? "Select the product." : !(n3(f.quantity) > 0) ? "Give a quantity above 0." : undefined} />
        </div>
      )}
      <div className="border-t pt-3" />
      <Table>
        <THead><tr><TH>SNO</TH><TH>Product Name</TH><TH>Batch No.</TH><TH>Qty (Unit)</TH><TH>Qty (A. Unit)</TH><TH>No. of Wagon</TH>{edit && <TH className="text-right">Action</TH>}</tr></THead>
        <tbody>
          {lines.length === 0 ? <TR><TD colSpan={edit ? 7 : 6} className="text-muted-foreground">No product line yet.</TD></TR> : lines.map((l, i) => (
            <TR key={l.id} data-product-line={i + 1} className={editRow(f.id === l.id)} aria-selected={f.id === l.id}>
              <TD>{i + 1}</TD>
              <TD>{l.item}{(l.manufacturer || l.pack) && <div className="text-xs text-muted-foreground">{[l.manufacturer, l.pack].filter(Boolean).join(" · ")}</div>}</TD>
              <TD>{dmy(l.batchDate)}</TD><TD className="tabular-nums">{fmt3(n3(l.quantity))} {l.unitLabel}</TD><TD className="tabular-nums">{l.altQuantity ? `${l.altQuantity} MT` : "—"}</TD><TD className="tabular-nums">{l.wagons}</TD>
              {edit && <TD>
                <RowActions editing={f.id === l.id} onEdit={() => dr.load({ id: l.id, version: l.version, itemId: l.itemId, manufacturerId: l.manufacturerId ?? "", packingSizeId: l.packingSizeId ?? "",
                  batchDate: l.batchDate, quantity: fmt3n(l.quantity), wagons: String(l.wagons) })} onDelete={() => del.mutate(l.id)} />
              </TD>}
            </TR>
          ))}
          {lines.length > 0 && k && (
            <TR data-product-total><TD colSpan={3} className="font-medium">Grand Total</TD>
              <TD className="tabular-nums font-medium">{unit ? `${fmt3(n3(k.productTotal.quantity))} ${unit}` : "Multiple units"}</TD>
              <TD className="tabular-nums font-medium">{k.productTotal.altQuantity} MT</TD><TD className="tabular-nums font-medium">{k.productTotal.wagons}</TD>{edit && <TD />}</TR>
          )}
        </tbody>
      </Table>
    </div>
  );
}

// ---------- Shared bits of the four popups ----------

/** MT of some packs of a rack product line, from the line's own MT per pack (display only). */
function perPackMT(j: Job, productId: string): number | null {
  const l = j.rack?.products.find((p) => p.id === productId);
  if (!l || !l.altQuantity || !Number(l.quantity)) return null;
  return Number(l.altQuantity) / Number(l.quantity);
}
const altOf = (j: Job, productId: string, qty: string) => {
  const per = perPackMT(j, productId);
  return per && qty ? (Math.round(Number(qty) * per * 1000) / 1000).toFixed(3) : "0.000";
};
const totalOf = (qty: string, short: string, excess: string) => (n3(qty) - n3(short) + n3(excess)).toFixed(3);
const unitOf = (j: Job, productId: string | null | undefined) => j.rack?.products.find((p) => p.id === productId)?.unitLabel ?? "";
const rackUnit = (j: Job) => j.rack?.productTotal.unit || "";


/** The three totals under a popup's list: received, done so far and what remains, on one basis. */
function QtyTiles({ tiles, unit, note }: { tiles: [string, string, string, string, string]; unit: string; note?: string }) {
  const [a, av, b, bv, c] = tiles;
  const left = n3(av) - n3(bv);
  return (
    <div className="space-y-1">
      <div className="grid gap-3 rounded-lg border p-3 sm:grid-cols-3" data-qty-tiles>
        {[[a, av], [b, bv]].map(([label, v]) => (
          <div key={label} className="text-center"><div className="mb-1 text-sm">{label}</div><div className="rounded-md bg-muted py-4 text-3xl font-semibold tabular-nums">{fmt3(n3(v))} <span className="text-base font-normal">{unit}</span></div></div>
        ))}
        <div className="text-center"><div className="mb-1 text-sm">{c}</div>
          <div className={`rounded-md py-4 text-3xl font-semibold tabular-nums ${left === 0 ? "bg-success text-white" : "bg-warning text-white"}`} data-remaining>{fmt3(left)} <span className="text-base font-normal">{unit}</span></div></div>
      </div>
      {note && <p className="text-xs text-muted-foreground" data-net-note>{note}</p>}
    </div>
  );
}

type Filter = { key: string; label: string; all: string; options: { value: string; label: string }[] };

function csvDownload(name: string, rows: (string | number | null)[][]) {
  const esc = (v: string | number | null) => `"${String(v ?? "").replace(/"/g, '""')}"`;
  const url = URL.createObjectURL(new Blob(["\ufeff" + rows.map((r) => r.map(esc).join(",")).join("\n")], { type: "text/csv" }));
  const a = document.createElement("a"); a.href = url; a.download = `${name}.csv`; document.body.appendChild(a); a.click(); a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** The register toolbar under an entry form: filters built from the register's own rows, Reset (filters
 * and search only), Export (CSV) and Search. It never narrows the entry form's own choices. */
function useListTools<T>(rows: T[], filters: Filter[], match: (r: T, key: string, value: string) => boolean, text: (r: T) => string) {
  const [f, setF] = useState<Record<string, string>>({});
  const [search, setSearch] = useState("");
  const shown = rows.filter((r) => filters.every((x) => !f[x.key] || match(r, x.key, f[x.key])) && (!search || text(r).toLowerCase().includes(search.toLowerCase())));
  const bar = (name: string, cols: string[], cells: (r: T, i: number) => (string | number | null)[], extra?: React.ReactNode) => (
    <div className="flex flex-wrap items-end gap-2 border-t pt-3" data-list-tools role="search" aria-label="Filter the register">
      {filters.map((x) => (
        <Field key={x.key} label={x.label} htmlFor={`lt-${name}-${x.key}`}>
          <Select id={`lt-${name}-${x.key}`} value={f[x.key] ?? ""} onChange={(e) => setF({ ...f, [x.key]: e.target.value })}>
            <option value="">{x.all}</option>{x.options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
          </Select>
        </Field>
      ))}
      <Button size="sm" variant="secondary" onClick={() => { setF({}); setSearch(""); }}>Reset</Button>
      <Button size="sm" variant="outline" onClick={() => csvDownload(name, [cols, ...shown.map((r, i) => cells(r, i))])}>Export</Button>
      <Input aria-label="Search the register" placeholder="Search…" className="w-44" value={search} onChange={(e) => setSearch(e.target.value)} />
      {extra}
    </div>
  );
  return { shown, bar };
}

/** Options for a register filter from the values its rows hold, in first-seen order. */
function seen<T>(rows: T[], pick: (r: T) => [string | null | undefined, string | null | undefined]) {
  const m = new Map<string, string>();
  for (const r of rows) {
    const [v, l] = pick(r);
    if (v && !m.has(v)) m.set(v, l ?? v);
  }
  return [...m].map(([value, label]) => ({ value, label }));
}

// Shortage / Excess: Shortage and Excess are rows with that quantity above 0, Both has both, and
// "No shortage or excess" has neither.
const SE_OPTIONS = [{ value: "shortage", label: "Shortage" }, { value: "excess", label: "Excess" }, { value: "both", label: "Both" }, { value: "none", label: "No shortage or excess" }];
function seMatch(short: string, excess: string, v: string) {
  const s = n3(short) > 0, e = n3(excess) > 0;
  return v === "shortage" ? s : v === "excess" ? e : v === "both" ? s && e : !s && !e;
}

function RowActions({ onEdit, onDelete, extra, editing }: { onEdit?: () => void; onDelete?: () => void; extra?: React.ReactNode; editing?: boolean }) {
  return (
    <div className="flex justify-end gap-1">
      {extra}
      {onEdit && <Button size="icon-sm" variant="ghost" aria-label="Edit" aria-pressed={editing} onClick={onEdit}><Pencil /></Button>}
      {onDelete && <Button size="icon-sm" variant="ghost" aria-label="Delete" onClick={() => { if (window.confirm("Delete this line?")) onDelete(); }}><Trash2 /></Button>}
    </div>
  );
}

/** A number box that starts at 0, 0.000 or 0.00 and selects its value on focus, so typing replaces it. */
function Num(props: React.ComponentProps<typeof Input>) {
  return <Input inputMode="decimal" {...props} onFocus={(e) => { e.currentTarget.select(); props.onFocus?.(e); }} className={`tabular-nums ${props.className ?? ""}`} />;
}

/** An entry form's draft with its edit state: Clear empties the form, Cancel Edit leaves an edit unsaved,
 * and picking another row never silently replaces typed work. */
function useDraft<F extends { id: string }>(blank: F) {
  const [f, setF] = useState<F>(blank);
  const [base, setBase] = useState<F>(blank);
  const dirty = JSON.stringify(f) !== JSON.stringify(base);
  useDirty(dirty);
  const load = (row: F) => { if (!dirty || confirmDiscard()) { setF(row); setBase(row); return true; } return false; };
  const reset = () => { setF(blank); setBase(blank); };
  return { f, setF, dirty, editing: !!f.id, load, reset, clear: () => setF(f.id ? base : blank) };
}

/** Entry actions: Clear (form only), Cancel Edit while editing, Add or Update; a disabled save says why. */
function EntryActions({ editing, onClear, onCancel, onSave, saving, why, className }: {
  editing: boolean; onClear: () => void; onCancel: () => void; onSave: () => void; saving: boolean; why?: string; className?: string;
}) {
  return (
    <div className={`space-y-1 ${className ?? ""}`}>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" onClick={onClear}>Clear</Button>
        {editing && <Button size="sm" variant="ghost" onClick={onCancel}>Cancel Edit</Button>}
        <Button size="sm" loading={saving} disabled={!!why} aria-describedby={why ? "entry-why" : undefined} onClick={onSave}>{editing ? "Update" : "Add"}</Button>
      </div>
      {why && <p id="entry-why" className="text-xs text-muted-foreground" data-why>{why}</p>}
    </div>
  );
}

const editRow = (on: boolean) => (on ? "bg-primary/10 outline outline-1 outline-primary/40" : "");

// ---------- Admin Charge ----------

function AdminChargePopup({ job: j, setup: d, edit }: { job: Job; setup?: Setup; edit: boolean }) {
  const { call, refresh } = useRackCall();
  const key = useDraftKey();
  const blank = { id: "", particularId: "", amount: "0.00", remarks: "" };
  const dr = useDraft(blank);
  const { f, setF } = dr;
  const save = useMutation({
    mutationFn: () => call(f.id ? `jobs/${j.id}/admin-charges/${f.id}` : `jobs/${j.id}/admin-charges`, f.id ? "PUT" : "POST", f, key.headers),
    onSuccess: () => { dr.reset(); key.reset(); refresh(); }, onError: (e) => toast.error(errorMessage(e)),
  });
  const del = useMutation({ mutationFn: (id: string) => call(`jobs/${j.id}/admin-charges/${id}`, "DELETE"), onSuccess: refresh, onError: (e) => toast.error(errorMessage(e)) });
  const fe = fieldErrors(save.error);
  const rows = j.rack?.adminCharges ?? [];
  const particulars = (d?.rakeLookups ?? []).filter((x) => x.kind === "admin_charge" && (x.active || x.id === f.particularId));
  const why = !f.particularId ? "Select the particular." : !(n3(f.amount) > 0) ? "Give an amount above 0." : undefined;
  return (
    <div className="space-y-3">
      {edit && (
        <div className="grid items-start gap-3 sm:grid-cols-[2fr_1fr_2fr_auto]">
          <Field label="Particular Name" htmlFor="ac-item" error={fe.particularId}>
            <Select id="ac-item" value={f.particularId} onChange={(e) => setF({ ...f, particularId: e.target.value })}>
              <option value="">Select Particular</option>{particulars.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
            </Select>
          </Field>
          <Field label="Amount" htmlFor="ac-amt" error={fe.amount}><Num id="ac-amt" placeholder="Enter Amount" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} /></Field>
          <Field label="Remarks" htmlFor="ac-rem" error={fe.remarks}><Input id="ac-rem" placeholder="Enter Remarks" value={f.remarks} onChange={(e) => setF({ ...f, remarks: e.target.value })} /></Field>
          <EntryActions className="pt-5" editing={dr.editing} onClear={dr.clear} onCancel={() => dr.load(blank)} onSave={() => save.mutate()} saving={save.isPending} why={why} />
        </div>
      )}
      <div className="overflow-x-auto border-t pt-3">
        <Table>
          <THead><tr><TH>SNO</TH><TH>Particular Name</TH><TH className="text-right">Amount (₹)</TH><TH>Remarks</TH>{edit && <TH className="text-right">Action</TH>}</tr></THead>
          <tbody>
            {rows.length === 0 && <TR><TD colSpan={5} className="text-muted-foreground">No admin charge yet.</TD></TR>}
            {rows.map((r, i) => (
              <TR key={r.id} data-admin-line={i + 1} className={editRow(f.id === r.id)} aria-selected={f.id === r.id}><TD>{i + 1}</TD><TD>{r.particular}</TD><TD className="text-right tabular-nums">{r.amount}</TD><TD>{r.remarks ?? ""}</TD>
                {edit && <TD><RowActions editing={f.id === r.id} onEdit={() => dr.load({ id: r.id, particularId: r.particularId, amount: r.amount, remarks: r.remarks ?? "" })} onDelete={() => del.mutate(r.id)} /></TD>}</TR>
            ))}
            <TR data-admin-total><TD /><TD className="font-medium">Grand Total Amount:</TD><TD className="text-right tabular-nums font-medium">{rows.length ? `₹${j.rack?.totals?.adminAmount}` : "-"}</TD><TD />{edit && <TD />}</TR>
          </tbody>
        </Table>
      </div>
      <p className="text-xs text-muted-foreground">Recorded on the rack only; no journal is posted from here.</p>
    </div>
  );
}

// ---------- Wagon Entry ----------

/** A rack product line as its pickers show it: product and pack, original quantity with its unit, wagons. */
function productOptions(j: Job, detail = false, net?: Record<string, number>) {
  return (j.rack?.products ?? []).map((p) => ({ value: p.id, label: `${p.item}${p.pack ? ` · ${p.pack}` : ""}${detail ? ` (${fmt3(n3(p.quantity))} ${p.unitLabel}, ${p.wagons} ${p.wagons === 1 ? "wagon" : "wagons"})` : ""}${net ? ` (net handled ${fmt3(net[p.id] ?? 0)} ${p.unitLabel})` : ""}` }));
}

function WagonEntryPopup({ job: j, setup: d, edit }: { job: Job; setup?: Setup; edit: boolean }) {
  const { call, refresh } = useRackCall();
  const key = useDraftKey();
  const blank = { id: "", wagonNo: "", productId: "", quantity: "0.000", shortage: "0.000", excess: "0.000", indirect: "0.000", gangId: "", remarks: "" };
  const dr = useDraft(blank);
  const { f, setF } = dr;
  const save = useMutation({
    mutationFn: () => call(f.id ? `jobs/${j.id}/wagon-entries/${f.id}` : `jobs/${j.id}/wagon-entries`, f.id ? "PUT" : "POST", f, key.headers),
    onSuccess: () => { dr.reset(); key.reset(); refresh(); }, onError: (e) => toast.error(errorMessage(e)),
  });
  const del = useMutation({ mutationFn: (id: string) => call(`jobs/${j.id}/wagon-entries/${id}`, "DELETE"), onSuccess: refresh, onError: (e) => toast.error(errorMessage(e)) });
  const fe = fieldErrors(save.error);
  const rows = j.rack?.wagonEntries ?? [];
  const gangs = (d?.gangs ?? []).filter((g) => g.active || g.id === f.gangId);
  const total = totalOf(f.quantity, f.shortage, f.excess);
  const direct = n3(total) - n3(f.indirect);
  const unit = rackUnit(j) || "Unit";
  const lt = useListTools(rows, [
    { key: "product", label: "Product", all: "All Products", options: seen(rows, (r) => [r.productId, r.product]) },
    { key: "se", label: "Shortage / Excess", all: "All", options: SE_OPTIONS },
    { key: "di", label: "Direct / Indirect", all: "Both", options: [{ value: "direct", label: "Direct" }, { value: "indirect", label: "Indirect" }] },
    { key: "gang", label: "Labour Method", all: "All Methods", options: seen(rows, (r) => [r.gangId, r.gang]) },
  ], (r, k, v) => (k === "product" ? r.productId === v : k === "se" ? seMatch(r.shortage, r.excess, v) : k === "di" ? n3(v === "direct" ? r.direct : r.indirect) > 0 : r.gangId === v),
  (r) => [r.wagonNo, r.product, r.gang, r.remarks].join(" "));
  const sum = (k: "quantity" | "altQuantity" | "shortage" | "excess" | "total" | "direct" | "indirect") => fmt3(lt.shown.reduce((a, r) => a + n3(r[k]), 0));
  const ro = (id: string, label: string, value: string, err?: string) => <Field label={label} htmlFor={id} error={err}><Input id={id} className="tabular-nums" value={value} disabled readOnly /></Field>;
  const num = (k: "quantity" | "shortage" | "excess" | "indirect", label: string) => (
    <Field label={label} htmlFor={`we-${k}`} error={fe[k]}><Num id={`we-${k}`} value={f[k]} onChange={(e) => setF({ ...f, [k]: e.target.value })} /></Field>
  );
  const why = !f.wagonNo.trim() ? "Enter the wagon no." : !f.productId ? "Select the product." : !(n3(f.quantity) > 0) ? "Give a quantity above 0." : n3(total) < 0 ? "Shortage leaves a negative total."
    : direct < 0 ? "Indirect is more than the total." : !f.gangId ? "Select the labour method." : undefined;
  const t = j.rack?.totals;
  return (
    <div className="space-y-3">
      {edit && (
        <div className="grid items-start gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Field label="Wagon No" htmlFor="we-wagonNo" error={fe.wagonNo}><Input id="we-wagonNo" placeholder="Enter Wagon No" value={f.wagonNo} onChange={(e) => setF({ ...f, wagonNo: e.target.value.toUpperCase() })} /></Field>
          <Field label="Product" htmlFor="we-productId" error={fe.productId}>
            <Select id="we-productId" value={f.productId} onChange={(e) => setF({ ...f, productId: e.target.value })}>
              <option value="">Select Product</option>{productOptions(j, true).map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
            </Select>
          </Field>
          {num("quantity", `Quantity (${unitOf(j, f.productId) || "Unit"})`)}
          {ro("we-alt", "Quantity (A. Unit, MT)", altOf(j, f.productId, f.quantity))}
          {num("shortage", "Shortage")}
          {num("excess", "Excess")}
          {ro("we-total", "Total Quantity (Net)", total)}
          {num("indirect", "Indirect")}
          {ro("we-direct", "Direct", direct.toFixed(3))}
          <Field label="Labour Method" htmlFor="we-gangId" error={fe.gangId}>
            <Select id="we-gangId" value={f.gangId} onChange={(e) => setF({ ...f, gangId: e.target.value })}>
              <option value="">Select Labour Method</option>{gangs.map((g) => <option key={g.id} value={g.id}>{g.name} ({g.gangType})</option>)}
            </Select>
          </Field>
          <Field label="Remarks" htmlFor="we-remarks" error={fe.remarks}><Input id="we-remarks" placeholder="Enter Remarks" value={f.remarks} onChange={(e) => setF({ ...f, remarks: e.target.value })} /></Field>
          <EntryActions className="pt-5" editing={dr.editing} onClear={dr.clear} onCancel={() => dr.load(blank)} onSave={() => save.mutate()} saving={save.isPending} why={why} />
        </div>
      )}
      {lt.bar("wagon-entry", ["SNO", "Wagon No", "Product Name", `Qty (${unit})`, "Qty (MT)", "Shortage", "Excess", "Total Qty (Net)", "Direct", "Indirect", "Labour Method", "Remarks"],
        (r, i) => [i + 1, r.wagonNo, r.product, r.quantity, r.altQuantity, r.shortage, r.excess, r.total, r.direct, r.indirect, r.gang, r.remarks])}
      <div className="overflow-x-auto">
        <Table>
          <THead><tr><TH>SNO</TH><TH>Wagon No</TH><TH>Product Name</TH><TH>Qty ({unit})</TH><TH>Qty (A. Unit, MT)</TH><TH>Shortage</TH><TH>Excess</TH><TH>Total Qty (Net)</TH><TH>Direct</TH><TH>Indirect</TH><TH>Labour Method</TH><TH>Remarks</TH>{edit && <TH className="sticky right-0 bg-card text-right">Action</TH>}</tr></THead>
          <tbody>
            {lt.shown.length === 0 ? <TR><TD colSpan={13} className="text-muted-foreground">No wagon matches.</TD></TR> : lt.shown.map((r, i) => (
              <TR key={r.id} data-wagon-entry={r.wagonNo} className={editRow(f.id === r.id)} aria-selected={f.id === r.id}><TD>{i + 1}</TD><TD>{r.wagonNo}</TD><TD>{r.product}</TD><TD className="tabular-nums">{dash(r.quantity)}</TD><TD className="tabular-nums">{dash(r.altQuantity)}</TD>
                <TD className="tabular-nums">{dash(r.shortage)}</TD><TD className="tabular-nums">{dash(r.excess)}</TD><TD className="tabular-nums">{dash(r.total)}</TD><TD className="tabular-nums">{dash(r.direct)}</TD>
                <TD className="tabular-nums">{dash(r.indirect)}</TD><TD>{r.gang ?? "—"}</TD><TD>{r.remarks ?? ""}</TD>
                {edit && <TD className="sticky right-0 bg-card">{!r.billed && r.productId && <RowActions editing={f.id === r.id} onEdit={() => dr.load({ id: r.id, wagonNo: r.wagonNo, productId: r.productId ?? "", quantity: fmt3n(r.quantity), shortage: fmt3n(r.shortage),
                  excess: fmt3n(r.excess), indirect: fmt3n(r.indirect), gangId: r.gangId ?? "", remarks: r.remarks ?? "" })} onDelete={() => del.mutate(r.id)} />}</TD>}</TR>
            ))}
            {lt.shown.length > 0 && <TR data-wagon-total className="font-medium"><TD /><TD /><TD>Grand Total:</TD><TD className="tabular-nums">{sum("quantity")}</TD><TD className="tabular-nums">{sum("altQuantity")}</TD><TD className="tabular-nums">{sum("shortage")}</TD>
              <TD className="tabular-nums">{sum("excess")}</TD><TD className="tabular-nums">{sum("total")}</TD><TD className="tabular-nums">{sum("direct")}</TD><TD className="tabular-nums">{sum("indirect")}</TD><TD /><TD />{edit && <TD />}</TR>}
          </tbody>
        </Table>
      </div>
      <QtyTiles unit={rackUnit(j)} tiles={["Original Received Qty", t?.received ?? "0", "Handled Qty (Original)", t?.handled ?? "0", "Remaining to Handle"]}
        note={`Net Handled Qty after Shortage/Excess: ${fmt3(n3(t?.handledNet))} ${rackUnit(j)} (from ${fmt3(n3(t?.handled))} ${rackUnit(j)} original handled). Delivery Challan moves the net quantity.`} />
    </div>
  );
}
const fmt3n = (v: string | null | undefined) => (Math.round(n3(v) * 1000) / 1000).toFixed(3);

// ---------- Distribution: View Transfer and Edit Transfer ----------

type GodownRow = { warehouseId: string; godownId: string; quantity: string };

/** Edit Transfer: the parent line's net split by godown of its own warehouse; kept in the parent draft until Add/Update. */
function TransferEditor({ open, onClose, rows, setRows, net, warehouseId, setup: d, unit }: {
  open: boolean; onClose: () => void; rows: GodownRow[]; setRows: (r: GodownRow[]) => void; net: number; warehouseId: string; setup?: Setup; unit: string;
}) {
  const [x, setX] = useState({ godownId: "", quantity: "0.000" });
  const [err, setErr] = useState("");
  const sites = d?.sites ?? [];
  const name = (id: string) => sites.find((s) => s.id === id)?.name ?? "";
  const godowns = sites.filter((s) => s.kind === "godown" && s.active && s.parentId === warehouseId && !rows.some((r) => r.godownId === s.id));
  const used = rows.reduce((a, r) => a + n3(r.quantity), 0);
  const left = Math.round((net - used) * 1000) / 1000;
  const why = left <= 0 ? "The whole net quantity is allocated; change a row's quantity or remove a row to add another godown." : !x.godownId ? "Select the godown." : !(n3(x.quantity) > 0) ? "Give a quantity above 0." : n3(x.quantity) > left ? `At most ${fmt3(left)} ${unit} is left to allocate.` : undefined;
  const add = () => { if (why) { setErr(why); return; } setRows([...rows, { warehouseId, godownId: x.godownId, quantity: x.quantity }]); setX({ godownId: "", quantity: "0.000" }); setErr(""); };
  const close = () => { if ((!x.godownId && !(n3(x.quantity) > 0)) || confirmDiscard()) { setX({ godownId: "", quantity: "0.000" }); setErr(""); onClose(); } };
  return (
    <NestedDialog open={open} onClose={close} title="Edit Transfer" head={<><span>Warehouse: {name(warehouseId) || "—"}</span><span>Net Qty to Allocate: {fmt3(net)} {unit}</span><span>Allocated to Godowns: {fmt3(used)} {unit}</span><span>Remaining to Allocate: {fmt3(left)} {unit}</span></>}>
      <div className="grid items-start gap-3 sm:grid-cols-[1fr_1fr_1fr_auto]" data-transfer-form>
        <Field label="Warehouse" htmlFor="tr-wh"><Input id="tr-wh" value={name(warehouseId)} disabled readOnly /></Field>
        <Field label="Godown" htmlFor="tr-gd"><Select id="tr-gd" value={x.godownId} onChange={(e) => setX({ ...x, godownId: e.target.value })}>
          <option value="">{godowns.length ? "Select Godown" : "No other godown under this warehouse"}</option>{godowns.map((g) => <option key={g.id} value={g.id}>{g.name}</option>)}</Select></Field>
        <Field label={`Quantity (${unit})`} htmlFor="tr-qty"><Num id="tr-qty" value={x.quantity} disabled={!x.godownId} onChange={(e) => setX({ ...x, quantity: e.target.value })} /></Field>
        <div className="space-y-1 pt-5"><div className="flex gap-2"><Button size="sm" variant="outline" onClick={() => { setX({ godownId: "", quantity: "0.000" }); setErr(""); }}>Clear</Button>
          <Button size="sm" disabled={left <= 0} onClick={add}>Add</Button></div></div>
      </div>
      {(err || left <= 0) && <p className="text-sm text-muted-foreground" data-transfer-why>{err || why}</p>}
      <div className="border-t pt-3">
        <Table>
          <THead><tr><TH>SNO</TH><TH>Warehouse Name</TH><TH>Godown Name</TH><TH>Qty ({unit})</TH><TH /></tr></THead>
          <tbody>
            {rows.length === 0 ? <TR><TD colSpan={5} className="text-muted-foreground">No godown yet.</TD></TR> : rows.map((r, i) => (
              <TR key={r.godownId} data-transfer-row={i}><TD>{i + 1}</TD><TD>{name(r.warehouseId)}</TD><TD>{name(r.godownId)}</TD>
                <TD><Num aria-label={`Qty for ${name(r.godownId)}`} className="w-32" value={r.quantity} onChange={(e) => setRows(rows.map((y, k) => (k === i ? { ...y, quantity: e.target.value } : y)))} /></TD>
                <TD><Button size="sm" variant="ghost" onClick={() => setRows(rows.filter((_, k) => k !== i))}>Remove</Button></TD></TR>
            ))}
            {rows.length > 0 && <TR className="font-medium"><TD /><TD colSpan={2}>Total</TD><TD className={`tabular-nums ${used > net ? "text-destructive" : ""}`}>{fmt3(used)} {unit}</TD><TD /></TR>}
          </tbody>
        </Table>
      </div>
      <p className="text-xs text-muted-foreground">The split is saved with the line when you press Add or Update in Distribution. Warehouse and godown are the destination and handover only.</p>
    </NestedDialog>
  );
}

/** View Transfer: a saved line's split, read only; it does not touch the entry form. */
function TransferViewer({ row, onClose, unit }: { row: Distribution | null; onClose: () => void; unit: string }) {
  const total = (row?.godowns ?? []).reduce((a, g) => a + n3(g.quantity), 0);
  return (
    <NestedDialog open={!!row} onClose={onClose} title="View Transfer" head={row ? <><span>{row.product}</span><span>Warehouse: {row.warehouse}</span><span>Net: {fmt3(n3(row.total))} {unit}</span></> : null}>
      <Table>
        <THead><tr><TH>SNO</TH><TH>Warehouse Name</TH><TH>Godown Name</TH><TH>Qty ({unit})</TH></tr></THead>
        <tbody>
          {(row?.godowns ?? []).length === 0 ? <TR><TD colSpan={4} className="text-muted-foreground">This line has no godown split yet.</TD></TR> : row!.godowns.map((g, i) => (
            <TR key={g.godownId} data-view-transfer-row={i}><TD>{i + 1}</TD><TD>{g.warehouse}</TD><TD>{g.godown}</TD><TD className="tabular-nums">{fmt3(n3(g.quantity))}</TD></TR>
          ))}
          <TR className="font-medium"><TD /><TD colSpan={2}>Total</TD><TD className="tabular-nums">{fmt3(total)} {unit}</TD></TR>
        </tbody>
      </Table>
    </NestedDialog>
  );
}

function DistributionPopup({ job: j, setup: d, edit }: { job: Job; setup?: Setup; edit: boolean }) {
  const { call, refresh } = useRackCall();
  const key = useDraftKey();
  const blank = { id: "", version: 0, productId: "", wagons: "0", quantity: "0.000", shortage: "0.000", excess: "0.000", transporterId: "", warehouseId: "", remarks: "", godowns: [] as GodownRow[], savedExcess: false };
  const dr = useDraft(blank);
  const { f, setF } = dr;
  const [transfer, setTransfer] = useState(false);
  const [viewing, setViewing] = useState<Distribution | null>(null);
  const save = useMutation({
    mutationFn: () => call(f.id ? `jobs/${j.id}/distributions/${f.id}` : `jobs/${j.id}/distributions`, f.id ? "PUT" : "POST", { ...f, wagons: Number(f.wagons) || 0 }, key.headers),
    onSuccess: () => { dr.reset(); key.reset(); refresh(); }, onError: (e) => toast.error(errorMessage(e)),
  });
  const del = useMutation({ mutationFn: (id: string) => call(`jobs/${j.id}/distributions/${id}`, "DELETE"), onSuccess: refresh, onError: (e) => toast.error(errorMessage(e)) });
  const fe = fieldErrors(save.error);
  const rows = j.rack?.distributions ?? [];
  const transporters = (d?.transporters ?? []).filter((t) => t.active || t.id === f.transporterId);
  const warehouses = (d?.sites ?? []).filter((s) => s.kind === "warehouse" && (s.active || s.id === f.warehouseId));
  const unit = rackUnit(j) || "Unit";
  const net = n3(totalOf(f.quantity, f.shortage, f.excess));
  const locked = dr.editing;
  const lt = useListTools(rows, [
    { key: "product", label: "Product", all: "All Products", options: seen(rows, (r) => [r.productId, r.product]) },
    { key: "se", label: "Shortage / Excess", all: "All", options: SE_OPTIONS },
    { key: "tr", label: "Transporter", all: "All Transporters", options: seen(rows, (r) => [r.transporterId, r.transporter]) },
    { key: "wh", label: "Warehouse", all: "All Warehouses", options: seen(rows, (r) => [r.warehouseId, r.warehouse]) },
  ], (r, k, v) => (k === "product" ? r.productId === v : k === "se" ? seMatch(r.shortage, r.excess, v) : k === "tr" ? r.transporterId === v : r.warehouseId === v),
  (r) => [r.product, r.transporter, r.warehouse, r.remarks, ...r.godowns.map((g) => g.godown)].join(" "));
  const sum = (k: "quantity" | "altQuantity" | "shortage" | "excess" | "total") => fmt3(lt.shown.reduce((a, r) => a + n3(r[k]), 0));
  const num = (k: "wagons" | "quantity" | "shortage" | "excess", label: string, disabled = false) => (
    <Field label={label} htmlFor={`di-${k}`} error={fe[k]}><Num id={`di-${k}`} value={f[k]} disabled={disabled} onChange={(e) => setF({ ...f, [k]: e.target.value })} /></Field>
  );
  const pick = (id: string, label: string, ph: string, value: string, set: (v: string) => void, opts: { id: string; name: string }[], err?: string, disabled = false) => (
    <Field label={label} htmlFor={id} error={err}><Select id={id} value={value} disabled={disabled} onChange={(e) => set(e.target.value)}><option value="">{ph}</option>{opts.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}</Select></Field>
  );
  const fromRow = (r: Distribution) => ({ id: r.id, version: r.version, productId: r.productId, wagons: String(r.wagons), quantity: fmt3n(r.quantity), shortage: fmt3n(r.shortage), excess: fmt3n(r.excess),
    transporterId: r.transporterId, warehouseId: r.warehouseId, remarks: r.remarks ?? "", godowns: r.godowns.map((g) => ({ warehouseId: g.warehouseId, godownId: g.godownId, quantity: fmt3n(g.quantity) })), savedExcess: n3(r.excess) > 0 });
  const missing = !f.productId ? "Select the product." : !(n3(f.quantity) > 0) ? "Give a quantity above 0." : net <= 0 ? "The shortage leaves no net quantity." : !f.transporterId ? "Select the transporter." : !f.warehouseId ? "Select the warehouse." : undefined;
  const t = j.rack?.totals;
  // While editing, the line's own saved quantity is given back to what remains to distribute.
  const own = f.id ? n3(rows.find((r) => r.id === f.id)?.quantity) : 0;
  const product = j.rack?.products.find((p) => p.id === f.productId);
  const productLeft = product ? n3(product.quantity) - rows.filter((r) => r.productId === f.productId).reduce((a, r) => a + n3(r.quantity), 0) + own : 0;
  return (
    <div className="space-y-3">
      {edit && (
        <div className="grid items-start gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Field label="Product" htmlFor="di-productId" error={fe.productId}>
            <Select id="di-productId" value={f.productId} disabled={locked} onChange={(e) => setF({ ...f, productId: e.target.value })}>
              <option value="">Select Product</option>{productOptions(j, true).map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
            </Select>
          </Field>
          {num("wagons", "Wagon Quantity", locked)}
          {num("quantity", `Quantity (${unitOf(j, f.productId) || "Unit"})`, locked)}
          <Field label="Quantity (A. Unit, MT)" htmlFor="di-alt"><Input id="di-alt" className="tabular-nums" value={altOf(j, f.productId, f.quantity)} disabled readOnly /></Field>
          {num("shortage", "Shortage")}
          {num("excess", "Excess", locked && !f.savedExcess)}
          <Field label="Total Quantity (Net)" htmlFor="di-total"><Input id="di-total" className="tabular-nums" value={net.toFixed(3)} disabled readOnly /></Field>
          {pick("di-transporterId", "Transporter Name", "Select Transporter", f.transporterId, (v) => setF({ ...f, transporterId: v }), transporters, fe.transporterId, locked)}
          {pick("di-warehouseId", "Warehouse Name", "Select Warehouse", f.warehouseId, (v) => setF({ ...f, warehouseId: v, godowns: [] }), warehouses, fe.warehouseId, locked)}
          <Field label="Transfer" htmlFor="di-transfer" error={fe.godowns ?? Object.entries(fe).find(([k]) => k.startsWith("godowns."))?.[1]}>
            <Button id="di-transfer" size="sm" variant="outline" disabled={!!missing} title={missing} onClick={() => setTransfer(true)}>Transfer{f.godowns.length ? ` (${f.godowns.length})` : ""}</Button>
          </Field>
          <Field label="Remarks" htmlFor="di-remarks" error={fe.remarks}><Input id="di-remarks" placeholder="Enter Remarks" value={f.remarks} onChange={(e) => setF({ ...f, remarks: e.target.value })} /></Field>
          <EntryActions className="pt-5" editing={dr.editing} onClear={dr.clear} onCancel={() => dr.load(blank)} onSave={() => save.mutate()} saving={save.isPending} why={missing} />
          {product && <p className="text-xs text-muted-foreground lg:col-span-4" data-dist-left>{f.id ? "For this edit" : "Left to distribute"} for {product.item}: {fmt3(productLeft)} {product.unitLabel} (original basis{f.id ? ", this line's own quantity given back" : ""}).
            {locked && " A saved line keeps its product, wagons, quantity, transporter and warehouse; correct the shortage, remarks or godown split here."}</p>}
        </div>
      )}
      <TransferEditor open={transfer} onClose={() => setTransfer(false)} rows={f.godowns} setRows={(g) => setF({ ...f, godowns: g })} setup={d} unit={unit} net={net} warehouseId={f.warehouseId} />
      <TransferViewer row={viewing} onClose={() => setViewing(null)} unit={unit} />
      {lt.bar("distribution", ["SNO", "Product Name", "Wagon Qty", `Quantity (${unit})`, "Quantity (MT)", "Shortage", "Excess", "Net Qty after Shortage/Excess", "Transporter Name", "Warehouse Name", "Godowns", "Remarks"],
        (r, i) => [i + 1, r.product, r.wagons, r.quantity, r.altQuantity, r.shortage, r.excess, r.total, r.transporter, r.warehouse, r.godowns.map((g) => `${g.godown} ${g.quantity}`).join("; "), r.remarks])}
      <div className="overflow-x-auto">
        <Table>
          <THead><tr><TH>SNO</TH><TH>Product Name</TH><TH>Wagon Qty</TH><TH>Quantity ({unit})</TH><TH>Quantity (A. Unit, MT)</TH><TH>Shortage</TH><TH>Excess</TH><TH>Total Qty (Net after Shortage/Excess)</TH><TH>Transporter Name</TH><TH>Warehouse Name</TH><TH>Remarks</TH>{edit && <TH className="sticky right-0 bg-card text-right">Action</TH>}</tr></THead>
          <tbody>
            {lt.shown.length === 0 ? <TR><TD colSpan={12} className="text-muted-foreground">Nothing distributed yet.</TD></TR> : lt.shown.map((r, i) => (
              <TR key={r.id} data-distribution={i + 1} className={editRow(f.id === r.id)} aria-selected={f.id === r.id}><TD>{i + 1}</TD><TD>{r.product}</TD><TD className="tabular-nums">{r.wagons}</TD><TD className="tabular-nums">{dash(r.quantity)}</TD><TD className="tabular-nums">{dash(r.altQuantity)}</TD>
                <TD className="tabular-nums">{dash(r.shortage)}</TD><TD className="tabular-nums">{dash(r.excess)}</TD><TD className="tabular-nums">{dash(r.total)}</TD><TD>{r.transporter}</TD><TD>{r.warehouse}</TD><TD>{r.remarks ?? ""}</TD>
                {edit ? <TD className="sticky right-0 bg-card"><RowActions editing={f.id === r.id}
                  extra={<Button size="icon-sm" variant="ghost" aria-label={`View Transfer of line ${i + 1}`} title="View Transfer" onClick={() => setViewing(r)}><ArrowUpRight /></Button>}
                  onEdit={() => dr.load(fromRow(r))} onDelete={() => del.mutate(r.id)} /></TD> : null}</TR>
            ))}
            {lt.shown.length > 0 && <TR className="font-medium"><TD /><TD /><TD>Grand Total (saved):</TD><TD className="tabular-nums">{sum("quantity")}</TD><TD className="tabular-nums">{sum("altQuantity")}</TD><TD className="tabular-nums">{sum("shortage")}</TD>
              <TD className="tabular-nums">{sum("excess")}</TD><TD className="tabular-nums">{sum("total")}</TD><TD /><TD /><TD />{edit && <TD />}</TR>}
          </tbody>
        </Table>
      </div>
      <QtyTiles unit={rackUnit(j)} tiles={["Original Received Qty", t?.received ?? "0", "Distributed Qty (Original)", t?.distributed ?? "0", "Remaining to Distribute"]}
        note="Tiles on the original basis, as received. The table shows each line's Net Qty after Shortage/Excess, which Transfer splits by godown." />
    </div>
  );
}

// ---------- Delivery Challan: party pickers ----------

type Role = "warehousing" | "consignee" | "consignor";
type PartyCol = "code" | "name" | "address" | "pan" | "mobile" | "email" | "state" | "district" | "block" | "pin" | "status";
type GeoFilter = "state" | "district" | "block";
// Each picker's own layout (Rajan's Rack Receive brief). Code, PAN, mobile, email, State, District, Block and
// PIN come from the group Party master the H&T party is linked to. The brief's other columns and filters have
// no source in DUET yet; each picker names them (missing) and the handoff lists the mapping they need.
const PARTY_VIEW: Record<Role, { title: string; type: string; cols: PartyCol[]; head: Partial<Record<PartyCol, string>>; geo: GeoFilter[]; missing: string[]; missingFilters: string[] }> = {
  warehousing: { title: "Warehousing Party", type: "Warehouse Party", cols: ["code", "name", "address", "pan", "mobile", "district", "block", "pin"],
    head: { code: "Party Code", name: "Party Name", address: "Address", pan: "Pan No", mobile: "Mobile No", district: "District", block: "Block", pin: "Pin Code" },
    geo: ["state", "district", "block"], missing: ["Under FO Area", "Retailer Id", "Wholesaler Id"], missingFilters: ["FO Area"] },
  consignee: { title: "Consignee (Bill To)", type: "Registered Firm", cols: ["code", "name", "email", "mobile", "state", "district", "status"],
    head: { code: "Company Code", name: "Company Name", email: "Email", mobile: "Mobile No", state: "State", district: "District", status: "Status" },
    geo: [], missing: [], missingFilters: [] },
  consignor: { title: "Consignor (Ship To)", type: "Distribution Party", cols: ["code", "name", "state", "district", "address", "status"],
    head: { code: "Party Code", name: "Party Name", state: "State", district: "District", address: "Address", status: "Status" },
    geo: ["state", "district", "block"], missing: ["Registered In Firm", "Agency Class", "Agency Nature", "Retail Licence No", "Wholesale Licence No"], missingFilters: ["Registered Firm"] },
};
const GEO_LABEL: Record<GeoFilter, string> = { state: "State", district: "District", block: "Block" };

function PartyPick({ id, role, value, onChange, parties, error, contactsShown = true }: {
  id: string; role: Role; value: string; onChange: (v: string) => void; parties: Party[]; error?: string; contactsShown?: boolean;
}) {
  const v = PARTY_VIEW[role];
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [state, setState] = useState<"active" | "closed">("active");
  const [geo, setGeo] = useState<Record<GeoFilter, string>>({ state: "", district: "", block: "" });
  const [size, setSize] = useState(5);
  const [page, setPage] = useState(0);
  const [asc, setAsc] = useState(true);
  const inRole = parties.filter((p) => p[role]);
  // State > District > Block from the parties' own places: a child list follows its parent, and changing a
  // parent clears a child that no longer fits.
  const geoOpts = (k: GeoFilter) => seen(inRole.filter((p) => (k === "state" || !geo.state || p.stateId === geo.state) && (k !== "block" || !geo.district || p.districtId === geo.district)),
    (p) => (k === "state" ? [p.stateId ?? "", p.state ?? ""] : k === "district" ? [p.districtId ?? "", p.district ?? ""] : [p.blockId ?? "", p.block ?? ""])).filter((o) => o.value);
  const setGeoAt = (k: GeoFilter, val: string) => {
    const n = { ...geo, [k]: val };
    if (k === "state" && n.district && !inRole.some((p) => (!n.state || p.stateId === n.state) && p.districtId === n.district)) n.district = "";
    if (k !== "block" && n.block && !inRole.some((p) => (!n.state || p.stateId === n.state) && (!n.district || p.districtId === n.district) && p.blockId === n.block)) n.block = "";
    setGeo(n); setPage(0);
  };
  const text = (x: Party) => [x.code, x.name, x.address, x.gstin, x.pan, x.mobile, x.email, x.state, x.district, x.block, x.pin].filter(Boolean).join(" ").toLowerCase();
  const list = inRole.filter((p) => (state === "active") === p.active && (!geo.state || p.stateId === geo.state) && (!geo.district || p.districtId === geo.district) && (!geo.block || p.blockId === geo.block)
    && (!search || text(p).includes(search.toLowerCase())))
    .sort((a, b) => (asc ? 1 : -1) * a.name.localeCompare(b.name));
  const per = size || list.length || 1, pages = Math.max(1, Math.ceil(list.length / per));
  const p = parties.find((x) => x.id === value);
  const hidden = "Needs the right to view the Party master";
  const cell = (x: Party, c: PartyCol) => {
    if ((c === "pan" || c === "mobile" || c === "email") && !contactsShown) return <span className="text-muted-foreground" title={hidden}>Hidden</span>;
    return c === "status" ? (x.active ? "Active" : "Closed") : c === "pan" ? x.pan ?? "" : (x[c] as string | null | undefined) ?? "";
  };
  const from = list.length ? page * per + 1 : 0, to = Math.min(list.length, page * per + per);
  const reset = () => { setSearch(""); setState("active"); setGeo({ state: "", district: "", block: "" }); setPage(0); setSize(5); };
  return (
    <div className="space-y-2" data-party={role}>
      <Field label={v.title} htmlFor={id} error={error}>
        <div className="flex gap-2">
          <Button size="sm" onClick={() => setOpen(true)} aria-label={`Select ${v.title}`}>Select</Button>
          <Input id={id} value={p?.name ?? ""} placeholder={`No ${v.title.split(" (")[0]} selected`} disabled readOnly />
        </div>
      </Field>
      <Field label={`${v.title.split(" (")[0]} Address`} htmlFor={`${id}-addr`}>
        <textarea id={`${id}-addr`} className="min-h-14 w-full rounded-md border border-input bg-muted px-3 py-2 text-sm" value={p?.address ?? ""} disabled readOnly />
      </Field>
      <NestedDialog open={open} onClose={() => setOpen(false)} title={v.title} wide>
        <div className="flex flex-wrap items-end gap-2" data-party-filters>
          <Field label="Party Type" htmlFor={`${id}-type`}><Select id={`${id}-type`} value={role} disabled><option value={role}>{v.type}</option></Select></Field>
          <Field label="Status" htmlFor={`${id}-state`}><Select id={`${id}-state`} aria-label="Active or closed" value={state} onChange={(e) => { setState(e.target.value as typeof state); setPage(0); }}>
            <option value="active">Active</option><option value="closed">Closed</option></Select></Field>
          <Button size="sm" variant="secondary" onClick={reset}>Reset</Button>
          {v.missingFilters.map((m) => (
            <Field key={m} label={m} htmlFor={`${id}-${m.replace(/\s+/g, "-").toLowerCase()}`}>
              <Select id={`${id}-${m.replace(/\s+/g, "-").toLowerCase()}`} disabled title={`No ${m} in the party master yet`} data-missing-filter={m}><option value="">Not in master yet</option></Select>
            </Field>
          ))}
          {v.geo.map((k) => (
            <Field key={k} label={GEO_LABEL[k]} htmlFor={`${id}-geo-${k}`}>
              <Select id={`${id}-geo-${k}`} value={geo[k]} onChange={(e) => setGeoAt(k, e.target.value)} data-geo={k}>
                <option value="">All</option>{geoOpts(k).map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
              </Select>
            </Field>
          ))}
          <Input aria-label={`Search ${v.title}`} placeholder="Search…" className="w-56" value={search} onChange={(e) => { setSearch(e.target.value); setPage(0); }} />
          <Field label="Show" htmlFor={`${id}-show`}><Select id={`${id}-show`} value={String(size)} onChange={(e) => { setSize(Number(e.target.value)); setPage(0); }}>
            {[5, 10, 25, 50].map((n) => <option key={n} value={n}>{n}</option>)}<option value="0">All</option></Select></Field>
        </div>
        <div className="overflow-x-auto">
          <Table>
            <THead><tr>{v.cols.map((c) => <TH key={c}>{c === "name"
              ? <button type="button" className="inline-flex items-center gap-1" onClick={() => setAsc(!asc)} aria-label={`Sort by ${v.head[c]}`}>{v.head[c]}<ChevronDown className={`size-3 ${asc ? "" : "rotate-180"}`} /></button> : v.head[c]}</TH>)}
              <TH className="sticky right-0 bg-card text-right">Action</TH></tr></THead>
            <tbody>
              {list.length === 0 ? <TR><TD colSpan={v.cols.length + 1} className="text-muted-foreground">No {state} party kept for this role{geo.state || geo.district || geo.block ? " in this place" : ""}. Add one in H&amp;T masters, Parties.</TD></TR>
                : list.slice(page * per, page * per + per).map((x) => (
                  <TR key={x.id} data-party-row={x.name}>{v.cols.map((c) => <TD key={c} data-col={c}>{cell(x, c)}</TD>)}
                    <TD className="sticky right-0 bg-card text-right"><Button size="sm" disabled={!x.active} title={x.active ? undefined : "A closed party can be viewed but not chosen for new work."} onClick={() => { onChange(x.id); setOpen(false); }}>Select</Button></TD></TR>
                ))}
            </tbody>
          </Table>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2 text-sm">
          <span className="text-muted-foreground" data-party-count>Showing {from} to {to} of {list.length}</span>
          <Button size="sm" variant="outline" disabled={page === 0} onClick={() => setPage(page - 1)}>Previous</Button>
          <span>Page {page + 1} of {pages}</span>
          <Button size="sm" variant="outline" disabled={page + 1 >= pages} onClick={() => setPage(page + 1)}>Next</Button>
        </div>
        {(v.missing.length > 0 || v.missingFilters.length > 0) && <p className="text-xs text-muted-foreground" data-party-missing>
          Not in the party master yet, so not shown: {[...v.missingFilters.map((m) => `${m} filter`), ...v.missing].join(", ")}.</p>}
        {!contactsShown && <p className="text-xs text-muted-foreground">PAN, mobile and email show to users who may view the Party master.</p>}
      </NestedDialog>
    </div>
  );
}

// ---------- Delivery Challan: Truck Master picker ----------

type Truck = Setup["vehicles"][number];
const KIND_TRUCK: Record<string, string> = { own: "Own", transporter: "Transporter", direct: "Direct supplier", vendor: "Vendor" };
const truckKey = (s: string) => s.toUpperCase().replace(/[\s-]/g, "");

/** Registered Vehicle = Yes: the rack branch's active trucks from the Truck Master. Type the number (an exact
 * match picks it) or open the list to search and select. A saved challan's own truck stays shown even if the
 * master has since closed it. */
function TruckPick({ id, value, trucks, onChange, error }: { id: string; value: string; trucks: Truck[]; onChange: (v: string) => void; error?: string }) {
  const [typed, setTyped] = useState<string | null>(null);
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [size, setSize] = useState(5);
  const [page, setPage] = useState(0);
  const chosen = trucks.find((t) => t.id === value);
  const type = (text: string) => {
    const hit = trucks.find((t) => truckKey(t.vehicleNo) === truckKey(text));
    if (hit) { onChange(hit.id); setTyped(null); } else { onChange(""); setTyped(text.toUpperCase()); }
  };
  const list = trucks.filter((t) => !search || `${t.vehicleNo} ${t.transporter ?? ""} ${t.owner ?? ""} ${t.party ?? ""}`.toLowerCase().includes(search.toLowerCase()));
  const per = size || list.length || 1, pages = Math.max(1, Math.ceil(list.length / per));
  const from = list.length ? page * per + 1 : 0, to = Math.min(list.length, page * per + per);
  const hint = typed && !chosen ? "Not in the Truck Master of this branch: select one, or choose No to type the number." : undefined;
  return (
    <Field label="Vehicle No / Truck Code" htmlFor={id} error={error ?? hint}>
      <div className="flex gap-2" data-truck-pick>
        <Input id={id} placeholder="Enter or Select Truck" value={typed ?? chosen?.vehicleNo ?? ""} onChange={(e) => type(e.target.value)} />
        <Button size="sm" variant="outline" onClick={() => setOpen(true)} aria-label="Select Truck">Select</Button>
      </div>
      {chosen && !chosen.active && <span className="mt-1 block text-xs text-muted-foreground">Closed in the Truck Master; kept because this challan saved it.</span>}
      <NestedDialog open={open} onClose={() => setOpen(false)} title="Select Truck" wide>
        <div className="flex flex-wrap items-end gap-2">
          <Input aria-label="Search trucks" placeholder="Search…" className="w-56" value={search} onChange={(e) => { setSearch(e.target.value); setPage(0); }} />
          <Button size="sm" variant="secondary" onClick={() => { setSearch(""); setPage(0); setSize(5); }}>Reset</Button>
          <Field label="Show" htmlFor={`${id}-show`}><Select id={`${id}-show`} value={String(size)} onChange={(e) => { setSize(Number(e.target.value)); setPage(0); }}>
            {[5, 10, 25, 50].map((n) => <option key={n} value={n}>{n}</option>)}<option value="0">All</option></Select></Field>
        </div>
        <div className="overflow-x-auto">
          <Table>
            <THead><tr><TH>Truck No</TH><TH>Kind</TH><TH>Transporter / Owner</TH><TH>Capacity (MT)</TH><TH>Papers valid up to</TH><TH className="sticky right-0 bg-card text-right">Action</TH></tr></THead>
            <tbody>
              {list.length === 0 ? <TR><TD colSpan={6} className="text-muted-foreground">No active truck of this branch{search ? " matches" : ""}. Add one in H&amp;T masters, Vehicles.</TD></TR>
                : list.slice(page * per, page * per + per).map((t) => {
                  const papers = [t.insuranceUpto && `Insurance ${dmy(t.insuranceUpto)}`, t.fitnessUpto && `Fitness ${dmy(t.fitnessUpto)}`, t.permitUpto && `Permit ${dmy(t.permitUpto)}`].filter(Boolean).join(", ");
                  return (
                    <TR key={t.id} data-truck-row={t.vehicleNo} aria-selected={t.id === value}><TD>{t.vehicleNo}</TD><TD>{KIND_TRUCK[t.kind] ?? t.kind}</TD><TD>{t.transporter ?? t.owner ?? t.party ?? ""}</TD>
                      <TD className="tabular-nums">{t.capacity ?? ""}</TD><TD>{papers}</TD>
                      <TD className="sticky right-0 bg-card text-right"><Button size="sm" onClick={() => { onChange(t.id); setTyped(null); setOpen(false); }}>Select</Button></TD></TR>
                  );
                })}
            </tbody>
          </Table>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2 text-sm">
          <span className="text-muted-foreground">Showing {from} to {to} of {list.length}</span>
          <Button size="sm" variant="outline" disabled={page === 0} onClick={() => setPage(page - 1)}>Previous</Button>
          <span>Page {page + 1} of {pages}</span>
          <Button size="sm" variant="outline" disabled={page + 1 >= pages} onClick={() => setPage(page + 1)}>Next</Button>
        </div>
      </NestedDialog>
    </Field>
  );
}

// ---------- Delivery Challan: View and Edit Wagon Match ----------

type MatchRow = { wagonId: string; quantity: string };

/** Edit Wagon Match: Load Qty on each wagon of the product; other active challans' matches come off
 * what is left, this challan's own earlier match is given back. Kept in the draft until Add/Update. */
function MatchEditor({ open, onClose, job: j, productId, challanId, quantity, rows, setRows }: {
  open: boolean; onClose: () => void; job: Job; productId: string; challanId: string; quantity: string; rows: MatchRow[]; setRows: (r: MatchRow[]) => void;
}) {
  const prior = (j.rack?.challans ?? []).find((c) => c.id === challanId && c.status === "active");
  const ownBefore = (wagonId: string) => n3(prior?.wagons.find((w) => w.wagonId === wagonId)?.quantity);
  const wagons = (j.rack?.wagonEntries ?? []).filter((w) => w.productId === productId);
  const load = (id: string) => rows.find((r) => r.wagonId === id)?.quantity ?? "0.000";
  const setLoad = (id: string, v: string) => {
    // Keeps what is typed (an emptied box stays empty); zero lines are dropped when the challan saves.
    setRows(rows.some((r) => r.wagonId === id) ? rows.map((r) => (r.wagonId === id ? { ...r, quantity: v } : r)) : [...rows, { wagonId: id, quantity: v }]);
  };
  const matched = rows.reduce((a, r) => a + n3(r.quantity), 0);
  const unit = unitOf(j, productId);
  return (
    <NestedDialog open={open} onClose={onClose} wide title="Edit Wagon Match" head={<><span>Challan Qty: {fmt3(n3(quantity))} {unit}</span><span>Matched Qty: {fmt3(matched)} {unit}</span>
      <span>Unmatched Qty: {fmt3(n3(quantity) - matched)} {unit}</span></>}>
      <div className="overflow-x-auto">
        <Table>
          <THead><tr><TH>SNO</TH><TH>Wagon No</TH><TH>Product</TH><TH>Qty ({unit})</TH><TH>Qty (A. Unit, MT)</TH><TH>Shortage</TH><TH>Excess</TH><TH>Total</TH><TH>Direct</TH><TH>Indirect</TH><TH>Labour Method</TH><TH>Load Qty</TH><TH>Remaining Wagon Qty</TH></tr></THead>
          <tbody>
            {wagons.length === 0 ? <TR><TD colSpan={13} className="text-muted-foreground">No wagon of this product is entered yet.</TD></TR> : wagons.map((w, i) => {
              const others = n3(w.matched) - ownBefore(w.id);
              const remaining = n3(w.total) - others - n3(load(w.id));
              return (
                <TR key={w.id} data-match-row={w.wagonNo}><TD>{i + 1}</TD><TD>{w.wagonNo}</TD><TD>{w.product}</TD><TD className="tabular-nums">{dash(w.quantity)}</TD><TD className="tabular-nums">{dash(w.altQuantity)}</TD>
                  <TD className="tabular-nums">{dash(w.shortage)}</TD><TD className="tabular-nums">{dash(w.excess)}</TD><TD className="tabular-nums">{dash(w.total)}</TD><TD className="tabular-nums">{dash(w.direct)}</TD>
                  <TD className="tabular-nums">{dash(w.indirect)}</TD><TD>{w.gang ?? ""}</TD>
                  <TD><Num aria-label={`Load qty from ${w.wagonNo}`} className="w-28" value={load(w.id)} onChange={(e) => setLoad(w.id, e.target.value)} /></TD>
                  <TD className={`tabular-nums ${remaining < 0 ? "text-destructive" : ""}`} data-remaining-qty>{fmt3(remaining)}</TD></TR>
              );
            })}
          </tbody>
        </Table>
      </div>
      {matched > n3(quantity) && <p className="text-sm text-destructive">The wagons are matched for more than the challan&apos;s quantity.</p>}
      <p className="text-xs text-muted-foreground">Saved with the challan when you press Add or Update. A challan matched short or over keeps the rack from closing.</p>
    </NestedDialog>
  );
}

/** View Wagon Match: a saved challan's wagon allocations, read only; it does not touch the entry form. */
function MatchViewer({ challan, job: j, onClose }: { challan: Challan | null; job: Job; onClose: () => void }) {
  const wagons = j.rack?.wagonEntries ?? [];
  const unit = unitOf(j, challan?.productId);
  const total = (challan?.wagons ?? []).reduce((a, m) => a + n3(m.quantity), 0);
  return (
    <NestedDialog open={!!challan} onClose={onClose} wide title="View Wagon Match" head={challan ? <><span>{challan.challanNo}</span><span>Challan Qty: {fmt3(n3(challan.quantity))} {unit}</span></> : null}>
      <div className="overflow-x-auto">
        <Table>
          <THead><tr><TH>SNO</TH><TH>Wagon No</TH><TH>Product</TH><TH>Qty ({unit})</TH><TH>Qty (A. Unit, MT)</TH><TH>Shortage</TH><TH>Excess</TH><TH>Total</TH><TH>Direct</TH><TH>Indirect</TH><TH>Labour Method</TH><TH>Load Qty</TH></tr></THead>
          <tbody>
            {(challan?.wagons ?? []).length === 0 ? <TR><TD colSpan={12} className="text-muted-foreground">This challan has no wagon match.</TD></TR> : challan!.wagons.map((m, i) => {
              const w = wagons.find((x) => x.id === m.wagonId);
              return (
                <TR key={m.wagonId} data-view-match-row={m.wagonNo}><TD>{i + 1}</TD><TD>{m.wagonNo}</TD><TD>{w?.product ?? ""}</TD><TD className="tabular-nums">{dash(w?.quantity)}</TD><TD className="tabular-nums">{dash(w?.altQuantity)}</TD>
                  <TD className="tabular-nums">{dash(w?.shortage)}</TD><TD className="tabular-nums">{dash(w?.excess)}</TD><TD className="tabular-nums">{dash(w?.total)}</TD><TD className="tabular-nums">{dash(w?.direct)}</TD>
                  <TD className="tabular-nums">{dash(w?.indirect)}</TD><TD>{w?.gang ?? ""}</TD><TD className="tabular-nums">{fmt3(n3(m.quantity))}</TD></TR>
              );
            })}
            <TR className="font-medium"><TD colSpan={11}>Total Load</TD><TD className="tabular-nums" data-total-load>{fmt3(total)} {unit}</TD></TR>
          </tbody>
        </Table>
      </div>
    </NestedDialog>
  );
}

// ---------- Delivery Challan ----------

type ChallanForm = {
  id: string; version: number; manualNo: string; productId: string; quantity: string; registered: "" | "yes" | "no"; vehicleId: string; truckNo: string; transporterId: string; warehouseId: string; godownId: string;
  shortage: string; excess: string; gangId: string; remarks: string; whPartyId: string; consigneeId: string; consignorId: string; wagons: MatchRow[];
};
const blankChallan = (): ChallanForm => ({ id: "", version: 0, manualNo: "", productId: "", quantity: "0.000", registered: "yes", vehicleId: "", truckNo: "", transporterId: "", warehouseId: "", godownId: "",
  shortage: "0.000", excess: "0.000", gangId: "", remarks: "", whPartyId: "", consigneeId: "", consignorId: "", wagons: [] });

function ChallanPopup({ job: j, setup: d, edit }: { job: Job; setup?: Setup; edit: boolean }) {
  const { companyId } = useCompany();
  const { call, refresh } = useRackCall();
  const key = useDraftKey();
  const partiesQ = useHandling<{ parties: Party[]; contactsShown?: boolean }>("parties");
  const parties = partiesQ.data?.parties ?? [];
  const contactsShown = partiesQ.data?.contactsShown ?? false;
  const [tab, setTab] = useState<"local" | "rack">("local");
  const dr = useDraft<ChallanForm>(blankChallan());
  const { f } = dr;
  const [matching, setMatching] = useState(false);
  const [viewing, setViewing] = useState<Challan | null>(null);
  const all = j.rack?.challans ?? [];
  const allocations = j.rack?.allocations ?? [];
  const wagons = j.rack?.wagonEntries ?? [];
  const self = all.find((c) => c.id === f.id && c.status === "active");
  // Choices come from this rack's Distribution: its transporters and warehouses for the product, and the
  // godowns of that Transfer split with room left (this challan's own earlier quantity given back).
  const fits = (a: Allocation) => (!f.productId || a.productId === f.productId);
  const transporters = seen(allocations.filter(fits), (a) => [a.transporterId, a.transporter]);
  const warehouses = seen(allocations.filter((a) => fits(a) && (!f.transporterId || a.transporterId === f.transporterId)), (a) => [a.warehouseId, a.warehouse]);
  const roomOf = (a: Allocation) => n3(a.allocated) - n3(a.moved) + (self && self.productId === a.productId && self.transporterId === a.transporterId && self.warehouseId === a.warehouseId && self.godownId === a.godownId ? n3(self.quantity) : 0);
  const godowns = f.productId && f.transporterId && f.warehouseId
    ? allocations.filter((a) => a.productId === f.productId && a.transporterId === f.transporterId && a.warehouseId === f.warehouseId && (roomOf(a) > 0 || a.godownId === f.godownId)) : [];
  const slot = godowns.find((a) => a.godownId === f.godownId);
  const netBy: Record<string, number> = {};
  for (const w of wagons) if (w.productId) netBy[w.productId] = (netBy[w.productId] ?? 0) + n3(w.total);
  const movedBy = (p: string) => all.filter((c) => c.status === "active" && c.productId === p && c.id !== f.id).reduce((a, c) => a + n3(c.quantity), 0);
  const productRoom = f.productId ? (netBy[f.productId] ?? 0) - movedBy(f.productId) : 0;
  const max = f.productId ? Math.max(0, Math.min(productRoom, slot ? roomOf(slot) : productRoom)) : 0;
  // A change that leaves a dependent choice invalid clears it.
  const setF = (n: ChallanForm) => {
    const okT = allocations.some((a) => (!n.productId || a.productId === n.productId) && a.transporterId === n.transporterId);
    if (!okT) n = { ...n, transporterId: "" };
    const okW = allocations.some((a) => (!n.productId || a.productId === n.productId) && (!n.transporterId || a.transporterId === n.transporterId) && a.warehouseId === n.warehouseId);
    if (!okW) n = { ...n, warehouseId: "" };
    if (n.godownId && !allocations.some((a) => a.productId === n.productId && a.transporterId === n.transporterId && a.warehouseId === n.warehouseId && a.godownId === n.godownId)) n = { ...n, godownId: "" };
    if (n.productId !== f.productId) n = { ...n, wagons: [] };
    dr.setF(n);
  };
  const nextNo = (mv: "local" | "rack") => {
    const pre = mv === "local" ? "LMV" : "RMV";
    const n = Math.max(0, ...all.filter((c) => c.challanNo.startsWith(pre)).map((c) => Number(c.challanNo.slice(3)))) + 1;
    return `${pre}${String(n).padStart(2, "0")}`;
  };
  const save = useMutation({
    mutationFn: () => call(f.id ? `jobs/${j.id}/challans/${f.id}` : `jobs/${j.id}/challans`, f.id ? "PUT" : "POST",
      { ...f, movement: tab, vehicleId: f.registered === "yes" ? f.vehicleId : "", truckNo: f.registered === "no" ? f.truckNo : "", wagons: f.wagons.filter((w) => n3(w.quantity) > 0) }, key.headers),
    onSuccess: () => { dr.reset(); key.reset(); refresh(); }, onError: (e) => toast.error(errorMessage(e)),
  });
  const act = useMutation({ mutationFn: ({ id, path }: { id: string; path: string }) => call(`jobs/${j.id}/challans/${id}${path}`, "POST"),
    onSuccess: refresh, onError: (e) => toast.error(errorMessage(e)) });
  const fe = fieldErrors(save.error);
  // The rack branch's active trucks; an edited challan keeps its own saved truck even if since closed.
  const vehicles = (d?.vehicles ?? []).filter((v) => v.active || (!!self && v.id === self.vehicleId));
  // Switching Registered Vehicle clears the other mode's input; switching back to the mode a challan was saved
  // with brings its saved truck back.
  const setRegistered = (m: ChallanForm["registered"]) => {
    const saved = self ? fromChallan(self) : null;
    setF({ ...f, registered: m, vehicleId: saved && saved.registered === m ? saved.vehicleId : "", truckNo: saved && saved.registered === m ? saved.truckNo : "" });
  };
  const gangs = (d?.gangs ?? []).filter((g) => g.active || g.id === f.gangId);
  const rows = all.filter((c) => c.movement === tab);
  const rack = tab === "rack";
  const unit = rackUnit(j) || "Unit";
  const lt = useListTools(rows, [
    { key: "product", label: "Product", all: "All Products", options: seen(rows, (r) => [r.productId, r.product]) },
    { key: "tr", label: "Transporter", all: "All Transporters", options: seen(rows, (r) => [r.transporterId, r.transporter]) },
    { key: "wh", label: "Warehouse", all: "All Warehouses", options: seen(rows, (r) => [r.warehouseId, r.warehouse]) },
    { key: "gd", label: "Godown", all: "All Godowns", options: seen(rows, (r) => [r.godownId, r.godown]) },
    { key: "gang", label: "Labour Method", all: "All Methods", options: seen(rows, (r) => [r.gangId, r.gang]) },
  ], (r, k, v) => (k === "product" ? r.productId === v : k === "tr" ? r.transporterId === v : k === "wh" ? r.warehouseId === v : k === "gd" ? r.godownId === v : r.gangId === v),
  (r) => [r.challanNo, r.manualNo, r.product, r.truckNo, r.transporter, r.warehouse, r.godown, r.gang, r.whParty, r.consignee, r.consignor, r.remarks].join(" "));
  const active = lt.shown.filter((r) => r.status === "active");
  const sum = (k: "quantity" | "altQuantity" | "shortage" | "excess" | "total") => fmt3(active.reduce((a, r) => a + n3(r[k]), 0));
  const cols = (withParties: boolean) => ["SNO", "Movement", "Delivery No.", "Manual No.", "Product Name", `Qty (${unit})`, "Qty (MT)", "Vehicle No.", "Transporter", "Warehouse", "Godown", "Shortage", "Excess", "Total Qty",
    "Labour Method", ...(withParties ? ["Warehousing Party", "Consignee Name", "Consignor Name"] : []), "Matched", "Remarks", "Status"];
  const cells = (withParties: boolean) => (r: Challan, i: number) => [i + 1, r.movement === "local" ? "Local Movement" : "Rack Movement", r.challanNo, r.manualNo, r.product, r.quantity, r.altQuantity, r.truckNo, r.transporter,
    r.warehouse, r.godown, r.shortage, r.excess, r.total, r.gang, ...(withParties ? [r.whParty, r.consignee, r.consignor] : []), r.matched, r.remarks, r.status === "active" ? "Active" : "Cancelled"];
  const sel = (id: string, label: string, ph: string, value: string, set: (v: string) => void, opts: { value: string; label: string }[], err?: string, disabled = false, empty?: string) => (
    <Field label={label} htmlFor={id} error={err}><Select id={id} value={value} disabled={disabled} onChange={(e) => set(e.target.value)}>
      <option value="">{disabled ? ph : opts.length ? ph : empty ?? ph}</option>{opts.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}</Select></Field>
  );
  const switchTab = (k: "local" | "rack") => { if (!dr.dirty || confirmDiscard()) { setTab(k); dr.reset(); } };
  const matchWhy = !f.productId ? "Select the product." : !(n3(f.quantity) > 0) ? "Give a quantity above 0." : undefined;
  const why = matchWhy ?? (!f.transporterId ? "Select the transporter." : !f.warehouseId ? "Select the warehouse." : !f.godownId ? "Select the godown." : n3(f.quantity) > max + 1e-9 ? `At most ${fmt3(max)} ${unitOf(j, f.productId)} can move here.`
    : f.registered === "" ? "Choose whether the vehicle is registered." : f.registered === "yes" && !f.vehicleId ? "Select the truck." : f.registered === "no" && !f.truckNo.trim() ? "Enter the vehicle no."
    : rack && (!f.whPartyId || !f.consigneeId || !f.consignorId) ? "Select the three parties." : undefined);
  const t = j.rack?.totals;
  return (
    <div className="space-y-3">
      <div className="flex gap-1 border-b" role="tablist" aria-label="Movement">
        {([["local", "Local Movement"], ["rack", "Rack Movement"]] as const).map(([k, label]) => (
          <button key={k} type="button" role="tab" aria-selected={tab === k} className={`rounded-t-md px-4 py-2 text-sm ${tab === k ? "border border-b-card bg-card font-medium" : "text-muted-foreground"}`}
            onClick={() => switchTab(k)}>{label}</button>
        ))}
      </div>
      {edit && (
        <div className="grid items-start gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {rack && (<>
            <PartyPick id="ch-wh-party" role="warehousing" value={f.whPartyId} onChange={(v) => setF({ ...f, whPartyId: v })} parties={parties} error={fe.whPartyId} contactsShown={contactsShown} />
            <PartyPick id="ch-consignee" role="consignee" value={f.consigneeId} onChange={(v) => setF({ ...f, consigneeId: v })} parties={parties} error={fe.consigneeId} contactsShown={contactsShown} />
            <PartyPick id="ch-consignor" role="consignor" value={f.consignorId} onChange={(v) => setF({ ...f, consignorId: v })} parties={parties} error={fe.consignorId} contactsShown={contactsShown} />
            <div className="hidden lg:block" />
          </>)}
          <Field label="Delivery CH. No." htmlFor="ch-no"><Input id="ch-no" value={f.id ? all.find((c) => c.id === f.id)?.challanNo ?? "" : nextNo(tab)} disabled readOnly /></Field>
          <Field label="Manual Challan No." htmlFor="ch-manualNo" error={fe.manualNo}><Input id="ch-manualNo" placeholder={f.id ? "" : nextNo(tab)} value={f.manualNo} onChange={(e) => setF({ ...f, manualNo: e.target.value })} /></Field>
          {sel("ch-productId", "Product", "Select Product", f.productId, (v) => setF({ ...f, productId: v }), productOptions(j, false, netBy), fe.productId)}
          <Field label={`Quantity (${unitOf(j, f.productId) || "Unit"})`} htmlFor="ch-quantity" error={fe.quantity}>
            <Num id="ch-quantity" value={f.quantity} onChange={(e) => setF({ ...f, quantity: e.target.value })} aria-describedby="ch-max" />
            <span id="ch-max" className="mt-1 block text-xs text-muted-foreground" data-max>{f.productId ? `Max ${fmt3(max)} ${unitOf(j, f.productId)}` : "Max shows after the product"}</span>
          </Field>
          <Field label="Quantity (A. Unit, MT)" htmlFor="ch-alt"><Input id="ch-alt" className="tabular-nums" value={altOf(j, f.productId, f.quantity)} disabled readOnly /></Field>
          <Field label="Registered Vehicle" htmlFor="ch-reg">
            <Select id="ch-reg" value={f.registered} onChange={(e) => setRegistered(e.target.value as ChallanForm["registered"])}><option value="">Select</option><option value="yes">Yes</option><option value="no">No</option></Select>
          </Field>
          {f.registered === "no"
            ? <Field label="Vehicle No / Truck Code" htmlFor="ch-truckNo" error={fe.truckNo}><Input id="ch-truckNo" placeholder="Enter Vehicle No / Truck Code" value={f.truckNo} onChange={(e) => setF({ ...f, truckNo: e.target.value.toUpperCase() })} /></Field>
            : f.registered === "yes"
              ? <TruckPick key={f.id || "new"} id="ch-vehicleId" value={f.vehicleId} trucks={vehicles} onChange={(v) => setF({ ...f, vehicleId: v })} error={fe.vehicleId ?? fe.truckNo} />
              : sel("ch-vehicleId", "Vehicle No / Truck Code", "Choose Registered Vehicle first", "", () => {}, [], fe.vehicleId ?? fe.truckNo, true)}
          {sel("ch-transporterId", "Transporter Name", "Select Transporter", f.transporterId, (v) => setF({ ...f, transporterId: v }), transporters, fe.transporterId, false, "No Distribution on this rack yet")}
          {sel("ch-warehouseId", "Warehouse Name", "Select Warehouse", f.warehouseId, (v) => setF({ ...f, warehouseId: v }), warehouses, fe.warehouseId)}
          {sel("ch-godownId", "Godown Name", f.transporterId && f.warehouseId ? (f.productId ? "Select Godown" : "Select the product first") : "Select Transporter and Warehouse First", f.godownId, (v) => setF({ ...f, godownId: v }),
            godowns.map((a) => ({ value: a.godownId, label: `${a.godown} (left ${fmt3(roomOf(a))})` })), fe.godownId, !f.transporterId || !f.warehouseId || !f.productId, "No results found: no godown of this split has room left")}
          <Field label="Shortage" htmlFor="ch-shortage" error={fe.shortage}><Num id="ch-shortage" value={f.shortage} onChange={(e) => setF({ ...f, shortage: e.target.value })} /></Field>
          <Field label="Excess" htmlFor="ch-excess" error={fe.excess}><Num id="ch-excess" value={f.excess} onChange={(e) => setF({ ...f, excess: e.target.value })} /></Field>
          <Field label="Total Quantity" htmlFor="ch-total"><Input id="ch-total" className="tabular-nums" value={totalOf(f.quantity, f.shortage, f.excess)} disabled readOnly /></Field>
          {sel("ch-gangId", "Unloading Labour Method", "Select Labour Method", f.gangId, (v) => setF({ ...f, gangId: v }), gangs.map((g) => ({ value: g.id, label: `${g.name} (${g.gangType})` })), fe.gangId)}
          <Field label="Wagon Match" htmlFor="ch-match" error={fe.wagons ?? Object.entries(fe).find(([k]) => k.startsWith("wagons."))?.[1]}>
            <Button id="ch-match" size="sm" variant="outline" disabled={!!matchWhy} title={matchWhy} onClick={() => setMatching(true)}>
              Wagon Match{f.wagons.some((w) => n3(w.quantity) > 0) ? ` (${fmt3(f.wagons.reduce((a, w) => a + n3(w.quantity), 0))})` : ""}</Button>
          </Field>
          <Field label="Remarks" htmlFor="ch-remarks" error={fe.remarks}><Input id="ch-remarks" placeholder="Enter Remarks" value={f.remarks} onChange={(e) => setF({ ...f, remarks: e.target.value })} /></Field>
          <EntryActions className="pt-5 lg:col-span-2" editing={dr.editing} onClear={dr.clear} onCancel={() => dr.load(blankChallan())} onSave={() => save.mutate()} saving={save.isPending} why={why} />
        </div>
      )}
      <MatchEditor open={matching} onClose={() => setMatching(false)} job={j} productId={f.productId} challanId={f.id} quantity={f.quantity} rows={f.wagons} setRows={(w) => setF({ ...f, wagons: w })} />
      <MatchViewer challan={viewing} job={j} onClose={() => setViewing(null)} />
      {lt.bar(`delivery-challan-${tab}`, cols(rack), cells(rack),
        <Button size="sm" variant="destructive" title="Excel workbook of Local and Rack Movement together"
          onClick={() => downloadFile(`/c/${companyId}/handling/jobs/${j.id}/challans/export?format=xlsx`, j.branchId).catch((e) => toast.error(errorMessage(e)))}>Export Local + Rack</Button>)}
      <div className="overflow-x-auto">
        <Table>
          <THead><tr><TH>SNO</TH><TH>Delivery No.</TH><TH>Manual No.</TH><TH>Product Name</TH><TH>Qty ({unit})</TH><TH>Qty (A. Unit, MT)</TH><TH>Vehicle No.</TH><TH>Transporter</TH><TH>Warehouse</TH><TH>Godown</TH>
            <TH>Shortage</TH><TH>Excess</TH><TH>Total Qty</TH><TH>Labour Method</TH>{rack && <><TH>Warehousing Party</TH><TH>Consignee Name</TH><TH>Consignor Name</TH></>}<TH>Matched</TH><TH>Remarks</TH>{edit && <TH className="sticky right-0 bg-card text-right">Action</TH>}</tr></THead>
          <tbody>
            {lt.shown.length === 0 ? <TR><TD colSpan={rack ? 20 : 17} className="text-muted-foreground">No challan yet.</TD></TR> : lt.shown.map((r, i) => (
              <TR key={r.id} data-challan={r.challanNo} className={r.status === "cancelled" ? "bg-warning/15" : editRow(f.id === r.id)} aria-selected={f.id === r.id}>
                <TD>{i + 1}</TD><TD>{r.challanNo}</TD><TD>{r.manualNo}</TD><TD>{r.product}</TD><TD className="tabular-nums">{fmt3(n3(r.quantity))}</TD><TD className="tabular-nums">{dash(r.altQuantity)}</TD><TD>{r.truckNo}</TD>
                <TD>{r.transporter}</TD><TD>{r.warehouse}</TD><TD>{r.godown}</TD><TD className="tabular-nums">{dash(r.shortage)}</TD><TD className="tabular-nums">{dash(r.excess)}</TD><TD className="tabular-nums">{fmt3(n3(r.total))}</TD>
                <TD>{r.gang ?? ""}</TD>{rack && <><TD>{r.whParty ?? ""}</TD><TD>{r.consignee ?? ""}</TD><TD>{r.consignor ?? ""}</TD></>}
                <TD className={`tabular-nums ${r.status === "active" && r.matched !== r.quantity ? "text-destructive" : ""}`}>{fmt3(n3(r.matched))}</TD>
                <TD>{r.status === "cancelled" ? <Badge tone="outline">Cancelled</Badge> : null} {r.remarks ?? ""}</TD>
                {edit && <TD className="sticky right-0 bg-card"><RowActions editing={f.id === r.id} extra={<>
                  <Button size="icon-sm" variant="ghost" aria-label={`View Wagon Match of ${r.challanNo}`} title="View Wagon Match" onClick={() => setViewing(r)}><ArrowUpRight /></Button>
                  {r.status === "active"
                    ? <Button size="sm" variant="destructive" aria-label={`Cancel ${r.challanNo}`} onClick={() => { if (window.confirm(`Cancel challan ${r.challanNo}? It stays in the register under its number and counts for nothing.`)) act.mutate({ id: r.id, path: "/cancel" }); }}>Cancel</Button>
                    : <Button size="sm" aria-label={`Activate ${r.challanNo}`} onClick={() => act.mutate({ id: r.id, path: "/activate" })}>Activate</Button>}
                </>} onEdit={r.status === "active" ? () => dr.load(fromChallan(r)) : undefined} /></TD>}
              </TR>
            ))}
            {active.length > 0 && <TR className="font-medium" data-challan-total><TD /><TD /><TD /><TD>{rack ? "Rack Movement" : "Local Movement"} Total</TD><TD className="tabular-nums">{sum("quantity")}</TD><TD className="tabular-nums">{sum("altQuantity")}</TD><TD /><TD /><TD /><TD />
              <TD className="tabular-nums">{sum("shortage")}</TD><TD className="tabular-nums">{sum("excess")}</TD><TD className="tabular-nums">{sum("total")}</TD><TD />{rack && <><TD /><TD /><TD /></>}<TD /><TD />{edit && <TD />}</TR>}
          </tbody>
        </Table>
      </div>
      <QtyTiles unit={rackUnit(j)} tiles={["Net Qty Available for Movement", t?.handledNet ?? "0", "Moved Qty (Local + Rack)", t?.moved ?? "0", "Remaining to Move"]}
        note={`Net Qty is the quantity handled so far in Wagon Entry (${fmt3(n3(t?.handled))} ${rackUnit(j)}) less shortage plus excess. Moved Qty counts active Local + Rack Movement challans; received at destination ${fmt3(n3(t?.movedNet))} ${rackUnit(j)}. A cancelled challan keeps its number in the list and counts for nothing.`} />
    </div>
  );
}

function fromChallan(r: Challan): ChallanForm {
  return { id: r.id, version: r.version, manualNo: r.manualNo, productId: r.productId, quantity: fmt3n(r.quantity), registered: r.vehicleId ? "yes" : "no", vehicleId: r.vehicleId ?? "",
    truckNo: r.vehicleId ? "" : r.truckNo, transporterId: r.transporterId, warehouseId: r.warehouseId, godownId: r.godownId, shortage: fmt3n(r.shortage), excess: fmt3n(r.excess),
    gangId: r.gangId ?? "", remarks: r.remarks ?? "", whPartyId: r.whPartyId ?? "", consigneeId: r.consigneeId ?? "", consignorId: r.consignorId ?? "",
    wagons: r.wagons.map((w) => ({ wagonId: w.wagonId, quantity: fmt3n(w.quantity) })) };
}

// Demurrage and wharfage paid to the railway for a rake, at the circular's rate: a bill to the railway's ledger.
function RailwayCharges({ jobId, job: j }: { jobId: string; job: Job }) {
  const { perms } = useCompany();
  const { call, refresh } = useHandlingCall();
  return (
    <Card className="overflow-x-auto p-3" id="railway-charges">
      <h2 className="mb-2 font-medium">Railway charges paid</h2>
      <p className="mb-2 text-xs text-muted-foreground">Demurrage and wharfage as the railway&apos;s circular sets them. Each entry is a bill to the railway&apos;s ledger; it is not billed to the vendor.</p>
      {j.railwayFreeHours != null && <p className="mb-2 text-sm" data-railway-hint>Railway free time here: {j.railwayFreeHours} hours. {j.railwayOverHours ? `This rake stayed ${j.railwayOverHours} hours past it, on ${j.wagons.length} wagons.` : j.releasedAt ? "This rake was released within it." : "Enter the release time to see the hours past it."}</p>}
      <Table>
        <THead><tr><TH>Date</TH><TH>Charge</TH><TH>Wagons/units</TH><TH>Period</TH><TH>Rate ₹</TH><TH>Amount ₹</TH><TH>Circular</TH><TH>Railway receipt</TH><TH>Bill</TH><TH /></tr></THead>
        <tbody>{j.railwayCharges.length === 0 ? <TR><TD colSpan={10} className="text-muted-foreground">No railway charge entered.</TD></TR> : j.railwayCharges.map((r) => (
          <TR key={r.id} data-railway={r.kind}><TD>{r.date.split("-").reverse().join("/")}</TD><TD>{RLY[r.kind]}</TD><TD className="tabular-nums">{r.units}</TD><TD className="tabular-nums">{r.period}</TD>
            <TD className="tabular-nums">{r.rate}</TD><TD className="tabular-nums">{r.amount}</TD><TD>{r.circular ?? "—"}</TD><TD>{r.receiptNo ?? "—"}</TD><TD>{r.purchaseBillNo ?? r.entryNo}{r.cancelReason ? " (cancelled)" : ""}</TD>
            <TD>{!r.cancelReason && can(perms, "handling.job", "APPROVE") && <CancelBill path={`railway-charges/${r.id}/cancel`} />}</TD></TR>
        ))}</tbody>
      </Table>
      {j.status !== "cancelled" && can(perms, "handling.job", "APPROVE") && <QuickForm id="rk-rly" button="Add railway charge" submit={(b) => call(`jobs/${jobId}/railway-charges`, "POST", b)} onDone={refresh} fields={[
        { name: "kind", label: "Charge", type: "select", options: [{ value: "demurrage", label: "Demurrage" }, { value: "wharfage", label: "Wharfage" }] },
        { name: "chargeDate", label: "Date", type: "date", initial: today() },
        { name: "units", label: "Wagons (demurrage) or tonnes (wharfage)", initial: j.railwayOverHours ? String(j.wagons.length) : "" },
        { name: "period", label: "Hours or days", initial: j.railwayOverHours ?? "1" },
        { name: "rate", label: "Rate ₹ (circular)" }, { name: "circular", label: "Circular no" }, { name: "receiptNo", label: "Railway receipt no" },
      ]} />}
    </Card>
  );
}

// Cancels one expense bill (reversed on today's date), with a reason asked in a prompt.
function CancelBill({ path, done = "Bill cancelled and reversed." }: { path: string; done?: string }) {
  const { call, refresh } = useHandlingCall();
  const cancel = useMutation({
    mutationFn: (reason: string) => call<{ ewayNote?: string } | undefined>(path, "POST", { reason }),
    onSuccess: (r) => { toast.success(done); if (r?.ewayNote) toast.info(r.ewayNote, { duration: 15000 }); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return <Button size="sm" variant="ghost" loading={cancel.isPending} onClick={() => { const r = window.prompt("Why cancel it?"); if (r) cancel.mutate(r); }}>Cancel</Button>;
}

// Other services done for the vendor on the rake (stitching, tarpaulin, weighment), billed with it.
function ExtraServices({ jobId, job: j, edit }: { jobId: string; job: Job; edit: boolean }) {
  const { call, refresh } = useHandlingCall();
  const setup = useHandling<Setup>(`setup?branch=${j.branchId}`, edit);
  const extras = j.extras ?? [];
  if (!edit && extras.length === 0) return null;
  return (
    <Card className="overflow-x-auto p-3" id="extra-services">
      <h2 className="mb-2 font-medium">Other services for the vendor</h2>
      <Table>
        <THead><tr><TH>Service</TH><TH>Quantity</TH><TH>Note</TH><TH /></tr></THead>
        <tbody>{extras.length === 0 ? <TR><TD colSpan={4} className="text-muted-foreground">None.</TD></TR> : extras.map((x) => (
          <TR key={x.id} data-extra={x.service}><TD>{x.service}</TD><TD className="tabular-nums">{x.quantity}</TD><TD>{x.note ?? "—"}</TD>
            <TD>{edit && <Button size="sm" variant="ghost" onClick={() => call(`jobs/${jobId}/extras/${x.id}`, "DELETE").then(refresh, (e) => toast.error(errorMessage(e)))}>Remove</Button>}</TD></TR>
        ))}</tbody>
      </Table>
      {edit && <QuickForm id="rk-extra" button="Add service" submit={(b) => call(`jobs/${jobId}/extras`, "POST", b)} onDone={refresh} fields={[
        { name: "serviceId", label: "Service", type: "select", options: (setup.data?.services ?? []).filter((s) => s.active && s.kind === "other").map((s) => ({ value: s.id, label: s.name })) },
        { name: "quantity", label: "Quantity (as the contract bills it)" }, { name: "note", label: "Note" },
      ]} />}
    </Card>
  );
}

// Other costs of the rake (loader hire, tarpaulins, sweeping): each a bill to its party's ledger.
function OtherExpenses({ jobId, job: j }: { jobId: string; job: Job }) {
  const { perms } = useCompany();
  const { call, refresh } = useHandlingCall();
  const approve = j.status !== "cancelled" && can(perms, "handling.job", "APPROVE");
  const setup = useHandling<Setup>(`setup?branch=${j.branchId}`, approve);
  const list = j.otherExpenses ?? [];
  return (
    <Card className="overflow-x-auto p-3" id="other-expenses">
      <h2 className="mb-2 font-medium">Other costs of the rake</h2>
      <p className="mb-2 text-xs text-muted-foreground">Loader or JCB hire, tarpaulins, sweeping, watch and ward. Each is a bill to the party&apos;s ledger, paid in Finance. Our own trucks&apos; trip costs (diesel, driver, toll, repair) name the trip and show under Own trucks in Rake Profit.</p>
      <Table>
        <THead><tr><TH>Date</TH><TH>Party</TH><TH>For</TH><TH>Own-truck trip</TH><TH>Qty</TH><TH>Rate ₹</TH><TH>Amount ₹</TH><TH>Bill</TH><TH /></tr></THead>
        <tbody>{list.length === 0 ? <TR><TD colSpan={9} className="text-muted-foreground">None.</TD></TR> : list.map((x) => (
          <TR key={x.id} data-expense={x.entryNo}><TD>{dmy(x.date)}</TD><TD>{x.party}</TD><TD>{x.description}</TD>
            <TD>{x.costKind ? `${TRIP_COST[x.costKind] ?? x.costKind} · ${j.loads.find((l) => l.id === x.loadId)?.truckNo ?? ""}` : "—"}</TD><TD className="tabular-nums">{x.quantity}</TD><TD className="tabular-nums">{x.rate}</TD>
            <TD className="tabular-nums">{x.amount}</TD><TD>{x.purchaseBillNo ?? x.entryNo}{x.cancelReason ? " (cancelled)" : ""}</TD>
            <TD>{!x.cancelReason && approve && <CancelBill path={`other-expenses/${x.id}/cancel`} />}</TD></TR>
        ))}</tbody>
      </Table>
      {approve && <QuickForm id="rk-oth" button="Add cost" submit={(b) => call(`jobs/${jobId}/other-expenses`, "POST", b)} onDone={refresh} fields={[
        { name: "supplierId", label: "Party", type: "select", options: (setup.data?.suppliers ?? []).map((x) => ({ value: x.id, label: x.name })) },
        { name: "itemId", label: "Expense item", type: "select", options: (setup.data?.serviceItems ?? []).map((x) => ({ value: x.id, label: x.name })) },
        { name: "expenseDate", label: "Date", type: "date", initial: today() }, { name: "description", label: "For" },
        { name: "quantity", label: "Quantity" }, { name: "rate", label: "Rate ₹" }, { name: "partyRef", label: "Party's bill no" },
        { name: "loadId", label: "Own-truck trip (for a trip cost)", type: "select", options: j.loads.filter((l) => setup.data?.vehicles.find((v) => v.id === l.vehicleId)?.kind === "own").map((l) => ({ value: l.id, label: `${dmy(l.date)} · ${l.truckNo} · ${l.quantity} MT to ${l.to}` })) },
        { name: "costKind", label: "Trip cost", type: "select", options: Object.entries(TRIP_COST).map(([value, label]) => ({ value, label })) },
      ]} />}
    </Card>
  );
}

function AddWagon({ jobId }: { jobId: string }) {
  const { call, refresh } = useHandlingCall();
  return <QuickForm id="aw" button="Add wagon" submit={(b) => call(`jobs/${jobId}/wagons`, "POST", b)} onDone={refresh} fields={[
    { name: "wagonNo", label: "Wagon no", upper: true }, { name: "goods", label: "Goods" }, { name: "rrQty", label: "RR MT" }, { name: "rrBags", label: "RR bags", type: "number", int: true },
  ]} />;
}

function AddUnload({ jobId, job }: { jobId: string; job: Job }) {
  const { call, refresh } = useHandlingCall();
  const setup = useHandling<Setup>(`setup?branch=${job.branchId}`);
  return <QuickForm id="au" button="Save unloading" submit={(b) => call(`jobs/${jobId}/unloads`, "POST", b)} onDone={refresh} fields={[
    { name: "wagonId", label: "Wagon", type: "select", options: job.wagons.map((w) => ({ value: w.id, label: `${w.wagonNo} · ${w.goods} (left ${w.balance})` })) },
    { name: "gangId", label: "Gang", type: "select", options: (setup.data?.gangs ?? []).filter((g) => g.active).map((g) => ({ value: g.id, label: `${g.code} · ${g.name} (${g.gangType})` })) },
    { name: "operation", label: "Work", type: "select", options: [{ value: "direct", label: "Direct: wagon to truck" }, { value: "indirect", label: "Indirect: dump on platform" }] },
    { name: "workDate", label: "Date", type: "date", initial: today() }, { name: "quantity", label: "MT" }, { name: "bags", label: "Bags", type: "number", int: true },
    { name: "damagedBags", label: "Torn, wet or burst bags", type: "number", int: true },
  ]} />;
}

function AddLoad({ jobId, job }: { jobId: string; job: Job }) {
  const { call, refresh } = useHandlingCall();
  const setup = useHandling<Setup>(`setup?branch=${job.branchId}`);
  const d = setup.data;
  const [f, setF] = useState({ loadDate: today(), goods: "", source: "wagon", quantity: "", bags: "", toKind: "godown", godownId: "", party: "", vehicleId: "", truckNo: "", distanceId: "", transport: true, challanNo: "",
    grossWt: "", tareWt: "", driver: "", ewayBillNo: "", goodsValue: "", consigneeGstin: "", ewayExempt: "", ewayExemptNote: "" });
  const save = useMutation({
    mutationFn: () => call(`jobs/${jobId}/loads`, "POST", { ...f, bags: f.bags ? Number(f.bags) : null }),
    onSuccess: () => { setF({ ...f, quantity: "", bags: "", challanNo: "", grossWt: "", tareWt: "", driver: "", ewayBillNo: "", goodsValue: "", ewayExempt: "", ewayExemptNote: "" }); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  const routes = (d?.distances ?? []).filter((x) => x.active && x.fromSiteId === job.siteId && (f.toKind === "godown" ? x.toSiteId === f.godownId : x.toSiteId === null));
  return (
    <div className="mt-3 grid gap-2 border-t pt-3 sm:grid-cols-4">
      <Field label="Date" htmlFor="al-date" error={fe.loadDate}><Input id="al-date" type="date" value={f.loadDate} onChange={(e) => setF({ ...f, loadDate: e.target.value })} /></Field>
      <Field label="Goods" htmlFor="al-goods" error={fe.goods}>
        <Select id="al-goods" value={f.goods} onChange={(e) => setF({ ...f, goods: e.target.value })}>
          <option value="">Choose</option>{job.position.map((p) => <option key={p.goods} value={p.goods}>{p.goods}</option>)}
        </Select>
      </Field>
      <Field label="Loaded from" htmlFor="al-src" error={fe.source}>
        <Select id="al-src" value={f.source} onChange={(e) => setF({ ...f, source: e.target.value })}>
          <option value="wagon">Wagon (Direct)</option><option value="platform">Platform (Indirect)</option>
        </Select>
      </Field>
      <Field label="MT" htmlFor="al-qty" error={fe.quantity}><Input id="al-qty" value={f.quantity} onChange={(e) => setF({ ...f, quantity: e.target.value })} /></Field>
      <Field label="Bags" htmlFor="al-bags" error={fe.bags}><Input id="al-bags" type="number" value={f.bags} onChange={(e) => setF({ ...f, bags: e.target.value })} /></Field>
      <Field label="Goes to" htmlFor="al-to" error={fe.toKind}>
        <Select id="al-to" value={f.toKind} onChange={(e) => setF({ ...f, toKind: e.target.value, distanceId: "" })}>
          <option value="godown">Local warehouse or godown</option><option value="party">Vendor&apos;s party</option>
        </Select>
      </Field>
      {f.toKind === "godown" ? (
        <Field label="Warehouse or godown" htmlFor="al-gd" error={fe.godownId}>
          <Select id="al-gd" value={f.godownId} onChange={(e) => setF({ ...f, godownId: e.target.value, distanceId: "" })}>
            <option value="">Choose</option>{(d?.sites ?? []).filter((s) => s.kind !== "rake_point").map((s) => <option key={s.id} value={s.id}>{s.code} · {s.name}</option>)}
          </Select>
        </Field>
      ) : (
        <Field label="Party" htmlFor="al-party" error={fe.party}><Input id="al-party" value={f.party} onChange={(e) => setF({ ...f, party: e.target.value })} /></Field>
      )}
      <Field label="Our transport" htmlFor="al-tr">
        <Select id="al-tr" value={f.transport ? "yes" : "no"} onChange={(e) => setF({ ...f, transport: e.target.value === "yes" })}>
          <option value="yes">Yes, billed as transport</option><option value="no">No, vendor&apos;s own truck</option>
        </Select>
      </Field>
      {f.transport ? (<>
        <Field label="Vehicle" htmlFor="al-veh" error={fe.vehicleId}>
          <Select id="al-veh" value={f.vehicleId} onChange={(e) => setF({ ...f, vehicleId: e.target.value })}>
            <option value="">Choose</option>{(d?.vehicles ?? []).filter((v) => v.active).map((v) => <option key={v.id} value={v.id}>{v.vehicleNo}</option>)}
          </Select>
        </Field>
        <Field label="Route (Distance Master)" htmlFor="al-route" error={fe.distanceId}>
          <Select id="al-route" value={f.distanceId} onChange={(e) => setF({ ...f, distanceId: e.target.value })}>
            <option value="">Choose</option>{routes.map((x) => <option key={x.id} value={x.id}>{x.to} · {x.km} km</option>)}
          </Select>
        </Field>
      </>) : (
        <Field label="Truck no" htmlFor="al-truck" error={fe.truckNo}><Input id="al-truck" value={f.truckNo} onChange={(e) => setF({ ...f, truckNo: e.target.value.toUpperCase() })} /></Field>
      )}
      <Field label="Challan no (blank: next)" htmlFor="al-ch" error={fe.challanNo}><Input id="al-ch" value={f.challanNo} onChange={(e) => setF({ ...f, challanNo: e.target.value })} /></Field>
      <Field label="Gross weight (MT)" htmlFor="al-gross" error={fe.grossWt}><Input id="al-gross" value={f.grossWt} onChange={(e) => setF({ ...f, grossWt: e.target.value })} /></Field>
      <Field label="Tare weight (MT)" htmlFor="al-tare" error={fe.tareWt}><Input id="al-tare" value={f.tareWt} onChange={(e) => setF({ ...f, tareWt: e.target.value })} /></Field>
      <Field label="Driver" htmlFor="al-driver" error={fe.driver}><Input id="al-driver" value={f.driver} onChange={(e) => setF({ ...f, driver: e.target.value })} /></Field>
      <Field label="E-way bill no" htmlFor="al-eway" error={fe.ewayBillNo}><Input id="al-eway" value={f.ewayBillNo} onChange={(e) => setF({ ...f, ewayBillNo: e.target.value })} /></Field>
      <Field label="Goods value ₹ (vendor's)" htmlFor="al-value" error={fe.goodsValue}><Input id="al-value" value={f.goodsValue} onChange={(e) => setF({ ...f, goodsValue: e.target.value })} /></Field>
      <Field label="No goods value: why no e-way bill" htmlFor="al-exempt" error={fe.ewayExempt}>
        <Select id="al-exempt" value={f.ewayExempt} onChange={(e) => setF({ ...f, ewayExempt: e.target.value })}><option value="">Choose</option>{EWAY_EXEMPT.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}</Select>
      </Field>
      {f.ewayExempt === "other" && <Field label="Reason" htmlFor="al-exnote" error={fe.ewayExemptNote}><Input id="al-exnote" value={f.ewayExemptNote} onChange={(e) => setF({ ...f, ewayExemptNote: e.target.value })} /></Field>}
      {f.toKind === "party" && <Field label="Party's GSTIN" htmlFor="al-cgst" error={fe.consigneeGstin}><Input id="al-cgst" value={f.consigneeGstin} onChange={(e) => setF({ ...f, consigneeGstin: e.target.value.toUpperCase() })} /></Field>}
      <div className="flex items-end"><Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save truck</Button></div>
    </div>
  );
}

// ---------- Gang wages ----------

type ExpenseBill = { id: string; kind: "labour" | "hire" | "railway" | "other"; jobId: string; jobNo: number; party: string; entryNo: string; purchaseBillId: string; purchaseBillNo: string | null; amount: string; paid: string; cancelReason: string | null; date: string };

/** Gang wage and truck hire bills: made when a rake closes, posted to each party's ledger, paid in Finance. */
export function HandlingWagesView() {
  const { perms, href } = useCompany();
  const allowed = useAllowed("handling.labour");
  const [branch, setBranch] = useBranch();
  const q = useHandling<{ bills: ExpenseBill[] }>(`expense-bills?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = useHandlingCall();
  const [reason, setReason] = useState("");
  const cancel = useMutation({
    mutationFn: (b: ExpenseBill) => call(b.kind === "railway" ? `railway-charges/${b.id}/cancel` : b.kind === "other" ? `other-expenses/${b.id}/cancel` : `${b.kind}/bills/${b.id}/cancel`, "POST", { reason }),
    onSuccess: () => { toast.success("Bill cancelled and reversed. Make it again from the rake."); setReason(""); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (!allowed) return <NoAccess />;
  const approve = can(perms, "handling.labour", "APPROVE");
  return (
    <div className="space-y-4">
      <PageHeader title="Gang and truck bills" description="Closing a rake bills each gang at the Labour Charges Master rate and each transporter or truck owner at the Truck Rate Master rate. Each bill posts to the party's ledger; pay it in Finance > Payments and the ledger is settled." />
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        {approve && <Field label="Cancel reason" htmlFor="hw-reason"><Input id="hw-reason" value={reason} onChange={(e) => setReason(e.target.value)} /></Field>}
      </div>
      <Loaded query={q}>
        {(d) => (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Date</TH><TH>Bill</TH><TH>For</TH><TH>Party</TH><TH>Rake</TH><TH>Amount ₹</TH><TH>Paid ₹</TH><TH /></tr></THead>
              <tbody>{d.bills.length === 0 ? <TR><TD colSpan={8} className="text-muted-foreground">No gang or truck bill yet. Close a rake to make them.</TD></TR> : d.bills.map((b) => (
                <TR key={b.id} data-expense={b.entryNo}><TD>{b.date.split("-").reverse().join("/")}</TD>
                  <TD><Link className="underline" href={href(`purchase/bills/${b.purchaseBillId}`)}>{b.purchaseBillNo ?? b.entryNo}</Link></TD>
                  <TD>{{ labour: "Gang wages", hire: "Truck hire", railway: "Railway charge", other: "Other rake cost" }[b.kind]}</TD><TD>{b.party}</TD>
                  <TD><Link className="underline" href={href(`handling/rakes/${b.jobId}`)}>Rake {b.jobNo}</Link></TD>
                  <TD className="tabular-nums">{b.amount}</TD><TD className="tabular-nums">{b.paid}</TD>
                  <TD>{b.cancelReason ? <Badge tone="outline">Cancelled</Badge> : approve && <Button size="sm" variant="ghost" loading={cancel.isPending} onClick={() => cancel.mutate(b)}>Cancel</Button>}</TD></TR>
              ))}</tbody>
            </Table>
          </Card>
        )}
      </Loaded>
    </div>
  );
}

// ---------- Reports ----------

type ReportPart = "register" | "vendors" | "gangs" | "turnaround" | "vehicles" | "vouchers" | "railway" | "profit" | "tds";
const REPORTS: Record<ReportPart, { title: string; description: string; path: string; resource: string; cols: [string, string][] }> = {
  register: { title: "Rake register", path: "reports/jobs", resource: "handling.job", description: "Each rake by placed date: RR and unloaded quantity, Direct and Indirect, shortage, transport and where the goods went, with its bill.",
    cols: [["no", "Rake"], ["rrNo", "RR no"], ["placed", "Placed"], ["vendor", "Vendor"], ["goods", "Goods"], ["wagons", "Wagons"], ["rrQty", "RR MT"], ["direct", "Direct"], ["indirect", "Indirect"], ["shortage", "Short"], ["transport", "Transport MT"], ["toGodown", "To godown"], ["toParty", "To party"], ["damagedBags", "Damaged bags"], ["transitShort", "Short in transit"], ["status", "Status"], ["invoiceNo", "Invoice"], ["billed", "Billed ₹"]] },
  vendors: { title: "Vendor billing", path: "reports/clients", resource: "handling.bill", description: "Each vendor's rakes, tonnes unloaded and billed (GST included), and rakes not billed yet.",
    cols: [["vendor", "Vendor"], ["rakes", "Rakes"], ["unloaded", "Unloaded MT"], ["billed", "Rakes billed ₹"], ["unbilled", "Not billed"]] },
  gangs: { title: "Gang report", path: "reports/gangs", resource: "handling.labour", description: "Each gang's Direct and Indirect tonnes, wages earned, billed and not yet billed.",
    cols: [["gang", "Gang"], ["direct", "Direct MT"], ["indirect", "Indirect MT"], ["earned", "Earned ₹"], ["posted", "Billed ₹"], ["unposted", "Not billed ₹"]] },
  turnaround: { title: "Rake turnaround", path: "reports/turnaround", resource: "handling.job", description: "Each rake's hours at the siding against the contract's free hours.",
    cols: [["no", "Rake"], ["rrNo", "RR no"], ["vendor", "Vendor"], ["placedAt", "Placed"], ["releasedAt", "Released"], ["hours", "Hours"], ["freeHours", "Free"], ["lateHours", "Over"]] },
  vehicles: { title: "Vehicle trips", path: "reports/vehicles", resource: "handling.job", description: "What each truck carried for us: trips, tonnes, bags and tonne-km.",
    cols: [["vehicleNo", "Vehicle"], ["kind", "Kind"], ["trips", "Trips"], ["quantity", "MT"], ["bags", "Bags"], ["mtKm", "MT-km"]] },
  vouchers: { title: "H&T vouchers", path: "reports/vouchers", resource: "handling.bill", description: "The sales invoices rakes posted and the gang, truck and railway expense bills; each opens its rake.",
    cols: [["kind", "Kind"], ["no", "Number"], ["date", "Date"], ["from", "From"], ["amount", "Amount ₹"]] },
  profit: { title: "Rake profit", path: "reports/profit", resource: "handling.bill", description: "Each rake: billed before GST less gang wages, truck hire, own trucks' trip costs (diesel, driver, toll, repair), railway charges (demurrage and wharfage, paid by us; recovering demurrage from the vendor is not in this demo), other costs, and approved transit shortage claims net of the transporter's recovery.",
    cols: [["no", "Rake"], ["rrNo", "RR no"], ["vendor", "Vendor"], ["status", "Status"], ["billed", "Billed ₹"], ["labour", "Gangs ₹"], ["hire", "Truck hire ₹"], ["ownTruck", "Own trucks ₹"], ["railway", "Railway ₹"], ["demurrage", "of it demurrage ₹"], ["other", "Other ₹"], ["claims", "Claims ₹"], ["profit", "Margin ₹"]] },
  tds: { title: "TDS 194C guide", path: "reports/tds", resource: "handling.labour", description: "What H&T billed each gang, truck owner, transporter and contractor in the period (choose the financial year), with the section 194C rate by PAN and whether the Rs 30,000 bill or Rs 1,00,000 year limit is passed. A guide for Finance payments; railway charges are left out.",
    cols: [["party", "Party"], ["pan", "PAN"], ["bills", "Bills"], ["total", "Billed ₹ (before GST)"], ["largest", "Largest bill ₹"], ["basis", "Basis"], ["rate", "Rate %"], ["tds", "TDS guide ₹"], ["declaredOn", "Declaration"]] },
  railway: { title: "Railway charges", path: "reports/railway", resource: "handling.job", description: "Demurrage and wharfage paid to the railway by rake (not billed to vendors).",
    cols: [["no", "Rake"], ["rrNo", "RR no"], ["vendor", "Vendor"], ["demurrage", "Demurrage ₹"], ["wharfage", "Wharfage ₹"], ["total", "Total ₹"]] },
};

export function HandlingReportView({ part }: { part: ReportPart }) {
  const r = REPORTS[part];
  const { href } = useCompany();
  const allowed = useAllowed(r.resource);
  const [branch, setBranch] = useBranch();
  const [from, setFrom] = useState(today().slice(0, 8) + "01");
  const [to, setTo] = useState(today());
  const q = useHandling<{ rows: Record<string, unknown>[] }>(`${r.path}?branch=${branch}&from=${from}&to=${to}`, allowed && !!branch);
  if (!allowed) return <NoAccess />;
  const cell = (row: Record<string, unknown>, k: string) => {
    const v = row[k];
    if (v === null || v === undefined || v === "") return "—";
    if ((k === "placedAt" || k === "releasedAt") && typeof v === "string") return showTime(v);
    if ((k === "no" || k === "rrNo") && typeof row.id === "string" && part !== "vouchers") return <Link className="underline" href={href(`handling/rakes/${row.id}`)}>{String(v)}</Link>;
    if (k === "no" && part === "vouchers" && typeof row.jobId === "string") return <Link className="underline" href={href(`handling/rakes/${row.jobId}`)}>{String(v)}</Link>;
    return String(v);
  };
  return (
    <div className="space-y-4">
      <PageHeader title={r.title} description={r.description} />
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="From" htmlFor="hrp-from"><Input id="hrp-from" type="date" value={from} max={to} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label="To" htmlFor="hrp-to"><Input id="hrp-to" type="date" value={to} min={from} onChange={(e) => setTo(e.target.value)} /></Field>
      </div>
      <Loaded query={q}>
        {(d) => (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr>{r.cols.map(([, label]) => <TH key={label}>{label}</TH>)}</tr></THead>
              <tbody>{d.rows.length === 0 ? <TR><TD colSpan={r.cols.length} className="text-muted-foreground"><TrainFront className="mr-1 inline size-4" />Nothing in these dates.</TD></TR> : d.rows.map((row, i) => (
                <TR key={i}>{r.cols.map(([k]) => <TD key={k} className="tabular-nums">{cell(row, k)}</TD>)}</TR>
              ))}</tbody>
            </Table>
          </Card>
        )}
      </Loaded>
    </div>
  );
}

/** The rake page's route: reads the rake from the address. */
export function HandlingRakeRoute() {
  const { jobId } = useParams<{ jobId: string }>();
  return <HandlingRakeView jobId={jobId} />;
}

// ---------- Rake statement for the vendor ----------

/** A printable statement of a rake for the vendor: wagons against the RR, damaged bags, every truck
 * with where it went and what arrived, and the bill. */
export function HandlingRakeStatementView({ jobId }: { jobId: string }) {
  const { company } = useCompany();
  const allowed = useAllowed("handling.job");
  const q = useHandling<Job>(`jobs/${jobId}`, allowed);
  if (!allowed) return <NoAccess />;
  return (
    <Loaded query={q}>
      {(j) => (
        <div className="mx-auto max-w-4xl space-y-4 print:max-w-none" data-statement={j.no}>
          <div className="text-center">
            <h1 className="text-lg font-semibold">{company.name}</h1>
            <p className="text-sm">Rake statement · rake {j.no}, RR {j.rrNo}{j.workOrderNo ? ` · WO ${j.workOrderNo}` : ""}</p>
            <p className="text-xs text-muted-foreground">{j.customer}{j.customerGstin ? ` (GSTIN ${j.customerGstin})` : ""} · {j.site} · placed {showTime(j.placedAt)}, released {showTime(j.releasedAt)}</p>
          </div>
          <Table>
            <THead><tr><TH>Wagon</TH><TH>Goods</TH><TH>RR MT</TH><TH>RR bags</TH><TH>Direct</TH><TH>Indirect</TH><TH>Short / excess</TH></tr></THead>
            <tbody>{j.wagons.map((w) => <TR key={w.id}><TD>{w.wagonNo}</TD><TD>{w.goods}</TD><TD className="tabular-nums">{w.rrQty}</TD><TD className="tabular-nums">{w.rrBags ?? "—"}</TD>
              <TD className="tabular-nums">{w.direct}</TD><TD className="tabular-nums">{w.indirect}</TD><TD className="tabular-nums">{w.balance}</TD></TR>)}</tbody>
          </Table>
          <p className="text-sm">Damaged bags found at unloading: {j.damagedBags ?? 0}. Short in transit: {j.transitShort ?? "0.000"} MT.</p>
          <Table>
            <THead><tr><TH>Challan</TH><TH>Date</TH><TH>Truck</TH><TH>Goods</TH><TH>MT</TH><TH>Bags</TH><TH>To</TH><TH>E-way bill</TH><TH>Received</TH></tr></THead>
            <tbody>{j.loads.map((l) => <TR key={l.id}><TD>{l.challanNo ?? "—"}</TD><TD>{dmy(l.date)}</TD><TD>{l.truckNo}</TD><TD>{l.goods}</TD><TD className="tabular-nums">{l.quantity}</TD>
              <TD className="tabular-nums">{l.bags ?? "—"}</TD><TD>{l.to}</TD><TD>{l.ewayBillNo ?? "—"}</TD>
              <TD className="tabular-nums">{l.receivedOn ? `${l.receivedQty} on ${dmy(l.receivedOn)}` : "awaited"}</TD></TR>)}</tbody>
          </Table>
          <Table>
            <THead><tr><TH>Service</TH><TH>Quantity</TH><TH>Rate</TH><TH>Amount ₹</TH></tr></THead>
            <tbody>
              {j.bill.map((b) => <TR key={b.kind}><TD>{b.service}{b.rcm ? " (separate bill, RCM)" : ""}{b.exempt ? " (exempt)" : ""}</TD><TD className="tabular-nums">{b.quantity} {UNIT[b.basis] ?? b.basis}</TD><TD className="tabular-nums">₹{b.rate} {BASIS[b.basis]}</TD><TD className="tabular-nums">{b.amount}</TD></TR>)}
              <TR><TD colSpan={3} className="font-medium">Total before GST</TD><TD className="tabular-nums font-medium">{j.amount}</TD></TR>
            </tbody>
          </Table>
          {j.invoiceNo && <p className="text-sm">Invoice {j.invoiceNo}{j.transportInvoiceNo ? `, transport bill ${j.transportInvoiceNo}` : ""}.</p>}
          <div className="print:hidden"><Button size="sm" onClick={() => window.print()}>Print statement</Button></div>
        </div>
      )}
    </Loaded>
  );
}

/** The rake statement page's route. */
export function HandlingRakeStatementRoute() {
  const { jobId } = useParams<{ jobId: string }>();
  return <HandlingRakeStatementView jobId={jobId} />;
}

// ---------- Truck challan ----------

/** A printable challan for one truck of a rake: what it carries, from where, to where. */
export function HandlingChallanView({ jobId, loadId }: { jobId: string; loadId: string }) {
  const { company } = useCompany();
  const allowed = useAllowed("handling.job");
  const q = useHandling<Job>(`jobs/${jobId}`, allowed);
  if (!allowed) return <NoAccess />;
  return (
    <Loaded query={q}>
      {(j) => {
        const l = j.loads.find((x) => x.id === loadId);
        if (!l) return <Alert tone="error" title="Not found">This truck is not on rake {j.no}.</Alert>;
        const rows: [string, string][] = [
          ["Challan no", l.challanNo ?? "—"], ["Date", l.date.split("-").reverse().join("/")], ["Vehicle", l.truckNo],
          ["Vendor (owner of the goods)", j.customer], ["Rake", `${j.no} · RR ${j.rrNo} at ${j.site}`],
          ["Loaded from", l.source === "wagon" ? "Wagon (Direct)" : "Railway platform (Indirect)"], ["Goods", l.goods],
          ["Quantity", `${l.quantity} MT${l.bags ? `, ${l.bags} bags` : ""}`], ["To", l.to], ["Distance", l.km ? `${l.km} km` : "—"],
          ["Consignor (owner of the goods)", `${j.customer}${j.customerGstin ? `, GSTIN ${j.customerGstin}` : ""}`],
          ["Consignee", `${l.to}${l.consigneeGstin ? `, GSTIN ${l.consigneeGstin}` : ""}`],
          ["Carriage", l.transport ? "Our transport" : "Vendor's own vehicle"],
          ["GST on freight payable by", !l.transport ? "—" : j.transportGst === "rcm" ? "Consignor, under reverse charge (GTA, 5%)" : "Transporter (us), charged on our bill"],
          ["Goods value", l.goodsValue ? `₹${l.goodsValue}` : "—"],
          ["Weighbridge", l.grossWt ? `Gross ${l.grossWt} MT, tare ${l.tareWt} MT, net ${l.quantity} MT` : "—"],
          ["Driver", l.driver ?? "—"], ["E-way bill no", l.ewayBillNo ?? "—"],
          ["Received", l.receivedOn ? `${l.receivedQty} MT on ${dmy(l.receivedOn)}${l.transitShort && Number(l.transitShort) > 0 ? `, short ${l.transitShort} MT` : ""}` : "—"],
        ];
        return (
          <div className="mx-auto max-w-2xl space-y-4 print:max-w-none" data-challan={l.challanNo ?? l.id}>
            <div className="text-center">
              <h1 className="text-lg font-semibold">{company.name}</h1>
              <p className="text-sm">Consignment note / truck challan · Handling &amp; Transporting</p>
              <p className="text-xs text-muted-foreground">The goods belong to the vendor; we carry and hold them as custodian only.</p>
            </div>
            <Table>
              <tbody>{rows.map(([k, v]) => <TR key={k}><TD className="w-56 font-medium">{k}</TD><TD>{v}</TD></TR>)}</tbody>
            </Table>
            <div className="grid grid-cols-3 gap-6 pt-12 text-center text-sm">
              <div className="border-t pt-1">Loaded by (supervisor)</div><div className="border-t pt-1">Driver</div><div className="border-t pt-1">Received by</div>
            </div>
            <div className="print:hidden"><Button size="sm" onClick={() => window.print()}>Print challan</Button></div>
          </div>
        );
      }}
    </Loaded>
  );
}

/** The challan page's route: reads the rake and the truck from the address. */
export function HandlingChallanRoute() {
  const { jobId, loadId } = useParams<{ jobId: string; loadId: string }>();
  return <HandlingChallanView jobId={jobId} loadId={loadId} />;
}

// ---------- Shortage claims ----------

type Claim = { id: string; claimNo: string; kind: "transit"; date: string; vendor: string; source: string; goods: string; quantity: string; valueRate: string; vendorAmount: string;
  transporter: string | null; recoveryAmount: string; recoveredOn: string | null; evidence: string; status: "draft" | "approved" | "cancelled"; approvedBy: string | null; journalNo: string | null; cancelReason: string | null };

/** Transit shortage claims: a truck the warehouse or the party received short. Goods short inside the
 * warehouse are the Warehouse (CNF) module's. The vendor's claim on us and our recovery from the
 * transporter are kept apart. */
export function HandlingClaimsView() {
  const { perms } = useCompany();
  const allowed = useAllowed("handling.job");
  const [branch, setBranch] = useBranch();
  const q = useHandling<{ claims: Claim[] }>(`claims?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = useHandlingCall();
  const [reason, setReason] = useState("");
  const act = useMutation({
    mutationFn: ({ c, what }: { c: Claim; what: "approve" | "cancel" }) => call(`claims/${c.id}/${what}`, "POST", what === "cancel" ? { reason } : undefined),
    onSuccess: (_, v) => { toast.success(v.what === "approve" ? "Claim approved and posted." : "Claim cancelled."); setReason(""); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (!allowed) return <NoAccess />;
  const approve = can(perms, "handling.job", "APPROVE");
  const create = can(perms, "handling.job", "CREATE");
  return (
    <div className="space-y-4">
      <PageHeader title="Shortage claims" description="Goods short on the way: a truck the warehouse or the party received short. Give the evidence; an approver posts the claim against the entry it came from. What we owe the vendor and what we recover from the transporter are kept apart. A cancel reverses on the cancel date." />
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        {approve && <Field label="Cancel reason" htmlFor="hc-reason"><Input id="hc-reason" value={reason} onChange={(e) => setReason(e.target.value)} /></Field>}
      </div>
      <Loaded query={q}>
        {(d) => (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Claim</TH><TH>Date</TH><TH>Where</TH><TH>Vendor</TH><TH>Short</TH><TH>Evidence</TH><TH>Vendor claim ₹</TH><TH>Recover from transporter ₹</TH><TH>Status</TH><TH /></tr></THead>
              <tbody>{d.claims.length === 0 ? <TR><TD colSpan={10} className="text-muted-foreground">No claim yet.</TD></TR> : d.claims.map((c) => (
                <TR key={c.id} data-claim={c.claimNo}><TD>{c.claimNo}</TD><TD>{dmy(c.date)}</TD><TD>{c.source}</TD><TD>{c.vendor}</TD>
                  <TD className="tabular-nums">{c.quantity} MT {c.goods} at ₹{c.valueRate}</TD><TD className="max-w-xs text-xs">{c.evidence}</TD>
                  <TD className="tabular-nums">{c.vendorAmount}</TD>
                  <TD className="tabular-nums">{Number(c.recoveryAmount) > 0 ? `${c.recoveryAmount} · ${c.transporter ?? ""} · ${c.recoveredOn ? `recovered ${dmy(c.recoveredOn)}` : "awaited"}` : "—"}</TD>
                  <TD>{c.status === "approved" ? <Badge>Approved{c.journalNo ? ` · ${c.journalNo}` : ""}</Badge> : c.status === "cancelled" ? <Badge tone="outline">Cancelled</Badge> : <Badge tone="outline">Draft</Badge>}</TD>
                  <TD className="whitespace-nowrap">{approve && c.status === "draft" && <Button size="sm" loading={act.isPending} onClick={() => act.mutate({ c, what: "approve" })}>Approve</Button>}
                    {approve && c.status !== "cancelled" && !c.recoveredOn && <Button size="sm" variant="ghost" loading={act.isPending} onClick={() => act.mutate({ c, what: "cancel" })}>Cancel</Button>}</TD></TR>
              ))}</tbody>
            </Table>
            {approve && d.claims.some((c) => c.status === "approved" && Number(c.recoveryAmount) > 0 && !c.recoveredOn) && (
              <div className="px-3 pb-3"><QuickForm id="hc-rec" button="Record the transporter's recovery" submit={({ claimId, ...b }) => call(`claims/${String(claimId)}/recovered`, "PUT", b)} onDone={refresh} fields={[
                { name: "claimId", label: "Claim", type: "select", options: d.claims.filter((c) => c.status === "approved" && Number(c.recoveryAmount) > 0 && !c.recoveredOn).map((c) => ({ value: c.id, label: `${c.claimNo} · ₹${c.recoveryAmount} from ${c.transporter ?? ""}` })) },
                { name: "recoveredOn", label: "Recovered on", type: "date", initial: today() }, { name: "note", label: "How (payment or debit note)" },
              ]} /></div>
            )}
          </Card>
        )}
      </Loaded>
      {create && <NewClaim branch={branch} />}
    </div>
  );
}

function NewClaim({ branch }: { branch: string }) {
  const { call, refresh } = useHandlingCall();
  const jobs = useHandling<{ jobs: { id: string; no: number; rrNo: string; status: string }[] }>(`jobs?branch=${branch}`, !!branch);
  const [jobId, setJobId] = useState("");
  const job = useHandling<Job>(`jobs/${jobId}`, !!jobId);
  const shortLoads = (job.data?.loads ?? []).filter((l) => l.receivedQty != null && Number(l.receivedQty) < Number(l.quantity));
  return (
    <Card className="p-3">
      <h2 className="mb-2 font-medium">Make a claim</h2>
      <div className="max-w-2xl">
        <div>
          <Field label="Rake" htmlFor="nc-job"><Select id="nc-job" value={jobId} onChange={(e) => setJobId(e.target.value)}><option value="">Choose</option>
            {(jobs.data?.jobs ?? []).filter((j) => j.status !== "cancelled").map((j) => <option key={j.id} value={j.id}>Rake {j.no} · {j.rrNo}</option>)}</Select></Field>
          {jobId && <QuickForm id="nc-tr" button="Save transit claim (draft)" extra={{ branchId: branch }} submit={(b) => call("claims", "POST", b)} onDone={refresh} fields={[
            { name: "loadId", label: "Truck that arrived short", type: "select", options: shortLoads.map((l) => ({ value: l.id, label: `${l.truckNo} · ${l.quantity} MT loaded, ${l.receivedQty} received` })) },
            { name: "claimDate", label: "Claim date", type: "date", initial: today() }, { name: "quantity", label: "MT claimed" }, { name: "valueRate", label: "Goods value ₹ a tonne" },
            { name: "vendorAmount", label: "Owed to the vendor ₹ (blank: MT × value)" }, { name: "recoveryAmount", label: "Recover from the transporter ₹" },
            { name: "evidence", label: "Evidence (signed challan, weighbridge slip)" },
          ]} />}
        </div>
      </div>
    </Card>
  );
}

// ---------- Gang weekly settlement ----------

type DraftPay = { paymentId: string; date: string; bills: string[]; version?: number; branchId?: string; partyId?: string; party?: string; accountId?: string; account?: string; amount?: string;
  mode?: string; instrumentNo?: string; instrumentDate?: string; reference?: string; createdBy?: string; allocations?: { docId: string; billNo: string; amount: string; listed: boolean }[]; complete?: boolean;
  /** HT-11: the draft's request key, answered only to the user who made it. */
  requestKey?: string };
type Settlement = { gang: string; supplierId: string; total: string; paid: string; due: string; drafts?: DraftPay[];
  bills: { id: string; purchaseBillId: string; entryNo: string; rakeNo: number; rrNo: string; purchaseBillNo: string | null; date: string; total: string; paid: string; credited?: string; withheld?: string; due: string; payments: string[];
    pending?: string; payable?: string; awaiting?: boolean }[]; financeHidden?: boolean; canPay?: boolean };

/**
 * HT-01, HT-05, HT-06, HT-07: a settlement intent keeps one idempotency key and, once made, its
 * payment id. It is held in this page's memory and, where the browser allows, in its storage, under
 * this operator and this company only; only a fingerprint of the intent and the operator are kept,
 * not the payment's details. Pay works on the bills ticked now: it resumes a stored intent only when
 * it is exactly the payment ticked now, by the same operator. An earlier, different payment is never
 * resumed by Pay; "Resume previous payment" finishes exactly that one, on its own.
 */
type PayIntent = { sig: string; key: string; paymentId?: string; actor: string };
const memoryIntents = new Map<string, PayIntent>();
// The intent's own body, in this page's memory only and under the intent's own key, so a retry
// resends exactly what was sent and never another operation's body.
const memoryBodies = new Map<string, PayBody>();
// HT-17: keys whose storage write failed; only for these is this page's memory the record.
const memoryOnly = new Set<string>();
/** For tests: forget this page's memory of earlier payments, as a reload does. */
export const resetGangPayMemory = () => { memoryIntents.clear(); memoryBodies.clear(); memoryOnly.clear(); };
const bodyKey = (k: string, intentKey: string) => `${k}#${intentKey}`;
/**
 * HT-17: storage is the record every tab shares. A successful read that finds nothing means the intent
 * was finished or cleared (perhaps in another tab): this page's memory of it, and its body, are dropped.
 * Memory stands in only where storage cannot be read, or where this page could not write it. A write
 * or a clear goes through only for the intent it names (its key), so a late step for A never
 * replaces or erases B.
 *
 * CNF-24 (repeated here): one ownership rule for read, write, continue and clear. A readable stored
 * intent is the shared record: where it names another intent than this page's memory-only one (this
 * page could not write A; another tab then wrote B), B is what current answers and B survives; A stays
 * in this page's memory as local uncertainty (localOnly), never clearing or replacing B. The shared
 * slot is removed only on a verified match: a successful read that shows the very intent named.
 */
const readSlot = (k: string): { readable: boolean; stored: PayIntent | null } => {
  try {
    const raw = localStorage.getItem(k);
    if (raw === null) return { readable: true, stored: null };
    try { return { readable: true, stored: JSON.parse(raw) as PayIntent }; } catch { return { readable: true, stored: null }; }
  } catch { return { readable: false, stored: null }; }
};
const intentStore = {
  current(k: string): PayIntent | null {
    const { readable, stored } = readSlot(k);
    const mem = memoryIntents.get(k) ?? null;
    if (!readable) return mem;
    if (memoryOnly.has(k)) {
      // This page could not write its intent: a different intent stored meanwhile is the shared record.
      if (stored && mem && stored.key !== mem.key) return stored;
      return mem ?? stored;
    }
    if (stored === null) {
      if (mem) { memoryIntents.delete(k); memoryBodies.delete(bodyKey(k, mem.key)); }
      return null;
    }
    return stored;
  },
  /** An intent only this page knows of (its storage write failed) that another tab's stored intent now stands beside. */
  localOnly(k: string): PayIntent | null {
    if (!memoryOnly.has(k)) return null;
    const mem = memoryIntents.get(k) ?? null;
    const { readable, stored } = readSlot(k);
    return mem && readable && stored && stored.key !== mem.key ? mem : null;
  },
  read(k: string, actor: string): PayIntent | null {
    const v = intentStore.current(k);
    // An intent stored by another operator (or before operators were recorded) is never resumed.
    return v && v.actor === actor && typeof v.sig === "string" && typeof v.key === "string" ? v : null;
  },
  /**
   * HT-20: the initial reservation. It takes the slot only where it is empty or already holds this
   * very intent (same key, actor and signature), so a new intent never lands on another one.
   */
  write(k: string, v: PayIntent): boolean {
    const cur = intentStore.current(k);
    if (cur && (cur.key !== v.key || cur.actor !== v.actor || cur.sig !== v.sig)) return false;
    if (cur?.paymentId && v.paymentId && cur.paymentId !== v.paymentId) return false;
    const next = { ...v, paymentId: v.paymentId ?? cur?.paymentId };
    memoryIntents.set(k, next);
    try { localStorage.setItem(k, JSON.stringify(next)); memoryOnly.delete(k); } catch { memoryOnly.add(k); }
    return true;
  },
  /**
   * HT-20: a continuation (recording the payment an intent made). It goes through only while the slot
   * still holds that live intent, same actor, key and signature; an empty slot means it was set aside
   * (Forget) or finished elsewhere, and is never filled again. A known payment id is kept, never
   * dropped or replaced.
   */
  continueWith(k: string, v: PayIntent, paymentId: string): boolean {
    const cur = intentStore.current(k);
    if (!cur || cur.key !== v.key || cur.actor !== v.actor || cur.sig !== v.sig) return false;
    if (cur.paymentId && cur.paymentId !== paymentId) return false;
    const next = { ...cur, paymentId };
    memoryIntents.set(k, next);
    try { localStorage.setItem(k, JSON.stringify(next)); memoryOnly.delete(k); } catch { memoryOnly.add(k); }
    return true;
  },
  /**
   * Clears the intent named by key (and payment id, where known). This page's memory of it goes; the
   * shared slot is removed only where a successful read shows that very intent there, so another tab's
   * intent is never erased on an unverified match.
   */
  clear(k: string, key: string, paymentId?: string) {
    const mem = memoryIntents.get(k);
    const samePay = (x: PayIntent) => !(paymentId && x.paymentId && x.paymentId !== paymentId);
    if (mem && mem.key === key && samePay(mem)) { memoryIntents.delete(k); memoryOnly.delete(k); }
    const { readable, stored } = readSlot(k);
    if (readable && stored && stored.key === key && samePay(stored)) {
      // A remove that fails leaves the slot, and its body stays here, so a later press can still verify it.
      try { localStorage.removeItem(k); memoryBodies.delete(bodyKey(k, key)); } catch { /* the slot stays; a later read settles it */ }
    } else memoryBodies.delete(bodyKey(k, key));
  },
};
async function fingerprint(body: unknown): Promise<string> {
  const bytes = new TextEncoder().encode(JSON.stringify(body));
  const sum = await crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(sum)).map((x) => x.toString(16).padStart(2, "0")).join("");
}

type PaymentDoc = { id: string; status: string; version: number; branch: { id: string }; party: { id: string }; account: { id: string }; date: string; amount: string; mode: string;
  instrumentNo?: string; instrumentDate?: string; reference: string; tdsAmount?: string;
  allocations: { docId: string; amount: string }[] };
type PayBody = { branchId: string; partyId: string; accountId: string; date: string; amount: string; mode: string; instrumentNo: string; instrumentDate: string; reference: string;
  allocations: { docId: string; amount: string }[] };

/**
 * HT-09: the cheque or transfer instrument, checked as Finance checks it (payments.go): the number is
 * trimmed, required for a cheque, at most 40 characters; the date is optional, as 2026-04-01. Cash
 * carries neither.
 */
/** HT-12: a date as 2026-04-01 that exists on the calendar (2027-02-30 does not). */
export function realDate(v: string): boolean {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v);
  if (!m) return false;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
  return d.getUTCFullYear() === Number(m[1]) && d.getUTCMonth() === Number(m[2]) - 1 && d.getUTCDate() === Number(m[3]);
}
export function instrumentOf(mode: string, no: string, date: string): { instrumentNo: string; instrumentDate: string } | string {
  if (mode === "cash") return { instrumentNo: "", instrumentDate: "" };
  const n = no.trim(), d = date.trim();
  if ([...n].length > 40) return "Use at most 40 characters for the instrument number.";
  if (mode === "cheque" && n === "") return "Enter the cheque number.";
  if (d !== "" && !realDate(d)) return "Use a real calendar date like 2026-04-01 for the instrument date.";
  return { instrumentNo: n, instrumentDate: d };
}
const instrumentText = (x: { mode?: string; instrumentNo?: string; instrumentDate?: string }) =>
  x.instrumentNo ? `, ${x.mode === "cheque" ? "cheque" : "instrument"} ${x.instrumentNo}${x.instrumentDate ? ` dated ${dmy(x.instrumentDate)}` : ""}` : "";
const paise = (v: string | number | undefined) => Math.round(Number(v ?? 0) * 100);
const allocKey = (xs: { docId: string; amount: string }[]) => xs.map((x) => `${x.docId}:${paise(x.amount)}`).sort().join(",");

/** Where Finance's copy of a payment differs from the intent (HT-05); empty when it is the same payment. */
export function paymentDiffers(doc: PaymentDoc, body: PayBody): string[] {
  const out: string[] = [];
  if (doc.branch.id !== body.branchId) out.push("branch");
  if (doc.party.id !== body.partyId) out.push("supplier");
  if (doc.account.id !== body.accountId) out.push("account");
  if (paise(doc.amount) !== paise(body.amount)) out.push("amount");
  if (doc.date !== body.date) out.push("date");
  if (doc.mode !== body.mode) out.push("mode");
  if ((doc.instrumentNo ?? "") !== body.instrumentNo) out.push("instrument number");
  if ((doc.instrumentDate ?? "") !== body.instrumentDate) out.push("instrument date");
  if ((doc.reference ?? "") !== body.reference) out.push("reference");
  if (allocKey(doc.allocations) !== allocKey(body.allocations)) out.push("bills allocated");
  // HT-19: a gang payment withholds nothing in Finance (the bills' TDS is already in what they owe).
  if (paise(doc.tdsAmount ?? "0") !== 0) out.push("tax withheld");
  return out;
}

/** What changed between the settlement on screen and the one read now (HT-06); empty when nothing that matters did. */
export function settlementChanges(shown: Settlement, fresh: Settlement, picked: string[]): string[] {
  const out: string[] = [];
  const byId = new Map(fresh.bills.map((b) => [b.id, b]));
  for (const id of picked) {
    const a = shown.bills.find((b) => b.id === id);
    const b = byId.get(id);
    if (!a || !b) { out.push(`bill ${a?.entryNo ?? id} is no longer in this week`); continue; }
    if (paise(a.payable ?? a.due) !== paise(b.payable ?? b.due) || paise(a.due) !== paise(b.due)) out.push(`bill ${a.entryNo} is now due ₹${b.payable ?? b.due} (was ₹${a.payable ?? a.due})`);
  }
  const dk = (s: Settlement) => (s.drafts ?? []).map((d) => `${d.paymentId}:${d.version ?? ""}:${(d.allocations ?? []).map((x) => x.docId + x.amount).join("|")}`).sort().join(",");
  if (dk(shown) !== dk(fresh)) out.push("draft payments for these bills changed");
  return out;
}

/** A stop the settlement screen explains itself: its own words reach the user, not a generic line. */
class PayStop extends Error {}
/** HT-14: a press refused because another payment action is running; it touches nothing, not even the list. */
class BusyStop extends PayStop {}
const payMessage = (e: unknown) => (e instanceof PayStop ? e.message : errorMessage(e));

const mondayOf = (iso: string) => { const d = new Date(`${iso}T00:00:00Z`); const n = (d.getUTCDay() + 6) % 7; return addDays(iso, -n); };

/** A gang's wage bills (one a rake) in a week, paid together: one Finance payment allocated to each bill. */
export function HandlingGangSettlementView() {
  const { companyId, perms, href, me: session } = useCompany();
  const allowed = useAllowed("handling.labour");
  const [branch, setBranch] = useBranch();
  const setup = useHandling<Setup>(`setup?branch=${branch}`, allowed && !!branch);
  const [gang, setGang] = useState("");
  const [from, setFrom] = useState(mondayOf(today()));
  const [to, setTo] = useState(addDays(mondayOf(today()), 6));
  const q = useHandling<Settlement>(`gang-settlement?branch=${branch}&gang=${gang}&from=${from}&to=${to}`, allowed && !!branch && !!gang);
  const accounts = useQuery({ queryKey: ["handling-cash", companyId], queryFn: () => api<{ accounts: { id: string; code: string; name: string; groupCode?: string; group?: string }[] }>(`/c/${companyId}/finance/accounts`), enabled: allowed });
  const { refresh } = useHandlingCall();
  const cash = (accounts.data?.accounts ?? []).filter((a) => (a.groupCode ?? a.group) === "cash_bank");
  const [pick, setPick] = useState<Record<string, boolean>>({});
  const [account, setAccount] = useState("");
  const [mode, setModeRaw] = useState("cash");
  const [instNo, setInstNo] = useState("");
  const [instDate, setInstDate] = useState("");
  // HT-09: a change of mode clears the instrument, so a cheque number never rides on a cash payment.
  const setMode = (m: string) => { setModeRaw(m); setInstNo(""); setInstDate(""); };
  const [ref, setRef] = useState("");
  const actor = session?.user?.id ?? "";
  const storeKey = `handling.gang-pay.${companyId}.${actor}.${branch}.${gang}.${from}.${to}`;
  const [, bump] = useState(0);
  // HT-06: dues read now, never a cached copy. A failed read stops the payment.
  const readFresh = async () => {
    const r = await q.refetch();
    if (r.isError || !r.data) throw new PayStop("The dues could not be read again just now, so nothing was paid. Try again when the list loads.");
    return r.data;
  };
  const financeDoc = (id: string) => api<PaymentDoc>(`/c/${companyId}/finance/payments/${id}`);
  // Approve exactly this payment at exactly this version; nothing is made in its place.
  const approveExact = (id: string, version: number) => api(`/c/${companyId}/finance/payments/${id}/approve`, { method: "POST", body: { version } });
  const busy = useRef(false);
  const narration = (gangName: string, n: number) => `${gangName}: wages of ${n} rake bills, ${dmy(from)} to ${dmy(to)}`;
  // Make (or, with the same key and body, get back) the intent's payment, check Finance's copy of it
  // against the intent, and approve that payment only.
  // HT-18: every approval from this screen goes through this one final check, against Finance's copy
  // and the settlement read now: the payment is this operation's (its id), still a draft at the
  // version read, for this branch, supplier, account, amount, instrument and allocations; the amount is
  // what the allocations add up to; each bill still owes what it allocates after every other draft's
  // reservation (this payment's own reservation only is left out); no other draft covers its bills.
  // Finance is read again right before the approval, and that exact version is approved. Finance's
  // approve does not yet check the version it is given (owner Cursor), so the approved payment is read
  // back and any difference is reported at once.
  // HT-19: the version approved is the one the operator reviewed (reviewed), never a newer one read
  // on the way, even with the same amounts. An already posted payment counts as done only when it is
  // exactly this one (identity, branch, supplier, account, date, mode, instrument, allocations and no
  // tax withheld); the approved copy must read back as posted and the same, or it is reported as
  // cancelled, changed or unknown. Nothing is made in its place.
  // HT-21: every Finance read names the payment it was asked for; another id stops what is being done.
  const readPayment = async (id: string) => {
    const doc = await financeDoc(id);
    if (!doc || doc.id !== id) throw new PayStop("Finance answered another payment; nothing was approved.");
    return doc;
  };
  // HT-21: one verified outcome for a payment Finance shows as approved, for Pay, Resume, a known id and
  // Approve alike: it is this payment only when its body is at hand (and, for an intent, is the one its
  // fingerprint names by the same operator) and Finance's copy matches it in every detail, tax withheld
  // included. A posted status alone is never a match, and the intent stays as evidence otherwise.
  const postedOutcome = async (doc: PaymentDoc, body: PayBody | undefined, intent?: PayIntent) => {
    if (!body) throw new PayStop("That payment is approved in Finance, but what it was made from is not on this page any more, so it cannot be checked here. Check it in Finance; the note stays until you forget it.");
    if (intent && (intent.actor !== actor || await fingerprint(body) !== intent.sig)) throw new PayStop("That payment is approved in Finance, but it is not the payment this note was made for. Check it in Finance; nothing was changed.");
    const d = paymentDiffers(doc, body);
    if (d.length > 0) throw new PayStop(`That payment is already approved in Finance, but it differs in ${d.join(", ")} from what was checked. Check it in Finance now.`);
  };
  // HT-22: an intent-based approval is sent only while that intent is still the live one, checked right
  // before the approval goes. Forgotten or replaced meanwhile: nothing is approved, any replacement is
  // left as it is, and the draft stays for review.
  const stillLive = (intent: PayIntent, id: string) => {
    const live = intentStore.current(storeKey);
    return !!live && live.key === intent.key && live.actor === intent.actor && live.sig === intent.sig && (!live.paymentId || live.paymentId === id);
  };
  const finalApprove = async (id: string, body: PayBody, reviewed: number, intent?: PayIntent) => {
    const doc = await readPayment(id);
    if (doc.status === "posted") {
      await postedOutcome(doc, body, intent);
      return "posted" as const;
    }
    if (doc.status === "cancelled") throw new PayStop("That payment was cancelled in Finance; nothing was approved.");
    if (doc.status !== "draft") throw new PayStop("That payment is no longer a draft in Finance; nothing was approved.");
    if (doc.version !== reviewed) throw new PayStop(`That payment changed in Finance after it was checked (version ${reviewed} → ${doc.version}); nothing was approved. Check it again.`);
    const diff = paymentDiffers(doc, body);
    if (diff.length > 0) throw new PayStop(`Finance's payment differs in ${diff.join(", ")}; it was not approved. Check it in Finance.`);
    if (doc.branch.id !== branch) throw new PayStop("That payment is for another branch; nothing was approved.");
    if (paise(body.amount) !== body.allocations.reduce((t, a) => t + paise(a.amount), 0)) throw new PayStop("That payment's amount is not what its bills add up to; nothing was approved.");
    await checkStillDue(body, { id });
    const again = await readPayment(id);
    if (again.version !== reviewed || again.status !== "draft" || paymentDiffers(again, body).length > 0) throw new PayStop("That payment changed in Finance while it was being checked; nothing was approved. Check it again.");
    if (intent && !stillLive(intent, id)) throw new PayStop("This payment was set aside or replaced from another tab just before it was approved. Nothing was approved; the draft is listed under Draft payments for you to check.");
    try {
      await approveExact(id, reviewed);
    } catch (e) {
      // A refusal is Finance's answer; no answer (or a server failure) may still have approved it, so
      // what Finance holds now is read back and reported. Nothing more is made.
      if (e instanceof ApiError && e.status < 500) throw e;
    }
    let done: PaymentDoc;
    try { done = await readPayment(id); } catch (e) { if (e instanceof PayStop) throw e; throw new PayStop("The approval was sent, but the payment could not be read back. Check it in Finance before doing anything else; nothing more is made."); }
    if (done.status === "cancelled") throw new PayStop("The approval was sent, but Finance shows the payment cancelled. Check it in Finance; nothing more is made.");
    if (done.status !== "posted") throw new PayStop("The approval was sent, but Finance does not show the payment approved yet. Check it in Finance; nothing more is made.");
    if (paymentDiffers(done, body).length > 0) throw new PayStop("The payment was approved, but Finance's approved copy differs from what was checked (it was edited at the same moment). Check it in Finance now.");
    return "approved" as const;
  };
  // Make (or, with the same key and body, get back) the intent's payment, check Finance's copy of it
  // against the intent, and approve that payment only.
  const makeAndApprove = async (intent: PayIntent, body: PayBody, gangName: string, touching: string[] = []) => {
    const made = await api<{ id: string }>(`/c/${companyId}/finance/payments`, { method: "POST", headers: { "Idempotency-Key": intent.key },
      body: { kind: "payment", ...body, narration: narration(gangName, body.allocations.length) } });
    // HT-20: recording the payment made continues this very intent only while it is still live; after
    // Forget or a replacement nothing is approved, and the draft made is left for a deliberate review.
    if (!intentStore.continueWith(storeKey, intent, made.id)) throw new PayStop("This payment was set aside or replaced from another tab while it was being made. Nothing was approved; the draft made is listed under Draft payments for you to check.");
    // A draft over a ticked bill that is not this intent's own payment stops the approval.
    if (touching.some((id) => id !== made.id)) throw new PayStop("Another draft payment also covers a ticked bill, so nothing was approved. Check the drafts below or in Finance.");
    const doc = await readPayment(made.id);
    if (doc.status === "cancelled") { intentStore.clear(storeKey, intent.key, made.id); throw new PayStop("That payment was cancelled in Finance; nothing was approved."); }
    // The draft just made (or got back by its key) is checked against the intent at this version, and only this version is approved.
    const made0 = doc.status === "draft" ? paymentDiffers(doc, body) : [];
    if (made0.length > 0) throw new PayStop(`Finance's payment differs in ${made0.join(", ")}; it was not approved. Check it in Finance.`);
    await finalApprove(made.id, body, doc.version, intent);
    intentStore.clear(storeKey, intent.key, made.id);
  };
  // Pay: make one payment for the bills ticked now and approve that payment only (HT-05, HT-07).
  const pay = useMutation({
    mutationFn: async (shown: Settlement) => {
      if (busy.current) throw new BusyStop("A payment is already being made.");
      if (!actor) throw new PayStop("Your sign-in could not be read just now, so nothing was paid. Try again.");
      busy.current = true;
      try {
        const chosenIds = shown.bills.filter((b) => pick[b.id]).map((b) => b.id);
        const fresh = await readFresh();
        const changed = settlementChanges(shown, fresh, chosenIds);
        if (changed.length > 0) throw new PayStop(`Nothing was paid: ${changed.join("; ")}. Check the list and tick again.`);
        const chosen = fresh.bills.filter((b) => chosenIds.includes(b.id) && Number(b.payable ?? b.due) > 0);
        if (chosen.length === 0) throw new PayStop("Tick the bills to pay. Bills already paid meanwhile are left out.");
        const amount = chosen.reduce((t, b) => t + paise(b.payable ?? b.due), 0) / 100;
        const inst = instrumentOf(mode, instNo, instDate);
        if (typeof inst === "string") throw new PayStop(`${inst} Nothing was paid.`);
        const body: PayBody = { branchId: branch, partyId: fresh.supplierId, accountId: account, date: today(), amount: amount.toFixed(2), mode, ...inst, reference: ref || `Gang settlement ${dmy(from)} to ${dmy(to)}`,
          allocations: chosen.map((b) => ({ docId: b.purchaseBillId, amount: b.payable ?? b.due })) };
        const sig = await fingerprint(body);
        let kept = intentStore.read(storeKey, actor);
        // An earlier intent that is finished in Finance (approved or cancelled) is forgotten.
        let keptDoc: PaymentDoc | null = null;
        if (kept?.paymentId) {
          const doc = await readPayment(kept.paymentId);
          if (doc.status === "posted" || doc.status === "cancelled") {
            // HT-19, HT-21: a posted payment counts as the one ticked now only through the one verified outcome.
            if (kept.sig === sig && doc.status === "posted") {
              await postedOutcome(doc, body, kept);
              intentStore.clear(storeKey, kept.key, kept.paymentId);
              return { resumed: true };
            }
            if (doc.status === "posted") {
              // Another payment's intent, approved in Finance: it is checked against its own body before it is forgotten.
              await postedOutcome(doc, memoryBodies.get(bodyKey(storeKey, kept.key)), kept);
            }
            intentStore.clear(storeKey, kept.key, kept.paymentId);
            kept = null;
          } else keptDoc = doc;
        }
        if (kept && kept.sig !== sig) {
          bump((n) => n + 1);
          throw new PayStop("An earlier payment from this screen did not finish, and it is not the one ticked now. Nothing was paid. Use Resume previous payment to finish exactly that one, or check it under Draft payments or in Finance.");
        }
        if (kept?.paymentId) {
          // The same payment as ticked now, made earlier: approved through the one final check, at the version read.
          if (!keptDoc || paymentDiffers(keptDoc, body).length > 0) throw new PayStop("The earlier payment from this screen differs from the one ticked now in Finance. Nothing was paid; check it in Finance.");
          await finalApprove(kept.paymentId, body, keptDoc.version, kept);
          intentStore.clear(storeKey, kept.key, kept.paymentId);
          return { resumed: true };
        }
        // HT-11: a draft already allocated to a ticked bill is never approved from Pay, unless it is this
        // very intent's own payment, known by its request key (made before a lost answer). Any other
        // draft stops Pay before anything is sent, so no second payment is made beside it.
        const touching = (fresh.drafts ?? []).filter((d) => d.bills.some((b) => chosenIds.includes(b)));
        const own = kept ? touching.find((d) => isOwn(d, { key: kept.key })) : undefined;
        if (touching.some((d) => d !== own)) throw new PayStop("A draft payment already covers a ticked bill. Check it below and approve it there or in Finance; nothing was paid.");
        if (kept && own) {
          if (!intentStore.continueWith(storeKey, kept, own.paymentId)) throw new PayStop("Another payment from this screen replaced this one meanwhile (another tab). Nothing was approved.");
          await finalApprove(own.paymentId, body, own.version ?? -1, { ...kept, paymentId: own.paymentId });
          intentStore.clear(storeKey, kept.key, own.paymentId);
          return { resumed: true };
        }
        const intent: PayIntent = kept ?? { sig, key: crypto.randomUUID(), actor };
        if (!intentStore.write(storeKey, intent)) throw new PayStop("Another payment from this screen is in progress (another tab). Nothing was paid; check the drafts below.");
        memoryBodies.set(bodyKey(storeKey, intent.key), body);
        await makeAndApprove(intent, body, fresh.gang, touching.map((d) => d.paymentId));
        return { resumed: !!kept };
      } finally {
        busy.current = false;
      }
    },
    onSuccess: (r) => { toast.success(r.resumed ? "The payment made for these bills is approved." : "One payment made for the ticked bills."); setPick({}); refresh(); },
    // A failure keeps the ticks and the stored intent: Pay again with the same ticks resumes that payment only.
    onError: (e) => { toast.error(payMessage(e)); if (!(e instanceof BusyStop)) refresh(); },
  });
  // HT-10: before an earlier payment is finished, its bills are read again. It goes ahead only if the
  // supplier, the account and every bill are as it was prepared, each bill still owes at least what it
  // allocates, and no other draft covers them. A draft that is exactly this payment (its own, made
  // before a lost answer) is not counted against it. Each stop says why, and nothing is made.
  // HT-11: a draft is this payment only by identity: its payment id, or the request key this screen
  // sent (Finance answers it only to the user who made it). Equal values never make it this payment.
  const isOwn = (d: DraftPay, own: { id?: string; key?: string }) => (!!own.id && d.paymentId === own.id) || (!!own.key && d.requestKey === own.key);
  const checkStillDue = async (body: PayBody, ownRef: { id?: string; key?: string } = {}): Promise<DraftPay | undefined> => {
    const fresh = await readFresh();
    if (body.branchId !== branch) throw new PayStop("The earlier payment was for another branch; nothing was paid.");
    if (fresh.supplierId !== body.partyId) throw new PayStop("The gang's supplier changed since the earlier payment was prepared; nothing was paid. Forget it and tick the bills again.");
    if (!cash.some((a) => a.id === body.accountId)) throw new PayStop("The account the earlier payment was to use is not a cash or bank account you can use here now; nothing was paid.");
    const inst = instrumentOf(body.mode, body.instrumentNo, body.instrumentDate);
    if (typeof inst === "string") throw new PayStop(`The earlier payment's instrument is not valid: ${inst} Nothing was paid.`);
    const own = (fresh.drafts ?? []).find((d) => isOwn(d, ownRef));
    const bills = new Set(body.allocations.map((a) => a.docId));
    const other = (fresh.drafts ?? []).find((d) => d !== own && (d.allocations ?? []).some((a) => bills.has(a.docId)));
    if (other) throw new PayStop(`Another draft payment (₹${other.amount}${other.createdBy ? `, made by ${other.createdBy}` : ""}) also covers a bill of the earlier payment; nothing was paid. Check the drafts below or in Finance.`);
    for (const a of body.allocations) {
      const b = fresh.bills.find((x) => x.purchaseBillId === a.docId);
      if (!b) throw new PayStop("A bill of the earlier payment is no longer in this gang's week; nothing was paid. Forget it and tick the bills again.");
      const mine = own ? paise((own.allocations ?? []).find((x) => x.docId === a.docId)?.amount) : 0;
      const left = Math.min(paise(b.due), paise(b.payable ?? b.due) + mine);
      if (paise(a.amount) > left) throw new PayStop(`Bill ${b.entryNo} now owes ₹${(left / 100).toFixed(2)}, less than the ₹${a.amount} the earlier payment was for (it was paid or changed meanwhile). Nothing was paid: forget it and tick the bills again.`);
    }
    return own;
  };
  // Resume previous payment (HT-07): finishes exactly the earlier intent of this operator, with the
  // body it sent (this page only), never the bills ticked now.
  const resume = useMutation({
    mutationFn: async ({ gangName, shown }: { gangName: string; shown: PayIntent }) => {
      if (busy.current) throw new BusyStop("A payment is already being made.");
      busy.current = true;
      try {
        const kept = intentStore.read(storeKey, actor);
        if (!kept) throw new PayStop("There is no earlier payment from this screen to resume.");
        // HT-21: the press is for the payment shown; one replaced meanwhile (another tab) is left as it is.
        if (kept.key !== shown.key || kept.sig !== shown.sig || (shown.paymentId && kept.paymentId !== shown.paymentId))
          throw new PayStop("The earlier payment shown was replaced meanwhile (another tab). Nothing was done; check the one shown now.");
        const body = memoryBodies.get(bodyKey(storeKey, kept.key));
        if (kept.paymentId) {
          let doc: PaymentDoc;
          try { doc = await readPayment(kept.paymentId); } catch (e) { if (e instanceof PayStop) throw e; throw new PayStop("That earlier payment could not be read in Finance just now. Nothing was done; the note stays. Try again."); }
          if (doc.status === "posted") {
            await postedOutcome(doc, body, kept);
            intentStore.clear(storeKey, kept.key, kept.paymentId);
            return "That earlier payment was already approved, exactly as it was made.";
          }
          if (doc.status === "cancelled") { intentStore.clear(storeKey, kept.key, kept.paymentId); throw new PayStop("That earlier payment was cancelled in Finance; nothing was approved."); }
          if (!body || await fingerprint(body) !== kept.sig || paymentDiffers(doc, body).length > 0)
            throw new PayStop("That earlier payment cannot be checked from this page. It is listed under Draft payments: approve or cancel it there or in Finance.");
          await finalApprove(doc.id, body, doc.version, kept);
          intentStore.clear(storeKey, kept.key, kept.paymentId);
          return "The earlier payment is approved.";
        }
        if (!body || await fingerprint(body) !== kept.sig)
          throw new PayStop("That earlier payment's details are not on this page any more. If it was made, it is listed under Draft payments; otherwise Forget it.");
        // HT-10, HT-11: not known to be made. A draft listed with this intent's own request key is its
        // payment (made before a lost answer): that exact payment is checked and approved, nothing is
        // made. Otherwise its bills must still be due and free of other drafts before the original key
        // is sent (Finance returns the payment if that key made one meanwhile).
        const own = await checkStillDue(body, { key: kept.key });
        if (own) {
          if (!intentStore.continueWith(storeKey, kept, own.paymentId)) throw new PayStop("Another payment from this screen replaced this one meanwhile (another tab). Nothing was approved.");
          await finalApprove(own.paymentId, body, own.version ?? -1, { ...kept, paymentId: own.paymentId });
          intentStore.clear(storeKey, kept.key, own.paymentId);
          return "The earlier payment is approved.";
        }
        await makeAndApprove(kept, body, gangName);
        return "The earlier payment is approved.";
      } finally {
        busy.current = false;
      }
    },
    onSuccess: (m) => { toast.success(m); refresh(); bump((n) => n + 1); },
    onError: (e) => { toast.error(payMessage(e)); if (!(e instanceof BusyStop)) { refresh(); bump((n) => n + 1); } },
  });
  const earlier = actor ? intentStore.read(storeKey, actor) : null;
  const earlierBody = earlier ? memoryBodies.get(bodyKey(storeKey, earlier.key)) : undefined;
  // Approve one draft shown in full: only if it is still there, at the same version, with the same
  // details and wholly within this list; a draft that vanished is never replaced (HT-05).
  const approveDraft = useMutation({
    mutationFn: async ({ shown }: { shown: DraftPay }) => {
      // HT-14: Pay, Resume and Approve share one guard, claimed at once, so no two run together.
      if (busy.current) throw new BusyStop("A payment is already being made.");
      busy.current = true;
      try {
      const fresh = await readFresh();
      const now = (fresh.drafts ?? []).find((d) => d.paymentId === shown.paymentId);
      if (!now) throw new PayStop("That draft payment is no longer waiting (cancelled or approved in Finance). Nothing was approved or made.");
      if (now.version !== shown.version || now.amount !== shown.amount || allocKey(now.allocations ?? []) !== allocKey(shown.allocations ?? []) || now.accountId !== shown.accountId || now.mode !== shown.mode
        || (now.instrumentNo ?? "") !== (shown.instrumentNo ?? "") || (now.instrumentDate ?? "") !== (shown.instrumentDate ?? ""))
        throw new PayStop("That draft payment changed since it was shown. Check it again; nothing was approved.");
      if (!now.complete) throw new PayStop("That payment also covers bills not shown here. Approve it in Finance.");
      // HT-11: the same protection as Pay and Resume: its bills still owe what it allocates, and no
      // other draft covers them; this draft is itself by its payment id only.
      // HT-18: the draft as shown is what must be approved; Finance's copy is held to it in the final check.
      const body: PayBody = { branchId: branch, partyId: now.partyId ?? "", accountId: now.accountId ?? "", date: now.date, amount: now.amount ?? "0", mode: now.mode ?? "cash",
        instrumentNo: now.instrumentNo ?? "", instrumentDate: now.instrumentDate ?? "", reference: now.reference ?? "", allocations: (now.allocations ?? []).map((a) => ({ docId: a.docId, amount: a.amount })) };
      // HT-19: only the version the operator reviewed on screen is approved.
      if (shown.version === undefined) throw new PayStop("That draft payment's version is not known here. Approve it in Finance.");
      if (await finalApprove(now.paymentId, body, shown.version) === "posted") throw new PayStop("That draft payment was already approved meanwhile. Nothing more was approved.");
      } finally {
        busy.current = false;
      }
    },
    onSuccess: () => { toast.success("That payment is approved."); refresh(); },
    onError: (e) => { toast.error(payMessage(e)); if (!(e instanceof BusyStop)) refresh(); },
  });
  if (!allowed) return <NoAccess />;
  // HT-10: while a payment is being made or resumed, what it was made from stays as sent.
  const frozen = pay.isPending || resume.isPending || approveDraft.isPending;
  const canPay = can(perms, "finance.payment", "APPROVE");
  return (
    <div className="space-y-4">
      <PageHeader title="Gang weekly settlement" description="Each rake makes its own gang wage bill. Pick a gang and a week, tick its due bills and pay them together: one Finance payment allocated to each bill, so every rake's bill shows it paid. TDS under section 194C, if due, is shown in the TDS 194C guide; deduct it in Finance." />
      <div className="flex flex-wrap items-end gap-3">
        {/* HT-12: while a payment is being made, resumed or approved, its branch, gang and week stay as sent. */}
        <BranchPick value={branch} onChange={setBranch} disabled={frozen} />
        <Field label="Gang" htmlFor="hgs-g"><Select id="hgs-g" value={gang} disabled={frozen} onChange={(e) => setGang(e.target.value)}><option value="">Choose</option>{(setup.data?.gangs ?? []).map((g) => <option key={g.id} value={g.id}>{g.code} · {g.name}</option>)}</Select></Field>
        <Field label="Week from" htmlFor="hgs-f"><Input id="hgs-f" type="date" value={from} max={to} disabled={frozen} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label="To" htmlFor="hgs-t"><Input id="hgs-t" type="date" value={to} min={from} disabled={frozen} onChange={(e) => setTo(e.target.value)} /></Field>
      </div>
      {gang && (
        <Loaded query={q}>
          {(d) => (
            <Card className="overflow-x-auto p-3">
              <h2 className="mb-2 font-medium">{d.gang}: billed ₹{d.total}, paid ₹{d.paid}, due ₹{d.due}</h2>
              {d.financeHidden && <p className="mb-2 text-xs text-muted-foreground" data-finance-hidden="">Payment details are shown to users with the Finance payment right at this branch.</p>}
              <Table>
                <THead><tr><TH /><TH>Date</TH><TH>Rake</TH><TH>Bill</TH><TH>Amount ₹</TH><TH>Paid ₹</TH><TH>Due ₹</TH><TH>Payments</TH></tr></THead>
                <tbody>{d.bills.length === 0 ? <TR><TD colSpan={8} className="text-muted-foreground">No wage bill in these dates.</TD></TR> : d.bills.map((b) => (
                  <TR key={b.id} data-gang-bill={b.entryNo}><TD>{/* HT-14: a bill wholly reserved by a draft payment is not ticked again. */}
                    {Number(b.payable ?? b.due) > 0 && <input type="checkbox" aria-label={`Pay ${b.entryNo}`} disabled={frozen} checked={!!pick[b.id]} onChange={(e) => setPick({ ...pick, [b.id]: e.target.checked })} />}</TD>
                    <TD>{dmy(b.date)}</TD><TD>Rake {b.rakeNo} · {b.rrNo}</TD><TD><Link className="underline" href={href(`purchase/bills/${b.purchaseBillId}`)}>{b.purchaseBillNo ?? b.entryNo}</Link></TD>
                    <TD className="tabular-nums">{b.total}</TD><TD className="tabular-nums">{b.paid}</TD><TD className="tabular-nums">{b.due}{Number(b.pending ?? 0) > 0 ? <span className="block text-xs text-amber-600" data-pending={b.entryNo}>₹{b.pending} in a draft payment, not yet paid</span>
                      : b.awaiting && d.financeHidden ? <span className="block text-xs text-amber-600" data-awaiting={b.entryNo}>A payment waits for approval</span> : null}</TD>
                    <TD className="text-xs">{b.payments.join("; ") || "—"}
                      {/* HT-13: how the due is made, as Finance reckons it. */}
                      {(Number(b.credited ?? 0) > 0 || Number(b.withheld ?? 0) > 0 || Number(b.pending ?? 0) > 0) && <span className="block text-muted-foreground" data-breakdown={b.entryNo}>
                        ₹{b.total} − paid ₹{b.paid}{Number(b.credited ?? 0) > 0 ? ` − credit notes ₹${b.credited}` : ""}{Number(b.withheld ?? 0) > 0 ? ` − withheld on the bill ₹${b.withheld}` : ""} = due ₹{b.due}
                        {b.payable !== undefined && b.payable !== "" ? `; in drafts ₹${b.pending ?? "0.00"}, free to pay ₹${b.payable}` : ""}</span>}</TD></TR>
                ))}</tbody>
              </Table>
              {canPay && d.canPay !== false && earlier && (
                <div className="mt-3 space-y-2 rounded-md border p-2 text-sm" data-earlier-payment="">
                  <p>An earlier payment from this screen did not finish{earlierBody ? `: ${earlierBody.allocations.length} bill${earlierBody.allocations.length === 1 ? "" : "s"}, ₹${earlierBody.amount}, ${earlierBody.mode}${instrumentText(earlierBody)}` : ""}. Pay never finishes it for other bills.</p>
                  {earlierBody && <ul className="list-disc pl-4 text-xs" data-earlier-bills="">{earlierBody.allocations.map((a) => {
                    const b = d.bills.find((x) => x.purchaseBillId === a.docId);
                    return <li key={a.docId}>{b ? `${b.purchaseBillNo ?? b.entryNo} (rake ${b.rakeNo})` : "A bill no longer listed"}: ₹{a.amount}</li>;
                  })}</ul>}
                  <div className="flex gap-2">
                    <Button size="sm" variant="outline" loading={resume.isPending} disabled={frozen} onClick={() => { if (!busy.current && earlier) resume.mutate({ gangName: d.gang, shown: earlier }); }}>Resume previous payment</Button>
                    <Button size="sm" variant="ghost" disabled={frozen} onClick={() => { if (!busy.current && earlier) { intentStore.clear(storeKey, earlier.key, earlier.paymentId); bump((n) => n + 1); } }}>Forget it</Button>
                  </div>
                </div>
              )}
              {canPay && actor && intentStore.localOnly(storeKey)?.actor === actor && <p className="mt-2 text-xs text-amber-700" data-local-intent="">
                An earlier payment from this page could not be kept in the browser's storage, and another tab has started a payment since. This page leaves that one as it is; if the earlier one was made, it is listed under Draft payments or in Finance.</p>}
              {canPay && d.canPay !== false && Number(d.due) > 0 && (
                <div className="mt-3 flex flex-wrap items-end gap-3 border-t pt-3">
                  <Field label="Pay from" htmlFor="hgs-a"><Select id="hgs-a" value={account} disabled={frozen} onChange={(e) => setAccount(e.target.value)}><option value="">Choose</option>{cash.map((a) => <option key={a.id} value={a.id}>{a.code} · {a.name}</option>)}</Select></Field>
                  <Field label="Mode" htmlFor="hgs-m"><Select id="hgs-m" value={mode} disabled={frozen} onChange={(e) => setMode(e.target.value)}>{["cash", "transfer", "upi", "cheque"].map((m) => <option key={m} value={m}>{m}</option>)}</Select></Field>
                  {mode !== "cash" && <>
                    <Field label={mode === "cheque" ? "Cheque number" : "Instrument number"} htmlFor="hgs-in"><Input id="hgs-in" value={instNo} maxLength={40} disabled={frozen} onChange={(e) => setInstNo(e.target.value)} /></Field>
                    <Field label={mode === "cheque" ? "Cheque date" : "Instrument date"} htmlFor="hgs-id"><Input id="hgs-id" type="date" value={instDate} disabled={frozen} onChange={(e) => setInstDate(e.target.value)} /></Field>
                  </>}
                  <Field label="Reference" htmlFor="hgs-r"><Input id="hgs-r" value={ref} disabled={frozen} onChange={(e) => setRef(e.target.value)} /></Field>
                  <Button loading={pay.isPending} disabled={frozen} onClick={() => { if (!busy.current) pay.mutate(d); }}>Pay ticked bills in one payment</Button>
                </div>
              )}
              {(d.drafts ?? []).length > 0 && (
                <div className="mt-3 space-y-2 border-t pt-3" data-draft-payments="">
                  <h3 className="text-sm font-medium">Draft payments waiting for approval</h3>
                  {(d.drafts ?? []).map((x) => (
                    <div key={x.paymentId} className="rounded-md border p-2 text-sm" data-draft-payment={x.paymentId}>
                      <div>₹{x.amount} to {x.party} from {x.account}, {x.mode}{instrumentText(x)}{x.reference ? `, ${x.reference}` : ""}, dated {dmy(x.date)}; made by {x.createdBy}.</div>
                      <ul className="list-disc pl-5 text-xs">{(x.allocations ?? []).map((a) => <li key={a.docId}>Bill {a.billNo}: ₹{a.amount}{a.listed ? "" : " (not in this list)"}</li>)}</ul>
                      {x.complete && canPay && d.canPay !== false
                        ? <Button size="sm" variant="outline" className="mt-1" loading={approveDraft.isPending} disabled={frozen}
                            onClick={() => { if (!busy.current) approveDraft.mutate({ shown: x }); }}>Approve this payment</Button>
                        : <p className="text-xs text-muted-foreground">It also covers bills not in this list, or another supplier or branch: approve or cancel it in <Link className="underline" href={href(`finance/payments/${x.paymentId}`)}>Finance</Link>.</p>}
                    </div>
                  ))}
                </div>
              )}
            </Card>
          )}
        </Loaded>
      )}
    </div>
  );
}

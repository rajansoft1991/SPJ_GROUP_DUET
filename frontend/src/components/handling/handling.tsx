"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Lock, TrainFront } from "lucide-react";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { Loaded, fieldErrors } from "@/components/admin/shared";
import { can } from "@/lib/permissions";

/*
 * Handling & Transporting, H&T (local demo, plug-in module "handling"). A vendor's material comes by rake;
 * labour gangs unload each wagon Direct (straight into trucks) or Indirect (dumped on the railway
 * platform, then loaded into trucks). Trucks carry it to a warehouse or godown, where the business
 * holds it in custody for the vendor, or straight to the vendor's party. The business sells only the
 * service: the vendor is billed at the contract's rate (a tonne, a bag, a tonne-km or a trip, as the
 * place bills) and the gangs earn the Labour Charges Master rate. This screen shows the server's
 * checks and never decides them.
 */

type Opt = { id: string; name: string };
type Site = { id: string; code: string; name: string; kind: "rake_point" | "warehouse" | "godown"; active: boolean; railwayFreeHours?: number | null; capacityMt?: string | null };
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
  contracts: { id: string; code: string; name: string; customerId: string; customer: string; validFrom: string; validTo: string | null; freeHours: number; transportGst: string; active: boolean; transportExempt?: boolean; handlingExempt?: boolean; workOrderNo?: string | null;
    rates: { serviceId: string; service: string; kind: string; basis: string; clientRate: string }[] }[];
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
};

const KIND: Record<string, string> = { rake_point: "Rake point", warehouse: "Warehouse", godown: "Godown" };
const OP: Record<string, string> = { direct: "Direct", indirect: "Indirect" };
const BASIS: Record<string, string> = { MT: "a tonne", BAG: "a bag", MTKM: "a tonne-km", TRIP: "a trip", NOS: "a unit", MTDAY: "a tonne a day", MTMONTH: "a tonne a month" };
const UNIT: Record<string, string> = { MT: "MT", BAG: "bags", MTKM: "MT-km", TRIP: "trips", NOS: "units", MTDAY: "tonne-days", MTMONTH: "tonne-months" };
const addDays = (iso: string, n: number) => { const d = new Date(`${iso}T00:00:00Z`); d.setUTCDate(d.getUTCDate() + n); return d.toISOString().slice(0, 10); };
const dmy = (v: string | null | undefined) => (v ? v.split("-").reverse().join("/") : "—");
const VKIND: Record<string, string> = { own: "Own", transporter: "Local transporter's", direct: "Direct (owner)", vendor: "Vendor's" };
const RLY: Record<string, string> = { demurrage: "Demurrage", wharfage: "Wharfage" };
const TRIP_COST: Record<string, string> = { diesel: "Diesel", driver: "Driver", toll: "Toll", repair: "Repair", other: "Other trip cost" };
const today = () => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
const istInput = (v: string) => (v ? `${v}:00+05:30` : "");
const showTime = (v: string | null) => (v ? new Date(v).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false }) : "—");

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
const EWAY_FIELDS: FormField[] = [
  { name: "goodsValue", label: "Goods value ₹ (vendor's)" }, { name: "ewayBillNo", label: "E-way bill no" },
  { name: "ewayExempt", label: "No goods value: why no e-way bill", type: "select", options: EWAY_EXEMPT }, { name: "ewayExemptNote", label: "Reason (for Other)" },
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
function BranchPick({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { company } = useCompany();
  return (
    <div className="max-w-xs">
      <Field label="Branch" htmlFor="hd-branch">
        <Select id="hd-branch" value={value} onChange={(e) => onChange(e.target.value)}>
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
const YES_NO = [{ value: "yes", label: "Yes" }, { value: "no", label: "No" }];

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
                  <div key={s.id} className="text-sm" data-site={s.code}><code>{s.code}</code> · {s.name} <Badge tone="outline">{KIND[s.kind]}</Badge>{s.railwayFreeHours != null ? ` · railway free time ${s.railwayFreeHours} h` : ""}{s.capacityMt ? ` · room ${s.capacityMt} MT` : ""}<ActiveToggle kind="sites" id={s.id} active={s.active} edit={change} /></div>
                ))}
                {edit && <QuickForm id="hs-site" button="Add place" extra={{ branchId: branch }} submit={post("sites")} onDone={refresh} fields={[
                  { name: "code", label: "Code", upper: true }, { name: "name", label: "Name" },
                  { name: "kind", label: "Kind", type: "select", options: [{ value: "rake_point", label: "Rake point" }, { value: "warehouse", label: "Warehouse" }, { value: "godown", label: "Godown" }] },
                  { name: "railwayFreeHours", label: "Railway free hours (rake point)", type: "number", int: true },
                  { name: "capacityMt", label: "Room in MT (warehouse or godown)" },
                ]} />}
              </Card>
              <Card className="p-3" id="gang-types" data-master="gang-types">
                <h2 className="mb-2 font-medium">Labour gang group types</h2>
                {d.gangTypes.length === 0 ? <p className="text-sm text-muted-foreground">No group type yet.</p> : d.gangTypes.map((t) => (
                  <div key={t.id} className="text-sm"><code>{t.code}</code> · {t.name}<ActiveToggle kind="gang-types" id={t.id} active={t.active} edit={change} /></div>
                ))}
                {edit && <QuickForm id="hs-gt" button="Add group type" submit={post("gang-types")} onDone={refresh} fields={[{ name: "code", label: "Code", upper: true }, { name: "name", label: "Name" }]} />}
              </Card>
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
          { value: "storage", label: "Storage in custody" }, { value: "wh_loading", label: "Warehouse loading (out of custody)" }, { value: "wh_transport", label: "Warehouse to party transport" },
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
      <p className="mb-2 text-xs text-muted-foreground">Each place bills its own way: a tonne or a bag for unloading; a tonne, a tonne-km, a bag or a trip for transport; a tonne a day or a month for storage; a unit, tonne, bag or trip for other services. Rates are before GST.</p>
      <DemoDefaults />
      {d.contracts.length === 0 ? <p className="text-sm text-muted-foreground">No contract yet.</p> : d.contracts.map((c) => (
        <div key={c.id} className="mb-2 text-sm" data-contract={c.code}>
          <div><code>{c.code}</code> · {c.name} · {c.customer} · from {c.validFrom.split("-").reverse().join("/")}{c.validTo ? ` to ${c.validTo.split("-").reverse().join("/")}` : ""} · {c.freeHours} free hours · transport {c.transportExempt ? "exempt from GST" : c.transportGst === "rcm" ? "GTA under RCM (separate bill, no tax)" : "GST charged"}{c.handlingExempt ? " · handling and storage exempt" : ""}{c.workOrderNo ? ` · WO ${c.workOrderNo}` : ""}<ActiveToggle kind="contracts" id={c.id} active={c.active} edit={change} /></div>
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
          <Field label="Handling and storage exempt (agricultural produce)" htmlFor="hc-hex">
            <Select id="hc-hex" value={f.handlingExempt ? "yes" : "no"} onChange={(e) => setF({ ...f, handlingExempt: e.target.value === "yes" })}><option value="no">No</option><option value="yes">Yes, no GST</option></Select>
          </Field>
          <Field label="Transport GST" htmlFor="hc-gst" error={fe.transportGst}>
            <Select id="hc-gst" value={f.transportGst} onChange={(e) => setF({ ...f, transportGst: e.target.value })}>
              <option value="forward">GST charged on the bill (service item rate)</option>
              <option value="rcm">GTA under reverse charge (vendor pays 5%; vendor must have a GSTIN)</option>
            </Select>
          </Field>
          {d.services.filter((s) => s.active).map((s) => {
            const r = rates[s.id] ?? { basis: s.kind === "transport" || s.kind === "wh_transport" ? "MTKM" : s.kind === "storage" ? "MTDAY" : s.kind === "other" ? "NOS" : "MT", clientRate: "" };
            const bases = s.kind === "direct" || s.kind === "indirect" || s.kind === "wh_loading" ? ["MT", "BAG"] : s.kind === "storage" ? ["MTDAY", "MTMONTH"] : s.kind === "other" ? ["NOS", "MT", "BAG", "TRIP"] : ["MT", "MTKM", "BAG", "TRIP"];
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

type JobRow = { id: string; no: number; rrNo: string; customer: string; site: string; goods: string; wagons: number; rrQty: string; unloaded: string; placedAt: string; status: string; invoiceNo: string | null; billBy?: string | null };

const STATUS_TONE: Record<string, "primary" | "success" | "warning" | "neutral"> = { open: "primary", closed: "warning", billed: "success", cancelled: "neutral" };

export function HandlingRakesView({ mode = "work" }: { mode?: "work" | "bill" }) {
  const { href, perms } = useCompany();
  const allowed = useAllowed(mode === "bill" ? "handling.bill" : "handling.job");
  const [branch, setBranch] = useBranch();
  const [status, setStatus] = useState(mode === "bill" ? "closed" : "open");
  const q = useHandling<{ jobs: JobRow[] }>(`jobs?branch=${branch}&status=${status}`, allowed && !!branch);
  const setup = useHandling<Setup>(`setup?branch=${branch}`, allowed && !!branch && mode === "work");
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      {mode === "bill" ? (
        <PageHeader title="H&T billing" description="Closed rakes waiting for the vendor's bill. A rake opens its work and the bill it will make: unloading and transport at the contract's rates, with GST." />
      ) : (
        <PageHeader title="Rakes" description="Each vendor rake at a rake point: its wagons, Direct and Indirect unloading by gang, and the trucks loaded from the wagons or the platform." />
      )}
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="Status" htmlFor="hr-status">
          <Select id="hr-status" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="">All</option><option value="open">Open</option><option value="closed">Closed, to bill</option><option value="billed">Billed</option><option value="cancelled">Cancelled</option>
          </Select>
        </Field>
      </div>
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
      {mode === "work" && can(perms, "handling.job", "CREATE") && setup.data && <OpenRake setup={setup.data} branch={branch} />}
    </div>
  );
}

function OpenRake({ setup: d, branch }: { setup: Setup; branch: string }) {
  const { call, refresh } = useHandlingCall();
  const [f, setF] = useState({ contractId: "", siteId: "", rrNo: "", placedAt: "" });
  const [wagons, setWagons] = useState([{ wagonNo: "", goods: "", rrQty: "", rrBags: "" }]);
  const save = useMutation({
    mutationFn: () => call<{ id: string; no: number }>("jobs", "POST", { ...f, branchId: branch, placedAt: istInput(f.placedAt),
      wagons: wagons.filter((w) => w.wagonNo).map((w) => ({ ...w, rrBags: w.rrBags ? Number(w.rrBags) : null })) }),
    onSuccess: (r) => { toast.success(`Rake ${r.no} opened.`); setF({ contractId: "", siteId: "", rrNo: "", placedAt: "" }); setWagons([{ wagonNo: "", goods: "", rrQty: "", rrBags: "" }]); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <Card className="p-3">
      <h2 className="mb-2 font-medium">Open a rake</h2>
      <div className="grid gap-2 sm:grid-cols-4">
        <Field label="Vendor contract" htmlFor="or-con" error={fe.contractId}>
          <Select id="or-con" value={f.contractId} onChange={(e) => setF({ ...f, contractId: e.target.value })}>
            <option value="">Choose</option>{d.contracts.filter((c) => c.active).map((c) => <option key={c.id} value={c.id}>{c.code} · {c.customer}</option>)}
          </Select>
        </Field>
        <Field label="Rake point" htmlFor="or-site" error={fe.siteId}>
          <Select id="or-site" value={f.siteId} onChange={(e) => setF({ ...f, siteId: e.target.value })}>
            <option value="">Choose</option>{d.sites.filter((s) => s.kind === "rake_point").map((s) => <option key={s.id} value={s.id}>{s.code} · {s.name}</option>)}
          </Select>
        </Field>
        <Field label="RR no" htmlFor="or-rr" error={fe.rrNo}><Input id="or-rr" value={f.rrNo} onChange={(e) => setF({ ...f, rrNo: e.target.value.toUpperCase() })} /></Field>
        <Field label="Placed at" htmlFor="or-placed" error={fe.placedAt}><Input id="or-placed" type="datetime-local" value={f.placedAt} onChange={(e) => setF({ ...f, placedAt: e.target.value })} /></Field>
      </div>
      <h3 className="mt-3 text-sm font-medium">Wagons</h3>
      {wagons.map((w, i) => (
        <div key={i} className="grid gap-2 sm:grid-cols-4" data-wagon-row={i}>
          {(["wagonNo", "goods", "rrQty", "rrBags"] as const).map((k) => (
            <Field key={k} label={{ wagonNo: "Wagon no", goods: "Goods", rrQty: "RR MT", rrBags: "RR bags" }[k]} htmlFor={`or-w${i}-${k}`} error={fe[`wagons.${i}`]}>
              <Input id={`or-w${i}-${k}`} value={w[k]} onChange={(e) => setWagons(wagons.map((x, j) => (j === i ? { ...x, [k]: k === "wagonNo" ? e.target.value.toUpperCase() : e.target.value } : x)))} />
            </Field>
          ))}
        </div>
      ))}
      <div className="mt-2 flex gap-2">
        <Button size="sm" variant="outline" onClick={() => setWagons([...wagons, { wagonNo: "", goods: wagons[wagons.length - 1]?.goods ?? "", rrQty: "", rrBags: "" }])}>Add wagon row</Button>
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Open rake</Button>
        {fe.wagons && <span className="text-sm text-destructive">{fe.wagons}</span>}
      </div>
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
  const [released, setReleased] = useState("");
  const [reason, setReason] = useState("");
  if (!allowed) return <NoAccess />;
  return (
    <Loaded query={q}>
      {(j) => {
        const open = j.status === "open";
        const edit = open && can(perms, "handling.job", "EDIT");
        return (
          <div className="space-y-4">
            <PageHeader title={`Rake ${j.no} · RR ${j.rrNo}`} description={`${j.customer} at ${j.site}. Placed ${showTime(j.placedAt)}, released ${showTime(j.releasedAt)}${j.hoursAtSiding ? `, ${j.hoursAtSiding} hours at the siding` : ""}${j.lateHours ? ` (${j.lateHours} over ${j.freeHours} free hours)` : ""}.`} />
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone={STATUS_TONE[j.status]}>{j.status}</Badge>
              {j.invoiceNo && <span className="text-sm">Invoice {j.invoiceNo} · ₹{j.invoiceTotal}</span>}
              {j.transportInvoiceNo && <span className="text-sm">Transport bill (RCM) {j.transportInvoiceNo} · ₹{j.transportInvoiceTotal}</span>}
              <Link className="text-sm underline" href={href("handling/rakes")}>All rakes</Link>
              <Link className="text-sm underline" href={href(`handling/rakes/${j.id}/statement`)}>Rake statement for the vendor</Link>
            </div>
            {open && j.problems.length > 0 && <Alert tone="info" title="Before the rake can close">{j.problems.map((p) => <div key={p}>{p}</div>)}</Alert>}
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
              <h2 className="mb-2 font-medium">Where the goods stand (MT)</h2>
              <Table>
                <THead><tr><TH>Goods</TH><TH>RR</TH><TH>Direct</TH><TH>Indirect</TH><TH>In wagons</TH><TH>Direct not on truck</TH><TH>On platform</TH><TH>To warehouse/godown</TH><TH>To party</TH></tr></THead>
                <tbody>{j.position.map((p) => (
                  <TR key={p.goods} data-position={p.goods}><TD>{p.goods}</TD><TD className="tabular-nums">{p.rrQty}</TD><TD className="tabular-nums">{p.direct}</TD><TD className="tabular-nums">{p.indirect}</TD>
                    <TD className="tabular-nums">{p.inWagons}</TD><TD className="tabular-nums">{p.directOpen}</TD><TD className="tabular-nums">{p.onPlatform}</TD><TD className="tabular-nums">{p.toGodown}</TD><TD className="tabular-nums">{p.toParty}</TD></TR>
                ))}</tbody>
              </Table>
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
                  <p className="mt-1 text-xs text-muted-foreground">Goods on a truck to a warehouse or godown are in transit until this signed receipt: they are not held, billed for storage or delivered before it.</p>
                </div>
              )}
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
            <RailwayCharges jobId={jobId} job={j} />
            <OtherExpenses jobId={jobId} job={j} />
            <div className="flex flex-wrap items-end gap-3">
              {edit && (<>
                <Field label="Released at" htmlFor="rk-rel"><Input id="rk-rel" type="datetime-local" value={released} onChange={(e) => setReleased(e.target.value)} /></Field>
                <Button size="sm" variant="outline" loading={act.isPending} onClick={() => act.mutate({ path: "release", body: { releasedAt: istInput(released) } })}>Save release</Button>
              </>)}
              {open && can(perms, "handling.job", "APPROVE") && <Button size="sm" loading={act.isPending} onClick={() => act.mutate({ path: "close" })}>Close rake</Button>}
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
          <option value="godown">Warehouse or godown (custody)</option><option value="party">Vendor&apos;s party</option>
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

// ---------- Custody ----------

type Custody = {
  platform: { jobId: string; jobNo: number; rrNo: string; vendor: string; goods: string; quantity: string }[];
  godowns: { godownId: string; godown: string; customerId: string; vendor: string; goods: string; received: string; delivered: string; balance: string; bags?: number | null; inTransit?: string }[];
};
type Issue = { id: string; date: string; godown: string; vendor: string; goods: string; quantity: string; bags: number | null; truckNo: string; party: string; vendorOrder: string | null; cancelReason?: string | null;
  goodsValue?: string | null; ewayBillNo?: string | null; consigneeGstin?: string | null; vendorGstin?: string; podOn?: string | null; podBy?: string | null;
  whLoading?: boolean; whTransport?: boolean; km?: string | null; whBills?: string | null };
/** The warehouse services we did on a delivery, and the bills that billed them. */
const whText = (i: Issue) => {
  const parts = [i.whLoading ? "Loading" : "", i.whTransport ? `Transport ${i.km ?? ""} km` : ""].filter(Boolean);
  return parts.length === 0 ? "—" : `${parts.join(", ")}${i.whBills ? ` · billed ${i.whBills}` : " · not billed"}`;
};
type Move = { id: string; date: string; kind: "transfer" | "shortage" | "excess"; vendor: string; goods: string; from: string | null; to: string | null; quantity: string; bags: number | null; truckNo: string | null; reason: string; cancelReason: string | null;
  ewayBillNo?: string | null; receivedOn?: string | null; receivedQty?: string | null; receivedBags?: number | null; receivedBy?: string | null };
const MOVE: Record<string, string> = { transfer: "Shifted", shortage: "Found short", excess: "Found in excess" };

export function HandlingCustodyView() {
  const { href, perms } = useCompany();
  const allowed = useAllowed("handling.job");
  const [branch, setBranch] = useBranch();
  const q = useHandling<Custody>(`custody?branch=${branch}`, allowed && !!branch);
  const issues = useHandling<{ issues: Issue[] }>(`godown-issues?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = useHandlingCall();
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Custody and deliveries" description="The vendor's goods we hold: still on the platform, or in our warehouses and godowns. The stock is the vendor's; we deliver only on the vendor's word and never more than we hold." />
      <BranchPick value={branch} onChange={setBranch} />
      <Loaded query={q}>
        {(d) => (
          <div className="grid gap-4 lg:grid-cols-2">
            <Card className="overflow-x-auto p-3">
              <h2 className="mb-2 font-medium">On the platform</h2>
              <Table>
                <THead><tr><TH>Rake</TH><TH>Vendor</TH><TH>Goods</TH><TH>MT</TH></tr></THead>
                <tbody>{d.platform.length === 0 ? <TR><TD colSpan={4} className="text-muted-foreground">The platforms are clear.</TD></TR> : d.platform.map((p) => (
                  <TR key={p.jobId + p.goods}><TD><Link className="underline" href={href(`handling/rakes/${p.jobId}`)}>{p.jobNo} · {p.rrNo}</Link></TD><TD>{p.vendor}</TD><TD>{p.goods}</TD><TD className="tabular-nums">{p.quantity}</TD></TR>
                ))}</tbody>
              </Table>
            </Card>
            <Card className="overflow-x-auto p-3">
              <h2 className="mb-2 font-medium">In warehouses and godowns</h2>
              <Table>
                <THead><tr><TH>Place</TH><TH>Vendor</TH><TH>Goods</TH><TH>In</TH><TH>Out</TH><TH>Held MT</TH><TH>Held bags</TH><TH>In transit MT</TH></tr></THead>
                <tbody>{d.godowns.length === 0 ? <TR><TD colSpan={8} className="text-muted-foreground">Nothing held.</TD></TR> : d.godowns.map((g) => (
                  <TR key={g.godownId + g.customerId + g.goods} data-held={`${g.godown}|${g.goods}`}><TD>{g.godown}</TD><TD>{g.vendor}</TD><TD>{g.goods}</TD><TD className="tabular-nums">{g.received}</TD><TD className="tabular-nums">{g.delivered}</TD><TD className="tabular-nums font-medium">{g.balance}</TD><TD className="tabular-nums">{g.bags ?? "—"}</TD><TD className="tabular-nums text-muted-foreground">{g.inTransit && Number(g.inTransit) > 0 ? g.inTransit : "—"}</TD></TR>
                ))}</tbody>
              </Table>
              {can(perms, "handling.job", "EDIT") && d.godowns.length > 0 && (
                <QuickForm id="gi" button="Deliver from custody" extra={{ branchId: branch }} submit={(b) => call("godown-issues", "POST", b)} onDone={refresh} fields={[
                  { name: "godownId", label: "From", type: "select", options: [...new Map(d.godowns.map((g) => [g.godownId, g.godown])).entries()].map(([value, label]) => ({ value, label })) },
                  { name: "customerId", label: "Vendor", type: "select", options: [...new Map(d.godowns.map((g) => [g.customerId, g.vendor])).entries()].map(([value, label]) => ({ value, label })) },
                  { name: "goods", label: "Goods", type: "select", options: [...new Set(d.godowns.map((g) => g.goods))].map((g) => ({ value: g, label: g })) },
                  { name: "issueDate", label: "Date", type: "date", initial: today() }, { name: "quantity", label: "MT" }, { name: "bags", label: "Bags", type: "number", int: true },
                  { name: "truckNo", label: "Truck no", upper: true }, { name: "party", label: "To party" }, { name: "vendorOrder", label: "Vendor's DO no (required)" },
                  { name: "consigneeGstin", label: "Party's GSTIN", upper: true }, ...EWAY_FIELDS,
                  { name: "whLoading", label: "We loaded the truck (warehouse loading)", type: "select", options: YES_NO, bool: true, initial: "no" },
                  { name: "whTransport", label: "Our transport to the party", type: "select", options: YES_NO, bool: true, initial: "no" }, { name: "km", label: "Km to the party (for our transport)" },
                ]} />
              )}
            </Card>
          </div>
        )}
      </Loaded>
      {q.data && <CustodyMoves branch={branch} custody={q.data} />}
      {q.data && <StorageBills branch={branch} vendors={[...new Map(q.data.godowns.map((g) => [g.customerId, g.vendor])).entries()]} />}
      <Loaded query={issues}>
        {(d) => (
          <Card className="overflow-x-auto p-3">
            <h2 className="mb-2 font-medium">Deliveries from custody</h2>
            <Table>
              <THead><tr><TH>Date</TH><TH>From</TH><TH>Vendor</TH><TH>Goods</TH><TH>MT</TH><TH>Bags</TH><TH>Truck</TH><TH>Party</TH><TH>Vendor order</TH><TH>Our services</TH><TH>Signed by party</TH><TH>Challan</TH><TH /></tr></THead>
              <tbody>{d.issues.length === 0 ? <TR><TD colSpan={13} className="text-muted-foreground">No delivery yet.</TD></TR> : d.issues.map((i) => (
                <TR key={i.id} data-issue={i.truckNo}><TD>{dmy(i.date)}</TD><TD>{i.godown}</TD><TD>{i.vendor}</TD><TD>{i.goods}</TD><TD className="tabular-nums">{i.quantity}</TD><TD className="tabular-nums">{i.bags ?? "—"}</TD><TD>{i.truckNo}</TD><TD>{i.party}</TD><TD>{i.vendorOrder ?? "—"}</TD><TD className="text-xs">{whText(i)}</TD>
                  <TD>{i.cancelReason ? "—" : i.podOn ? `${i.podBy} on ${dmy(i.podOn)}` : <span className="text-muted-foreground">awaited</span>}</TD>
                  <TD><Link className="underline" href={href(`handling/custody/delivery/${i.id}`)}>Print</Link></TD>
                  <TD>{i.cancelReason ? <Badge tone="outline">Cancelled</Badge> : can(perms, "handling.job", "APPROVE") && !i.podOn && <CancelBill path={`godown-issues/${i.id}/cancel`} done="Delivery cancelled." />}</TD></TR>
              ))}</tbody>
            </Table>
            {can(perms, "handling.job", "EDIT") && d.issues.some((i) => !i.cancelReason && !i.podOn) && (
              <div className="mt-3 border-t pt-3">
                <h3 className="text-sm font-medium">Proof of delivery (the party&apos;s signed challan back)</h3>
                <QuickForm id="gi-pod" button="Save proof of delivery" submit={({ issueId, ...b }) => call(`godown-issues/${String(issueId)}/pod`, "PUT", b)} onDone={refresh} fields={[
                  { name: "issueId", label: "Delivery", type: "select", options: d.issues.filter((i) => !i.cancelReason && !i.podOn).map((i) => ({ value: i.id, label: `${dmy(i.date)} · ${i.truckNo} · ${i.goods} ${i.quantity} MT to ${i.party}` })) },
                  { name: "podOn", label: "Signed on", type: "date", initial: today() }, { name: "podBy", label: "Signed by (at the party)" }, { name: "note", label: "Note (shortage, damage)" },
                ]} />
                <p className="mt-1 text-xs text-muted-foreground">Our custody of a delivery ends with the party&apos;s signature; after it the delivery cannot be cancelled.</p>
              </div>
            )}
          </Card>
        )}
      </Loaded>
    </div>
  );
}

// Shifts of a vendor's goods between our warehouses and godowns, and shortages or excesses found at a
// physical check, each with its reason.
function CustodyMoves({ branch, custody }: { branch: string; custody: Custody }) {
  const { perms } = useCompany();
  const list = useHandling<{ moves: Move[] }>(`custody-moves?branch=${branch}`, !!branch);
  const setup = useHandling<Setup>(`setup?branch=${branch}`, !!branch);
  const { call, refresh } = useHandlingCall();
  const approve = can(perms, "handling.job", "APPROVE");
  const places = (setup.data?.sites ?? []).filter((x) => x.kind !== "rake_point" && x.active).map((x) => ({ value: x.id, label: `${x.code} · ${x.name}` }));
  return (
    <Card className="overflow-x-auto p-3" id="custody-moves">
      <h2 className="mb-2 font-medium">Shifts and physical checks</h2>
      <p className="mb-2 text-xs text-muted-foreground">Goods shifted between our warehouses and godowns, and goods found short or in excess at a physical check. A shortage in our custody is our liability to the vendor.</p>
      <Loaded query={list}>
        {(d) => (
          <Table>
            <THead><tr><TH>Date</TH><TH>What</TH><TH>Vendor</TH><TH>Goods</TH><TH>From</TH><TH>To</TH><TH>MT</TH><TH>Bags</TH><TH>Received</TH><TH>Reason</TH><TH /></tr></THead>
            <tbody>{d.moves.length === 0 ? <TR><TD colSpan={11} className="text-muted-foreground">None.</TD></TR> : d.moves.map((m) => (
              <TR key={m.id} data-move={m.kind}><TD>{dmy(m.date)}</TD><TD>{MOVE[m.kind]}</TD><TD>{m.vendor}</TD><TD>{m.goods}</TD><TD>{m.from ?? "—"}</TD><TD>{m.to ?? "—"}</TD>
                <TD className="tabular-nums">{m.quantity}</TD><TD className="tabular-nums">{m.bags ?? "—"}</TD>
                <TD className="tabular-nums">{m.kind !== "transfer" ? "—" : m.receivedOn ? `${m.receivedQty}${m.receivedBags != null ? ` / ${m.receivedBags} bags` : ""} on ${dmy(m.receivedOn)}, ${m.receivedBy ?? ""}` : "in transit"}</TD><TD>{m.reason}</TD>
                <TD>{m.cancelReason ? <Badge tone="outline">Cancelled</Badge> : approve && <CancelBill path={`custody-moves/${m.id}/cancel`} done="Entry cancelled." />}</TD></TR>
            ))}</tbody>
          </Table>
        )}
      </Loaded>
      {approve && <QuickForm id="cm" button="Save" extra={{ branchId: branch }} submit={(b) => call("custody-moves", "POST", b)} onDone={refresh} fields={[
        { name: "kind", label: "What", type: "select", options: [{ value: "transfer", label: "Shift between our places" }, { value: "shortage", label: "Found short at a check" }, { value: "excess", label: "Found in excess at a check" }] },
        { name: "customerId", label: "Vendor", type: "select", options: [...new Map(custody.godowns.map((g) => [g.customerId, g.vendor])).entries()].map(([value, label]) => ({ value, label })) },
        { name: "goods", label: "Goods", type: "select", options: [...new Set(custody.godowns.map((g) => g.goods))].map((g) => ({ value: g, label: g })) },
        { name: "fromGodownId", label: "From (shift or shortage)", type: "select", options: places },
        { name: "toGodownId", label: "To (shift or excess)", type: "select", options: places },
        { name: "moveDate", label: "Date", type: "date", initial: today() }, { name: "quantity", label: "MT" }, { name: "bags", label: "Bags", type: "number", int: true },
        { name: "truckNo", label: "Truck no (shift)", upper: true }, { name: "reason", label: "Reason" }, ...EWAY_FIELDS,
      ]} />}
      {approve && list.data?.moves.some((m) => m.kind === "transfer" && !m.cancelReason) && (
        <div className="mt-3 border-t pt-3">
          <h3 className="text-sm font-medium">Receipt of a shift at the other place (signed)</h3>
          <QuickForm id="cm-rcv" button="Save receipt" submit={({ moveId, ...b }) => call(`custody-moves/${String(moveId)}/receipt`, "PUT", b)} onDone={refresh} fields={[
            { name: "moveId", label: "Shift", type: "select", options: (list.data?.moves ?? []).filter((m) => m.kind === "transfer" && !m.cancelReason).map((m) => ({ value: m.id, label: `${dmy(m.date)} · ${m.goods} ${m.quantity} MT to ${m.to ?? ""}${m.receivedOn ? " (received)" : ""}` })) },
            { name: "receivedOn", label: "Reached on", type: "date", initial: today() }, { name: "receivedQty", label: "MT received" },
            { name: "receivedBags", label: "Bags received", type: "number", int: true }, { name: "receivedBy", label: "Signed by" },
          ]} />
          <p className="mt-1 text-xs text-muted-foreground">A shifted lot counts at the other place only from this receipt; until then it is in transit.</p>
        </div>
      )}
    </Card>
  );
}

/** A printable challan for one delivery out of custody, on the vendor's order. */
export function HandlingDeliveryChallanView({ issueId }: { issueId: string }) {
  const { company, branchId } = useCompany();
  const allowed = useAllowed("handling.job");
  const [branch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const q = useHandling<{ issues: Issue[] }>(`godown-issues?branch=${branch}`, allowed && !!branch);
  if (!allowed) return <NoAccess />;
  return (
    <Loaded query={q}>
      {(d) => {
        const i = d.issues.find((x) => x.id === issueId);
        if (!i) return <Alert tone="error" title="Not found">This delivery is not at this branch.</Alert>;
        const rows: [string, string][] = [["Date", dmy(i.date)], ["From", i.godown], ["Vendor (owner of the goods)", i.vendor], ["Vendor's order / DO", i.vendorOrder ?? "—"],
          ["Goods", i.goods], ["Quantity", `${i.quantity} MT${i.bags ? `, ${i.bags} bags` : ""}`], ["Truck", i.truckNo], ["To party", `${i.party}${i.consigneeGstin ? `, GSTIN ${i.consigneeGstin}` : ""}`],
          ["Vendor's GSTIN", i.vendorGstin || "—"], ["Goods value", i.goodsValue ? `₹${i.goodsValue}` : "—"], ["E-way bill no", i.ewayBillNo ?? "—"]];
        return (
          <div className="mx-auto max-w-2xl space-y-4 print:max-w-none" data-delivery={i.id}>
            <div className="text-center">
              <h1 className="text-lg font-semibold">{company.name}</h1>
              <p className="text-sm">Delivery challan · goods held in custody</p>
              <p className="text-xs text-muted-foreground">The goods belong to the vendor and go out on the vendor&apos;s order.</p>
              {i.cancelReason && <Alert tone="error" title="Cancelled">{i.cancelReason}</Alert>}
            </div>
            <Table><tbody>{rows.map(([k, v]) => <TR key={k}><TD className="w-56 font-medium">{k}</TD><TD>{v}</TD></TR>)}</tbody></Table>
            <div className="grid grid-cols-3 gap-6 pt-12 text-center text-sm">
              <div className="border-t pt-1">Godown in-charge</div><div className="border-t pt-1">Driver</div><div className="border-t pt-1">Received by</div>
            </div>
            <div className="print:hidden"><Button size="sm" onClick={() => window.print()}>Print challan</Button></div>
          </div>
        );
      }}
    </Loaded>
  );
}

/** The delivery challan page's route. */
export function HandlingDeliveryChallanRoute() {
  const { issueId } = useParams<{ issueId: string }>();
  return <HandlingDeliveryChallanView issueId={issueId} />;
}

type StoragePart = { from: string; to: string; contract: string; basis: string; mtDays: string; quantity: string; rate: string; amount: string };
const partsText = (parts?: StoragePart[]) => (parts && parts.length > 1 ? ` (${parts.map((p) => `${dmy(p.from)} to ${dmy(p.to)} at ₹${p.rate} under ${p.contract}: ₹${p.amount}`).join("; ")})` : "");
type StorageRow = { id: string; vendor: string; from: string; to: string; mtDays: string; amount: string; invoiceId: string; invoiceNo: string | null; total: string };

// Storage charges for goods held in custody: tonne-days in the period at the contract's storage rate.
function StorageBills({ branch, vendors }: { branch: string; vendors: [string, string][] }) {
  const { perms, href } = useCompany();
  const canView = can(perms, "handling.bill", "VIEW");
  const canBill = can(perms, "handling.bill", "APPROVE");
  const list = useHandling<{ bills: StorageRow[] }>(`storage-bills?branch=${branch}`, canView && !!branch);
  const { call, refresh } = useHandlingCall();
  const first = today().slice(0, 8) + "01";
  const [f, setF] = useState({ customerId: "", from: first, to: today() });
  const due = useHandling<{ due: { customerId: string; vendor: string; billedUpto: string | null; from: string; to: string; mtDays: string; amount: string | null; note?: string; parts?: StoragePart[] }[] }>(`storage-due?branch=${branch}`, canView && !!branch);
  const preview = useHandling<{ mtDays: string; quantity: string; basis: string; rate: string; amount: string; parts?: StoragePart[] }>(
    `storage?branch=${branch}&customer=${f.customerId}&from=${f.from}&to=${f.to}`, canView && !!f.customerId && !!f.from && !!f.to);
  const bill = useMutation({
    mutationFn: () => call<{ invoiceNo: string; total: string }>("storage-bills", "POST", { branchId: branch, ...f }),
    onSuccess: (r) => { toast.success(`Storage invoice ${r.invoiceNo} posted, ₹${r.total}.`); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (!canView) return null;
  return (
    <Card className="overflow-x-auto p-3" id="storage-bills">
      <h2 className="mb-2 font-medium">Storage charges</h2>
      <p className="mb-2 text-xs text-muted-foreground">Tonnes held at the end of each day in our warehouses and godowns, added up for the period (tonne-days), at the vendor&apos;s contract storage rate. One period per vendor is billed once. Each day is priced at the contract rate in force that day, so a period across a renewal bills each part at its own rate.</p>
      {due.data && due.data.due.length > 0 && (
        <div className="mb-3 rounded border border-dashed p-2 text-sm" data-storage-due>
          <p className="font-medium">Storage not billed yet</p>
          {due.data.due.map((x) => (
            <p key={x.customerId + x.from}>{x.vendor}: {dmy(x.from)} to {dmy(x.to)}, {x.mtDays} tonne-days{x.amount ? `, ₹${x.amount} before GST${partsText(x.parts)}` : `. ${x.note ?? "No storage rate on the contract."}`}{x.billedUpto ? ` (billed up to ${dmy(x.billedUpto)})` : " (never billed)"}</p>
          ))}
        </div>
      )}
      {canBill && (
        <div className="mb-3 grid gap-2 sm:grid-cols-4">
          <Field label="Vendor" htmlFor="st-vendor">
            <Select id="st-vendor" value={f.customerId} onChange={(e) => setF({ ...f, customerId: e.target.value })}>
              <option value="">Choose</option>{vendors.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
            </Select>
          </Field>
          <Field label="From" htmlFor="st-from"><Input id="st-from" type="date" value={f.from} max={f.to} onChange={(e) => setF({ ...f, from: e.target.value })} /></Field>
          <Field label="To" htmlFor="st-to"><Input id="st-to" type="date" value={f.to} min={f.from} max={today()} onChange={(e) => setF({ ...f, to: e.target.value })} /></Field>
          <div className="flex items-end"><Button size="sm" loading={bill.isPending} disabled={!preview.data} onClick={() => bill.mutate()}>Bill storage</Button></div>
          {f.customerId && (preview.data
            ? <p className="text-sm sm:col-span-4" data-storage-preview>{preview.data.mtDays} tonne-days · {preview.data.quantity} {UNIT[preview.data.basis]} at ₹{preview.data.rate} {BASIS[preview.data.basis]} = ₹{preview.data.amount} before GST{partsText(preview.data.parts)}</p>
            : preview.error ? <p className="text-sm text-destructive sm:col-span-4">{errorMessage(preview.error)}</p> : null)}
        </div>
      )}
      <Loaded query={list}>
        {(d) => (
          <Table>
            <THead><tr><TH>Vendor</TH><TH>Period</TH><TH>Tonne-days</TH><TH>Before GST ₹</TH><TH>Invoice</TH></tr></THead>
            <tbody>{d.bills.length === 0 ? <TR><TD colSpan={5} className="text-muted-foreground">No storage billed yet.</TD></TR> : d.bills.map((b) => (
              <TR key={b.id}><TD>{b.vendor}</TD><TD>{dmy(b.from)} to {dmy(b.to)}</TD><TD className="tabular-nums">{b.mtDays}</TD><TD className="tabular-nums">{b.amount}</TD>
                <TD><Link className="underline" href={href(`sales/invoices/${b.invoiceId}`)}>{b.invoiceNo ?? "Invoice"}</Link> · ₹{b.total}</TD></TR>
            ))}</tbody>
          </Table>
        )}
      </Loaded>
    </Card>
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

type ReportPart = "register" | "vendors" | "gangs" | "turnaround" | "vehicles" | "vouchers" | "railway" | "profit" | "custody" | "tds";
const REPORTS: Record<ReportPart, { title: string; description: string; path: string; resource: string; cols: [string, string][] }> = {
  register: { title: "Rake register", path: "reports/jobs", resource: "handling.job", description: "Each rake by placed date: RR and unloaded quantity, Direct and Indirect, shortage, transport and where the goods went, with its bill.",
    cols: [["no", "Rake"], ["rrNo", "RR no"], ["placed", "Placed"], ["vendor", "Vendor"], ["goods", "Goods"], ["wagons", "Wagons"], ["rrQty", "RR MT"], ["direct", "Direct"], ["indirect", "Indirect"], ["shortage", "Short"], ["transport", "Transport MT"], ["toGodown", "To custody"], ["toParty", "To party"], ["damagedBags", "Damaged bags"], ["transitShort", "Short in transit"], ["status", "Status"], ["invoiceNo", "Invoice"], ["billed", "Billed ₹"]] },
  vendors: { title: "Vendor billing", path: "reports/clients", resource: "handling.bill", description: "Each vendor's rakes, tonnes unloaded and billed (GST included), and rakes not billed yet.",
    cols: [["vendor", "Vendor"], ["rakes", "Rakes"], ["unloaded", "Unloaded MT"], ["billed", "Rakes billed ₹"], ["storage", "Storage billed ₹"], ["unbilled", "Not billed"]] },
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
  custody: { title: "Custody statement", path: "reports/custody", resource: "handling.job", description: "Each vendor's goods by warehouse or godown: opening, received, delivered and closing in MT.",
    cols: [["vendor", "Vendor"], ["godown", "Warehouse / godown"], ["goods", "Goods"], ["opening", "Opening"], ["in", "Received"], ["out", "Delivered"], ["closing", "Closing"], ["closingBags", "Bags held"], ["inTransit", "In transit"]] },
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

type Claim = { id: string; claimNo: string; kind: "transit" | "custody"; date: string; vendor: string; source: string; goods: string; quantity: string; valueRate: string; vendorAmount: string;
  transporter: string | null; recoveryAmount: string; recoveredOn: string | null; evidence: string; status: "draft" | "approved" | "cancelled"; approvedBy: string | null; journalNo: string | null; cancelReason: string | null };

/** Shortage claims: goods short in transit (a truck received less than loaded) or in our custody (a
 * godown check). The vendor's claim on us and our recovery from the transporter are kept apart. */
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
      <PageHeader title="Shortage claims" description="Goods short in transit or in our custody. Give the evidence; an approver posts the claim against the entry it came from. What we owe the vendor and what we recover from the transporter are kept apart. A cancel reverses on the cancel date." />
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
                <TR key={c.id} data-claim={c.claimNo}><TD>{c.claimNo}</TD><TD>{dmy(c.date)}</TD><TD>{c.kind === "transit" ? "In transit" : "In custody"}: {c.source}</TD><TD>{c.vendor}</TD>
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
  const moves = useHandling<{ moves: Move[] }>(`custody-moves?branch=${branch}`, !!branch);
  const [jobId, setJobId] = useState("");
  const job = useHandling<Job>(`jobs/${jobId}`, !!jobId);
  const shortLoads = (job.data?.loads ?? []).filter((l) => l.receivedQty != null && Number(l.receivedQty) < Number(l.quantity));
  return (
    <Card className="p-3">
      <h2 className="mb-2 font-medium">Make a claim</h2>
      <div className="grid gap-4 lg:grid-cols-2">
        <div>
          <h3 className="text-sm font-medium">In transit</h3>
          <Field label="Rake" htmlFor="nc-job"><Select id="nc-job" value={jobId} onChange={(e) => setJobId(e.target.value)}><option value="">Choose</option>
            {(jobs.data?.jobs ?? []).filter((j) => j.status !== "cancelled").map((j) => <option key={j.id} value={j.id}>Rake {j.no} · {j.rrNo}</option>)}</Select></Field>
          {jobId && <QuickForm id="nc-tr" button="Save transit claim (draft)" extra={{ branchId: branch, kind: "transit" }} submit={(b) => call("claims", "POST", b)} onDone={refresh} fields={[
            { name: "loadId", label: "Truck that arrived short", type: "select", options: shortLoads.map((l) => ({ value: l.id, label: `${l.truckNo} · ${l.quantity} MT loaded, ${l.receivedQty} received` })) },
            { name: "claimDate", label: "Claim date", type: "date", initial: today() }, { name: "quantity", label: "MT claimed" }, { name: "valueRate", label: "Goods value ₹ a tonne" },
            { name: "vendorAmount", label: "Owed to the vendor ₹ (blank: MT × value)" }, { name: "recoveryAmount", label: "Recover from the transporter ₹" },
            { name: "evidence", label: "Evidence (signed challan, weighbridge slip)" },
          ]} />}
        </div>
        <div>
          <h3 className="text-sm font-medium">In our custody</h3>
          <QuickForm id="nc-cu" button="Save custody claim (draft)" extra={{ branchId: branch, kind: "custody" }} submit={(b) => call("claims", "POST", b)} onDone={refresh} fields={[
            { name: "moveId", label: "Shortage found", type: "select", options: (moves.data?.moves ?? []).filter((m) => m.kind === "shortage" && !m.cancelReason).map((m) => ({ value: m.id, label: `${dmy(m.date)} · ${m.from ?? ""} · ${m.quantity} MT ${m.goods}` })) },
            { name: "claimDate", label: "Claim date", type: "date", initial: today() }, { name: "quantity", label: "MT claimed" }, { name: "valueRate", label: "Goods value ₹ a tonne" },
            { name: "vendorAmount", label: "Owed to the vendor ₹ (blank: MT × value)" }, { name: "evidence", label: "Evidence (stock check sheet)" },
          ]} />
        </div>
      </div>
    </Card>
  );
}

// ---------- Warehouse billing ----------

type WhPlan = { kind: string; name: string; lines: { service: string; basis: string; quantity: string; rate: string; amount: string; rcm: boolean; exempt?: boolean }[]; deliveries: number; amount: string; skipped: string[]; invoiceNo?: string };

/** Warehouse loading and warehouse-to-party transport, each billed on its own invoice where the vendor's
 * contract rates it. Each delivery is billed once for each service. */
export function HandlingWarehouseBillsView() {
  const { perms, href } = useCompany();
  const allowed = useAllowed("handling.bill");
  const [branch, setBranch] = useBranch();
  const setup = useHandling<Setup>(`setup?branch=${branch}`, allowed && !!branch);
  const [vendor, setVendor] = useState("");
  const [from, setFrom] = useState(today().slice(0, 8) + "01");
  const [to, setTo] = useState(today());
  const ready = allowed && !!branch && !!vendor;
  const preview = useHandling<{ bills: WhPlan[] }>(`warehouse?branch=${branch}&customer=${vendor}&from=${from}&to=${to}`, ready);
  const list = useHandling<{ bills: { id: string; vendor: string; kind: string; from: string; to: string; deliveries: number; amount: string; invoiceId: string; invoiceNo: string | null; total: string }[] }>(`warehouse-bills?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = useHandlingCall();
  const bill = useMutation({
    mutationFn: () => call<{ bills: WhPlan[] }>("warehouse-bills", "POST", { branchId: branch, customerId: vendor, from, to }),
    onSuccess: (d) => { toast.success(`Billed: ${d.bills.filter((b) => b.invoiceNo).map((b) => b.invoiceNo).join(", ")}`); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (!allowed) return <NoAccess />;
  const vendors = [...new Map((setup.data?.contracts ?? []).map((c) => [c.customerId, c.customer])).entries()];
  return (
    <div className="space-y-4">
      <PageHeader title="Warehouse bills" description="Loading the vendor's goods out of our warehouse, and carrying them to the vendor's party, billed separately from the rake where the contract rates them: one invoice for loading, one for transport. Each delivery is billed once; the deliveries list shows the bill." />
      <DemoDefaults />
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="Vendor" htmlFor="hwb-v"><Select id="hwb-v" value={vendor} onChange={(e) => setVendor(e.target.value)}><option value="">Choose</option>{vendors.map(([id, n]) => <option key={id} value={id}>{n}</option>)}</Select></Field>
        <Field label="Deliveries from" htmlFor="hwb-f"><Input id="hwb-f" type="date" value={from} max={to} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label="To" htmlFor="hwb-t"><Input id="hwb-t" type="date" value={to} min={from} onChange={(e) => setTo(e.target.value)} /></Field>
      </div>
      {ready && (
        <Loaded query={preview}>
          {(d) => (
            <div className="grid gap-4 lg:grid-cols-2">
              {d.bills.map((b) => (
                <Card key={b.kind} className="overflow-x-auto p-3" data-wh-plan={b.kind}>
                  <h2 className="mb-2 font-medium capitalize">{b.name}: {b.deliveries} deliveries, ₹{b.amount}</h2>
                  <Table>
                    <THead><tr><TH>Service</TH><TH>Basis</TH><TH>Qty</TH><TH>Rate ₹</TH><TH>Amount ₹</TH></tr></THead>
                    <tbody>{b.lines.length === 0 ? <TR><TD colSpan={5} className="text-muted-foreground">Nothing to bill.</TD></TR> : b.lines.map((l, i) => (
                      <TR key={i}><TD>{l.service}{l.rcm ? " (reverse charge)" : ""}{l.exempt ? " (exempt)" : ""}</TD><TD>{BASIS[l.basis] ?? l.basis}</TD><TD className="tabular-nums">{l.quantity} {UNIT[l.basis] ?? ""}</TD><TD className="tabular-nums">{l.rate}</TD><TD className="tabular-nums">{l.amount}</TD></TR>
                    ))}</tbody>
                  </Table>
                  {b.skipped.map((x) => <p key={x} className="mt-1 text-xs text-muted-foreground">{x}</p>)}
                </Card>
              ))}
            </div>
          )}
        </Loaded>
      )}
      {ready && can(perms, "handling.bill", "APPROVE") && <Button loading={bill.isPending} onClick={() => bill.mutate()}>Make warehouse bills</Button>}
      <Loaded query={list}>
        {(d) => (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Invoice</TH><TH>Vendor</TH><TH>For</TH><TH>Deliveries of</TH><TH>Deliveries</TH><TH>Before GST ₹</TH><TH>Total ₹</TH></tr></THead>
              <tbody>{d.bills.length === 0 ? <TR><TD colSpan={7} className="text-muted-foreground">No warehouse bill yet.</TD></TR> : d.bills.map((b) => (
                <TR key={b.id} data-wh-bill={b.invoiceNo ?? ""}><TD><Link className="underline" href={href(`sales/invoices/${b.invoiceId}`)}>{b.invoiceNo ?? "—"}</Link></TD><TD>{b.vendor}</TD>
                  <TD>{b.kind === "wh_loading" ? "Warehouse loading" : "Warehouse to party transport"}</TD><TD>{dmy(b.from)} to {dmy(b.to)}</TD><TD className="tabular-nums">{b.deliveries}</TD>
                  <TD className="tabular-nums">{b.amount}</TD><TD className="tabular-nums">{b.total}</TD></TR>
              ))}</tbody>
            </Table>
          </Card>
        )}
      </Loaded>
    </div>
  );
}

// ---------- Gang weekly settlement ----------

type Settlement = { gang: string; supplierId: string; total: string; paid: string; due: string;
  bills: { id: string; purchaseBillId: string; entryNo: string; rakeNo: number; rrNo: string; purchaseBillNo: string | null; date: string; total: string; paid: string; due: string; payments: string[] }[] };

const mondayOf = (iso: string) => { const d = new Date(`${iso}T00:00:00Z`); const n = (d.getUTCDay() + 6) % 7; return addDays(iso, -n); };

/** A gang's wage bills (one a rake) in a week, paid together: one Finance payment allocated to each bill. */
export function HandlingGangSettlementView() {
  const { companyId, perms, href } = useCompany();
  const allowed = useAllowed("handling.labour");
  const [branch, setBranch] = useBranch();
  const setup = useHandling<Setup>(`setup?branch=${branch}`, allowed && !!branch);
  const [gang, setGang] = useState("");
  const [from, setFrom] = useState(mondayOf(today()));
  const [to, setTo] = useState(addDays(mondayOf(today()), 6));
  const q = useHandling<Settlement>(`gang-settlement?branch=${branch}&gang=${gang}&from=${from}&to=${to}`, allowed && !!branch && !!gang);
  const accounts = useQuery({ queryKey: ["handling-cash", companyId], queryFn: () => api<{ accounts: { id: string; code: string; name: string; groupCode?: string; group?: string }[] }>(`/c/${companyId}/finance/accounts`), enabled: allowed });
  const { refresh } = useHandlingCall();
  const [pick, setPick] = useState<Record<string, boolean>>({});
  const [account, setAccount] = useState("");
  const [mode, setMode] = useState("cash");
  const [ref, setRef] = useState("");
  const pay = useMutation({
    mutationFn: async (d: Settlement) => {
      const chosen = d.bills.filter((b) => pick[b.id] && Number(b.due) > 0);
      if (chosen.length === 0) throw new Error("Tick the bills to pay.");
      const amount = chosen.reduce((s, b) => s + Math.round(Number(b.due) * 100), 0) / 100;
      const made = await api<{ id: string }>(`/c/${companyId}/finance/payments`, { method: "POST", headers: { "Idempotency-Key": crypto.randomUUID() }, body: {
        kind: "payment", branchId: branch, partyId: d.supplierId, accountId: account, date: today(), amount: amount.toFixed(2), mode, reference: ref || `Gang settlement ${dmy(from)} to ${dmy(to)}`,
        narration: `${d.gang}: wages of ${chosen.length} rake bills, ${dmy(from)} to ${dmy(to)}`, allocations: chosen.map((b) => ({ docId: b.purchaseBillId, amount: b.due })) } });
      const doc = await api<{ version: number }>(`/c/${companyId}/finance/payments/${made.id}`);
      await api(`/c/${companyId}/finance/payments/${made.id}/approve`, { method: "POST", body: { version: doc.version } });
      return made.id;
    },
    onSuccess: () => { toast.success("One payment made for the ticked bills."); setPick({}); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (!allowed) return <NoAccess />;
  const canPay = can(perms, "finance.payment", "APPROVE");
  const cash = (accounts.data?.accounts ?? []).filter((a) => (a.groupCode ?? a.group) === "cash_bank");
  return (
    <div className="space-y-4">
      <PageHeader title="Gang weekly settlement" description="Each rake makes its own gang wage bill. Pick a gang and a week, tick its due bills and pay them together: one Finance payment allocated to each bill, so every rake's bill shows it paid. TDS under section 194C, if due, is shown in the TDS 194C guide; deduct it in Finance." />
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="Gang" htmlFor="hgs-g"><Select id="hgs-g" value={gang} onChange={(e) => setGang(e.target.value)}><option value="">Choose</option>{(setup.data?.gangs ?? []).map((g) => <option key={g.id} value={g.id}>{g.code} · {g.name}</option>)}</Select></Field>
        <Field label="Week from" htmlFor="hgs-f"><Input id="hgs-f" type="date" value={from} max={to} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label="To" htmlFor="hgs-t"><Input id="hgs-t" type="date" value={to} min={from} onChange={(e) => setTo(e.target.value)} /></Field>
      </div>
      {gang && (
        <Loaded query={q}>
          {(d) => (
            <Card className="overflow-x-auto p-3">
              <h2 className="mb-2 font-medium">{d.gang}: billed ₹{d.total}, paid ₹{d.paid}, due ₹{d.due}</h2>
              <Table>
                <THead><tr><TH /><TH>Date</TH><TH>Rake</TH><TH>Bill</TH><TH>Amount ₹</TH><TH>Paid ₹</TH><TH>Due ₹</TH><TH>Payments</TH></tr></THead>
                <tbody>{d.bills.length === 0 ? <TR><TD colSpan={8} className="text-muted-foreground">No wage bill in these dates.</TD></TR> : d.bills.map((b) => (
                  <TR key={b.id} data-gang-bill={b.entryNo}><TD>{Number(b.due) > 0 && <input type="checkbox" aria-label={`Pay ${b.entryNo}`} checked={!!pick[b.id]} onChange={(e) => setPick({ ...pick, [b.id]: e.target.checked })} />}</TD>
                    <TD>{dmy(b.date)}</TD><TD>Rake {b.rakeNo} · {b.rrNo}</TD><TD><Link className="underline" href={href(`purchase/bills/${b.purchaseBillId}`)}>{b.purchaseBillNo ?? b.entryNo}</Link></TD>
                    <TD className="tabular-nums">{b.total}</TD><TD className="tabular-nums">{b.paid}</TD><TD className="tabular-nums">{b.due}</TD><TD className="text-xs">{b.payments.join("; ") || "—"}</TD></TR>
                ))}</tbody>
              </Table>
              {canPay && Number(d.due) > 0 && (
                <div className="mt-3 flex flex-wrap items-end gap-3 border-t pt-3">
                  <Field label="Pay from" htmlFor="hgs-a"><Select id="hgs-a" value={account} onChange={(e) => setAccount(e.target.value)}><option value="">Choose</option>{cash.map((a) => <option key={a.id} value={a.id}>{a.code} · {a.name}</option>)}</Select></Field>
                  <Field label="Mode" htmlFor="hgs-m"><Select id="hgs-m" value={mode} onChange={(e) => setMode(e.target.value)}>{["cash", "transfer", "upi", "cheque"].map((m) => <option key={m} value={m}>{m}</option>)}</Select></Field>
                  <Field label="Reference" htmlFor="hgs-r"><Input id="hgs-r" value={ref} onChange={(e) => setRef(e.target.value)} /></Field>
                  <Button loading={pay.isPending} onClick={() => pay.mutate(d)}>Pay ticked bills in one payment</Button>
                </div>
              )}
            </Card>
          )}
        </Loaded>
      )}
    </div>
  );
}

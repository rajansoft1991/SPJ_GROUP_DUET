"use client";

import Link from "next/link";
import { useParams, useSearchParams } from "next/navigation";
import { Fragment, useEffect, useRef, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Fuel, Lock } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { useMe } from "@/lib/session";
import { Loaded, fieldErrors } from "@/components/admin/shared";
import { downloadFile } from "@/lib/documents";
import { can } from "@/lib/permissions";
import { CATEGORY_LABELS, CorrectionHistory, DeclaredTotalsCard, ExpensePick, PersonPick, RATE_TYPES, RateQtyFields, STATE_TONE, rateBody, type RateRow } from "./correction";
import { CorrectionForm, useCorrectionHold } from "./correctionform";

/*
 * Duet D3: the Petroleum Fixed Pump. Setup (tanks, nozzles, rates, the summary sale party), the Day
 * Manager's days, the Shift Manager's shift with its readings, the approved invoice lines it counts
 * once, and the close check, tank dips with their second-person check, and the register with its
 * Salesman Wise drill-down. A shift closes only when its stock, tenders and cash agree, and closing
 * posts its summary sales; this screen shows the server's check and never decides it.
 */

type Setup = {
  tanks: { id: string; code: string; name: string; itemId: string; item: string; capacity: string; kind?: string; vehicle?: string | null; active: boolean }[];
  nozzles: { id: string; code: string; name: string; tankId: string | null; tank: string | null; since: string | null; active: boolean; dispenserId?: string | null; dispenser?: string | null }[];
  dispensers?: { id: string; code: string; name: string; make: string | null; serialNo: string | null; active: boolean; nozzles: number }[];
  rates: { itemId: string; item: string; rate: string; from: string }[];
  summaryParty: { customerId: string; customer: string; businessTypeId: string; businessType: string;
    cashAccountId: string | null; cashAccount: string | null; bankAccountId: string | null; bankAccount: string | null;
    fleetAccountId?: string | null; fleetAccount?: string | null;
    upiAccountId?: string | null; upiAccount?: string | null; cardAccountId?: string | null; cardAccount?: string | null;
    deliveryItemId?: string | null; deliveryItem?: string | null; deliveryRate?: string | null; testingLimit?: string; netLoadingTds?: string } | null;
  tenderAccounts: { id: string; name: string }[];
  lossLimits?: { itemId: string; item: string; pct: string }[];
  expenseAccounts?: { id: string; name: string }[];
  recoveryAccounts?: { id: string; name: string }[];
  incomeAccounts?: { id: string; name: string }[];
  dayManagers?: { id: string; name: string }[];
};
type Handover = { id: string; shiftId: string; shiftNo: number; stage: string; from: string; to: string; toUserId: string; amount: string; handedAt: string;
  counted: string | null; acceptedAt: string | null; difference: string | null; note: string | null;
  responsible?: string | null; responsibleEmployeeId?: string | null; resolution?: string | null; resolutionNote?: string | null; resolvedBy?: string | null; resolvedAt?: string | null; entryNo?: string | null };
type Day = { id: string; day: string; status: string; openedBy: string | null; closedBy: string | null; closedAt: string | null; shifts: { id: string; no: number; status: string; recovery?: { cause: string; message: string } | null }[];
  state?: string; correctionRound?: number };
type Shift = {
  id: string; dayId: string; branchId: string; no: number; status: string; openingCash: string; countedCash: string | null; version: number;
  cashCount?: Record<string, number> | null;
  readings: { nozzleId: string; nozzle: string; tankId: string; itemId: string; item: string; opening: string; closing: string | null; testing: string; operator: string | null;
    meterChange?: { oldReading: string; newReading: string; reason: string } | null; handovers?: { atReading: string; salesman: string }[]; testingTankId?: string | null;
    dispenser?: string | null; dispensed?: string; netSale?: string; rate?: string | null; amount?: string; companyAmount?: string | null; difference?: string | null }[];
  header?: { ref: string | null; dayRef: string | null; eodNo: number | null; day: string; manager: string | null; dayStart: string | null; dayEnd: string | null; sequence: number;
    shiftsPlanned: number | null; supervisorId: string | null; supervisor: string | null; startAt: string | null; endAt: string | null; rates: { itemId: string; item: string; rate: string }[] };
  handovers?: Handover[];
  bills: { invoiceId: string; lineNo: number; itemId: string; docRef: string; litres: string }[];
  resolutions: { itemId: string; kind: string; litres: string; rate: string | null; amount: string | null; reason: string; invoiceId?: string | null; invoiceNo?: string | null; proposedBy?: string | null; approvedBy?: string | null }[];
  allocations: { tankId: string; litres: string }[];
  tenders: { receiptId?: string | null; mopId?: string | null; mop?: string | null; mode: string; amount: string; reference: string | null; receiptNo?: string | null; salesman?: string | null }[];
  adjustments?: { kind: string; mopId?: string | null; mop?: string | null; amount: string; accountId: string; account: string; note: string | null }[];
  fleetLines?: FleetLine[];
  counterSales?: { itemId: string; item: string; qty: string; rate: string; amount: string; invoiceNo: string | null }[];
  settlement?: { salesman: string; litres: string; value: string; tendered: string; slips: string; difference: string }[];
  slips?: { slipNo: string; category?: string; customerId: string | null; employeeId?: string | null; customer: string; vehicle: string; site?: string | null; charge?: string;
    latitude?: string | null; longitude?: string | null; pinnedAt?: string | null; orderId?: string | null; orderNo?: number | null; itemId: string; litres: string; rate: string; amount: string; invoiceNo: string | null; salesman?: string | null; machine?: string | null; receivedBy?: string | null; rateType?: string;
    dayRate?: string; rounding?: string }[];
  delivery?: boolean;
  trip?: { driver: string; helper: string | null; kmStart: string; kmEnd: string | null } | null;
  rateChanges?: { rateId: string; itemId: string; item: string; rate: string; from: string }[];
  rateReadings?: { nozzleId: string; rateId: string; reading: string }[];
  cashLines: { id?: string; kind: string; amount: string; note: string; customerId?: string | null; employeeId?: string | null; accountId?: string | null; for?: string; receiptNo?: string | null; mode?: string; supplierId?: string | null;
    category?: string | null; mopId?: string | null; mop?: string | null; expenseId?: string | null; expense?: string | null }[];
  correctionRound?: number; state?: string; metersLocked?: boolean;
  // FP-28: whether a correction of the posted entries can be saved here, and the outcome of one.
  correctionSave?: { supported: boolean; reason?: string }; amended?: { replay: boolean; result: unknown } | null;
  // Reopened under an earlier version, which cancelled its postings: nothing of it is posted until it is recovered (FPR-03).
  recovery?: { cause: "legacy_reversed" | "unproven" | "inconsistent"; since?: string; message: string; reasons?: string[] } | null;
  dayStatus?: string;
  corrections?: { round: number; reason: string; openedBy: string; openedAt: string; closedBy: string | null; closedAt: string | null; before: Record<string, unknown> | null; after: Record<string, unknown> | null }[];
  declared?: { field: string; label: string; amount: string; calculated: string; difference: string; reason: string; setBy: string; setAt: string }[];
  check: { products: { itemId: string; meter: string; testing: string; sold: string; billed: string; left: string; resolved: string; open: string; tanks: string }[];
    summarySales: string; counterSales?: string | null; tendered: string; expectedCash: string; countedCash: string | null; problems: string[] };
};

export { usePump, usePumpCall, useAllowed } from "./shared";
import { usePump, usePumpCall, useAllowed } from "./shared";

export function NoAccess() {
  return <Card className="mx-auto mt-10 max-w-lg"><EmptyState icon={<Lock />} title="No access">The fuel station module is off here, or you have no right to view it.</EmptyState></Card>;
}

export function BranchPick({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { company } = useCompany();
  return (
    <div className="max-w-xs">
      <Field label="Branch" htmlFor="pump-branch">
        <Select id="pump-branch" value={value} onChange={(e) => onChange(e.target.value)}>
          {company.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select>
      </Field>
    </div>
  );
}

// ---------- Setup ----------

export function PumpSetupView() {
  const { company, branchId } = useCompany();
  const allowed = useAllowed("pump.setup");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const q = usePump<Setup>(`setup?branch=${branch}`, allowed && !!branch);
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Petroleum masters" description="Tanks, the nozzles that draw from them, the dispensers that hold the nozzles, and pump rates by the moment they take effect." />
      <BranchPick value={branch} onChange={setBranch} />
      <Loaded query={q}>
        {(d) => (
          <div className="space-y-4">
          <div className="grid gap-4 lg:grid-cols-2 xl:grid-cols-4">
            <Card className="p-3" id="tanks" data-master="tanks">
              <h2 className="mb-2 font-medium">Tanks</h2>
              {d.tanks.length === 0 ? <p className="text-sm text-muted-foreground">No tank yet.</p> : d.tanks.map((t) => (
                <div key={t.id} className="text-sm"><code>{t.code}</code> · {t.item} · {t.capacity} L {t.kind === "bowser" && <Badge tone="outline">Bowser {t.vehicle}</Badge>} {!t.active && <Badge tone="outline">Inactive</Badge>}</div>
              ))}
              <AddTank branch={branch} />
              {d.tanks.length > 0 && <TankChart tanks={d.tanks} />}
            </Card>
            <Card className="p-3" id="nozzles" data-master="nozzles">
              <h2 className="mb-2 font-medium">Nozzles</h2>
              {d.nozzles.length === 0 ? <p className="text-sm text-muted-foreground">No nozzle yet.</p> : d.nozzles.map((n) => (
                <NozzleRow key={n.id} nozzle={n} dispensers={d.dispensers ?? []} />
              ))}
              <AddNozzle branch={branch} tanks={d.tanks} />
            </Card>
            <Card className="p-3" id="dispensers" data-master="dispensers">
              <h2 className="mb-2 font-medium">Dispensers</h2>
              {(d.dispensers ?? []).length === 0 ? <p className="text-sm text-muted-foreground">No dispenser yet.</p> : (d.dispensers ?? []).map((x) => (
                <div key={x.id} className="text-sm" data-dispenser={x.code}><code>{x.code}</code> · {x.name}{x.make ? ` · ${x.make}` : ""}{x.serialNo ? ` · ${x.serialNo}` : ""} · {x.nozzles} {x.nozzles === 1 ? "nozzle" : "nozzles"} {!x.active && <Badge tone="outline">Inactive</Badge>}</div>
              ))}
              <AddDispenser branch={branch} />
            </Card>
            <Card className="p-3" id="rates" data-master="rates">
              <h2 className="mb-2 font-medium">Rates</h2>
              {d.rates.length === 0 ? <p className="text-sm text-muted-foreground">No rate yet.</p> : d.rates.map((r) => (
                <div key={r.itemId + r.from} className="text-sm">{r.item}: ₹{r.rate} from {new Date(r.from).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false })}</div>
              ))}
              <AddRate branch={branch} tanks={d.tanks} />
            </Card>
          </div>
          <h2 className="pt-2 text-sm font-semibold">Branch settings</h2>
          <SummaryParty branch={branch} current={d.summaryParty} accounts={d.tenderAccounts ?? []} />
          {d.summaryParty && d.tanks.some((t) => t.kind === "bowser") && <DeliveryCharge branch={branch} current={d.summaryParty} />}
          <div className="grid gap-4 lg:grid-cols-2">
            <LossLimits branch={branch} tanks={d.tanks} limits={d.lossLimits ?? []} />
            <CustomerVehicles />
            <CustomerDiscounts tanks={d.tanks} />
          </div>
          <Compliance branch={branch} nozzles={d.nozzles} tanks={d.tanks} />
          </div>
        )}
      </Loaded>
    </div>
  );
}

// A tank's calibration chart, pasted as one "millimetres, litres" reading a line. A dip given in
// millimetres converts by it.
function TankChart({ tanks }: { tanks: Setup["tanks"] }) {
  const { call, refresh } = usePumpCall();
  const [tankId, setTank] = useState("");
  const [text, setText] = useState("");
  const chart = usePump<{ dipMm: string; litres: string }[]>(`tanks/${tankId}/chart`, !!tankId);
  const save = useMutation({
    mutationFn: () => call(`tanks/${tankId}/chart`, "PUT", {
      rows: text.split("\n").map((l) => l.trim()).filter(Boolean).map((l) => {
        const [dipMm, litres] = l.split(/[\s,;\t]+/);
        return { dipMm: dipMm ?? "", litres: litres ?? "" };
      }),
    }),
    onSuccess: () => { toast.success("Calibration chart saved."); setText(""); refresh(); chart.refetch(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <div className="mt-3 space-y-2 border-t pt-2">
      <h3 className="text-sm font-medium">Calibration chart</h3>
      <Field label="Chart tank" htmlFor="ch-tank">
        <Select id="ch-tank" value={tankId} onChange={(e) => setTank(e.target.value)}>
          <option value="">Choose</option>
          {tanks.map((t) => <option key={t.id} value={t.id}>{t.code} · {t.item}</option>)}
        </Select>
      </Field>
      {tankId && <p className="text-xs text-muted-foreground">{(chart.data ?? []).length > 0 ? `${chart.data?.length} readings, up to ${chart.data?.[chart.data.length - 1].dipMm} mm = ${chart.data?.[chart.data.length - 1].litres} L.` : "No chart yet."}</p>}
      {tankId && (<>
        <Field label="Readings (mm, litres; one a line)" htmlFor="ch-rows" error={fe.rows ?? Object.entries(fe).find(([k]) => k.startsWith("rows."))?.[1]}>
          <textarea id="ch-rows" className="min-h-24 w-full rounded border bg-transparent p-2 font-mono text-sm" value={text} onChange={(e) => setText(e.target.value)} />
        </Field>
        <Button size="sm" loading={save.isPending} disabled={!text.trim()} onClick={() => save.mutate()}>Save chart</Button>
      </>)}
    </div>
  );
}

// Fuel On Call Delivery: the service item a delivery charge is billed as, and its rate a litre
// (tax included) used when a delivery gives no charge of its own.
function DeliveryCharge({ branch, current }: { branch: string; current: NonNullable<Setup["summaryParty"]> }) {
  const { call, refresh } = usePumpCall();
  const companyId = useCompanyId();
  const items = useQuery({ queryKey: ["pump-items", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string; kind: string }[] }>(`/c/${companyId}/inventory/items`) });
  const [itemId, setItem] = useState(current.deliveryItemId ?? "");
  const [rate, setRate] = useState(current.deliveryRate ?? "");
  const save = useMutation({
    mutationFn: () => call(`branches/${branch}/delivery`, "PUT", { itemId, rate }),
    onSuccess: () => { toast.success("Delivery charge saved."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Delivery charge</h2>
      <p className="mb-2 text-sm text-muted-foreground">Each delivery&apos;s charge is billed on its invoice as this service item. Leave the rate empty to give each delivery its own charge.</p>
      <div className="flex flex-wrap items-end gap-2">
        <Field label="Service item" htmlFor="dc-item" error={fe.itemId}>
          <Select id="dc-item" value={itemId} onChange={(e) => setItem(e.target.value)}>
            <option value="">None</option>
            {(items.data?.items ?? []).filter((i) => i.kind === "service").map((i) => <option key={i.id} value={i.id}>{i.code} · {i.name}</option>)}
          </Select>
        </Field>
        <Field label="Charge a litre (tax included)" htmlFor="dc-rate" error={fe.rate}><Input id="dc-rate" inputMode="decimal" value={rate} onChange={(e) => setRate(e.target.value)} /></Field>
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save</Button>
      </div>
    </Card>
  );
}

// The party summary sales are billed to when a shift closes (an unregistered cash party), and the
// cash and bank accounts its cash, UPI and card tenders are received in.
function SummaryParty({ branch, current, accounts }: { branch: string; current: Setup["summaryParty"]; accounts: Setup["tenderAccounts"] }) {
  const { call, refresh } = usePumpCall();
  const companyId = useCompanyId();
  const list = useQuery({ queryKey: ["pump-customers", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string; gstin?: string | null }[] }>(`/c/${companyId}/sales/customers?pageSize=200`) });
  const [customerId, setCustomerId] = useState(current?.customerId ?? "");
  const [cashAccountId, setCash] = useState(current?.cashAccountId ?? "");
  const [bankAccountId, setBank] = useState(current?.bankAccountId ?? "");
  const [fleetAccountId, setFleet] = useState(current?.fleetAccountId ?? "");
  const [upiAccountId, setUpi] = useState(current?.upiAccountId ?? "");
  const [cardAccountId, setCardAcc] = useState(current?.cardAccountId ?? "");
  const [testingLimit, setTestingLimit] = useState(current?.testingLimit ?? "");
  const [netLoadingTds, setNetLoadingTds] = useState(current?.netLoadingTds ?? "");
  const save = useMutation({
    mutationFn: () => call(`branches/${branch}`, "PUT", { customerId, cashAccountId, bankAccountId, fleetAccountId, upiAccountId, cardAccountId, testingLimit, netLoadingTds }),
    onSuccess: () => { toast.success("Summary sale party saved."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Summary sale party and tender accounts</h2>
      <p className="mb-2 text-sm text-muted-foreground">
        {current ? `Summary sales post as approved invoices to ${current.customer} (${current.businessType}); cash, UPI and card tenders post as receipts against them.` : "Choose the party summary sales are billed to, and where tenders are received, before the first shift closes."}
      </p>
      <div className="flex flex-wrap items-end gap-2">
        <Field label="Party" htmlFor="sp-cust" error={fe.customerId ?? fe.businessTypeId}>
          <Select id="sp-cust" value={customerId} onChange={(e) => setCustomerId(e.target.value)}>
            <option value="">Choose</option>
            {(list.data?.items ?? []).filter((c) => !c.gstin).map((c) => <option key={c.id} value={c.id}>{c.code} · {c.name}</option>)}
          </Select>
        </Field>
        <Field label="Cash tenders into" htmlFor="sp-cash" error={fe.cashAccountId}>
          <Select id="sp-cash" value={cashAccountId} onChange={(e) => setCash(e.target.value)}>
            <option value="">Choose</option>
            {accounts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
          </Select>
        </Field>
        <Field label="UPI and card tenders into" htmlFor="sp-bank" error={fe.bankAccountId}>
          <Select id="sp-bank" value={bankAccountId} onChange={(e) => setBank(e.target.value)}>
            <option value="">Choose</option>
            {accounts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
          </Select>
        </Field>
        <Field label="Testing allowed a nozzle a shift (L)" htmlFor="sp-testing" error={fe.testingLimit}>
          <Input id="sp-testing" className="w-24" inputMode="decimal" placeholder="5" value={testingLimit} onChange={(e) => setTestingLimit(e.target.value)} />
        </Field>
        <Field label="Net Loading TDS kept by the oil company (%)" htmlFor="sp-tds" error={fe.netLoadingTds}>
          <Input id="sp-tds" className="w-24" inputMode="decimal" placeholder="0.10" value={netLoadingTds} onChange={(e) => setNetLoadingTds(e.target.value)} />
        </Field>
        <Field label="Fleet card tenders wait in" htmlFor="sp-fleet" error={fe.fleetAccountId}>
          <Select id="sp-fleet" value={fleetAccountId} onChange={(e) => setFleet(e.target.value)}>
            <option value="">None</option>
            {accounts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
          </Select>
        </Field>
        <Field label="UPI waits in (optional)" htmlFor="sp-upi" error={fe.upiAccountId}>
          <Select id="sp-upi" value={upiAccountId} onChange={(e) => setUpi(e.target.value)}>
            <option value="">The bank account</option>
            {accounts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
          </Select>
        </Field>
        <Field label="Card waits in (optional)" htmlFor="sp-card" error={fe.cardAccountId}>
          <Select id="sp-card" value={cardAccountId} onChange={(e) => setCardAcc(e.target.value)}>
            <option value="">The bank account</option>
            {accounts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
          </Select>
        </Field>
        <Button size="sm" loading={save.isPending} disabled={!customerId} onClick={() => save.mutate()}>Save</Button>
      </div>
    </Card>
  );
}

// The loss a branch allows for each product, as a share of its sales; the DSR flags a loss beyond it.
function LossLimits({ branch, tanks, limits }: { branch: string; tanks: Setup["tanks"]; limits: NonNullable<Setup["lossLimits"]> }) {
  const { call, refresh } = usePumpCall();
  const products = [...new Map(tanks.map((t) => [t.itemId, t.item])).entries()];
  const [itemId, setItem] = useState("");
  const [pct, setPct] = useState("");
  const save = useMutation({
    mutationFn: () => call(`branches/${branch}/loss-limits`, "PUT", { itemId, pct }),
    onSuccess: () => { toast.success("Allowed loss saved."); setPct(""); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Allowed loss</h2>
      <p className="mb-2 text-sm text-muted-foreground">The evaporation and handling loss allowed for each product, as a % of its sales. The DSR flags a loss beyond it.</p>
      {limits.map((l) => <div key={l.itemId} className="text-sm">{l.item}: {l.pct}%</div>)}
      <div className="mt-2 flex flex-wrap items-end gap-2">
        <Field label="Product" htmlFor="ll-item" error={fe.itemId}>
          <Select id="ll-item" value={itemId} onChange={(e) => setItem(e.target.value)}>
            <option value="">Choose</option>
            {products.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
          </Select>
        </Field>
        <Field label="Allowed loss (%)" htmlFor="ll-pct" error={fe.pct}><Input id="ll-pct" className="w-24" inputMode="decimal" value={pct} onChange={(e) => setPct(e.target.value)} /></Field>
        <Button size="sm" loading={save.isPending} disabled={!itemId} onClick={() => save.mutate()}>Save</Button>
      </div>
    </Card>
  );
}

// A credit customer's vehicles: once a customer has a list, a slip or order for them takes only a
// vehicle on it.
function CustomerVehicles() {
  const { call } = usePumpCall();
  const companyId = useCompanyId();
  const list = useQuery({ queryKey: ["pump-customers", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string; gstin?: string | null }[] }>(`/c/${companyId}/sales/customers?pageSize=200`) });
  const [customerId, setCustomer] = useState("");
  const current = usePump<string[]>(`customer-vehicles?customer=${customerId}`, !!customerId);
  const [text, setText] = useState<string | null>(null);
  const value = text ?? (current.data ?? []).join("\n");
  const save = useMutation({
    mutationFn: () => call(`customer-vehicles`, "PUT", { customerId, vehicles: value.split("\n").map((v) => v.trim()).filter(Boolean) }),
    onSuccess: () => { toast.success("Vehicle list saved."); setText(null); current.refetch(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Credit customer vehicles</h2>
      <p className="mb-2 text-sm text-muted-foreground">One vehicle number a line. With a list, credit slips and orders for the customer take only these vehicles; an empty list takes any.</p>
      <Field label="Customer" htmlFor="cv-cust" error={fe.customerId}>
        <Select id="cv-cust" value={customerId} onChange={(e) => { setCustomer(e.target.value); setText(null); }}>
          <option value="">Choose</option>
          {(list.data?.items ?? []).map((c) => <option key={c.id} value={c.id}>{c.code} · {c.name}</option>)}
        </Select>
      </Field>
      {customerId && (
        <div className="mt-2 space-y-2">
          <Field label="Vehicles" htmlFor="cv-list" error={fe.vehicles}>
            <textarea id="cv-list" className="min-h-24 w-full rounded-md border bg-background p-2 text-sm" value={value} onChange={(e) => setText(e.target.value)} />
          </Field>
          <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save</Button>
        </div>
      )}
    </Card>
  );
}

const COMPLIANCE_KINDS: [string, string][] = [["explosives_licence", "Explosives (PESO) licence"], ["stamping", "Legal Metrology stamping"], ["fire_safety", "Fire safety check"],
  ["trade_licence", "Trade licence"], ["pollution", "Pollution consent"], ["tank_calibration", "Tank calibration"], ["other", "Other"]];
type ComplianceRow = { id: string; kind: string; kindName: string; nozzle: string | null; tank: string | null; reference: string; validUntil: string; daysLeft: number; status: string; note: string | null };

// The licences, stampings and checks the station keeps valid, the most urgent first.
function Compliance({ branch, nozzles, tanks }: { branch: string; nozzles: Setup["nozzles"]; tanks: Setup["tanks"] }) {
  const { call } = usePumpCall();
  const q = usePump<ComplianceRow[]>(`compliance?branch=${branch}`, !!branch);
  const blank = { id: "", kind: "explosives_licence", nozzleId: "", tankId: "", reference: "", validUntil: "", note: "" };
  const [f, setF] = useState(blank);
  const save = useMutation({
    mutationFn: () => call(f.id ? `compliance/${f.id}` : "compliance", f.id ? "PUT" : "POST",
      { branchId: branch, kind: f.kind, nozzleId: f.nozzleId, tankId: f.tankId, reference: f.reference, validUntil: f.validUntil, note: f.note }),
    onSuccess: () => { toast.success("Compliance saved."); setF(blank); q.refetch(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Compliance register</h2>
      <p className="mb-2 text-sm text-muted-foreground">Licences, stamping of each nozzle and safety checks, with the date each runs out. Due means within 30 days.</p>
      <Loaded query={q}>
        {(rows) => rows.length === 0 ? <p className="text-sm text-muted-foreground">Nothing recorded yet.</p> : (
          <div className="space-y-1">
            {rows.map((r) => (
              <div key={r.id} className="flex flex-wrap items-center gap-2 text-sm" data-compliance={r.reference}>
                <Badge tone={r.status === "overdue" ? "danger" : r.status === "due" ? "warning" : "success"}>{r.status === "overdue" ? "Overdue" : r.status === "due" ? "Due" : "Valid"}</Badge>
                {r.kindName}{r.nozzle ? ` · nozzle ${r.nozzle}` : ""}{r.tank ? ` · tank ${r.tank}` : ""} · {r.reference} · till {r.validUntil.split("-").reverse().join("/")}
                <Button size="sm" variant="ghost" onClick={() => setF({ id: r.id, kind: r.kind, nozzleId: nozzles.find((n) => n.code === r.nozzle)?.id ?? "", tankId: tanks.find((t) => t.code === r.tank)?.id ?? "",
                  reference: r.reference, validUntil: r.validUntil, note: r.note ?? "" })}>Renew</Button>
              </div>
            ))}
          </div>
        )}
      </Loaded>
      <div className="mt-2 flex flex-wrap items-end gap-2">
        <Field label="What" htmlFor="cp-kind" error={fe.kind}>
          <Select id="cp-kind" value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })}>
            {COMPLIANCE_KINDS.map(([k, n]) => <option key={k} value={k}>{n}</option>)}
          </Select>
        </Field>
        {f.kind === "stamping" && (
          <Field label="Nozzle" htmlFor="cp-nozzle" error={fe.nozzleId}>
            <Select id="cp-nozzle" value={f.nozzleId} onChange={(e) => setF({ ...f, nozzleId: e.target.value })}>
              <option value="">Choose</option>
              {nozzles.map((n) => <option key={n.id} value={n.id}>{n.code}</option>)}
            </Select>
          </Field>
        )}
        {f.kind === "tank_calibration" && (
          <Field label="Tank" htmlFor="cp-tank" error={fe.tankId}>
            <Select id="cp-tank" value={f.tankId} onChange={(e) => setF({ ...f, tankId: e.target.value })}>
              <option value="">Choose</option>
              {tanks.map((t) => <option key={t.id} value={t.id}>{t.code}</option>)}
            </Select>
          </Field>
        )}
        <Field label="Licence or certificate no." htmlFor="cp-ref" error={fe.reference}><Input id="cp-ref" value={f.reference} onChange={(e) => setF({ ...f, reference: e.target.value })} /></Field>
        <Field label="Valid until" htmlFor="cp-until" error={fe.validUntil}><Input id="cp-until" type="date" value={f.validUntil} onChange={(e) => setF({ ...f, validUntil: e.target.value })} /></Field>
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>{f.id ? "Renew" : "Add"}</Button>
        {f.id && <Button size="sm" variant="ghost" onClick={() => setF(blank)}>Cancel</Button>}
      </div>
    </Card>
  );
}

function AddTank({ branch }: { branch: string }) {
  const { call, refresh } = usePumpCall();
  const companyId = useCompanyId();
  const items = useQuery({ queryKey: ["pump-items", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string; kind: string }[] }>(`/c/${companyId}/inventory/items`) });
  const [f, setF] = useState({ code: "", name: "", itemId: "", capacity: "", kind: "fixed", vehicle: "" });
  const add = useMutation({
    mutationFn: () => call("tanks", "POST", { ...f, vehicle: f.kind === "bowser" ? f.vehicle : "", branchId: branch }),
    onSuccess: () => { setF({ code: "", name: "", itemId: "", capacity: "", kind: "fixed", vehicle: "" }); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(add.error);
  return (
    <div className="mt-3 space-y-2 border-t pt-3">
      <Field label="Tank code" htmlFor="tk-code" error={fe.code}><Input id="tk-code" value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} /></Field>
      <Field label="Tank name" htmlFor="tk-name" error={fe.name}><Input id="tk-name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
      <Field label="Product" htmlFor="tk-item" error={fe.itemId}>
        <Select id="tk-item" value={f.itemId} onChange={(e) => setF({ ...f, itemId: e.target.value })}>
          <option value="">Choose</option>
          {(items.data?.items ?? []).filter((i) => i.kind === "goods").map((i) => <option key={i.id} value={i.id}>{i.code} · {i.name}</option>)}
        </Select>
      </Field>
      <Field label="Capacity (L)" htmlFor="tk-cap" error={fe.capacity}><Input id="tk-cap" inputMode="decimal" value={f.capacity} onChange={(e) => setF({ ...f, capacity: e.target.value })} /></Field>
      <Field label="Kind" htmlFor="tk-kind" error={fe.kind}>
        <Select id="tk-kind" value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })}><option value="fixed">Fixed tank</option><option value="bowser">Bowser (Fuel On Call)</option></Select>
      </Field>
      {f.kind === "bowser" && <Field label="Bowser vehicle no" htmlFor="tk-veh" error={fe.vehicle}><Input id="tk-veh" value={f.vehicle} onChange={(e) => setF({ ...f, vehicle: e.target.value })} /></Field>}
      <Button size="sm" loading={add.isPending} onClick={() => add.mutate()}>Add tank</Button>
    </div>
  );
}

function useCompanyId() {
  return useCompany().companyId;
}

function AddNozzle({ branch, tanks }: { branch: string; tanks: Setup["tanks"] }) {
  const { call, refresh } = usePumpCall();
  const [f, setF] = useState({ code: "", tankId: "" });
  const add = useMutation({
    mutationFn: () => call("nozzles", "POST", { ...f, branchId: branch }),
    onSuccess: () => { setF({ code: "", tankId: "" }); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(add.error);
  return (
    <div className="mt-3 space-y-2 border-t pt-3">
      <Field label="Nozzle code" htmlFor="nz-code" error={fe.code}><Input id="nz-code" value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} /></Field>
      <Field label="Draws from tank" htmlFor="nz-tank" error={fe.tankId}>
        <Select id="nz-tank" value={f.tankId} onChange={(e) => setF({ ...f, tankId: e.target.value })}>
          <option value="">Choose</option>
          {tanks.filter((t) => t.active).map((t) => <option key={t.id} value={t.id}>{t.code} · {t.item}</option>)}
        </Select>
      </Field>
      <Button size="sm" loading={add.isPending} onClick={() => add.mutate()}>Add nozzle</Button>
    </div>
  );
}

function AddDispenser({ branch }: { branch: string }) {
  const { call, refresh } = usePumpCall();
  const blank = { code: "", name: "", make: "", serialNo: "" };
  const [f, setF] = useState(blank);
  const add = useMutation({
    mutationFn: () => call("dispensers", "POST", { ...f, branchId: branch }),
    onSuccess: () => { setF(blank); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(add.error);
  return (
    <div className="mt-3 space-y-2 border-t pt-3">
      <Field label="Dispenser code" htmlFor="ds-code" error={fe.code}><Input id="ds-code" value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} /></Field>
      <Field label="Dispenser name" htmlFor="ds-name" error={fe.name}><Input id="ds-name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
      <Field label="Make" htmlFor="ds-make" error={fe.make}><Input id="ds-make" value={f.make} onChange={(e) => setF({ ...f, make: e.target.value })} /></Field>
      <Field label="Serial no" htmlFor="ds-serial" error={fe.serialNo}><Input id="ds-serial" value={f.serialNo} onChange={(e) => setF({ ...f, serialNo: e.target.value })} /></Field>
      <Button size="sm" loading={add.isPending} onClick={() => add.mutate()}>Add dispenser</Button>
    </div>
  );
}

// A nozzle, the tank it draws from, and the dispenser it sits on (changeable here).
function NozzleRow({ nozzle: n, dispensers }: { nozzle: Setup["nozzles"][number]; dispensers: NonNullable<Setup["dispensers"]> }) {
  const { call, refresh } = usePumpCall();
  const set = useMutation({
    mutationFn: (dispenserId: string) => call(`nozzles/${n.id}/dispenser`, "PUT", { dispenserId: dispenserId || null }),
    onSuccess: () => refresh(),
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <div className="flex items-center justify-between gap-2 text-sm" data-nozzle={n.code}>
      <span><code>{n.code}</code> → {n.tank ?? "no tank"}</span>
      {dispensers.length > 0 ? (
        <Select aria-label={`Dispenser of ${n.code}`} className="h-7 w-28 text-xs" value={n.dispenserId ?? ""} disabled={set.isPending} onChange={(e) => set.mutate(e.target.value)}>
          <option value="">No dispenser</option>
          {dispensers.filter((x) => x.active || x.id === n.dispenserId).map((x) => <option key={x.id} value={x.id}>{x.code}</option>)}
        </Select>
      ) : n.dispenser ? <span className="text-muted-foreground">{n.dispenser}</span> : null}
    </div>
  );
}

function AddRate({ branch, tanks }: { branch: string; tanks: Setup["tanks"] }) {
  const { call, refresh } = usePumpCall();
  const products = [...new Map(tanks.map((t) => [t.itemId, t.item])).entries()];
  const [f, setF] = useState({ itemId: "", rate: "", from: "" });
  const add = useMutation({
    // A rate more than 10% off the one in effect is asked again before it goes in.
    mutationFn: async () => {
      const body = { branchId: branch, itemId: f.itemId, rate: f.rate, from: new Date(f.from).toISOString() };
      try {
        return await call("rates", "POST", body);
      } catch (e) {
        if (errorMessage(e).includes("more than 10% off") && window.confirm(errorMessage(e) + " Save it anyway?")) return call("rates", "POST", { ...body, confirm: true });
        throw e;
      }
    },
    onSuccess: () => { setF({ itemId: "", rate: "", from: "" }); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(add.error);
  return (
    <div className="mt-3 space-y-2 border-t pt-3">
      <Field label="Product" htmlFor="rt-item" error={fe.itemId}>
        <Select id="rt-item" value={f.itemId} onChange={(e) => setF({ ...f, itemId: e.target.value })}>
          <option value="">Choose</option>
          {products.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
        </Select>
      </Field>
      <Field label="Rate per litre (₹)" htmlFor="rt-rate" error={fe.rate}><Input id="rt-rate" inputMode="decimal" value={f.rate} onChange={(e) => setF({ ...f, rate: e.target.value })} /></Field>
      <Field label="Takes effect" htmlFor="rt-from" error={fe.from}><Input id="rt-from" type="datetime-local" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} /></Field>
      <Button size="sm" loading={add.isPending} disabled={!f.from} onClick={() => add.mutate()}>Set rate</Button>
    </div>
  );
}

// ---------- Days ----------

/**
 * The pump days of a branch, for one kind of work: Fixed Pump entry (open the day and its shifts) or
 * Shift Closing (close shifts and the day, the day's summary and the vouchers it posted).
 */
export function PumpDaysView({ mode = "entry" }: { mode?: "entry" | "closing" }) {
  const { company, branchId, href } = useCompany();
  const allowed = useAllowed("pump.day");
  const closing = mode === "closing";
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const q = usePump<{ days: Day[] }>(`days?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = usePumpCall();
  // A DSR row opens Shift Closing at its day (?day=…), with the day's summary and vouchers.
  const asked = useSearchParams().get("day") ?? "";
  const [picked, setSummary] = useState<string | null>(null);
  const summary = picked ?? (closing ? asked : "");
  const [opening, setOpening] = useState<{ day: string; supervisorId: string; startTime: string } | null>(null);
  const staff = usePump<{ staff: { id: string; code: string; name: string }[] }>(`staff?branch=${branch}`, allowed && !!branch && !!opening);
  const act = useMutation({
    mutationFn: ({ path, body }: { path: string; body?: unknown }) => call(path, "POST", body ?? {}),
    onSuccess: () => refresh(),
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      {closing ? (
        <PageHeader title="Shift and day closing" description="Close each shift from its page once its stock, tenders and cash agree, then close the day. Each day lists the vouchers it posted." />
      ) : (
        <PageHeader title="Pump days and shifts" description="The Day Manager opens each day and its shifts; the Shift Manager enters meter readings, bills, tenders and credit slips on the shift."
          actions={<Link className="inline-flex h-9 items-center rounded-md bg-primary px-3 text-sm text-primary-foreground" href={href("pump/day-start")}>Day Start</Link>} />
      )}
      <BranchPick value={branch} onChange={setBranch} />
      {opening && (
        <Card className="flex flex-wrap items-end gap-3 p-3" data-open-shift>
          <Field label="Shift Supervisor Incharge" htmlFor="os-sup">
            <Select id="os-sup" value={opening.supervisorId} onChange={(e) => setOpening({ ...opening, supervisorId: e.target.value })}>
              <option value="">Choose…</option>
              {(staff.data?.staff ?? []).map((s) => <option key={s.id} value={s.id}>{s.name} ({s.code})</option>)}
            </Select>
          </Field>
          <Field label="Shift Start Time (empty: now)" htmlFor="os-start"><Input id="os-start" type="time" step={1} value={opening.startTime} onChange={(e) => setOpening({ ...opening, startTime: e.target.value })} /></Field>
          <Button loading={act.isPending} onClick={() => act.mutate({ path: `days/${opening.day}/shifts`, body: { supervisorId: opening.supervisorId, startTime: opening.startTime } }, { onSuccess: () => setOpening(null) })}>Open shift</Button>
          <Button variant="outline" onClick={() => setOpening(null)}>Cancel</Button>
        </Card>
      )}
      <Loaded query={q}>
        {(d) => d.days.length === 0 ? (
          <Card><EmptyState icon={<Fuel />} title="No pump day yet">Start the day on Day Start, then open its first shift here.</EmptyState></Card>
        ) : (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Day</TH><TH>Status</TH><TH>Shifts</TH><TH>Opened by</TH><TH>Closed by</TH><TH>Actions</TH></tr></THead>
              <tbody>
                {d.days.map((day) => (
                  <TR key={day.id} data-day={day.day}>
                    <TD>{day.day.split("-").reverse().join("/")}</TD>
                    <TD><Badge tone={day.status === "open" ? "warning" : STATE_TONE[day.state ?? "Closed"] ?? "success"}>{day.state ?? (day.status === "open" ? "Open" : "Closed")}</Badge></TD>
                    <TD>
                      <div className="flex flex-wrap gap-2">
                        {day.shifts.map((s) => <Link key={s.id} className="underline" href={href(`pump/shifts/${s.id}`)} title={s.recovery?.message} data-shift-recovery={s.recovery ? "" : undefined}>
                          {s.recovery ? `Shift ${s.no} (recovery required)` : closing && (s.status === "open" || s.status === "correction") ? `${s.status === "correction" ? "Reclose" : "Close"} shift ${s.no}` : `Shift ${s.no} (${s.status})`}</Link>)}
                      </div>
                    </TD>
                    <TD>{day.openedBy}</TD>
                    <TD>{day.closedBy}</TD>
                    <TD>
                      {closing && <Button variant="ghost" size="sm" onClick={() => setSummary(summary === day.id ? "" : day.id)}>{summary === day.id ? "Hide summary" : "Summary and vouchers"}</Button>}
                      {(day.status === "open" || day.status === "correction") && (
                        <div className="flex gap-1">
                          {!closing && day.status === "open" && <Button variant="ghost" size="sm" onClick={() => setOpening({ day: day.id, supervisorId: "", startTime: "" })}>Open shift</Button>}
                          {closing && <Button variant="ghost" size="sm" onClick={() => act.mutate({ path: `days/${day.id}/close` })}>{day.status === "correction" ? "Reclose day" : "Close day"}</Button>}
                        </div>
                      )}
                    </TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
      {closing && summary && <Card className="overflow-x-auto p-3"><h2 className="mb-1 font-medium">Day summary</h2><DaySummaryCard dayId={summary} /></Card>}
      {closing && summary && <Card className="overflow-x-auto p-3" data-testid="day-vouchers"><h2 className="mb-1 font-medium">Vouchers this day posted</h2><DayVouchers dayId={summary} /></Card>}
      {!closing && branch && <Complaints branch={branch} />}
    </div>
  );
}

type DayVoucher = { kind: string; resource: string; id: string; no: string | null; date: string; amount: string; status: string; shift: number | null; shiftId: string | null; from: string };

const voucherPaths: Record<string, string> = { invoice: "sales/invoices", receipt: "finance/payments", journal: "finance/journals", stock_adjustment: "inventory/adjustments" };
const voucherNames: Record<string, string> = { invoice: "Sales invoice", receipt: "Receipt", journal: "Journal", stock_adjustment: "Stock adjustment" };

/**
 * The vouchers a pump day posted through the shared engines, each opening its own Common screen
 * (the source voucher) when the user may view it; one shift's when shiftId is given.
 */
export function DayVouchers({ dayId, shiftId }: { dayId: string; shiftId?: string }) {
  const { href, perms } = useCompany();
  const q = usePump<{ vouchers: DayVoucher[] }>(`days/${dayId}/vouchers`, !!dayId);
  return (
    <Loaded query={q}>
      {(d) => {
        const rows = shiftId ? d.vouchers.filter((v) => v.shiftId === shiftId) : d.vouchers;
        if (rows.length === 0) return <p className="text-sm text-muted-foreground">No voucher posted yet. Vouchers post when a shift or the day closes, or a dip difference is approved.</p>;
        return (
          <Table>
            <THead><tr><TH>Voucher</TH><TH>No</TH><TH>Date</TH><TH>Amount ₹</TH><TH>Shift</TH><TH>From</TH></tr></THead>
            <tbody>
              {rows.map((v) => {
                const may = can(perms, v.resource, "VIEW");
                const label = v.no ?? `${voucherNames[v.kind]} (draft)`;
                return (
                  <TR key={`${v.kind}-${v.id}`} data-voucher={v.no ?? v.id}>
                    <TD>{voucherNames[v.kind] ?? v.kind}</TD>
                    <TD>{may ? <Link className="underline" href={href(`${voucherPaths[v.kind]}/${v.id}`)}>{label}</Link> : label}</TD>
                    <TD>{v.date.split("-").reverse().join("/")}</TD>
                    <TD className="tabular-nums">{v.kind === "stock_adjustment" ? "" : v.amount}</TD>
                    <TD>{v.shift && v.shiftId ? <Link className="underline" href={href(`pump/shifts/${v.shiftId}`)}>Shift {v.shift}</Link> : "Day"}</TD>
                    <TD>{v.from}</TD>
                  </TR>
                );
              })}
            </tbody>
          </Table>
        );
      }}
    </Loaded>
  );
}

/** Settlement (Petroleum reports): card, UPI and fleet card payouts against what was tendered. */
export function PumpSettlementsView() {
  const { company, branchId } = useCompany();
  const allowed = useAllowed("pump.day");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Settlement" description="What the bank or oil company paid out of each clearing account, less its charges, against what was tendered." />
      <BranchPick value={branch} onChange={setBranch} />
      {branch && <Settlements branch={branch} />}
    </div>
  );
}

/** Stock reconciliation (Petroleum reports): book stock against each tank's last accepted dip. */
export function PumpStockCheckView() {
  const { company, branchId } = useCompany();
  const allowed = useAllowed("pump.dip");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Stock reconciliation" description="Each tank's book stock against its last accepted dip. A difference is settled on Tank dips by a checked dip." />
      <BranchPick value={branch} onChange={setBranch} />

    </div>
  );
}

type SettlementList = { rows: { id: string; day: string; mode: string; reversed: string | null; from: string; to: string; gross: string; charges: string; net: string; reference: string | null; entryNo: string | null }[];
  pending: { mode: string; account: string; tendered: string; settled: string; outstanding?: string; reversed?: string; balance: string }[] };

const modeNames: Record<string, string> = { upi: "UPI", card: "Card", fleet: "Fleet card" };
const resolutionNames: Record<string, string> = { recover: "recovered from the employee", write_off: "written off", excess_income: "taken as income" };
const newKey = () => (globalThis.crypto?.randomUUID ? globalThis.crypto.randomUUID() : "");

// Card, UPI and fleet card settlements: the bank or oil company paying out a clearing account, less
// its charges.
function Settlements({ branch }: { branch: string }) {
  const { call, refresh } = usePumpCall();
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const setup = usePump<Setup>(`setup?branch=${branch}`, !!branch);
  const q = usePump<SettlementList>(`settlements?branch=${branch}&from=${today.slice(0, 8)}01&to=${today}`, !!branch);
  const blank = { day: today, mode: "", toAccountId: "", gross: "", charges: "", chargeAccountId: "", reference: "" };
  const [f, setF] = useState(blank);
  // One key a submit: a retry after a lost answer gets the same settlement, not a second one.
  const [key, setKey] = useState(newKey);
  const save = useMutation({
    mutationFn: () => call("settlements", "POST", { branchId: branch, ...f, requestKey: key }),
    onSuccess: () => { toast.success("Settlement posted."); setF(blank); setKey(newKey()); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const reverse = useMutation({
    mutationFn: ({ id, reason }: { id: string; reason: string }) => call(`settlements/${id}/reverse`, "POST", { reason }),
    onSuccess: () => { toast.success("Settlement reversed."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  const cash = setup.data?.tenderAccounts ?? [];
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Card, UPI and fleet card settlements</h2>
      <p className="mb-2 text-sm text-muted-foreground">When the bank or the oil company pays out, the gross leaves the clearing account, the net arrives in the bank, and the charges go to an expense.</p>
      <Loaded query={q}>
        {(d) => (
          <div className="space-y-1 text-sm">
            <RecoveryNotice data={[d]} />
            {d.pending.map((p) => <div key={p.mode} data-pending-mode={p.mode}>{modeNames[p.mode]} ({p.account}): tendered ₹{p.tendered}, settled ₹{p.settled}, outstanding ₹{p.outstanding ?? "—"}, reversed ₹{p.reversed ?? "0.00"}; the account holds ₹{p.balance} (a settlement takes no more than the outstanding)</div>)}
            {d.rows.map((r) => (
              <div key={r.id} data-settlement-row={r.id} className={r.reversed ? "text-muted-foreground line-through" : undefined}>
                {r.day.split("-").reverse().join("/")} · {modeNames[r.mode]} · {r.from} → {r.to}: ₹{r.gross} less ₹{r.charges} = ₹{r.net}{r.reference ? ` · ${r.reference}` : ""}{r.entryNo ? ` · ${r.entryNo}` : ""}
                {r.reversed ? ` · reversed: ${r.reversed}` : (
                  <Button size="sm" variant="ghost" className="ml-2" onClick={() => { const reason = window.prompt("Why is this settlement reversed?"); if (reason) reverse.mutate({ id: r.id, reason }); }}>Reverse</Button>
                )}
              </div>
            ))}
          </div>
        )}
      </Loaded>
      <div className="mt-2 flex flex-wrap items-end gap-2">
        <Field label="Day received" htmlFor="st-day" error={fe.day}><Input id="st-day" type="date" value={f.day} onChange={(e) => setF({ ...f, day: e.target.value })} /></Field>
        <Field label="Settles" htmlFor="st-mode" error={fe.mode ?? fe.fromAccountId}>
          <Select id="st-mode" value={f.mode} onChange={(e) => setF({ ...f, mode: e.target.value })}><option value="">Choose</option>{Object.entries(modeNames).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</Select>
        </Field>
        <Field label="Into bank" htmlFor="st-to" error={fe.toAccountId}>
          <Select id="st-to" value={f.toAccountId} onChange={(e) => setF({ ...f, toAccountId: e.target.value })}><option value="">Choose</option>{cash.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</Select>
        </Field>
        <Field label="Gross (₹)" htmlFor="st-gross" error={fe.gross}><Input id="st-gross" inputMode="decimal" value={f.gross} onChange={(e) => setF({ ...f, gross: e.target.value })} /></Field>
        <Field label="Charges (₹)" htmlFor="st-charges" error={fe.charges}><Input id="st-charges" inputMode="decimal" value={f.charges} onChange={(e) => setF({ ...f, charges: e.target.value })} /></Field>
        <Field label="Charges to" htmlFor="st-chacc" error={fe.chargeAccountId}>
          <Select id="st-chacc" value={f.chargeAccountId} onChange={(e) => setF({ ...f, chargeAccountId: e.target.value })}><option value="">Choose</option>{(setup.data?.expenseAccounts ?? []).map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</Select>
        </Field>
        <Field label="Settlement no." htmlFor="st-ref" error={fe.reference}><Input id="st-ref" value={f.reference} onChange={(e) => setF({ ...f, reference: e.target.value })} /></Field>
        <Button size="sm" loading={save.isPending} disabled={!f.mode || !f.toAccountId || !f.gross || !f.reference.trim()} onClick={() => save.mutate()}>Post settlement</Button>
      </div>
    </Card>
  );
}

// Cash handed over and taken: each salesman's cash to the shift manager while the shift is open,
// counted on the spot; then the closed shift's cash to the day manager, who accepts it with a count.
// Only the actions the stage, the user, the shift and the day allow are offered (handover.go checks
// them again at the time of the write).
export const toPaise = (v: string | null | undefined): number | null => {
  const m = /^\s*(-)?(\d+)(?:\.(\d{1,2}))?\s*$/.exec(v ?? "");
  if (!m) return null;
  const n = Number(m[2]) * 100 + Number((m[3] ?? "").padEnd(2, "0"));
  return m[1] ? -n : n;
};

function CashHandovers({ shift, salesmen, onDirty, onSaving }: { shift: Shift; salesmen: string[]; onDirty?: (dirty: boolean) => void; onSaving?: (saving: boolean) => void }) {
  const { call, refresh } = usePumpCall();
  const { perms } = useCompany();
  const me = useMe();
  // A posted shift: closed, or in correction with its postings standing (no recovery reason).
  const posted = (shift.status === "closed" || shift.status === "correction") && !shift.recovery;
  const dayOpen = shift.dayStatus === undefined || shift.dayStatus === "open" || shift.dayStatus === "correction";
  const setup = usePump<Setup>(`setup?branch=${shift.branchId}`, shift.status === "closed");
  // A salesman's cash is handed over while the shift is Open or in Correction (handover.go).
  const takes = (shift.status === "open" || (shift.status === "correction" && !shift.recovery)) && can(perms, "pump.shift", "EDIT");
  const [f, setF] = useState({ salesman: "", amount: "", counted: "", note: "", toUserId: "" });
  const [acc, setAcc] = useState<{ counted: string; note: string; employeeId: string; responsible: string } | null>(null);
  // FP-23: each send carries the form as it was sent; its answer clears only the fields that still
  // hold what was sent, so anything typed meanwhile stays, and a failed send keeps the form. One send
  // at a time: a second press before the first answers sends nothing.
  type HandoverSend = { path: string; body: Record<string, string>; sent?: typeof f; sentAcc?: NonNullable<typeof acc> };
  const sending = useRef(false);
  // FP-26: a salesman handover carries its request key. After an answer that was lost, pressing Take
  // cash again with the same values resends the same key, so the server returns what it saved (or
  // says a newer handover replaced it) and writes nothing twice. A correction names the handover on
  // screen it replaces; if that changed meanwhile the server refuses and nothing is overwritten.
  const unconfirmed = useRef<{ sig: string; key: string } | null>(null);
  const run = useMutation({
    mutationFn: ({ path, body }: HandoverSend) => call(path, "POST", body),
    onSuccess: (_r, v) => {
      if (unconfirmed.current?.key === v.body.requestKey) unconfirmed.current = null;
      toast.success("Handover recorded.");
      if (v.sent) { const sent = v.sent; setF((cur) => Object.fromEntries(Object.entries(cur).map(([k, x]) => [k, x === sent[k as keyof typeof sent] ? "" : x])) as typeof cur); }
      if (v.sentAcc) { const sent = v.sentAcc; setAcc((cur) => (cur && JSON.stringify(cur) === JSON.stringify(sent) ? null : cur)); }
      refresh();
    },
    onError: (e, v) => {
      toast.error(errorMessage(e));
      if (e instanceof ApiError && e.status < 500) { if (unconfirmed.current?.key === v.body.requestKey) unconfirmed.current = null; refresh(); }
    },
    onSettled: () => { sending.current = false; },
  });
  const send = (v: HandoverSend) => { if (sending.current || run.isPending) return; sending.current = true; run.mutate(v); };
  const takeCash = () => {
    const mine = rows.find((h) => h.stage === "salesman" && h.from.trim().toLowerCase() === f.salesman.trim().toLowerCase());
    const body: Record<string, string> = { salesman: f.salesman, amount: f.amount, counted: f.counted, note: f.note, replaces: mine?.id ?? "" };
    const sig = JSON.stringify(body);
    const key = unconfirmed.current?.sig === sig ? unconfirmed.current.key : crypto.randomUUID();
    unconfirmed.current = { sig, key };
    send({ path: `shifts/${shift.id}/cash-handovers`, body: { ...body, requestKey: key }, sent: { ...f } });
  };
  // FP-20: a handover typed and not yet taken is unsaved: it holds the shift's Save and Close until it
  // is taken or discarded, and a handover on its way holds them too.
  const blankHandover = { salesman: "", amount: "", counted: "", note: "", toUserId: "" };
  const handoverDirty = Object.values(f).some((v) => v !== "") || (acc !== null && Object.values(acc).some((v) => v !== ""));
  useEffect(() => { onDirty?.(handoverDirty); }, [handoverDirty, onDirty]);
  useEffect(() => { onSaving?.(run.isPending); }, [run.isPending, onSaving]);
  const fe = fieldErrors(run.error);
  const rows = shift.handovers ?? [];
  const toDay = rows.find((h) => h.stage === "day");
  const myId = me.data?.user?.id;
  const approver = can(perms, "pump.day", "APPROVE");
  const handsOver = shift.status === "closed" && dayOpen && !toDay?.acceptedAt && can(perms, "pump.shift", "EDIT");
  const accepts = posted && dayOpen && approver && !!toDay && !toDay.acceptedAt && !!myId && toDay.toUserId === myId;
  const employees = usePump<CashOptions>(`shifts/${shift.id}/cash-options`, accepts);
  const accDiffers = acc !== null && toDay !== undefined && toPaise(acc.counted) !== null && toPaise(acc.counted) !== toPaise(toDay.amount);
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Cash handover</h2>
      <div className="space-y-1 text-sm">
        {rows.map((h) => {
          const diff = toPaise(h.difference) ?? 0;
          const resolves = h.stage === "day" && !!h.acceptedAt && diff !== 0 && !h.resolution && posted && dayOpen && approver && !!myId && h.toUserId !== myId;
          return (
            <div key={h.id} data-handover={h.stage}>
              {h.stage === "salesman" ? "Salesman" : "To the day manager"}: {h.from} → {h.to}, ₹{h.amount} at {new Date(h.handedAt).toLocaleTimeString("en-GB", { timeZone: "Asia/Kolkata", hour12: false })}
              {h.counted !== null ? ` · counted ₹${h.counted}${diff !== 0 ? ` (difference ₹${h.difference})` : ""}` : " · waits for acceptance"}
              {h.note ? ` · ${h.note}` : ""}
              {h.responsible ? ` · answers for it: ${h.responsible}` : ""}
              {h.resolution ? ` · resolved: ${resolutionNames[h.resolution] ?? h.resolution}${h.resolvedBy ? ` by ${h.resolvedBy}` : ""}${h.entryNo ? ` (${h.entryNo})` : ""}` : ""}
              {h.stage === "day" && !!h.acceptedAt && diff < 0 && !h.resolution && !h.responsibleEmployeeId && (
                <div className="text-muted-foreground" data-no-recovery="">No employee was chosen when this cash was accepted, so the shortage cannot be recovered through payroll until another manager names the employee (Name employee).</div>
              )}
              {resolves && !!h.acceptedAt && diff < 0 && !h.responsibleEmployeeId && (
                <Button size="sm" variant="ghost" className="ml-2" data-name-employee={h.id} onClick={() => {
                  const list = employees.data?.employees ?? [];
                  const pick = window.prompt(`Employee who answers for the shortage: ${list.map((e, i) => `${i + 1}. ${e.name}`).join("  ")}`);
                  const employeeId = list[Number(pick) - 1]?.id; if (!employeeId) return;
                  const note = window.prompt("Why this employee") ?? "";
                  send({ path: `cash-handovers/${h.id}/responsible`, body: { employeeId, note } });
                }}>Name employee</Button>
              )}
              {resolves && (
                <Button size="sm" variant="ghost" className="ml-2" data-resolve={h.id} onClick={() => {
                  const kind = diff < 0 ? window.prompt("Settle the shortage: type recover (from the employee) or write_off", h.responsibleEmployeeId ? "recover" : "write_off") : "excess_income";
                  if (!kind) return;
                  const accounts = kind === "write_off" ? setup.data?.expenseAccounts ?? [] : kind === "excess_income" ? setup.data?.incomeAccounts ?? [] : [];
                  let accountId = "";
                  if (accounts.length) {
                    const pick = window.prompt(`Account: ${accounts.map((a, i) => `${i + 1}. ${a.name}`).join("  ")}`, "1");
                    accountId = accounts[Number(pick) - 1]?.id ?? "";
                  }
                  const note = window.prompt("What was decided") ?? "";
                  send({ path: `cash-handovers/${h.id}/resolve`, body: { resolution: kind, accountId, note } });
                }}>Resolve difference</Button>
              )}
            </div>
          );
        })}
      </div>
      {takes && (
        <div className="mt-2 flex flex-wrap items-end gap-2">
          <Field label="Salesman" htmlFor="ho-sm" error={fe.salesman}>
            <Select id="ho-sm" value={f.salesman} onChange={(e) => setF({ ...f, salesman: e.target.value })}><option value="">Choose</option>{salesmen.map((n) => <option key={n} value={n}>{n}</option>)}</Select>
          </Field>
          <Field label="Handed over (₹)" htmlFor="ho-amt" error={fe.amount}><Input id="ho-amt" inputMode="decimal" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} /></Field>
          <Field label="You counted (₹)" htmlFor="ho-cnt" error={fe.counted}><Input id="ho-cnt" inputMode="decimal" value={f.counted} onChange={(e) => setF({ ...f, counted: e.target.value })} /></Field>
          <Field label="Why they differ" htmlFor="ho-note" error={fe.note}><Input id="ho-note" value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} /></Field>
          <Button size="sm" loading={run.isPending} disabled={!f.salesman || !f.amount || !f.counted}
            onClick={takeCash}>Take cash</Button>
          {handoverDirty && !run.isPending && <Button size="sm" variant="ghost" onClick={() => setF(blankHandover)}>Discard</Button>}
        </div>
      )}
      {handsOver && (
        <div className="mt-2 flex flex-wrap items-end gap-2">
          <Field label="Hand to day manager" htmlFor="ho-to" error={fe.toUserId}>
            <Select id="ho-to" value={f.toUserId} onChange={(e) => setF({ ...f, toUserId: e.target.value })}><option value="">Choose</option>{(setup.data?.dayManagers ?? []).map((u) => <option key={u.id} value={u.id}>{u.name}</option>)}</Select>
          </Field>
          <Field label="Amount (₹)" htmlFor="ho-damt" error={fe.amount}><Input id="ho-damt" inputMode="decimal" value={f.amount} placeholder={shift.countedCash ?? ""} onChange={(e) => setF({ ...f, amount: e.target.value })} /></Field>
          <Button size="sm" loading={run.isPending} disabled={!f.toUserId}
            onClick={() => send({ path: `shifts/${shift.id}/cash-handovers/day`, body: { toUserId: f.toUserId, amount: f.amount || (shift.countedCash ?? "0") }, sent: { ...f } })}>Hand over</Button>
          {handoverDirty && !run.isPending && <Button size="sm" variant="ghost" onClick={() => setF(blankHandover)}>Discard</Button>}
        </div>
      )}
      {accepts && toDay && (acc === null ? (
        <Button size="sm" variant="ghost" className="mt-2" onClick={() => setAcc({ counted: "", note: "", employeeId: "", responsible: "" })}>Accept as day manager</Button>
      ) : (
        <div className="mt-2 flex flex-wrap items-end gap-2" data-accept-form="">
          <Field label="You counted (₹)" htmlFor="ho-acnt" error={fe.counted}><Input id="ho-acnt" inputMode="decimal" value={acc.counted} onChange={(e) => setAcc({ ...acc, counted: e.target.value })} /></Field>
          {accDiffers && <>
            <Field label="Why your count differs" htmlFor="ho-anote" error={fe.note}><Input id="ho-anote" value={acc.note} onChange={(e) => setAcc({ ...acc, note: e.target.value })} /></Field>
            <Field label="Employee who answers for it" htmlFor="ho-aemp" error={fe.employeeId ?? fe.responsible}>
              <Select id="ho-aemp" value={acc.employeeId} onChange={(e) => setAcc({ ...acc, employeeId: e.target.value })}>
                <option value="">Not an employee (name below)</option>{(employees.data?.employees ?? []).map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
              </Select>
            </Field>
            {!acc.employeeId && <Field label="Or the person's name (no payroll recovery)" htmlFor="ho-aresp"><Input id="ho-aresp" value={acc.responsible} onChange={(e) => setAcc({ ...acc, responsible: e.target.value })} /></Field>}
          </>}
          <Button size="sm" loading={run.isPending} disabled={toPaise(acc.counted) === null}
            onClick={() => send({ path: `cash-handovers/${toDay.id}/accept`, body: accDiffers
              ? { counted: acc.counted, note: acc.note, employeeId: acc.employeeId, responsible: acc.employeeId ? "" : acc.responsible }
              : { counted: acc.counted, note: "", employeeId: "", responsible: "" }, sentAcc: { ...acc } })}>Accept</Button>
          <Button size="sm" variant="ghost" onClick={() => setAcc(null)}>Cancel</Button>
        </div>
      ))}
    </Card>
  );
}

type DayTotals = { litres: string; tendered: string; cash: string; counted: string; accepted: string };
type DaySummary = { day: string; status: string; shifts: { id: string; no: number; status: string; state?: string; counts?: "posted" | "open" | "none"; recovery?: { cause: string; message: string } | null; litres: string; tendered: string; cash: string;
  countedCash: string | null; handedToDay: string | null; acceptedCash: string | null }[];
  handovers: Handover[]; totals: DayTotals; openTotals?: DayTotals };

// The day manager's view of a day: every shift's sale, tenders and cash with its state, then the
// posted shifts' totals (closed shifts and corrections whose postings stand, each once) and the open
// shifts' apart. A reversed shift or one needing recovery is listed but counts in neither.
function DaySummaryCard({ dayId }: { dayId: string }) {
  const q = usePump<DaySummary>(`days/${dayId}/summary`, true);
  const note = { posted: "", open: " · open, not posted", none: " · not in the totals" } as const;
  return (
    <Loaded query={q}>
      {(d) => (
        <Table>
          <THead><tr><TH>Shift</TH><TH>Litres</TH><TH>Tendered</TH><TH>Cash tenders</TH><TH>Counted</TH><TH>To day manager</TH><TH>Accepted</TH></tr></THead>
          <tbody>
            {d.shifts.map((s) => (
              <TR key={s.id} data-summary-shift={s.no} data-counts={s.counts ?? ""}><TD>Shift {s.no} ({s.recovery ? "Recovery required" : s.state ?? s.status}){s.counts ? note[s.counts] : ""}
                {s.recovery && <div className="text-xs text-destructive" data-summary-recovery="">{s.recovery.message}</div>}</TD><TD>{s.litres}</TD><TD>₹{s.tendered}</TD><TD>₹{s.cash}</TD><TD>{s.countedCash ? `₹${s.countedCash}` : ""}</TD>
                <TD>{s.handedToDay ? `₹${s.handedToDay}` : ""}</TD><TD>{s.acceptedCash ? `₹${s.acceptedCash}` : ""}</TD></TR>
            ))}
            <TR className="font-medium" data-summary-total="posted"><TD>Posted total</TD><TD>{d.totals.litres}</TD><TD>₹{d.totals.tendered}</TD><TD>₹{d.totals.cash}</TD><TD>₹{d.totals.counted}</TD><TD /><TD>₹{d.totals.accepted}</TD></TR>
            {d.openTotals && d.shifts.some((s) => s.counts === "open") && (
              <TR data-summary-total="open"><TD>Open shifts (not posted)</TD><TD>{d.openTotals.litres}</TD><TD>₹{d.openTotals.tendered}</TD><TD>₹{d.openTotals.cash}</TD><TD>₹{d.openTotals.counted}</TD><TD /><TD>₹{d.openTotals.accepted}</TD></TR>
            )}
          </tbody>
        </Table>
      )}
    </Loaded>
  );
}

type StockCheckRow = { itemId: string; item: string; stock: string; tanks: string; difference: string | null; openShifts: number;
  lines: { tank: string; lastDip: string | null; dipAt: string | null; since: string; book: string | null }[] };

// The shared stock of each fuel against its tanks' books: each tank's last accepted dip carried
// forward by what came in and went out since.
function StockCheck({ branch }: { branch: string }) {
  const q = usePump<StockCheckRow[]>(`report/stock-check?branch=${branch}`, true);
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Stock against tanks</h2>
      <Loaded query={q}>
        {(rows) => (
          <div className="space-y-1 text-sm">
            {rows.map((r) => (
              <div key={r.itemId} data-stock-check={r.item}>
                <span className="font-medium">{r.item}</span>: stock {r.stock} L, tanks {r.tanks} L{" · "}
                {r.difference === null ? "a tank has no dip yet" : <Badge tone={r.difference === "0.000" ? "success" : "warning"}>difference {r.difference} L</Badge>}
                {r.openShifts > 0 && ` · ${r.openShifts} shift(s) still open count in neither`}
                <div className="text-xs text-muted-foreground">{r.lines.map((l) => `${l.tank}: ${l.book ?? "no dip"}${l.lastDip ? ` (dip ${l.lastDip}, since ${l.since})` : ""}`).join(" · ")}</div>
              </div>
            ))}
          </div>
        )}
      </Loaded>
    </Card>
  );
}

// ---------- Shift ----------

export function PumpShiftRoute() {
  const { shiftId } = useParams<{ shiftId: string }>();
  return <PumpShiftView shiftId={shiftId} />;
}

export function PumpShiftView({ shiftId }: { shiftId: string }) {
  const allowed = useAllowed("pump.shift");
  const q = usePump<Shift>(`shifts/${shiftId}`, allowed);
  const { put } = usePumpCall();
  // The editor starts afresh from a newer version only while it holds no unsaved change; with unsaved
  // changes it keeps them and says the shift was saved meanwhile (no silent loss). After its own save
  // it starts from the version the server answered, never from a version it predicted (FPR-10).
  const dirty = useRef(false);
  const [mounted, setMounted] = useState<number | null>(null);
  const version = q.data?.version;
  useEffect(() => {
    // Only forward: an answer of an older version that lands after a save never takes the form back.
    if (version !== undefined && (mounted === null || (version > mounted && !dirty.current))) setMounted(version);
  }, [version, mounted]);
  if (!allowed) return <NoAccess />;
  return (
    <Loaded query={q}>
      {(s) => <ShiftEditor key={`${s.id}:${mounted ?? s.version}`} shift={s} onDirty={(d) => { dirty.current = d; }}
        onSaved={(saved) => { dirty.current = false; put(`shifts/${shiftId}`, saved); setMounted(saved.version); }} />}
    </Loaded>
  );
}

/**
 * Why a shift cannot be closed or reclosed now, or null when it can (FPR-09). The header's and the
 * Final Reconciliation's buttons both read this one answer, and the close request is sent only
 * when it is null, so a form with unsaved, stale, saving or inconsistent values sends no close.
 */
export function closeBlock(x: { status: string; canApprove: boolean; recovery?: { message: string } | null; correctionHold?: string | null; problems: string[]; mainDirty: boolean; childDirty: string[];
  saving: boolean; stale: boolean; behind: boolean; reconReady: boolean; reconCanClose?: boolean; reconVersion?: number; base: number }): string | null {
  if (x.status !== "open" && x.status !== "correction") return "The shift is not open or in correction.";
  if (!x.canApprove) return "Closing a shift needs the approve right on shifts.";
  if (x.recovery) return `Recovery required: ${x.recovery.message}`;
  if (x.correctionHold) return x.correctionHold;
  if (x.saving) return "Wait until the save finishes.";
  if (x.mainDirty) return "Save your changes first.";
  if (x.childDirty.length > 0) return `Save or cancel your changes in ${x.childDirty.join(" and ")} first.`;
  if (x.stale) return "Someone saved this shift after you opened it. Open it again first.";
  if (x.behind) return "Loading the saved shift…";
  if (x.problems.length > 0) return "The shift is not ready to close: settle what is listed first.";
  if (!x.reconReady) return "Loading the Final Reconciliation…";
  if (x.reconVersion !== undefined && x.reconVersion !== x.base) return "The Final Reconciliation is of another version. Open the shift again first.";
  if (x.reconCanClose === false) return "The Final Reconciliation does not allow the close yet.";
  return null;
}

/** The note a register or report gives when its totals leave shifts needing recovery out (FPR-12). */
function RecoveryNotice({ data }: { data: unknown[] }) {
  const notes = [...new Set(data.map((d) => (d && typeof d === "object" ? (d as { recoveryNote?: string }).recoveryNote : undefined)).filter((n): n is string => !!n))];
  if (notes.length === 0) return null;
  return <Alert tone="info" title="Shifts needing recovery are not in these totals" data-recovery-note="">{notes.map((n) => <div key={n}>{n}</div>)}</Alert>;
}

type CloseAction = { label: string; blocked: string | null; pending: boolean; run: () => void; shown: boolean };

/** The Close or Reclose button, the same everywhere it shows: disabled with its reason while blocked. */
function CloseButton({ action, className }: { action: CloseAction; className?: string }) {
  if (!action.shown) return null;
  return <Button className={className} data-close-shift="" loading={action.pending} disabled={action.blocked !== null} title={action.blocked ?? undefined} onClick={action.run}>{action.label}</Button>;
}

/** Closes whose outcome is not yet known, by shift id (FP-22): kept across a remount of the editor. */
const unresolvedCloses = new Map<string, { sent: number; from: string }>();
const closeNotes = new Map<string, string>();
/**
 * FP-25: the revision a read-back found, by shift id. The hold stays until the editor shows that
 * revision (or a newer one), so a screen still showing the older, open revision offers no close.
 * Each read-back has its own number; an answer to an older one changes nothing.
 */
const verifiedCloses = new Map<string, number>();
const closeReads = new Map<string, number>();

function ShiftEditor({ shift, onDirty, onSaved }: { shift: Shift; onDirty?: (dirty: boolean) => void; onSaved?: (saved: Shift) => void }) {
  const { call, read, refresh, put } = usePumpCall();
  const { perms, companyId, me } = useCompany();
  // FP-35: a correction save whose outcome is not settled holds the whole shift from the first render.
  const correctionHeld = useCorrectionHold({ companyId, branchId: shift.branchId, actor: me?.user?.id ?? "", shiftId: shift.id, round: shift.correctionRound ?? 0, version: shift.version });
  // The approve right is the one at this shift's own branch (FP-36), as the server checks it.
  const mayApprove = can(perms, "pump.shift", "APPROVE", shift.branchId);
  // The entries are edited while the shift is open. In correction they stay as posted: Rajan's rule is to
  // correct the same posted vouchers in place, which waits on Common's amendment (C-AMEND-1); Shift
  // Details, declared reasons and handovers are corrected meanwhile, and the shift recloses as it is.
  const open = shift.status === "open";
  const correcting = shift.status === "correction";
  // In the correction of an earlier shift only money is corrected: its meters and tank litres stay.
  const meters = open && !shift.metersLocked;
  const [readings, setReadings] = useState(shift.readings.map((r) => ({ nozzleId: r.nozzleId, closing: r.closing ?? "", testing: r.testing === "0" ? "" : r.testing, operator: r.operator ?? "",
    meterChange: r.meterChange ?? null, handovers: r.handovers ?? [], testingTankId: r.testingTankId ?? "", companyAmount: r.companyAmount ?? "" })));
  // Testing goes back into the nozzle's tank, or another active tank of the same product.
  const branchSetup = usePump<Setup>(`setup?branch=${shift.branchId}`, open);
  const sameProductTanks = (r: Shift["readings"][number]) => (branchSetup.data?.tanks ?? []).filter((t) => t.active && t.itemId === r.itemId);
  const [bills, setBills] = useState(shift.bills.map((b) => ({ invoiceId: b.invoiceId, lineNo: b.lineNo })));
  const [resolutions, setResolutions] = useState(shift.resolutions.map((r) => ({ ...r, rate: r.rate ?? "" })));
  const [allocations, setAllocations] = useState(shift.allocations);
  // Sales By MOP: tenders, and amounts typed against an adjustment mode (saved as its adjustment).
  const [tenders, setTenders] = useState([...shift.tenders.map((t) => ({ ...t, mopId: t.mopId ?? "", reference: t.reference ?? "", salesman: t.salesman ?? "" })),
    ...(shift.adjustments ?? []).filter((a) => a.kind === "mop").map((a) => ({ mopId: a.mopId ?? "", mop: a.mop ?? null, mode: "adjustment", amount: a.amount, reference: a.note ?? "", receiptNo: null, salesman: "" }))]);
  const [adjustments, setAdjustments] = useState((shift.adjustments ?? []).filter((a) => a.kind !== "mop").map((a) => ({ kind: a.kind, amount: a.amount, accountId: a.accountId, note: a.note ?? "" })));
  const mops = usePump<{ mops: Mop[] }>(`mops?branch=${shift.branchId}`, true);
  // Allocation modes are filled from their own screens (credit sales, fleet, shortages, expenses).
  const activeMops = (mops.data?.mops ?? []).filter((m) => m.kind !== "allocation" && (m.active || tenders.some((t) => t.mopId === m.id)));
  const recon = usePump<ReconFull>(`shifts/${shift.id}/reconciliation`, true);
  const plAccounts = usePump<CashOptions>(`shifts/${shift.id}/cash-options`, open);
  const [fleetLines, setFleetLines] = useState<FleetRow[]>((shift.fleetLines ?? []).map((l) => ({ id: l.id, kind: l.kind, cardId: l.cardId ?? "", cardNo: "", cardName: "", particular: l.particular ?? "",
    category: l.category ?? "", partyId: l.partyId ?? "", mopId: l.mopId ?? "", source: l.source ?? null, vehicle: l.vehicle ?? "",
    itemId: l.itemId ?? "", rateType: l.rateType ?? "day", litres: l.litres ?? "", rate: l.rate ?? "", amount: l.amount, basis: "litres" as const, challanNo: l.challanNo ?? "", mode: l.mode ?? "", remarks: l.remarks ?? "" })));
  const [counter, setCounter] = useState((shift.counterSales ?? []).map((x) => ({ itemId: x.itemId, qty: x.qty, rate: x.rate, amount: x.amount, invoiceNo: x.invoiceNo })));
  const companyIdForItems = useCompanyId();
  const goods = useQuery({ queryKey: ["pump-items", companyIdForItems], queryFn: () => api<{ items: { id: string; code: string; name: string; kind: string }[] }>(`/c/${companyIdForItems}/inventory/items`) });
  const otherGoods = (goods.data?.items ?? []).filter((i) => i.kind === "goods" && !shift.readings.some((r) => r.itemId === i.id));
  const salesmen = [...new Set(shift.readings.flatMap((r) => [r.operator ?? "", ...(r.handovers ?? []).map((h) => h.salesman)]).filter(Boolean))];
  const [counted, setCounted] = useState(shift.countedCash ?? "");
  const [notes, setNotes] = useState<Record<string, string>>(Object.fromEntries(Object.entries(shift.cashCount ?? {}).map(([d, n]) => [d, String(n)])));
  const noteCount = Object.fromEntries(Object.entries(notes).filter(([, n]) => n.trim() !== "").map(([d, n]) => [d, Number(n)]));
  const noteTotal = Object.entries(noteCount).reduce((t, [d, n]) => t + Number(d) * n, 0);
  const setNote = (d: string, n: string) => {
    const next = { ...notes, [d]: n };
    setNotes(next);
    const total = Object.entries(next).reduce((t, [k, v]) => t + Number(k) * (Number(v) || 0), 0);
    setCounted(total > 0 ? String(total) : counted);
  };
  const [cashLines, setCashLines] = useState<CashRow[]>(shift.cashLines.map((c) => ({ kind: c.kind, amount: c.amount, note: c.note,
    ref: c.customerId ?? c.employeeId ?? c.accountId ?? c.supplierId ?? "", label: c.for ?? "", receiptNo: c.receiptNo ?? null, mode: c.mode ?? "cash",
    category: c.category ?? (c.kind === "party_payment" && c.supplierId ? "supplier" : ""), mopId: c.mopId ?? "", expenseId: c.expenseId ?? "" })));
  const [slips, setSlips] = useState<SlipRow[]>((shift.slips ?? []).map((x) => ({ ...x, category: x.category ?? "customer", rateType: x.rateType ?? "pump", basis: "litres" as const })));
  const changes = shift.rateChanges ?? [];
  const [trip, setTrip] = useState({ driver: shift.trip?.driver ?? "", helper: shift.trip?.helper ?? "", kmStart: shift.trip?.kmStart ?? "", kmEnd: shift.trip?.kmEnd ?? "" });
  const [rateReadings, setRateReadings] = useState<Record<string, string>>(
    Object.fromEntries((shift.rateReadings ?? []).map((x) => [`${x.nozzleId}:${x.rateId}`, x.reading])));
  const items = [...new Map(shift.readings.map((r) => [r.itemId, r.item])).entries()];
  const tanks = [...new Set(shift.readings.map((r) => r.tankId))];
  // What Save sends, against the version the form was read at. The form is dirty while it differs
  // from what it was opened with. A section saved here (Shift Details, declared totals) moves the
  // version on without touching these entries: the form adopts the version the server answered for
  // that save, and only when the save started from this form's own version (FPR-10). No version is
  // predicted or taken over from a failed save or from another person's save.
  const [base, setBase] = useState(shift.version);
  const body = () => ({ version: base, readings, bills,
      slips: slips.map((x) => ({ slipNo: x.slipNo, category: x.category ?? "customer", customerId: x.category === "customer" || !x.category ? x.customerId ?? "" : "", employeeId: x.category && x.category !== "customer" ? x.employeeId ?? "" : "",
        vehicle: x.vehicle, itemId: x.itemId, site: x.site ?? "", salesman: x.salesman ?? "",
        ...(x.rateType === "pump" || x.rateType === "customer" ? { litres: x.litres, rate: x.rate } : rateBody({ rateType: x.rateType ?? "day", rate: x.rate, litres: x.litres, amount: x.amount, basis: x.basis })),
        ...(shift.delivery ? { charge: x.charge ?? "", orderId: x.orderId ?? "", machine: x.machine ?? "", receivedBy: x.receivedBy ?? "", ...(x.latitude ? { latitude: x.latitude, longitude: x.longitude, pinnedAt: x.pinnedAt } : {}) } : {}) })),
      ...(shift.delivery && (trip.driver || trip.kmStart) ? { trip } : {}),
      rateReadings: Object.entries(rateReadings).filter(([, r]) => r.trim() !== "").map(([k, reading]) => {
        const [nozzleId, rateId] = k.split(":");
        return { nozzleId, rateId, reading };
      }),
      resolutions: resolutions.map((r) => ({ itemId: r.itemId, kind: r.kind, litres: r.litres, rate: r.rate, reason: r.reason })),
      allocations, tenders: tenders.map((t) => ({ mopId: t.mopId, mode: t.mode, amount: t.amount, reference: t.reference, salesman: t.salesman })),
      adjustments: adjustments.map((a) => ({ kind: a.kind, amount: a.amount, accountId: a.accountId, note: a.note })),
      // Each saved line keeps its id, and a linked line names its source's saved id (stable links).
      fleetLines: fleetLines.map((l) => ({ id: l.id ?? "", sourceId: l.source !== null ? fleetLines[l.source]?.id ?? "" : "", kind: l.kind, cardId: l.cardId, cardNo: l.cardId ? "" : l.cardNo, cardName: l.cardId ? "" : l.cardName, particular: l.particular,
        category: l.category, partyId: l.partyId, mopId: l.mopId, source: l.source, vehicle: l.vehicle, itemId: l.itemId, challanNo: l.challanNo, mode: l.mode, remarks: l.remarks,
        ...(l.kind === "fleet" || l.kind === "own" || l.kind === "reconcile" ? rateBody(l) : { amount: l.amount }) })),
      counterSales: counter.map((x) => ({ itemId: x.itemId, qty: x.qty, rate: x.rate })),
      cashLines: cashLines.map((c) => ({ kind: c.kind, amount: c.amount, note: c.note,
        ...(c.kind === "collection" || c.kind === "party_payment" ? (c.mopId ? { mopId: c.mopId } : { mode: c.mode ?? "cash" }) : {}),
        ...(c.category && (c.kind === "collection" || c.kind === "party_payment" || c.kind === "shortage") ? { category: c.category, partyId: c.ref }
          : c.kind === "expense" && c.expenseId ? { expenseId: c.expenseId }
          : c.kind === "collection" ? { customerId: c.ref } : c.kind === "party_payment" ? { supplierId: c.ref } : c.kind === "shortage" || c.kind === "employee_payment" ? { employeeId: c.ref } : { accountId: c.ref }) })),
      countedCash: counted, ...(Object.keys(noteCount).length > 0 ? { cashCount: noteCount } : {}) });
  const snapshot = JSON.stringify({ ...body(), version: 0 });
  const [initial] = useState(snapshot);
  const [childDirty, setChildDirty] = useState<Record<string, boolean>>({});
  const [childSaving, setChildSaving] = useState<Record<string, boolean>>({});
  const mainDirty = snapshot !== initial;
  const SECTION: Record<string, string> = { header: "Shift Details", declared: "Shift totals", handover: "Cash handover", correction: "the correction" };
  const dirtySections = Object.entries(childDirty).filter(([, d]) => d).map(([k]) => SECTION[k] ?? k);
  const dirty = mainDirty || dirtySections.length > 0;
  const markChild = (name: string) => (d: boolean) => setChildDirty((c) => (c[name] === d ? c : { ...c, [name]: d }));
  const markSaving = (name: string) => (b: boolean) => setChildSaving((c) => (c[name] === b ? c : { ...c, [name]: b }));
  // A section's save answered the version it made from the version it sent: adopt it only if that
  // was this form's version, so a save by someone else in between is never taken over.
  const sectionSaved = (from: number, to: number) => setBase((b) => (b === from ? to : b));
  useEffect(() => { onDirty?.(dirty); }, [dirty, onDirty]);
  // Saved elsewhere (another tab or person) since this form was read: Save is refused by the server
  // and the entries here are kept; closing waits until the newest shift is opened. Behind: this form
  // already holds a version its own section save confirmed and the newest shift is still loading.
  const stale = shift.version > base;
  const behind = shift.version < base;
  const save = useMutation({
    // Only what the server takes: the amount, invoice and receipt numbers it shows back are its own.
    mutationFn: () => call<Shift>(`shifts/${shift.id}`, "PUT", body()),
    onSuccess: (saved) => { toast.success("Shift saved."); onSaved?.(saved); refresh(); },
    // A refused save keeps every value typed here and adopts no version (FPR-10).
    onError: (e) => toast.error(errorMessage(e)),
  });
  const saving = save.isPending || Object.values(childSaving).some(Boolean);
  // FP-19: an approval names the version the approver reviewed; the server refuses it if the
  // figures changed since, and the approver reviews the new ones.
  const approve = useMutation({
    mutationFn: (version: number) => call<Shift>(`shifts/${shift.id}/approve`, "POST", { version }),
    onSuccess: () => { toast.success("Approved."); refresh(); },
    onError: (e) => { toast.error(errorMessage(e)); refresh(); },
  });
  const waiting = shift.check.problems.some((p) => p.includes("waits for approval"));
  const takeBack = useMutation({
    mutationFn: (reason: string) => call<{ receipts: string[]; invoices: string[] }>(`shifts/${shift.id}/reverse`, "POST", { reason }),
    onSuccess: (r) => { toast.success(`Shift taken back: ${r.invoices.length} invoice(s) and ${r.receipts.length} receipt(s) cancelled today. Open the next shift to correct it.`); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  // FP-20, FP-22: a close with no clear answer (no reply, a 5xx) leaves its outcome unknown. Until a
  // read of this very shift settles it, nothing else is sent: no save, approval or second close.
  // Closed is only what that read shows (this shift, status closed), never inferred from a version;
  // a failed read keeps it unknown, with Check status to read again. The unknown state is kept per
  // shift, so switching away and back keeps it; a reply for another shift changes nothing here.
  const [closeState, setCloseState] = useState<{ kind: "unknown" | "checking"; sent: number; from: string } | null>(() => {
    const u = unresolvedCloses.get(shift.id);
    return u ? { kind: "unknown", ...u } : null;
  });
  // The outcome stays readable when the editor starts again from the new version it caused.
  const [closeNote, setCloseNoteState] = useState<string | null>(() => closeNotes.get(shift.id) ?? null);
  const setCloseNote = (n: string | null) => { if (n) closeNotes.set(shift.id, n); else closeNotes.delete(shift.id); setCloseNoteState(n); };
  const settleClose = (sent: number, from: string) => {
    unresolvedCloses.set(shift.id, { sent, from });
    setCloseState({ kind: "checking", sent, from });
    const attempt = (closeReads.get(shift.id) ?? 0) + 1;
    closeReads.set(shift.id, attempt);
    read<Shift>(`shifts/${shift.id}`).then((now) => {
      if (closeReads.get(shift.id) !== attempt) return; // a newer read-back owns the answer
      if (now.id !== shift.id) throw new Error("another shift answered");
      // FP-25: the verified revision goes into the shift's cache at once, and the hold stays until the
      // editor shows it; a refresh that is slow or fails cannot leave the older, open revision closable.
      verifiedCloses.set(shift.id, now.version);
      put(`shifts/${shift.id}`, now);
      unresolvedCloses.delete(shift.id);
      setCloseState(null);
      if (now.status === "closed") {
        setCloseNote(null);
        toast.success(`Shift ${shift.no} was ${from === "correction" ? "reclosed" : "closed"}; nothing more to do.`);
      } else if (now.recovery) {
        setCloseNote(`Shift ${shift.no} was not closed: it needs recovery. ${now.recovery.message}`);
      } else if (now.status === from) {
        setCloseNote(`Shift ${shift.no} was not closed; it is still ${from === "correction" ? "in correction" : "open"}. Your entries are kept; close it again when ready.`);
      } else {
        setCloseNote(`Shift ${shift.no} was not closed by you; it is ${now.status === "correction" ? "in correction" : now.status} now. Check it before closing again.`);
      }
      refresh();
    }).catch(() => { if (closeReads.get(shift.id) === attempt) setCloseState({ kind: "unknown", sent, from }); });
  };
  const verified = verifiedCloses.get(shift.id);
  const unconsumed = verified !== undefined && shift.version < verified;
  useEffect(() => { if (verified !== undefined && shift.version >= verified) verifiedCloses.delete(shift.id); }, [verified, shift.version, shift.id]);
  const close = useMutation({
    mutationFn: (v: { version: number; from: string }) => call(`shifts/${shift.id}/close`, "POST", { version: v.version }),
    onMutate: () => setCloseNote(null),
    onSuccess: (_r, v) => {
      unresolvedCloses.delete(shift.id);
      toast.success(v.from === "correction" ? `Shift ${shift.no} reclosed; its posted vouchers stay as they were.` : `Shift ${shift.no} closed.`);
      refresh();
    },
    onError: (e, v) => {
      // A definite refusal (4xx) is the server's answer: its reason is shown and the form is kept.
      if (e instanceof ApiError && e.status < 500) {
        setCloseNote(e.code === "changed_meanwhile" || e.code === "version_conflict"
          ? "Not closed: someone saved this shift after you opened it. Your entries are kept; open it again to review the saved figures, then close."
          : `Not closed: ${errorMessage(e)}`);
        refresh();
        return;
      }
      settleClose(v.version, v.from);
    },
  });
  // One close for both buttons (FPR-09): the same permission and checks, sent with the saved version
  // this form holds, and not sent at all while anything blocks it.
  const busy = save.isPending || close.isPending || approve.isPending || closeState !== null || unconsumed;
  const locked = busy || correctionHeld !== null; // the rest of the shift takes no input while a correction is unsettled
  const blocked = closeState?.kind === "checking" ? "Checking whether the last close went through…"
    : unconsumed ? `This screen shows an older revision of shift ${shift.no} than the one just read back. ${dirty ? "Your unsaved entries are kept here; open the shift again to see it." : "Showing the newer revision…"}`
    : closeState?.kind === "unknown" ? "Close status unknown: the last close got no clear answer and the shift could not be read back. Check status before anything else; nothing is sent until then."
    : closeBlock({ status: shift.status, canApprove: mayApprove, recovery: shift.recovery, correctionHold: correctionHeld, problems: shift.check.problems, mainDirty,
    childDirty: dirtySections, saving: saving || close.isPending || approve.isPending, stale, behind, reconReady: !!recon.data, reconCanClose: recon.data?.canClose, reconVersion: recon.data?.version, base });
  // Approving writes off what was reviewed at this form's version: not while anything is unsaved,
  // stale, saving, closing or needing recovery (FP-19, FP-20).
  const approveBlocked = !mayApprove ? "Approving needs the approve right on shifts at this branch."
    : shift.recovery ? `Recovery required: ${shift.recovery.message}` : correctionHeld ? correctionHeld : busy || saving ? "Wait until the save or close finishes."
    : dirty ? "Save your changes first, then approve what is saved." : stale || behind ? "Someone saved this shift after you opened it. Open it again and review the figures first." : null;
  const requestClose = () => { if (blocked === null && !correctionHeld && mayApprove && !close.isPending && closeState === null) close.mutate({ version: base, from: shift.status }); };
  const closeAction = { label: shift.status === "correction" ? "Reclose shift" : "Close shift", blocked, pending: close.isPending || closeState?.kind === "checking", run: requestClose,
    shown: shift.status === "open" || shift.status === "correction" || closeState !== null };
  const reopen = useMutation({
    mutationFn: (reason: string) => call<Shift>(`shifts/${shift.id}/reopen`, "POST", { reason }),
    onSuccess: () => { toast.success("Shift reopened for correction: its posted vouchers stay as they are."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const state = shift.state ?? (open ? "Open" : "Closed");
  const fe = fieldErrors(save.error);
  const name = (id: string) => items.find(([i]) => i === id)?.[1] ?? "";
  const c = shift.check;
  return (
    <div className="space-y-4">
      <PageHeader title={`Shift ${shift.no}`} description={`Opening cash ₹${shift.openingCash}. ${state}${shift.correctionRound ? `, correction round ${shift.correctionRound}` : ""}.`}
        actions={!open ? <><Badge tone={STATE_TONE[state] ?? "neutral"}>{state}</Badge><Button variant="outline" className="print:hidden" onClick={() => window.print()}>Print</Button>
          {shift.status === "closed" && can(perms, "pump.day", "APPROVE") && <Button variant="outline" className="print:hidden" loading={reopen.isPending} onClick={() => {
            const reason = window.prompt("What is to be corrected? The shift reopens with its posted invoices, receipts and journal kept as they are; Shift Details, declared reasons and handovers are corrected, and it closes again.");
            if (reason) reopen.mutate(reason);
          }}>Reopen for correction</Button>}
          {shift.status === "closed" && can(perms, "pump.day", "APPROVE") && <Button variant="ghost" className="print:hidden" loading={takeBack.isPending} onClick={() => {
            const reason = window.prompt("What was wrong with this shift? It is taken back as a whole: its receipts and invoices are cancelled today and the next shift corrects it.");
            if (reason) takeBack.mutate(reason);
          }}>Take back</Button>}</> : <><Badge tone={STATE_TONE[state] ?? "neutral"}>{state}</Badge>{open && <Button variant="ghost" loading={save.isPending} disabled={dirtySections.length > 0 || saving || locked}
              title={dirtySections.length > 0 ? `Save or cancel ${dirtySections.join(" and ")} first` : correctionHeld ?? undefined} onClick={() => { if (!locked) save.mutate(); }}>Save</Button>}
            <CloseButton action={closeAction} /></>} />
      {closeAction.shown && blocked && <p className="text-xs text-muted-foreground print:hidden" data-close-blocked="">{blocked}</p>}
      {closeState?.kind === "unknown" && <Button size="sm" variant="outline" className="print:hidden" data-check-close="" onClick={() => settleClose(closeState.sent, closeState.from)}>Check status</Button>}
      {closeNote && <p className="text-sm print:hidden" data-close-note="">{closeNote}</p>}
      {stale && <Alert tone="error" title="Saved elsewhere since you opened it" data-stale="">Someone saved this shift after you opened it. Your unsaved entries are kept here; Save checks them against the newest version and is refused if they clash. Open the shift again before closing it.</Alert>}
      {dirty && !stale && <p className="text-xs text-muted-foreground print:hidden" data-unsaved="">Unsaved changes: save them before closing the shift.</p>}
      {c.problems.length > 0 && <Alert tone="error" title="Not ready to close">{c.problems.map((p) => <div key={p}>{p}</div>)}
        {open && waiting && mayApprove && <><Button size="sm" className="mt-2" loading={approve.isPending} disabled={approveBlocked !== null}
          title={approveBlocked ?? undefined} onClick={() => { if (approveBlocked === null && !approve.isPending) approve.mutate(base); }}>Approve variances, testing, meter changes and counter rates</Button>
          {approveBlocked && <p className="mt-1 text-xs" data-approve-blocked="">{approveBlocked}</p>}</>}</Alert>}
      {(shift.status === "recovery" || shift.recovery) && <Alert tone="error" title="Recovery required" data-recovery-required="" data-recovery-cause={shift.recovery?.cause ?? ""}>
        {shift.recovery?.message ?? "This shift was reopened without its postings kept, so nothing of it is posted. Putting its postings back waits on the approved Common contract (C-AMEND-1)."}
        {(shift.recovery?.reasons ?? []).length > 0 && <ul className="mt-1 list-disc pl-5">{shift.recovery?.reasons?.map((r) => <li key={r}>{r}</li>)}</ul>}</Alert>}
      {correcting && !shift.recovery && <CorrectionForm shift={shift} onSaved={(saved) => onSaved?.(saved as Shift)} onDirty={markChild("correction")} onSaving={markSaving("correction")}
        held={busy || Object.entries(childSaving).some(([k, v]) => k !== "correction" && v)} />}
      {/* FP-16: while the main Save runs, the entries, Shift Details and Shift totals take no input, so
          nothing typed before the server answers is dropped when the form starts again from the saved shift. */}
      {busy && <p className="text-xs text-muted-foreground print:hidden" data-saving-lock="">{save.isPending ? "Saving the shift" : close.isPending || closeState?.kind === "checking" ? "Closing the shift" : closeState ? "Close status unknown" : "Approving"}: editing waits until the server answers.</p>}
      {correctionHeld && <p className="text-xs text-muted-foreground print:hidden" data-correction-hold="">{correctionHeld} Until then the shift does not close, approve or save.</p>}
      <fieldset disabled={locked} aria-busy={busy} className="m-0 min-w-0 space-y-4 border-0 p-0">
      {shift.header && <ShiftHeaderCard shift={shift} onSaved={sectionSaved} onSaving={markSaving("header")} onDirty={markChild("header")} />}
      <DeclaredTotalsCard shift={shift} recon={recon.data} onSaved={sectionSaved} onSaving={markSaving("declared")} onDirty={markChild("declared")} />
      <CorrectionHistory rounds={shift.corrections} />
      <Card className="overflow-x-auto p-3">
        <h2 className="mb-2 font-medium">Nozzle Sale</h2>
        <Table>
          <THead><tr><TH>Sr. – DU – Nozzle</TH><TH>Product</TH><TH>Opening</TH><TH>Closing</TH><TH>Total Dispensed</TH><TH>Pump Test (returned)</TH><TH>Net Sales Qty</TH><TH>EOD Rate</TH><TH>Total Amount ₹</TH>
            <TH>Amount As Per Company ₹</TH><TH>Difference ₹</TH><TH>DSM Name</TH><TH>Meter replaced or reset</TH></tr></THead>
          <tbody>
            {shift.readings.map((r, i) => (
              <TR key={r.nozzleId} data-nozzle={r.nozzle}>
                <TD className="font-mono whitespace-nowrap"><span className="text-muted-foreground">{i + 1} – {r.dispenser ?? "—"} – </span><span>{r.nozzle}</span></TD><TD>{r.item}</TD><TD className="tabular-nums">{r.opening}</TD>
                <TD><Input aria-label={`Closing ${r.nozzle}`} disabled={!meters} inputMode="decimal" value={readings[i].closing} onChange={(e) => setReadings(readings.map((x, j) => j === i ? { ...x, closing: e.target.value } : x))} /></TD>
                <TD className="tabular-nums">{r.dispensed ?? ""}</TD>
                <TD>
                  <Input aria-label={`Testing ${r.nozzle}`} disabled={!meters} inputMode="decimal" value={readings[i].testing} onChange={(e) => setReadings(readings.map((x, j) => j === i ? { ...x, testing: e.target.value } : x))} />
                  {sameProductTanks(r).length > 1 && (
                    <Select aria-label={`Testing back into ${r.nozzle}`} disabled={!meters} value={readings[i].testingTankId || r.tankId} onChange={(e) => setReadings(readings.map((x, j) => j === i ? { ...x, testingTankId: e.target.value } : x))}>
                      {sameProductTanks(r).map((t) => <option key={t.id} value={t.id}>Back into {t.code}</option>)}
                    </Select>
                  )}
                </TD>
                <TD className="tabular-nums">{r.netSale ?? ""}</TD>
                <TD className="tabular-nums">{r.rate ?? ""}</TD>
                <TD className="tabular-nums">{r.amount ?? ""}</TD>
                <TD><Input aria-label={`Amount as per company ${r.nozzle}`} disabled={!open} inputMode="decimal" className="w-28" placeholder={r.amount ?? ""} value={readings[i].companyAmount} onChange={(e) => setReadings(readings.map((x, j) => j === i ? { ...x, companyAmount: e.target.value } : x))} /></TD>
                <TD className={`tabular-nums ${r.difference && r.difference !== "0.00" ? "text-amber-600" : ""}`}>{r.difference ?? ""}</TD>
                <TD>
                  <Input aria-label={`Salesman ${r.nozzle}`} disabled={!open} value={readings[i].operator} onChange={(e) => setReadings(readings.map((x, j) => j === i ? { ...x, operator: e.target.value } : x))} />
                  {/* A salesman who took the nozzle over: from this meter reading on, the litres are theirs. */}
                  <div className="mt-1 flex gap-1">
                    <Input aria-label={`Handed over at ${r.nozzle}`} placeholder="Handed over at reading" disabled={!open} inputMode="decimal" value={readings[i].handovers[0]?.atReading ?? ""}
                      onChange={(e) => setReadings(readings.map((x, j) => j === i ? { ...x, handovers: e.target.value || x.handovers[0]?.salesman ? [{ atReading: e.target.value, salesman: x.handovers[0]?.salesman ?? "" }] : [] } : x))} />
                    <Input aria-label={`Handed over to ${r.nozzle}`} placeholder="To salesman" disabled={!open} value={readings[i].handovers[0]?.salesman ?? ""}
                      onChange={(e) => setReadings(readings.map((x, j) => j === i ? { ...x, handovers: e.target.value || x.handovers[0]?.atReading ? [{ atReading: x.handovers[0]?.atReading ?? "", salesman: e.target.value }] : [] } : x))} />
                  </div>
                </TD>
                <TD>
                  {readings[i].meterChange ? (
                    <div className="flex flex-wrap gap-1">
                      {(["oldReading", "newReading", "reason"] as const).map((k) => (
                        <Input key={k} aria-label={`${k === "oldReading" ? "Old meter last" : k === "newReading" ? "New meter first" : "Meter change reason"} ${r.nozzle}`} disabled={!meters}
                          placeholder={k === "oldReading" ? "Old meter last" : k === "newReading" ? "New meter first" : "Why"} inputMode={k === "reason" ? undefined : "decimal"}
                          value={readings[i].meterChange?.[k] ?? ""}
                          onChange={(e) => setReadings(readings.map((x, j) => j === i && x.meterChange ? { ...x, meterChange: { ...x.meterChange, [k]: e.target.value } } : x))} />
                      ))}
                      {open && <Button size="sm" variant="ghost" onClick={() => setReadings(readings.map((x, j) => j === i ? { ...x, meterChange: null } : x))}>Remove</Button>}
                    </div>
                  ) : open && <Button size="sm" variant="ghost" onClick={() => setReadings(readings.map((x, j) => j === i ? { ...x, meterChange: { oldReading: "", newReading: "", reason: "" } } : x))}>Meter changed</Button>}
                </TD>
              </TR>
            ))}
          </tbody>
          <tfoot>
            {[...new Map(shift.readings.map((r) => [r.itemId, r.item])).entries()].map(([id, item]) => {
              const rs = shift.readings.filter((r) => r.itemId === id);
              const sum = (f: (r: (typeof rs)[number]) => string | null | undefined) => rs.reduce((a, r) => a + (Number(f(r) ?? 0) || 0), 0);
              return (
                <tr key={id} className="border-t font-medium" data-total={item}>
                  <td className="p-2" colSpan={4}>{item} Total</td><td className="p-2 tabular-nums">{sum((r) => r.dispensed).toFixed(3)}</td><td className="p-2 tabular-nums">{sum((r) => r.testing).toFixed(3)}</td>
                  <td className="p-2 tabular-nums">{sum((r) => r.netSale).toFixed(3)}</td><td /><td className="p-2 tabular-nums">{sum((r) => r.amount).toFixed(2)}</td>
                  <td className="p-2 tabular-nums">{sum((r) => r.companyAmount).toFixed(2)}</td><td className="p-2 tabular-nums">{sum((r) => r.difference).toFixed(2)}</td><td colSpan={2} />
                </tr>
              );
            })}
            <tr className="border-t font-semibold"><td className="p-2" colSpan={8}>Grand Total</td>
              <td className="p-2 tabular-nums">{shift.readings.reduce((a, r) => a + (Number(r.amount ?? 0) || 0), 0).toFixed(2)}</td>
              <td className="p-2 tabular-nums">{shift.readings.reduce((a, r) => a + (Number(r.companyAmount ?? 0) || 0), 0).toFixed(2)}</td>
              <td className="p-2 tabular-nums">{shift.readings.reduce((a, r) => a + (Number(r.difference ?? 0) || 0), 0).toFixed(2)}</td><td colSpan={2} /></tr>
          </tfoot>
        </Table>
        {Object.entries(fe).filter(([k]) => k.startsWith("readings")).map(([k, v]) => <p key={k} className="text-sm text-destructive">{v}</p>)}
      </Card>
      {shift.delivery && (
        <Card className="flex flex-wrap items-end gap-2 p-3">
          <h2 className="w-full font-medium">Trip log</h2>
          <Field label="Driver" htmlFor="tp-driver" error={fe.trip}><Input id="tp-driver" disabled={!open} value={trip.driver} onChange={(e) => setTrip({ ...trip, driver: e.target.value })} /></Field>
          <Field label="Helper" htmlFor="tp-helper"><Input id="tp-helper" disabled={!open} value={trip.helper} onChange={(e) => setTrip({ ...trip, helper: e.target.value })} /></Field>
          <Field label="Km at start" htmlFor="tp-start"><Input id="tp-start" disabled={!open} inputMode="decimal" value={trip.kmStart} onChange={(e) => setTrip({ ...trip, kmStart: e.target.value })} /></Field>
          <Field label="Km at end" htmlFor="tp-end"><Input id="tp-end" disabled={!open} inputMode="decimal" value={trip.kmEnd} onChange={(e) => setTrip({ ...trip, kmEnd: e.target.value })} /></Field>
        </Card>
      )}
      {changes.length > 0 && (
        <Card className="overflow-x-auto p-3">
          <h2 className="mb-2 font-medium">Rate changed during the shift</h2>
          <p className="mb-2 text-sm text-muted-foreground">Give each nozzle&apos;s meter reading at the moment the new rate took effect. Litres after it sell at the new rate.</p>
          <Table>
            <THead><tr><TH>Nozzle</TH><TH>Product</TH>{changes.map((c) => <TH key={c.rateId}>₹{c.rate} from {new Date(c.from).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false, day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" })}</TH>)}</tr></THead>
            <tbody>
              {shift.readings.map((r) => (
                <TR key={r.nozzleId}>
                  <TD className="font-mono">{r.nozzle}</TD><TD>{r.item}</TD>
                  {changes.map((c) => (
                    <TD key={c.rateId}>
                      {c.itemId === r.itemId && (
                        <Input aria-label={`Reading ${r.nozzle} at ₹${c.rate}`} disabled={!open} inputMode="decimal" value={rateReadings[`${r.nozzleId}:${c.rateId}`] ?? ""}
                          onChange={(e) => setRateReadings({ ...rateReadings, [`${r.nozzleId}:${c.rateId}`]: e.target.value })} />
                      )}
                    </TD>
                  ))}
                </TR>
              ))}
            </tbody>
          </Table>
          {Object.entries(fe).filter(([k]) => k.startsWith("rateReadings")).map(([k, v]) => <p key={k} className="text-sm text-destructive">{v}</p>)}
        </Card>
      )}
      <div className="grid gap-4 lg:grid-cols-2">
        <BillLines shift={shift} open={open} chosen={bills} onChange={setBills} error={Object.entries(fe).filter(([k]) => k.startsWith("bills")).map(([, v]) => v)} />
        <CreditSlips shift={shift} open={open} items={items} rates={changes.length > 0} rows={slips} onChange={setSlips} errors={Object.entries(fe).filter(([k]) => k.startsWith("slips")).map(([, v]) => v)} />
        <ListCard title="Resolve the rest" open={open} rows={resolutions} onChange={setResolutions} blank={{ itemId: items[0]?.[0] ?? "", kind: "summary_sale", litres: "", rate: "", amount: null, reason: "" }}
          render={(x, set) => (<>
            <Select aria-label="Resolution kind" value={x.kind} onChange={(e) => set({ ...x, kind: e.target.value })}><option value="summary_sale">Summary sale</option><option value="variance">Variance</option></Select>
            <Input aria-label="Resolution litres" inputMode="decimal" value={x.litres} onChange={(e) => set({ ...x, litres: e.target.value })} />
            {x.kind === "summary_sale" && <Input aria-label="Pump rate" inputMode="decimal" value={x.rate} onChange={(e) => set({ ...x, rate: e.target.value })} />}
            <Input aria-label="Reason" value={x.reason} onChange={(e) => set({ ...x, reason: e.target.value })} />
            {x.invoiceNo && <Badge tone="success">Invoice {x.invoiceNo}</Badge>}
            {x.kind === "variance" && x.approvedBy && <Badge tone="success">Approved by {x.approvedBy}</Badge>}
            {x.kind === "variance" && !x.approvedBy && x.proposedBy && <Badge tone="warning">Entered by {x.proposedBy}, waits for approval</Badge>}
          </>)} />
        <ListCard title="Litres by tank" open={meters} rows={allocations} onChange={setAllocations} blank={{ tankId: tanks[0] ?? "", litres: "" }}
          render={(a, set) => (<>
            <Select aria-label="Tank" value={a.tankId} onChange={(e) => set({ ...a, tankId: e.target.value })}>{tanks.map((t) => <option key={t} value={t}>{shift.readings.find((r) => r.tankId === t)?.nozzle} tank</option>)}</Select>
            <Input aria-label="Tank litres" inputMode="decimal" value={a.litres} onChange={(e) => set({ ...a, litres: e.target.value })} />
          </>)} />
        <ListCard title="Counter sales (lubricants and other products)" open={open} rows={counter} onChange={setCounter} blank={{ itemId: otherGoods[0]?.id ?? "", qty: "", rate: "", amount: "", invoiceNo: null }}
          render={(x, set) => (<>
            <Select aria-label="Counter product" value={x.itemId} onChange={(e) => set({ ...x, itemId: e.target.value })}>
              <option value="">Product</option>
              {otherGoods.map((g) => <option key={g.id} value={g.id}>{g.code} · {g.name}</option>)}
            </Select>
            <Input aria-label="Counter quantity" inputMode="decimal" placeholder="Qty" value={x.qty} onChange={(e) => set({ ...x, qty: e.target.value })} />
            <Input aria-label="Counter rate" inputMode="decimal" placeholder="Rate incl. tax" value={x.rate} onChange={(e) => set({ ...x, rate: e.target.value })} />
            {x.invoiceNo && <Badge tone="success">Invoice {x.invoiceNo}</Badge>}
          </>)} />
        <ListCard title="Tenders for summary and counter sales (Sales MOP)" open={open} rows={tenders} onChange={setTenders} blank={{ mopId: activeMops[0]?.id ?? "", mode: activeMops[0]?.kind ?? "cash", amount: "", reference: "", salesman: "" }}
          render={(x, set) => (<>
            {activeMops.length > 0 ? (
              <Select aria-label="Tender" value={x.mopId ?? ""} onChange={(e) => { const m = activeMops.find((y) => y.id === e.target.value); set({ ...x, mopId: e.target.value, mode: m?.kind ?? x.mode }); }}>
                <option value="">Choose MOP…</option>
                {activeMops.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
              </Select>
            ) : (
              <Select aria-label="Tender" value={x.mode} onChange={(e) => set({ ...x, mode: e.target.value })}><option value="cash">Cash</option><option value="upi">UPI</option><option value="card">Card</option><option value="fleet">Fleet card</option></Select>
            )}
            <Input aria-label="Tender amount" inputMode="decimal" value={x.amount} onChange={(e) => set({ ...x, amount: e.target.value })} />
            <Input aria-label="Tender reference" value={x.reference} onChange={(e) => set({ ...x, reference: e.target.value })} />
            <Select aria-label="Tender salesman" value={x.salesman ?? ""} onChange={(e) => set({ ...x, salesman: e.target.value })}>
              <option value="">Salesman</option>
              {salesmen.map((n) => <option key={n} value={n}>{n}</option>)}
            </Select>
            {x.receiptNo && <Badge tone="success">Receipt {x.receiptNo}</Badge>}
          </>)} />
      </div>
      <ListCard title="Rounding Off and Reliance System Invoice Difference (without a transaction mode)" open={open} rows={adjustments} onChange={setAdjustments} blank={{ kind: "rounding", amount: "", accountId: "", note: "" }}
        render={(x, set) => (<>
          <Select aria-label="Adjustment kind" value={x.kind} onChange={(e) => set({ ...x, kind: e.target.value })}><option value="rounding">Rounding Off (up to the branch limit, ₹10 unless set)</option><option value="difference">Reliance System Invoice Difference</option></Select>
          <Input aria-label="Adjustment amount" inputMode="decimal" placeholder="+ collected less, − more" value={x.amount} onChange={(e) => set({ ...x, amount: e.target.value })} />
          <Select aria-label="Adjustment account" value={x.accountId} onChange={(e) => set({ ...x, accountId: e.target.value })}>
            <option value="">Income or expense account…</option>
            {(plAccounts.data?.accounts ?? []).filter((a) => ["sales", "other_income", "direct_expenses", "indirect_expenses"].includes(a.group ?? "")).map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
          </Select>
          <Input aria-label="Adjustment note" placeholder="Note" value={x.note} onChange={(e) => set({ ...x, note: e.target.value })} />
        </>)} />
      {Object.entries(fe).filter(([k]) => k.startsWith("counterSales") || k.startsWith("tenders") || k.startsWith("adjustments")).map(([k, v]) => <p key={k} className="text-sm text-destructive">{v}</p>)}
      <FleetLinesCard shift={shift} open={open} items={items} rows={fleetLines} onChange={setFleetLines} errors={Object.entries(fe).filter(([k]) => k.startsWith("fleetLines")).map(([, v]) => v)} />
      <SalesMopCard shift={shift} />
      <ShiftReconciliationCard shift={shift} close={closeAction} />
      {(shift.settlement ?? []).length > 0 && (
        <Card className="overflow-x-auto p-3">
          <h2 className="mb-2 font-medium">Salesman settlement</h2>
          <p className="mb-2 text-sm text-muted-foreground">What the meters say each salesman sold at the pump rate, against the tenders and credit slips they handed in.</p>
          <Table>
            <THead><tr><TH>Salesman</TH><TH>Litres</TH><TH>Value</TH><TH>Tendered</TH><TH>Credit slips</TH><TH>Short or excess</TH></tr></THead>
            <tbody>
              {(shift.settlement ?? []).map((x) => (
                <TR key={x.salesman || "none"} data-settlement={x.salesman || "none"}>
                  <TD>{x.salesman || "Not named"}</TD><TD className="tabular-nums">{x.litres}</TD><TD className="tabular-nums">₹{x.value}</TD>
                  <TD className="tabular-nums">₹{x.tendered}</TD><TD className="tabular-nums">₹{x.slips}</TD>
                  <TD><Badge tone={x.difference.startsWith("-") ? "danger" : x.difference === "0.00" ? "success" : "warning"}>₹{x.difference}</Badge></TD>
                </TR>
              ))}
            </tbody>
          </Table>
        </Card>
      )}
      <CashLines shift={shift} open={open} rows={cashLines} onChange={setCashLines} errors={Object.entries(fe).filter(([k]) => k.startsWith("cashLines")).map(([, v]) => v)} />
      <CashHandovers shift={shift} salesmen={salesmen} onDirty={markChild("handover")} onSaving={markSaving("handover")} />
      {shift.delivery && shift.status !== "open" && <TripCard shiftId={shift.id} />}
      {shift.status !== "open" && <Card className="overflow-x-auto p-3" data-testid="shift-vouchers"><h2 className="mb-1 font-medium">Source vouchers</h2><DayVouchers dayId={shift.dayId} shiftId={shift.id} /></Card>}
      <Card className="p-3">
        <h2 className="mb-2 font-medium">Stock and cash check</h2>
        <Table>
          <THead><tr><TH>Product</TH><TH>Sold</TH><TH>On bills</TH><TH>Left</TH><TH>Resolved</TH><TH>Open</TH><TH>Tanks</TH></tr></THead>
          <tbody>
            {c.products.map((p) => (
              <TR key={p.itemId}><TD>{name(p.itemId)}</TD><TD>{p.sold}</TD><TD>{p.billed}</TD><TD>{p.left}</TD><TD>{p.resolved}</TD>
                <TD><Badge tone={p.open === "0.000" ? "success" : "danger"}>{p.open}</Badge></TD><TD>{p.tanks}</TD></TR>
            ))}
          </tbody>
        </Table>
        <div className="mt-3 grid gap-3 sm:grid-cols-3 text-sm">
          <div>Summary{c.counterSales ? ` and counter (₹${c.counterSales})` : ""} sales ₹{c.summarySales} · tendered ₹{c.tendered}</div>
          <div>Expected cash ₹{c.expectedCash}</div>
          <Field label="Counted cash (₹)" htmlFor="sh-counted" error={fe.countedCash}><Input id="sh-counted" disabled={!open} inputMode="decimal" value={counted} onChange={(e) => setCounted(e.target.value)} /></Field>
        </div>
        <div className="mt-3">
          <h3 className="mb-1 text-sm font-medium">Cash count by notes and coins</h3>
          <div className="flex flex-wrap gap-2">
            {DENOMINATIONS.map((d) => (
              <Field key={d} label={`₹${d} ×`} htmlFor={`cc-${d}`}><Input id={`cc-${d}`} className="w-20" disabled={!open} inputMode="numeric" value={notes[d] ?? ""} onChange={(e) => setNote(d, e.target.value)} /></Field>
            ))}
          </div>
          {noteTotal > 0 && <p className="mt-1 text-sm">Notes and coins add up to ₹{noteTotal}.</p>}
          {fe.cashCount && <p className="text-sm text-destructive">{fe.cashCount}</p>}
        </div>
      </Card>
      </fieldset>
    </div>
  );
}

const DENOMINATIONS = ["2000", "500", "200", "100", "50", "20", "10", "5", "2", "1"];

type SlipRow = NonNullable<Shift["slips"]>[number] & { basis?: "litres" | "amount" };

/** The day rate of a product on a shift: the Day Start rate, else the nozzle's rate at the shift's start. */
const dayRateOf = (shift: Shift, itemId: string) => shift.header?.rates.find((r) => r.itemId === itemId)?.rate ?? shift.readings.find((r) => r.itemId === itemId)?.rate ?? "";
type Order = { id: string; no: number; customerId: string; customer: string; site: string; vehicle: string; itemId: string; item: string; litres: string;
  wantedAt: string; note: string | null; status: string; cancelReason: string | null; deliveredLitres: string; pendingLitres: string; cancelledLitres: string;
  remainingLitres: string; attempts: number; invoiceNos: string[] };
const orderOpen = (o: Order) => o.status === "booked" || o.status === "part_delivered";

// Fuel On Call orders: deliveries booked before a trip. A delivery that fulfils one names it, and
// it reads delivered when that trip closes.
export function PumpOrdersView() {
  const { company, branchId } = useCompany();
  const allowed = useAllowed("pump.shift");
  const companyId = useCompanyId();
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const setup = usePump<Setup>(`setup?branch=${branch}`, allowed && !!branch);
  const q = usePump<Order[]>(`orders?branch=${branch}`, allowed && !!branch);
  const customers = useQuery({ queryKey: ["pump-customers", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string }[] }>(`/c/${companyId}/sales/customers?pageSize=200`) });
  const { call, refresh } = usePumpCall();
  const bowsers = (setup.data?.tanks ?? []).filter((t) => t.kind === "bowser" && t.active);
  const blank = { customerId: "", site: "", vehicle: "", itemId: "", litres: "", wantedAt: "", note: "" };
  const [f, setF] = useState(blank);
  const [reason, setReason] = useState("");
  const book = useMutation({
    mutationFn: () => call<{ no: number }>("orders", "POST", { ...f, branchId: branch, itemId: f.itemId || bowsers[0]?.itemId, wantedAt: f.wantedAt ? new Date(f.wantedAt).toISOString() : "" }),
    onSuccess: (r) => { toast.success(`Order ${r.no} booked.`); setF(blank); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const cancel = useMutation({
    mutationFn: (id: string) => call(`orders/${id}/cancel`, "POST", { reason }),
    onSuccess: () => { toast.success("Order cancelled."); setReason(""); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  // Amend the litres booked, or close a part delivered order short: each asks why.
  const act = useMutation({
    mutationFn: ({ path, body }: { path: string; body: Record<string, string> }) => call(path, "POST", body),
    onSuccess: () => { toast.success("Order updated."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(book.error);
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Delivery orders" description="Fuel On Call deliveries booked before a trip. A delivery on the trip names its order, and the order reads delivered when the trip closes." />
      <BranchPick value={branch} onChange={setBranch} />
      {bowsers.length === 0 ? <Card className="p-3 text-sm text-muted-foreground">This branch has no bowser. Add one in Pump setup to take delivery orders.</Card> : (
        <Card className="flex flex-wrap items-end gap-2 p-3">
          <Field label="Customer" htmlFor="or-cust" error={fe.customerId}>
            <Select id="or-cust" value={f.customerId} onChange={(e) => setF({ ...f, customerId: e.target.value })}>
              <option value="">Choose</option>
              {(customers.data?.items ?? []).map((c) => <option key={c.id} value={c.id}>{c.code} · {c.name}</option>)}
            </Select>
          </Field>
          <Field label="Product" htmlFor="or-item" error={fe.itemId}>
            <Select id="or-item" value={f.itemId || bowsers[0]?.itemId} onChange={(e) => setF({ ...f, itemId: e.target.value })}>
              {[...new Map(bowsers.map((b) => [b.itemId, b.item])).entries()].map(([id, n]) => <option key={id} value={id}>{n}</option>)}
            </Select>
          </Field>
          <Field label="Litres" htmlFor="or-litres" error={fe.litres}><Input id="or-litres" inputMode="decimal" value={f.litres} onChange={(e) => setF({ ...f, litres: e.target.value })} /></Field>
          <Field label="Site" htmlFor="or-site" error={fe.site}><Input id="or-site" value={f.site} onChange={(e) => setF({ ...f, site: e.target.value })} /></Field>
          <Field label="Vehicle or machine" htmlFor="or-vehicle" error={fe.vehicle}><Input id="or-vehicle" value={f.vehicle} onChange={(e) => setF({ ...f, vehicle: e.target.value })} /></Field>
          <Field label="Wanted at" htmlFor="or-when" error={fe.wantedAt}><Input id="or-when" type="datetime-local" value={f.wantedAt} onChange={(e) => setF({ ...f, wantedAt: e.target.value })} /></Field>
          <Field label="Note" htmlFor="or-note" error={fe.note}><Input id="or-note" value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} /></Field>
          <Button size="sm" loading={book.isPending} disabled={!f.customerId || !f.litres || !f.site || !f.vehicle || !f.wantedAt} onClick={() => book.mutate()}>Book order</Button>
        </Card>
      )}
      <Loaded query={q}>
        {(rows) => rows.length === 0 ? <p className="text-sm text-muted-foreground">No delivery order yet.</p> : (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>No</TH><TH>Wanted</TH><TH>Customer</TH><TH>Site</TH><TH>Vehicle</TH><TH>Booked</TH><TH>Delivered</TH><TH>On open trip</TH><TH>Left</TH><TH>Status</TH><TH>Invoices</TH><TH /></tr></THead>
              <tbody>
                {rows.map((o) => (
                  <TR key={o.id} data-order={o.no}>
                    <TD>{o.no}</TD><TD>{new Date(o.wantedAt).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false })}</TD>
                    <TD>{o.customer}</TD><TD>{o.site}</TD><TD>{o.vehicle}</TD>
                    <TD className="tabular-nums">{o.litres}</TD>
                    <TD className="tabular-nums">{o.deliveredLitres}</TD>
                    <TD className="tabular-nums">{o.pendingLitres}</TD>
                    <TD className="tabular-nums">{o.remainingLitres}{o.cancelledLitres !== "0" ? ` (${o.cancelledLitres} given up)` : ""}</TD>
                    <TD>
                      <Badge tone={orderOpen(o) ? "warning" : o.status === "cancelled" || o.status === "short_closed" ? "danger" : "success"}>{o.status.replace("_", " ")}</Badge>
                      {o.attempts > 0 && <div className="text-xs text-muted-foreground">{o.attempts} failed or returned</div>}
                      {o.cancelReason && <div className="text-xs text-muted-foreground">{o.cancelReason}</div>}
                    </TD>
                    <TD>{o.invoiceNos.join(", ")}</TD>
                    <TD>
                      <div className="flex flex-wrap gap-1">
                        {o.status === "booked" && o.pendingLitres === "0" && (<>
                          <Input aria-label={`Cancel reason ${o.no}`} value={reason} onChange={(e) => setReason(e.target.value)} />
                          <Button size="sm" variant="ghost" disabled={!reason.trim()} loading={cancel.isPending} onClick={() => cancel.mutate(o.id)}>Cancel</Button>
                        </>)}
                        {orderOpen(o) && (
                          <Button size="sm" variant="ghost" onClick={() => {
                            const litres = window.prompt("Litres the order now books"); if (!litres) return;
                            const why = window.prompt("Why does the order change?"); if (why) act.mutate({ path: `orders/${o.id}/amend`, body: { litres, reason: why } });
                          }}>Amend</Button>
                        )}
                        {o.status === "part_delivered" && o.pendingLitres === "0" && (
                          <Button size="sm" variant="ghost" onClick={() => { const why = window.prompt("Why is the rest not delivered?"); if (why) act.mutate({ path: `orders/${o.id}/close-short`, body: { reason: why } }); }}>Close short</Button>
                        )}
                      </div>
                    </TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
    </div>
  );
}

// Credit slips: litres a credit customer's vehicle took. Each counts like a bill and becomes an
// approved invoice to that customer, with the slip and vehicle on it, when the shift closes.
function CreditSlips({ shift, open, items, rates, rows, onChange, errors }: { shift: Shift; open: boolean; items: [string, string][]; rates: boolean; rows: SlipRow[]; onChange: (r: SlipRow[]) => void; errors: string[] }) {
  const orders = usePump<Order[]>(`orders?branch=${shift.branchId}`, open && !!shift.delivery);
  const booked = (orders.data ?? []).filter(orderOpen);
  const { call, refresh } = usePumpCall();
  const attempt = useMutation({
    mutationFn: ({ id, outcome, litres, reason }: { id: string; outcome: string; litres: string; reason: string }) => call(`orders/${id}/attempts`, "POST", { shiftId: shift.id, outcome, litres, reason }),
    onSuccess: () => { toast.success("Recorded; nothing is billed for it."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <div className="space-y-1">
      <ListCard title={shift.delivery ? "Deliveries" : "Credit slips"} open={open} rows={rows} onChange={onChange}
        blank={{ slipNo: "", category: "customer", customerId: "", employeeId: "", customer: "", vehicle: "", site: "", itemId: items[0]?.[0] ?? "", rateType: "day", litres: "", rate: "", amount: "", invoiceNo: null, basis: "litres" }}
        render={(x, set) => (<>
          {shift.delivery && open && (
            <Select aria-label="Order" value={x.orderId ?? ""} onChange={(e) => {
              const o = booked.find((b) => b.id === e.target.value);
              set(o ? { ...x, orderId: o.id, customerId: o.customerId, itemId: o.itemId, site: o.site, vehicle: o.vehicle, litres: x.litres || o.litres } : { ...x, orderId: "" });
            }}>
              <option value="">No order</option>
              {booked.map((o) => <option key={o.id} value={o.id}>Order {o.no} · {o.customer} · {o.remainingLitres} L left</option>)}
            </Select>
          )}
          {shift.delivery && open && x.orderId && (
            <Button size="sm" variant="ghost" onClick={() => {
              const outcome = window.prompt("Type failed or returned"); if (outcome !== "failed" && outcome !== "returned") return;
              const litres = outcome === "returned" ? window.prompt("Litres that came back on the bowser") ?? "" : "";
              const reason = window.prompt("What happened?"); if (reason) attempt.mutate({ id: x.orderId ?? "", outcome, litres, reason });
            }}>Not delivered</Button>
          )}
          {!open && x.orderNo && <span className="text-sm">Order {x.orderNo}</span>}
          <Input aria-label="Slip number" placeholder="Challan No." maxLength={50} value={x.slipNo} onChange={(e) => set({ ...x, slipNo: e.target.value })} />
          {open ? (
            <PersonPick label="Credit" branch={shift.branchId} day={shift.header?.day} categories={["customer", "manager", "supervisor", "dsm", "driver", "employee"]}
              category={x.category ?? "customer"} partyId={(x.category ?? "customer") === "customer" ? x.customerId ?? "" : x.employeeId ?? ""}
              onChange={(cat, id, label) => set({ ...x, category: cat, customerId: cat === "customer" ? id : "", employeeId: cat === "customer" ? "" : id, customer: label })} />
          ) : <span className="text-sm">{CATEGORY_LABELS[x.category ?? "customer"]}: {x.customer}</span>}
          <Input aria-label="Vehicle number" placeholder="Vehicle No." maxLength={15} value={x.vehicle} onChange={(e) => set({ ...x, vehicle: e.target.value.toUpperCase() })} />
          {shift.delivery && <Input aria-label="Delivery site" placeholder="Site" value={x.site ?? ""} onChange={(e) => set({ ...x, site: e.target.value })} />}
          {shift.delivery && <Input aria-label="Delivery charge" inputMode="decimal" placeholder="Charge" value={x.charge ?? ""} onChange={(e) => set({ ...x, charge: e.target.value })} />}
          {shift.delivery && <Input aria-label="Machine filled" placeholder="Machine" value={x.machine ?? ""} onChange={(e) => set({ ...x, machine: e.target.value })} />}
          {shift.delivery && <Input aria-label="Received by" placeholder="Received by" value={x.receivedBy ?? ""} onChange={(e) => set({ ...x, receivedBy: e.target.value })} />}
          {shift.delivery && (x.latitude ? <Badge tone="success">Pinned {x.latitude}, {x.longitude}</Badge> : open && (
            <Button size="sm" variant="ghost" onClick={() => navigator.geolocation?.getCurrentPosition(
              (p) => set({ ...x, latitude: p.coords.latitude.toFixed(6), longitude: p.coords.longitude.toFixed(6), pinnedAt: new Date().toISOString() }),
              () => toast.error("The phone did not give a location. Allow location for this site and try again."))}>Pin location</Button>
          ))}
          <Select aria-label="Slip product" value={x.itemId} onChange={(e) => set({ ...x, itemId: e.target.value })}>{items.map(([id, n]) => <option key={id} value={id}>{n}</option>)}</Select>
          {x.rateType === "pump" || x.rateType === "customer" ? (<>
            {/* Saved before the rework: the pump rate less the customer's agreed discount, by litres. */}
            <Select aria-label="Slip rate type" value={x.rateType} onChange={(e) => set({ ...x, rateType: e.target.value, rate: "", basis: "litres" })}>
              <option value={x.rateType}>Pump rate less customer discount</option>
              {RATE_TYPES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
            </Select>
            <Input aria-label="Slip litres" inputMode="decimal" value={x.litres} onChange={(e) => set({ ...x, litres: e.target.value })} />
            {rates && <Input aria-label="Slip rate" inputMode="decimal" placeholder="Rate" value={x.rate} onChange={(e) => set({ ...x, rate: e.target.value })} />}
          </>) : (
            <RateQtyFields label="Slip" dayRate={dayRateOf(shift, x.itemId)} disabled={!open}
              row={{ rateType: x.rateType ?? "day", rate: x.rate, litres: x.litres, amount: x.amount, basis: x.basis }}
              onChange={(r) => set({ ...x, rateType: r.rateType, rate: r.rate, litres: r.litres, amount: r.amount, basis: r.basis })} />
          )}
          <Input aria-label="Slip salesman" placeholder="Salesman" value={x.salesman ?? ""} onChange={(e) => set({ ...x, salesman: e.target.value })} />
          {x.invoiceNo && <Badge tone="success">Invoice {x.invoiceNo}</Badge>}
          {"rateType" in x && x.rateType === "customer" && <Badge tone="neutral">Customer rate</Badge>}
          {"rounding" in x && x.rounding && <Badge tone="neutral" data-slip-rounding={x.slipNo}>Pump rate ₹{x.dayRate}; rate type {Number(x.rounding) < 0 ? "takes off" : "adds"} ₹{x.rounding.replace("-", "")}</Badge>}
        </>)} />
      {errors.map((e) => <p key={e} className="text-sm text-destructive">{e}</p>)}
    </div>
  );
}

type CashRow = { kind: string; amount: string; note: string; ref: string; label: string; receiptNo: string | null; mode?: string; category?: string; mopId?: string; expenseId?: string };
type CashOptions = { employees: { id: string; name: string }[]; customers: { id: string; name: string }[]; accounts: { id: string; name: string; group?: string }[]; suppliers?: { id: string; name: string }[] };

const cashKinds: [string, string][] = [["collection", "Credit Receipt"], ["expense", "Shift Expenses"], ["party_payment", "Payment Made"], ["shortage", "DSM Shortage"],
  ["employee_payment", "Paid to employee"], ["return", "Return"], ["transfer_out", "Transfer out"], ["excess", "Cash over"]];
// The person categories each screen offers (Rajan's Correction Mode review).
const cashCategories: Record<string, string[]> = { collection: ["customer", "manager", "supervisor", "dsm", "driver", "employee"],
  party_payment: ["customer", "supplier", "manager", "supervisor", "dsm", "driver", "employee"], shortage: ["manager", "supervisor", "dsm", "driver", "employee"] };

// Cash in and out of the drawer besides sales. Credit Receipt, Payment Made and DSM Shortage name a
// person category and its particular; Credit Receipt and Payment Made a transaction mode; Shift
// Expenses an expense head and particular. Each posts when the shift closes.
function CashLines({ shift, open, rows, onChange, errors }: { shift: Shift; open: boolean; rows: CashRow[]; onChange: (r: CashRow[]) => void; errors: string[] }) {
  const q = usePump<CashOptions>(`shifts/${shift.id}/cash-options`, open);
  const receiptModes = usePump<{ options: { id: string; name: string }[] }>(`people?branch=${shift.branchId}&category=mode&use=receipt`, open);
  const paymentModes = usePump<{ options: { id: string; name: string }[] }>(`people?branch=${shift.branchId}&category=mode&use=payment`, open);
  const opts = q.data;
  const choices = (kind: string) => !opts ? [] : kind === "employee_payment" ? opts.employees
    : kind === "transfer_out" ? opts.accounts.filter((a) => a.group === "cash_bank")
    : kind === "excess" ? opts.accounts.filter((a) => a.group === "other_income") : opts.accounts.filter((a) => a.group !== "cash_bank");
  const total = (kind: string) => rows.filter((r) => r.kind === kind).reduce((a, r) => a + (Number(r.amount) || 0), 0);
  return (
    <div className="space-y-1">
      <ListCard title="Credit Receipt, Shift Expenses, Payment Made, DSM Shortage and other cash" open={open} rows={rows} onChange={onChange}
        blank={{ kind: "expense", amount: "", note: "", ref: "", label: "", receiptNo: null, category: "", mopId: "", expenseId: "" }}
        render={(c, set) => (<>
          <Select aria-label="Cash line kind" value={c.kind} onChange={(e) => set({ ...c, kind: e.target.value, ref: "", category: "", expenseId: "", mopId: "" })}>
            {cashKinds.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
          </Select>
          {!open ? <span className="text-sm">{c.category ? `${CATEGORY_LABELS[c.category]}: ` : ""}{c.label}</span>
            : cashCategories[c.kind] ? (
              <PersonPick label={cashKinds.find(([v]) => v === c.kind)?.[1] ?? "Cash line"} branch={shift.branchId} day={shift.header?.day} categories={cashCategories[c.kind]}
                category={c.category ?? ""} partyId={c.ref} onChange={(cat, id, label) => set({ ...c, category: cat, ref: id, label })} />
            ) : c.kind === "expense" ? (
              <ExpensePick value={c.expenseId ?? ""} onChange={(id, label) => set({ ...c, expenseId: id, label })} />
            ) : (
              <Select aria-label="Cash line for" value={c.ref} onChange={(e) => set({ ...c, ref: e.target.value })}>
                <option value="">Choose</option>
                {choices(c.kind).map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
              </Select>
            )}
          <Input aria-label="Cash line amount" inputMode="decimal" value={c.amount} onChange={(e) => set({ ...c, amount: e.target.value })} />
          {(c.kind === "collection" || c.kind === "party_payment") && (
            <Select aria-label={c.kind === "collection" ? "Transaction Mode" : "Mode of Payment"} value={c.mopId ?? ""} onChange={(e) => set({ ...c, mopId: e.target.value })}>
              <option value="">{c.kind === "collection" ? "Transaction Mode…" : "Mode of Payment…"}</option>
              {((c.kind === "collection" ? receiptModes : paymentModes).data?.options ?? []).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
            </Select>
          )}
          <Input aria-label="Cash line remarks" placeholder="Remarks" maxLength={250} value={c.note} onChange={(e) => set({ ...c, note: e.target.value })} />
          {c.receiptNo && <Badge tone="success">Receipt {c.receiptNo}</Badge>}
        </>)} />
      <p className="text-xs text-muted-foreground">Credit Receipt ₹{total("collection").toFixed(2)} · Shift Expenses ₹{total("expense").toFixed(2)} · Payment Made ₹{total("party_payment").toFixed(2)} · DSM Shortage ₹{total("shortage").toFixed(2)}</p>
      {errors.map((e) => <p key={e} className="text-sm text-destructive">{e}</p>)}
    </div>
  );
}

type BillLine = { invoiceId: string; lineNo: number; invoiceNo: string; customer: string; itemId: string; item: string; litres: string; countedInShift: number | null; thisShift: boolean };

// The approved invoice lines of the shift's products on the pump day. A line counted by another
// shift is shown but cannot be ticked: each bill counts once.
function BillLines({ shift, open, chosen, onChange, error }: { shift: Shift; open: boolean; chosen: { invoiceId: string; lineNo: number }[]; onChange: (b: { invoiceId: string; lineNo: number }[]) => void; error: string[] }) {
  const q = usePump<BillLine[]>(`shifts/${shift.id}/bill-lines`);
  const has = (l: BillLine) => chosen.some((c) => c.invoiceId === l.invoiceId && c.lineNo === l.lineNo);
  const toggle = (l: BillLine) => onChange(has(l) ? chosen.filter((c) => !(c.invoiceId === l.invoiceId && c.lineNo === l.lineNo)) : [...chosen, { invoiceId: l.invoiceId, lineNo: l.lineNo }]);
  return (
    <Card className="space-y-2 p-3">
      <h2 className="font-medium">Litres already on bills</h2>
      <Loaded query={q}>
        {(lines) => lines.length === 0 ? <p className="text-sm text-muted-foreground">No approved invoice of these products on the pump day.</p> : (
          <div className="space-y-1">
            {lines.map((l) => {
              const elsewhere = l.countedInShift !== null && !l.thisShift;
              return (
                <label key={`${l.invoiceId}-${l.lineNo}`} className="flex items-center gap-2 text-sm">
                  <input type="checkbox" aria-label={`Bill ${l.invoiceNo} line ${l.lineNo}`} disabled={!open || elsewhere} checked={has(l)} onChange={() => toggle(l)} />
                  <span className="font-mono">{l.invoiceNo}</span> · {l.customer} · {l.item} · {l.litres} L
                  {elsewhere && <Badge tone="outline">Counted in shift {l.countedInShift}</Badge>}
                </label>
              );
            })}
          </div>
        )}
      </Loaded>
      {error.map((e) => <p key={e} className="text-sm text-destructive">{e}</p>)}
    </Card>
  );
}

function ListCard<T>({ title, open, rows, onChange, blank, render }: { title: string; open: boolean; rows: T[]; onChange: (r: T[]) => void; blank: T; render: (row: T, set: (r: T) => void) => React.ReactNode }) {
  return (
    <Card className="space-y-2 p-3">
      <h2 className="font-medium">{title}</h2>
      {rows.length === 0 && <p className="text-sm text-muted-foreground">None.</p>}
      {rows.map((row, i) => (
        <fieldset key={i} disabled={!open} className="flex flex-wrap items-center gap-2">
          {render(row, (r) => onChange(rows.map((x, j) => (j === i ? r : x))))}
          {open && <Button variant="ghost" size="sm" onClick={() => onChange(rows.filter((_, j) => j !== i))}>Remove</Button>}
        </fieldset>
      ))}
      {open && <Button variant="ghost" size="sm" onClick={() => onChange([...rows, blank])}>Add line</Button>}
    </Card>
  );
}

// ---------- Register ----------

type Report = {
  rows: { day: string; shift: number; product: string; sold: string; billed: string; summary: string; variance: string; summaryAmount: string; closedBy: string | null; shiftId?: string; dayId?: string }[];
  tanks: { tank: string; product: string; litres: string }[];
  tenders: { mode: string; amount: string }[];
};
type Trip = { shiftId: string; day: string; shift: number; driver: string; helper: string | null; kmStart: string; kmEnd: string | null; km: string | null; deliveries: number; litres: string };
type Dsr = {
  rows: { day: string; dayStatus: string; dayId?: string; tank: string; product: string; opening: string | null; receipts: string; meter: string; testing: string; testingTransfer?: string; sales: string;
    book: string | null; closing: string | null; variation: string | null; variationPct: string | null; limitPct?: string | null; beyond?: boolean }[];
  totals: { tank: string; product: string; receipts: string; sales: string; testing: string; variation: string; variationPct: string | null; beyond?: boolean }[];
};
type Margin = { product: string; litres: string; sales: string; saleRate: string | null; costRate: string | null; costFrom: string; marginRate: string | null; margin: string | null }[];
type Shortages = { rows: { day: string; shift: number; employee: string; amount: string; note: string }[]; totals: { employee: string; amount: string }[] };
type Salesmen = {
  rows: { day: string; shift: number; salesman: string; product: string; nozzles: string; litres: string; value: string }[];
  totals: { salesman: string; litres: string; value: string }[];
};

/** Petroleum reports: the DSR, or the MIS (register, salesmen, trips, credit, margin, shortages). */
export function PumpReportView({ part = "mis" }: { part?: "mis" | "dsr" }) {
  const dsrOnly = part === "dsr";
  const { company, branchId, companyId, href } = useCompany();
  const allowed = useAllowed("pump.shift");
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const [from, setFrom] = useState(today.slice(0, 8) + "01");
  const [to, setTo] = useState(today);
  const mis = allowed && !!branch && !dsrOnly;
  const q = usePump<Report>(`report?branch=${branch}&from=${from}&to=${to}`, mis);
  const sm = usePump<Salesmen>(`report/salesmen?branch=${branch}&from=${from}&to=${to}`, mis);
  const sh = usePump<Shortages>(`report/shortages?branch=${branch}&from=${from}&to=${to}`, mis);
  const ds = usePump<Dsr>(`report/dsr?branch=${branch}&from=${from}&to=${to}`, allowed && !!branch && dsrOnly);
  const tp = usePump<Trip[]>(`report/trips?branch=${branch}&from=${from}&to=${to}`, mis);
  const mg = usePump<Margin>(`report/margin?branch=${branch}&from=${from}&to=${to}`, mis);
  const [routeShift, setRouteShift] = useState("");
  const rt = usePump<{ stops: { slipNo: string; customer: string; site: string | null; litres: string; latitude: string; longitude: string; pinnedAt: string; kmFromLast: string | null }[]; unpinned: number; km: string }>(
    `report/route?shift=${routeShift}`, allowed && !!routeShift);
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      {dsrOnly ? (
        <PageHeader title="Daily Stock Register (DSR)" description="Each tank's opening, receipts, meter sales, testing, book stock and closing dip by day. A day opens its closing and the vouchers it posted." />
      ) : (
        <PageHeader title="Petroleum MIS" description="Closed shifts by product, tank and tender, with who closed each shift. A row opens its shift, and the shift lists its source vouchers." />
      )}
      <div className="flex flex-wrap items-end gap-3">
        <BranchPick value={branch} onChange={setBranch} />
        <Field label="From" htmlFor="pr-from"><Input id="pr-from" type="date" value={from} max={to} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field label="To" htmlFor="pr-to"><Input id="pr-to" type="date" value={to} min={from} max={today} onChange={(e) => setTo(e.target.value)} /></Field>
      </div>
      {!dsrOnly && <RecoveryNotice data={[q.data, sm.data, sh.data]} />}
      {!dsrOnly && <>
      <Loaded query={q}>
        {(d) => (
          <div className="space-y-4">
            <Card className="overflow-x-auto">
              <Table>
                <THead><tr><TH>Day</TH><TH>Shift</TH><TH>Product</TH><TH>Sold (L)</TH><TH>On bills</TH><TH>Summary sale</TH><TH>Variance</TH><TH>Summary ₹</TH><TH>Closed by</TH></tr></THead>
                <tbody>
                  {d.rows.length === 0 ? <TR><TD colSpan={9} className="text-muted-foreground">No closed shift in these dates.</TD></TR> : d.rows.map((r) => (
                    <TR key={`${r.day}-${r.shift}-${r.product}`} data-mis={`${r.day}-${r.shift}-${r.product}`}>
                      <TD>{r.day.split("-").reverse().join("/")}</TD><TD>{r.shiftId ? <Link className="underline" href={href(`pump/shifts/${r.shiftId}`)}>{r.shift}</Link> : r.shift}</TD><TD>{r.product}</TD><TD className="tabular-nums">{r.sold}</TD>
                      <TD className="tabular-nums">{r.billed}</TD><TD className="tabular-nums">{r.summary}</TD><TD className="tabular-nums">{r.variance}</TD>
                      <TD className="tabular-nums">{r.summaryAmount}</TD><TD>{r.closedBy}</TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
            </Card>
            <div className="grid gap-4 sm:grid-cols-2">
              <Card className="p-3"><h2 className="mb-2 font-medium">By tank</h2>{d.tanks.map((t) => <div key={t.tank} className="text-sm"><code>{t.tank}</code> · {t.product}: {t.litres} L</div>)}</Card>
              <Card className="p-3"><h2 className="mb-2 font-medium">Tenders</h2>{d.tenders.map((t) => <div key={t.mode} className="text-sm">{t.mode.toUpperCase()}: ₹{t.amount}</div>)}</Card>
            </div>
          </div>
        )}
      </Loaded>
      <Loaded query={sm}>
        {(d) => (
          <Card className="overflow-x-auto p-3">
            <h2 className="mb-2 font-medium">Salesman wise</h2>
            <Table>
              <THead><tr><TH>Day</TH><TH>Shift</TH><TH>Salesman</TH><TH>Product</TH><TH>Nozzles</TH><TH>Litres</TH><TH>Value ₹</TH></tr></THead>
              <tbody>
                {d.rows.length === 0 ? <TR><TD colSpan={7} className="text-muted-foreground">No closed shift in these dates.</TD></TR> : d.rows.map((r) => (
                  <TR key={`${r.day}-${r.shift}-${r.salesman}-${r.product}`}>
                    <TD>{r.day.split("-").reverse().join("/")}</TD><TD>{r.shift}</TD><TD>{r.salesman || "Not named"}</TD><TD>{r.product}</TD>
                    <TD className="font-mono">{r.nozzles}</TD><TD className="tabular-nums">{r.litres}</TD><TD className="tabular-nums">{r.value}</TD>
                  </TR>
                ))}
              </tbody>
            </Table>
            {d.totals.map((t) => <div key={t.salesman} className="mt-1 text-sm">{t.salesman || "Not named"}: {t.litres} L · ₹{t.value}</div>)}
          </Card>
        )}
      </Loaded>
      <Loaded query={tp}>
        {(rows) => rows.length === 0 ? null : (
          <Card className="overflow-x-auto p-3">
            <h2 className="mb-2 font-medium">Fuel On Call trips</h2>
            <Table>
              <THead><tr><TH>Day</TH><TH>Trip</TH><TH>Driver</TH><TH>Km start</TH><TH>Km end</TH><TH>Km run</TH><TH>Deliveries</TH><TH>Litres</TH><TH /></tr></THead>
              <tbody>
                {rows.map((r) => (
                  <TR key={`${r.day}-${r.shift}`}>
                    <TD>{r.day.split("-").reverse().join("/")}</TD><TD>{r.shift}</TD><TD>{r.driver}{r.helper ? ` · ${r.helper}` : ""}</TD>
                    <TD className="tabular-nums">{r.kmStart}</TD><TD className="tabular-nums">{r.kmEnd ?? ""}</TD><TD className="tabular-nums">{r.km ?? ""}</TD>
                    <TD className="tabular-nums">{r.deliveries}</TD><TD className="tabular-nums">{r.litres}</TD>
                    <TD><Button size="sm" variant="ghost" onClick={() => setRouteShift(routeShift === r.shiftId ? "" : r.shiftId)}>Route</Button></TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
      {routeShift && (
        <Loaded query={rt}>
          {(d) => (
            <Card className="p-3">
              <h2 className="mb-2 font-medium">Trip route · {d.km} km stop to stop{d.unpinned > 0 ? ` · ${d.unpinned} delivery not pinned` : ""}</h2>
              {d.stops.length === 0 ? <p className="text-sm text-muted-foreground">No delivery of this trip was pinned.</p> : d.stops.map((s, i) => (
                <div key={s.slipNo} className="text-sm">{i + 1}. {new Date(s.pinnedAt).toLocaleTimeString("en-GB", { timeZone: "Asia/Kolkata", hour12: false })} · {s.slipNo} · {s.customer}{s.site ? ` · ${s.site}` : ""} · {s.litres} L · {s.latitude}, {s.longitude}{s.kmFromLast ? ` · ${s.kmFromLast} km from the last` : ""}</div>
              ))}
            </Card>
          )}
        </Loaded>
      )}
      </>}
      {dsrOnly && <Loaded query={ds}>
        {(d) => (
          <Card className="overflow-x-auto p-3">
            <div className="mb-2 flex items-center gap-2"><h2 className="font-medium">Daily Stock Register (DSR)</h2>
              <Button size="sm" variant="outline" className="print:hidden" onClick={() => downloadFile(`/c/${companyId}/pump/report/dsr?branch=${branch}&from=${from}&to=${to}&format=xlsx`, branchId).catch((e) => toast.error(errorMessage(e)))}>Excel</Button></div>
            {d.rows.length === 0 ? <p className="text-sm text-muted-foreground">No pump day in these dates.</p> : (
              <Table>
                <THead><tr><TH>Day</TH><TH>Tank</TH><TH>Opening</TH><TH>Receipts</TH><TH>Meter</TH><TH>Testing</TH><TH>Testing between tanks</TH><TH>Sales</TH><TH>Book</TH><TH>Closing dip</TH><TH>Variation</TH><TH>%</TH><TH>Allowed</TH></tr></THead>
                <tbody>
                  {d.rows.map((r) => (
                    <TR key={`${r.day}-${r.tank}`} data-dsr={`${r.day}-${r.tank}`}>
                      <TD>{r.dayId ? <Link className="underline" href={href(`pump/closing?day=${r.dayId}`)}>{r.day.split("-").reverse().join("/")}</Link> : r.day.split("-").reverse().join("/")}</TD><TD><code>{r.tank}</code> · {r.product}</TD>
                      <TD className="tabular-nums">{r.opening ?? "—"}</TD><TD className="tabular-nums">{r.receipts}</TD><TD className="tabular-nums">{r.meter}</TD>
                      <TD className="tabular-nums">{r.testing}</TD><TD className="tabular-nums">{r.testingTransfer ?? "0.000"}</TD><TD className="tabular-nums">{r.sales}</TD><TD className="tabular-nums">{r.book ?? "—"}</TD>
                      <TD className="tabular-nums">{r.closing ?? "—"}</TD><TD className="tabular-nums">{r.variation ?? "—"}</TD><TD className="tabular-nums">{r.variationPct ?? ""}</TD>
                      <TD>{r.limitPct ? `${r.limitPct}%` : ""} {r.beyond && <Badge tone="danger">Beyond</Badge>}</TD>
                    </TR>
                  ))}
                  {d.totals.map((t) => (
                    <TR key={`total-${t.tank}`}>
                      <TD className="font-medium">Total</TD><TD><code>{t.tank}</code> · {t.product}</TD><TD /><TD className="tabular-nums font-medium">{t.receipts}</TD><TD />
                      <TD className="tabular-nums">{t.testing}</TD><TD /><TD className="tabular-nums font-medium">{t.sales}</TD><TD /><TD />
                      <TD className="tabular-nums font-medium">{t.variation}</TD><TD className="tabular-nums">{t.variationPct ?? ""}</TD>
                      <TD>{t.beyond && <Badge tone="danger">Beyond</Badge>}</TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
            )}
          </Card>
        )}
      </Loaded>}
      {!dsrOnly && <>
      <CreditStatement from={from} to={to} />
      <Loaded query={mg}>
        {(d) => (
          <Card className="overflow-x-auto p-3">
            <div className="mb-2 flex items-center gap-2"><h2 className="font-medium">Margin a litre</h2>
              <Button size="sm" variant="outline" className="print:hidden" onClick={() => downloadFile(`/c/${companyId}/pump/report/margin?branch=${branch}&from=${from}&to=${to}&format=xlsx`, branchId).catch((e) => toast.error(errorMessage(e)))}>Excel</Button></div>
            <p className="mb-2 text-sm text-muted-foreground">Billed value before tax against the cost a litre of fuel bought in these dates, or the last purchase before them.</p>
            {d.length === 0 ? <p className="text-sm text-muted-foreground">No closed shift in these dates.</p> : (
              <Table>
                <THead><tr><TH>Product</TH><TH>Litres</TH><TH>Sales</TH><TH>Sale rate</TH><TH>Cost rate</TH><TH>Margin a litre</TH><TH>Margin</TH></tr></THead>
                <tbody>
                  {d.map((m) => (
                    <TR key={m.product} data-margin={m.product}>
                      <TD>{m.product}</TD><TD className="tabular-nums">{m.litres}</TD><TD className="tabular-nums">₹{m.sales}</TD><TD className="tabular-nums">{m.saleRate ?? "—"}</TD>
                      <TD className="tabular-nums">{m.costRate ?? "No purchase yet"}{m.costRate && m.costFrom === "last" ? " (last purchase)" : ""}</TD>
                      <TD className="tabular-nums">{m.marginRate ?? "—"}</TD><TD className="tabular-nums font-medium">{m.margin ? `₹${m.margin}` : "—"}</TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
            )}
          </Card>
        )}
      </Loaded>
      <Loaded query={sh}>
        {(d) => (
          <Card className="p-3">
            <h2 className="mb-2 font-medium">Salesman shortages</h2>
            {d.rows.length === 0 ? <p className="text-sm text-muted-foreground">No shortage in these dates.</p> : d.rows.map((r) => (
              <div key={`${r.day}-${r.shift}-${r.employee}-${r.note}`} className="text-sm">{r.day.split("-").reverse().join("/")} · shift {r.shift} · {r.employee}: ₹{r.amount} ({r.note})</div>
            ))}
            {d.totals.map((t) => <div key={t.employee} className="mt-1 text-sm font-medium">{t.employee}: ₹{t.amount} owed under Salary advances</div>)}
          </Card>
        )}
      </Loaded>
      </>}
    </div>
  );
}

type TripView = { shift: number; status: string; slips: number; invoices: number; failedAttempts: number;
  tanks: { tank: string; start: string | null; filled: string; delivered: string; returnedOn: string; returned: string; stillOn: string; remaining: string | null }[];
  attempts: { id: string; orderNo: number; outcome: string; litres: string; reason: string; returned: string | null }[] };

// A bowser trip: what it held and was filled with, delivered, brought back from returned drops, and
// what of that reached a pump tank again by a stock transfer, linked once to that tank's receipt.
function TripCard({ shiftId }: { shiftId: string }) {
  const { company } = useCompany();
  const q = usePump<TripView>(`shifts/${shiftId}/trip`, true);
  const [pumpBranch, setPumpBranch] = useState("");
  const receipts = usePump<Receipt[]>(`receipts?branch=${pumpBranch}`, !!pumpBranch);
  const { call, refresh } = usePumpCall();
  const link = useMutation({
    mutationFn: ({ attempt, receiptId, litres }: { attempt: string; receiptId: string; litres: string }) => call(`attempts/${attempt}/return`, "POST", { receiptId, litres }),
    onSuccess: () => { toast.success("Returned fuel linked to the tank receipt."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  void company;
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Trip reconciliation</h2>
      <Loaded query={q}>
        {(t) => (
          <div className="space-y-1 text-sm">
            <div>{t.slips} delivery slip(s), {t.invoices} invoice(s); {t.failedAttempts} failed drop(s), never billed.</div>
            {t.tanks.map((b) => (
              <div key={b.tank} data-trip-tank={b.tank}>
                <code>{b.tank}</code>: started {b.start ?? "—"} L, filled {b.filled} L, delivered {b.delivered} L, brought back {b.returnedOn} L, returned to a pump tank {b.returned} L,
                still on the bowser {b.stillOn} L; book at the end {b.remaining ?? "—"} L
              </div>
            ))}
            {t.attempts.filter((a) => a.outcome === "returned").map((a) => (
              <div key={a.id} data-trip-attempt={a.id} className="flex flex-wrap items-center gap-2">
                <span>Order {a.orderNo}: {a.litres} L brought back ({a.reason}){a.returned ? `, ${a.returned} L returned to a tank` : ""}</span>
                {!a.returned && (
                  <>
                    <BranchPick value={pumpBranch} onChange={setPumpBranch} />
                    <Select aria-label={`Receipt for order ${a.orderNo}`} defaultValue="" onChange={(e) => { if (e.target.value) link.mutate({ attempt: a.id, receiptId: e.target.value, litres: a.litres }); }}>
                      <option value="">Tank receipt of the return transfer</option>
                      {(receipts.data ?? []).filter((r) => r.supplier.startsWith("Transfer from")).map((r) => <option key={r.id} value={r.id}>{r.tank} · {r.billNo} · {r.received} L</option>)}
                    </Select>
                  </>
                )}
              </div>
            ))}
          </div>
        )}
      </Loaded>
    </Card>
  );
}

type OpeningRow = { id: string; item: string; itemId: string; tank: string; litres: string; dipAt: string; bookLitres: string; status: string; proposedBy: string; checkedBy: string | null };

// Opening stock of a product held in several tanks: each tank's first dip waits until one person
// proposes the allocation (every tank with its first dip) and another approves it.
function OpeningAllocation({ branch, tanks, dips }: { branch: string; tanks: Setup["tanks"]; dips: Dip[] }) {
  const q = usePump<OpeningRow[]>(`opening-allocations?branch=${branch}`, !!branch);
  const { call, refresh } = usePumpCall();
  const run = useMutation({
    mutationFn: ({ path, body }: { path: string; body: Record<string, unknown> }) => call(path, "POST", body),
    onSuccess: () => { toast.success("Opening allocation saved."); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const byItem = new Map<string, Setup["tanks"]>();
  for (const t of tanks.filter((t) => t.active)) byItem.set(t.itemId, [...(byItem.get(t.itemId) ?? []), t]);
  const multi = [...byItem.entries()].filter(([, ts]) => ts.length > 1);
  if (multi.length === 0) return null;
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Opening allocation</h2>
      <p className="mb-2 text-sm text-muted-foreground">A product in several tanks: each tank&apos;s first dip opens its book only once the allocation is proposed by one person and approved by another.</p>
      <Loaded query={q}>
        {(rows) => (
          <div className="space-y-2 text-sm">
            {multi.map(([itemId, ts]) => {
              const mine = rows.filter((r) => r.itemId === itemId && r.status !== "rejected");
              const firsts = ts.map((t) => dips.filter((d) => d.tank === t.code && d.status === "pending").sort((a, b) => a.measuredAt.localeCompare(b.measuredAt))[0]);
              return (
                <div key={itemId} data-opening={itemId}>
                  <div className="font-medium">{ts[0].item}</div>
                  {mine.map((r) => <div key={r.id}><code>{r.tank}</code>: {r.litres} L (stock then {r.bookLitres} L) · {r.status} · proposed by {r.proposedBy}{r.checkedBy ? `, checked by ${r.checkedBy}` : ""}</div>)}
                  {mine.length === 0 && (firsts.every(Boolean) ? (
                    <Button size="sm" onClick={() => run.mutate({ path: "opening-allocations", body: { branchId: branch, itemId, lines: ts.map((t, i) => ({ tankId: t.id, dipId: firsts[i]!.id })) } })}>
                      Propose from the first dips ({ts.map((t, i) => `${t.code} ${firsts[i]!.measured} L`).join(", ")})
                    </Button>
                  ) : <div className="text-muted-foreground">Take the first dip of every tank of this product first.</div>)}
                  {mine.some((r) => r.status === "proposed") && (
                    <div className="mt-1 flex gap-2">
                      <Button size="sm" onClick={() => { const reason = window.prompt("What did you check?"); if (reason) run.mutate({ path: "opening-allocations/check", body: { branchId: branch, itemId, approve: true, reason } }); }}>Approve</Button>
                      <Button size="sm" variant="ghost" onClick={() => { const reason = window.prompt("Why reject it?"); if (reason) run.mutate({ path: "opening-allocations/check", body: { branchId: branch, itemId, approve: false, reason } }); }}>Reject</Button>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </Loaded>
    </Card>
  );
}

// ---------- Dips ----------

type Dip = { id: string; tank: string; item: string; measuredAt: string; measured: string; book: string; difference: string; status: string;
  reason: string | null; measuredBy: string | null; checkedBy: string | null; adjustmentNo: string | null; waterMm?: string | null };

// Tank dips: a measured level against the book. A difference waits for someone other than who took
// the dip; approving it posts a stock adjustment, and until then no shift or day closes.
export function PumpDipsView() {
  const { company, branchId } = useCompany();
  const allowed = useAllowed("pump.dip");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const setup = usePump<Setup>(`setup?branch=${branch}`, allowed && !!branch);
  const q = usePump<Dip[]>(`dips?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = usePumpCall();
  const [f, setF] = useState({ tankId: "", measured: "", dipMm: "", waterMm: "", reference: "" });
  const [reason, setReason] = useState("");
  const [cause, setCause] = useState("");
  const record = useMutation({
    mutationFn: () => call("dips", "POST", { ...f, measuredAt: new Date().toISOString() }),
    onSuccess: () => { setF({ tankId: "", measured: "", dipMm: "", waterMm: "", reference: "" }); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const check = useMutation({
    mutationFn: ({ id, approve }: { id: string; approve: boolean }) => call<{ status: string; adjustmentNo: string }>(`dips/${id}/check`, "POST", { approve, reason, ...(approve ? { cause } : {}) }),
    onSuccess: (r) => { toast.success(r.adjustmentNo ? `Approved. Stock adjustment ${r.adjustmentNo} posted.` : `Dip ${r.status}.`); setReason(""); setCause(""); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(record.error);
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Tank dips" description="A dip that differs from the book waits for a second person. Approving it posts a stock adjustment. Litres a tanker brings in come from its tanker receipt below." />
      <BranchPick value={branch} onChange={setBranch} />
      <Card className="flex flex-wrap items-end gap-2 p-3">
        <Field label="Tank" htmlFor="dp-tank" error={fe.tankId}>
          <Select id="dp-tank" value={f.tankId} onChange={(e) => setF({ ...f, tankId: e.target.value })}>
            <option value="">Choose</option>
            {(setup.data?.tanks ?? []).filter((t) => t.active).map((t) => <option key={t.id} value={t.id}>{t.code} · {t.item}</option>)}
          </Select>
        </Field>
        <Field label="Measured (L)" htmlFor="dp-measured" error={fe.measured}><Input id="dp-measured" inputMode="decimal" value={f.measured} onChange={(e) => setF({ ...f, measured: e.target.value })} /></Field>
        <Field label="or dip (mm, by chart)" htmlFor="dp-mm" error={fe.dipMm}><Input id="dp-mm" inputMode="decimal" value={f.dipMm} onChange={(e) => setF({ ...f, dipMm: e.target.value })} /></Field>
        <Field label="Water at bottom (mm)" htmlFor="dp-water" error={fe.waterMm}><Input id="dp-water" inputMode="decimal" value={f.waterMm} onChange={(e) => setF({ ...f, waterMm: e.target.value })} /></Field>
        <Field label="Note" htmlFor="dp-ref" error={fe.reference}><Input id="dp-ref" value={f.reference} onChange={(e) => setF({ ...f, reference: e.target.value })} /></Field>
        <Button size="sm" loading={record.isPending} disabled={!f.tankId || (!f.measured && !f.dipMm)} onClick={() => record.mutate()}>Record dip</Button>
      </Card>
      <Loaded query={q}>
        {(dips) => dips.length === 0 ? <Card><EmptyState icon={<Fuel />} title="No dip yet">The first dip of a tank sets its book level.</EmptyState></Card> : (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Taken</TH><TH>Tank</TH><TH>Measured</TH><TH>Book</TH><TH>Difference</TH><TH>Status</TH><TH>Adjustment</TH><TH>Check</TH></tr></THead>
              <tbody>
                {dips.map((d) => (
                  <TR key={d.id} data-dip={d.id}>
                    <TD>{new Date(d.measuredAt).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false })}</TD>
                    <TD><code>{d.tank}</code> · {d.item}</TD><TD className="tabular-nums">{d.measured}{d.waterMm && d.waterMm !== "0" && <> <Badge tone="danger">Water {d.waterMm} mm</Badge></>}</TD><TD className="tabular-nums">{d.book}</TD>
                    <TD className="tabular-nums">{d.difference}</TD>
                    <TD><Badge tone={d.status === "pending" ? "warning" : d.status === "rejected" ? "danger" : "success"}>{d.status}</Badge></TD>
                    <TD>{d.adjustmentNo ?? ""}</TD>
                    <TD>
                      {d.status === "pending" && (
                        <div className="flex flex-wrap gap-1">
                          <Input aria-label={`Reason ${d.tank}`} value={reason} onChange={(e) => setReason(e.target.value)} />
                          <Select aria-label={`Cause ${d.tank}`} value={cause} onChange={(e) => setCause(e.target.value)}>
                            <option value="">Cause</option>
                            {(d.difference.startsWith("-") ? [["evaporation", "Evaporation"], ["temperature", "Temperature"], ["shortage", "Shortage (leak or theft)"], ["measuring_error", "Measuring error"]]
                              : [["excess", "Excess"], ["temperature", "Temperature"], ["measuring_error", "Measuring error"]]).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                          </Select>
                          <Button size="sm" loading={check.isPending} disabled={!reason.trim() || !cause} onClick={() => check.mutate({ id: d.id, approve: true })}>Approve</Button>
                          <Button size="sm" variant="ghost" disabled={!reason.trim()} onClick={() => check.mutate({ id: d.id, approve: false })}>Reject</Button>
                        </div>
                      )}
                    </TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
      {branch && q.data && <OpeningAllocation branch={branch} tanks={setup.data?.tanks ?? []} dips={q.data} />}
      {branch && <StockCheck branch={branch} />}
      <TankerReceipts branch={branch} tanks={(setup.data?.tanks ?? []).filter((t) => t.active)} />
      <ShortageClaims branch={branch} setup={setup.data} />
      <DensityRegister branch={branch} tanks={(setup.data?.tanks ?? []).filter((t) => t.active)} />
      <MeasureChecks branch={branch} nozzles={(setup.data?.nozzles ?? []).filter((n) => n.active)} />
    </div>
  );
}

// The 5-litre measure check of each nozzle: off by more than 25 ml fails, and the nozzle sells again
// only after a check passes.
function MeasureChecks({ branch, nozzles }: { branch: string; nozzles: { id: string; code: string }[] }) {
  const { call, refresh } = usePumpCall();
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const list = usePump<{ checkedAt: string; nozzle: string; measuredMl: number; passed: boolean; note: string | null; by: string | null }[]>(`measure-checks?branch=${branch}&from=${today}&to=${today}`, !!branch);
  const [f, setF] = useState({ nozzleId: "", measuredMl: "", note: "" });
  const record = useMutation({
    mutationFn: () => call<{ passed: boolean; offMl: number }>("measure-checks", "POST", { nozzleId: f.nozzleId, measuredMl: Number(f.measuredMl), note: f.note }),
    onSuccess: (r) => { if (r.passed) toast.success(`Passed, ${r.offMl} ml.`); else toast.error(`Failed, ${r.offMl} ml. The nozzle sells again after a check passes.`); setF({ nozzleId: "", measuredMl: "", note: "" }); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(record.error);
  return (
    <div className="space-y-2">
      <h2 className="font-medium">5-litre measure checks today</h2>
      <Card className="flex flex-wrap items-end gap-2 p-3">
        <Field label="Nozzle" htmlFor="mc-noz" error={fe.nozzleId}>
          <Select id="mc-noz" value={f.nozzleId} onChange={(e) => setF({ ...f, nozzleId: e.target.value })}>
            <option value="">Choose</option>
            {nozzles.map((n) => <option key={n.id} value={n.id}>{n.code}</option>)}
          </Select>
        </Field>
        <Field label="Measure read (ml)" htmlFor="mc-ml" error={fe.measuredMl}><Input id="mc-ml" inputMode="numeric" value={f.measuredMl} onChange={(e) => setF({ ...f, measuredMl: e.target.value })} /></Field>
        <Field label="Note" htmlFor="mc-note" error={fe.note}><Input id="mc-note" value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} /></Field>
        <Button size="sm" loading={record.isPending} disabled={!f.nozzleId || !f.measuredMl} onClick={() => record.mutate()}>Record check</Button>
      </Card>
      <Loaded query={list}>
        {(rows) => rows.length === 0 ? <p className="text-sm text-muted-foreground">No check today.</p> : rows.map((r) => (
          <div key={r.checkedAt + r.nozzle} className="text-sm">{new Date(r.checkedAt).toLocaleTimeString("en-GB", { timeZone: "Asia/Kolkata", hour12: false })} · {r.nozzle} · {r.measuredMl} ml · {r.passed ? <Badge tone="success">Passed</Badge> : <Badge tone="danger">Failed</Badge>}{r.by ? ` · ${r.by}` : ""}</div>
        ))}
      </Loaded>
    </div>
  );
}

type Density = { day: string; tank: string; product: string; observed: string; temperature: string; at15: string; off: boolean; note: string | null; by: string | null };

// The daily density register: each tank's density observed with its temperature, and at 15 °C from
// the conversion table. One a tank a day; one more than 3 kg/m³ off the last fill is flagged.
function DensityRegister({ branch, tanks }: { branch: string; tanks: { id: string; code: string; item: string }[] }) {
  const { call, refresh } = usePumpCall();
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const [from] = useState(() => new Date(Date.now() - 30 * 86400000).toISOString().slice(0, 10));
  const list = usePump<Density[]>(`densities?branch=${branch}&from=${from}&to=${today}`, !!branch);
  const blank = { tankId: "", day: today, observed: "", temperature: "", at15: "", note: "" };
  const [f, setF] = useState(blank);
  const record = useMutation({
    mutationFn: () => call<{ off: boolean; challan: string | null }>("densities", "POST", f),
    onSuccess: (r) => { toast.success(r.off ? `Recorded. It is more than 3 kg/m³ off the last fill (${r.challan}).` : "Density recorded."); setF({ ...blank, day: f.day }); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(record.error);
  const field = (k: "observed" | "temperature" | "at15" | "note", label: string) => (
    <Field label={label} htmlFor={`dn-${k}`} error={fe[k]}><Input id={`dn-${k}`} inputMode={k === "note" ? undefined : "decimal"} value={f[k]} onChange={(e) => setF({ ...f, [k]: e.target.value })} /></Field>
  );
  return (
    <div className="space-y-2">
      <h2 className="font-medium">Density register</h2>
      <Card className="flex flex-wrap items-end gap-2 p-3">
        <Field label="Density tank" htmlFor="dn-tank" error={fe.tankId}>
          <Select id="dn-tank" value={f.tankId} onChange={(e) => setF({ ...f, tankId: e.target.value })}>
            <option value="">Choose</option>
            {tanks.map((t) => <option key={t.id} value={t.id}>{t.code} · {t.item}</option>)}
          </Select>
        </Field>
        <Field label="Day" htmlFor="dn-day" error={fe.day}><Input id="dn-day" type="date" max={today} value={f.day} onChange={(e) => setF({ ...f, day: e.target.value })} /></Field>
        {field("observed", "Observed (kg/m³)")}
        {field("temperature", "Temperature °C")}
        {field("at15", "At 15 °C (kg/m³)")}
        {field("note", "Note")}
        <Button size="sm" loading={record.isPending} disabled={!f.tankId || !f.observed || !f.temperature || !f.at15} onClick={() => record.mutate()}>Record density</Button>
      </Card>
      <Loaded query={list}>
        {(rows) => rows.length === 0 ? <p className="text-sm text-muted-foreground">No density recorded in the last 30 days.</p> : (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Day</TH><TH>Tank</TH><TH>Observed</TH><TH>°C</TH><TH>At 15 °C</TH><TH>Check</TH><TH>By</TH></tr></THead>
              <tbody>
                {rows.map((r) => (
                  <TR key={`${r.day}-${r.tank}`} data-density={`${r.day}-${r.tank}`}>
                    <TD>{r.day.split("-").reverse().join("/")}</TD><TD><code>{r.tank}</code> · {r.product}</TD>
                    <TD className="tabular-nums">{r.observed}</TD><TD className="tabular-nums">{r.temperature}</TD><TD className="tabular-nums">{r.at15}</TD>
                    <TD>{r.off ? <Badge tone="warning">Off the last fill</Badge> : <Badge tone="success">Within 3 kg/m³</Badge>}</TD><TD>{r.by ?? ""}</TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
    </div>
  );
}

type Receipt = { id: string; tank: string; item: string; billNo: string; supplier: string; vehicle: string; receivedAt: string; billed: string; received: string;
  difference: string; densityChallan: string; densityMeasured: string; temperature: string | null; status: string; reason: string | null; adjustmentNo: string | null };
type ReceiptLine = { billId: string | null; transferId?: string | null; lineNo: number; billNo: string; billDate: string; supplier: string; supplierInvoiceNo: string; litres: string };

// Tanker receipts: an approved purchase bill line unloaded into a tank, with the dips before and after
// and the density. Litres short of the bill or a density off the challan wait for a second person.
function TankerReceipts({ branch, tanks }: { branch: string; tanks: { id: string; code: string; item: string }[] }) {
  const { call, refresh } = usePumpCall();
  const blank = { tankId: "", line: "", vehicle: "", dipBefore: "", dipAfter: "", dipBeforeMm: "", dipAfterMm: "", densityChallan: "", densityMeasured: "", temperature: "" };
  const [f, setF] = useState(blank);
  const [reason, setReason] = useState("");
  const list = usePump<Receipt[]>(`receipts?branch=${branch}`, !!branch);
  const lines = usePump<ReceiptLine[]>(`receipt-lines?tank=${f.tankId}`, !!f.tankId);
  const record = useMutation({
    mutationFn: () => {
      const [source, docId, lineNo] = f.line.split(":");
      const { line: _line, ...rest } = f;
      void _line;
      return call<{ status: string; difference: string }>("receipts", "POST", { ...rest, ...(source === "transfer" ? { transferId: docId } : { billId: docId }),
        lineNo: Number(lineNo), receivedAt: new Date().toISOString() });
    },
    onSuccess: (r) => { toast.success(r.status === "pending" ? `Recorded. ${r.difference} L against the bill waits for a check.` : "Recorded. It matches the bill."); setF(blank); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const check = useMutation({
    mutationFn: ({ id, approve }: { id: string; approve: boolean }) => call<{ status: string; adjustmentNo: string }>(`receipts/${id}/check`, "POST", { approve, reason }),
    onSuccess: (r) => { toast.success(r.adjustmentNo ? `Approved. Stock adjustment ${r.adjustmentNo} posted.` : `Receipt ${r.status}.`); setReason(""); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(record.error);
  const num = (k: keyof typeof blank, label: string) => (
    <Field label={label} htmlFor={`tr-${k}`} error={fe[k]}><Input id={`tr-${k}`} inputMode="decimal" value={f[k]} onChange={(e) => setF({ ...f, [k]: e.target.value })} /></Field>
  );
  return (
    <div className="space-y-2">
      <h2 className="font-medium">Tanker receipts</h2>
      <Card className="flex flex-wrap items-end gap-2 p-3">
        <Field label="Unload into tank" htmlFor="tr-tank" error={fe.tankId}>
          <Select id="tr-tank" value={f.tankId} onChange={(e) => setF({ ...f, tankId: e.target.value, line: "" })}>
            <option value="">Choose</option>
            {tanks.map((t) => <option key={t.id} value={t.id}>{t.code} · {t.item}</option>)}
          </Select>
        </Field>
        <Field label="Purchase bill or transfer" htmlFor="tr-line" error={fe.billId}>
          <Select id="tr-line" value={f.line} onChange={(e) => setF({ ...f, line: e.target.value })}>
            <option value="">Choose</option>
            {(lines.data ?? []).map((l) => {
              const v = l.transferId ? `transfer:${l.transferId}:${l.lineNo}` : `bill:${l.billId}:${l.lineNo}`;
              return <option key={v} value={v}>{l.billNo} · {l.supplier}{l.supplierInvoiceNo ? ` · ${l.supplierInvoiceNo}` : ""} · {l.litres} L</option>;
            })}
          </Select>
        </Field>
        <Field label="Tanker no" htmlFor="tr-vehicle" error={fe.vehicle}><Input id="tr-vehicle" value={f.vehicle} onChange={(e) => setF({ ...f, vehicle: e.target.value })} /></Field>
        {num("dipBefore", "Dip before (L)")}
        {num("dipAfter", "Dip after (L)")}
        {num("dipBeforeMm", "or before (mm)")}
        {num("dipAfterMm", "or after (mm)")}
        {num("densityChallan", "Challan density")}
        {num("densityMeasured", "Measured density")}
        {num("temperature", "Temperature °C")}
        <Button size="sm" loading={record.isPending} disabled={!f.tankId || !f.line || !((f.dipBefore && f.dipAfter) || (f.dipBeforeMm && f.dipAfterMm))} onClick={() => record.mutate()}>Record receipt</Button>
      </Card>
      <Loaded query={list}>
        {(rows) => rows.length === 0 ? <p className="text-sm text-muted-foreground">No tanker receipt yet.</p> : (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Unloaded</TH><TH>Tank</TH><TH>Bill</TH><TH>Tanker</TH><TH>Billed</TH><TH>Received</TH><TH>Difference</TH><TH>Density</TH><TH>Status</TH><TH>Adjustment</TH><TH>Check</TH></tr></THead>
              <tbody>
                {rows.map((r) => (
                  <TR key={r.id} data-receipt={r.id}>
                    <TD>{new Date(r.receivedAt).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false })}</TD>
                    <TD><code>{r.tank}</code> · {r.item}</TD><TD>{r.billNo} · {r.supplier}</TD><TD>{r.vehicle}</TD>
                    <TD className="tabular-nums">{r.billed}</TD><TD className="tabular-nums">{r.received}</TD><TD className="tabular-nums">{r.difference}</TD>
                    <TD className="tabular-nums">{r.densityMeasured} / {r.densityChallan}</TD>
                    <TD><Badge tone={r.status === "pending" ? "warning" : r.status === "rejected" ? "danger" : "success"}>{r.status}</Badge>{r.reason && <div className="text-xs text-muted-foreground">{r.reason}</div>}</TD>
                    <TD>{r.adjustmentNo ?? ""}</TD>
                    <TD>
                      {r.status === "pending" && (
                        <div className="flex flex-wrap gap-1">
                          <Input aria-label={`Receipt reason ${r.tank}`} value={reason} onChange={(e) => setReason(e.target.value)} />
                          <Button size="sm" loading={check.isPending} disabled={!reason.trim()} onClick={() => check.mutate({ id: r.id, approve: true })}>Approve</Button>
                          <Button size="sm" variant="ghost" disabled={!reason.trim()} onClick={() => check.mutate({ id: r.id, approve: false })}>Reject</Button>
                        </div>
                      )}
                    </TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
    </div>
  );
}

type Claim = { id: string; receiptId: string; tank: string; vehicle: string; receivedAt: string; against: string; litres: string; amount: string; reference: string | null;
  status: string; recovered: string | null; recoveredOn: string | null; entryNo: string | null; dropReason: string | null };

// Tanker shortage claims: an approved short tanker is claimed from the oil company or the transporter;
// money recovered posts to the bank, or the claim is given up with a reason.
function ShortageClaims({ branch, setup }: { branch: string; setup?: Setup }) {
  const { call, refresh } = usePumpCall();
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const claims = usePump<Claim[]>(`claims?branch=${branch}`, !!branch);
  const receipts = usePump<Receipt[]>(`receipts?branch=${branch}`, !!branch);
  const claimed = new Set((claims.data ?? []).map((c) => c.receiptId));
  const short = (receipts.data ?? []).filter((r) => r.status === "approved" && r.difference.startsWith("-") && !claimed.has(r.id));
  const [raise, setRaise] = useState({ receiptId: "", against: "", amount: "", reference: "" });
  const [rec, setRec] = useState<{ id: string; amount: string; accountId: string; recoveryAccount: string; reason: string } | null>(null);
  const done = () => { refresh(); setRec(null); };
  const raiseM = useMutation({
    mutationFn: () => call("claims", "POST", raise),
    onSuccess: () => { toast.success("Claim raised."); setRaise({ receiptId: "", against: "", amount: "", reference: "" }); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const recover = useMutation({
    mutationFn: () => call(`claims/${rec?.id}/recover`, "POST", { day: today, amount: rec?.amount, accountId: rec?.accountId, recoveryAccount: rec?.recoveryAccount }),
    onSuccess: () => { toast.success("Recovery posted."); done(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const drop = useMutation({
    mutationFn: () => call(`claims/${rec?.id}/drop`, "POST", { reason: rec?.reason }),
    onSuccess: () => { toast.success("Claim given up."); done(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(raiseM.error);
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Tanker shortage claims</h2>
      <Loaded query={claims}>
        {(list) => list.length === 0 ? <p className="text-sm text-muted-foreground">No claim yet.</p> : (
          <div className="space-y-1 text-sm">
            {list.map((c) => (
              <div key={c.id} className="flex flex-wrap items-center gap-2" data-claim={c.reference ?? c.id}>
                <Badge tone={c.status === "raised" ? "warning" : c.status === "recovered" ? "success" : "outline"}>{c.status === "raised" ? "Raised" : c.status === "recovered" ? "Recovered" : "Given up"}</Badge>
                {c.tank} · {c.vehicle} · {c.litres} L short · ₹{c.amount} from {c.against}{c.recovered ? ` · ₹${c.recovered} recovered` : ""}{c.dropReason ? ` · ${c.dropReason}` : ""}
                {c.status === "raised" && <Button size="sm" variant="ghost" onClick={() => setRec({ id: c.id, amount: c.amount, accountId: "", recoveryAccount: "", reason: "" })}>Settle</Button>}
              </div>
            ))}
          </div>
        )}
      </Loaded>
      {rec && (
        <div className="mt-2 flex flex-wrap items-end gap-2">
          <Field label="Recovered (₹)" htmlFor="cl-amt"><Input id="cl-amt" inputMode="decimal" value={rec.amount} onChange={(e) => setRec({ ...rec, amount: e.target.value })} /></Field>
          <Field label="Into" htmlFor="cl-acc"><Select id="cl-acc" value={rec.accountId} onChange={(e) => setRec({ ...rec, accountId: e.target.value })}><option value="">Choose</option>{(setup?.tenderAccounts ?? []).map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</Select></Field>
          <Field label="Credit to" htmlFor="cl-rec"><Select id="cl-rec" value={rec.recoveryAccount} onChange={(e) => setRec({ ...rec, recoveryAccount: e.target.value })}><option value="">Choose</option>{(setup?.recoveryAccounts ?? []).map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</Select></Field>
          <Button size="sm" loading={recover.isPending} disabled={!rec.accountId || !rec.recoveryAccount} onClick={() => recover.mutate()}>Post recovery</Button>
          <Field label="or give up because" htmlFor="cl-why"><Input id="cl-why" value={rec.reason} onChange={(e) => setRec({ ...rec, reason: e.target.value })} /></Field>
          <Button size="sm" variant="ghost" loading={drop.isPending} disabled={!rec.reason.trim()} onClick={() => drop.mutate()}>Give up</Button>
        </div>
      )}
      {short.length > 0 && (
        <div className="mt-2 flex flex-wrap items-end gap-2">
          <Field label="Short tanker" htmlFor="cl-receipt" error={fe.receiptId}>
            <Select id="cl-receipt" value={raise.receiptId} onChange={(e) => setRaise({ ...raise, receiptId: e.target.value })}>
              <option value="">Choose</option>
              {short.map((r) => <option key={r.id} value={r.id}>{r.tank} · {r.vehicle} · {r.difference} L</option>)}
            </Select>
          </Field>
          <Field label="Against" htmlFor="cl-against" error={fe.against}><Input id="cl-against" placeholder="Oil company or transporter" value={raise.against} onChange={(e) => setRaise({ ...raise, against: e.target.value })} /></Field>
          <Field label="Amount (₹, empty = bill rate)" htmlFor="cl-amount" error={fe.amount}><Input id="cl-amount" inputMode="decimal" value={raise.amount} onChange={(e) => setRaise({ ...raise, amount: e.target.value })} /></Field>
          <Field label="Claim no." htmlFor="cl-ref" error={fe.reference}><Input id="cl-ref" value={raise.reference} onChange={(e) => setRaise({ ...raise, reference: e.target.value })} /></Field>
          <Button size="sm" loading={raiseM.isPending} disabled={!raise.receiptId || !raise.against.trim()} onClick={() => raiseM.mutate()}>Raise claim</Button>
        </div>
      )}
    </Card>
  );
}

// A credit customer's discount a litre off the pump rate on a fuel.
function CustomerDiscounts({ tanks }: { tanks: Setup["tanks"] }) {
  const { call } = usePumpCall();
  const companyId = useCompanyId();
  const list = useQuery({ queryKey: ["pump-customers", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string; gstin?: string | null }[] }>(`/c/${companyId}/sales/customers?pageSize=200`) });
  const products = [...new Map(tanks.map((t) => [t.itemId, t.item])).entries()];
  const [customerId, setCustomer] = useState("");
  const current = usePump<{ itemId: string; item: string; discount: string }[]>(`customer-discounts?customer=${customerId}`, !!customerId);
  const [itemId, setItem] = useState("");
  const [discount, setDiscount] = useState("");
  const save = useMutation({
    mutationFn: () => call("customer-discounts", "PUT", { customerId, itemId, discount: discount || "0" }),
    onSuccess: () => { toast.success("Discount saved."); setDiscount(""); current.refetch(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Credit customer discount</h2>
      <p className="mb-2 text-sm text-muted-foreground">An agreed discount a litre off the pump rate; the customer&apos;s credit slips bill at the rate less it. Zero removes it.</p>
      <div className="flex flex-wrap items-end gap-2">
        <Field label="Customer" htmlFor="cd-cust" error={fe.customerId}>
          <Select id="cd-cust" value={customerId} onChange={(e) => setCustomer(e.target.value)}>
            <option value="">Choose</option>
            {(list.data?.items ?? []).map((c) => <option key={c.id} value={c.id}>{c.code} · {c.name}</option>)}
          </Select>
        </Field>
        <Field label="Fuel" htmlFor="cd-item" error={fe.itemId}>
          <Select id="cd-item" value={itemId} onChange={(e) => setItem(e.target.value)}><option value="">Choose</option>{products.map(([id, n]) => <option key={id} value={id}>{n}</option>)}</Select>
        </Field>
        <Field label="Discount a litre (₹)" htmlFor="cd-disc" error={fe.discount}><Input id="cd-disc" className="w-24" inputMode="decimal" value={discount} onChange={(e) => setDiscount(e.target.value)} /></Field>
        <Button size="sm" loading={save.isPending} disabled={!customerId || !itemId} onClick={() => save.mutate()}>Save</Button>
      </div>
      {(current.data ?? []).map((d) => <div key={d.itemId} className="mt-1 text-sm">{d.item}: ₹{d.discount} a litre off</div>)}
    </Card>
  );
}

type Statement = { customer: string; gstin: string | null; rows: { day: string; branch: string; slipNo: string; vehicle: string; product: string; litres: string; rate: string; charge: string; amount: string; invoiceNo: string | null; due: string }[];
  products: { product: string; litres: string; amount: string }[]; total: string; due: string };

// A credit customer's fuel statement for the period, to print or send as Excel with the periodic bill.
function CreditStatement({ from, to }: { from: string; to: string }) {
  const { companyId, branchId } = useCompany();
  const list = useQuery({ queryKey: ["pump-customers", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string; gstin?: string | null }[] }>(`/c/${companyId}/sales/customers?pageSize=200`) });
  const [customerId, setCustomer] = useState("");
  const q = usePump<Statement>(`report/statement?customer=${customerId}&from=${from}&to=${to}`, !!customerId);
  const excel = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/pump/report/statement?customer=${customerId}&from=${from}&to=${to}&format=xlsx`, branchId),
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <Card className="overflow-x-auto p-3">
      <div className="mb-2 flex flex-wrap items-end gap-2">
        <h2 className="font-medium">Credit customer statement</h2>
        <Select aria-label="Statement customer" value={customerId} onChange={(e) => setCustomer(e.target.value)}>
          <option value="">Choose a customer</option>
          {(list.data?.items ?? []).map((c) => <option key={c.id} value={c.id}>{c.code} · {c.name}</option>)}
        </Select>
        {customerId && <Button size="sm" variant="outline" className="print:hidden" loading={excel.isPending} onClick={() => excel.mutate()}>Excel</Button>}
        {customerId && <Button size="sm" variant="outline" className="print:hidden" onClick={() => window.print()}>Print</Button>}
        <div className="w-full"><RecoveryNotice data={[q.data]} /></div>
      </div>
      {customerId && (
        <Loaded query={q}>
          {(d) => d.rows.length === 0 ? <p className="text-sm text-muted-foreground">No credit slip in these dates.</p> : (
            <>
              <p className="mb-2 text-sm">{d.customer}{d.gstin ? ` · GSTIN ${d.gstin}` : ""}</p>
              <Table>
                <THead><tr><TH>Day</TH><TH>Slip</TH><TH>Vehicle</TH><TH>Product</TH><TH>Litres</TH><TH>Rate</TH><TH>Amount</TH><TH>Invoice</TH><TH>Due</TH></tr></THead>
                <tbody>
                  {d.rows.map((r) => (
                    <TR key={r.slipNo + r.day} data-statement={r.slipNo}>
                      <TD>{r.day.split("-").reverse().join("/")}</TD><TD>{r.slipNo}</TD><TD>{r.vehicle}</TD><TD>{r.product}</TD><TD className="tabular-nums">{r.litres}</TD>
                      <TD className="tabular-nums">{r.rate}</TD><TD className="tabular-nums">₹{r.amount}</TD><TD>{r.invoiceNo ?? ""}</TD><TD className="tabular-nums">₹{r.due}</TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
              {d.products.map((p) => <div key={p.product} className="mt-1 text-sm">{p.product}: {p.litres} L · ₹{p.amount}</div>)}
              <div className="mt-1 text-sm font-medium">Total ₹{d.total} · still due ₹{d.due}</div>
            </>
          )}
        </Loaded>
      )}
    </Card>
  );
}

type Complaint = { id: string; receivedAt: string; kind: string; customer: string; contact: string | null; details: string; status: string; action: string | null; closedAt: string | null; closedBy: string | null };
const COMPLAINT_KINDS: [string, string][] = [["quality", "Fuel quality"], ["quantity", "Short delivery"], ["behaviour", "Staff behaviour"], ["facility", "Facilities"], ["billing", "Billing"], ["other", "Other"]];

// The complaint and suggestion register the oil companies' rules ask a retail outlet to keep.
function Complaints({ branch }: { branch: string }) {
  const { call, refresh } = usePumpCall();
  const q = usePump<Complaint[]>(`complaints?branch=${branch}`, !!branch);
  const blank = { kind: "quality", customer: "", contact: "", details: "" };
  const [f, setF] = useState(blank);
  const [closing, setClosing] = useState<{ id: string; action: string } | null>(null);
  const add = useMutation({
    mutationFn: () => call("complaints", "POST", { branchId: branch, ...f }),
    onSuccess: () => { toast.success("Complaint recorded."); setF(blank); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const close = useMutation({
    mutationFn: () => call(`complaints/${closing?.id}/close`, "POST", { action: closing?.action }),
    onSuccess: () => { toast.success("Complaint closed."); setClosing(null); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(add.error);
  return (
    <Card className="p-3">
      <h2 className="mb-1 font-medium">Complaint register</h2>
      <Loaded query={q}>
        {(rows) => rows.length === 0 ? <p className="text-sm text-muted-foreground">No complaint recorded.</p> : (
          <div className="space-y-1 text-sm">
            {rows.map((c) => (
              <div key={c.id} className="flex flex-wrap items-center gap-2" data-complaint={c.id}>
                <Badge tone={c.status === "open" ? "warning" : "success"}>{c.status === "open" ? "Open" : "Closed"}</Badge>
                {new Date(c.receivedAt).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false })} · {COMPLAINT_KINDS.find(([k]) => k === c.kind)?.[1]} · {c.customer}: {c.details}
                {c.action && <span className="text-muted-foreground">Action: {c.action}{c.closedBy ? ` (${c.closedBy})` : ""}</span>}
                {c.status === "open" && <Button size="sm" variant="ghost" onClick={() => setClosing({ id: c.id, action: "" })}>Close</Button>}
              </div>
            ))}
          </div>
        )}
      </Loaded>
      {closing && (
        <div className="mt-2 flex flex-wrap items-end gap-2">
          <Field label="Action taken" htmlFor="cm-action"><Input id="cm-action" value={closing.action} onChange={(e) => setClosing({ ...closing, action: e.target.value })} /></Field>
          <Button size="sm" loading={close.isPending} disabled={!closing.action.trim()} onClick={() => close.mutate()}>Close complaint</Button>
        </div>
      )}
      <div className="mt-2 flex flex-wrap items-end gap-2">
        <Field label="About" htmlFor="cm-kind" error={fe.kind}>
          <Select id="cm-kind" value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })}>{COMPLAINT_KINDS.map(([k, n]) => <option key={k} value={k}>{n}</option>)}</Select>
        </Field>
        <Field label="Customer" htmlFor="cm-cust" error={fe.customer}><Input id="cm-cust" value={f.customer} onChange={(e) => setF({ ...f, customer: e.target.value })} /></Field>
        <Field label="Contact" htmlFor="cm-contact" error={fe.contact}><Input id="cm-contact" value={f.contact} onChange={(e) => setF({ ...f, contact: e.target.value })} /></Field>
        <Field label="Complaint" htmlFor="cm-details" error={fe.details}><Input id="cm-details" value={f.details} onChange={(e) => setF({ ...f, details: e.target.value })} /></Field>
        <Button size="sm" loading={add.isPending} disabled={!f.customer.trim() || !f.details.trim()} onClick={() => add.mutate()}>Record</Button>
      </div>
    </Card>
  );
}

/** Shift header (Shift Update): the day's header, read-only, and the shift's supervisor and times. */
function ShiftHeaderCard({ shift, onSaved, onSaving, onDirty }: { shift: Shift; onSaved?: (from: number, to: number) => void; onSaving?: (saving: boolean) => void; onDirty?: (dirty: boolean) => void }) {
  const h = shift.header!;
  const { perms } = useCompany();
  const staff = usePump<{ staff: { id: string; code: string; name: string }[] }>(`staff?branch=${shift.branchId}&day=${h.day}`, true);
  const { call, refresh } = usePumpCall();
  const clock = (v: string | null) => (v ? new Intl.DateTimeFormat("en-GB", { timeZone: "Asia/Kolkata", hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" }).format(new Date(v)) : "");
  const stamp = (v: string | null) => (v ? new Intl.DateTimeFormat("en-GB", { timeZone: "Asia/Kolkata", day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" }).format(new Date(v)) : "");
  const saved = { supervisorId: h.supervisorId ?? "", startTime: clock(h.startAt), endTime: clock(h.endAt) };
  const savedText = JSON.stringify(saved);
  // The values and the version this form was read at (FPR-10): it follows the newest saved shift
  // only while it holds no unsaved change; with one, it keeps its values and its version, and the
  // server refuses the save if someone saved meanwhile.
  const [loaded, setLoaded] = useState({ text: savedText, version: shift.version });
  const [f, setF] = useState(saved);
  const headerDirty = JSON.stringify(f) !== loaded.text;
  const save = useMutation({
    mutationFn: (x: { values: typeof f; version: number }) => call<{ version: number }>(`shifts/${shift.id}/header`, "PUT", { ...x.values, version: x.version }),
    // Only the version the server answered for this save is adopted.
    onSuccess: (r, x) => { toast.success("Shift header saved."); setLoaded({ text: JSON.stringify(x.values), version: r.version }); onSaved?.(x.version, r.version); refresh(); },
    onError: () => refresh(),
  });
  if (!headerDirty && !save.isPending && (savedText !== loaded.text || shift.version !== loaded.version)) { setF(saved); setLoaded({ text: savedText, version: shift.version }); }
  const headerStale = headerDirty && shift.version !== loaded.version;
  useEffect(() => { onDirty?.(headerDirty); }, [headerDirty, onDirty]);
  useEffect(() => { onSaving?.(save.isPending); }, [save.isPending, onSaving]);
  const fe = fieldErrors(save.error);
  // Server-authoritative: Shift Details edit while the shift is Open or in Correction (shiftrec.go).
  const edit = (shift.status === "open" || shift.status === "correction") && can(perms, "pump.shift", "EDIT");
  const ro = (label: string, value: string) => <div><div className="text-xs text-muted-foreground">{label}</div><div className="font-medium">{value || "—"}</div></div>;
  return (
    <Card className="space-y-3 p-3" data-shift-header>
      <h2 className="font-medium">Shift Details</h2>
      <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-6">
        {ro("Shift Sale Reference Number", h.ref ?? "")}{ro("EOD Number", h.eodNo ? String(h.eodNo) : "")}{ro("EOD Date", h.day.split("-").reverse().join("/"))}
        {ro("Day Manager Incharge", h.manager ?? "")}{ro("EOD Start Time", stamp(h.dayStart))}{ro("EOD End Time", stamp(h.dayEnd))}
        {ro("Shift Sequence", `${h.sequence}${h.shiftsPlanned ? ` of ${h.shiftsPlanned}` : ""}`)}{ro("Shift Number", String(shift.no))}
        {h.rates.map((r) => <div key={r.itemId}>{ro(`${r.item} Rate`, r.rate)}</div>)}
      </div>
      <div className="grid gap-3 sm:grid-cols-3">
        <Field label="Shift Supervisor Incharge" htmlFor="sh-sup" error={fe.supervisorId}>
          <Select id="sh-sup" value={f.supervisorId} disabled={!edit} onChange={(e) => setF({ ...f, supervisorId: e.target.value })}>
            <option value="">Choose…</option>
            {(staff.data?.staff ?? []).map((s) => <option key={s.id} value={s.id}>{s.name} ({s.code})</option>)}
          </Select>
        </Field>
        <Field label="Shift Start Time" htmlFor="sh-start" error={fe.startTime}><Input id="sh-start" type="time" step={1} value={f.startTime} disabled={!edit} onChange={(e) => setF({ ...f, startTime: e.target.value })} /></Field>
        <Field label="Shift End Time" htmlFor="sh-end" error={fe.endTime}><Input id="sh-end" type="time" step={1} value={f.endTime} disabled={!edit} onChange={(e) => setF({ ...f, endTime: e.target.value })} /></Field>
      </div>
      {save.error && !Object.keys(fe).length && <Alert tone="error" title="Not saved">{errorMessage(save.error)}</Alert>}
      {headerStale && <p className="text-xs text-destructive" data-header-stale="">Someone saved this shift after you changed Shift Details here. Your values are kept; saving them is refused until you open the shift again.</p>}
      {edit && <div className="flex gap-2"><Button size="sm" variant="outline" loading={save.isPending} onClick={() => save.mutate({ values: f, version: loaded.version })}>Save shift details</Button>
        {headerDirty && <Button size="sm" variant="ghost" onClick={() => setF(JSON.parse(loaded.text))}>Cancel</Button>}</div>}
    </Card>
  );
}

type Mop = { id: string; name: string; kind: string; accountId: string | null; account: string | null; active: boolean; source?: string | null; receipt?: boolean; payment?: boolean; class?: string };
type MopSummary = { lines: { particular: string; kind: string; amount: string }[]; grandTotal: string; nozzleSale: string; counterSales: string; difference: string; dsmShortage: string; expenses: string; companyDifference?: string };
type FleetLine = { id?: string; kind: string; cardId: string | null; cardNo: string | null; cardName: string | null; cardVerified?: boolean | null; particular: string | null; category?: string | null; partyId?: string | null;
  mopId?: string | null; mop?: string | null; vehicle: string | null; itemId: string | null; item: string | null; rateType?: string | null;
  litres: string | null; rate: string | null; amount: string; challanNo: string | null; mode: string | null; remarks: string | null; receiptNo: string | null;
  source?: number | null; linked?: string; remaining?: string; linkedLitres?: string; remainingLitres?: string; confirmed?: boolean;
  tds?: string; expectedCredit?: string; confirmedCredit?: string; pendingCredit?: string; netLoadingStatus?: string };
type FleetRow = RateRow & { id?: string; kind: string; cardId: string; cardNo: string; cardName: string; particular: string; category: string; partyId: string; mopId: string; source: number | null;
  vehicle: string; itemId: string; challanNo: string; mode: string; remarks: string };
type FleetCard = { id: string; cardNo: string; cardName: string; own: boolean; customerId: string | null; customer: string | null; active: boolean; verified?: boolean };

/**
 * Fleet Sale Customer, Fleet Sale Own Party, Apna Card Reconcile, Cash Loading and Net Loading. A
 * customer's card is chosen or typed (number and printed name: a new one waits for a check in Fleet
 * cards); an own card must be in the master. Apna Card Reconcile and Net Loading name the line they
 * belong to, and show what is accounted for and what remains.
 */
function FleetLinesCard({ shift, open, items, rows, onChange, errors }: { shift: Shift; open: boolean; items: [string, string][]; rows: FleetRow[]; onChange: (r: FleetRow[]) => void; errors: string[] }) {
  const cards = usePump<{ cards: FleetCard[] }>(`fleet-cards?branch=${shift.branchId}`, true);
  const receiptModes = usePump<{ options: { id: string; name: string }[] }>(`people?branch=${shift.branchId}&category=mode&use=receipt`, open);
  const all = cards.data?.cards ?? [];
  const pick = (own: boolean, current: string) => all.filter((c) => c.own === own && (c.active || c.id === current));
  const part = (kind: string) => rows.map((r, i) => [r, i] as const).filter(([r]) => r.kind === kind);
  const set = (i: number, r: FleetRow) => onChange(rows.map((x, j) => (j === i ? r : x)));
  const blank = (kind: string): FleetRow => ({ kind, cardId: "", cardNo: "", cardName: "", particular: "", category: "", partyId: "", mopId: "", source: null, vehicle: "", itemId: items[0]?.[0] ?? "",
    rateType: "day", litres: "", rate: "", amount: "", basis: "litres", challanNo: "", mode: kind === "loading" ? "cash" : "", remarks: "" });
  const total = (kind: string) => part(kind).reduce((a, [r]) => a + (Number(r.amount) || 0), 0);
  const label = (r: FleetRow) => (r.cardId ? all.find((c) => c.id === r.cardId)?.cardNo : r.cardNo) || "card";
  const sources = (kind: string) => rows.map((r, i) => [r, i] as const).filter(([r]) => r.kind === kind);
  // The saved line a row stands for, by its id (a row added since the last save has none).
  const saved = (i: number) => (rows[i]?.id ? (shift.fleetLines ?? []).find((l) => l.id === rows[i].id) : undefined);
  const linked = (src: number, kind: string) => rows.filter((r) => r.kind === kind && r.source === src).reduce((a, r) => a + (Number(r.amount) || 0), 0);
  const linkedLitres = (src: number) => rows.filter((r) => r.kind === "reconcile" && r.source === src).reduce((a, r) => a + (Number(r.litres) || 0), 0);
  const section = (kind: string, title: string) => (
    <Card className="space-y-2 p-3" data-fleet={kind}>
      <h2 className="font-medium">{title}</h2>
      {part(kind).length === 0 && <p className="text-sm text-muted-foreground">None.</p>}
      {part(kind).map(([r, i]) => (
        <fieldset key={i} disabled={!open} className="flex flex-wrap items-center gap-2">
          {(kind === "fleet" || kind === "loading") && (<>
            <Select aria-label={`${title} card`} value={r.cardId} onChange={(e) => set(i, { ...r, cardId: e.target.value })}>
              <option value="">Type a card…</option>
              {pick(false, r.cardId).map((c) => <option key={c.id} value={c.id}>{c.cardNo} · {c.cardName}{c.verified === false ? " (to check)" : ""}</option>)}
            </Select>
            {!r.cardId && <>
              <Input aria-label={`${title} card number`} placeholder="Card No." maxLength={20} className="w-36" value={r.cardNo} onChange={(e) => set(i, { ...r, cardNo: e.target.value.toUpperCase() })} />
              <Input aria-label={`${title} card name`} placeholder="Name on card" maxLength={50} className="w-44" value={r.cardName} onChange={(e) => set(i, { ...r, cardName: e.target.value })} />
            </>}
          </>)}
          {kind === "own" && (
            <Select aria-label={`${title} card`} value={r.cardId} onChange={(e) => set(i, { ...r, cardId: e.target.value })}>
              <option value="">Own card…</option>
              {pick(true, r.cardId).map((c) => <option key={c.id} value={c.id}>{c.cardNo} · {c.cardName}</option>)}
            </Select>
          )}
          {(kind === "reconcile" || kind === "netload") && (
            <Select aria-label={`${title} source`} value={r.source === null ? "" : String(r.source)} onChange={(e) => {
              const src = e.target.value === "" ? null : Number(e.target.value);
              set(i, { ...r, source: src, itemId: src !== null && kind === "reconcile" ? rows[src]?.itemId ?? r.itemId : r.itemId });
            }}>
              <option value="">{kind === "reconcile" ? "Own Party draw…" : "Fleet sale…"}</option>
              {sources(kind === "reconcile" ? "own" : "fleet").map(([x, j]) => <option key={j} value={j}>{label(x)} · ₹{x.amount || "0"}{x.challanNo ? ` · ${x.challanNo}` : ""}</option>)}
            </Select>
          )}
          {kind === "reconcile" && (
            <PersonPick label="Reconcile" branch={shift.branchId} day={shift.header?.day} categories={["customer", "manager", "supervisor", "dsm", "driver", "employee", "mode"]}
              category={r.category} partyId={r.partyId} onChange={(cat, id, name) => set(i, { ...r, category: cat, partyId: id, particular: name })} />
          )}
          {(kind === "fleet" || kind === "own" || kind === "reconcile") && (<>
            {<Input aria-label={`${title} vehicle`} placeholder="Vehicle No." maxLength={15} className="w-32" value={r.vehicle} onChange={(e) => set(i, { ...r, vehicle: e.target.value.toUpperCase() })} />}
            <Select aria-label={`${title} product`} value={r.itemId} onChange={(e) => set(i, { ...r, itemId: e.target.value })}>{items.map(([id, n]) => <option key={id} value={id}>{n}</option>)}</Select>
            <RateQtyFields label={title} dayRate={dayRateOf(shift, r.itemId)} disabled={!open} row={r} onChange={(x) => set(i, { ...r, ...x })} />
            {<Input aria-label={`${title} challan`} placeholder="Challan No." maxLength={50} className="w-28" value={r.challanNo} onChange={(e) => set(i, { ...r, challanNo: e.target.value })} />}
          </>)}
          {(kind === "loading" || kind === "netload") && (<>
            <Input aria-label={`${title} amount`} placeholder="Amount" inputMode="decimal" className="w-28" value={r.amount} onChange={(e) => set(i, { ...r, amount: e.target.value })} />
            <Select aria-label={`${title} transaction mode`} value={r.mopId} onChange={(e) => set(i, { ...r, mopId: e.target.value })}>
              <option value="">{kind === "loading" ? "By mode below…" : "Transaction Mode…"}</option>
              {(receiptModes.data?.options ?? []).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
            </Select>
            {kind === "loading" && !r.mopId && (
              <Select aria-label={`${title} mode`} value={r.mode} onChange={(e) => set(i, { ...r, mode: e.target.value })}>
                <option value="cash">Cash</option><option value="upi">PhonePe / UPI</option><option value="card">Card</option><option value="cheque">Cheque</option><option value="transfer">Bank transfer</option>
              </Select>
            )}
          </>)}
          <Input aria-label={`${title} remarks`} placeholder="Remarks" maxLength={250} value={r.remarks} onChange={(e) => set(i, { ...r, remarks: e.target.value })} />
          {kind === "own" && (() => {
            // Reconciled only when both the money and the litres are (within 0.005 L).
            const money = Math.abs((Number(r.amount) || 0) - linked(i, "reconcile")) < 0.005;
            const litres = Math.abs((Number(r.litres) || 0) - linkedLitres(i)) <= 0.005;
            return <Badge tone={money && litres ? "success" : "warning"}>Reconciled ₹{linked(i, "reconcile").toFixed(2)} of ₹{(Number(r.amount) || 0).toFixed(2)}, {linkedLitres(i).toFixed(3)} L of {(Number(r.litres) || 0).toFixed(3)} L</Badge>;
          })()}
          {kind === "fleet" && saved(i)?.netLoadingStatus && (
            <Badge tone={saved(i)?.netLoadingStatus === "confirmed" ? "success" : saved(i)?.netLoadingStatus === "pending" ? "neutral" : "warning"} data-net-loading={saved(i)?.netLoadingStatus}>
              Net Loading {saved(i)?.netLoadingStatus}: gross ₹{saved(i)?.amount}, TDS ₹{saved(i)?.tds}, credit expected ₹{saved(i)?.expectedCredit}, confirmed ₹{saved(i)?.confirmedCredit}, pending ₹{saved(i)?.pendingCredit}. Settlement is posted separately.
            </Badge>
          )}
          {saved(i)?.cardVerified === false && <Badge tone="warning">New card, to check in Fleet cards</Badge>}
          {saved(i)?.receiptNo && <Badge tone="success">Receipt {saved(i)?.receiptNo}</Badge>}
          {open && <Button variant="ghost" size="sm" onClick={() => onChange(rows.filter((_, j) => j !== i).map((x) => ({ ...x, source: x.source === null ? null : x.source === i ? null : x.source > i ? x.source - 1 : x.source })))}>Remove</Button>}
        </fieldset>
      ))}
      {open && <Button variant="ghost" size="sm" onClick={() => onChange([...rows, blank(kind)])}>Add line</Button>}
      <p className="text-sm text-muted-foreground">Total ₹{total(kind).toFixed(2)}</p>
    </Card>
  );
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      {section("fleet", "Fleet Sale Customer")}
      {section("own", "Fleet Sale Own Party")}
      {section("reconcile", "Apna Card Reconcile")}
      {section("loading", "Cash Loading")}
      <div className="lg:col-span-2" data-net-loading>{section("netload", "Net Loading")}</div>
      {errors.length > 0 && <div className="lg:col-span-2">{errors.map((e) => <p key={e} className="text-sm text-destructive">{e}</p>)}</div>}
    </div>
  );
}

/** Fleet cards of a branch: customers' and the business's own. */
export function FleetCardsView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useAllowed("pump.shift");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const q = usePump<{ cards: FleetCard[]; ownCardAccountId: string | null; assetAccounts?: { id: string; name: string }[] }>(`fleet-cards?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = usePumpCall();
  const [rows, setRows] = useState<FleetCard[] | null>(null);
  const [ownAcc, setOwnAcc] = useState<string | null>(null);
  const list = rows ?? q.data?.cards ?? [];
  const acc = ownAcc ?? q.data?.ownCardAccountId ?? "";
  const save = useMutation({ mutationFn: () => call(`fleet-cards?branch=${branch}`, "PUT", { ownCardAccountId: acc, cards: list.map((c) => ({ id: c.id, cardNo: c.cardNo, cardName: c.cardName, own: c.own, customerId: c.customerId ?? "", active: c.active })) }),
    onSuccess: () => { toast.success("Fleet cards saved."); setRows(null); setOwnAcc(null); refresh(); } });
  const fe = fieldErrors(save.error);
  const edit = can(perms, "pump.setup", "EDIT");
  if (!allowed) return <NoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Fleet cards" description="The oil company's fleet cards seen at this pump: a fleet customer's, or your own (Own Party). Own card draws spend the money kept in the account below." />
      <BranchPick value={branch} onChange={(b) => { setBranch(b); setRows(null); setOwnAcc(null); }} />
      <Card className="space-y-2 p-3">
        <Field label="Money on own cards is kept in" htmlFor="fc-own" error={fe.ownCardAccountId}>
          <Select id="fc-own" disabled={!edit} value={acc} onChange={(e) => setOwnAcc(e.target.value)}>
            <option value="">Choose an asset account…</option>
            {(q.data?.assetAccounts ?? []).map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
          </Select>
        </Field>
        {list.length === 0 && <p className="text-sm text-muted-foreground">No card yet.</p>}
        {list.map((c, i) => (
          <fieldset key={c.id || i} disabled={!edit} className="flex flex-wrap items-center gap-2" data-card={c.cardNo}>
            <Input aria-label="Card number" className="w-40" value={c.cardNo} onChange={(e) => setRows(list.map((x, j) => (j === i ? { ...x, cardNo: e.target.value } : x)))} />
            <Input aria-label="Card name" className="w-56" value={c.cardName} onChange={(e) => setRows(list.map((x, j) => (j === i ? { ...x, cardName: e.target.value } : x)))} />
            <label className="flex items-center gap-1 text-sm"><input type="checkbox" checked={c.own} onChange={(e) => setRows(list.map((x, j) => (j === i ? { ...x, own: e.target.checked } : x)))} /> Own card</label>
            <label className="flex items-center gap-1 text-sm"><input type="checkbox" checked={c.active} onChange={(e) => setRows(list.map((x, j) => (j === i ? { ...x, active: e.target.checked } : x)))} /> Active</label>
            {c.customer && <Badge tone="neutral">{c.customer}</Badge>}
            {c.verified === false && <Badge tone="warning">Typed on a shift: check and save to confirm</Badge>}
            {fe[`cards.${i}`] && <span className="text-sm text-destructive">{fe[`cards.${i}`]}</span>}
          </fieldset>
        ))}
        {edit && <div className="flex gap-2">
          <Button variant="ghost" size="sm" onClick={() => setRows([...list, { id: "", cardNo: "", cardName: "", own: false, customerId: null, customer: null, active: true }])}>Add card</Button>
          <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save</Button>
        </div>}
      </Card>
    </div>
  );
}

/** Sales MOP: how the nozzle sale was received, mode by mode, against the nozzle sale. */
function SalesMopCard({ shift }: { shift: Shift }) {
  const q = usePump<MopSummary>(`shifts/${shift.id}/mop`, true);
  const d = q.data;
  if (!d) return null;
  return (
    <Card className="overflow-x-auto p-3" data-sales-mop>
      <h2 className="mb-2 font-medium">Sales MOP</h2>
      <Table>
        <THead><tr><TH>S. No.</TH><TH>Particular</TH><TH className="text-right">Amount ₹</TH></tr></THead>
        <tbody>
          {d.lines.map((l, i) => <TR key={`${l.particular}-${i}`}><TD>{i + 1}</TD><TD>{l.particular}</TD><TD className="text-right tabular-nums">{l.amount}</TD></TR>)}
        </tbody>
        <tfoot>
          <tr className="border-t font-semibold"><td className="p-2" colSpan={2}>Grand Total</td><td className="p-2 text-right tabular-nums">{d.grandTotal}</td></tr>
          <tr><td className="p-2" colSpan={2}>Nozzle sale{d.counterSales !== "0.00" ? " and counter sales" : ""}</td><td className="p-2 text-right tabular-nums">{(Number(d.nozzleSale) + Number(d.counterSales)).toFixed(2)}</td></tr>
          <tr className={d.difference !== "0.00" ? "text-amber-600" : ""}><td className="p-2" colSpan={2}>Difference</td><td className="p-2 text-right tabular-nums">{d.difference}</td></tr>
        </tfoot>
      </Table>
      {d.companyDifference && d.companyDifference !== "0.00" && <p className="mt-2 text-sm text-amber-600">Amount As Per Company differs from the litres at the rate by ₹{d.companyDifference}: put it as Rounding Off or Reliance System Invoice Difference.</p>}
      {(d.dsmShortage !== "0.00" || d.expenses !== "0.00") && <p className="mt-2 text-xs text-muted-foreground">Paid out of the cash besides: DSM shortage ₹{d.dsmShortage}, pump expenses ₹{d.expenses}.</p>}
    </Card>
  );
}

type MopRow = { id: string; name: string; kind: string; accountId: string; active: boolean; source: string; receipt: boolean; payment: boolean };
const MOP_KINDS: [string, string][] = [["cash", "Cash"], ["upi", "UPI (PhonePe, Paytm)"], ["card", "Card"], ["fleet", "Fleet card"], ["account", "Cash or bank ledger"],
  ["adjustment", "Adjustment (to income or expense)"], ["allocation", "Allocation (from its own screen)"]];
const MOP_SOURCES: [string, string][] = [["credit", "Credit Customer"], ["fleet_customer", "Fleet Sale Customer"], ["fleet_own", "Fleet Sale Own Party"], ["shortage", "DSM Shortage"],
  ["expense", "Shift Expenses"], ["payable", "Payment Made"], ["cash_loading", "Cash Loading"]];

/**
 * The branch's transaction modes (Sales By MOP master): tenders money is received by, adjustment
 * modes that post a difference to an income or expense account, and allocation modes whose amount
 * comes from their own screen. Each says whether it may take a receipt or make a payment.
 */
export function MopsView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useAllowed("pump.shift");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const q = usePump<{ mops: Mop[] }>(`mops?branch=${branch}`, allowed && !!branch);
  const setup = usePump<Setup>(`setup?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = usePumpCall();
  const [rows, setRows] = useState<MopRow[] | null>(null);
  const list = rows ?? (q.data?.mops ?? []).map((m) => ({ id: m.id, name: m.name, kind: m.kind, accountId: m.accountId ?? "", active: m.active, source: m.source ?? "", receipt: m.receipt ?? true, payment: m.payment ?? false }));
  const save = useMutation({ mutationFn: () => call(`mops?branch=${branch}`, "PUT", { mops: list.filter((m) => m.active || m.id).map((m) => ({ ...m })) }),
    onSuccess: () => { toast.success("Transaction modes saved."); setRows(null); refresh(); } });
  const standard = useMutation({ mutationFn: () => call<{ added: number }>(`mops/standard?branch=${branch}`, "POST"),
    onSuccess: (r) => { toast.success(`${r.added} standard transaction mode(s) added. Give each adjustment mode its account.`); setRows(null); refresh(); }, onError: (e) => toast.error(errorMessage(e)) });
  const fe = fieldErrors(save.error);
  const edit = can(perms, "pump.setup", "EDIT");
  if (!allowed) return <NoAccess />;
  const set = (i: number, x: Partial<MopRow>) => setRows(list.map((y, j) => (j === i ? { ...y, ...x } : y)));
  const plAccounts = [...(setup.data?.incomeAccounts ?? []), ...(setup.data?.expenseAccounts ?? [])];
  return (
    <div className="space-y-4">
      <PageHeader title="Transaction modes (Sales By MOP)" description="Tenders are received into the branch's setup account unless they name one; an adjustment mode (Rounding Off, Meter Variance, Reliance System Invoice Difference) posts to the income or expense account it names; an allocation mode (Credit Sales Party, Fleet Sale, DSM Shortage, Pump Expenses) is filled from its own screen." />
      <BranchPick value={branch} onChange={(b) => { setBranch(b); setRows(null); }} />
      <Card className="space-y-2 p-3">
        {list.length === 0 && <p className="text-sm text-muted-foreground">No transaction mode yet: tenders use cash, UPI, card and fleet card.</p>}
        {list.map((m, i) => (
          <fieldset key={m.id || i} disabled={!edit} className="flex flex-wrap items-center gap-2" data-mop={m.name}>
            <Input aria-label="MOP name" className="w-56" value={m.name} onChange={(e) => set(i, { name: e.target.value })} />
            <Select aria-label="MOP kind" value={m.kind} onChange={(e) => set(i, { kind: e.target.value, accountId: "", source: "" })}>
              {MOP_KINDS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
            </Select>
            {m.kind === "allocation" ? (
              <Select aria-label="MOP source" value={m.source} onChange={(e) => set(i, { source: e.target.value })}>
                <option value="">Filled from…</option>
                {MOP_SOURCES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
              </Select>
            ) : (
              <Select aria-label="MOP account" value={m.accountId} onChange={(e) => set(i, { accountId: e.target.value })}>
                <option value="">{m.kind === "account" ? "Choose the ledger…" : m.kind === "adjustment" ? "Income or expense account…" : "Branch setup account"}</option>
                {(m.kind === "adjustment" ? plAccounts : setup.data?.tenderAccounts ?? []).map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
              </Select>
            )}
            {m.kind !== "allocation" && m.kind !== "adjustment" && <>
              <label className="flex items-center gap-1 text-sm"><input type="checkbox" checked={m.receipt} onChange={(e) => set(i, { receipt: e.target.checked })} /> Receipts</label>
              <label className="flex items-center gap-1 text-sm"><input type="checkbox" checked={m.payment} onChange={(e) => set(i, { payment: e.target.checked })} /> Payments</label>
            </>}
            <label className="flex items-center gap-1 text-sm"><input type="checkbox" checked={m.active} onChange={(e) => set(i, { active: e.target.checked })} /> Active</label>
            {fe[`mops.${i}`] && <span className="text-sm text-destructive">{fe[`mops.${i}`]}</span>}
          </fieldset>
        ))}
        {edit && <div className="flex flex-wrap gap-2">
          <Button variant="ghost" size="sm" onClick={() => setRows([...list, { id: "", name: "", kind: "cash", accountId: "", active: true, source: "", receipt: true, payment: false }])}>Add mode</Button>
          <Button variant="outline" size="sm" loading={standard.isPending} onClick={() => standard.mutate()}>Add the standard list</Button>
          <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save</Button>
        </div>}
      </Card>
    </div>
  );
}

type Recon = { nozzleSale: string; cashLoading: string; duesReceipt: string; collectionTotal: string; paymentMade: string; grandTotal: string;
  overview: { title: string; total: string; rows: { particular: string; detail: string; amount: string }[] }[] };
type ReconFull = Recon & { state?: string; correctionRound?: number; status?: string; version?: number; recovery?: { cause: string; message: string; reasons?: string[] } | null;
  products?: { Item: string; Litres: string; Amount: string; CompanyAmount: string; Difference: string }[];
  nozzles?: { Nozzle: string; Item: string; Dispensed: string; Testing: string; NetSale: string; Amount: string; CompanyAmount: string | null; Difference: string | null }[];
  companyAmount?: string; companyDifference?: string; cashCollected?: string; nonCash?: string; expectedCash?: string; countedCash?: string | null;
  problems?: string[]; canClose?: boolean; vouchers?: { receipts: string[]; invoices: string[]; journals: string[] } };

/**
 * Shift Final Reconciliation: read only. The four totals and the Sales Overview group by group, the
 * product and nozzle totals, cash against non-cash, the oil company's figure against the calculated
 * one, what still stops the close, the vouchers posted, and the close itself when nothing stops it.
 */
function ShiftReconciliationCard({ shift, close }: { shift: Shift; close: CloseAction }) {
  const q = usePump<ReconFull>(`shifts/${shift.id}/reconciliation`, true);
  const [openGroup, setOpenGroup] = useState<string | null>(null);
  const d = q.data;
  if (!d) return null;
  const cell = (label: string, value: string | null | undefined, strong = false) => <div><div className="text-xs text-muted-foreground">{label}</div><div className={`tabular-nums ${strong ? "font-semibold" : "font-medium"}`}>₹{value ?? "—"}</div></div>;
  return (
    <Card className="space-y-3 p-3" data-reconciliation>
      <div className="flex flex-wrap items-center gap-2"><h2 className="font-medium">Shift Final Reconciliation</h2>
        {d.state && <Badge tone={STATE_TONE[d.state] ?? "neutral"}>{d.state}{d.correctionRound ? `, round ${d.correctionRound}` : ""}</Badge>}
        {d.problems && (d.problems.length === 0 ? <Badge tone="success">Reconciled</Badge> : <Badge tone="danger">{d.problems.length} to settle</Badge>)}</div>
      <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-6">
        {cell("Total Nozzle Sale", d.nozzleSale)}{cell("Total Cash Loading", d.cashLoading)}{cell("Total Dues Receipt", d.duesReceipt)}
        {cell("Collection Total", d.collectionTotal, true)}{cell("Total Payment Made", d.paymentMade)}{cell("Grand Shift Total", d.grandTotal, true)}
      </div>
      <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-6">
        {cell("Cash into the drawer", d.cashCollected)}{cell("Settled other than cash", d.nonCash)}{cell("Expected cash", d.expectedCash)}{cell("Counted cash", d.countedCash)}
        {cell("Amount as per company", d.companyAmount)}{cell("Calculated less company", d.companyDifference)}
      </div>
      {(d.products ?? []).length > 0 && (
        <Table>
          <THead><tr><TH>Product</TH><TH className="text-right">Net litres</TH><TH className="text-right">Amount ₹</TH><TH className="text-right">As per company ₹</TH><TH className="text-right">Difference ₹</TH></tr></THead>
          <tbody>{(d.products ?? []).map((p) => <TR key={p.Item} data-product={p.Item}><TD>{p.Item}</TD><TD className="text-right tabular-nums">{p.Litres}</TD><TD className="text-right tabular-nums">{p.Amount}</TD>
            <TD className="text-right tabular-nums">{p.CompanyAmount}</TD><TD className="text-right tabular-nums">{p.Difference}</TD></TR>)}</tbody>
        </Table>
      )}
      {(d.nozzles ?? []).length > 0 && (
        <details className="text-sm"><summary className="cursor-pointer">Nozzle totals</summary>
          <Table>
            <THead><tr><TH>Nozzle</TH><TH>Product</TH><TH className="text-right">Dispensed</TH><TH className="text-right">Test</TH><TH className="text-right">Net</TH><TH className="text-right">Amount ₹</TH><TH className="text-right">Company ₹</TH></tr></THead>
            <tbody>{(d.nozzles ?? []).map((n) => <TR key={n.Nozzle}><TD className="font-mono">{n.Nozzle}</TD><TD>{n.Item}</TD><TD className="text-right tabular-nums">{n.Dispensed}</TD>
              <TD className="text-right tabular-nums">{n.Testing}</TD><TD className="text-right tabular-nums">{n.NetSale}</TD><TD className="text-right tabular-nums">{n.Amount}</TD><TD className="text-right tabular-nums">{n.CompanyAmount ?? n.Amount}</TD></TR>)}</tbody>
          </Table>
        </details>
      )}
      <h3 className="text-sm font-medium">Sales Overview</h3>
      <Table>
        <THead><tr><TH>Group</TH><TH className="text-right">Total ₹</TH><TH /></tr></THead>
        <tbody>
          {(d.overview ?? []).map((g) => (<Fragment key={g.title}>
            <TR><TD>{g.title}</TD><TD className="text-right tabular-nums">{g.total}</TD>
              <TD>{g.rows.length > 0 && <Button size="sm" variant="ghost" className="print:hidden" onClick={() => setOpenGroup(openGroup === g.title ? null : g.title)}>{openGroup === g.title ? "Hide" : `View ${g.rows.length}`}</Button>}</TD></TR>
            {openGroup === g.title && g.rows.map((r, i) => <TR key={`${g.title}-${i}`} className="bg-muted/40"><TD className="pl-6 text-sm">{r.particular}</TD><TD className="text-right text-sm tabular-nums">{r.amount}</TD><TD className="text-xs text-muted-foreground">{r.detail}</TD></TR>)}
          </Fragment>))}
        </tbody>
      </Table>
      <p className="text-xs text-muted-foreground">The groups are shown side by side, not added into one figure: credit, fleet and own-card sales are parts of the nozzle sale, while receipts and payments are money besides it.</p>
      {d.vouchers && (d.vouchers.invoices.length + d.vouchers.receipts.length + d.vouchers.journals.length > 0) && (
        <div className="text-sm" data-vouchers><span className="font-medium">Vouchers posted: </span>
          {[...d.vouchers.invoices.map((v) => `Invoice ${v}`), ...d.vouchers.receipts.map((v) => `Receipt ${v}`), ...d.vouchers.journals.map((v) => `Journal ${v}`)].join(", ")}</div>
      )}
      {(d.problems ?? []).length > 0 && <Alert tone="info" title="Still to settle before the shift closes">{(d.problems ?? []).map((p) => <div key={p}>{p}</div>)}</Alert>}
      {d.recovery && <Alert tone="error" title="Recovery required" data-recon-recovery="">{d.recovery.message}</Alert>}
      {/* The same close as the header's (FPR-09): one permission, one set of checks, one request. */}
      <CloseButton className="print:hidden" action={close} />
      {close.shown && close.blocked && <span className="ml-2 text-xs text-muted-foreground print:hidden">{close.blocked}</span>}
      <Button variant="outline" className="print:hidden ml-2" onClick={() => window.print()}>Print or save as PDF</Button>
    </Card>
  );
}

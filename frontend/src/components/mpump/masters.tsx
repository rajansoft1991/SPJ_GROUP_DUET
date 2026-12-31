"use client";

import { useState } from "react";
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
import { MpBranchPick, MpNoAccess, ROLE_LABELS, UNIT_KIND_LABELS, useMp, useMpAllowed, useMpCall } from "./shared";

/**
 * Moving Pump masters (Rajan's prompt of 31 Dec 2026, stage 1): the branch's RO and products, its
 * tankers, storage tanks, metered points and logical units with each stock unit's own calibration
 * chart, its people by role and its rates. Nothing is fixed in the screen: the server checks each rule.
 */

export type Unit = { id: string; code: string; name: string; kind: string; vehicle: string | null; itemId: string | null; item: string | null; capacity: string | null;
  compartments: number | null; meterCode: string | null; active: boolean; chartPoints: number; stock: string };
type Setup = {
  branch: { configured: boolean; roCode: string | null; roName: string | null; maxShifts: number };
  products: { id: string; name: string; rate: string }[];
  units: Unit[];
  staffRoles: { employeeId: string; name: string; role: string }[];
  rates: { item: string; rate: string; from: string; by: string | null }[];
};

export function MpSetupView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useMpAllowed("mpump.setup");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const q = useMp<Setup>(`setup?branch=${branch}`, allowed && !!branch);
  if (!allowed) return <MpNoAccess />;
  const edit = can(perms, "mpump.setup", "EDIT");
  return (
    <div className="space-y-4">
      <PageHeader title="Moving Pump masters" description="Fuel On Call Delivery: the RO and its products, tankers and other units with their own calibration, staff by role, and rates. A business of its own, kept apart from the Fixed Pump." />
      <MpBranchPick value={branch} onChange={setBranch} />
      <Loaded query={q}>
        {(d) => (
          <div className="space-y-4">
            <BranchCard key={`b-${branch}`} branch={branch} setup={d} edit={edit} />
            {d.branch.configured && <UnitsCard branch={branch} setup={d} edit={edit || can(perms, "mpump.setup", "CREATE")} />}
            {d.branch.configured && <StaffCard key={`s-${branch}`} branch={branch} setup={d} edit={edit} />}
            {d.branch.configured && <RatesCard branch={branch} setup={d} edit={can(perms, "mpump.setup", "CREATE")} />}
          </div>
        )}
      </Loaded>
    </div>
  );
}

function BranchCard({ branch, setup, edit }: { branch: string; setup: Setup; edit: boolean }) {
  const { companyId } = useCompany();
  const { call, refresh } = useMpCall();
  const items = useQuery({ queryKey: ["mp-items", companyId], queryFn: () => api<{ items: { id: string; code: string; name: string; kind: string }[] }>(`/c/${companyId}/inventory/items`) });
  const [f, setF] = useState({ roCode: setup.branch.roCode ?? "", roName: setup.branch.roName ?? "", maxShifts: String(setup.branch.maxShifts), products: setup.products.map((p) => p.id) });
  const save = useMutation({ mutationFn: () => call(`branches/${branch}`, "PUT", { ...f, maxShifts: Number(f.maxShifts) }), onSuccess: () => { toast.success("Branch settings saved."); refresh(); } });
  const fe = fieldErrors(save.error);
  return (
    <Card className="space-y-3 p-3" id="branch" data-master="branch">
      <h2 className="font-medium">RO and products</h2>
      {save.error && formError(save.error, ["roCode", "roName", "maxShifts", "products"]) && <Alert tone="error" title="Not saved">{formError(save.error, ["roCode", "roName", "maxShifts", "products"])}</Alert>}
      <fieldset disabled={!edit} className="grid gap-3 sm:grid-cols-3">
        <Field label="RO Code & Location" htmlFor="mp-ro" error={fe.roCode}><Input id="mp-ro" value={f.roCode} onChange={(e) => setF({ ...f, roCode: e.target.value })} /></Field>
        <Field label="RO Name" htmlFor="mp-ron" error={fe.roName}><Input id="mp-ron" value={f.roName} onChange={(e) => setF({ ...f, roName: e.target.value })} /></Field>
        <Field label="Shifts a day" htmlFor="mp-shifts" error={fe.maxShifts}>
          <Select id="mp-shifts" value={f.maxShifts} onChange={(e) => setF({ ...f, maxShifts: e.target.value })}>
            {["1", "2", "3", "4", "5"].map((x) => <option key={x} value={x}>{x === "1" ? "1 (one full-day shift)" : x}</option>)}
          </Select>
        </Field>
      </fieldset>
      <div>
        <p className="mb-1 text-sm font-medium">Products sold {fe.products && <span className="text-destructive">{fe.products}</span>}</p>
        <div className="flex flex-wrap gap-3">
          {(items.data?.items ?? []).filter((i) => i.kind === "goods").map((i) => (
            <label key={i.id} className="flex items-center gap-1 text-sm">
              <input type="checkbox" disabled={!edit} checked={f.products.includes(i.id)} aria-label={`Product ${i.name}`}
                onChange={(e) => setF({ ...f, products: e.target.checked ? [...f.products, i.id] : f.products.filter((x) => x !== i.id) })} />
              {i.name}
            </label>
          ))}
        </div>
      </div>
      {edit && <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save branch settings</Button>}
    </Card>
  );
}

const emptyUnit = { code: "", name: "", kind: "tanker", vehicle: "", itemId: "", capacity: "", compartments: "", meterCode: "" };

function UnitsCard({ branch, setup, edit }: { branch: string; setup: Setup; edit: boolean }) {
  const { call, refresh } = useMpCall();
  const [u, setU] = useState(emptyUnit);
  const [chart, setChart] = useState<{ unit: Unit; text: string } | null>(null);
  const add = useMutation({
    mutationFn: () => call("units", "POST", { ...u, branchId: branch, compartments: u.compartments ? Number(u.compartments) : 0 }),
    onSuccess: () => { toast.success("Unit added."); setU(emptyUnit); refresh(); },
  });
  const saveChart = useMutation({
    mutationFn: () => call(`units/${chart?.unit.id}/chart`, "PUT", { points: (chart?.text ?? "").split("\n").map((l) => l.trim()).filter(Boolean).map((l) => {
      const [dipMm, litres] = l.split(/[\s,]+/);
      return { dipMm, litres };
    }) }),
    onSuccess: () => { toast.success("Chart saved."); setChart(null); refresh(); },
  });
  const fe = fieldErrors(add.error);
  const stock = u.kind === "tanker" || u.kind === "storage";
  return (
    <Card className="space-y-3 p-3" id="units" data-master="units">
      <h2 className="font-medium">Tankers and units</h2>
      <Table>
        <THead><tr><TH>Code</TH><TH>Name</TH><TH>Kind</TH><TH>Vehicle No.</TH><TH>Product</TH><TH>Capacity (L)</TH><TH>Meter</TH><TH>Chart</TH><TH>Stock (L)</TH><TH /></tr></THead>
        <tbody>
          {setup.units.map((x) => (
            <TR key={x.id} data-unit={x.code}>
              <TD><code>{x.code}</code> {!x.active && <Badge tone="outline">Off</Badge>}</TD><TD>{x.name}</TD><TD>{UNIT_KIND_LABELS[x.kind]}</TD><TD>{x.vehicle}</TD><TD>{x.item}</TD>
              <TD className="text-right tabular-nums">{x.capacity}{x.compartments ? ` (${x.compartments} comp.)` : ""}</TD><TD>{x.meterCode}</TD>
              <TD>{x.kind === "tanker" || x.kind === "storage" ? (x.chartPoints ? `${x.chartPoints} points` : <Badge tone="warning">None</Badge>) : ""}</TD>
              <TD className="text-right tabular-nums">{x.kind === "tanker" || x.kind === "storage" ? x.stock : ""}</TD>
              <TD>{edit && (x.kind === "tanker" || x.kind === "storage") && <Button variant="ghost" size="sm" onClick={() => setChart({ unit: x, text: "" })}>Chart</Button>}</TD>
            </TR>
          ))}
        </tbody>
      </Table>
      {chart && (
        <div className="space-y-2 rounded-md border p-2" data-chart={chart.unit.code}>
          <p className="text-sm">Calibration of <code>{chart.unit.code}</code> (its own chart): one point a line, dip in mm then litres, rising.</p>
          {saveChart.error && <Alert tone="error" title="Not saved">{errorMessage(saveChart.error)}</Alert>}
          <textarea aria-label="Chart points" className="h-32 w-full rounded-md border p-2 font-mono text-sm" value={chart.text} onChange={(e) => setChart({ ...chart, text: e.target.value })} />
          <div className="flex gap-2"><Button size="sm" loading={saveChart.isPending} onClick={() => saveChart.mutate()}>Save chart</Button><Button size="sm" variant="outline" onClick={() => setChart(null)}>Cancel</Button></div>
        </div>
      )}
      {edit && (
        <div className="space-y-2" data-add-unit>
          {add.error && formError(add.error, Object.keys(emptyUnit)) && <Alert tone="error" title="Not added">{formError(add.error, Object.keys(emptyUnit))}</Alert>}
          <div className="grid gap-2 sm:grid-cols-4">
            <Field label="Code" htmlFor="mu-code" error={fe.code}><Input id="mu-code" value={u.code} onChange={(e) => setU({ ...u, code: e.target.value.toUpperCase() })} /></Field>
            <Field label="Name" htmlFor="mu-name" error={fe.name}><Input id="mu-name" value={u.name} onChange={(e) => setU({ ...u, name: e.target.value })} /></Field>
            <Field label="Kind" htmlFor="mu-kind" error={fe.kind}>
              <Select id="mu-kind" value={u.kind} onChange={(e) => setU({ ...u, kind: e.target.value })}>
                {Object.entries(UNIT_KIND_LABELS).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
              </Select>
            </Field>
            {u.kind === "tanker" && <Field label="Vehicle No." htmlFor="mu-veh" error={fe.vehicle}><Input id="mu-veh" maxLength={15} value={u.vehicle} onChange={(e) => setU({ ...u, vehicle: e.target.value.toUpperCase() })} /></Field>}
            {u.kind !== "logical" && (
              <Field label="Product" htmlFor="mu-item" error={fe.itemId}>
                <Select id="mu-item" value={u.itemId} onChange={(e) => setU({ ...u, itemId: e.target.value })}>
                  <option value="">Choose…</option>
                  {setup.products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
                </Select>
              </Field>
            )}
            {stock && <Field label="Capacity (L)" htmlFor="mu-cap" error={fe.capacity}><Input id="mu-cap" inputMode="decimal" value={u.capacity} onChange={(e) => setU({ ...u, capacity: e.target.value })} /></Field>}
            {stock && <Field label="Compartments" htmlFor="mu-comp" error={fe.compartments}><Input id="mu-comp" inputMode="numeric" value={u.compartments} onChange={(e) => setU({ ...u, compartments: e.target.value.replace(/\D/g, "") })} /></Field>}
            {u.kind !== "logical" && <Field label={u.kind === "metered" ? "Meter identification" : "Meter identification (if metered)"} htmlFor="mu-meter" error={fe.meterCode}><Input id="mu-meter" value={u.meterCode} onChange={(e) => setU({ ...u, meterCode: e.target.value })} /></Field>}
          </div>
          <Button size="sm" loading={add.isPending} onClick={() => add.mutate()}>Add unit</Button>
        </div>
      )}
    </Card>
  );
}

function StaffCard({ branch, setup, edit }: { branch: string; setup: Setup; edit: boolean }) {
  const { call, refresh } = useMpCall();
  const people = useMp<{ options: { id: string; name: string }[] }>(`people?branch=${branch}&role=employee`, !!branch);
  const [rows, setRows] = useState(setup.staffRoles.map((r) => ({ employeeId: r.employeeId, role: r.role })));
  const save = useMutation({ mutationFn: () => call("staff-roles", "PUT", { branchId: branch, lines: rows.filter((r) => r.employeeId) }), onSuccess: () => { toast.success("Staff roles saved."); refresh(); } });
  const fe = fieldErrors(save.error);
  return (
    <Card className="space-y-2 p-3" id="staff" data-master="staff">
      <h2 className="font-medium">Staff roles</h2>
      <p className="text-sm text-muted-foreground">The people each category lists: Day Manager (Day Start), Supervisor, DSM and Driver.</p>
      {rows.map((r, i) => (
        <fieldset key={i} disabled={!edit} className="flex flex-wrap items-center gap-2" data-role={r.role}>
          <Select aria-label="Employee" value={r.employeeId} onChange={(e) => setRows(rows.map((x, j) => (j === i ? { ...x, employeeId: e.target.value } : x)))}>
            <option value="">Employee…</option>
            {(people.data?.options ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </Select>
          <Select aria-label="Role" value={r.role} onChange={(e) => setRows(rows.map((x, j) => (j === i ? { ...x, role: e.target.value } : x)))}>
            {Object.entries(ROLE_LABELS).map(([v, l]) => <option key={v} value={v}>{l}</option>)}
          </Select>
          <Button variant="ghost" size="sm" onClick={() => setRows(rows.filter((_, j) => j !== i))}>Remove</Button>
          {(fe[`lines.${i}.employeeId`] || fe[`lines.${i}.role`]) && <span className="text-sm text-destructive">{fe[`lines.${i}.employeeId`] ?? fe[`lines.${i}.role`]}</span>}
        </fieldset>
      ))}
      {edit && <div className="flex gap-2">
        <Button variant="ghost" size="sm" onClick={() => setRows([...rows, { employeeId: "", role: "driver" }])}>Add person</Button>
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate()}>Save staff roles</Button>
      </div>}
    </Card>
  );
}

function RatesCard({ branch, setup, edit }: { branch: string; setup: Setup; edit: boolean }) {
  const { call, refresh } = useMpCall();
  const [r, setR] = useState({ itemId: "", rate: "", from: "" });
  const add = useMutation({ mutationFn: () => call("rates", "POST", { branchId: branch, itemId: r.itemId, rate: r.rate, from: r.from ? new Date(r.from).toISOString() : "" }),
    onSuccess: () => { toast.success("Rate set."); setR({ itemId: "", rate: "", from: "" }); refresh(); } });
  const fe = fieldErrors(add.error);
  return (
    <Card className="space-y-2 p-3" id="rates" data-master="rates">
      <h2 className="font-medium">Rates</h2>
      <div className="flex flex-wrap gap-3 text-sm">{setup.products.map((p) => <span key={p.id}>{p.name}: <b className="tabular-nums">{p.rate || "no rate"}</b></span>)}</div>
      {edit && (
        <div className="flex flex-wrap items-end gap-2">
          <Field label="Product" htmlFor="mr-item" error={fe.itemId}>
            <Select id="mr-item" value={r.itemId} onChange={(e) => setR({ ...r, itemId: e.target.value })}>
              <option value="">Choose…</option>
              {setup.products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </Select>
          </Field>
          <Field label="Rate (₹/L)" htmlFor="mr-rate" error={fe.rate}><Input id="mr-rate" inputMode="decimal" value={r.rate} onChange={(e) => setR({ ...r, rate: e.target.value })} /></Field>
          <Field label="From" htmlFor="mr-from" error={fe.from}><Input id="mr-from" type="datetime-local" value={r.from} onChange={(e) => setR({ ...r, from: e.target.value })} /></Field>
          <Button size="sm" loading={add.isPending} onClick={() => add.mutate()}>Set rate</Button>
        </div>
      )}
      <ul className="text-sm text-muted-foreground">{setup.rates.slice(0, 10).map((x, i) => <li key={i}>{x.item} ₹{x.rate} from {new Date(x.from).toLocaleString("en-IN", { timeZone: "Asia/Kolkata" })}{x.by ? ` by ${x.by}` : ""}</li>)}</ul>
    </Card>
  );
}

type Stock = { units: Unit[]; products: { itemId: string; item: string; common: string; held: string; unassigned: string }[];
  moves: { at: string; unit: string; kind: string; qty: string; remarks: string | null; by: string | null }[] };

/** Unit stock: what each tanker and storage tank holds, and filling a unit from the branch's stock. */
export function MpStockView() {
  const { company, branchId, perms } = useCompany();
  const allowed = useMpAllowed("mpump.stock");
  const [branch, setBranch] = useState(branchId ?? company.branches[0]?.id ?? "");
  const q = useMp<Stock>(`stock?branch=${branch}`, allowed && !!branch);
  const { call, refresh } = useMpCall();
  const [f, setF] = useState({ unitId: "", qty: "", remarks: "" });
  const fill = useMutation({ mutationFn: () => call("fills", "POST", f), onSuccess: () => { toast.success("Unit stock saved."); setF({ unitId: "", qty: "", remarks: "" }); refresh(); } });
  const fe = fieldErrors(fill.error);
  if (!allowed) return <MpNoAccess />;
  return (
    <div className="space-y-4">
      <PageHeader title="Unit stock" description="The branch's stock of each product is the pool; each tanker and storage tank holds a part of it. Fill a unit from the stock not yet in a unit, or take litres back." />
      <MpBranchPick value={branch} onChange={setBranch} />
      <Loaded query={q}>
        {(d) => (
          <div className="space-y-4">
            <Card className="p-3">
              <Table>
                <THead><tr><TH>Product</TH><TH className="text-right">Branch stock (L)</TH><TH className="text-right">In units (L)</TH><TH className="text-right">Not yet in a unit (L)</TH></tr></THead>
                <tbody>{d.products.map((p) => <TR key={p.itemId}><TD>{p.item}</TD><TD className="text-right tabular-nums">{p.common}</TD><TD className="text-right tabular-nums">{p.held}</TD><TD className="text-right tabular-nums">{p.unassigned}</TD></TR>)}</tbody>
              </Table>
            </Card>
            <Card className="p-3">
              <Table>
                <THead><tr><TH>Unit</TH><TH>Vehicle No.</TH><TH>Product</TH><TH className="text-right">Capacity (L)</TH><TH className="text-right">Stock (L)</TH></tr></THead>
                <tbody>{d.units.filter((u) => u.kind === "tanker" || u.kind === "storage").map((u) => <TR key={u.id} data-unit={u.code}><TD><code>{u.code}</code> {u.name}</TD><TD>{u.vehicle}</TD><TD>{u.item}</TD><TD className="text-right tabular-nums">{u.capacity}</TD><TD className="text-right tabular-nums">{u.stock}</TD></TR>)}</tbody>
              </Table>
            </Card>
            {can(perms, "mpump.stock", "CREATE") && (
              <Card className="flex flex-wrap items-end gap-2 p-3" data-fill>
                <Field label="Unit" htmlFor="mf-unit" error={fe.unitId}>
                  <Select id="mf-unit" value={f.unitId} onChange={(e) => setF({ ...f, unitId: e.target.value })}>
                    <option value="">Choose…</option>
                    {d.units.filter((u) => (u.kind === "tanker" || u.kind === "storage") && u.active).map((u) => <option key={u.id} value={u.id}>{u.code} {u.name}</option>)}
                  </Select>
                </Field>
                <Field label="Litres (negative takes back)" htmlFor="mf-qty" error={fe.qty}><Input id="mf-qty" inputMode="decimal" value={f.qty} onChange={(e) => setF({ ...f, qty: e.target.value })} /></Field>
                <Field label="Remarks" htmlFor="mf-rem" error={fe.remarks}><Input id="mf-rem" maxLength={250} value={f.remarks} onChange={(e) => setF({ ...f, remarks: e.target.value })} /></Field>
                <Button size="sm" loading={fill.isPending} onClick={() => fill.mutate()}>Save</Button>
              </Card>
            )}
            <Card className="p-3">
              <h2 className="mb-1 font-medium">Recent unit moves</h2>
              <Table>
                <THead><tr><TH>When</TH><TH>Unit</TH><TH>Kind</TH><TH className="text-right">Litres</TH><TH>Remarks</TH><TH>By</TH></tr></THead>
                <tbody>{d.moves.map((m, i) => <TR key={i}><TD>{new Date(m.at).toLocaleString("en-IN", { timeZone: "Asia/Kolkata" })}</TD><TD>{m.unit}</TD><TD>{m.kind}</TD><TD className="text-right tabular-nums">{m.qty}</TD><TD>{m.remarks}</TD><TD>{m.by}</TD></TR>)}</tbody>
              </Table>
            </Card>
          </div>
        )}
      </Loaded>
    </div>
  );
}

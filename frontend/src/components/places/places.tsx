"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Lock, Target, Warehouse } from "lucide-react";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { Loaded, fieldErrors } from "@/components/admin/shared";

/*
 * Duet D2.5: the company's godowns with their bins, and its cost centres. A godown is a storage
 * place inside a branch, never a new level of the organisation; a cost centre never grants access.
 * Codes are fixed once made; an entry no longer used is made inactive, not deleted.
 */

export type Godown = {
  id: string; branchId: string; branch: string; code: string; name: string; storageType: string; capacity: string | null;
  active: boolean; bins: number; version: number; createdBy: string | null; createdAt: string; updatedBy: string | null; updatedAt: string | null;
};
type Bin = { id: string; code: string; name: string; capacity: string | null; active: boolean; version: number };
export type Centre = {
  id: string; parentId: string | null; parent: string | null; code: string; name: string; active: boolean; version: number;
  createdBy: string | null; createdAt: string; updatedBy: string | null; updatedAt: string | null;
};
type Can = { create: boolean; edit: boolean };

const STORAGE: [string, string][] = [["godown", "Godown"], ["shed", "Shed"], ["yard", "Yard"], ["tank", "Tank"], ["cold_store", "Cold store"], ["counter", "Counter"], ["other", "Other"]];
const ist = (s: string | null) => (s ? new Date(s).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false }).replace(",", "") : "");

function usePlaces<T>(path: string, enabled = true) {
  const { companyId } = useCompany();
  return useQuery({ queryKey: ["places", companyId, path], queryFn: ({ signal }) => api<T>(`/c/${companyId}/places/${path}`, { signal }), enabled });
}
function usePlacesCall() {
  const { companyId } = useCompany();
  const qc = useQueryClient();
  return {
    call: <T,>(path: string, method: "POST" | "PUT", body: unknown) => api<T>(`/c/${companyId}/places/${path}`, { method, body }),
    refresh: () => qc.invalidateQueries({ queryKey: ["places", companyId] }),
  };
}

function Denied({ what }: { what: string }) {
  return (
    <Card className="mx-auto mt-10 max-w-lg">
      <EmptyState icon={<Lock />} title="No access">You need the right to view {what} in this company.</EmptyState>
    </Card>
  );
}

// ---------- Godowns ----------

export function GodownsView() {
  const { perms, company } = useCompany();
  const allowed = !!perms.permissions["inventory.godown"]?.includes("VIEW");
  const [branch, setBranch] = useState("");
  const q = usePlaces<{ godowns: Godown[]; can: Can }>(`godowns${branch ? `?branch=${branch}` : ""}`, allowed);
  const [editing, setEditing] = useState<Godown | "new" | null>(null);
  const [bins, setBins] = useState<Godown | null>(null);
  if (!allowed) return <Denied what="godowns" />;
  return (
    <div className="space-y-4">
      <PageHeader title="Godowns" description="Storage places inside a branch, with their bins. They are not a new level of the organisation."
        actions={q.data?.can.create && <Button onClick={() => setEditing("new")}>Add godown</Button>} />
      <div className="max-w-xs">
        <Field label="Branch" htmlFor="gd-branch">
          <Select id="gd-branch" value={branch} onChange={(e) => setBranch(e.target.value)}>
            <option value="">All branches you may see</option>
            {company.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
          </Select>
        </Field>
      </div>
      <Loaded query={q}>
        {(d) => d.godowns.length === 0 ? (
          <Card><EmptyState icon={<Warehouse />} title="No godown yet">A branch keeps its stock as one place until a godown is added.</EmptyState></Card>
        ) : (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Actions</TH><TH>Sr</TH><TH>Code</TH><TH>Name</TH><TH>Branch</TH><TH>Type</TH><TH>Bins</TH><TH>Status</TH><TH>Entry by</TH><TH>Updated by</TH></tr></THead>
              <tbody>
                {d.godowns.map((g, i) => (
                  <TR key={g.id} data-godown={g.code}>
                    <TD>
                      <div className="flex gap-1">
                        {d.can.edit && <Button variant="ghost" size="sm" aria-label={`Edit ${g.code}`} onClick={() => setEditing(g)}>Edit</Button>}
                        <Button variant="ghost" size="sm" aria-label={`Bins of ${g.code}`} onClick={() => setBins(g)}>Bins</Button>
                      </div>
                    </TD>
                    <TD>{i + 1}</TD>
                    <TD className="font-mono">{g.code}</TD>
                    <TD>{g.name}</TD>
                    <TD>{g.branch}</TD>
                    <TD>{STORAGE.find((s) => s[0] === g.storageType)?.[1]}{g.capacity ? ` · ${g.capacity}` : ""}</TD>
                    <TD className="tabular-nums">{g.bins}</TD>
                    <TD><Badge tone={g.active ? "success" : "outline"}>{g.active ? "Active" : "Inactive"}</Badge></TD>
                    <TD className="text-[0.8125rem]">{g.createdBy}<div className="text-muted-foreground">{ist(g.createdAt)}</div></TD>
                    <TD className="text-[0.8125rem]">{g.updatedBy}<div className="text-muted-foreground">{ist(g.updatedAt)}</div></TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
      {editing && <GodownDialog godown={editing === "new" ? null : editing} onClose={() => setEditing(null)} />}
      {bins && <BinsDialog godown={bins} canCreate={!!q.data?.can.create} canEdit={!!q.data?.can.edit} onClose={() => setBins(null)} />}
    </div>
  );
}

function GodownDialog({ godown, onClose }: { godown: Godown | null; onClose: () => void }) {
  const { company } = useCompany();
  const { call, refresh } = usePlacesCall();
  const [f, setF] = useState({ branchId: godown?.branchId ?? company.branches[0]?.id ?? "", code: godown?.code ?? "", name: godown?.name ?? "",
    storageType: godown?.storageType ?? "godown", capacity: godown?.capacity ?? "", active: godown?.active ?? true });
  const save = useMutation({
    mutationFn: () => godown ? call(`godowns/${godown.id}`, "PUT", { ...f, version: godown.version }) : call("godowns", "POST", f),
    onSuccess: () => { toast.success(godown ? `${godown.code} saved.` : "Godown added."); refresh(); onClose(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={godown ? `Edit ${godown.code}` : "Add godown"}
      footer={<><Button variant="ghost" onClick={onClose}>Close</Button><Button loading={save.isPending} onClick={() => save.mutate()}>Save</Button></>}>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label="Branch" htmlFor="gd-f-branch" error={fe.branchId}>
          <Select id="gd-f-branch" disabled={!!godown} value={f.branchId} onChange={(e) => setF({ ...f, branchId: e.target.value })}>
            {company.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
          </Select>
        </Field>
        <Field label="Code" htmlFor="gd-f-code" error={fe.code} hint={godown ? "The code cannot change." : "2 to 20 capital letters, digits, - or _."}>
          <Input id="gd-f-code" className="font-mono uppercase" disabled={!!godown} value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} />
        </Field>
        <Field label="Name" htmlFor="gd-f-name" error={fe.name}><Input id="gd-f-name" value={f.name} maxLength={80} onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
        <Field label="Storage type" htmlFor="gd-f-type" error={fe.storageType}>
          <Select id="gd-f-type" value={f.storageType} onChange={(e) => setF({ ...f, storageType: e.target.value })}>{STORAGE.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</Select>
        </Field>
        <Field label="Capacity" htmlFor="gd-f-cap" error={fe.capacity}><Input id="gd-f-cap" value={f.capacity} maxLength={40} onChange={(e) => setF({ ...f, capacity: e.target.value })} /></Field>
        {godown && (
          <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.active} onChange={(e) => setF({ ...f, active: e.target.checked })} /> Active</label>
        )}
      </div>
    </FormDialog>
  );
}

function BinsDialog({ godown, canCreate, canEdit, onClose }: { godown: Godown; canCreate: boolean; canEdit: boolean; onClose: () => void }) {
  const q = usePlaces<{ bins: Bin[] }>(`godowns/${godown.id}/bins`);
  const { call, refresh } = usePlacesCall();
  const [code, setCode] = useState("");
  const [name, setName] = useState("");
  const add = useMutation({
    mutationFn: () => call(`godowns/${godown.id}/bins`, "POST", { code, name }),
    onSuccess: () => { setCode(""); setName(""); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const toggle = useMutation({
    mutationFn: (b: Bin) => call(`godowns/${godown.id}/bins/${b.id}`, "PUT", { name: b.name, capacity: b.capacity, active: !b.active, version: b.version }),
    onSuccess: () => refresh(),
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(add.error);
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={`Bins of ${godown.code}`} footer={<Button variant="ghost" onClick={onClose}>Close</Button>}>
      <Loaded query={q}>
        {(d) => (
          <div className="space-y-2 text-sm">
            {d.bins.length === 0 && <p className="text-muted-foreground">No bin yet. Stock without a bin is still allowed.</p>}
            {d.bins.map((b) => (
              <div key={b.id} className="flex items-center justify-between">
                <span><code>{b.code}</code> · {b.name} {!b.active && <Badge tone="outline">Inactive</Badge>}</span>
                {canEdit && <Button variant="ghost" size="sm" onClick={() => toggle.mutate(b)}>{b.active ? "Make inactive" : "Make active"}</Button>}
              </div>
            ))}
          </div>
        )}
      </Loaded>
      {canCreate && godown.active && (
        <div className="mt-3 grid gap-2 sm:grid-cols-[1fr_2fr_auto] sm:items-end">
          <Field label="Bin code" htmlFor="bin-code" error={fe.code}><Input id="bin-code" className="font-mono uppercase" value={code} onChange={(e) => setCode(e.target.value.toUpperCase())} /></Field>
          <Field label="Bin name" htmlFor="bin-name" error={fe.name}><Input id="bin-name" value={name} onChange={(e) => setName(e.target.value)} /></Field>
          <Button loading={add.isPending} onClick={() => add.mutate()}>Add bin</Button>
        </div>
      )}
    </FormDialog>
  );
}

// ---------- Cost centres ----------

export function CostCentresView() {
  const { perms } = useCompany();
  const allowed = !!perms.permissions["finance.cost_centre"]?.includes("VIEW");
  const q = usePlaces<{ centres: Centre[]; can: Can }>("cost-centres", allowed);
  const [editing, setEditing] = useState<Centre | "new" | null>(null);
  if (!allowed) return <Denied what="cost centres" />;
  return (
    <div className="space-y-4">
      <PageHeader title="Cost centres" description="Where income and costs are tracked inside the company. A cost centre may sit under one cost category. It gives nobody access."
        actions={q.data?.can.create && <Button onClick={() => setEditing("new")}>Add cost centre</Button>} />
      <Loaded query={q}>
        {(d) => d.centres.length === 0 ? (
          <Card><EmptyState icon={<Target />} title="No cost centre yet">Add one when you want income and costs tracked apart.</EmptyState></Card>
        ) : (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Actions</TH><TH>Sr</TH><TH>Code</TH><TH>Name</TH><TH>Category</TH><TH>Status</TH><TH>Entry by</TH><TH>Updated by</TH></tr></THead>
              <tbody>
                {d.centres.map((c, i) => (
                  <TR key={c.id} data-centre={c.code}>
                    <TD>{d.can.edit && <Button variant="ghost" size="sm" aria-label={`Edit ${c.code}`} onClick={() => setEditing(c)}>Edit</Button>}</TD>
                    <TD>{i + 1}</TD>
                    <TD className="font-mono">{c.code}</TD>
                    <TD>{c.name}</TD>
                    <TD className="font-mono">{c.parent ?? ""}</TD>
                    <TD><Badge tone={c.active ? "success" : "outline"}>{c.active ? "Active" : "Inactive"}</Badge></TD>
                    <TD className="text-[0.8125rem]">{c.createdBy}<div className="text-muted-foreground">{ist(c.createdAt)}</div></TD>
                    <TD className="text-[0.8125rem]">{c.updatedBy}<div className="text-muted-foreground">{ist(c.updatedAt)}</div></TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
      {editing && <CentreDialog centre={editing === "new" ? null : editing} top={(q.data?.centres ?? []).filter((c) => !c.parentId && c.active)} onClose={() => setEditing(null)} />}
    </div>
  );
}

function CentreDialog({ centre, top, onClose }: { centre: Centre | null; top: Centre[]; onClose: () => void }) {
  const { call, refresh } = usePlacesCall();
  const [f, setF] = useState({ code: centre?.code ?? "", name: centre?.name ?? "", parentId: centre?.parentId ?? "", active: centre?.active ?? true });
  const save = useMutation({
    mutationFn: () => centre ? call(`cost-centres/${centre.id}`, "PUT", { ...f, version: centre.version }) : call("cost-centres", "POST", f),
    onSuccess: () => { toast.success(centre ? `${centre.code} saved.` : "Cost centre added."); refresh(); onClose(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={centre ? `Edit ${centre.code}` : "Add cost centre"}
      footer={<><Button variant="ghost" onClick={onClose}>Close</Button><Button loading={save.isPending} onClick={() => save.mutate()}>Save</Button></>}>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label="Code" htmlFor="cc-code" error={fe.code} hint={centre ? "The code cannot change." : "2 to 20 capital letters, digits, - or _."}>
          <Input id="cc-code" className="font-mono uppercase" disabled={!!centre} value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} />
        </Field>
        <Field label="Name" htmlFor="cc-name" error={fe.name}><Input id="cc-name" value={f.name} maxLength={80} onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
        <Field label="Cost category" htmlFor="cc-parent" error={fe.parentId}>
          <Select id="cc-parent" value={f.parentId} onChange={(e) => setF({ ...f, parentId: e.target.value })}>
            <option value="">None (top level)</option>
            {top.filter((c) => c.id !== centre?.id).map((c) => <option key={c.id} value={c.id}>{c.code} · {c.name}</option>)}
          </Select>
        </Field>
        {centre && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.active} onChange={(e) => setF({ ...f, active: e.target.checked })} /> Active</label>}
      </div>
    </FormDialog>
  );
}

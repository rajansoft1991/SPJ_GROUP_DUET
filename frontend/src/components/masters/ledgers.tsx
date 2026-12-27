"use client";

import { useContext, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { BookOpen } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { useMasters, useMastersCall } from "@/lib/masters";
import { Button } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { CompanyContext } from "@/components/shell/context";
import { Loaded, fieldErrors } from "@/components/admin/shared";
import { MasterPage } from "./frame";
import { useMasterScope } from "./scope";

/*
 * Duet D2.6: group common income and expense ledgers. A common ledger is open in every company and
 * branch by default; an optional one stays closed until a company opens it. Inside a company, a
 * person who may edit the company's settings narrows it for the company or for chosen branches,
 * with a reason. Open or closed never grants access and never changes a past entry.
 */

type Ledger = {
  id: string; code: string; name: string; groupCode: string; kind: "common" | "optional"; active: boolean; version: number;
  createdBy: string | null; createdAt: string; updatedBy: string | null; updatedAt: string | null;
};
type Scope = { ledger: Ledger; enabled: boolean; default: boolean; branchMode: "all" | "selected"; branchIds: string[]; reason: string | null; updatedBy: string | null; updatedAt: string | null; account: string | null };

const GROUPS: Record<string, string> = { sales: "Sales", other_income: "Other income", direct_expenses: "Direct expenses", indirect_expenses: "Indirect expenses" };
const ist = (s: string | null) => (s ? new Date(s).toLocaleString("en-GB", { timeZone: "Asia/Kolkata", hour12: false }).replace(",", "") : "");

export function LedgersView() {
  const scope = useMasterScope();
  const q = useMasters<{ ledgers: Ledger[]; can: { view: boolean; create: boolean; edit: boolean } }>("ledgers");
  const [editing, setEditing] = useState<Ledger | "new" | null>(null);
  return (
    <MasterPage resource="master.ledger" title="Group ledgers" description="Income and expense ledgers set once for the group. Common ones are open everywhere; optional ones open where a company chooses."
      actions={q.data?.can.create && <Button onClick={() => setEditing("new")}>Add ledger</Button>}>
      <Loaded query={q}>
        {(d) => d.ledgers.length === 0 ? (
          <Card><EmptyState icon={<BookOpen />} title="No group ledger yet">Each company keeps its own chart of accounts until the group defines a shared ledger.</EmptyState></Card>
        ) : (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Actions</TH><TH>Sr</TH><TH>Code</TH><TH>Name</TH><TH>Group</TH><TH>Kind</TH><TH>Status</TH><TH>Entry by</TH><TH>Updated by</TH></tr></THead>
              <tbody>
                {d.ledgers.map((l, i) => (
                  <TR key={l.id} data-ledger={l.code}>
                    <TD>{d.can.edit && <Button variant="ghost" size="sm" aria-label={`Edit ${l.code}`} onClick={() => setEditing(l)}>Edit</Button>}</TD>
                    <TD>{i + 1}</TD>
                    <TD className="font-mono">{l.code}</TD>
                    <TD>{l.name}</TD>
                    <TD>{GROUPS[l.groupCode]}</TD>
                    <TD><Badge tone={l.kind === "common" ? "primary" : "neutral"}>{l.kind === "common" ? "Common" : "Optional"}</Badge></TD>
                    <TD><Badge tone={l.active ? "success" : "outline"}>{l.active ? "Active" : "Inactive"}</Badge></TD>
                    <TD className="text-[0.8125rem]">{l.createdBy}<div className="text-muted-foreground">{ist(l.createdAt)}</div></TD>
                    <TD className="text-[0.8125rem]">{l.updatedBy}<div className="text-muted-foreground">{ist(l.updatedAt)}</div></TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
      {scope.inCompany && <CompanyScopes />}
      {editing && <LedgerDialog ledger={editing === "new" ? null : editing} onClose={() => setEditing(null)} />}
    </MasterPage>
  );
}

function LedgerDialog({ ledger, onClose }: { ledger: Ledger | null; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [f, setF] = useState({ code: ledger?.code ?? "", name: ledger?.name ?? "", groupCode: ledger?.groupCode ?? "indirect_expenses", kind: ledger?.kind ?? "common", active: ledger?.active ?? true });
  const save = useMutation({
    mutationFn: () => ledger ? call(`ledgers/${ledger.id}`, "PUT", { name: f.name, active: f.active, version: ledger.version }) : call("ledgers", "POST", f),
    onSuccess: () => { toast.success(ledger ? `${ledger.code} saved for the group.` : "Ledger added for the group."); refresh(); onClose(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={ledger ? `Edit ${ledger.code}` : "Add ledger"}
      footer={<><Button variant="ghost" onClick={onClose}>Close</Button><Button loading={save.isPending} onClick={() => save.mutate()}>Save</Button></>}>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label="Code" htmlFor="gl-code" error={fe.code} hint={ledger ? "The code cannot change." : "2 to 20 capital letters, digits, - or _."}>
          <Input id="gl-code" className="font-mono uppercase" disabled={!!ledger} value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} />
        </Field>
        <Field label="Name" htmlFor="gl-name" error={fe.name}><Input id="gl-name" value={f.name} maxLength={80} onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
        <Field label="Group" htmlFor="gl-group" error={fe.groupCode} hint={ledger ? "The group cannot change." : undefined}>
          <Select id="gl-group" disabled={!!ledger} value={f.groupCode} onChange={(e) => setF({ ...f, groupCode: e.target.value })}>
            {Object.entries(GROUPS).map(([v, l]) => <option key={v} value={v}>{l}</option>)}
          </Select>
        </Field>
        <Field label="Kind" htmlFor="gl-kind" error={fe.kind}>
          <Select id="gl-kind" disabled={!!ledger} value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value as Ledger["kind"] })}>
            <option value="common">Common: open everywhere</option>
            <option value="optional">Optional: opened by a company</option>
          </Select>
        </Field>
        {ledger && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.active} onChange={(e) => setF({ ...f, active: e.target.checked })} /> Active</label>}
      </div>
    </FormDialog>
  );
}

function CompanyScopes() {
  const company = useContext(CompanyContext);
  const q = useMasters<{ ledgers: Scope[]; canEdit: boolean }>("ledgers/scope");
  const [editing, setEditing] = useState<Scope | null>(null);
  const branchName = (id: string) => company?.company.branches.find((b) => b.id === id)?.name ?? id;
  return (
    <div className="mt-6 space-y-3">
      <h2 className="text-lg font-semibold">In {company?.company.name}</h2>
      <p className="text-sm text-muted-foreground">A chosen branch list never takes in a branch added later. Closing a ledger for the company closes it at every branch.</p>
      <Loaded query={q}>
        {(d) => (
          <Card className="overflow-x-auto">
            <Table>
              <THead><tr><TH>Actions</TH><TH>Code</TH><TH>Name</TH><TH>Here</TH><TH>Branches</TH><TH>Account</TH><TH>Reason</TH><TH>Updated by</TH></tr></THead>
              <tbody>
                {d.ledgers.map((s) => (
                  <TR key={s.ledger.id} data-scope={s.ledger.code}>
                    <TD>{d.canEdit && s.ledger.active && <Button variant="ghost" size="sm" aria-label={`Narrow ${s.ledger.code}`} onClick={() => setEditing(s)}>Change</Button>}</TD>
                    <TD className="font-mono">{s.ledger.code}</TD>
                    <TD>{s.ledger.name}</TD>
                    <TD>
                      <Badge tone={s.enabled ? "success" : "outline"}>{s.enabled ? "Open" : "Closed"}</Badge>
                      {s.default && <span className="ml-1 text-[0.75rem] text-muted-foreground">(group default)</span>}
                    </TD>
                    <TD className="text-[0.8125rem]">{!s.enabled ? "" : s.branchMode === "all" ? "All branches" : s.branchIds.map(branchName).join(", ")}</TD>
                    <TD className="font-mono">{s.account ?? ""}</TD>
                    <TD className="text-[0.8125rem]">{s.reason ?? ""}</TD>
                    <TD className="text-[0.8125rem]">{s.updatedBy}<div className="text-muted-foreground">{ist(s.updatedAt)}</div></TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          </Card>
        )}
      </Loaded>
      {editing && <ScopeDialog scope={editing} onClose={() => setEditing(null)} />}
    </div>
  );
}

function ScopeDialog({ scope, onClose }: { scope: Scope; onClose: () => void }) {
  const company = useContext(CompanyContext);
  const { call, refresh } = useMastersCall();
  const [enabled, setEnabled] = useState(scope.enabled);
  const [mode, setMode] = useState(scope.branchMode);
  const [ids, setIds] = useState<string[]>(scope.branchIds);
  const [reason, setReason] = useState("");
  const save = useMutation({
    mutationFn: () => call(`ledgers/${scope.ledger.id}/scope`, "PUT", { enabled, branchMode: mode, branchIds: mode === "selected" ? ids : [], reason }),
    onSuccess: () => { toast.success(`${scope.ledger.code} saved for this company.`); refresh(); onClose(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const fe = fieldErrors(save.error);
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={`${scope.ledger.code} in ${company?.company.name ?? "this company"}`}
      footer={<><Button variant="ghost" onClick={onClose}>Close</Button><Button loading={save.isPending} disabled={!reason.trim()} onClick={() => save.mutate()}>Save</Button></>}>
      <div className="space-y-3 text-sm">
        <label className="flex items-center gap-2"><input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} /> Open for new entries in this company</label>
        {fe.enabled && <p className="text-destructive">{fe.enabled}</p>}
        {enabled && (
          <Field label="Branches" htmlFor="gl-mode" error={fe.branchIds}>
            <Select id="gl-mode" value={mode} onChange={(e) => setMode(e.target.value as Scope["branchMode"])}>
              <option value="all">All branches, including later ones</option>
              <option value="selected">Only the branches chosen below</option>
            </Select>
          </Field>
        )}
        {enabled && mode === "selected" && (
          <div className="flex flex-wrap gap-3">
            {(company?.company.branches ?? []).map((b) => (
              <label key={b.id} className="flex items-center gap-1">
                <input type="checkbox" checked={ids.includes(b.id)} onChange={(e) => setIds(e.target.checked ? [...ids, b.id] : ids.filter((x) => x !== b.id))} /> {b.name}
              </label>
            ))}
          </div>
        )}
        <Field label="Reason" htmlFor="gl-reason" error={fe.reason}><Input id="gl-reason" value={reason} maxLength={200} onChange={(e) => setReason(e.target.value)} /></Field>
      </div>
    </FormDialog>
  );
}

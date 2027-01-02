"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { BookOpen, ChevronLeft, ChevronRight, Download, Handshake, History, Link2, Pencil, Plus, Trash2, Users } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile } from "@/lib/documents";
import {
  CATALOGUE_PAGE_SIZE, PARTY_ACTION, balanceWords, gstinHint, partyChanges, useMasters, useMastersCall,
  type AccountReviewResponse, type PartiesResponse, type Party, type PartyAccountsResponse, type PartyBalancesResponse, type PartyGSTIN, type PartyLedgerResponse, type ReviewAccount,
  type UnitHistoryEntry,
} from "@/lib/masters";
import { Button } from "@/components/ui/button";
import { PartyDetailsDialog } from "./party-details";
import { PartyAliasDialog, PartyAliasReview } from "./party-aliases";
import { ConfirmDialog, EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { can } from "@/lib/permissions";
import { AdminPage, Loaded, Segmented, fieldErrors, formError } from "@/components/admin/shared";
import { rightsLabel } from "./dashboard";
import { ListDateFilter } from "@/components/documents/list-dates";
import { resolveListDates, todayIST } from "@/lib/list-dates";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";

/**
 * PARTY-01: one party list for every company of the group. One party per PAN; each GST registration
 * keeps its effective date. A separate master approver approves new parties and changes to the legal
 * name, PAN or registrations. PARTY-02: each company links its own customer and supplier accounts to a
 * party, one at a time, only through the GSTIN; a party's accounts show its roles across the group.
 */
export function PartiesView() {
  const { href } = useCompany();
  return (
    <AdminPage
      resource="master.party"
      section="Masters"
      title="Parties"
      description="One record per business for the group: legal name, PAN and GST registrations. Same PAN means the same party."
      crumbs={[{ label: "Master Dashboard", href: href("masters") }, { label: "Parties" }]}
    >
      <PartiesBody />
    </AdminPage>
  );
}

type PartiesTab = "parties" | "aliases" | "customer" | "supplier";

function PartiesBody() {
  const [tab, setTab] = useState<PartiesTab>("parties");
  return (
    <div className="space-y-4">
      <Segmented
        label="Parties view"
        value={tab}
        onChange={setTab}
        options={[
          { value: "parties", label: "Parties" },
          { value: "aliases", label: "Alias review" },
          { value: "customer", label: "Link this company's customers" },
          { value: "supplier", label: "Link this company's suppliers" },
        ]}
      />
      {tab === "parties" ? <PartyList /> : tab === "aliases" ? <PartyAliasReview /> : <AccountReview key={tab} role={tab} />}
    </div>
  );
}

const panPattern = /^[A-Z]{3}[ABCEFGHJLPT][A-Z][0-9]{4}[A-Z]$/;

function PartyList() {
  const [status, setStatus] = useState<"active" | "inactive" | "all">("active");
  const [approval, setApproval] = useState<"" | "pending">("");
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const dates = resolveListDates({ range, from, to });
  const params = new URLSearchParams({ status, approval, q: q.trim(), page: String(page), pageSize: String(CATALOGUE_PAGE_SIZE), from: dates.from, to: dates.to });
  const query = useMasters<PartiesResponse>(`parties?${params}`);
  const [editing, setEditing] = useState<Party | "new" | null>(null);
  const [history, setHistory] = useState<Party | null>(null);
  const [deciding, setDeciding] = useState<{ party: Party; approve: boolean } | null>(null);
  const [accounts, setAccounts] = useState<Party | null>(null);
  const [details, setDetails] = useState<Party | null>(null);
  const [ledger, setLedger] = useState<Party | null>(null);
  const [aliases, setAliases] = useState<Party | null>(null);
  const { call, refresh } = useMastersCall();
  const resubmit = useMutation({
    mutationFn: (p: Party) => call<Party>(`parties/${p.id}/submit`, "POST", { version: p.version }),
    onSuccess: (p) => {
      toast.success(`${p.code} sent for approval again.`);
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <Segmented
            label="Which parties"
            value={status}
            onChange={(v) => {
              setStatus(v);
              setPage(1);
            }}
            options={[
              { value: "active", label: "Active" },
              { value: "inactive", label: "Inactive" },
              { value: "all", label: "All" },
            ]}
          />
          <Segmented
            label="Approval"
            value={approval}
            onChange={(v) => {
              setApproval(v);
              setPage(1);
            }}
            options={[
              { value: "", label: "Any approval" },
              { value: "pending", label: "Waiting for approval" },
            ]}
          />
          <Input
            type="search"
            aria-label="Search parties"
            placeholder="Search name, alias, code, PAN or GSTIN"
            className="h-8 w-64"
            maxLength={60}
            value={q}
            onChange={(e) => {
              setQ(e.target.value);
              setPage(1);
            }}
          />
          <ListDateFilter
            range={range}
            from={from}
            to={to}
            onChange={(next) => {
              setRange(next.range);
              setFrom(next.from);
              setTo(next.to);
              setPage(1);
            }}
          />
        </div>
        {query.data?.can.create && (
          <Button onClick={() => setEditing("new")}>
            <Plus />
            Add party
          </Button>
        )}
      </div>
      <Loaded query={query}>
        {(d) => (
          <>
            <p className="text-[0.8125rem] text-muted-foreground">
              {rightsLabel(d.can)}
              {!d.can.create && !d.can.edit && ". Adding or changing a party needs the right given at the group."}
            </p>
            <Card className="overflow-hidden">
              {d.parties.length === 0 ? (
                <EmptyState icon={<Handshake />} title="No parties here">
                  {q.trim() ? "No party matches the search." : "The list is empty."}
                </EmptyState>
              ) : (
                <Table>
                  <THead>
                    <tr>
                      <TH className="w-28">Code</TH>
                      <TH>Party</TH>
                      <TH>PAN</TH>
                      <TH>GST registrations</TH>
                      <TH>Status</TH>
                      <TH className="w-56">
                        <span className="sr-only">Actions</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {d.parties.map((p) => (
                      <TR key={p.id} data-party={p.code}>
                        <TD className="font-mono font-medium">{p.code}</TD>
                        <TD>
                          {p.legalName}
                          {p.tradeName && <div className="text-[0.8125rem] text-muted-foreground">Trades as {p.tradeName}</div>}
                          {p.approval === "pending" && (
                            <div className="mt-1 text-[0.8125rem]">
                              <Badge tone="warning">Waiting for approval</Badge>
                              {p.submittedBy && <span className="text-muted-foreground"> · sent by {p.submittedByYou ? "you" : p.submittedBy}</span>}
                            </div>
                          )}
                          {p.approval === "rejected" && (
                            <div className="mt-1 text-[0.8125rem]">
                              <Badge tone="danger">Rejected</Badge>
                              {p.rejectionReason && <span className="text-muted-foreground"> · {p.rejectionReason}</span>}
                            </div>
                          )}
                        </TD>
                        <TD className="font-mono">{p.pan ?? <span className="font-sans text-muted-foreground">Unregistered</span>}</TD>
                        <TD className="text-[0.8125rem]">
                          {p.gstins.length === 0 ? (
                            <span className="text-muted-foreground">None</span>
                          ) : (
                            p.gstins.map((g) => (
                              <div key={g.id} className={g.active && !g.cancelledFrom ? "" : "text-muted-foreground"}>
                                <code>{g.gstin}</code> from {g.validFrom}
                                {g.cancelledFrom && `, cancelled from ${g.cancelledFrom}`}
                                {!g.active && " (inactive)"}
                              </div>
                            ))
                          )}
                        </TD>
                        <TD>{p.active ? <Badge tone="success">Active</Badge> : <Badge tone="neutral">Inactive</Badge>}</TD>
                        <TD>
                          <div className="flex flex-wrap justify-end gap-1">
                            {d.canApprove && p.approval === "pending" && !p.submittedByYou && (
                              <>
                                <Button size="sm" onClick={() => setDeciding({ party: p, approve: true })}>
                                  Approve {p.code}
                                </Button>
                                <Button variant="ghost" size="sm" onClick={() => setDeciding({ party: p, approve: false })}>
                                  Reject
                                </Button>
                              </>
                            )}
                            {d.can.edit && p.approval === "rejected" && (
                              <Button variant="ghost" size="sm" loading={resubmit.isPending} onClick={() => resubmit.mutate(p)}>
                                Send again
                              </Button>
                            )}
                            {d.can.edit && (
                              <Button variant="ghost" size="sm" aria-label={`Edit ${p.code}`} onClick={() => setEditing(p)}>
                                <Pencil />
                                Edit
                              </Button>
                            )}
                            <Button variant="ghost" size="sm" aria-label={`Details of ${p.code}`} onClick={() => setDetails(p)}>
                              Details
                            </Button>
                            <Button variant="ghost" size="sm" aria-label={`Aliases of ${p.code}`} onClick={() => setAliases(p)}>
                              Aliases
                            </Button>
                            <Button variant="ghost" size="icon-sm" aria-label={`Accounts of ${p.code}`} onClick={() => setAccounts(p)}>
                              <Users className="text-muted-foreground" />
                            </Button>
                            <Button variant="ghost" size="icon-sm" aria-label={`Ledger of ${p.code}`} onClick={() => setLedger(p)}>
                              <BookOpen className="text-muted-foreground" />
                            </Button>
                            <Button variant="ghost" size="icon-sm" aria-label={`History of ${p.code}`} onClick={() => setHistory(p)}>
                              <History className="text-muted-foreground" />
                            </Button>
                          </div>
                        </TD>
                      </TR>
                    ))}
                  </tbody>
                </Table>
              )}
            </Card>
            {d.total > d.pageSize && (
              <div className="flex items-center justify-end gap-2 text-[0.8125rem] text-muted-foreground">
                Page {d.page} of {Math.ceil(d.total / d.pageSize)}
                <Button variant="ghost" size="icon-sm" aria-label="Previous page" disabled={page <= 1} onClick={() => setPage(page - 1)}>
                  <ChevronLeft />
                </Button>
                <Button variant="ghost" size="icon-sm" aria-label="Next page" disabled={page * d.pageSize >= d.total} onClick={() => setPage(page + 1)}>
                  <ChevronRight />
                </Button>
              </div>
            )}
          </>
        )}
      </Loaded>
      {editing === "new" && <NewPartyDialog onClose={() => setEditing(null)} />}
      {editing && editing !== "new" && <EditPartyDialog party={editing} onClose={() => setEditing(null)} />}
      {history && <PartyHistoryDialog party={history} onClose={() => setHistory(null)} />}
      {accounts && <PartyAccountsDialog party={accounts} onClose={() => setAccounts(null)} />}
      {details && <PartyDetailsDialog party={details} onClose={() => setDetails(null)} />}
      {aliases && <PartyAliasDialog party={aliases} onClose={() => setAliases(null)} />}
      {ledger && <PartyLedgerDialog party={ledger} onClose={() => setLedger(null)} />}
      {deciding && <PartyDecisionDialog party={deciding.party} approve={deciding.approve} onClose={() => setDeciding(null)} />}
    </div>
  );
}

type Reg = { gstin: string; validFrom: string };

function NewPartyDialog({ onClose }: { onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const identity = useRequestIdentity();
  const [code, setCode] = useState("");
  const [legalName, setLegalName] = useState("");
  const [tradeName, setTradeName] = useState("");
  const [pan, setPan] = useState("");
  const [regs, setRegs] = useState<Reg[]>([]);
  const save = useMutation({
    mutationFn: () => {
      assertRequestIdentity(true, identity.key);
      return call<{ id: string; code: string }>("parties", "POST", { code, legalName, tradeName, pan, gstins: regs }, { "Idempotency-Key": identity.key });
    },
    onSuccess: (r) => {
      toast.success(`${legalName} added as ${r.code}. A master approver approves it next.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["code", "legalName", "tradeName", "pan", "gstins", ...regs.flatMap((_, i) => [`gstins.${i}.gstin`, `gstins.${i}.validFrom`])]);
  const panFromGstin = !pan && regs[0] && /^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z]/.test(regs[0].gstin) ? regs[0].gstin.slice(2, 12) : null;
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title="Add a party"
      description="Search first: a party with the same PAN already exists if the server says so. Nothing is merged by name."
      className="max-w-xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="party-form" type="submit" loading={save.isPending}>
            Add party
          </Button>
        </>
      }
    >
      <form
        id="party-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <div className="grid gap-4 sm:grid-cols-[9rem_minmax(0,1fr)]">
          <Field label="Code" htmlFor="pt-code" error={errors.code} hint="Blank for the next number">
            <Input id="pt-code" className="font-mono uppercase" maxLength={20} placeholder="PTY00001" value={code} onChange={(e) => setCode(e.target.value.toUpperCase())} />
          </Field>
          <Field label="Legal name" htmlFor="pt-legal" error={errors.legalName} hint="As on the PAN or GST certificate.">
            <Input id="pt-legal" required maxLength={120} value={legalName} onChange={(e) => setLegalName(e.target.value)} />
          </Field>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Trade name" htmlFor="pt-trade" error={errors.tradeName} hint="Optional.">
            <Input id="pt-trade" maxLength={120} value={tradeName} onChange={(e) => setTradeName(e.target.value)} />
          </Field>
          <Field
            label="PAN"
            htmlFor="pt-pan"
            error={errors.pan ?? (pan && !panPattern.test(pan) ? "5 letters, 4 digits and a letter, like ABCPE1234F." : undefined)}
            hint="Blank only for an unregistered party with no GSTIN."
          >
            <Input id="pt-pan" className="font-mono uppercase" maxLength={10} value={pan} onChange={(e) => setPan(e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, ""))} />
            {panFromGstin && (
              <Button type="button" variant="link" size="sm" className="px-0" onClick={() => setPan(panFromGstin)}>
                Use PAN {panFromGstin} from the GSTIN
              </Button>
            )}
          </Field>
        </div>
        <fieldset className="space-y-3 rounded-lg border p-3">
          <legend className="px-1 text-sm font-medium">GST registrations</legend>
          {regs.length === 0 && <p className="text-[0.8125rem] text-muted-foreground">None. Add one for each state the party is registered in.</p>}
          {regs.map((r, i) => (
            <div key={i} className="grid items-start gap-3 sm:grid-cols-[minmax(0,1fr)_10rem_auto]">
              <Field label={`GSTIN ${i + 1}`} htmlFor={`pt-g-${i}`} error={errors[`gstins.${i}.gstin`] ?? (r.gstin.length === 15 ? (gstinHint(r.gstin) ?? undefined) : undefined)}>
                <Input
                  id={`pt-g-${i}`}
                  className="font-mono uppercase"
                  maxLength={15}
                  value={r.gstin}
                  onChange={(e) => setRegs((x) => x.map((y, j) => (j === i ? { ...y, gstin: e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, "") } : y)))}
                />
              </Field>
              <Field label="Effective from" htmlFor={`pt-d-${i}`} error={errors[`gstins.${i}.validFrom`]}>
                <Input id={`pt-d-${i}`} type="date" value={r.validFrom} onChange={(e) => setRegs((x) => x.map((y, j) => (j === i ? { ...y, validFrom: e.target.value } : y)))} />
              </Field>
              <Button type="button" variant="ghost" size="icon-sm" className="mt-7" aria-label={`Remove GSTIN ${i + 1}`} onClick={() => setRegs((x) => x.filter((_, j) => j !== i))}>
                <Trash2 />
              </Button>
            </div>
          ))}
          <Button type="button" variant="outline" size="sm" onClick={() => setRegs((x) => [...x, { gstin: "", validFrom: "" }])}>
            <Plus />
            Add GSTIN
          </Button>
        </fieldset>
      </form>
    </FormDialog>
  );
}

function EditPartyDialog({ party, onClose }: { party: Party; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [now, setNow] = useState(party);
  const [legalName, setLegalName] = useState(party.legalName);
  const [tradeName, setTradeName] = useState(party.tradeName ?? "");
  const [pan, setPan] = useState(party.pan ?? "");
  const [active, setActive] = useState(party.active);
  const [reg, setReg] = useState<Reg>({ gstin: "", validFrom: "" });
  const [cancel, setCancel] = useState<{ g: PartyGSTIN; date: string } | null>(null);
  const save = useMutation({
    mutationFn: () => call<Party>(`parties/${now.id}`, "PUT", { legalName, tradeName, pan, isActive: active, version: now.version }),
    onSuccess: (p) => {
      toast.success(p.approval === "pending" && now.approval !== "pending" ? `${p.code} saved and sent for approval.` : `${p.code} saved.`);
      refresh();
      onClose();
    },
  });
  const addReg = useMutation({
    mutationFn: () => call<Party>(`parties/${now.id}/gstins`, "POST", { ...reg, version: now.version }),
    onSuccess: (p) => {
      toast.success(`${reg.gstin} added. ${p.code} waits for approval.`);
      setNow(p);
      setReg({ gstin: "", validFrom: "" });
      refresh();
    },
  });
  const changeReg = useMutation({
    mutationFn: (v: { g: PartyGSTIN; body: Record<string, unknown> }) => call<Party>(`parties/${now.id}/gstins/${v.g.id}`, "PUT", { ...v.body, version: now.version }),
    onSuccess: (p) => {
      setNow(p);
      setCancel(null);
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const errors = fieldErrors(save.error);
  const regErrors = fieldErrors(addReg.error);
  const general = formError(save.error, ["legalName", "tradeName", "pan"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Edit ${now.code}`}
      description="A new legal name, PAN or registration goes to a master approver again."
      className="max-w-xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="party-edit" type="submit" loading={save.isPending}>
            Save
          </Button>
        </>
      }
    >
      <form
        id="party-edit"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <Field label="Legal name" htmlFor="pe-legal" error={errors.legalName}>
          <Input id="pe-legal" maxLength={120} value={legalName} onChange={(e) => setLegalName(e.target.value)} />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Trade name" htmlFor="pe-trade" error={errors.tradeName}>
            <Input id="pe-trade" maxLength={120} value={tradeName} onChange={(e) => setTradeName(e.target.value)} />
          </Field>
          <Field label="PAN" htmlFor="pe-pan" error={errors.pan} hint={now.gstins.length > 0 ? "Fixed: the registrations carry it." : undefined}>
            <Input
              id="pe-pan"
              className="font-mono uppercase"
              maxLength={10}
              disabled={now.gstins.length > 0}
              value={pan}
              onChange={(e) => setPan(e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, ""))}
            />
          </Field>
        </div>
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} />
          Active
        </label>
      </form>
      <div className="mt-4 space-y-3 rounded-lg border p-3">
        <div className="text-sm font-medium">GST registrations</div>
        {now.gstins.length === 0 && <p className="text-[0.8125rem] text-muted-foreground">None.</p>}
        <ul className="divide-y text-sm" aria-label="GST registrations">
          {now.gstins.map((g) => (
            <li key={g.id} className="flex flex-wrap items-center justify-between gap-2 py-1.5">
              <span className={g.active ? "" : "text-muted-foreground"}>
                <code>{g.gstin}</code> from {g.validFrom}
                {g.cancelledFrom && `, cancelled from ${g.cancelledFrom}`}
                {!g.active && " (inactive)"}
              </span>
              <span className="flex gap-1">
                {!g.cancelledFrom && g.active && (
                  <Button variant="ghost" size="sm" onClick={() => setCancel({ g, date: "" })}>
                    Record cancellation
                  </Button>
                )}
                <Button variant="ghost" size="sm" onClick={() => changeReg.mutate({ g, body: { isActive: !g.active } })}>
                  {g.active ? "Entered by mistake" : "Make active"}
                </Button>
              </span>
            </li>
          ))}
        </ul>
        {cancel && (
          <form
            className="flex flex-wrap items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              changeReg.mutate({ g: cancel.g, body: { cancelledFrom: cancel.date } });
            }}
          >
            <Field label={`${cancel.g.gstin} cancelled from`} htmlFor="pe-cancel" hint="From the cancellation order. Recorded once, never rewritten.">
              <Input id="pe-cancel" type="date" value={cancel.date} onChange={(e) => setCancel({ ...cancel, date: e.target.value })} />
            </Field>
            <Button type="submit" size="sm" loading={changeReg.isPending}>
              Record
            </Button>
          </form>
        )}
        {(now.pan || pan) && (
          <form
            className="grid items-end gap-2 sm:grid-cols-[minmax(0,1fr)_10rem_auto]"
            onSubmit={(e) => {
              e.preventDefault();
              addReg.mutate();
            }}
          >
            <Field label="New GSTIN" htmlFor="pe-gstin" error={regErrors.gstin ?? (reg.gstin.length === 15 ? (gstinHint(reg.gstin) ?? undefined) : undefined)}>
              <Input id="pe-gstin" className="font-mono uppercase" maxLength={15} value={reg.gstin} onChange={(e) => setReg({ ...reg, gstin: e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, "") })} />
            </Field>
            <Field label="Effective from" htmlFor="pe-from" error={regErrors.validFrom}>
              <Input id="pe-from" type="date" value={reg.validFrom} onChange={(e) => setReg({ ...reg, validFrom: e.target.value })} />
            </Field>
            <Button type="submit" size="sm" loading={addReg.isPending}>
              <Plus />
              Add
            </Button>
          </form>
        )}
      </div>
    </FormDialog>
  );
}

function PartyDecisionDialog({ party, approve, onClose }: { party: Party; approve: boolean; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [reason, setReason] = useState("");
  const decide = useMutation({
    mutationFn: () => call<Party>(`parties/${party.id}/${approve ? "approve" : "reject"}`, "POST", { version: party.version, reason }),
    onSuccess: () => {
      toast.success(approve ? `${party.code} approved.` : `${party.code} rejected.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(decide.error);
  const general = formError(decide.error, ["reason"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !decide.isPending && onClose()}
      title={approve ? `Approve ${party.code}?` : `Reject ${party.code}?`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="party-decide" type="submit" variant={approve ? "primary" : "destructive"} loading={decide.isPending}>
            {approve ? "Approve" : "Reject"}
          </Button>
        </>
      }
    >
      <form
        id="party-decide"
        className="space-y-3 text-sm"
        onSubmit={(e) => {
          e.preventDefault();
          decide.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <p>
          {party.legalName}
          {party.pan ? ` · PAN ${party.pan}` : " · unregistered"}
          {party.gstins.length > 0 && ` · ${party.gstins.map((g) => g.gstin).join(", ")}`}
        </p>
        {approve ? (
          <p className="text-muted-foreground">Check the PAN and GST certificates before approving.</p>
        ) : (
          <Field label="Reason" htmlFor="party-reason" error={errors.reason} hint="The person who sent it sees this.">
            <Input id="party-reason" maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} />
          </Field>
        )}
      </form>
    </FormDialog>
  );
}

function PartyHistoryDialog({ party, onClose }: { party: Party; onClose: () => void }) {
  const query = useMasters<{ history: UnitHistoryEntry[] }>(`parties/${party.id}/history`);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`History of ${party.code}`}
      description="Changes made from any company of the group, newest first."
      footer={
        <Button variant="ghost" onClick={onClose}>
          Close
        </Button>
      }
    >
      <Loaded query={query} rows={3}>
        {(d) =>
          d.history.length === 0 ? (
            <p className="text-sm text-muted-foreground">No changes yet.</p>
          ) : (
            <ul className="space-y-3 text-sm">
              {d.history.map((e, i) => (
                <li key={i} className="space-y-0.5">
                  <div className="font-medium">
                    {PARTY_ACTION[e.action] ?? e.action} <span className="font-normal">{partyChanges(e.action, e.details).join(", ")}</span>
                  </div>
                  <div className="text-[0.8125rem] text-muted-foreground">
                    {new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(new Date(e.at))}
                    {e.userName ? ` · ${e.userName}` : ""}
                    {e.company ? ` · from ${e.company}` : ""}
                  </div>
                </li>
              ))}
            </ul>
          )
        }
      </Loaded>
    </FormDialog>
  );
}

const roleWord = { customer: "customer", supplier: "supplier" } as const;

/**
 * PARTY-02: this company's active customers or suppliers that have a GSTIN and are not linked yet,
 * each with the party whose PAN its GSTIN carries. Nothing is linked by name, and nothing is linked
 * until a person presses Link and confirms. A GSTIN that is not one of the party's registrations
 * (PAN only) needs a master approver of parties.
 */
function AccountReview({ role }: { role: "customer" | "supplier" }) {
  const [q, setQ] = useState("");
  const query = useMasters<AccountReviewResponse>(`parties/account-review?role=${role}&q=${encodeURIComponent(q.trim())}`);
  const [linking, setLinking] = useState<ReviewAccount | null>(null);
  const word = roleWord[role];
  return (
    <div className="space-y-4">
      <Input type="search" aria-label={`Search ${word}s`} placeholder="Search code, name or GSTIN" className="h-8 w-56" maxLength={60} value={q} onChange={(e) => setQ(e.target.value)} />
      <Loaded query={query}>
        {(d) => (
          <>
            <p className="text-[0.8125rem] text-muted-foreground">
              {d.total} {word}s of this company with a GSTIN are not linked. A party is offered only when the GSTIN carries its PAN.
              {!d.canLink && ` Linking needs the right to edit this company's ${word}s.`}
            </p>
            <Card className="overflow-hidden">
              {d.accounts.length === 0 ? (
                <EmptyState icon={<Link2 />} title="Nothing to link">
                  Every active {word} of this company with a GSTIN is linked.
                </EmptyState>
              ) : (
                <Table>
                  <THead>
                    <tr>
                      <TH className="w-28">Code</TH>
                      <TH>Name</TH>
                      <TH>GSTIN</TH>
                      <TH>Party</TH>
                      <TH className="w-24">
                        <span className="sr-only">Actions</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {d.accounts.map((a) => {
                      const c = a.candidate;
                      const allowed = d.canLink && c !== null && (c.match === "gstin" || d.canConfirmPAN);
                      return (
                        <TR key={a.id} data-account={a.code}>
                          <TD className="font-mono font-medium">{a.code}</TD>
                          <TD>{a.name}</TD>
                          <TD className="font-mono">{a.gstin}</TD>
                          <TD className="text-[0.8125rem]">
                            {c === null ? (
                              <span className="text-muted-foreground">No approved party with this PAN</span>
                            ) : (
                              <>
                                {c.code} · {c.name}
                                <div className="text-muted-foreground">
                                  {c.match === "gstin" ? "GSTIN is a registration of this party" : "Only the PAN matches; a master approver confirms"}
                                </div>
                              </>
                            )}
                          </TD>
                          <TD>
                            {allowed && (
                              <Button variant="ghost" size="sm" onClick={() => setLinking(a)}>
                                Link
                              </Button>
                            )}
                          </TD>
                        </TR>
                      );
                    })}
                  </tbody>
                </Table>
              )}
            </Card>
          </>
        )}
      </Loaded>
      {linking && <AccountLinkDialog role={role} account={linking} onClose={() => setLinking(null)} />}
    </div>
  );
}

function AccountLinkDialog({ role, account, onClose }: { role: "customer" | "supplier"; account: ReviewAccount; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const party = account.candidate!;
  const save = useMutation({
    mutationFn: () => call(`parties/${party.id}/accounts`, "POST", { role, accountId: account.id }),
    onSuccess: () => {
      toast.success(`${account.code} is linked to ${party.code}.`);
      refresh();
      onClose();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={`Link ${account.code} to ${party.code}?`}
      confirmLabel="Link"
      loading={save.isPending}
      onConfirm={() => save.mutate()}
    >
      {party.match === "pan" && (
        <p>
          {account.gstin} is not one of the registrations of {party.code}; only its PAN matches. You confirm that this {roleWord[role]} is {party.name}.
        </p>
      )}
      <p>The {roleWord[role]}&apos;s code, credit days, balance and documents stay with this company. Its GSTIN must keep carrying the party&apos;s PAN.</p>
    </ConfirmDialog>
  );
}

/**
 * PARTY-02: a party's roles: its customer and supplier accounts in every company of the group.
 * PARTY-03: each account's posted balance beside it, company by company, never netted; shown only for
 * companies whose ledgers the user may read.
 */
function PartyAccountsDialog({ party, onClose }: { party: Party; onClose: () => void }) {
  const query = useMasters<PartyAccountsResponse>(`parties/${party.id}/accounts`);
  const balances = useMasters<PartyBalancesResponse>(`parties/${party.id}/balances`);
  const { perms } = useCompany();
  const canMake = party.approval === "approved" && party.active && (can(perms, "sales.customer", "CREATE") || can(perms, "purchase.supplier", "CREATE"));
  const balanceOf = (role: string, id: string) => balances.data?.balances.find((b) => b.role === role && b.id === id);
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={`Accounts of ${party.code}`} footer={<Button variant="ghost" onClick={onClose}>Close</Button>}>
      <Loaded query={query}>
        {(d) =>
          d.accounts.length === 0 ? (
            <p className="text-[0.8125rem] text-muted-foreground">No company has linked a customer or supplier to {party.code} yet.</p>
          ) : (
            <div className="space-y-2">
              <p className="text-[0.8125rem]">
                {[d.customer && "Customer", d.supplier && "Supplier"].filter(Boolean).join(" and ") || "No active role"} in the group. Each company keeps its own account and balance.
              </p>
              <Table>
                <THead>
                  <tr>
                    <TH>Company</TH>
                    <TH>Role</TH>
                    <TH>Account</TH>
                    <TH>GSTIN</TH>
                    <TH>Balance</TH>
                  </tr>
                </THead>
                <tbody>
                  {d.accounts.map((a) => (
                    <TR key={a.role + a.id} data-account={a.code}>
                      <TD>{a.companyCode} · {a.companyName}</TD>
                      <TD>{a.role === "customer" ? "Customer" : "Supplier"}{!a.active && " (inactive)"}</TD>
                      <TD>
                        <span className="font-mono">{a.code}</span> · {a.name}
                      </TD>
                      <TD className="font-mono">{a.gstin ?? "None"}</TD>
                      <TD className="text-[0.8125rem] tabular-nums">
                        {(() => {
                          const b = balanceOf(a.role, a.id);
                          return b ? balanceWords(a.role, b.balance) : <span className="text-muted-foreground">Not shown</span>;
                        })()}
                      </TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
              <p className="text-[0.8125rem] text-muted-foreground">
                Balances are posted entries of each company and are never set off against each other.
                {balances.data && balances.data.hiddenCompanies > 0 &&
                  ` ${balances.data.hiddenCompanies} ${balances.data.hiddenCompanies === 1 ? "company is" : "companies are"} not shown, because reading their ledgers needs the right there.`}
              </p>
            </div>
          )
        }
      </Loaded>
      {canMake && <NewAccountForm party={party} />}
    </FormDialog>
  );
}

/**
 * PARTY-04: the party's ledger across the group. Each line starts with its company code; each company
 * keeps its own opening, running and closing balance, and nothing is set off across companies. The
 * period defaults to the financial year so far.
 */
function PartyLedgerDialog({ party, onClose }: { party: Party; onClose: () => void }) {
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const params = new URLSearchParams();
  if (from) params.set("from", from);
  if (to) params.set("to", to);
  const query = useMasters<PartyLedgerResponse>(`parties/${party.id}/ledger${params.size ? `?${params}` : ""}`);
  const { companyId } = useCompany();
  const download = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/masters/parties/${party.id}/ledger/export?${params}`, null),
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={`Ledger of ${party.code}`} className="sm:max-w-4xl" footer={<Button variant="ghost" onClick={onClose}>Close</Button>}>
      <div className="flex flex-wrap gap-3">
        <Field label="From" htmlFor="party-ledger-from">
          <Input id="party-ledger-from" type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
        </Field>
        <Field label="To" htmlFor="party-ledger-to">
          <Input id="party-ledger-to" type="date" value={to} onChange={(e) => setTo(e.target.value)} />
        </Field>
        <Button variant="ghost" className="self-end" loading={download.isPending} onClick={() => download.mutate()}>
          <Download />
          Download CSV
        </Button>
      </div>
      <Loaded query={query}>
        {(d) =>
          d.accounts.length === 0 ? (
            <p className="text-[0.8125rem] text-muted-foreground">
              {d.hiddenCompanies > 0 ? "Reading these companies' ledgers needs the right there." : `No company has linked a customer or supplier to ${party.code} yet.`}
            </p>
          ) : (
            <div className="space-y-3">
              <p className="text-[0.8125rem] text-muted-foreground">
                {d.from} to {d.to}. Each company keeps its own balance; nothing is set off across companies.
                {d.hiddenCompanies > 0 && ` ${d.hiddenCompanies} ${d.hiddenCompanies === 1 ? "company is" : "companies are"} not shown, because reading their ledgers needs the right there.`}
              </p>
              <Table>
                <THead>
                  <tr>
                    <TH>Company</TH>
                    <TH>Account</TH>
                    <TH className="text-right">Opening</TH>
                    <TH className="text-right">Closing</TH>
                  </tr>
                </THead>
                <tbody>
                  {d.accounts.map((a) => (
                    <TR key={a.companyCode + a.role + a.code} data-ledger-account={a.companyCode}>
                      <TD className="font-mono">{a.companyCode}</TD>
                      <TD>
                        {a.role === "customer" ? "Customer" : "Supplier"} {a.code} · {a.name}
                      </TD>
                      <TD className="text-right tabular-nums">{balanceWords(a.role, a.opening)}</TD>
                      <TD className="text-right tabular-nums">{balanceWords(a.role, a.closing)}</TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
              {(d.groupTotals ?? []).length > 0 && (
                <Table aria-label="Totals">
                  <THead>
                    <tr>
                      <TH>Totals</TH>
                      <TH className="text-right">Opening</TH>
                      <TH className="text-right">Debit</TH>
                      <TH className="text-right">Credit</TH>
                      <TH className="text-right">Closing</TH>
                    </tr>
                  </THead>
                  <tbody>
                    {(d.companyTotals ?? []).map((t) => (
                      <TR key={`${t.companyCode}/${t.role}`} data-ledger-total={`${t.companyCode}/${t.role}`}>
                        <TD>
                          <span className="font-mono">{t.companyCode}</span> {t.role === "customer" ? "Customer" : "Supplier"} accounts ({t.accounts})
                        </TD>
                        <TD className="text-right tabular-nums">{balanceWords(t.role, t.opening)}</TD>
                        <TD className="text-right tabular-nums">{t.debit}</TD>
                        <TD className="text-right tabular-nums">{t.credit}</TD>
                        <TD className="text-right tabular-nums">{balanceWords(t.role, t.closing)}</TD>
                      </TR>
                    ))}
                    {(d.groupTotals ?? []).map((t) => (
                      <TR key={`all/${t.role}`} data-ledger-total={`all/${t.role}`} className="font-medium">
                        <TD>All companies shown, {t.role === "customer" ? "customer" : "supplier"} side</TD>
                        <TD className="text-right tabular-nums">{balanceWords(t.role, t.opening)}</TD>
                        <TD className="text-right tabular-nums">{t.debit}</TD>
                        <TD className="text-right tabular-nums">{t.credit}</TD>
                        <TD className="text-right tabular-nums">{balanceWords(t.role, t.closing)}</TD>
                      </TR>
                    ))}
                  </tbody>
                </Table>
              )}
              {d.lines.length === 0 ? (
                <p className="text-[0.8125rem] text-muted-foreground">No posted entries in this period.</p>
              ) : (
                <Table>
                  <THead>
                    <tr>
                      <TH>Date</TH>
                      <TH>Company</TH>
                      <TH>Voucher</TH>
                      <TH>Type</TH>
                      <TH>Narration</TH>
                      <TH className="text-right">Debit</TH>
                      <TH className="text-right">Credit</TH>
                      <TH className="text-right">Balance</TH>
                    </tr>
                  </THead>
                  <tbody>
                    {d.lines.map((l, i) => (
                      <TR key={i} data-ledger-line={l.companyCode}>
                        <TD className="tabular-nums">{l.date}</TD>
                        <TD className="font-mono">{l.companyCode}</TD>
                        <TD className="font-mono">{l.number || "-"}</TD>
                        <TD>{l.type ?? l.source}</TD>
                        <TD>{l.narration}</TD>
                        <TD className="text-right tabular-nums">{Number(l.debit) ? l.debit : ""}</TD>
                        <TD className="text-right tabular-nums">{Number(l.credit) ? l.credit : ""}</TD>
                        <TD className="text-right tabular-nums">{l.balance}</TD>
                      </TR>
                    ))}
                  </tbody>
                </Table>
              )}
              {d.truncated && <Alert tone="info">Only the first 1,000 lines are shown. Choose a shorter period to see the rest.</Alert>}
            </div>
          )
        }
      </Loaded>
    </FormDialog>
  );
}

/**
 * PARTY-05: make this company's own customer or supplier from the party, with its legal name and one
 * active registration, linked at once. Code and credit days stay the company's.
 */
function NewAccountForm({ party }: { party: Party }) {
  const { perms } = useCompany();
  const roles = (["customer", "supplier"] as const).filter((r) => can(perms, r === "customer" ? "sales.customer" : "purchase.supplier", "CREATE"));
  // DUET-FIX 09: the server's rule, on the Indian day: active, already valid, not cancelled by today.
  const today = todayIST();
  const regs = party.gstins.filter((g) => g.active && g.validFrom <= today && (!g.cancelledFrom || g.cancelledFrom > today));
  const [role, setRole] = useState<"customer" | "supplier">(roles[0]);
  const [gstinId, setGstinId] = useState(regs[0]?.id ?? "");
  const [days, setDays] = useState("30");
  const { call, refresh } = useMastersCall();
  const save = useMutation({
    mutationFn: () => call<{ code: string }>(`parties/${party.id}/accounts/new`, "POST", { role, gstinId, creditDays: Number(days) }),
    onSuccess: (r) => {
      toast.success(`${roleWord[role] === "customer" ? "Customer" : "Supplier"} ${r.code} made from ${party.code} in this company.`);
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (regs.length === 0) {
    return <p className="text-[0.8125rem] text-muted-foreground">{party.code} has no GST registration in effect today, so no account can be made from it here.</p>;
  }
  return (
    <div className="space-y-2 border-t pt-3">
      <p className="text-[0.8125rem] font-medium">Make an account in this company</p>
      <div className="flex flex-wrap items-end gap-3">
        <Field label="As" htmlFor="party-new-role">
          <Select id="party-new-role" value={role} onChange={(e) => setRole(e.target.value as "customer" | "supplier")}>
            {roles.map((r) => (
              <option key={r} value={r}>
                {r === "customer" ? "Customer" : "Supplier"}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Registration" htmlFor="party-new-gstin">
          <Select id="party-new-gstin" value={gstinId} onChange={(e) => setGstinId(e.target.value)}>
            {regs.map((g) => (
              <option key={g.id} value={g.id}>
                {g.gstin}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Credit days" htmlFor="party-new-days">
          <Input id="party-new-days" type="number" min={0} max={365} className="w-24" value={days} onChange={(e) => setDays(e.target.value)} />
        </Field>
        <Button loading={save.isPending} onClick={() => save.mutate()}>
          Make {role}
        </Button>
      </div>
    </div>
  );
}


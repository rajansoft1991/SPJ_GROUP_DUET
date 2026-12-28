"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { History, Plus, Tags } from "lucide-react";
import { toast } from "sonner";
import { PARTY_ACTION, partyChanges, useMasters, useMastersCall, type PartiesResponse, type UnitHistoryEntry } from "@/lib/masters";
import { formatIST } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { Loaded, Segmented, fieldErrors, formError } from "@/components/admin/shared";

/*
 * T21: reviewed party aliases. An approved alias is another name to find a party by. It never
 * merges parties, moves a PAN or GSTIN, or changes a saved document.
 */

type Scope = "group" | "company";
type Status = "pending" | "approved" | "rejected" | "retired";
type Alias = {
  id: string; partyId: string; partyCode: string; partyName: string; alias: string; scope: Scope; note: string | null; status: Status;
  proposedBy: string; proposedByYou: boolean; decidedBy: string | null; rejectionReason: string | null; version: number;
};
type Rights = { proposeGroup: boolean; proposeCompany: boolean; decideGroup: boolean; decideCompany: boolean };
type AliasParty = { id: string; code: string; legalName: string };
type Decision = "approve" | "reject" | "retire";

const STATUS: Record<Status, { label: string; tone: "warning" | "success" | "danger" | "neutral" }> = {
  pending: { label: "Waiting for review", tone: "warning" },
  approved: { label: "Approved", tone: "success" },
  rejected: { label: "Rejected", tone: "danger" },
  retired: { label: "Retired", tone: "neutral" },
};
const SCOPE: Record<Scope, string> = { group: "Whole group", company: "This company only" };
const DECISION: Record<Decision, { title: string; done: string }> = {
  approve: { title: "Approve", done: "approved" },
  reject: { title: "Reject", done: "rejected" },
  retire: { title: "Retire", done: "retired" },
};

export function PartyAliasReview({ party }: { party?: AliasParty }) {
  const [status, setStatus] = useState<"" | Status>("");
  const [q, setQ] = useState("");
  const params = new URLSearchParams({ status, q: q.trim() });
  if (party) params.set("party", party.id);
  const query = useMasters<{ aliases: Alias[]; can: Rights }>(`parties/aliases?${params}`);
  const [proposing, setProposing] = useState(false);
  const [deciding, setDeciding] = useState<{ alias: Alias; what: Decision } | null>(null);
  const [history, setHistory] = useState<Alias | null>(null);
  const can = query.data?.can;
  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">
        An approved alias is another name to search a party by. It does not merge parties, change a PAN or GSTIN, or change saved documents.
      </p>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <Segmented
            label="Alias status"
            value={status}
            onChange={setStatus}
            options={[
              { value: "", label: "All" },
              { value: "pending", label: "Waiting" },
              { value: "approved", label: "Approved" },
              { value: "rejected", label: "Rejected" },
              { value: "retired", label: "Retired" },
            ]}
          />
          <Input type="search" aria-label="Search aliases" placeholder="Search alias or party" className="h-8 w-56" maxLength={60} value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        {can && (can.proposeGroup || can.proposeCompany) && (
          <Button size="sm" onClick={() => setProposing(true)}>
            <Plus /> Propose alias
          </Button>
        )}
      </div>
      <Loaded query={query}>
        {(d) => (
          <Card className="overflow-hidden">
            {d.aliases.length === 0 ? (
              <EmptyState icon={<Tags />} title="No aliases here">
                Proposed aliases appear here for review.
              </EmptyState>
            ) : (
              <Table>
                <THead>
                  <tr>
                    <TH>Alias</TH>
                    <TH>Party</TH>
                    <TH>Used in</TH>
                    <TH>Status</TH>
                    <TH className="text-right">Actions</TH>
                  </tr>
                </THead>
                <tbody>
                  {d.aliases.map((a) => {
                    const decides = a.scope === "group" ? d.can.decideGroup : d.can.decideCompany;
                    return (
                      <TR key={a.id}>
                        <TD>
                          <div className="font-medium">{a.alias}</div>
                          {a.note && <div className="text-[0.8125rem] text-muted-foreground">{a.note}</div>}
                        </TD>
                        <TD>
                          <span className="font-mono text-[0.8125rem]">{a.partyCode}</span> {a.partyName}
                        </TD>
                        <TD>{SCOPE[a.scope]}</TD>
                        <TD>
                          <Badge tone={STATUS[a.status].tone}>{STATUS[a.status].label}</Badge>
                          <div className="text-[0.8125rem] text-muted-foreground">
                            Proposed by {a.proposedBy}
                            {a.decidedBy ? ` · decided by ${a.decidedBy}` : ""}
                          </div>
                          {a.rejectionReason && <div className="text-[0.8125rem] text-muted-foreground">{a.rejectionReason}</div>}
                        </TD>
                        <TD>
                          <div className="flex items-center justify-end gap-1">
                            {a.status === "pending" && decides && !a.proposedByYou && (
                              <>
                                <Button variant="ghost" size="sm" aria-label={`Approve alias ${a.alias}`} onClick={() => setDeciding({ alias: a, what: "approve" })}>
                                  Approve
                                </Button>
                                <Button variant="ghost" size="sm" aria-label={`Reject alias ${a.alias}`} onClick={() => setDeciding({ alias: a, what: "reject" })}>
                                  Reject
                                </Button>
                              </>
                            )}
                            {a.status === "pending" && a.proposedByYou && <span className="text-[0.8125rem] text-muted-foreground">Another approver decides</span>}
                            {a.status === "approved" && decides && (
                              <Button variant="ghost" size="sm" aria-label={`Retire alias ${a.alias}`} onClick={() => setDeciding({ alias: a, what: "retire" })}>
                                Retire
                              </Button>
                            )}
                            <Button variant="ghost" size="icon-sm" aria-label={`History of alias ${a.alias}`} onClick={() => setHistory(a)}>
                              <History className="text-muted-foreground" />
                            </Button>
                          </div>
                        </TD>
                      </TR>
                    );
                  })}
                </tbody>
              </Table>
            )}
          </Card>
        )}
      </Loaded>
      {proposing && can && <ProposeDialog party={party} can={can} onClose={() => setProposing(false)} />}
      {deciding && <DecisionDialog alias={deciding.alias} what={deciding.what} onClose={() => setDeciding(null)} />}
      {history && <HistoryDialog alias={history} onClose={() => setHistory(null)} />}
    </div>
  );
}

export function PartyAliasDialog({ party, onClose }: { party: AliasParty; onClose: () => void }) {
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Aliases of ${party.code} · ${party.legalName}`}
      className="max-w-4xl"
      footer={
        <Button variant="ghost" onClick={onClose}>
          Close
        </Button>
      }
    >
      <PartyAliasReview party={party} />
    </FormDialog>
  );
}

function ProposeDialog({ party, can, onClose }: { party?: AliasParty; can: Rights; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [find, setFind] = useState("");
  const [partyId, setPartyId] = useState(party?.id ?? "");
  const [alias, setAlias] = useState("");
  const [scope, setScope] = useState<Scope>(can.proposeGroup ? "group" : "company");
  const [note, setNote] = useState("");
  const parties = useMasters<PartiesResponse>(`parties?${new URLSearchParams({ status: "active", approval: "approved", q: find.trim(), pageSize: "20" })}`, !party);
  const save = useMutation({
    mutationFn: () => call<Alias>(`parties/${partyId}/aliases`, "POST", { alias, scope, note }),
    onSuccess: (a) => {
      toast.success(`${a.alias} proposed for review.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["alias", "scope", "note"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title="Propose an alias"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="alias-propose" type="submit" loading={save.isPending} disabled={!partyId}>
            Propose
          </Button>
        </>
      }
    >
      <form
        id="alias-propose"
        className="space-y-3 text-sm"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        {!party && (
          <>
            <Field label="Find party" htmlFor="alias-find">
              <Input id="alias-find" type="search" maxLength={60} value={find} onChange={(e) => setFind(e.target.value)} />
            </Field>
            <Field label="Party" htmlFor="alias-party" hint="Only active, approved parties take aliases.">
              <Select id="alias-party" value={partyId} onChange={(e) => setPartyId(e.target.value)}>
                <option value="">Choose a party</option>
                {(parties.data?.parties ?? []).map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.code} · {p.legalName}
                  </option>
                ))}
              </Select>
            </Field>
          </>
        )}
        <Field label="Alias" htmlFor="alias-name" error={errors.alias}>
          <Input id="alias-name" maxLength={120} value={alias} onChange={(e) => setAlias(e.target.value)} />
        </Field>
        <Field label="Used in" htmlFor="alias-scope" error={errors.scope}>
          <Select id="alias-scope" value={scope} onChange={(e) => setScope(e.target.value as Scope)}>
            {can.proposeGroup && <option value="group">{SCOPE.group}</option>}
            {can.proposeCompany && <option value="company">{SCOPE.company}</option>}
          </Select>
        </Field>
        <Field label="Note" htmlFor="alias-note" error={errors.note}>
          <Input id="alias-note" maxLength={200} value={note} onChange={(e) => setNote(e.target.value)} />
        </Field>
      </form>
    </FormDialog>
  );
}

function DecisionDialog({ alias, what, onClose }: { alias: Alias; what: Decision; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [reason, setReason] = useState("");
  const decide = useMutation({
    mutationFn: () => call<Alias>(`parties/${alias.partyId}/aliases/${alias.id}/${what}`, "POST", { version: alias.version, reason }),
    onSuccess: () => {
      toast.success(`${alias.alias} ${DECISION[what].done}.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(decide.error);
  const general = formError(decide.error, what === "approve" ? [] : ["reason"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !decide.isPending && onClose()}
      title={`${DECISION[what].title} alias ${alias.alias}?`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="alias-decide" type="submit" variant={what === "approve" ? "primary" : "destructive"} loading={decide.isPending}>
            {DECISION[what].title}
          </Button>
        </>
      }
    >
      <form
        id="alias-decide"
        className="space-y-3 text-sm"
        onSubmit={(e) => {
          e.preventDefault();
          decide.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <p>
          {alias.partyCode} · {alias.partyName} · {SCOPE[alias.scope]}
        </p>
        {what !== "approve" && (
          <Field label="Reason" htmlFor="alias-reason" error={errors.reason}>
            <Input id="alias-reason" maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} />
          </Field>
        )}
      </form>
    </FormDialog>
  );
}

function HistoryDialog({ alias, onClose }: { alias: Alias; onClose: () => void }) {
  const query = useMasters<{ history: UnitHistoryEntry[] }>(`parties/${alias.partyId}/aliases/${alias.id}/history`);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`History of ${alias.alias}`}
      footer={
        <Button variant="ghost" onClick={onClose}>
          Close
        </Button>
      }
    >
      <Loaded query={query} rows={3}>
        {(d) => (
          <ul className="space-y-3 text-sm">
            {d.history.map((e, i) => (
              <li key={i} className="space-y-0.5">
                <div className="font-medium">
                  {PARTY_ACTION[e.action] ?? e.action} <span className="font-normal">{partyChanges(e.action, e.details).join(", ")}</span>
                </div>
                <div className="text-[0.8125rem] text-muted-foreground">
                  {formatIST(e.at)}
                  {e.userName ? ` · ${e.userName}` : ""}
                  {e.company ? ` · from ${e.company}` : ""}
                </div>
              </li>
            ))}
          </ul>
        )}
      </Loaded>
    </FormDialog>
  );
}

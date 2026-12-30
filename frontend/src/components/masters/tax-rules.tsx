"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { CalendarRange, History, Plus } from "lucide-react";
import { toast } from "sonner";
import { useMasters, useMastersCall, type UnitHistoryEntry } from "@/lib/masters";
import { formatIST } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { Loaded, Segmented, fieldErrors, formError } from "@/components/admin/shared";

/*
 * T40 (MASTER-03): effective-dated GST and TDS references. Nothing is filled in by the product;
 * a super admin enters each one from an approved source. Saved documents keep their own rates.
 */

type Kind = "gst_rate" | "gst_hsn" | "tds_section";
type Rule = {
  id: string; kind: Kind; code: string; entryName: string | null; rate: string; threshold: string | null;
  effectiveFrom: string; effectiveTo: string | null; source: string; status: "active" | "withdrawn"; version: number;
};
type RulesResponse = { rules: Rule[]; gstRates: string[]; tdsSections: string[]; can: { create: boolean; edit: boolean } };

const KIND: Record<Kind, { label: string; help: string }> = {
  gst_hsn: { label: "HSN/SAC default rates", help: "The default GST rate offered on a document dated inside these days." },
  gst_rate: { label: "GST slab validity", help: "From a slab's first window on, documents may use that slab only inside one of its windows." },
  tds_section: { label: "Dated TDS rates", help: "The TDS rate and threshold suggested on a payment dated inside these days. The person paying may still change the rate." },
};
const ACTION: Record<string, string> = {
  "master.tax_rule_created": "Added",
  "master.tax_rule_ended": "Last day changed",
  "master.tax_rule_withdrawn": "Withdrawn",
};

export function TaxRulesPanel({ catalogue }: { catalogue: "hsn-sac" | "tds-sections" }) {
  const [kind, setKind] = useState<Kind>(catalogue === "hsn-sac" ? "gst_hsn" : "tds_section");
  const query = useMasters<RulesResponse>(`tax-rules?kind=${kind}`);
  const [adding, setAdding] = useState(false);
  const [changing, setChanging] = useState<{ rule: Rule; withdraw: boolean } | null>(null);
  const [history, setHistory] = useState<Rule | null>(null);
  const d = query.data;
  return (
    <section className="mt-8 space-y-3" aria-label="Dated tax references">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold">Dated tax references</h2>
          <p className="text-sm text-muted-foreground">{KIND[kind].help} Saved documents keep their own rates.</p>
        </div>
        {d?.can.create && (
          <Button size="sm" onClick={() => setAdding(true)}>
            <Plus /> Add dated reference
          </Button>
        )}
      </div>
      {catalogue === "hsn-sac" && (
        <Segmented
          label="Kind of GST reference"
          value={kind}
          onChange={setKind}
          options={[
            { value: "gst_hsn", label: KIND.gst_hsn.label },
            { value: "gst_rate", label: KIND.gst_rate.label },
          ]}
        />
      )}
      <Loaded query={query}>
        {(r) => (
          <Card className="overflow-hidden">
            {r.rules.length === 0 ? (
              <EmptyState icon={<CalendarRange />} title="No dated references">
                Until one is entered from an approved source, the existing GST slabs and TDS sections apply.
              </EmptyState>
            ) : (
              <Table>
                <THead>
                  <tr>
                    <TH>Code</TH>
                    <TH>Rate</TH>
                    <TH>In effect</TH>
                    <TH>Source</TH>
                    <TH>Status</TH>
                    <TH className="text-right">Actions</TH>
                  </tr>
                </THead>
                <tbody>
                  {r.rules.map((x) => (
                    <TR key={x.id}>
                      <TD>
                        <span className="font-mono text-[0.8125rem]">{x.code}</span>
                        {x.entryName && <div className="text-[0.8125rem] text-muted-foreground">{x.entryName}</div>}
                      </TD>
                      <TD>
                        {x.rate}%{x.threshold && <div className="text-[0.8125rem] text-muted-foreground">{x.threshold}</div>}
                      </TD>
                      <TD>
                        {x.effectiveFrom} to {x.effectiveTo ?? "open"}
                      </TD>
                      <TD>{x.source}</TD>
                      <TD>{x.status === "active" ? <Badge tone="success">Active</Badge> : <Badge tone="neutral">Withdrawn</Badge>}</TD>
                      <TD>
                        <div className="flex items-center justify-end gap-1">
                          {r.can.edit && x.status === "active" && (
                            <>
                              <Button variant="ghost" size="sm" aria-label={`Change last day of ${x.code} from ${x.effectiveFrom}`} onClick={() => setChanging({ rule: x, withdraw: false })}>
                                Last day
                              </Button>
                              <Button variant="ghost" size="sm" aria-label={`Withdraw ${x.code} from ${x.effectiveFrom}`} onClick={() => setChanging({ rule: x, withdraw: true })}>
                                Withdraw
                              </Button>
                            </>
                          )}
                          <Button variant="ghost" size="icon-sm" aria-label={`History of ${x.code} from ${x.effectiveFrom}`} onClick={() => setHistory(x)}>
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
        )}
      </Loaded>
      {adding && d && <AddDialog kind={kind} options={d} onClose={() => setAdding(false)} />}
      {changing && <ChangeDialog rule={changing.rule} withdraw={changing.withdraw} onClose={() => setChanging(null)} />}
      {history && <HistoryDialog rule={history} onClose={() => setHistory(null)} />}
    </section>
  );
}

function AddDialog({ kind, options, onClose }: { kind: Kind; options: RulesResponse; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [f, setF] = useState({ code: "", rate: "", threshold: "", effectiveFrom: "", effectiveTo: "", source: "" });
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF((v) => ({ ...v, [k]: e.target.value }));
  const save = useMutation({
    mutationFn: () => call<Rule>("tax-rules", "POST", { kind, ...f, threshold: f.threshold || null, effectiveTo: f.effectiveTo || null }),
    onSuccess: (r) => {
      toast.success(`Dated reference for ${r.code} added.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["code", "rate", "threshold", "effectiveFrom", "effectiveTo", "source"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={`Add: ${KIND[kind].label}`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="tax-rule-add" type="submit" loading={save.isPending}>
            Add
          </Button>
        </>
      }
    >
      <form
        id="tax-rule-add"
        className="space-y-3 text-sm"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        {kind === "gst_hsn" && (
          <Field label="HSN or SAC code" htmlFor="tr-code" error={errors.code} hint="An active code of this list.">
            <Input id="tr-code" maxLength={8} value={f.code} onChange={set("code")} />
          </Field>
        )}
        {kind === "tds_section" && (
          <Field label="TDS section" htmlFor="tr-code" error={errors.code} hint="The same code must be active in this list.">
            <Select id="tr-code" value={f.code} onChange={set("code")}>
              <option value="">Choose a section</option>
              {options.tdsSections.map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </Select>
          </Field>
        )}
        <Field label="Rate %" htmlFor="tr-rate" error={errors.rate}>
          {kind === "tds_section" ? (
            <Input id="tr-rate" inputMode="decimal" value={f.rate} onChange={set("rate")} />
          ) : (
            <Select id="tr-rate" value={f.rate} onChange={set("rate")}>
              <option value="">Choose a GST slab</option>
              {options.gstRates.map((g) => (
                <option key={g} value={g}>
                  {g}%
                </option>
              ))}
            </Select>
          )}
        </Field>
        {kind === "tds_section" && (
          <Field label="Threshold" htmlFor="tr-threshold" error={errors.threshold}>
            <Input id="tr-threshold" maxLength={120} value={f.threshold} onChange={set("threshold")} />
          </Field>
        )}
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label="First day" htmlFor="tr-from" error={errors.effectiveFrom}>
            <Input id="tr-from" type="date" value={f.effectiveFrom} onChange={set("effectiveFrom")} />
          </Field>
          <Field label="Last day" htmlFor="tr-to" error={errors.effectiveTo} hint="Leave blank while open.">
            <Input id="tr-to" type="date" value={f.effectiveTo} onChange={set("effectiveTo")} />
          </Field>
        </div>
        <Field label="Approved source" htmlFor="tr-source" error={errors.source} hint="Such as the notification number.">
          <Input id="tr-source" maxLength={200} value={f.source} onChange={set("source")} />
        </Field>
      </form>
    </FormDialog>
  );
}

function ChangeDialog({ rule, withdraw, onClose }: { rule: Rule; withdraw: boolean; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [to, setTo] = useState(rule.effectiveTo ?? "");
  const [reason, setReason] = useState("");
  const save = useMutation({
    mutationFn: () => call<Rule>(`tax-rules/${rule.id}`, "PUT", { version: rule.version, withdraw, reason, effectiveTo: withdraw ? null : to || null }),
    onSuccess: () => {
      toast.success(withdraw ? `${rule.code} withdrawn.` : `Last day of ${rule.code} changed.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, withdraw ? ["reason"] : ["effectiveTo", "reason"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={withdraw ? `Withdraw ${rule.code} from ${rule.effectiveFrom}?` : `Last day of ${rule.code}`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="tax-rule-change" type="submit" variant={withdraw ? "destructive" : "primary"} loading={save.isPending}>
            {withdraw ? "Withdraw" : "Save"}
          </Button>
        </>
      }
    >
      <form
        id="tax-rule-change"
        className="space-y-3 text-sm"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        {!withdraw && (
          <Field label="Last day" htmlFor="trc-to" error={errors.effectiveTo} hint="Leave blank while open.">
            <Input id="trc-to" type="date" value={to} onChange={(e) => setTo(e.target.value)} />
          </Field>
        )}
        <Field label="Reason" htmlFor="trc-reason" error={errors.reason}>
          <Input id="trc-reason" maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      </form>
    </FormDialog>
  );
}

function HistoryDialog({ rule, onClose }: { rule: Rule; onClose: () => void }) {
  const query = useMasters<{ history: UnitHistoryEntry[] }>(`tax-rules/${rule.id}/history`);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`History of ${rule.code} from ${rule.effectiveFrom}`}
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
                  {ACTION[e.action] ?? e.action}
                  {typeof e.details.reason === "string" && <span className="font-normal"> · {e.details.reason}</span>}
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

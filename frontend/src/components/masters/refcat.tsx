"use client";

import { TaxRulesPanel } from "./tax-rules";
import { useState } from "react";
import { useParams } from "next/navigation";
import { useMutation } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, Download, History, Pencil, Plus, RotateCcw, Tags, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { api, ApiError, errorMessage } from "@/lib/api";
import { useMasters, useMastersCall } from "@/lib/masters";
import { REF_ACTION, refCode, type RefEntry, type RefListResponse, type RefParent, type RefStatus } from "@/lib/refcat";
import { formatIST } from "@/lib/utils";
import { resolveListDates } from "@/lib/list-dates";
import { confirmLeave, useUnsavedChanges } from "@/lib/unsaved";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { ListDateFilter } from "@/components/documents/list-dates";
import { Loaded, Segmented, fieldErrors, formError } from "@/components/admin/shared";
import { MasterPage } from "./frame";
import { useMasterScope } from "./scope";
import { fieldsOn, labelOf, liveFields } from "@/lib/fields";
import { OrderedFields } from "@/components/documents/ordered-fields";

/**
 * One reference catalogue of the group (Duet D2.2): the same list in every company and from the
 * group itself. A used entry is made inactive, never deleted; an unused one may go to the recycle
 * bin and come back while its code and name are free. The code and the parent cannot change.
 */
/** The page of the catalogue named in the address (/masters/ref/{key}). */
export function RefCatalogueRoute() {
  const { key } = useParams<{ key: string }>();
  return <RefCatalogueView catalogueKey={key} />;
}

export function RefCatalogueView({ catalogueKey }: { catalogueKey: string }) {
  const { href } = useMasterScope();
  const head = useMasters<RefListResponse>(`ref/${catalogueKey}?pageSize=1`);
  const spec = head.data?.catalogue;
  return (
    <MasterPage
      resource={spec?.resource ?? "master.dashboard"}
      title={spec?.title ?? "Reference list"}
      description={spec?.description}
      crumbs={[{ label: "Master Dashboard", href: href("masters") }, { label: spec?.title ?? "Reference list" }]}
    >
      <Loaded query={head}>
        {(d) => (
          <>
            <RefBody spec={d.catalogue} />
            {(d.catalogue.key === "hsn-sac" || d.catalogue.key === "tds-sections") && <TaxRulesPanel key={d.catalogue.key} catalogue={d.catalogue.key} />}
          </>
        )}
      </Loaded>
    </MasterPage>
  );
}

const PAGE = 25;

function RefBody({ spec }: { spec: RefListResponse["catalogue"] }) {
  const { base } = useMasterScope();
  const [status, setStatus] = useState<RefStatus>("active");
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const [parent, setParent] = useState("");
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const dates = resolveListDates({ range, from, to });
  const params = new URLSearchParams({ status, q: q.trim(), page: String(page), pageSize: String(PAGE), from: dates.from, to: dates.to });
  if (parent) params.set("parent", parent);
  const query = useMasters<RefListResponse>(`ref/${spec.key}?${params}`);
  const parents = useMasters<{ parents: RefParent[] }>(`ref/${spec.key}/parents`, !!spec.parent);
  const [editing, setEditing] = useState<RefEntry | "new" | null>(null);
  const [switching, setSwitching] = useState<RefEntry | null>(null);
  const [recycling, setRecycling] = useState<RefEntry | null>(null);
  const [history, setHistory] = useState<RefEntry | null>(null);
  const { call, refresh } = useMastersCall();
  const restore = useMutation({
    mutationFn: (e: RefEntry) => call<RefEntry>(`ref/${spec.key}/${e.id}/restore`, "POST"),
    onSuccess: (e) => {
      toast.success(`${e.code} is back in the list.`);
      refresh();
    },
    onError: (err) => toast.error(errorMessage(err)),
  });

  const download = async () => {
    const p = new URLSearchParams(params);
    p.delete("page");
    p.delete("pageSize");
    try {
      const res = await fetch(`/api/v1${base}/ref/${spec.key}/export?${p}`, { credentials: "include", headers: { "X-Requested-With": "XMLHttpRequest" } });
      if (!res.ok) throw new Error((await res.json().catch(() => null))?.error?.message ?? "The download failed.");
      const url = URL.createObjectURL(await res.blob());
      const a = document.createElement("a");
      a.href = url;
      a.download = `${spec.key}.csv`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <Segmented
            label={`Which ${spec.title.toLowerCase()}`}
            value={status}
            onChange={(v) => {
              setStatus(v);
              setPage(1);
            }}
            options={[
              { value: "active", label: "Active" },
              { value: "inactive", label: "Inactive" },
              { value: "deleted", label: "Recycle bin" },
              { value: "all", label: "All" },
            ]}
          />
          <Input
            type="search"
            aria-label={`Search ${spec.title.toLowerCase()}`}
            placeholder={spec.key === "districts" ? "Search code, short code, LGD code or name" : "Search code, name or other name"}
            className="h-8 w-56"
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
          {spec.parent && (
            <Select
              aria-label="Filter by parent"
              className="h-8 w-56"
              value={parent}
              onChange={(e) => {
                setParent(e.target.value);
                setPage(1);
              }}
            >
              <option value="">Every parent</option>
              {parents.data?.parents.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.code} · {p.name}
                </option>
              ))}
            </Select>
          )}
        </div>
        <div className="flex gap-2">
          {query.data?.can.download && (
            <Button variant="outline" onClick={download}>
              <Download />
              CSV
            </Button>
          )}
          {query.data?.can.create && (
            <Button onClick={() => setEditing("new")}>
              <Plus />
              Add {spec.noun}
            </Button>
          )}
        </div>
      </div>
      <Loaded query={query}>
        {(d) => {
          const pages = Math.max(1, Math.ceil(d.total / d.pageSize));
          return (
            <>
              <Card className="overflow-x-auto">
                {d.entries.length === 0 ? (
                  <EmptyState icon={<Tags />} title={`No ${spec.title.toLowerCase()} here`}>
                    {q.trim() || parent ? "Nothing matches the search." : status === "deleted" ? "The recycle bin is empty." : "The list is empty."}
                  </EmptyState>
                ) : (
                  <Table>
                    <THead>
                      <tr>
                        <TH className="w-40">Actions</TH>
                        <TH className="w-12">Sr</TH>
                        {fieldsOn(liveFields("reference-catalogues"), "list", { parent: !!spec.parent, catalogue: spec.key }).flatMap((f) => {
                          const head = (
                            <TH key={f.key} className={f.key === "code" ? "w-32" : undefined} data-field={f.key}>
                              {f.label}
                            </TH>
                          );
                          if (f.key !== "name") return [head];
                          return [head, spec.refLabel ? <TH key="ref">{spec.refLabel}</TH> : null];
                        })}
                        <TH>Entry by and at</TH>
                        <TH>Updated by and at</TH>
                      </tr>
                    </THead>
                    <tbody>
                      {d.entries.map((e, i) => (
                        <TR key={e.id} data-entry={e.code}>
                          <TD>
                            <div className="flex gap-1">
                              {!e.deleted && d.can.edit && (
                                <>
                                  <Button variant="ghost" size="icon-sm" aria-label={`Edit ${e.code}`} onClick={() => setEditing(e)}>
                                    <Pencil />
                                  </Button>
                                  <Button variant="ghost" size="sm" onClick={() => setSwitching(e)}>
                                    {e.active ? "Disable" : "Enable"}
                                  </Button>
                                </>
                              )}
                              {!e.deleted && d.can.delete && e.children === 0 && (
                                <Button variant="ghost" size="icon-sm" aria-label={`Move ${e.code} to the recycle bin`} onClick={() => setRecycling(e)}>
                                  <Trash2 />
                                </Button>
                              )}
                              {e.deleted && d.can.delete && (
                                <Button variant="ghost" size="sm" onClick={() => restore.mutate(e)} aria-label={`Restore ${e.code}`}>
                                  <RotateCcw />
                                  Restore
                                </Button>
                              )}
                              <Button variant="ghost" size="icon-sm" aria-label={`History of ${e.code}`} onClick={() => setHistory(e)}>
                                <History className="text-muted-foreground" />
                              </Button>
                            </div>
                          </TD>
                          <TD className="tabular-nums text-muted-foreground">{(d.page - 1) * d.pageSize + i + 1}</TD>
                          {fieldsOn(liveFields("reference-catalogues"), "list", { parent: !!spec.parent, catalogue: spec.key }).flatMap((f) => {
                            if (f.key === "code") return [<TD key={f.key} className="font-mono font-medium">{e.code}</TD>];
                            if (f.key === "name") {
                              return [
                                <TD key={f.key}>
                                  {e.name}
                                  {e.aliases.length > 0 && <div className="text-[0.75rem] text-muted-foreground">Also: {e.aliases.join(", ")}</div>}
                                  {e.source && (
                                    <div className="text-[0.75rem] text-muted-foreground">
                                      Source: {e.source}
                                      {e.confidence ? ` · confidence ${/^[0-9]/.test(e.confidence) ? e.confidence : e.confidence.toLowerCase()}` : ""}
                                    </div>
                                  )}
                                  {e.linkBasis === "COORDINATE" && <div className="text-[0.75rem] text-muted-foreground">Placed under its district by coordinates</div>}
                                </TD>,
                                spec.refLabel ? <TD key="ref" className="font-mono">{e.ref ?? "—"}</TD> : null,
                              ];
                            }
                            if (f.key === "parent") {
                              return [
                                <TD key={f.key}>
                                  {e.parent ? `${e.parent.code} · ${e.parent.name}` : "—"}
                                  {e.parent && !e.parent.active && <span className="text-muted-foreground"> (inactive)</span>}
                                </TD>,
                              ];
                            }
                            if (f.key === "stateExtra") {
                              return [
                                <TD key={f.key}>
                                  {e.stateKind === "UNION_TERRITORY" ? "Union territory" : e.stateKind === "STATE" ? "State" : "—"}
                                  {e.capital && (
                                    <div className="text-[0.75rem] text-muted-foreground">
                                      {e.capital}
                                      {e.capitalRole ? ` (${e.capitalRole})` : ""}
                                      {e.additionalCapital ? `; ${e.additionalCapital}${e.additionalCapitalRole ? ` (${e.additionalCapitalRole})` : ""}` : ""}
                                    </div>
                                  )}
                                </TD>,
                              ];
                            }
                            if (f.key === "districtExtra") {
                              return [
                                <TD key={f.key} className="font-mono">
                                  {e.shortCode ?? "—"}
                                  <div className="text-[0.75rem] text-muted-foreground">LGD {e.lgdCode ?? "—"}</div>
                                </TD>,
                              ];
                            }
                            if (f.key === "status") {
                              return [
                                <TD key={f.key}>
                                  {e.deleted ? (
                                    <Badge tone="neutral">In recycle bin</Badge>
                                  ) : !e.active ? (
                                    <Badge tone="neutral">Inactive</Badge>
                                  ) : e.available ? (
                                    <Badge tone="success">Active</Badge>
                                  ) : (
                                    <span title={e.blockedReason}>
                                      <Badge tone="warning">Not available</Badge>
                                    </span>
                                  )}
                                </TD>,
                              ];
                            }
                            throw new Error(`missing renderer ${f.key}`);
                          })}
                          <TD className="whitespace-nowrap text-[0.8125rem]">
                            {e.createdBy ?? "—"}
                            <div className="text-muted-foreground tabular-nums">{formatIST(e.createdAt)}</div>
                          </TD>
                          <TD className="whitespace-nowrap text-[0.8125rem]">
                            {e.updatedAt ? (
                              <>
                                {e.updatedBy ?? "—"}
                                <div className="text-muted-foreground tabular-nums">{formatIST(e.updatedAt)}</div>
                              </>
                            ) : (
                              ""
                            )}
                          </TD>
                        </TR>
                      ))}
                    </tbody>
                  </Table>
                )}
              </Card>
              <div className="flex items-center justify-between text-[0.8125rem] text-muted-foreground">
                <span data-testid="ref-count">
                  {d.total === 1 ? "1 entry" : `${d.total} entries`} · page {d.page} of {pages}
                </span>
                <div className="flex gap-1">
                  <Button variant="outline" size="sm" disabled={d.page <= 1} onClick={() => setPage(d.page - 1)} aria-label="Previous page">
                    <ChevronLeft />
                    Previous
                  </Button>
                  <Button variant="outline" size="sm" disabled={d.page >= pages} onClick={() => setPage(d.page + 1)} aria-label="Next page">
                    Next
                    <ChevronRight />
                  </Button>
                </div>
              </div>
            </>
          );
        }}
      </Loaded>
      {editing && <RefDialog spec={spec} entry={editing === "new" ? null : editing} parents={parents.data?.parents ?? []} onClose={() => setEditing(null)} />}
      {switching && <SwitchRef spec={spec} entry={switching} onClose={() => setSwitching(null)} />}
      {recycling && <RecycleRef spec={spec} entry={recycling} onClose={() => setRecycling(null)} />}
      {history && <RefHistory spec={spec} entry={history} onClose={() => setHistory(null)} />}
    </div>
  );
}

type Form = {
  code: string;
  name: string;
  ref: string;
  parentId: string;
  aliases: string;
  stateKind: string;
  capital: string;
  capitalRole: string;
  additionalCapital: string;
  additionalCapitalRole: string;
  shortCode: string;
  lgdCode: string;
};

const geoKeys = ["states", "districts", "sub-districts", "blocks", "towns", "villages", "police-stations", "post-offices", "countries"];

/** The geography fields an entry form sends (GEO-01). */
function geoBody(spec: RefListResponse["catalogue"], f: Form) {
  const body: Record<string, string> = {};
  if (spec.key === "states") {
    Object.assign(body, { stateKind: f.stateKind, capital: f.capital, capitalRole: f.capitalRole, additionalCapital: f.additionalCapital, additionalCapitalRole: f.additionalCapitalRole });
  }
  if (spec.key === "districts") body.shortCode = f.shortCode;
  if (geoKeys.includes(spec.key)) body.lgdCode = f.lgdCode;
  return body;
}

function RefDialog({ spec, entry, parents, onClose }: { spec: RefListResponse["catalogue"]; entry: RefEntry | null; parents: RefParent[]; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const start: Form = entry
    ? {
        code: entry.code,
        name: entry.name,
        ref: entry.ref ?? "",
        parentId: entry.parent?.id ?? "",
        aliases: entry.aliases.join(", "),
        stateKind: entry.stateKind ?? "",
        capital: entry.capital ?? "",
        capitalRole: entry.capitalRole ?? "",
        additionalCapital: entry.additionalCapital ?? "",
        additionalCapitalRole: entry.additionalCapitalRole ?? "",
        shortCode: entry.shortCode ?? "",
        lgdCode: entry.lgdCode ?? "",
      }
    : { code: "", name: "", ref: "", parentId: "", aliases: "", stateKind: "", capital: "", capitalRole: "", additionalCapital: "", additionalCapitalRole: "", shortCode: "", lgdCode: "" };
  const [f, setF] = useState<Form>(start);
  const [similar, setSimilar] = useState<RefEntry[] | null>(null);
  const [now, setNow] = useState<RefEntry | null>(null);
  const dirty = JSON.stringify(f) !== JSON.stringify(start);
  useUnsavedChanges(dirty);
  const save = useMutation({
    mutationFn: (confirm: boolean) => {
      const aliases = f.aliases.split(",").map((a) => a.trim()).filter(Boolean);
      if (entry) {
        return call(`ref/${spec.key}/${entry.id}`, "PUT", { version: (now ?? entry).version, name: f.name, ref: spec.refLabel ? f.ref : undefined, aliases, ...geoBody(spec, f) });
      }
      return call(`ref/${spec.key}`, "POST", {
        code: refCode(f.code), name: f.name, ref: spec.refLabel ? f.ref : undefined, parentId: f.parentId || undefined, aliases, confirmLookalike: confirm, ...geoBody(spec, f),
      });
    },
    onSuccess: () => {
      toast.success(entry ? `${entry.code} saved.` : `${refCode(f.code)} added.`);
      refresh();
      onClose();
    },
    onError: (err) => {
      if (err instanceof ApiError && err.code === "lookalike") setSimilar((err.details as { entries: RefEntry[] }).entries);
      if (err instanceof ApiError && err.code === "changed_meanwhile") setNow(err.details as RefEntry);
    },
  });
  const fe = fieldErrors(save.error);
  const general = save.error instanceof ApiError && (save.error.code === "lookalike" || save.error.code === "changed_meanwhile") ? null : formError(save.error, ["code", "name", "ref", "parentId", "aliases", "stateKind", "capital", "capitalRole", "additionalCapital", "additionalCapitalRole", "shortCode", "lgdCode"]);
  const close = () => {
    if (dirty && !confirmLeave("Closing this form")) return;
    onClose();
  };
  const clear = () => {
    if (dirty && !window.confirm("Clear what you typed?")) return;
    setF(entry ? { ...start } : { code: "", name: "", ref: "", parentId: "", aliases: "", stateKind: "", capital: "", capitalRole: "", additionalCapital: "", additionalCapitalRole: "", shortCode: "", lgdCode: "" });
    setSimilar(null);
  };
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && close()}
      title={entry ? `Edit ${entry.code}` : `Add ${spec.noun}`}
      description={spec.description}
      footer={
        <>
          <Button variant="ghost" onClick={clear}>
            Clear
          </Button>
          <Button variant="ghost" onClick={close}>
            Close
          </Button>
          {similar ? (
            <Button loading={save.isPending} onClick={() => save.mutate(true)}>
              Save anyway
            </Button>
          ) : (
            <Button loading={save.isPending} onClick={() => save.mutate(false)}>
              Save
            </Button>
          )}
        </>
      }
    >
      <div className="grid gap-4 sm:grid-cols-2">
        {general && <Alert tone="error" className="sm:col-span-2">{general}</Alert>}
        {now && (
          <Alert tone="error" className="sm:col-span-2" title="Someone else changed this entry">
            It is now named {now.name} and is {now.active ? "active" : "inactive"}. Your change was not saved. Check it, then save again.
          </Alert>
        )}
        {similar && (
          <Alert tone="info" className="sm:col-span-2" title="Similar entries are already in this list">
            {similar.map((s) => `${s.code} · ${s.name}${s.parent ? ` (under ${s.parent.code})` : ""}`).join("; ")}. Save anyway only if this is a different {spec.noun}.
          </Alert>
        )}
        <OrderedFields
          defs={liveFields("reference-catalogues")}
          opts={{ parent: !!spec.parent, catalogue: spec.key }}
          render={{
            code: () => (
              <Field label={labelOf(liveFields("reference-catalogues"), "code")} htmlFor="ref-code" error={fe.code} hint={entry ? "The code cannot change." : spec.codeHint}>
                <Input id="ref-code" value={f.code} disabled={!!entry} maxLength={30} className="font-mono uppercase" onChange={(e) => setF({ ...f, code: e.target.value })} />
              </Field>
            ),
            name: () => (
              <>
                <Field label={labelOf(liveFields("reference-catalogues"), "name")} htmlFor="ref-name" error={fe.name}>
                  <Input id="ref-name" value={f.name} maxLength={120} onChange={(e) => { setF({ ...f, name: e.target.value }); setSimilar(null); }} />
                </Field>
                {spec.refLabel && (
                  <Field label={spec.refLabel} htmlFor="ref-ref" error={fe.ref} hint={spec.refHint}>
                    <Input id="ref-ref" value={f.ref} maxLength={40} onChange={(e) => setF({ ...f, ref: e.target.value })} />
                  </Field>
                )}
              </>
            ),
            parent: () => (
              <Field label={labelOf(liveFields("reference-catalogues"), "parent")} htmlFor="ref-parent" error={fe.parentId} hint={entry ? "The parent cannot change." : spec.parentRequired ? "Required." : "Optional."}>
                <Select id="ref-parent" value={f.parentId} disabled={!!entry} onChange={(e) => setF({ ...f, parentId: e.target.value })}>
                  <option value="">{entry?.parent ? `${entry.parent.code} · ${entry.parent.name}` : "Choose…"}</option>
                  {parents.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.code} · {p.name}
                    </option>
                  ))}
                </Select>
              </Field>
            ),
          }}
        />
        {spec.key === "states" && (
          <>
            <Field label="State type" htmlFor="ref-state-kind" error={fe.stateKind}>
              <Select id="ref-state-kind" value={f.stateKind} onChange={(e) => setF({ ...f, stateKind: e.target.value })}>
                <option value="">Not set</option>
                <option value="STATE">State</option>
                <option value="UNION_TERRITORY">Union territory</option>
              </Select>
            </Field>
            <Field label="Capital" htmlFor="ref-capital" error={fe.capital}>
              <Input id="ref-capital" value={f.capital} maxLength={120} onChange={(e) => setF({ ...f, capital: e.target.value })} />
            </Field>
            <Field label="Capital role" htmlFor="ref-capital-role" error={fe.capitalRole} hint="For example Capital, or Summer capital.">
              <Input id="ref-capital-role" value={f.capitalRole} maxLength={60} onChange={(e) => setF({ ...f, capitalRole: e.target.value })} />
            </Field>
            <Field label="Additional capital" htmlFor="ref-additional-capital" error={fe.additionalCapital} hint="Optional.">
              <Input id="ref-additional-capital" value={f.additionalCapital} maxLength={120} onChange={(e) => setF({ ...f, additionalCapital: e.target.value })} />
            </Field>
            <Field label="Additional capital role" htmlFor="ref-additional-capital-role" error={fe.additionalCapitalRole} hint="Needed with an additional capital, for example Winter capital.">
              <Input id="ref-additional-capital-role" value={f.additionalCapitalRole} maxLength={60} onChange={(e) => setF({ ...f, additionalCapitalRole: e.target.value })} />
            </Field>
          </>
        )}
        {spec.key === "districts" && (
          <Field label="District short code" htmlFor="ref-short-code" error={fe.shortCode} hint={entry?.shortCode ? "The short code is fixed once saved." : "State code, a hyphen and the district, such as JH-PAL. Fixed once saved."}>
            <Input id="ref-short-code" value={f.shortCode} disabled={!!entry?.shortCode} maxLength={13} className="font-mono uppercase" onChange={(e) => setF({ ...f, shortCode: e.target.value })} />
          </Field>
        )}
        {geoKeys.includes(spec.key) && (
          <Field label="LGD code" htmlFor="ref-lgd" error={fe.lgdCode} hint="The official Local Government Directory code. Optional.">
            <Input id="ref-lgd" value={f.lgdCode} maxLength={10} inputMode="numeric" className="font-mono" onChange={(e) => setF({ ...f, lgdCode: e.target.value })} />
          </Field>
        )}
        <div className="sm:col-span-2">
          <Field label="Other names" htmlFor="ref-aliases" error={fe.aliases} hint="Separate with commas. A renamed entry keeps its old name here.">
            <Input id="ref-aliases" value={f.aliases} onChange={(e) => setF({ ...f, aliases: e.target.value })} />
          </Field>
        </div>
      </div>
    </FormDialog>
  );
}

function SwitchRef({ spec, entry, onClose }: { spec: RefListResponse["catalogue"]; entry: RefEntry; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const m = useMutation({
    mutationFn: () => call(`ref/${spec.key}/${entry.id}`, "PUT", { version: entry.version, active: !entry.active }),
    onSuccess: () => {
      refresh();
      onClose();
    },
    onError: (err) => toast.error(errorMessage(err)),
  });
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={entry.active ? `Disable ${entry.code}?` : `Enable ${entry.code}?`}
      confirmLabel={entry.active ? "Disable" : "Enable"}
      loading={m.isPending}
      onConfirm={() => m.mutate()}
    >
      {entry.active
        ? `${entry.name} will no longer be offered for new use. Past documents and reports keep it.`
        : `${entry.name} will be offered for new use again.`}
    </ConfirmDialog>
  );
}

function RecycleRef({ spec, entry, onClose }: { spec: RefListResponse["catalogue"]; entry: RefEntry; onClose: () => void }) {
  const { base } = useMasterScope();
  const { refresh } = useMastersCall();
  const m = useMutation({
    mutationFn: () => api(`${base}/ref/${spec.key}/${entry.id}?version=${entry.version}`, { method: "DELETE" }),
    onSuccess: () => {
      toast.success(`${entry.code} moved to the recycle bin.`);
      refresh();
      onClose();
    },
    onError: (err) => toast.error(errorMessage(err)),
  });
  return (
    <ConfirmDialog open onOpenChange={(o) => !o && onClose()} title={`Move ${entry.code} to the recycle bin?`} confirmLabel="Move" destructive loading={m.isPending} onConfirm={() => m.mutate()}>
      Only an entry nothing uses can be moved. You can restore it from the recycle bin while its code is free.
    </ConfirmDialog>
  );
}

type HistoryRow = { at: string; action: string; details: Record<string, unknown>; userName: string | null; company: string | null };

function RefHistory({ spec, entry, onClose }: { spec: RefListResponse["catalogue"]; entry: RefEntry; onClose: () => void }) {
  const q = useMasters<{ history: HistoryRow[] }>(`ref/${spec.key}/${entry.id}/history`);
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={`History of ${entry.code}`} footer={<Button variant="ghost" onClick={onClose}>Close</Button>}>
      <Loaded query={q}>
        {(d) => (
          <ol className="space-y-3 text-sm">
            {d.history.map((h, i) => (
              <li key={i} className="border-b pb-2">
                <div className="font-medium">
                  V{d.history.length - i} · {REF_ACTION[h.action] ?? h.action}
                </div>
                <div className="text-[0.8125rem] text-muted-foreground">
                  {h.userName ?? "—"} · {formatIST(h.at)}
                  {h.company ? ` · in ${h.company}` : ""}
                </div>
                <Changes details={h.details} />
              </li>
            ))}
          </ol>
        )}
      </Loaded>
    </FormDialog>
  );
}

function Changes({ details }: { details: Record<string, unknown> }) {
  const rows = Object.entries(details).filter(([k, v]) => k !== "catalogue" && v && typeof v === "object" && "from" in (v as object));
  if (!rows.length) return null;
  return (
    <ul className="mt-1 text-[0.8125rem]">
      {rows.map(([k, v]) => {
        const c = v as { from: unknown; to: unknown };
        const show = (x: unknown) => (x === null || x === undefined ? "empty" : Array.isArray(x) ? x.join(", ") || "none" : String(x));
        return (
          <li key={k}>
            {k}: {show(c.from)} → {show(c.to)}
          </li>
        );
      })}
    </ul>
  );
}

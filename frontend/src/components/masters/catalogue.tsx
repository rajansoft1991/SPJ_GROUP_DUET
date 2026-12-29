"use client";

import { useState } from "react";
import { confirmLeave, useUnsavedChanges } from "@/lib/unsaved";
import { useMutation } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, History, Pencil, Plus, Tags } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import {
  CATALOGUE_PAGE_SIZE, catalogue, catalogueChanges, dimensionOf, entryCodeProblem, exactProduct, packQuantityProblem, useMasters, useMastersCall,
  type CatalogueEntry, type Dimension, type CatalogueResponse, type CatalogueSpec, type CatalogueStatus, type MasterRef, type UnitHistoryEntry,
} from "@/lib/masters";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { ListDateFilter } from "@/components/documents/list-dates";
import { resolveListDates } from "@/lib/list-dates";
import { Loaded, Segmented, fieldErrors, formError } from "@/components/admin/shared";
import { rightsLabel } from "./dashboard";
import { MasterPage } from "./frame";
import { useMasterScope } from "./scope";
import { fieldsOn, labelOf, liveFields } from "@/lib/fields";
import { OrderedFields } from "@/components/documents/ordered-fields";

/**
 * One UM-01 master (Product Group, Product Sub-Group, Product Category, Manufacturer or Packing
 * Size): one list for every company of the group. Entries are never deleted: one no longer wanted is
 * made inactive and can be made active again. The code cannot change after it is added.
 */
export function CatalogueView({ catalogueKey }: { catalogueKey: string }) {
  const spec = catalogue(catalogueKey);
  const { href } = useMasterScope();
  return (
    <MasterPage
      resource={spec.resource}
      title={spec.title}
      description={spec.description}
      crumbs={[{ label: "Master Dashboard", href: href("masters") }, { label: spec.title }]}
    >
      <CatalogueBody spec={spec} />
    </MasterPage>
  );
}

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

function CatalogueBody({ spec }: { spec: CatalogueSpec }) {
  const [status, setStatus] = useState<CatalogueStatus>("active");
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const [parent, setParent] = useState("");
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const dates = resolveListDates({ range, from, to });
  const params = new URLSearchParams({ status, q: q.trim(), page: String(page), pageSize: String(CATALOGUE_PAGE_SIZE), from: dates.from, to: dates.to });
  if (spec.kind === "sub" && parent) params.set("parent", parent);
  const query = useMasters<CatalogueResponse>(`${spec.key}?${params}`);
  const parents = useMasters<{ productGroups: MasterRef[] }>(`${spec.key}/parents`, spec.kind === "sub");
  const [editing, setEditing] = useState<CatalogueEntry | "new" | null>(null);
  const [switching, setSwitching] = useState<CatalogueEntry | null>(null);
  const [history, setHistory] = useState<CatalogueEntry | null>(null);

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
              ...(spec.kind === "plain" ? [] : [{ value: "blocked" as const, label: "Not available" }]),
              { value: "inactive", label: "Inactive" },
              { value: "all", label: "All" },
            ]}
          />
          <Input
            type="search"
            aria-label={`Search ${spec.title.toLowerCase()}`}
            placeholder={spec.kind === "pack" ? "Search code, name or pack" : "Search code or name"}
            className="h-8 w-52"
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
          {spec.kind === "sub" && (
            <Select
              aria-label="Filter by product group"
              className="h-8 w-56"
              value={parent}
              onChange={(e) => {
                setParent(e.target.value);
                setPage(1);
              }}
            >
              <option value="">Every product group</option>
              {parents.data?.productGroups.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.code} · {p.name}
                </option>
              ))}
            </Select>
          )}
        </div>
        {query.data?.can.create && (
          <Button onClick={() => setEditing("new")}>
            <Plus />
            Add {spec.noun}
          </Button>
        )}
      </div>
      <Loaded query={query}>
        {(d) => {
          const pages = Math.max(1, Math.ceil(d.total / d.pageSize));
          return (
            <>
              <p className="text-[0.8125rem] text-muted-foreground" data-testid="catalogue-rights">
                {rightsLabel(d.can)}
                {!d.can.create && !d.can.edit && `. Adding or changing a ${spec.noun} needs the right given at the group.`}
              </p>
              <Card className="overflow-hidden">
                {d.entries.length === 0 ? (
                  <EmptyState icon={<Tags />} title={`No ${spec.title.toLowerCase()} here`}>
                    {q.trim() || parent
                      ? "Nothing matches the search."
                      : status === "inactive"
                        ? "None has been made inactive."
                        : status === "blocked"
                          ? `No active ${spec.noun} is held back by an inactive ${spec.kind === "sub" ? "product group" : "unit"}.`
                          : "The list is empty."}
                  </EmptyState>
                ) : (
                  <Table>
                    <THead>
                      <tr>
                        {fieldsOn(liveFields("catalogues"), "list", { kind: spec.kind }).map((f) => (
                            <TH key={f.key} className={f.key === "code" ? "w-36" : undefined} data-field={f.key}>
                              {f.label}
                            </TH>
                          ))}
                        <TH className="w-64">
                          <span className="sr-only">Actions</span>
                        </TH>
                      </tr>
                    </THead>
                    <tbody>
                      {d.entries.map((e) => (
                        <TR key={e.id} data-entry={e.code}>
                          {fieldsOn(liveFields("catalogues"), "list", { kind: spec.kind }).map((f) => {
                              if (f.key === "code") return <TD key={f.key} className="font-mono font-medium">{e.code}</TD>;
                              if (f.key === "name") return <TD key={f.key}>{e.name}</TD>;
                              if (f.key === "productGroup") {
                                return (
                                  <TD key={f.key}>
                                    {e.productGroup?.code} · {e.productGroup?.name}
                                    {e.productGroup && !e.productGroup.active && <span className="text-muted-foreground"> (inactive)</span>}
                                  </TD>
                                );
                              }
                              if (f.key === "pack") {
                                return (
                                  <TD key={f.key} className="tabular-nums">
                                    {e.packKind} of {e.quantity} {e.unit}
                                    {e.unitActive === false && <span className="text-muted-foreground"> (unit inactive)</span>}
                                    <PackBase entry={e} />
                                  </TD>
                                );
                              }
                              if (f.key === "status") {
                                return (
                                  <TD key={f.key}>
                                    <EntryStatus entry={e} />
                                  </TD>
                                );
                              }
                              throw new Error(`missing renderer ${f.key}`);
                            })}
                          <TD>
                            <div className="flex justify-end gap-1">
                              {d.can.edit && (
                                <>
                                  <Button variant="ghost" size="sm" aria-label={`Edit ${e.code}`} onClick={() => setEditing(e)}>
                                    <Pencil />
                                    Edit
                                  </Button>
                                  <Button variant="ghost" size="sm" onClick={() => setSwitching(e)}>
                                    {e.active ? `Make ${e.code} inactive` : `Make ${e.code} active`}
                                  </Button>
                                </>
                              )}
                              <Button variant="ghost" size="icon-sm" aria-label={`History of ${e.code}`} onClick={() => setHistory(e)}>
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
              <div className="flex items-center justify-between text-[0.8125rem] text-muted-foreground">
                <span data-testid="catalogue-count">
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
      {editing && <EntryDialog spec={spec} entry={editing === "new" ? null : editing} onClose={() => setEditing(null)} />}
      {switching && <SwitchDialog spec={spec} entry={switching} onClose={() => setSwitching(null)} />}
      {history && <HistoryDialog spec={spec} entry={history} onClose={() => setHistory(null)} />}
    </div>
  );
}

/**
 * An entry's own state and whether it may be chosen for new use. An active entry whose product group
 * or unit is inactive keeps its own active state but is not available; the reason is shown.
 */
function EntryStatus({ entry }: { entry: CatalogueEntry }) {
  if (!entry.active) return <Badge tone="neutral">Inactive</Badge>;
  if (entry.available) return <Badge tone="success">Active</Badge>;
  return (
    <div className="space-y-0.5" data-testid={`blocked-${entry.code}`}>
      <Badge tone="warning">Not available</Badge>
      <div className="text-[0.75rem] text-muted-foreground">{entry.blockedReason}</div>
    </div>
  );
}

/** The entry as it is now when someone else changed it first (HTTP 409), or null for any other error. */
function changedMeanwhile(err: unknown): CatalogueEntry | null {
  if (!(err instanceof ApiError) || err.status !== 409 || err.code !== "changed_meanwhile") return null;
  const d = err.details as Partial<CatalogueEntry> | undefined;
  return d && typeof d.version === "number" ? (d as CatalogueEntry) : null;
}

function ChangedMeanwhile({ spec, now, what }: { spec: CatalogueSpec; now: CatalogueEntry; what: string }) {
  return (
    <Alert tone="error" title={`Someone else changed this ${spec.noun}`}>
      It is now named {now.name}
      {now.productGroup ? `, under ${now.productGroup.code}` : ""}
      {now.quantity ? `, ${now.packKind} of ${now.quantity} ${now.unit}` : ""} and is {now.active ? "active" : "inactive"}. Your {what} was not saved.
      Check it, then save again if you still want it.
    </Alert>
  );
}

/** The editable fields of an entry, as the form holds them. */
type Draft = { name: string; productGroupId: string; packKind: string; quantity: string; unit: string };
type DraftField = keyof Draft;

const EMPTY: Draft = { name: "", productGroupId: "", packKind: "", quantity: "", unit: "" };

function draftOf(e: CatalogueEntry): Draft {
  return { name: e.name, productGroupId: e.productGroup?.id ?? "", packKind: e.packKind ?? "", quantity: e.quantity ?? "", unit: e.unit ?? "" };
}

const FIELD_LABEL: Record<DraftField, string> = {
  name: labelOf(liveFields("catalogues"), "name"),
  productGroupId: labelOf(liveFields("catalogues"), "productGroup"),
  packKind: labelOf(liveFields("catalogues"), "packKind"),
  quantity: labelOf(liveFields("catalogues"), "quantity"),
  unit: labelOf(liveFields("catalogues"), "unit"),
};

/** How the server compares a field: names and kinds with spaces tidied, quantities as numbers. */
function same(field: DraftField, a: string, b: string) {
  if (field === "quantity") return a.trim() === b.trim() || (a.trim() !== "" && b.trim() !== "" && Number(a) === Number(b));
  if (field === "name" || field === "packKind") return a.trim().replace(/\s+/g, " ") === b.trim().replace(/\s+/g, " ");
  return a === b;
}

/** A field both people changed to different values, as found after someone else saved first. */
type FieldConflict = { field: DraftField; mine: string; theirs: string };

function EntryDialog({ spec, entry, onClose }: { spec: CatalogueSpec; entry: CatalogueEntry | null; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const fields: DraftField[] = spec.kind === "sub" ? ["name", "productGroupId"] : spec.kind === "pack" ? ["name", "packKind", "quantity", "unit"] : ["name"];
  const [code, setCode] = useState(entry?.code ?? "");
  const [draft, setDraft] = useState<Draft>(entry ? draftOf(entry) : EMPTY);
  // The entry as it was when the edit started, or as it is now after someone else's change was
  // shown. Only the fields the user changed against it are sent, with its version.
  const [base, setBase] = useState<CatalogueEntry | null>(entry);
  const [conflicts, setConflicts] = useState<FieldConflict[]>([]);
  const [now, setNow] = useState<CatalogueEntry | null>(null);
  const [tried, setTried] = useState(false);
  const parents = useMasters<{ productGroups: MasterRef[] }>(`${spec.key}/parents`, spec.kind === "sub");
  const units = useMasters<{ units: { code: string; name: string; dimension: string | null; baseFactor: string | null; decimals: number | null }[] }>(
    `${spec.key}/units`,
    spec.kind === "pack",
  );

  const set = (f: DraftField, v: string) => {
    setDraft((d) => ({ ...d, [f]: v }));
    setConflicts((cs) => cs.filter((c) => c.field !== f));
  };
  const baseDraft = base ? draftOf(base) : EMPTY;
  const changed = base ? fields.filter((f) => !same(f, draft[f], baseDraft[f])) : fields;
  const dirty = base ? changed.length > 0 : !!code.trim() || fields.some((f) => draft[f].trim() !== "");
  const codeProblem = entry ? null : entryCodeProblem(code, tried);
  // UM-02: the chosen unit's decimals limit the quantity, and its factor gives the base quantity.
  const chosen = (units.data?.units ?? []).find((u) => u.code === draft.unit.trim().toUpperCase());
  const recheck = !base || changed.includes("quantity") || changed.includes("unit");
  const quantityProblem = spec.kind === "pack" && tried && recheck ? packQuantityProblem(draft.quantity, chosen?.decimals) : null;
  const chosenDim = dimensionOf(chosen?.dimension as Dimension | null | undefined);
  const preview = chosenDim && chosen?.baseFactor && !packQuantityProblem(draft.quantity) ? exactProduct(draft.quantity, chosen.baseFactor) : null;

  const body = () => {
    const b: Record<string, unknown> = {};
    if (!base) b.code = code.trim();
    for (const f of changed) b[f] = f === "productGroupId" ? draft[f] || null : draft[f].trim();
    if (base) b.version = base.version;
    return b;
  };
  const save = useMutation({
    mutationFn: () => (base ? call<CatalogueEntry>(`${spec.key}/${base.id}`, "PUT", body()) : call(spec.key, "POST", body())),
    onSuccess: () => {
      toast.success(entry ? `${entry.code} saved.` : `${code.trim().toUpperCase()} added for every company of the group.`);
      refresh();
      onClose();
    },
    onError: (e) => {
      const current = changedMeanwhile(e);
      if (!current || !base) return;
      // Fields the user did not touch take the latest values; a field both changed differently is
      // shown, and the user's value is kept only when they save again on purpose.
      const orig = draftOf(base);
      const theirs = draftOf(current);
      const found: FieldConflict[] = [];
      const next = { ...draft };
      for (const f of fields) {
        if (same(f, draft[f], orig[f])) next[f] = theirs[f];
        else if (!same(f, theirs[f], orig[f]) && !same(f, theirs[f], draft[f])) found.push({ field: f, mine: draft[f], theirs: theirs[f] });
      }
      setDraft(next);
      setConflicts(found);
      setNow(current);
      setBase(current);
      refresh();
    },
  });
  useUnsavedChanges(dirty && !save.isSuccess);
  const close = () => {
    if (save.isPending) return;
    // Escape, the X, the backdrop and Cancel all come here; unsaved work is dropped only on a yes.
    if (dirty && !confirmLeave(`Closing this ${spec.noun}`)) return;
    onClose();
  };
  const submit = () => {
    if (save.isPending) return;
    setTried(true);
    if (!base && entryCodeProblem(code, true)) return;
    if (spec.kind === "pack" && recheck && packQuantityProblem(draft.quantity, chosen?.decimals)) return;
    if (base && changed.length === 0) return;
    save.mutate();
  };
  const conflict = now && changedMeanwhile(save.error) ? now : null;
  const errors = fieldErrors(save.error);
  const general = conflict ? null : formError(save.error, ["code", "name", "productGroupId", "packKind", "quantity", "unit"]);
  const codeError = codeProblem ?? errors.code;
  // The current parent and unit stay listed while editing, marked when no longer active.
  const parentChoices = [...(parents.data?.productGroups ?? [])];
  const curParent = base?.productGroup;
  if (curParent && !parentChoices.some((p) => p.id === curParent.id)) parentChoices.unshift(curParent);
  const unitChoices = (units.data?.units ?? []).map((u) => ({ ...u, active: true }));
  if (base?.unit && !unitChoices.some((u) => u.code === base.unit)) unitChoices.unshift({ code: base.unit, name: base.unitName ?? base.unit, active: base.unitActive !== false, dimension: base.unitDimension ?? null, baseFactor: null, decimals: base.unitDecimals ?? null });
  const shown = (f: DraftField, v: string) => {
    if (f === "productGroupId") {
      const p = parentChoices.find((x) => x.id === v) ?? (now?.productGroup?.id === v ? now.productGroup : undefined);
      return p ? `${p.code} · ${p.name}` : "none";
    }
    return v || "blank";
  };
  const id = (f: string) => `${spec.key}-${f}`;

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && close()}
      title={entry ? `Edit ${entry.code}` : `Add a ${spec.noun}`}
      description="The change shows in every company of the group."
      footer={
        <>
          <Button variant="ghost" disabled={save.isPending} onClick={close}>
            Cancel
          </Button>
          <Button loading={save.isPending} disabled={!!base && changed.length === 0} onClick={submit}>
            {conflicts.length > 0 ? "Save my values" : entry ? "Save" : `Add ${spec.noun}`}
          </Button>
        </>
      }
    >
      <form
        className="space-y-4"
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        {conflict && (
          <Alert tone="error" title={`Someone else changed this ${spec.noun}`}>
            Nothing of yours was saved. The form now shows the latest values, with your own changes kept
            {conflicts.length === 0 ? "; save again to apply them." : ". Both of you changed:"}
            {conflicts.length > 0 && (
              <ul className="mt-2 space-y-1">
                {conflicts.map((c) => (
                  <li key={c.field} className="flex flex-wrap items-center gap-2">
                    <span>
                      {FIELD_LABEL[c.field]}: now {shown(c.field, c.theirs)}, yours {shown(c.field, c.mine)}.
                    </span>
                    <Button type="button" variant="outline" size="sm" onClick={() => set(c.field, c.theirs)}>
                      Keep {shown(c.field, c.theirs)}
                    </Button>
                  </li>
                ))}
              </ul>
            )}
          </Alert>
        )}
        {general && <Alert tone="error">{general}</Alert>}
        <OrderedFields
          defs={liveFields("catalogues")}
          opts={{ kind: spec.kind }}
          wrapGroup={(group, children) => (group === "packSize" ? <div className="grid grid-cols-2 gap-3">{children}</div> : <>{children}</>)}
          render={{
            code: () => (
              <Field
                label={labelOf(liveFields("catalogues"), "code")}
                htmlFor={id("code")}
                error={codeError}
                hint={entry ? "The code cannot change after it is added." : "2 to 20 capital letters, digits, - or _. It cannot change later."}
              >
                <Input id={id("code")} className="font-mono uppercase" required disabled={!!entry || save.isPending} value={code} aria-invalid={!!codeError} onChange={(e) => setCode(e.target.value.toUpperCase())} />
              </Field>
            ),
            name: () => (
              <Field label={labelOf(liveFields("catalogues"), "name")} htmlFor={id("name")} error={errors.name} hint="Hindi, English or both, as people know it.">
                <Input id={id("name")} maxLength={80} required disabled={save.isPending} value={draft.name} aria-invalid={!!errors.name} onChange={(e) => set("name", e.target.value)} />
              </Field>
            ),
            productGroup: () => (
              <Field label={labelOf(liveFields("catalogues"), "productGroup")} htmlFor={id("parent")} error={errors.productGroupId}>
                <Select id={id("parent")} required disabled={save.isPending} value={draft.productGroupId} aria-invalid={!!errors.productGroupId} onChange={(e) => set("productGroupId", e.target.value)}>
                  <option value="">Choose a product group</option>
                  {parentChoices.map((p) => (
                    <option key={p.id} value={p.id} disabled={!p.active && p.id !== curParent?.id}>
                      {p.code} · {p.name}
                      {p.active ? "" : " (inactive)"}
                    </option>
                  ))}
                </Select>
              </Field>
            ),
            packKind: () => (
              <Field label={labelOf(liveFields("catalogues"), "packKind")} htmlFor={id("kind")} error={errors.packKind} hint="Bag, Bottle, Drum, Box…">
                <Input id={id("kind")} maxLength={30} required disabled={save.isPending} value={draft.packKind} aria-invalid={!!errors.packKind} onChange={(e) => set("packKind", e.target.value)} />
              </Field>
            ),
            quantity: () => (
              <Field label={labelOf(liveFields("catalogues"), "quantity")} htmlFor={id("qty")} error={quantityProblem ?? errors.quantity} hint="Exact, up to 3 decimals.">
                <Input id={id("qty")} inputMode="decimal" required disabled={save.isPending} value={draft.quantity} aria-invalid={!!(quantityProblem ?? errors.quantity)} onChange={(e) => set("quantity", e.target.value)} />
              </Field>
            ),
            unit: () => (
              <>
                <Field label={labelOf(liveFields("catalogues"), "unit")} htmlFor={id("unit")} error={errors.unit}>
                  <Select id={id("unit")} required disabled={save.isPending} value={draft.unit} aria-invalid={!!errors.unit} onChange={(e) => set("unit", e.target.value)}>
                    <option value="">Choose a unit</option>
                    {unitChoices.map((u) => (
                      <option key={u.code} value={u.code}>
                        {u.code} · {u.name}
                        {u.active ? "" : " (inactive)"}
                      </option>
                    ))}
                  </Select>
                </Field>
                {draft.unit && units.data && (
                  <p className="text-[0.8125rem] text-muted-foreground" data-testid="pack-preview">
                    {chosenDim
                      ? `${chosen?.code} measures ${chosenDim.label.toLowerCase()}.${preview ? ` This pack is ${preview} ${chosenDim.base}.` : ""} A pack of the same kind with the same amount is refused.`
                      : `${draft.unit.toUpperCase()} has no dimension set, so it is not compared with other units.`}
                  </p>
                )}
              </>
            ),
          }}
        />
        <button type="submit" className="hidden" />
      </form>
    </FormDialog>
  );
}

/** UM-02: the pack in its dimension's base, and any older equal pack kept for review. */
function PackBase({ entry }: { entry: CatalogueEntry }) {
  const dim = dimensionOf(entry.unitDimension);
  return (
    <div className="text-[0.8125rem] text-muted-foreground" data-testid={`pack-base-${entry.code}`}>
      {dim ? `= ${entry.baseQuantity} ${dim.base} · ${dim.label}` : "Dimension unknown"}
      {entry.sameAs && entry.sameAs.length > 0 && (
        <span className="ml-2">
          <Badge tone="warning">Same as {entry.sameAs.join(", ")}: review</Badge>
        </span>
      )}
    </div>
  );
}

function SwitchDialog({ spec, entry, onClose }: { spec: CatalogueSpec; entry: CatalogueEntry; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [version, setVersion] = useState(entry.version);
  const [now, setNow] = useState<CatalogueEntry | null>(null);
  // Only the status is sent: everything else is left as it is, whoever changed it last.
  const save = useMutation({
    mutationFn: () => call<CatalogueEntry>(`${spec.key}/${entry.id}`, "PUT", { isActive: !entry.active, version }),
    onSuccess: () => {
      toast.success(entry.active ? `${entry.code} is now inactive.` : `${entry.code} is active again.`);
      refresh();
      onClose();
    },
    onError: (e) => {
      const current = changedMeanwhile(e);
      if (current) {
        setNow(current);
        setVersion(current.version);
        refresh();
        return;
      }
      toast.error(errorMessage(e));
    },
  });
  const conflict = now && changedMeanwhile(save.error) ? now : null;
  const errors = fieldErrors(save.error);
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={entry.active ? `Make ${entry.code} inactive?` : `Make ${entry.code} active again?`}
      confirmLabel={conflict ? (entry.active ? "Make inactive anyway" : "Make active anyway") : entry.active ? "Make inactive" : "Make active"}
      destructive={entry.active}
      loading={save.isPending}
      onConfirm={() => save.mutate()}
    >
      {conflict && <ChangedMeanwhile spec={spec} now={conflict} what={entry.active ? "change to inactive" : "change to active"} />}
      {errors.isActive && <Alert tone="error">{errors.isActive}</Alert>}
      {entry.active ? (
        <>
          <p>
            {sentence(spec.noun)} {entry.code} will no longer be offered for new use in any company of the group.
          </p>
          <p>What already uses it keeps it, and its history stays. You can make it active again later.</p>
        </>
      ) : (
        <p>Every company of the group can choose {entry.code} again.</p>
      )}
    </ConfirmDialog>
  );
}

const ACTION_LABEL: Record<string, string> = {
  created: "Added",
  updated: "Changed",
  deactivated: "Made inactive",
  reactivated: "Made active again",
};

function HistoryDialog({ spec, entry, onClose }: { spec: CatalogueSpec; entry: CatalogueEntry; onClose: () => void }) {
  const query = useMasters<{ history: UnitHistoryEntry[] }>(`${spec.key}/${entry.id}/history`);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`History of ${entry.code}`}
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
            <p className="text-sm text-muted-foreground">No changes recorded.</p>
          ) : (
            <ul className="space-y-3 text-sm">
              {d.history.map((e, i) => (
                <li key={i} className="space-y-0.5">
                  <div className="font-medium">
                    {ACTION_LABEL[e.action.slice(`master.${spec.entity}_`.length)] ?? e.action}{" "}
                    <span className="font-normal">{catalogueChanges(spec, e.action, e.details).join(", ")}</span>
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

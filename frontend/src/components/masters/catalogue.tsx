"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, History, Pencil, Plus, Tags } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import {
  CATALOGUE_PAGE_SIZE, catalogue, catalogueChanges, entryCodeProblem, packQuantityProblem, useMasters, useMastersCall,
  type CatalogueEntry, type CatalogueResponse, type CatalogueSpec, type MasterRef, type UnitHistoryEntry, type UnitStatus,
} from "@/lib/masters";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { AdminPage, Loaded, Segmented, fieldErrors, formError } from "@/components/admin/shared";
import { rightsLabel } from "./dashboard";

/**
 * One UM-01 master (Product Group, Product Sub-Group, Product Category, Manufacturer or Packing
 * Size): one list for every company of the group. Entries are never deleted: one no longer wanted is
 * made inactive and can be made active again. The code cannot change after it is added.
 */
export function CatalogueView({ catalogueKey }: { catalogueKey: string }) {
  const spec = catalogue(catalogueKey);
  const { href } = useCompany();
  return (
    <AdminPage
      resource={spec.resource}
      section="Masters"
      title={spec.title}
      description={spec.description}
      crumbs={[{ label: "Master Dashboard", href: href("masters") }, { label: spec.title }]}
    >
      <CatalogueBody spec={spec} />
    </AdminPage>
  );
}

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

function CatalogueBody({ spec }: { spec: CatalogueSpec }) {
  const [status, setStatus] = useState<UnitStatus>("active");
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const [parent, setParent] = useState("");
  const params = new URLSearchParams({ status, q: q.trim(), page: String(page), pageSize: String(CATALOGUE_PAGE_SIZE) });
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
                    {q.trim() || parent ? "Nothing matches the search." : status === "inactive" ? "None has been made inactive." : "The list is empty."}
                  </EmptyState>
                ) : (
                  <Table>
                    <THead>
                      <tr>
                        <TH className="w-36">Code</TH>
                        <TH>Name</TH>
                        {spec.kind === "sub" && <TH>Product group</TH>}
                        {spec.kind === "pack" && <TH>Pack</TH>}
                        <TH>Status</TH>
                        <TH className="w-64">
                          <span className="sr-only">Actions</span>
                        </TH>
                      </tr>
                    </THead>
                    <tbody>
                      {d.entries.map((e) => (
                        <TR key={e.id} data-entry={e.code}>
                          <TD className="font-mono font-medium">{e.code}</TD>
                          <TD>{e.name}</TD>
                          {spec.kind === "sub" && (
                            <TD>
                              {e.productGroup?.code} · {e.productGroup?.name}
                              {e.productGroup && !e.productGroup.active && (
                                <Badge tone="neutral" className="ml-2">
                                  Group inactive
                                </Badge>
                              )}
                            </TD>
                          )}
                          {spec.kind === "pack" && (
                            <TD className="tabular-nums">
                              {e.packKind} of {e.quantity} {e.unit}
                            </TD>
                          )}
                          <TD>{e.active ? <Badge tone="success">Active</Badge> : <Badge tone="neutral">Inactive</Badge>}</TD>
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

function EntryDialog({ spec, entry, onClose }: { spec: CatalogueSpec; entry: CatalogueEntry | null; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [code, setCode] = useState(entry?.code ?? "");
  const [name, setName] = useState(entry?.name ?? "");
  const [productGroupId, setProductGroupId] = useState(entry?.productGroup?.id ?? "");
  const [packKind, setPackKind] = useState(entry?.packKind ?? "");
  const [quantity, setQuantity] = useState(entry?.quantity ?? "");
  const [unit, setUnit] = useState(entry?.unit ?? "");
  const [tried, setTried] = useState(false);
  // The version the change is made from. After someone else's change it moves to theirs, so that
  // saving again is a deliberate choice made after seeing the entry as it is now.
  const [version, setVersion] = useState(entry?.version ?? 0);
  const [now, setNow] = useState<CatalogueEntry | null>(null);
  const parents = useMasters<{ productGroups: MasterRef[] }>(`${spec.key}/parents`, spec.kind === "sub");
  const units = useMasters<{ units: { code: string; name: string }[] }>(`${spec.key}/units`, spec.kind === "pack");

  const codeProblem = entry ? null : entryCodeProblem(code, tried);
  const quantityProblem = spec.kind === "pack" && tried ? packQuantityProblem(quantity) : null;
  const body = () => {
    const b: Record<string, unknown> = { name };
    if (!entry) b.code = code.trim();
    if (spec.kind === "sub") b.productGroupId = productGroupId || null;
    if (spec.kind === "pack") Object.assign(b, { packKind, quantity: quantity.trim(), unit });
    if (entry) b.version = version;
    return b;
  };
  const save = useMutation({
    mutationFn: () => (entry ? call<CatalogueEntry>(`${spec.key}/${entry.id}`, "PUT", body()) : call(spec.key, "POST", body())),
    onSuccess: () => {
      toast.success(entry ? `${entry.code} saved.` : `${code.trim().toUpperCase()} added for every company of the group.`);
      refresh();
      onClose();
    },
    onError: (e) => {
      const current = changedMeanwhile(e);
      if (current) {
        setNow(current);
        setVersion(current.version);
        refresh();
      }
    },
  });
  const submit = () => {
    if (save.isPending) return;
    setTried(true);
    if (!entry && entryCodeProblem(code, true)) return;
    if (spec.kind === "pack" && packQuantityProblem(quantity)) return;
    save.mutate();
  };
  const conflict = now && changedMeanwhile(save.error) ? now : null;
  const errors = fieldErrors(save.error);
  const general = conflict ? null : formError(save.error, ["code", "name", "productGroupId", "packKind", "quantity", "unit"]);
  const codeError = codeProblem ?? errors.code;
  // The current parent stays listed while editing, even when it is no longer active.
  const parentChoices = [...(parents.data?.productGroups ?? [])];
  if (entry?.productGroup && !parentChoices.some((p) => p.id === entry.productGroup!.id)) parentChoices.unshift(entry.productGroup);
  const unitChoices = [...(units.data?.units ?? [])];
  if (entry?.unit && !unitChoices.some((u) => u.code === entry.unit)) unitChoices.unshift({ code: entry.unit, name: entry.unitName ?? entry.unit });
  const id = (f: string) => `${spec.key}-${f}`;

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={entry ? `Edit ${entry.code}` : `Add a ${spec.noun}`}
      description="The change shows in every company of the group."
      footer={
        <>
          <Button variant="ghost" disabled={save.isPending} onClick={onClose}>
            Cancel
          </Button>
          <Button loading={save.isPending} onClick={submit}>
            {conflict ? "Save my change anyway" : entry ? "Save" : `Add ${spec.noun}`}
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
        {conflict && <ChangedMeanwhile spec={spec} now={conflict} what="change" />}
        {general && <Alert tone="error">{general}</Alert>}
        <Field
          label="Code"
          htmlFor={id("code")}
          error={codeError}
          hint={entry ? "The code cannot change after it is added." : "2 to 20 capital letters, digits, - or _. It cannot change later."}
        >
          <Input
            id={id("code")}
            className="font-mono uppercase"
            required
            maxLength={20}
            disabled={!!entry || save.isPending}
            value={code}
            aria-invalid={!!codeError}
            onChange={(e) => setCode(e.target.value.toUpperCase())}
          />
        </Field>
        <Field label="Name" htmlFor={id("name")} error={errors.name} hint="Hindi, English or both, as people know it.">
          <Input id={id("name")} maxLength={80} required disabled={save.isPending} value={name} aria-invalid={!!errors.name} onChange={(e) => setName(e.target.value)} />
        </Field>
        {spec.kind === "sub" && (
          <Field label="Product group" htmlFor={id("parent")} error={errors.productGroupId}>
            <Select
              id={id("parent")}
              required
              disabled={save.isPending}
              value={productGroupId}
              aria-invalid={!!errors.productGroupId}
              onChange={(e) => setProductGroupId(e.target.value)}
            >
              <option value="">Choose a product group</option>
              {parentChoices.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.code} · {p.name}
                  {p.active ? "" : " (inactive)"}
                </option>
              ))}
            </Select>
          </Field>
        )}
        {spec.kind === "pack" && (
          <>
            <Field label="Kind of pack" htmlFor={id("kind")} error={errors.packKind} hint="Bag, Bottle, Drum, Box…">
              <Input id={id("kind")} maxLength={30} required disabled={save.isPending} value={packKind} aria-invalid={!!errors.packKind} onChange={(e) => setPackKind(e.target.value)} />
            </Field>
            <div className="grid grid-cols-2 gap-3">
              <Field label="Quantity" htmlFor={id("qty")} error={quantityProblem ?? errors.quantity} hint="Exact, up to 3 decimals.">
                <Input
                  id={id("qty")}
                  inputMode="decimal"
                  required
                  disabled={save.isPending}
                  value={quantity}
                  aria-invalid={!!(quantityProblem ?? errors.quantity)}
                  onChange={(e) => setQuantity(e.target.value)}
                />
              </Field>
              <Field label="Unit of measure" htmlFor={id("unit")} error={errors.unit}>
                <Select id={id("unit")} required disabled={save.isPending} value={unit} aria-invalid={!!errors.unit} onChange={(e) => setUnit(e.target.value)}>
                  <option value="">Choose a unit</option>
                  {unitChoices.map((u) => (
                    <option key={u.code} value={u.code}>
                      {u.code} · {u.name}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
          </>
        )}
        <button type="submit" className="hidden" />
      </form>
    </FormDialog>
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

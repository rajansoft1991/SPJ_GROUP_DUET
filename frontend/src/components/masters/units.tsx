"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { History, Pencil, Plus, Ruler } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, errorMessage } from "@/lib/api";
import {
  DIMENSIONS, UNIT_ACTION, baseFactorProblem, dimensionOf, unitChanges, unitCodeProblem, useMasters, useMastersCall,
  type Dimension, type UnitHistoryEntry, type UnitOfMeasure, type UnitState, type UnitStatus, type UnitsResponse,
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
import { fieldsOn, labelOf, liveFields } from "@/lib/fields";
import { OrderedFields } from "@/components/documents/ordered-fields";
import { useMasterScope } from "./scope";

/**
 * Units of measure (MR-PRD-02): one list for every company of the group. Units are never deleted:
 * items and documents store the code, so a unit no longer wanted is made inactive and can be made
 * active again. The code cannot change after it is added.
 */
export function UnitsView() {
  const { href } = useMasterScope();
  return (
    <MasterPage
      resource="master.uom"
      title="Units of measure"
      description="One list for every company of the group. Items choose their unit from the active units."
      crumbs={[{ label: "Master Dashboard", href: href("masters") }, { label: "Units of measure" }]}
    >
      <UnitsBody />
    </MasterPage>
  );
}

function UnitsBody() {
  const [status, setStatus] = useState<UnitStatus>("active");
  const [q, setQ] = useState("");
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const dates = resolveListDates({ range, from, to });
  const query = useMasters<UnitsResponse>(`units?status=${status}&q=${encodeURIComponent(q.trim())}&from=${dates.from}&to=${dates.to}`);
  const [editing, setEditing] = useState<UnitOfMeasure | "new" | null>(null);
  const [switching, setSwitching] = useState<UnitOfMeasure | null>(null);
  const [history, setHistory] = useState<UnitOfMeasure | null>(null);
  const [defining, setDefining] = useState<UnitOfMeasure | null>(null);

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <Segmented
            label="Which units"
            value={status}
            onChange={setStatus}
            options={[
              { value: "active", label: "Active" },
              { value: "inactive", label: "Inactive" },
              { value: "all", label: "All" },
            ]}
          />
          <Input
            type="search"
            aria-label="Search units"
            placeholder="Search code or name"
            className="h-8 w-52"
            maxLength={60}
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
          <ListDateFilter
            range={range}
            from={from}
            to={to}
            onChange={(next) => {
              setRange(next.range);
              setFrom(next.from);
              setTo(next.to);
            }}
          />
        </div>
        {query.data?.can.create && (
          <Button onClick={() => setEditing("new")}>
            <Plus />
            Add unit
          </Button>
        )}
      </div>
      <Loaded query={query}>
        {(d) => (
          <>
            <p className="text-[0.8125rem] text-muted-foreground" data-testid="unit-rights">
              {rightsLabel(d.can)}
              {!d.can.create && !d.can.edit && ". Adding or changing a unit needs the right given at the group."}
            </p>
            <Card className="overflow-hidden">
              {d.units.length === 0 ? (
                <EmptyState icon={<Ruler />} title="No units here">
                  {q.trim() ? "No unit matches the search." : status === "inactive" ? "No unit has been made inactive." : "The list is empty."}
                </EmptyState>
              ) : (
                <Table>
                  <THead>
                    <tr>
                      {fieldsOn(liveFields("units"), "list").map((f) => (
                        <TH key={f.key} data-field={f.key} className={f.key === "code" ? "w-28" : f.key === "itemsHere" ? "text-right" : undefined}>
                          {f.label}
                        </TH>
                      ))}
                      <TH className="w-56">
                        <span className="sr-only">Actions</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {d.units.map((u) => (
                      <TR key={u.id} data-unit={u.code}>
                        {fieldsOn(liveFields("units"), "list").map((f) => {
                          if (f.key === "code") return <TD key={f.key} className="font-mono font-medium">{u.code}</TD>;
                          if (f.key === "name") return <TD key={f.key}>{u.name}</TD>;
                          if (f.key === "measures") {
                            return (
                              <TD key={f.key}>
                                <Measure unit={u} />
                              </TD>
                            );
                          }
                          if (f.key === "itemsHere") return <TD key={f.key} className="text-right tabular-nums">{u.items}</TD>;
                          if (f.key === "status") {
                            return <TD key={f.key}>{u.active ? <Badge tone="success">Active</Badge> : <Badge tone="neutral">Inactive</Badge>}</TD>;
                          }
                          throw new Error(`missing renderer ${f.key}`);
                        })}
                        <TD>
                          <div className="flex justify-end gap-1">
                            {d.can.edit && (
                              <>
                                <Button variant="ghost" size="sm" aria-label={`Rename ${u.code}`} onClick={() => setEditing(u)}>
                                  <Pencil />
                                  Rename
                                </Button>
                                <Button variant="ghost" size="sm" aria-label={`Measure of ${u.code}`} onClick={() => setDefining(u)}>
                                  Measure
                                </Button>
                                <Button variant="ghost" size="sm" onClick={() => setSwitching(u)}>
                                  {u.active ? `Make ${u.code} inactive` : `Make ${u.code} active`}
                                </Button>
                              </>
                            )}
                            <Button variant="ghost" size="icon-sm" aria-label={`History of ${u.code}`} onClick={() => setHistory(u)}>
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
          </>
        )}
      </Loaded>
      {editing && <UnitDialog unit={editing === "new" ? null : editing} onClose={() => setEditing(null)} />}
      {switching && <SwitchDialog unit={switching} onClose={() => setSwitching(null)} />}
      {history && <HistoryDialog unit={history} onClose={() => setHistory(null)} />}
      {defining && <DefinitionDialog unit={defining} onClose={() => setDefining(null)} />}
    </div>
  );
}

/** UM-02: what a unit measures, its exact factor and decimals, in a few words. */
function Measure({ unit }: { unit: UnitOfMeasure }) {
  const dim = dimensionOf(unit.dimension);
  return (
    <div className="space-y-0.5 text-[0.8125rem]" data-testid={`measure-${unit.code}`}>
      {dim ? (
        <div>
          {dim.label} · 1 {unit.code} = {unit.baseFactor} {dim.base}
          {unit.standard && <span className="text-muted-foreground"> (standard)</span>}
        </div>
      ) : (
        <div className="text-muted-foreground">Unknown</div>
      )}
      <div className="text-muted-foreground">
        {unit.decimals === null ? "Up to 3 decimals" : unit.decimals === 0 ? "Whole numbers" : `Up to ${unit.decimals} decimals`}
        {unit.locked && " · locked, in use"}
      </div>
    </div>
  );
}

/**
 * UM-02: sets what a unit measures, its exact factor to the dimension's base and its decimals. A known
 * dimension and factor lock once an item or packing size uses the unit; only the fields changed are sent.
 */
function DefinitionDialog({ unit, onClose }: { unit: UnitOfMeasure; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [dimension, setDimension] = useState<Dimension | "">(unit.dimension ?? "");
  const [factor, setFactor] = useState(unit.baseFactor ?? "");
  const [decimals, setDecimals] = useState(unit.decimals === null ? "" : String(unit.decimals));
  const [tried, setTried] = useState(false);
  const [version, setVersion] = useState(unit.version);
  const [now, setNow] = useState<UnitState | null>(null);
  const dim = dimensionOf(dimension || null);
  const definitionChanged = (dimension || null) !== unit.dimension || (dimension !== "" && factor.trim() !== (unit.baseFactor ?? ""));
  const decimalsChanged = (decimals === "" ? null : Number(decimals)) !== unit.decimals;
  const factorProblem = tried && dimension !== "" && definitionChanged ? baseFactorProblem(factor) : null;
  const save = useMutation({
    mutationFn: () => {
      const body: Record<string, unknown> = { version };
      if (definitionChanged) {
        body.dimension = dimension || null;
        body.baseFactor = dimension ? factor.trim() : null;
      }
      if (decimalsChanged) body.decimals = decimals === "" ? null : Number(decimals);
      return call<UnitState>(`units/${unit.id}`, "PUT", body);
    },
    onSuccess: () => {
      toast.success(`${unit.code} saved for every company of the group.`);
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
    if (!definitionChanged && !decimalsChanged) {
      onClose();
      return;
    }
    if (dimension !== "" && definitionChanged && baseFactorProblem(factor)) return;
    save.mutate();
  };
  const conflict = now && changedMeanwhile(save.error) ? now : null;
  const errors = fieldErrors(save.error);
  const general = conflict ? null : formError(save.error, ["dimension", "baseFactor", "decimals"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={`What ${unit.code} measures`}
      description="The change shows in every company of the group and is kept in the unit's history."
      footer={
        <>
          <Button variant="ghost" disabled={save.isPending} onClick={onClose}>
            Cancel
          </Button>
          <Button loading={save.isPending} onClick={submit}>
            {conflict ? "Save anyway" : "Save"}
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
        {conflict && <ChangedMeanwhile now={conflict} what="change" />}
        {general && <Alert tone="error">{general}</Alert>}
        {unit.locked && (
          <Alert tone="info">
            {unit.groupItems} items and {unit.packs} packing sizes in the group use {unit.code}, so what it measures can no longer change. Decimals
            can still change while every packing size fits.
          </Alert>
        )}
        <OrderedFields
          defs={liveFields("units")}
          only={["dimension", "decimals"]}
          render={{
            dimension: () => (
              <>
                <Field label={labelOf(liveFields("units"), "dimension")} htmlFor="uom-dim" error={errors.dimension} hint="Nothing is guessed from the code or name. Leave it unknown if unsure.">
                  <Select id="uom-dim" disabled={unit.locked || save.isPending} value={dimension} onChange={(e) => setDimension(e.target.value as Dimension | "")}>
                    <option value="">Unknown</option>
                    {DIMENSIONS.map((d) => (
                      <option key={d.value} value={d.value}>
                        {d.label} (base {d.base})
                      </option>
                    ))}
                  </Select>
                </Field>
                {dimension !== "" && (
                  <Field
                    label={`1 ${unit.code} equals how many ${dim?.base}`}
                    htmlFor="uom-factor"
                    error={factorProblem ?? errors.baseFactor}
                    hint="Exact, up to 12 decimals, never rounded. Example: grams are 0.001 kg."
                  >
                    <Input
                      id="uom-factor"
                      inputMode="decimal"
                      disabled={unit.locked || save.isPending}
                      value={factor}
                      aria-invalid={!!(factorProblem ?? errors.baseFactor)}
                      onChange={(e) => setFactor(e.target.value)}
                    />
                  </Field>
                )}
              </>
            ),
            decimals: () => (
              <Field label={labelOf(liveFields("units"), "decimals")} htmlFor="uom-dec" error={errors.decimals} hint="How many decimal places a packing size in this unit may have.">
                <Select id="uom-dec" disabled={save.isPending} value={decimals} onChange={(e) => setDecimals(e.target.value)}>
                  <option value="">Not set (up to 3)</option>
                  {[0, 1, 2, 3].map((n) => (
                    <option key={n} value={String(n)}>
                      {n === 0 ? "0 (whole numbers)" : n}
                    </option>
                  ))}
                </Select>
              </Field>
            ),
          }}
        />
        <button type="submit" className="hidden" />
      </form>
    </FormDialog>
  );
}

/** The unit as it is now when someone else changed it first (HTTP 409), or null for any other error. */
function changedMeanwhile(err: unknown): UnitState | null {
  if (!(err instanceof ApiError) || err.status !== 409 || err.code !== "changed_meanwhile") return null;
  const d = err.details as Partial<UnitState> | undefined;
  return d && typeof d.version === "number" ? (d as UnitState) : null;
}

/** Tells the user what the unit is now, after someone else changed it, and that nothing of theirs was saved. */
function ChangedMeanwhile({ now, what }: { now: UnitState; what: string }) {
  return (
    <Alert tone="error" title="Someone else changed this unit">
      It is now named {now.name} and is {now.active ? "active" : "inactive"}. Your {what} was not saved. Check it, then save again if you still want
      it.
    </Alert>
  );
}

function UnitDialog({ unit, onClose }: { unit: UnitOfMeasure | null; onClose: () => void }) {
  const { base } = useMasterScope();
  const { call, refresh } = useMastersCall();
  const [code, setCode] = useState(unit?.code ?? "");
  const [name, setName] = useState(unit?.name ?? "");
  const [tried, setTried] = useState(false);
  // The version the rename is made from. After someone else's change it moves to theirs, so that
  // saving again is a deliberate choice made after seeing the unit as it is now.
  const [version, setVersion] = useState(unit?.version ?? 0);
  const [now, setNow] = useState<UnitState | null>(null);
  const codeProblem = unit ? null : unitCodeProblem(code, tried);
  const save = useMutation({
    mutationFn: () =>
      unit ? call<UnitState>(`units/${unit.id}`, "PUT", { name, version }) : call("units", "POST", { code: code.trim(), name }),
    onSuccess: () => {
      toast.success(unit ? `${unit.code} renamed.` : `${code.trim()} added for every company of the group.`);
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
      // A lost reply can leave the unit saved. A retry that finds the same code and name is that save, not a conflict.
      if (!unit && fieldErrors(e).code?.includes("already has the unit")) {
        const wantCode = code.trim().toUpperCase();
        const wantName = name.trim();
        void api<UnitsResponse>(`${base}/units?status=all&q=${encodeURIComponent(wantCode)}`)
          .then((listed) => {
            if (listed.units.some((u) => u.code === wantCode && u.name === wantName)) {
              toast.success(`${wantCode} added for every company of the group.`);
              refresh();
              onClose();
            }
          })
          .catch(() => undefined);
      }
    },
  });
  const submit = () => {
    if (save.isPending) return;
    setTried(true);
    if (!unit && unitCodeProblem(code, true)) return;
    save.mutate();
  };
  const conflict = now && changedMeanwhile(save.error) ? now : null;
  const errors = fieldErrors(save.error);
  const general = conflict ? null : formError(save.error, ["code", "name"]);
  const codeError = codeProblem ?? errors.code;
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={unit ? `Rename ${unit.code}` : "Add a unit"}
      description="The change shows in every company of the group."
      footer={
        <>
          <Button variant="ghost" disabled={save.isPending} onClick={onClose}>
            Cancel
          </Button>
          <Button loading={save.isPending} onClick={submit}>
            {conflict ? "Save my name anyway" : unit ? "Save name" : "Add unit"}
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
        {conflict && <ChangedMeanwhile now={conflict} what="new name" />}
        {general && <Alert tone="error">{general}</Alert>}
        <OrderedFields
          defs={liveFields("units")}
          only={["code", "name"]}
          render={{
            code: () => (
              <Field
                label={labelOf(liveFields("units"), "code")}
                htmlFor="uom-code"
                error={codeError}
                hint={unit ? "A unit's code cannot change: items and documents store it." : "2 to 8 capital letters, such as KGS. It cannot change later."}
              >
                <Input
                  id="uom-code"
                  className="font-mono uppercase"
                  required
                  disabled={!!unit || save.isPending}
                  value={code}
                  aria-invalid={!!codeError}
                  aria-describedby={codeError ? "uom-code-error" : "uom-code-hint"}
                  onChange={(e) => setCode(e.target.value.toUpperCase())}
                />
              </Field>
            ),
            name: () => (
              <Field label={labelOf(liveFields("units"), "name")} htmlFor="uom-name" error={errors.name}>
                <Input id="uom-name" maxLength={60} required disabled={save.isPending} value={name} aria-invalid={!!errors.name} aria-describedby={errors.name ? "uom-name-error" : undefined} onChange={(e) => setName(e.target.value)} />
              </Field>
            ),
          }}
        />
        <button type="submit" className="hidden" />
      </form>
    </FormDialog>
  );
}

function SwitchDialog({ unit, onClose }: { unit: UnitOfMeasure; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [version, setVersion] = useState(unit.version);
  const [now, setNow] = useState<UnitState | null>(null);
  // Only the status is sent: the name is left as it is, whoever changed it last.
  const save = useMutation({
    mutationFn: () => call<UnitState>(`units/${unit.id}`, "PUT", { isActive: !unit.active, version }),
    onSuccess: () => {
      toast.success(unit.active ? `${unit.code} is now inactive.` : `${unit.code} is active again.`);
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
  const already = conflict && conflict.active === !unit.active;
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={unit.active ? `Make ${unit.code} inactive?` : `Make ${unit.code} active again?`}
      confirmLabel={conflict ? (unit.active ? "Make inactive anyway" : "Make active anyway") : unit.active ? "Make inactive" : "Make active"}
      destructive={unit.active}
      loading={save.isPending}
      onConfirm={() => save.mutate()}
    >
      {conflict && <ChangedMeanwhile now={conflict} what={unit.active ? "change to inactive" : "change to active"} />}
      {already && <p>It is already {conflict.active ? "active" : "inactive"}, so saving again changes nothing.</p>}
      {unit.active ? (
        <>
          <p>New items in every company of the group will no longer offer {unit.code}.</p>
          <p>Items that already use it keep it, and documents are not changed. You can make it active again later.</p>
        </>
      ) : (
        <p>Items in every company of the group can choose {unit.code} again.</p>
      )}
    </ConfirmDialog>
  );
}

/**
 * The words after the action's own label in the history: the new name for an added unit, and every
 * other change the entry made, so an entry that renamed a unit and changed its status shows both.
 */
function describe(e: UnitHistoryEntry) {
  if (e.action === "master.uom_created") return String(e.details.name ?? "");
  const name = e.details.name as { from?: unknown; to?: unknown } | undefined;
  const rename = name && typeof name === "object" ? `${String(name.from ?? "")} → ${String(name.to ?? "")}` : "";
  const others = unitChanges(e.action, e.details).filter((p) => !p.startsWith("renamed") && !p.startsWith("made "));
  if (e.action === "master.uom_updated") {
    const status = unitChanges(e.action, e.details).filter((p) => !p.startsWith("renamed"));
    return [rename, ...status].filter(Boolean).join(", and ");
  }
  return [rename ? `and renamed ${rename}` : "", ...others].filter(Boolean).join(", and ");
}

function HistoryDialog({ unit, onClose }: { unit: UnitOfMeasure; onClose: () => void }) {
  const query = useMasters<{ history: UnitHistoryEntry[] }>(`units/${unit.id}/history`);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`History of ${unit.code}`}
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
            <p className="text-sm text-muted-foreground">No changes since the list was set up.</p>
          ) : (
            <ul className="space-y-3 text-sm">
              {d.history.map((e, i) => (
                <li key={i} className="space-y-0.5">
                  <div className="font-medium">
                    {UNIT_ACTION[e.action] ?? e.action} {describe(e) && <span className="font-normal">{describe(e)}</span>}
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

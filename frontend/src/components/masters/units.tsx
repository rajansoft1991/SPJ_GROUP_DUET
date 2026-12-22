"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { History, Pencil, Plus, Ruler } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import {
  UNIT_ACTION, unitChanges, unitCodeProblem, useMasters, useMastersCall,
  type UnitHistoryEntry, type UnitOfMeasure, type UnitState, type UnitStatus, type UnitsResponse,
} from "@/lib/masters";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, EmptyState, FormDialog, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { AdminPage, Loaded, Segmented, fieldErrors, formError } from "@/components/admin/shared";
import { rightsLabel } from "./dashboard";

/**
 * Units of measure (MR-PRD-02): one list for every company of the group. Units are never deleted:
 * items and documents store the code, so a unit no longer wanted is made inactive and can be made
 * active again. The code cannot change after it is added.
 */
export function UnitsView() {
  const { href } = useCompany();
  return (
    <AdminPage
      resource="master.uom"
      section="Masters"
      title="Units of measure"
      description="One list for every company of the group. Items choose their unit from the active units."
      crumbs={[{ label: "Master Dashboard", href: href("masters") }, { label: "Units of measure" }]}
    >
      <UnitsBody />
    </AdminPage>
  );
}

function UnitsBody() {
  const [status, setStatus] = useState<UnitStatus>("active");
  const [q, setQ] = useState("");
  const query = useMasters<UnitsResponse>(`units?status=${status}&q=${encodeURIComponent(q.trim())}`);
  const [editing, setEditing] = useState<UnitOfMeasure | "new" | null>(null);
  const [switching, setSwitching] = useState<UnitOfMeasure | null>(null);
  const [history, setHistory] = useState<UnitOfMeasure | null>(null);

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
                      <TH className="w-28">Code</TH>
                      <TH>Name</TH>
                      <TH className="text-right">Items here</TH>
                      <TH>Status</TH>
                      <TH className="w-56">
                        <span className="sr-only">Actions</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {d.units.map((u) => (
                      <TR key={u.id} data-unit={u.code}>
                        <TD className="font-mono font-medium">{u.code}</TD>
                        <TD>{u.name}</TD>
                        <TD className="text-right tabular-nums">{u.items}</TD>
                        <TD>{u.active ? <Badge tone="success">Active</Badge> : <Badge tone="neutral">Inactive</Badge>}</TD>
                        <TD>
                          <div className="flex justify-end gap-1">
                            {d.can.edit && (
                              <>
                                <Button variant="ghost" size="sm" aria-label={`Rename ${u.code}`} onClick={() => setEditing(u)}>
                                  <Pencil />
                                  Rename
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
    </div>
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
        <Field
          label="Code"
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
        <Field label="Name" htmlFor="uom-name" error={errors.name}>
          <Input id="uom-name" maxLength={60} required disabled={save.isPending} value={name} aria-invalid={!!errors.name} aria-describedby={errors.name ? "uom-name-error" : undefined} onChange={(e) => setName(e.target.value)} />
        </Field>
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
  if (e.action === "master.uom_updated") {
    const status = unitChanges(e.action, e.details).filter((p) => !p.startsWith("renamed"));
    return [rename, ...status].filter(Boolean).join(", and ");
  }
  return rename ? `and renamed ${rename}` : "";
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

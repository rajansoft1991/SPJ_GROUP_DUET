"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { History, Pencil, Plus, Ruler } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import {
  UNIT_ACTION, useMasters, useMastersCall, type UnitHistoryEntry, type UnitOfMeasure, type UnitStatus, type UnitsResponse,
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

function UnitDialog({ unit, onClose }: { unit: UnitOfMeasure | null; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const [code, setCode] = useState(unit?.code ?? "");
  const [name, setName] = useState(unit?.name ?? "");
  const save = useMutation({
    mutationFn: () => (unit ? call(`units/${unit.id}`, "PUT", { name }) : call("units", "POST", { code, name })),
    onSuccess: () => {
      toast.success(unit ? `${unit.code} renamed.` : `${code} added for every company of the group.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["code", "name"]);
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
          <Button loading={save.isPending} onClick={() => save.mutate()}>
            {unit ? "Save name" : "Add unit"}
          </Button>
        </>
      }
    >
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <Field
          label="Code"
          htmlFor="uom-code"
          error={errors.code}
          hint={unit ? "A unit's code cannot change: items and documents store it." : "2 to 8 capital letters, such as KGS. It cannot change later."}
        >
          <Input
            id="uom-code"
            className="font-mono uppercase"
            maxLength={8}
            required
            disabled={!!unit}
            value={code}
            aria-invalid={!!errors.code}
            onChange={(e) => setCode(e.target.value.toUpperCase().replace(/[^A-Z]/g, ""))}
          />
        </Field>
        <Field label="Name" htmlFor="uom-name" error={errors.name}>
          <Input id="uom-name" maxLength={60} required value={name} aria-invalid={!!errors.name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <button type="submit" className="hidden" />
      </form>
    </FormDialog>
  );
}

function SwitchDialog({ unit, onClose }: { unit: UnitOfMeasure; onClose: () => void }) {
  const { call, refresh } = useMastersCall();
  const save = useMutation({
    mutationFn: () => call(`units/${unit.id}`, "PUT", { name: unit.name, isActive: !unit.active }),
    onSuccess: () => {
      toast.success(unit.active ? `${unit.code} is now inactive.` : `${unit.code} is active again.`);
      refresh();
      onClose();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && !save.isPending && onClose()}
      title={unit.active ? `Make ${unit.code} inactive?` : `Make ${unit.code} active again?`}
      confirmLabel={unit.active ? "Make inactive" : "Make active"}
      destructive={unit.active}
      loading={save.isPending}
      onConfirm={() => save.mutate()}
    >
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

function describe(e: UnitHistoryEntry) {
  const name = e.details.name as { from?: string; to?: string } | undefined;
  if (e.action === "master.uom_updated" && name) return `${name.from} → ${name.to}`;
  if (e.action === "master.uom_created") return String(e.details.name ?? "");
  return "";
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

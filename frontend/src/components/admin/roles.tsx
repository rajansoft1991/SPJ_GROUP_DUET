"use client";

import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ChevronRight, Pencil, Plus, Search, ShieldCheck, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useAdmin, useAdminCall, type MatrixModule, type ApprovalLimit, type OwnRecords, type RoleDetail, type RoleRow, type RoleScope, type RolesResponse } from "@/lib/admin";
import { errorMessage } from "@/lib/api";
import { matchesSearch } from "@/lib/search";
import { ACTIONS, type Action } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Checkbox, ConfirmDialog, FormDialog, Select, Table, TD, TH, THead, TR, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { ACTION_LABEL, AdminPage, fieldErrors, formError, Loaded } from "./shared";

const SCOPE: Record<RoleScope, { label: string; tone: "neutral" | "primary" | "outline" }> = {
  template: { label: "Standard", tone: "outline" },
  group: { label: "Whole group", tone: "neutral" },
  company: { label: "This company", tone: "primary" },
};

function ScopeBadge({ role }: { role: RoleRow }) {
  if (role.system) return <Badge tone="primary">Built-in</Badge>;
  const s = SCOPE[role.scope];
  return <Badge tone={s.tone}>{s.label}</Badge>;
}

// ---------- List ----------

export function RolesView() {
  const roles = useAdmin<RolesResponse>("roles");
  const [creating, setCreating] = useState(false);
  return (
    <AdminPage
      resource="admin.role"
      title="Roles"
      description="A role is a set of permissions. Give it to people on Users and access, for the whole group, a business type, this company or one branch."
      actions={
        roles.data?.canCreate && (
          <Button onClick={() => setCreating(true)}>
            <Plus />
            New role
          </Button>
        )
      }
    >
      <Loaded query={roles}>{(data) => <RoleTable roles={data.roles} />}</Loaded>
      {creating && roles.data && <CreateRoleDialog roles={roles.data.roles} onClose={() => setCreating(false)} />}
    </AdminPage>
  );
}

function RoleTable({ roles }: { roles: RoleRow[] }) {
  const { href } = useCompany();
  return (
    <Card className="overflow-hidden">
      <Table>
        <THead>
          <tr>
            <TH>Role</TH>
            <TH>Shared with</TH>
            <TH className="text-right">Permissions</TH>
            <TH className="text-right">People here</TH>
            <TH className="w-10">
              <span className="sr-only">Open</span>
            </TH>
          </tr>
        </THead>
        <tbody>
          {roles.map((r) => (
            <TR key={r.id} className="group relative hover:bg-hover/60">
              <TD>
                <Link href={href(`admin/roles/${r.id}`)} className="font-medium after:absolute after:inset-0 hover:underline focus-visible:outline-none">
                  {r.name}
                </Link>
                <div className="max-w-xl text-[0.8125rem] text-muted-foreground">{r.description || r.code}</div>
              </TD>
              <TD>
                <ScopeBadge role={r} />
              </TD>
              <TD className="text-right tabular-nums">{r.system ? "All" : r.permissions}</TD>
              <TD className="text-right tabular-nums">{r.users}</TD>
              <TD>
                <ChevronRight className="size-4 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
              </TD>
            </TR>
          ))}
        </tbody>
      </Table>
    </Card>
  );
}

const codeFrom = (name: string) =>
  name
    .toUpperCase()
    .replace(/[^A-Z0-9]+/g, "_")
    .replace(/^[^A-Z]+|_+$/g, "")
    .slice(0, 40);

function CreateRoleDialog({ roles, onClose }: { roles: RoleRow[]; onClose: () => void }) {
  const router = useRouter();
  const { href, company } = useCompany();
  const { call, refresh } = useAdminCall();
  const [name, setName] = useState("");
  const [code, setCode] = useState("");
  const [codeTouched, setCodeTouched] = useState(false);
  const [description, setDescription] = useState("");
  const [copyFrom, setCopyFrom] = useState("");
  const create = useMutation({
    mutationFn: () =>
      call<{ id: string }>("roles", "POST", { name, code: codeTouched ? code : codeFrom(name), description, copyFrom: copyFrom || undefined }),
    onSuccess: (r) => {
      toast.success(`${name} created. Now choose its permissions.`);
      refresh();
      onClose();
      router.push(href(`admin/roles/${r.id}`));
    },
  });
  const errors = fieldErrors(create.error);
  const general = formError(create.error, ["name", "code", "description", "copyFrom"]);

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title="New role"
      description={`The role belongs to ${company.name}: it can be given here and at its branches.`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="role-form" type="submit" loading={create.isPending}>
            Create role
          </Button>
        </>
      }
    >
      <form
        id="role-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          create.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <Field label="Name" htmlFor="role-name" error={errors.name}>
          <Input id="role-name" required autoFocus value={name} maxLength={60} aria-invalid={!!errors.name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Code" htmlFor="role-code" error={errors.code} hint="Used in exports and the audit log. Cannot change later.">
          <Input
            id="role-code"
            className="font-mono uppercase"
            value={codeTouched ? code : codeFrom(name)}
            maxLength={40}
            aria-invalid={!!errors.code}
            onChange={(e) => {
              setCodeTouched(true);
              setCode(e.target.value.toUpperCase());
            }}
          />
        </Field>
        <Field label="Description (optional)" htmlFor="role-desc" error={errors.description}>
          <Textarea id="role-desc" rows={2} maxLength={200} value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
        <Field label="Start from" htmlFor="role-copy" error={errors.copyFrom} hint="Copies its permissions, which you can then change.">
          <Select id="role-copy" value={copyFrom} onChange={(e) => setCopyFrom(e.target.value)}>
            <option value="">No permissions</option>
            {roles
              .filter((r) => !r.system)
              .map((r) => (
                <option key={r.id} value={r.id}>
                  {r.name}
                </option>
              ))}
          </Select>
        </Field>
      </form>
    </FormDialog>
  );
}

// ---------- Detail and permission matrix ----------

export function RoleDetailView() {
  const { roleId } = useParams<{ roleId: string }>();
  const { href } = useCompany();
  const detail = useAdmin<RoleDetail>(`roles/${roleId}`);
  const name = detail.data?.role.name ?? "Role";
  return (
    <AdminPage resource="admin.role" title={name} crumbs={[{ label: "Roles", href: href("admin/roles") }, { label: name }]}>
      <Loaded query={detail} rows={10}>
        {(d) => <RoleEditor d={d} />}
      </Loaded>
    </AdminPage>
  );
}

type Perms = Record<string, Action[]>;

function grantedOf(modules: MatrixModule[]): Perms {
  const out: Perms = {};
  for (const m of modules) for (const r of m.resources) if (r.granted.length) out[r.code] = r.granted;
  return out;
}

function RoleEditor({ d }: { d: RoleDetail }) {
  const { role, modules } = d;
  const router = useRouter();
  const { href } = useCompany();
  const { call, refresh } = useAdminCall();
  const initial = useMemo(() => grantedOf(modules), [modules]);
  const [perms, setPerms] = useState<Perms>(initial);
  // When the saved permissions change (after a save, or someone else's), start again from them;
  // search and filter stay as they are. A refetch with the same permissions keeps unsaved ticks.
  const signature = JSON.stringify(initial);
  const [base, setBase] = useState(signature);
  if (base !== signature) {
    setBase(signature);
    setPerms(initial);
  }
  const [search, setSearch] = useState("");
  const [onlyGranted, setOnlyGranted] = useState(false);
  const [editingName, setEditingName] = useState(false);
  const [deleting, setDeleting] = useState(false);

  // Original grants may always be removed; new ones only where the editor holds them.
  const original = (res: string, a: Action) => !!initial[res]?.includes(a);
  const has = (res: string, a: Action) => !!perms[res]?.includes(a);
  const editable = (r: MatrixModule["resources"][number], a: Action) =>
    role.canEdit && r.supported.includes(a) && (original(r.code, a) || r.grantable.includes(a));

  const set = (res: string, a: Action, on: boolean) =>
    setPerms((p) => {
      const cur = new Set(p[res] ?? []);
      if (on) cur.add(a);
      else cur.delete(a);
      // Most actions are useless without View: turning one on turns View on; turning View off clears the row.
      if (on && a !== "VIEW") cur.add("VIEW");
      if (!on && a === "VIEW") cur.clear();
      const next = { ...p, [res]: ACTIONS.filter((x) => cur.has(x)) };
      if (next[res].length === 0) delete next[res];
      return next;
    });

  const changes = useMemo(() => {
    let added = 0;
    let removed = 0;
    const keys = new Set([...Object.keys(initial), ...Object.keys(perms)]);
    for (const k of keys) {
      const a = new Set(initial[k] ?? []);
      const b = new Set(perms[k] ?? []);
      for (const x of b) if (!a.has(x)) added++;
      for (const x of a) if (!b.has(x)) removed++;
    }
    return { added, removed };
  }, [initial, perms]);
  const dirty = changes.added + changes.removed > 0;

  const save = useMutation({
    mutationFn: () => call<{ added: number; removed: number }>(`roles/${role.id}/permissions`, "PUT", { permissions: perms }),
    onSuccess: (r) => {
      toast.success(`Saved: ${r.added} added, ${r.removed} removed. Everyone with ${role.name} has the new permissions now.`);
      refresh(true);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const remove = useMutation({
    mutationFn: () => call(`roles/${role.id}`, "DELETE"),
    onSuccess: () => {
      toast.success(`${role.name} deleted.`);
      refresh();
      router.push(href("admin/roles"));
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDeleting(false);
    },
  });

  const q = search.trim();
  const shown = modules
    .map((m) => ({
      ...m,
      resources: m.resources.filter(
        (r) => matchesSearch(q, { name: `${r.name} ${m.name}` }) && (!onlyGranted || (perms[r.code]?.length ?? 0) > 0),
      ),
    }))
    .filter((m) => m.resources.length > 0);
  const total = Object.values(perms).reduce((n, l) => n + l.length, 0);

  return (
    <div className="space-y-5">
      <Card className="flex flex-col gap-4 p-5 md:flex-row md:items-start md:justify-between">
        <div className="space-y-1.5">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-lg font-semibold">{role.name}</h2>
            <ScopeBadge role={role} />
            <code className="rounded bg-muted px-1.5 py-0.5 text-[0.75rem] text-muted-foreground">{role.code}</code>
          </div>
          <p className="max-w-2xl text-sm text-muted-foreground">{role.description || "No description."}</p>
          <p className="text-[0.8125rem] text-muted-foreground">
            {role.system ? "Every permission" : `${total} permissions`} · held by {role.users} {role.users === 1 ? "person" : "people"} in this company
          </p>
        </div>
        <div className="flex gap-2">
          {role.canEdit && (
            <Button variant="outline" size="sm" onClick={() => setEditingName(true)}>
              <Pencil />
              Rename
            </Button>
          )}
          {role.canDelete && (
            <Button variant="ghost" size="sm" className="text-destructive hover:text-destructive" onClick={() => setDeleting(true)}>
              <Trash2 />
              Delete
            </Button>
          )}
        </div>
      </Card>

      {role.readOnlyReason && (
        <Alert tone="info" title="You can look but not change this role">
          {role.readOnlyReason}
          {!role.system && " To give someone a variation, create a role for this company starting from this one."}
        </Alert>
      )}
      {role.canEdit && (
        <p className="text-[0.8125rem] text-muted-foreground">
          You can only add permissions you hold yourself. Boxes you cannot tick are greyed out. Turning on any action also turns on View.
        </p>
      )}

      {!role.system && (
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="relative sm:w-72">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input aria-label="Find a screen" placeholder="Find a screen or module" className="h-9 pl-9" value={search} onChange={(e) => setSearch(e.target.value)} />
          </div>
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={onlyGranted} onCheckedChange={(v) => setOnlyGranted(v === true)} />
            Only screens with permissions
          </label>
        </div>
      )}

      {role.system ? (
        <Card className="p-5 text-sm text-muted-foreground">
          <ShieldCheck className="mb-2 size-5 text-primary" />
          Built-in administrator roles always include every action on every screen, including screens added later.
        </Card>
      ) : (
        shown.map((m) => (
          <Card key={m.code} className="overflow-hidden">
            <div className="flex items-center justify-between gap-3 border-b px-4 py-3">
              <h3 className="font-semibold">{m.name}</h3>
              {!m.enabled && <Badge tone="outline">Switched off for this company</Badge>}
            </div>
            <Table className="min-w-[44rem]">
              <THead>
                <tr>
                  <TH className="w-[14rem]">Screen</TH>
                  {ACTIONS.map((a) => (
                    <TH key={a} className="px-2 text-center">
                      {ACTION_LABEL[a]}
                    </TH>
                  ))}
                  <TH className="px-2 text-center">All</TH>
                </tr>
              </THead>
              <tbody>
                {m.resources.map((r) => {
                  const toggleable = r.supported.filter((a) => editable(r, a));
                  const onCount = toggleable.filter((a) => has(r.code, a)).length;
                  const all = toggleable.length > 0 && onCount === toggleable.length;
                  return (
                    <TR key={r.code} className="hover:bg-hover/40">
                      <TD className="py-2 font-medium">{r.name}</TD>
                      {ACTIONS.map((a) => (
                        <TD key={a} className="px-2 py-2 text-center">
                          {r.supported.includes(a) ? (
                            <Checkbox
                              className="mx-auto"
                              aria-label={`${ACTION_LABEL[a]} on ${r.name}`}
                              checked={has(r.code, a)}
                              disabled={!editable(r, a)}
                              onCheckedChange={(v) => set(r.code, a, v === true)}
                            />
                          ) : (
                            <span className="text-muted-foreground/40" aria-label="Not available">
                              –
                            </span>
                          )}
                        </TD>
                      ))}
                      <TD className="px-2 py-2 text-center">
                        <Checkbox
                          className="mx-auto"
                          aria-label={`Every action you can give on ${r.name}`}
                          disabled={toggleable.length === 0}
                          checked={all ? true : onCount > 0 ? "indeterminate" : false}
                          onCheckedChange={() =>
                            setPerms((p) => {
                              const keep = (p[r.code] ?? []).filter((a) => !toggleable.includes(a));
                              const next = all ? keep : ACTIONS.filter((a) => keep.includes(a) || toggleable.includes(a));
                              const out = { ...p, [r.code]: next };
                              if (next.length === 0) delete out[r.code];
                              return out;
                            })
                          }
                        />
                      </TD>
                    </TR>
                  );
                })}
              </tbody>
            </Table>
          </Card>
        ))
      )}
      {!role.system && shown.length === 0 && <p className="py-10 text-center text-sm text-muted-foreground">No screens match.</p>}

      {dirty && (
        <div className="sticky bottom-4 z-20">
          <div className="flex flex-col gap-3 rounded-xl border bg-card/95 px-4 py-3 shadow-lg backdrop-blur sm:flex-row sm:items-center sm:justify-between">
            <p className="text-sm">
              <span className="font-medium">Unsaved changes:</span>{" "}
              <span className="text-muted-foreground">
                {changes.added} added, {changes.removed} removed. They apply to everyone with this role.
              </span>
            </p>
            <div className="flex gap-2">
              <Button variant="ghost" onClick={() => setPerms(initial)}>
                Discard
              </Button>
              <Button loading={save.isPending} onClick={() => save.mutate()}>
                Save permissions
              </Button>
            </div>
          </div>
        </div>
      )}

      {!role.system && <OwnRecordsCard role={role} rows={d.own ?? []} />}
      {!role.system && <ApprovalLimits role={role} limits={d.limits ?? []} />}

      {editingName && <RenameDialog role={role} onClose={() => setEditingName(false)} />}
      <ConfirmDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={`Delete ${role.name}?`}
        confirmLabel="Delete role"
        destructive
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      >
        <p>It moves to the Recycle Bin, where it can be restored. A role can only be deleted when no one holds it.</p>
      </ConfirmDialog>
    </div>
  );
}

// ---------- Own records only ----------

function OwnRecordsCard({ role, rows: all }: { role: RoleRow; rows: OwnRecords[] }) {
  const { call, refresh } = useAdminCall();
  // Screens the role can see, plus any still marked from before.
  const rows = all.filter((o) => o.canView || o.own);
  const initial = rows.filter((o) => o.own).map((o) => o.resource);
  const signature = JSON.stringify(initial);
  const [base, setBase] = useState(signature);
  const [chosen, setChosen] = useState<string[]>(initial);
  if (base !== signature) {
    setBase(signature);
    setChosen(initial);
  }
  const dirty = JSON.stringify([...chosen].sort()) !== JSON.stringify([...initial].sort());
  const save = useMutation({
    mutationFn: () => call(`roles/${role.id}/own`, "PUT", { resources: chosen.filter((r) => rows.find((o) => o.resource === r)?.canView) }),
    onSuccess: () => {
      toast.success(`Saved. It applies to everyone with ${role.name} now.`);
      refresh(true);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (rows.length === 0) return null;
  return (
    <Card className="overflow-hidden">
      <div className="space-y-1 border-b px-4 py-3">
        <h3 className="font-semibold">Own records only</h3>
        <p className="text-[0.8125rem] text-muted-foreground">
          Tick a screen to let someone with this role see and work on only the documents they created there, for example a salesperson and their own orders. If
          another of their roles shows everyone&apos;s documents, they see everyone&apos;s.
        </p>
      </div>
      <ul className="divide-y">
        {rows.map((o) => (
          <li key={o.resource} className="flex items-center gap-3 px-4 py-2.5">
            <Checkbox
              id={`own-${o.resource}`}
              disabled={!role.canEdit || !o.canView}
              checked={chosen.includes(o.resource)}
              onCheckedChange={(v) => setChosen((c) => (v === true ? [...c, o.resource] : c.filter((r) => r !== o.resource)))}
            />
            <label htmlFor={`own-${o.resource}`} className="text-sm font-medium first-letter:uppercase">
              {o.label}
              {!o.canView && <span className="ml-2 text-[0.75rem] font-normal text-muted-foreground">(role cannot see this screen now)</span>}
            </label>
          </li>
        ))}
      </ul>
      {role.canEdit && (
        <div className="flex justify-end gap-2 border-t px-4 py-3">
          {dirty && (
            <Button variant="ghost" onClick={() => setChosen(initial)}>
              Discard
            </Button>
          )}
          <Button disabled={!dirty} loading={save.isPending} onClick={() => save.mutate()}>
            Save
          </Button>
        </div>
      )}
    </Card>
  );
}

// ---------- Approval limits ----------

const limitText = (v: string | null) => (v === null ? "" : v.replace(/\.00$/, ""));

export function ApprovalLimits({ role, limits }: { role: RoleRow; limits: ApprovalLimit[] }) {
  const { call, refresh } = useAdminCall();
  // A limited administrator needs to set the ceiling before enabling Approve.
  const rows = limits.filter((l) => l.canApprove || l.maxAmount !== null || (l.canSet && l.editorMax != null));
  const initial: Record<string, string> = Object.fromEntries(rows.map((l) => [l.resource, limitText(l.maxAmount)]));
  const signature = JSON.stringify(initial);
  const [base, setBase] = useState(signature);
  const [values, setValues] = useState<Record<string, string>>(initial);
  if (base !== signature) {
    setBase(signature);
    setValues(initial);
  }
  const dirty = JSON.stringify(values) !== signature;
  const save = useMutation({
    mutationFn: () => call(`roles/${role.id}/limits`, "PUT", { limits: values }),
    onSuccess: () => {
      toast.success(`Approval limits saved. They apply to everyone with ${role.name} now.`);
      refresh(true);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const errors = fieldErrors(save.error);
  if (rows.length === 0) return null;
  return (
    <Card className="overflow-hidden">
      <div className="space-y-1 border-b px-4 py-3">
        <h3 className="font-semibold">Approval limits</h3>
        <p className="text-[0.8125rem] text-muted-foreground">
          Set a limit before enabling Approve. A blank limit means unlimited approval and requires unlimited authority on that screen.
        </p>
      </div>
      <Table className="min-w-[28rem]">
        <THead>
          <tr>
            <TH>Screen</TH>
            <TH className="w-[14rem]">Approve up to (₹)</TH>
          </tr>
        </THead>
        <tbody>
          {rows.map((l) => (
            <TR key={l.resource}>
              <TD className="py-2 font-medium first-letter:uppercase">
                {l.label}
                {!l.canApprove && <span className="ml-2 text-[0.75rem] font-normal text-muted-foreground">(role cannot approve here now)</span>}
              </TD>
              <TD className="py-2">
                <Input
                  aria-label={`Approval limit for ${l.label}`}
                  inputMode="decimal"
                  placeholder="No limit"
                  className="h-9"
                  disabled={!role.canEdit || !l.canSet}
                  value={values[l.resource] ?? ""}
                  onChange={(e) => setValues((v) => ({ ...v, [l.resource]: e.target.value }))}
                />
                {l.canSet && l.editorMax != null && <span className="text-xs text-muted-foreground">Your maximum is ₹{l.editorMax}</span>}
                {errors[`limits.${l.resource}`] && <p className="mt-1 text-[0.75rem] text-destructive">{errors[`limits.${l.resource}`]}</p>}
              </TD>
            </TR>
          ))}
        </tbody>
      </Table>
      {role.canEdit && (
        <div className="flex justify-end gap-2 border-t px-4 py-3">
          {dirty && (
            <Button variant="ghost" onClick={() => setValues(initial)}>
              Discard
            </Button>
          )}
          <Button disabled={!dirty} loading={save.isPending} onClick={() => save.mutate()}>
            Save limits
          </Button>
        </div>
      )}
    </Card>
  );
}

function RenameDialog({ role, onClose }: { role: RoleRow; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const [name, setName] = useState(role.name);
  const [description, setDescription] = useState(role.description);
  const save = useMutation({
    mutationFn: () => call(`roles/${role.id}`, "PUT", { name, description }),
    onSuccess: () => {
      toast.success("Role updated.");
      refresh(true);
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["name", "description"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title="Rename role"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="rename-form" type="submit" loading={save.isPending}>
            Save
          </Button>
        </>
      }
    >
      <form
        id="rename-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <Field label="Name" htmlFor="rn-name" error={errors.name}>
          <Input id="rn-name" required value={name} maxLength={60} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Description" htmlFor="rn-desc" error={errors.description}>
          <Textarea id="rn-desc" rows={2} maxLength={200} value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
      </form>
    </FormDialog>
  );
}


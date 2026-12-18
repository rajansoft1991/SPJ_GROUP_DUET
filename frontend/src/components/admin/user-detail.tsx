"use client";

import { useParams } from "next/navigation";
import { useMemo, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Ban, KeyRound, Lock, Mail, Plus, ShieldCheck, Trash2, UserCheck } from "lucide-react";
import { toast } from "sonner";
import {
  useAdmin,
  useAdminCall,
  type AdminGrant,
  type Effective,
  type GrantOptions,
  type MatrixModule,
  type Override,
  type UserDetail,
} from "@/lib/admin";
import { errorMessage } from "@/lib/api";
import { ACTIONS, type Action } from "@/lib/types";
import { cn, timeAgo } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, EmptyState, FormDialog, Select, Switch, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Avatar, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { Tooltip } from "@/components/ui/overlay";
import { useCompany } from "@/components/shell/context";
import { emptyGrant, GrantFields, grantComplete, grantBody, type GrantValue } from "./grant-fields";
import { ACTION_LABEL, AdminPage, fieldErrors, formatDate, formError, LevelBadge, Loaded, today } from "./shared";
import { statusOf } from "./users";

export function UserDetailView() {
  const { userId } = useParams<{ userId: string }>();
  const { href } = useCompany();
  const detail = useAdmin<UserDetail>(`users/${userId}`);
  const name = detail.data?.user.fullName ?? "User";

  return (
    <AdminPage
      resource="admin.user"
      title={name}
      crumbs={[{ label: "Users and access", href: href("admin/users") }, { label: name }]}
    >
      <Loaded query={detail} rows={8}>
        {(d) => <UserDetailBody d={d} />}
      </Loaded>
    </AdminPage>
  );
}

function UserDetailBody({ d }: { d: UserDetail }) {
  const { user } = d;
  const editable = d.canEdit && !user.self && !user.superAdmin;
  return (
    <div className="space-y-6">
      <ProfileCard d={d} />
      {user.self && (
        <Alert tone="info" title="This is your own account">
          You cannot change your own access. Ask another administrator if it needs to change.
        </Alert>
      )}
      {user.superAdmin && !user.self && (
        <Alert tone="info" title="Super admin">
          Super admins hold every permission in every company. Their access is managed by the platform, not here.
        </Alert>
      )}
      <div className="grid gap-6 2xl:grid-cols-[minmax(0,1fr)_26rem]">
        <div className="min-w-0 space-y-6">
          <GrantsCard d={d} editable={editable} />
          <OverridesCard key={JSON.stringify([d.denyOnly, d.overrides])} d={d} editable={editable} />
        </div>
        <EffectiveCard d={d} />
      </div>
    </div>
  );
}

// ---------- Profile and sign-in ----------

function ProfileCard({ d }: { d: UserDetail }) {
  const { user } = d;
  const { call, refresh } = useAdminCall();
  const [confirmStatus, setConfirmStatus] = useState(false);
  const s = statusOf(user);
  const disabled = user.status === "disabled";

  const sendLink = useMutation({
    mutationFn: () => call<{ kind: string; message: string }>(`users/${user.id}/send-link`, "POST"),
    onSuccess: (r) => {
      toast.success(r.message);
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const setStatus = useMutation({
    mutationFn: () => call(`users/${user.id}/status`, "PUT", { status: disabled ? "active" : "disabled" }),
    onSuccess: () => {
      toast.success(disabled ? `${user.fullName} can sign in again.` : `${user.fullName} can no longer sign in.`);
      setConfirmStatus(false);
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  const canLink = d.canEdit && !user.self && !disabled && !user.superAdmin;

  return (
    <Card>
      <div className="flex flex-col gap-4 p-5 md:flex-row md:items-center md:justify-between">
        <div className="flex min-w-0 items-center gap-4">
          <Avatar name={user.fullName} className="size-12 text-sm" />
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-lg font-semibold">{user.fullName}</h2>
              <Badge tone={s.tone}>{s.label}</Badge>
              {user.superAdmin && <Badge tone="primary">Super admin</Badge>}
              {user.mustChangePassword && <Badge tone="outline">Must change password</Badge>}
            </div>
            <p className="truncate text-sm text-muted-foreground">{user.email}</p>
            <p className="text-[0.8125rem] text-muted-foreground">
              {user.lastLoginAt ? `Last signed in ${timeAgo(user.lastLoginAt)}` : "Has not signed in yet"} · Account created{" "}
              {formatDate(user.createdAt)}
            </p>
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          {canLink && (
            <Button variant="outline" loading={sendLink.isPending} onClick={() => sendLink.mutate()}>
              {user.invitePending ? <Mail /> : <KeyRound />}
              {user.invitePending ? "Resend invite" : "Send reset link"}
            </Button>
          )}
          {d.canManageStatus && !user.self && !user.superAdmin && (
            <Button variant={disabled ? "outline" : "ghost"} className={cn(!disabled && "text-destructive hover:text-destructive")} onClick={() => setConfirmStatus(true)}>
              {disabled ? <UserCheck /> : <Ban />}
              {disabled ? "Turn sign-in on" : "Turn sign-in off"}
            </Button>
          )}
        </div>
      </div>
      <ConfirmDialog
        open={confirmStatus}
        onOpenChange={setConfirmStatus}
        title={disabled ? `Let ${user.fullName} sign in again?` : `Stop ${user.fullName} from signing in?`}
        confirmLabel={disabled ? "Turn sign-in on" : "Turn sign-in off"}
        destructive={!disabled}
        loading={setStatus.isPending}
        onConfirm={() => setStatus.mutate()}
      >
        {disabled ? (
          <p>Their grants are unchanged, so they get back exactly the access they had.</p>
        ) : (
          <>
            <p>They are signed out on every device straight away, in every company of the group.</p>
            <p>Their grants stay in place, so you can turn sign-in back on later.</p>
          </>
        )}
      </ConfirmDialog>
      <TwoStepRow d={d} />
    </Card>
  );
}

/** Two-step sign-in for this user: whether it is on, whether it is required, and a reset for a lost phone. */
function TwoStepRow({ d }: { d: UserDetail }) {
  const { user } = d;
  const { call, refresh } = useAdminCall();
  const [confirmReset, setConfirmReset] = useState(false);
  const manage = d.canManageStatus && !user.self && !user.superAdmin;
  const byRole = user.mfaRequiredByRole;
  const required = user.mfaRequired || byRole;

  const setRequired = useMutation({
    mutationFn: (required: boolean) => call(`users/${user.id}/mfa`, "PUT", { required }),
    onSuccess: (_, required) => {
      toast.success(
        required
          ? user.mfaEnabled
            ? `Two-step sign-in is now required for ${user.fullName}.`
            : `${user.fullName} will set up two-step sign-in at their next sign-in.`
          : `Two-step sign-in is now optional for ${user.fullName}.`,
      );
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const reset = useMutation({
    mutationFn: () => call<{ message: string }>(`users/${user.id}/mfa/reset`, "POST"),
    onSuccess: (r) => {
      toast.success(r.message);
      setConfirmReset(false);
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <div className="flex flex-col gap-3 border-t px-5 py-4 sm:flex-row sm:items-center sm:justify-between">
      <div className="flex items-start gap-3">
        <ShieldCheck className={cn("mt-0.5 size-4 shrink-0", user.mfaEnabled ? "text-success" : "text-muted-foreground")} />
        <div className="space-y-0.5 text-sm">
          <p className="font-medium">
            Two-step sign-in: {user.mfaEnabled ? "on" : "off"}
            {required && <span className="font-normal text-muted-foreground"> · required{byRole && " for admins"}</span>}
          </p>
          <p className="text-[0.8125rem] text-muted-foreground">
            {user.mfaEnabled
              ? "They enter a code from their authenticator app after the password."
              : required
                ? "They must set it up at their next sign-in before they can work."
                : "Only their password protects the account."}
            {byRole && " Admins always need it, so it cannot be made optional for them."}
          </p>
        </div>
      </div>
      {manage && (
        <div className="flex flex-wrap items-center gap-3">
          <label className="flex items-center gap-2 text-sm">
            <Switch
              checked={required}
              disabled={setRequired.isPending || byRole}
              onCheckedChange={(v) => setRequired.mutate(v)}
              aria-label="Require two-step sign-in"
            />
            Required
          </label>
          {user.mfaEnabled && (
            <Button variant="outline" size="sm" onClick={() => setConfirmReset(true)}>
              Reset
            </Button>
          )}
        </div>
      )}
      <ConfirmDialog
        open={confirmReset}
        onOpenChange={setConfirmReset}
        title={`Reset two-step sign-in for ${user.fullName}?`}
        confirmLabel="Reset"
        destructive
        loading={reset.isPending}
        onConfirm={() => reset.mutate()}
      >
        <p>Use this when they have lost their phone. Their authenticator app and recovery codes stop working, and they are signed out everywhere.</p>
        <p>{required ? "They set it up again at their next sign-in." : "They can set it up again from My account."}</p>
      </ConfirmDialog>
    </div>
  );
}

// ---------- Grants ----------

function grantState(g: AdminGrant): { label: string; tone: "warning" | "neutral" } | null {
  if (g.active) return null;
  if (g.validTo && g.validTo < today()) return { label: "Expired", tone: "neutral" };
  return { label: `Starts ${formatDate(g.validFrom)}`, tone: "warning" };
}

function GrantsCard({ d, editable }: { d: UserDetail; editable: boolean }) {
  const { company } = useCompany();
  const { call, refresh } = useAdminCall();
  const [adding, setAdding] = useState(false);
  const [revoking, setRevoking] = useState<AdminGrant | null>(null);
  const revoke = useMutation({
    mutationFn: (g: AdminGrant) => call(`grants/${g.id}`, "DELETE"),
    onSuccess: (_, g) => {
      toast.success(`Removed ${g.role} at ${g.at}.`);
      setRevoking(null);
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const grants = d.user.grants;

  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="Roles"
        description={`What gives ${d.user.fullName.split(" ")[0]} access to ${company.name}. Grants made higher up reach this company too.`}
        action={
          editable && (
            <Button size="sm" onClick={() => setAdding(true)}>
              <Plus />
              Add role
            </Button>
          )
        }
      />
      <div className="mt-4 border-t">
        {grants.length === 0 ? (
          <EmptyState icon={<ShieldCheck />} title="No roles here">
            {d.user.superAdmin ? "Super admins do not need roles." : "Without a role they cannot open this company."}
          </EmptyState>
        ) : (
          <Table>
            <THead>
              <tr>
                <TH>Role</TH>
                <TH>Applies to</TH>
                <TH>Valid</TH>
                <TH>Granted</TH>
                <TH className="w-12">
                  <span className="sr-only">Remove</span>
                </TH>
              </tr>
            </THead>
            <tbody>
              {grants.map((g) => {
                const state = grantState(g);
                return (
                  <TR key={g.id} className={cn(!g.active && "text-muted-foreground")}>
                    <TD className="font-medium">
                      <div className="flex items-center gap-2">
                        {g.role}
                        {state && <Badge tone={state.tone}>{state.label}</Badge>}
                      </div>
                    </TD>
                    <TD>
                      <div className="flex items-center gap-2">
                        <LevelBadge level={g.level} />
                        <span>{g.at}</span>
                      </div>
                      {(g.level === "company" || g.level === "branch") && <div className="text-xs">Business access · {g.types?.length ? g.types.join(", ") : "All types"}</div>}
                      {g.path && <div className="mt-1 text-[0.75rem] text-muted-foreground">{g.path}</div>}
                    </TD>
                    <TD className="whitespace-nowrap text-[0.8125rem]">{g.validTo ? `Until ${formatDate(g.validTo)}` : "No end date"}</TD>
                    <TD className="whitespace-nowrap text-[0.8125rem] text-muted-foreground">
                      <div>{g.grantedBy ?? "Set up"}</div>
                      <div>{formatDate(g.grantedAt)}</div>
                    </TD>
                    <TD>
                      {editable && g.canRevoke ? (
                        <Button variant="ghost" size="icon-sm" aria-label={`Remove ${g.role} at ${g.at}`} onClick={() => setRevoking(g)}>
                          <Trash2 className="text-muted-foreground" />
                        </Button>
                      ) : editable ? (
                        <Tooltip content="Granted at a level you do not administer">
                          <span className="flex size-8 items-center justify-center text-muted-foreground/60" tabIndex={0} aria-label="Granted at a level you do not administer">
                            <Lock className="size-3.5" />
                          </span>
                        </Tooltip>
                      ) : null}
                    </TD>
                  </TR>
                );
              })}
            </tbody>
          </Table>
        )}
      </div>
      {adding && <AddGrantDialog userId={d.user.id} name={d.user.fullName} onClose={() => setAdding(false)} />}
      <ConfirmDialog
        open={!!revoking}
        onOpenChange={(o) => !o && setRevoking(null)}
        title={`Remove ${revoking?.role}?`}
        confirmLabel="Remove role"
        destructive
        loading={revoke.isPending}
        onConfirm={() => revoking && revoke.mutate(revoking)}
      >
        <p>
          {d.user.fullName} loses what {revoking?.role} gives at {revoking?.at}. Pages they have open update on their next request.
        </p>
      </ConfirmDialog>
    </Card>
  );
}

function AddGrantDialog({ userId, name, onClose }: { userId: string; name: string; onClose: () => void }) {
  const options = useAdmin<GrantOptions>("grant-options");
  const { call, refresh } = useAdminCall();
  const [grant, setGrant] = useState<GrantValue>(emptyGrant);
  const add = useMutation({
    mutationFn: () => call("grants", "POST", { userId, ...grantBody(grant) }),
    onSuccess: () => {
      toast.success(`Role added for ${name}.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(add.error);
  const general = formError(add.error, ["roleId", "targetId", "level", "validTo"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Add a role for ${name}`}
      description="You can give a role only where you are an administrator, and only if you hold every permission it includes."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="grant-form" type="submit" loading={add.isPending} disabled={!grantComplete(grant)}>
            Add role
          </Button>
        </>
      }
    >
      <form
        id="grant-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          add.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <Loaded query={options} rows={3}>
          {(opts) => <GrantFields idPrefix="grant" options={opts} value={grant} onChange={setGrant} errors={errors} />}
        </Loaded>
      </form>
    </FormDialog>
  );
}

// ---------- Exceptions (per-user overrides) ----------

type Row = { resource: string; action: Action | ""; effect: "allow" | "deny"; reason: string; expiresOn: string };

const toRow = (o: Override): Row => ({
  resource: o.resource,
  action: o.action,
  effect: o.effect,
  reason: o.reason,
  expiresOn: o.expiresOn?.slice(0, 10) ?? "",
});

export function OverridesCard({ d, editable }: { d: UserDetail; editable: boolean }) {
  const catalogue = useAdmin<{ modules: MatrixModule[] }>("catalogue", editable || d.overrides.length > 0);
  const { call, refresh } = useAdminCall();
  const protectedAllows = d.denyOnly ? d.overrides.filter((o) => o.effect === "allow") : [];
  const initial = useMemo(
    () => d.overrides.filter((o) => !d.denyOnly || o.effect === "deny").map(toRow),
    [d.denyOnly, d.overrides],
  );
  const [rows, setRows] = useState<Row[]>(initial);
  const dirty = JSON.stringify(rows) !== JSON.stringify(initial);

  const save = useMutation({
    mutationFn: () => call(`users/${d.user.id}/overrides`, "PUT", { overrides: rows.map((r) => ({ ...r, expiresOn: r.expiresOn || undefined })) }),
    onSuccess: () => {
      toast.success("Exceptions saved.");
      refresh();
    },
  });
  const errors = fieldErrors(save.error);
  const general = save.error && !Object.keys(errors).some((k) => k.startsWith("overrides.")) ? (errors.overrides ?? errorMessage(save.error)) : null;

  const screens = useMemo(() => {
    const list: { code: string; name: string; module: string; supported: Action[] }[] = [];
    for (const m of catalogue.data?.modules ?? []) for (const r of m.resources) list.push({ code: r.code, name: r.name, module: m.name, supported: r.supported });
    return list;
  }, [catalogue.data]);
  const screen = (code: string) => screens.find((s) => s.code === code);
  const update = (i: number, patch: Partial<Row>) => setRows((rs) => rs.map((r, j) => (j === i ? { ...r, ...patch } : r)));

  return (
    <Card>
      <CardHeader
        title="Exceptions"
        description={d.denyOnly ? "Only Deny exceptions are active here. Use a scoped role to grant access." : "Add or take away one action on one screen. A deny always wins over a role."}
        action={
          editable && (
            <Button size="sm" variant="outline" onClick={() => setRows((rs) => [...rs, { resource: "", action: "", effect: d.denyOnly ? "deny" : "allow", reason: "", expiresOn: "" }])}>
              <Plus />
              Add exception
            </Button>
          )
        }
      />
      <CardBody className="space-y-3">
        {general && <Alert tone="error">{general}</Alert>}
        {rows.length === 0 && protectedAllows.length === 0 && <p className="text-sm text-muted-foreground">No exceptions. This person has exactly what their roles give.</p>}

        {(editable ? protectedAllows : d.overrides).map((o) => (
            <div key={`${o.resource}-${o.action}`} className="flex flex-wrap items-center gap-2 rounded-lg border p-3 text-sm">
              {d.denyOnly && o.effect === "allow" ? <Badge>Inactive legacy Allow</Badge> : <Badge tone={o.effect === "allow" ? "success" : "danger"}>{o.effect === "allow" ? "Allow" : "Deny"}</Badge>}
              <span className="font-medium">
                {ACTION_LABEL[o.action]} on {o.resourceName}
              </span>
              <span className="text-muted-foreground">· {o.reason}</span>
              <span className="ml-auto text-[0.8125rem] text-muted-foreground">{o.expiresOn ? `Until ${formatDate(o.expiresOn)}` : "No end date"}</span>
            </div>
          ))}

        {editable &&
          rows.map((r, i) => {
            const s = screen(r.resource);
            const err = errors[`overrides.${i}`];
            return (
              <div key={i} className={cn("space-y-3 rounded-lg border p-3", err && "border-destructive/50")}>
                <div className="grid gap-3 md:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)_minmax(0,0.9fr)_minmax(0,1fr)_auto] md:items-end">
                  <Field label="Screen" htmlFor={`ov-${i}-res`}>
                    <Select id={`ov-${i}-res`} value={r.resource} onChange={(e) => update(i, { resource: e.target.value, action: "" })}>
                      <option value="">Choose…</option>
                      {(catalogue.data?.modules ?? []).map((m) => (
                        <optgroup key={m.code} label={m.enabled ? m.name : `${m.name} (off here)`}>
                          {m.resources.map((x) => (
                            <option key={x.code} value={x.code}>
                              {x.name}
                            </option>
                          ))}
                        </optgroup>
                      ))}
                    </Select>
                  </Field>
                  <Field label="Action" htmlFor={`ov-${i}-act`}>
                    <Select id={`ov-${i}-act`} value={r.action} disabled={!s} onChange={(e) => update(i, { action: e.target.value as Action })}>
                      <option value="">Choose…</option>
                      {s?.supported.map((a) => (
                        <option key={a} value={a} disabled={protectedAllows.some((o) => o.resource === r.resource && o.action === a)}>
                          {ACTION_LABEL[a]}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Field label="Effect" htmlFor={`ov-${i}-eff`}>
                    <Select id={`ov-${i}-eff`} value={r.effect} onChange={(e) => update(i, { effect: e.target.value as Row["effect"] })}>
                      {!d.denyOnly && <option value="allow">Allow</option>}
                      <option value="deny">Deny</option>
                    </Select>
                  </Field>
                  <Field label="Ends on" htmlFor={`ov-${i}-exp`}>
                    <Input id={`ov-${i}-exp`} type="date" min={today()} value={r.expiresOn} onChange={(e) => update(i, { expiresOn: e.target.value })} />
                  </Field>
                  <Button variant="ghost" size="icon" aria-label="Remove this exception" onClick={() => setRows((rs) => rs.filter((_, j) => j !== i))}>
                    <Trash2 className="text-muted-foreground" />
                  </Button>
                </div>
                <Field label="Reason" htmlFor={`ov-${i}-why`} error={err}>
                  <Input
                    id={`ov-${i}-why`}
                    maxLength={200}
                    placeholder="For example: covering for the sales team until the month end"
                    value={r.reason}
                    aria-invalid={!!err}
                    onChange={(e) => update(i, { reason: e.target.value })}
                  />
                </Field>
              </div>
            );
          })}

        {editable && dirty && (
          <div className="flex items-center justify-end gap-2 border-t pt-3">
            <Button variant="ghost" onClick={() => setRows(initial)}>
              Discard
            </Button>
            <Button loading={save.isPending} disabled={rows.some((r) => !r.resource || !r.action)} onClick={() => save.mutate()}>
              Save exceptions
            </Button>
          </div>
        )}
      </CardBody>
    </Card>
  );
}

// ---------- Effective access ----------

function EffectiveCard({ d }: { d: UserDetail }) {
  const { company } = useCompany();
  const catalogue = useAdmin<{ modules: MatrixModule[] }>("catalogue", !!d.effective);
  const e = d.effective;
  return (
    <Card className="h-fit 2xl:sticky 2xl:top-20">
      <CardHeader title="What they can do here" description={`Roles and exceptions combined, as ${company.name} sees it now.`} />
      <CardBody>
        {d.user.superAdmin ? (
          <p className="text-sm text-muted-foreground">Every action on every screen.</p>
        ) : !e || Object.keys(e.permissions).length + Object.keys(e.branchPermissions).length === 0 ? (
          <p className="text-sm text-muted-foreground">Nothing. They cannot open {company.name}.</p>
        ) : (
          <Loaded query={catalogue} rows={4}>
            {(c) => <EffectiveList e={e} modules={c.modules} />}
          </Loaded>
        )}
      </CardBody>
    </Card>
  );
}

function EffectiveList({ e, modules }: { e: Effective; modules: MatrixModule[] }) {
  const branchName = (id: string) => e.branches.find((b) => b.id === id)?.name ?? "a branch";
  const sorted = (list: Action[]) => ACTIONS.filter((a) => list.includes(a));
  return (
    <div className="space-y-4">
      <p className="text-[0.8125rem] text-muted-foreground">
        {e.allBranches ? "Works across all branches." : `Limited to ${e.branches.map((b) => b.name).join(", ") || "no branch"}.`}
      </p>
      {modules
        .filter((m) => e.modules.includes(m.code))
        .map((m) => {
          const rows = m.resources
            .map((r) => {
              const wide = e.permissions[r.code] ?? [];
              const byBranch = Object.entries(e.branchPermissions)
                .map(([b, map]) => [b, (map[r.code] ?? []).filter((a) => !wide.includes(a))] as const)
                .filter(([, list]) => list.length > 0);
              return { r, wide, byBranch };
            })
            .filter((x) => x.wide.length > 0 || x.byBranch.length > 0);
          if (rows.length === 0) return null;
          return (
            <div key={m.code}>
              <h4 className="mb-2 text-[0.75rem] font-semibold uppercase tracking-wide text-muted-foreground">{m.name}</h4>
              <ul className="divide-y rounded-lg border">
                {rows.map(({ r, wide, byBranch }) => (
                  <li key={r.code} className="space-y-1.5 px-3 py-2">
                    <div className="text-sm font-medium">
                      {r.name}
                      {e.ownOnly?.includes(r.code) && <span className="ml-2 text-[0.75rem] font-normal text-muted-foreground">(own records only)</span>}
                    </div>
                    <div className="flex flex-wrap gap-1">
                      {sorted(wide).map((a) => (
                        <Badge key={a}>{ACTION_LABEL[a]}</Badge>
                      ))}
                    </div>
                    {byBranch.map(([b, list]) => (
                      <div key={b} className="flex flex-wrap items-center gap-1 text-[0.75rem] text-muted-foreground">
                        Only at {branchName(b)}:
                        {sorted([...list]).map((a) => (
                          <Badge key={a} tone="outline">
                            {ACTION_LABEL[a]}
                          </Badge>
                        ))}
                      </div>
                    ))}
                  </li>
                ))}
              </ul>
            </div>
          );
        })}
    </div>
  );
}

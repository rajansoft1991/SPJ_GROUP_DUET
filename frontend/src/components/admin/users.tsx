"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useDeferredValue, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ChevronRight, Search, UserPlus, Users } from "lucide-react";
import { toast } from "sonner";
import { useAdmin, useAdminCall, type AdminUser, type GrantOptions, type UsersResponse } from "@/lib/admin";
import { matchesSearch } from "@/lib/search";
import { timeAgo } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, FormDialog, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Avatar, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { emptyGrant, GrantFields, grantComplete, grantBody, type GrantValue } from "./grant-fields";
import { AdminPage, fieldErrors, formError, Loaded, Segmented } from "./shared";

type Filter = "all" | "active" | "pending" | "disabled";

export function statusOf(u: AdminUser): { label: string; tone: "success" | "warning" | "danger" | "neutral" } {
  if (u.status === "disabled") return { label: "Sign-in off", tone: "danger" };
  if (u.status === "locked") return { label: "Locked", tone: "warning" };
  if (u.invitePending) return { label: "Invite pending", tone: "warning" };
  return { label: "Active", tone: "success" };
}

export function UsersView() {
  const users = useAdmin<UsersResponse>("users");
  const [inviting, setInviting] = useState(false);

  return (
    <AdminPage
      resource="admin.user"
      title="Users and access"
      description="Everyone who can work in this company, and the roles that let them. Grants made higher up, for the whole group or a business type, also show here."
      actions={
        users.data?.canInvite && (
          <Button onClick={() => setInviting(true)}>
            <UserPlus />
            Invite user
          </Button>
        )
      }
    >
      <Loaded query={users}>{(data) => <UserTable data={data} onInvite={() => setInviting(true)} />}</Loaded>
      {inviting && <InviteDialog onClose={() => setInviting(false)} />}
    </AdminPage>
  );
}

function UserTable({ data, onInvite }: { data: UsersResponse; onInvite: () => void }) {
  const { href } = useCompany();
  const [filter, setFilter] = useState<Filter>("all");
  const [search, setSearch] = useState("");
  const q = useDeferredValue(search.trim());

  const count = (f: Filter) => data.users.filter((u) => matchesFilter(u, f)).length;
  const rows = data.users.filter(
    (u) => matchesFilter(u, filter) && matchesSearch(q, { code: u.email, name: u.fullName, letters: u.grants.map((g) => g.role).join(" ") }),
  );

  return (
    <Card className="overflow-hidden">
      <div className="flex flex-col gap-3 border-b p-4 sm:flex-row sm:items-center sm:justify-between">
        <Segmented
          label="Show"
          value={filter}
          onChange={setFilter}
          options={[
            { value: "all", label: "All", count: count("all") },
            { value: "active", label: "Active", count: count("active") },
            { value: "pending", label: "Invited", count: count("pending") },
            { value: "disabled", label: "Sign-in off", count: count("disabled") },
          ]}
        />
        <div className="relative sm:w-72">
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            aria-label="Search users"
            placeholder="Search name, email or role"
            className="h-9 pl-9"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>
      </div>

      {rows.length === 0 ? (
        <EmptyState icon={<Users />} title={data.users.length === 0 ? "No one has access yet" : "No users match"}>
          {data.users.length === 0 && data.canInvite ? (
            <Button className="mt-3" onClick={onInvite}>
              <UserPlus />
              Invite the first user
            </Button>
          ) : (
            "Try another search or filter."
          )}
        </EmptyState>
      ) : (
        <Table>
          <THead>
            <tr>
              <TH>User</TH>
              <TH>Access here</TH>
              <TH>Status</TH>
              <TH>Last sign-in</TH>
              <TH className="w-10">
                <span className="sr-only">Open</span>
              </TH>
            </tr>
          </THead>
          <tbody>
            {rows.map((u) => {
              const s = statusOf(u);
              return (
                <TR key={u.id} className="group relative hover:bg-hover/60">
                  <TD>
                    <div className="flex items-center gap-3">
                      <Avatar name={u.fullName} />
                      <div className="min-w-0">
                        <Link
                          href={href(`admin/users/${u.id}`)}
                          className="font-medium after:absolute after:inset-0 hover:underline focus-visible:outline-none"
                        >
                          {u.fullName}
                        </Link>
                        <div className="truncate text-[0.8125rem] text-muted-foreground">{u.email}</div>
                      </div>
                      {u.self && <Badge tone="outline">You</Badge>}
                    </div>
                  </TD>
                  <TD>
                    {u.superAdmin ? (
                      <Badge tone="primary">Super admin · everything</Badge>
                    ) : (
                      <div className="flex max-w-md flex-wrap gap-1.5">
                        {u.grants.slice(0, 3).map((g) => (
                          <Badge key={g.id} tone={g.active ? "neutral" : "outline"} className={g.active ? "" : "line-through opacity-70"}>
                            {g.role}
                            <span className="font-normal text-muted-foreground">· {g.at}{g.types?.length ? " · " + g.types.join(", ") : ""}</span>
                          </Badge>
                        ))}
                        {u.grants.length > 3 && <Badge tone="outline">+{u.grants.length - 3} more</Badge>}
                        {u.overrides > 0 && (
                          <Badge tone="warning">
                            {u.overrides} exception{u.overrides === 1 ? "" : "s"}
                          </Badge>
                        )}
                        {u.grants.length === 0 && u.overrides === 0 && <span className="text-muted-foreground">—</span>}
                      </div>
                    )}
                  </TD>
                  <TD>
                    <Badge tone={s.tone}>{s.label}</Badge>
                  </TD>
                  <TD className="whitespace-nowrap text-muted-foreground">{u.lastLoginAt ? timeAgo(u.lastLoginAt) : "Never"}</TD>
                  <TD>
                    <ChevronRight className="size-4 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
                  </TD>
                </TR>
              );
            })}
          </tbody>
        </Table>
      )}
    </Card>
  );
}

function matchesFilter(u: AdminUser, f: Filter) {
  if (f === "active") return u.status === "active" && !u.invitePending;
  if (f === "pending") return u.invitePending && u.status !== "disabled";
  if (f === "disabled") return u.status === "disabled";
  return true;
}

function InviteDialog({ onClose }: { onClose: () => void }) {
  const router = useRouter();
  const { href, company } = useCompany();
  const options = useAdmin<GrantOptions>("grant-options");
  const { call, refresh } = useAdminCall();
  const [email, setEmail] = useState("");
  const [fullName, setFullName] = useState("");
  const [grant, setGrant] = useState<GrantValue>(emptyGrant);

  const invite = useMutation({
    mutationFn: () =>
      call<{ userId: string; created: boolean; message: string }>("users", "POST", { email, fullName, ...grantBody(grant) }),
    onSuccess: (res) => {
      toast.success(res.message);
      refresh();
      onClose();
      router.push(href(`admin/users/${res.userId}`));
    },
  });
  const errors = fieldErrors(invite.error);
  const general = formError(invite.error, ["email", "fullName", "roleId", "targetId", "level", "validTo"]);

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title="Invite a user"
      description={`They get an email with a link to set their password and sign in to ${company.name}. If they already have an account, they just get the new access.`}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="invite-form" type="submit" loading={invite.isPending} disabled={!options.data || !grantComplete(grant)}>
            Send invite
          </Button>
        </>
      }
    >
      <form
        id="invite-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          invite.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <Field label="Work email" htmlFor="invite-email" error={errors.email}>
          <Input
            id="invite-email"
            type="email"
            autoComplete="off"
            required
            autoFocus
            value={email}
            aria-invalid={!!errors.email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </Field>
        <Field label="Full name" htmlFor="invite-name" error={errors.fullName} hint="Not needed if they already have an account.">
          <Input id="invite-name" autoComplete="off" value={fullName} aria-invalid={!!errors.fullName} onChange={(e) => setFullName(e.target.value)} />
        </Field>
        <div className="border-t pt-4">
          <Loaded query={options} rows={3}>
            {(opts) => <GrantFields idPrefix="invite" options={opts} value={grant} onChange={setGrant} errors={errors} />}
          </Loaded>
        </div>
      </form>
    </FormDialog>
  );
}

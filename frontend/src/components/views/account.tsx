"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, Laptop, Palette, RotateCcw, Smartphone, UserRound } from "lucide-react";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import { usePreferences } from "@/lib/preferences";
import { LEVEL_LABEL, type SessionInfo } from "@/lib/types";
import { useDocumentTitle } from "@/lib/use-document-title";
import { cn, formatDateTime, timeAgo } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Avatar, Badge, Card, CardBody, CardHeader, Skeleton } from "@/components/ui/display";
import { ChangePasswordForm } from "@/components/account/change-password-form";
import { TwoStepCard } from "@/components/account/two-step";
import { AppearanceSettings } from "@/components/shell/appearance";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";

const TABS = [
  { id: "profile", label: "Profile", icon: UserRound },
  { id: "security", label: "Sign-in and security", icon: KeyRound },
  { id: "appearance", label: "Appearance", icon: Palette },
] as const;
type Tab = (typeof TABS)[number]["id"];

export function AccountView() {
  const params = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const { company } = useCompany();
  useDocumentTitle(`My account · ${company.name} · SPJ GROUP ERP`);
  const tab = (TABS.find((t) => t.id === params.get("tab"))?.id ?? "profile") as Tab;

  return (
    <>
      <PageHeader title="My account" description="Your profile, password, two-step sign-in, signed-in devices and appearance." crumbs={[{ label: "My account" }]} />
      <div className="grid gap-6 lg:grid-cols-[14rem_minmax(0,1fr)]">
        <nav className="flex gap-1 overflow-x-auto lg:flex-col" aria-label="Account sections">
          {TABS.map(({ id, label, icon: Icon }) => (
            <button
              key={id}
              type="button"
              onClick={() => router.replace(`${pathname}?tab=${id}`, { scroll: false })}
              aria-current={tab === id ? "page" : undefined}
              className={cn(
                "flex h-9 shrink-0 items-center gap-2.5 rounded-md px-3 text-sm text-muted-foreground transition-colors hover:bg-hover hover:text-foreground",
                tab === id && "bg-primary/10 font-medium text-primary hover:bg-primary/10 hover:text-primary",
              )}
            >
              <Icon className="size-4" />
              {label}
            </button>
          ))}
        </nav>
        <div className="min-w-0 space-y-6">
          {tab === "profile" && <ProfileTab />}
          {tab === "security" && <SecurityTab />}
          {tab === "appearance" && <AppearanceTab />}
        </div>
      </div>
    </>
  );
}

function ProfileTab() {
  const { me } = useCompany();
  const u = me.user;
  return (
    <>
      <Card>
        <CardBody className="flex flex-col gap-5 sm:flex-row sm:items-center">
          <Avatar name={u.fullName} className="size-16 text-lg" />
          <div className="space-y-1">
            <div className="flex items-center gap-2">
              <h2 className="text-lg font-semibold">{u.fullName}</h2>
              {u.isSuperAdmin && <Badge tone="primary">Super Admin</Badge>}
            </div>
            <p className="text-sm text-muted-foreground">{u.email}</p>
            <p className="text-[0.8125rem] text-muted-foreground">Last sign-in {formatDateTime(u.lastLoginAt)}</p>
          </div>
        </CardBody>
      </Card>
      <Card>
        <CardHeader title="Companies you can open" description="Your roles in each company, and where they were granted." />
        <CardBody>
          <ul className="divide-y">
            {me.companies.map((c) => (
              <li key={c.id} className="flex flex-col gap-1 py-3 first:pt-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between">
                <div>
                  <p className="text-sm font-medium">{c.name}</p>
                  <p className="text-xs text-muted-foreground">{c.types.map((t) => t.type).join(", ")}</p>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {c.grants.map((g, i) => (
                    <Badge key={i} tone="outline" title={`${LEVEL_LABEL[g.level]}: ${g.at}`}>
                      {g.role} · {LEVEL_LABEL[g.level]}
                    </Badge>
                  ))}
                </div>
              </li>
            ))}
          </ul>
        </CardBody>
      </Card>
    </>
  );
}

function deviceLabel(ua: string | null) {
  if (!ua) return { name: "Unknown device", mobile: false };
  const mobile = /Mobile|Android|iPhone|iPad/i.test(ua);
  const browser = /Edg\//.test(ua) ? "Edge" : /Chrome\//.test(ua) ? "Chrome" : /Firefox\//.test(ua) ? "Firefox" : /Safari\//.test(ua) ? "Safari" : "Browser";
  const os = /Windows/.test(ua) ? "Windows" : /Mac OS X/.test(ua) ? "macOS" : /Android/.test(ua) ? "Android" : /iPhone|iPad/.test(ua) ? "iOS" : /Linux/.test(ua) ? "Linux" : "";
  return { name: os ? `${browser} on ${os}` : browser, mobile };
}

function SecurityTab() {
  const { me } = useCompany();
  const qc = useQueryClient();
  const sessions = useQuery({ queryKey: ["sessions"], queryFn: () => api<{ sessions: SessionInfo[] }>("/me/sessions") });
  const revoke = useMutation({
    mutationFn: (id: string) => api(`/me/sessions/${id}`, { method: "DELETE" }),
    onSuccess: () => {
      toast.success("Device signed out.");
      qc.invalidateQueries({ queryKey: ["sessions"] });
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <>
      <Card>
        <CardHeader title="Change password" description={`Last changed ${timeAgo(me.user.passwordChangedAt)}.`} />
        <CardBody className="max-w-xl">
          <ChangePasswordForm
            email={me.user.email}
            onDone={(m) => {
              toast.success(m);
              qc.invalidateQueries({ queryKey: ["sessions"] });
              qc.invalidateQueries({ queryKey: ["me"] });
            }}
          />
        </CardBody>
      </Card>
      <TwoStepCard email={me.user.email} />
      <Card>
        <CardHeader title="Signed-in devices" description="Sign out of any device you do not recognise." />
        <CardBody>
          {sessions.isPending && <Skeleton className="h-24" />}
          {sessions.error && <p className="text-sm text-destructive">{errorMessage(sessions.error)}</p>}
          <ul className="divide-y">
            {sessions.data?.sessions.map((s) => {
              const d = deviceLabel(s.userAgent);
              const Icon = d.mobile ? Smartphone : Laptop;
              return (
                <li key={s.id} className="flex items-center gap-3 py-3 first:pt-0 last:pb-0">
                  <span className="flex size-9 items-center justify-center rounded-lg bg-muted text-muted-foreground">
                    <Icon className="size-4" />
                  </span>
                  <div className="min-w-0 flex-1">
                    <p className="flex items-center gap-2 text-sm font-medium">
                      {d.name}
                      {s.current && <Badge tone="success">This device</Badge>}
                    </p>
                    <p className="text-xs text-muted-foreground">
                      {s.ip ?? "Unknown IP"} · active {timeAgo(s.lastUsedAt)} · signed in {formatDateTime(s.createdAt)}
                    </p>
                  </div>
                  {!s.current && (
                    <Button variant="outline" size="sm" loading={revoke.isPending && revoke.variables === s.id} onClick={() => revoke.mutate(s.id)}>
                      Sign out
                    </Button>
                  )}
                </li>
              );
            })}
          </ul>
        </CardBody>
      </Card>
    </>
  );
}

function AppearanceTab() {
  const { reset } = usePreferences();
  return (
    <Card>
      <CardHeader
        title="Appearance"
        description="Saved to your account, so it follows you to other devices."
        action={
          <Button variant="ghost" size="sm" onClick={reset}>
            <RotateCcw />
            Reset
          </Button>
        }
      />
      <CardBody className="max-w-2xl">
        <AppearanceSettings />
      </CardBody>
    </Card>
  );
}

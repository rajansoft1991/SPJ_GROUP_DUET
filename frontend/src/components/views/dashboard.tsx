"use client";

import Link from "next/link";
import { ArrowUpRight, Boxes, Building2, KeyRound, LayoutGrid, MapPin, Palette, ShieldCheck, Star } from "lucide-react";
import { useEffect, useState } from "react";
import { adminDashboardOpen, authorizedScreenCount, masterDashboardOpen, moduleCount } from "@/lib/navigation";
import { BRANCH_KIND_LABEL, LEVEL_LABEL } from "@/lib/types";
import { useDocumentTitle } from "@/lib/use-document-title";
import { cn, formatDateTime, timeAgo } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { BRANCH_ICON } from "@/components/shell/branch-picker";
import { useCompany, useShell } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { BusinessFigures } from "./business";

function greeting(hour: number) {
  if (hour < 12) return "Good morning";
  if (hour < 17) return "Good afternoon";
  return "Good evening";
}

export function DashboardView() {
  const { company, perms, me, menu, href, branchId } = useCompany();
  const { setCustomizerOpen } = useShell();
  useDocumentTitle(`Dashboard · ${company.name} · SPJ GROUP ERP`);
  const [hello, setHello] = useState("Welcome");
  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- the local hour is only known in the browser
    setHello(greeting(new Date().getHours()));
  }, []);

  const firstName = me.user.fullName.split(" ")[0];
  const screens = authorizedScreenCount(perms);
  const modules = moduleCount(perms);
  const stats = [
    { label: "Modules enabled", value: modules.enabled, of: modules.available, icon: LayoutGrid },
    { label: "Branches you can use", value: company.branches.length, icon: MapPin },
    { label: "Screens you can open", value: screens, icon: Boxes },
    { label: "Roles that apply here", value: company.grants.length, icon: ShieldCheck },
  ];

  return (
    <>
      <PageHeader
        title={`${hello}, ${firstName}`}
        description={
          <>
            {company.legalName} · {company.group}
            <span className="block text-xs">
              This page shows your access in the whole company. It is not filtered by the working branch or line of business.
            </span>
          </>
        }
        actions={
          <>
            <Button variant="outline" onClick={() => setCustomizerOpen(true)}>
              <Palette />
              Customize
            </Button>
            <Link href="/select-company" className={buttonClass("outline")}>
              <Building2 />
              All companies
            </Link>
          </>
        }
      />

      <div className="mb-6 grid gap-4 sm:grid-cols-[repeat(auto-fit,minmax(16rem,1fr))]">
        {masterDashboardOpen(perms) && (
          <Card className="p-5">
            <p className="font-medium">Master Dashboard</p>
            <p className="mt-1 text-sm text-muted-foreground">Party Masters and the other master records.</p>
            <Link href={href("masters")} className={buttonClass("outline", "sm", "mt-3")}>Open Master Dashboard</Link>
          </Card>
        )}
        <Card className="p-5">
          <p className="font-medium">Business Dashboard</p>
          <p className="mt-1 text-sm text-muted-foreground">Vouchers, approvals and reports, grouped by module.</p>
          <Link href={href("operations")} className={buttonClass("outline", "sm", "mt-3")}>Open Business Dashboard</Link>
        </Card>
        {adminDashboardOpen(perms) && (
          <Card className="p-5">
            <p className="font-medium">Admin Dashboard</p>
            <p className="mt-1 text-sm text-muted-foreground">Organisation, users, roles, audit, backup and modules.</p>
            <Link href={href("admin")} className={buttonClass("outline", "sm", "mt-3")}>Open Admin Dashboard</Link>
          </Card>
        )}
      </div>

      <BusinessFigures />

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        {stats.map(({ label, value, of, icon: Icon }) => (
          <Card key={label} className="p-5">
            <div className="flex items-start justify-between">
              <p className="text-[0.8125rem] font-medium text-muted-foreground">{label}</p>
              <span className="flex size-9 items-center justify-center rounded-lg bg-primary/10 text-primary">
                <Icon className="size-[1.125rem]" />
              </span>
            </div>
            <p className="mt-2 text-3xl font-semibold tracking-tight">
              {value}
              {of !== undefined && <span className="ml-1 text-base font-normal text-muted-foreground">/ {of}</span>}
            </p>
          </Card>
        ))}
      </div>

      <div className="mt-6 grid gap-6 xl:grid-cols-3">
        <Card className="xl:col-span-2">
          <CardHeader title="Your modules" description="Open a module to see the pages your roles allow." />
          <CardBody className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {menu.length === 0 && !masterDashboardOpen(perms) && !adminDashboardOpen(perms) && <p className="text-sm text-muted-foreground">No module pages are open to you in this company yet.</p>}
            {menu.length === 0 && masterDashboardOpen(perms) && (
              <p className="text-sm text-muted-foreground">Master pages are open from <Link href={href("masters")} className="text-primary hover:underline">Master Dashboard</Link>.</p>
            )}
            {menu.length === 0 && adminDashboardOpen(perms) && (
              <p className="text-sm text-muted-foreground">Admin pages are open from <Link href={href("admin")} className="text-primary hover:underline">Admin Dashboard</Link>.</p>
            )}
            {menu.map((g) => {
              const Icon = g.icon;
              return (
                <div key={g.key} className="group rounded-lg border p-4 transition-colors hover:border-primary/40 hover:bg-primary/[0.03]">
                  <div className="mb-3 flex items-center gap-3">
                    <span className="flex size-9 items-center justify-center rounded-lg bg-muted text-foreground group-hover:bg-primary/10 group-hover:text-primary">
                      <Icon className="size-[1.125rem]" />
                    </span>
                    <div>
                      <p className="text-sm font-semibold">{g.title}</p>
                      <p className="text-xs text-muted-foreground">
                        {g.items.length} {g.items.length === 1 ? "page" : "pages"}
                      </p>
                    </div>
                  </div>
                  <ul className="space-y-1">
                    {g.items.slice(0, 4).map((i) => (
                      <li key={i.path}>
                        <Link href={href(i.path)} className="flex items-center justify-between rounded px-1 py-0.5 text-[0.8125rem] text-muted-foreground hover:text-primary">
                          {i.title}
                          <ArrowUpRight className="size-3.5 opacity-0 transition-opacity group-hover:opacity-60" />
                        </Link>
                      </li>
                    ))}
                  </ul>
                </div>
              );
            })}
          </CardBody>
        </Card>

        <Card>
          <CardHeader title="Your access here" description="Where each role that covers this company was granted." />
          <CardBody>
            <ul className="space-y-3">
              {company.grants.map((g, i) => (
                <li key={i} className="flex items-start gap-3">
                  <span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-full bg-primary/10 text-primary">
                    <ShieldCheck className="size-4" />
                  </span>
                  <div className="min-w-0">
                    <p className="text-sm font-medium">{g.role}</p>
                    <p className="text-[0.8125rem] text-muted-foreground">
                      {LEVEL_LABEL[g.level]}: {g.at}
                    </p>
                  </div>
                </li>
              ))}
            </ul>
            {!company.allBranches && (
              <p className="mt-4 rounded-md bg-muted px-3 py-2 text-[0.8125rem] text-muted-foreground">
                Your access is limited to the branches listed below.
              </p>
            )}
          </CardBody>
        </Card>

        <Card>
          <CardHeader title="Company" description={`${company.code} · ${company.currency}`} />
          <CardBody className="space-y-4">
            <div>
              <p className="text-[0.8125rem] text-muted-foreground">Legal name</p>
              <p className="text-sm font-medium">{company.legalName}</p>
            </div>
            <div className="space-y-2">
              <p className="text-[0.8125rem] text-muted-foreground">Types of business</p>
              {company.types.map((t) => (
                <div key={t.typeId} className="flex items-center justify-between gap-2 rounded-md border px-3 py-2">
                  <div className="min-w-0">
                    <p className="truncate text-sm font-medium">{t.type}</p>
                    <p className="truncate text-xs text-muted-foreground">
                      {t.category} › {t.subCategory}
                    </p>
                  </div>
                  {t.primary && (
                    <Badge tone="primary">
                      <Star />
                      Primary
                    </Badge>
                  )}
                </div>
              ))}
            </div>
          </CardBody>
        </Card>

        <Card>
          <CardHeader title="Branches and locations" description={company.allBranches ? "All branches of this company" : "Branches you can work in"} />
          <CardBody>
            <ul className="divide-y">
              {company.branches.map((b) => {
                const Icon = BRANCH_ICON[b.kind];
                const current = b.id === branchId;
                return (
                  <li key={b.id} className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0">
                    <span className={cn("flex size-8 items-center justify-center rounded-md bg-muted text-muted-foreground", current && "bg-primary/10 text-primary")}>
                      <Icon className="size-4" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-sm font-medium">{b.name}</p>
                      <p className="text-xs text-muted-foreground">
                        {BRANCH_KIND_LABEL[b.kind]} · {b.code}
                      </p>
                    </div>
                    {current && <Badge tone="primary">Working</Badge>}
                  </li>
                );
              })}
            </ul>
          </CardBody>
        </Card>

        <Card>
          <CardHeader
            title="Sign-in and security"
            action={
              <Link href={`${href("account")}?tab=security`} className={buttonClass("ghost", "sm")}>
                <KeyRound />
                Manage
              </Link>
            }
          />
          <CardBody className="space-y-4">
            <div>
              <p className="text-[0.8125rem] text-muted-foreground">Signed in as</p>
              <p className="text-sm font-medium">{me.user.email}</p>
            </div>
            <div>
              <p className="text-[0.8125rem] text-muted-foreground">Last sign-in</p>
              <p className="text-sm font-medium">{formatDateTime(me.user.lastLoginAt)}</p>
            </div>
            <div>
              <p className="text-[0.8125rem] text-muted-foreground">Password changed</p>
              <p className="text-sm font-medium">{timeAgo(me.user.passwordChangedAt)}</p>
            </div>
          </CardBody>
        </Card>
      </div>
    </>
  );
}

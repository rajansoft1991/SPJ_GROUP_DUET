"use client";

import Link from "next/link";
import { Lock } from "lucide-react";
import { useDocumentTitle } from "@/lib/use-document-title";
import { buttonClass } from "@/components/ui/button";
import { Card } from "@/components/ui/display";
import { AdminPage } from "@/components/admin/shared";
import { PageHeader, type Crumb } from "@/components/shell/page-header";
import { MASTER_RESOURCES } from "@/lib/masters";
import { useMasterScope } from "./scope";

/** Company screens keep the admin frame. Group screens need only a master View right. */
export function MasterPage({
  resource,
  title,
  description,
  crumbs,
  actions,
  children,
}: {
  resource: string;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
}) {
  const scope = useMasterScope();
  useDocumentTitle(`${title} · ${scope.title} · SPJ GROUP ERP`);
  if (scope.inCompany) {
    return (
      <AdminPage resource={resource} section="Masters" title={title} description={description} crumbs={crumbs} actions={actions}>
        {children}
      </AdminPage>
    );
  }
  const allowed =
    resource === "master.dashboard"
      ? MASTER_RESOURCES.some((r) => scope.permissions[r]?.includes("VIEW"))
      : !!scope.permissions[resource]?.includes("VIEW");
  if (!allowed) {
    return (
      <Card className="mx-auto mt-10 max-w-lg">
        <div className="flex flex-col items-center gap-3 px-6 py-12 text-center text-sm text-muted-foreground">
          <span className="flex size-12 items-center justify-center rounded-full bg-muted">
            <Lock className="size-6" />
          </span>
          <h1 className="text-lg font-semibold text-foreground">You cannot open {title}</h1>
          <p>This master needs a View right in {scope.title}.</p>
          <Link href="/select-company" className={buttonClass("primary")}>
            Choose a company
          </Link>
        </div>
      </Card>
    );
  }
  return (
    <>
      <PageHeader title={title} description={description} crumbs={crumbs ?? [{ label: title }]} actions={actions} />
      {children}
    </>
  );
}

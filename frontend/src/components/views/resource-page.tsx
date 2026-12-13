"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { Check, Download, FileQuestion, Filter, Lock, Plus, Printer, Search, Upload, X } from "lucide-react";
import { findMenuItem } from "@/lib/menu";
import { actionsFor, can, moduleEnabled } from "@/lib/permissions";
import { ACTIONS } from "@/lib/types";
import { useDocumentTitle } from "@/lib/use-document-title";
import { cn } from "@/lib/utils";
import { Can } from "@/components/auth/can";
import { Button, buttonClass } from "@/components/ui/button";
import { Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";

/**
 * Every module page uses this frame until its screen is built: header, permission-aware
 * toolbar, list area and a panel that shows exactly what the user may do here.
 */
export function ResourceView() {
  const { module, resource } = useParams<{ module: string; resource: string }>();
  const { company, perms, href, branchId } = useCompany();
  const found = findMenuItem(`${module}/${resource}`);
  useDocumentTitle(`${found?.item.title ?? "Page not found"} · ${company.name} · SPJ GROUP ERP`);

  if (!found) {
    return (
      <Message icon={<FileQuestion className="size-6" />} title="Page not found">
        <p>There is no page at this address.</p>
        <Link href={href("dashboard")} className={buttonClass("primary")}>Go to dashboard</Link>
      </Message>
    );
  }

  const { group, item } = found;
  const allowed = moduleEnabled(perms, group.module) && can(perms, item.resource, "VIEW");
  if (!allowed) {
    return (
      <Message icon={<Lock className="size-6" />} title={`You cannot open ${item.title}`}>
        <p>
          {moduleEnabled(perms, group.module)
            ? `None of your roles in ${company.name} includes View on ${item.title}.`
            : `The ${group.title} module is not switched on for ${company.name}.`}
        </p>
        <Link href={href("dashboard")} className={buttonClass("primary")}>Go to dashboard</Link>
      </Message>
    );
  }

  const access = actionsFor(perms, item.resource);
  const branchName = (id: string) => company.branches.find((b) => b.id === id)?.name ?? "a branch";
  const Icon = item.icon;

  return (
    <>
      <PageHeader
        title={item.title}
        description={item.description}
        crumbs={[{ label: group.title }, { label: item.title }]}
        actions={
          <>
            <Can resource={item.resource} action="IMPORT">
              <Button variant="outline"><Upload />Import</Button>
            </Can>
            <Can resource={item.resource} action="DOWNLOAD">
              <Button variant="outline"><Download />Export</Button>
            </Can>
            <Can resource={item.resource} action="PRINT">
              <Button variant="outline"><Printer />Print</Button>
            </Can>
            <Can resource={item.resource} action="CREATE">
              <Button><Plus />New</Button>
            </Can>
          </>
        }
      />

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <div className="flex flex-col gap-3 border-b p-4 sm:flex-row sm:items-center">
            <div className="relative flex-1">
              <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input placeholder={`Search ${item.title.toLowerCase()}…`} className="h-9 pl-9" />
            </div>
            <Button variant="outline" size="sm" className="h-9"><Filter />Filters</Button>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                <tr>
                  {["Number / name", "Date", "Branch", "Amount", "Status"].map((h) => (
                    <th key={h} className="whitespace-nowrap px-4 py-2.5 font-medium">{h}</th>
                  ))}
                </tr>
              </thead>
            </table>
          </div>
          <div className="flex flex-col items-center gap-3 px-6 py-16 text-center">
            <span className="flex size-12 items-center justify-center rounded-xl bg-primary/10 text-primary">
              <Icon className="size-6" />
            </span>
            <p className="font-medium">No {item.title.toLowerCase()} yet</p>
            <p className="max-w-md text-[0.8125rem] text-muted-foreground">
              This screen is built in a later phase. The menu, the buttons above and the access panel already follow your
              roles in {company.name}
              {branchId ? ` at ${branchName(branchId)}` : ""}.
            </p>
          </div>
        </Card>

        <Card className="h-fit">
          <CardHeader title="Your access" description={`On ${item.title} in ${company.name}`} />
          <CardBody>
            <ul className="grid grid-cols-1 gap-1.5">
              {ACTIONS.map((a) => {
                const ok = access.companyWide.includes(a);
                const branchOnly = !ok && Object.values(access.byBranch).some((l) => l.includes(a));
                return (
                  <li key={a} className="flex items-center justify-between rounded-md px-2 py-1.5 text-sm odd:bg-muted/50">
                    <span className={cn("capitalize", !ok && !branchOnly && "text-muted-foreground")}>{a.toLowerCase()}</span>
                    {ok ? (
                      <Badge tone="success"><Check />Allowed</Badge>
                    ) : branchOnly ? (
                      <Badge tone="warning">Some branches</Badge>
                    ) : (
                      <Badge tone="neutral"><X />No</Badge>
                    )}
                  </li>
                );
              })}
            </ul>
            {Object.keys(access.byBranch).length > 0 && (
              <div className="mt-4 space-y-2 rounded-md border p-3 text-[0.8125rem]">
                <p className="font-medium">Limited to branches</p>
                {Object.entries(access.byBranch).map(([b, list]) => (
                  <p key={b} className="text-muted-foreground">
                    <span className="text-foreground">{branchName(b)}:</span> {list.map((x) => x.toLowerCase()).join(", ")}
                  </p>
                ))}
              </div>
            )}
          </CardBody>
        </Card>
      </div>
    </>
  );
}

function Message({ icon, title, children }: { icon: React.ReactNode; title: string; children: React.ReactNode }) {
  return (
    <Card className="mx-auto mt-10 max-w-lg">
      <div className="flex flex-col items-center gap-3 px-6 py-12 text-center text-sm text-muted-foreground">
        <span className="flex size-12 items-center justify-center rounded-full bg-muted">{icon}</span>
        <h1 className="text-lg font-semibold text-foreground">{title}</h1>
        {children}
      </div>
    </Card>
  );
}

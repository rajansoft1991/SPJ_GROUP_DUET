"use client";

import Link from "next/link";
import { menuHeading } from "@/lib/menu";
import { operationsMenu } from "@/lib/navigation";
import { useDocumentTitle } from "@/lib/use-document-title";
import { buttonClass } from "@/components/ui/button";
import { Card, CardBody, CardHeader } from "@/components/ui/display";
import { useCompany, useNav } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";

/** Business Operations: vouchers, approvals and reports. Business groups by the work; Modules groups by module. Masters and administration stay on their own dashboards. */
export function OperationsView() {
  const { company, perms, href, branchId } = useCompany();
  const { style } = useNav();
  useDocumentTitle(`Business Dashboard · ${company.name} · SPJ GROUP ERP`);
  const groups = operationsMenu(style, perms, { branchId });
  return (
    <>
      <PageHeader
        title="Business Dashboard"
        description={style === "business" ? "Sales, purchase, stock, finance and reports of this company, each in its own group. Masters are on Master Dashboard. Administration is on Admin Dashboard." : "Vouchers, approvals and reports of this company, grouped by module. Masters are on Master Dashboard. Administration is on Admin Dashboard."}
        crumbs={[{ label: "Business Dashboard" }]}
      />
      {groups.length === 0 ? (
        <Card>
          <CardBody className="py-10 text-center text-sm text-muted-foreground">No operations page is open to you in this company.</CardBody>
        </Card>
      ) : (
        <div className="grid gap-4 lg:grid-cols-2">
          {groups.map((g) => (
            <Card key={g.key} data-operations-group={g.key}>
              <CardHeader title={g.title} description={g.note} />
              <CardBody className="flex flex-wrap items-center gap-2">
                {g.items.filter((i) => !i.create).map((i, index) => {
                  const heading = menuHeading(g.items.filter((x) => !x.create), index, g.key);
                  return (
                    <span key={i.key} className="contents">
                      {heading && <span className="basis-full pt-1 text-[0.6875rem] font-medium uppercase tracking-wide text-muted-foreground">{heading}</span>}
                      <Link href={href(i.path)} className={buttonClass("outline", "sm")}>{i.title}</Link>
                    </span>
                  );
                })}
              </CardBody>
            </Card>
          ))}
        </div>
      )}
    </>
  );
}

"use client";

import Link from "next/link";
import { operationsMenu } from "@/lib/navigation";
import { useDocumentTitle } from "@/lib/use-document-title";
import { buttonClass } from "@/components/ui/button";
import { Card, CardBody, CardHeader } from "@/components/ui/display";
import { useCompany, useNav } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";

/** Business Operations: daily vouchers, registers, reports and e-documents. Masters stay on Master Dashboard. */
export function OperationsView() {
  const { company, perms, href, branchId } = useCompany();
  const { style } = useNav();
  useDocumentTitle(`Business Operations · ${company.name} · SPJ GROUP ERP`);
  const groups = operationsMenu(style, perms, { branchId }).filter((g) => g.key !== "party" && !g.items.every((i) => i.path === "masters" || i.path.startsWith("masters/")));
  return (
    <>
      <PageHeader
        title="Business Operations"
        description="Sales, purchase and the other daily work of this company. Customers and suppliers are on Master Dashboard."
        crumbs={[{ label: "Business Operations" }]}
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
              <CardBody className="flex flex-wrap gap-2">
                {g.items.filter((i) => !i.create).map((i) => (
                  <Link key={i.key} href={href(i.path)} className={buttonClass("outline", "sm")}>
                    {i.title}
                  </Link>
                ))}
              </CardBody>
            </Card>
          ))}
        </div>
      )}
    </>
  );
}

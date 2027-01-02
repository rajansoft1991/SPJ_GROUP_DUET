"use client";

import Link from "next/link";
import { useContext } from "react";
import { ArrowRight, Database } from "lucide-react";
import { CompanyContext } from "@/components/shell/context";
import { can, moduleEnabled } from "@/lib/permissions";
import { MASTER_RESOURCES, useMasters, type MasterDashboard, type MasterRights } from "@/lib/masters";
import { COMMON_MODULES, DESTINATIONS, GROUP_MASTER_RESOURCES, MASTER_CARD_ORDER, MODULE_MASTERS, mayOpen } from "@/lib/menu";
import type { RefCatalogueRow } from "@/lib/refcat";
import { useDocumentTitle } from "@/lib/use-document-title";
import { buttonClass } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Loaded } from "@/components/admin/shared";
import { PageHeader } from "@/components/shell/page-header";
import { useCompany } from "@/components/shell/context";
import { MasterPage } from "./frame";
import { useMasterScope } from "./scope";

/** One line on what the user may do with a group master. */
export function rightsLabel(can: MasterRights) {
  if (can.create && can.edit) return "You may add and change entries";
  if (can.edit) return "You may change entries";
  if (can.create) return "You may add entries";
  return "View only";
}

/**
 * Master Dashboard (MASTER-02): the group's shared masters. Group-scoped: every company of the
 * group sees the same lists. Only masters the user may view are shown, and it never grants anything.
 */
export function MasterDashboardView() {
  const scope = useMasterScope();
  if (scope.inCompany) return <CompanyMasterDashboard />;
  const { permissions } = scope;
  // View on any one master opens the dashboard; the server lists only the masters the user may view.
  const resource = MASTER_RESOURCES.find((r) => permissions[r]?.includes("VIEW")) ?? "master.uom";
  return (
    <MasterPage
      resource={resource}
      title="Master Dashboard"
      description="Masters kept once for the whole group and shared by every company in it."
    >
      <DashboardBody />
    </MasterPage>
  );
}

/** Company Master Dashboard: Party Masters use the existing customer and supplier rights. */
function CompanyMasterDashboard() {
  const { company, perms, href } = useCompany();
  useDocumentTitle(`Master Dashboard · ${company.name} · SPJ GROUP ERP`);
  const allowed = mayOpen(perms, "admin", { key: "masters.dashboard", resource: "master.uom", anyMaster: GROUP_MASTER_RESOURCES });
  const group = MASTER_RESOURCES.some((r) => moduleEnabled(perms, "admin") && !!perms.permissions[r]?.includes("VIEW"));
  if (!allowed) {
    return (
      <Card className="mx-auto mt-10 max-w-lg">
        <CardBody className="py-12 text-center text-sm text-muted-foreground">You cannot open Master Dashboard</CardBody>
      </Card>
    );
  }
  return (
    <>
      <PageHeader title="Master Dashboard" description="Create, edit and list masters here. Daily vouchers stay on Business Dashboard." crumbs={[{ label: "Master Dashboard" }]} />
      <CompanyMasterSections href={href} />
      {group ? <DashboardBody hide={["parties"]} /> : null}
    </>
  );
}

const COMPANY_SECTIONS: { title: string; keys: string[]; testId: string }[] = [
  { title: "Party Masters", keys: ["masters.parties", "sales.customers", "purchase.suppliers", "masters.ledgers"], testId: "party-masters" },
  { title: "Product masters", keys: ["inventory.items", "manufacturing.boms"], testId: "product-masters" },
  { title: "Company masters", keys: ["inventory.godowns", "finance.accounts", "finance.cost-centres", "finance.years", "hr.employees", "payroll.settings"], testId: "company-masters" },
];

const KNOWN_MASTER = new Set(COMPANY_SECTIONS.flatMap((s) => s.keys));
const COMMON_MODULE = new Set<string>(COMMON_MODULES);

function CompanyMasterSections({ href }: { href: (path: string) => string }) {
  const { perms } = useCompany();
  const extra = DESTINATIONS.filter((d) => d.area === "masters" && !KNOWN_MASTER.has(d.key) && !COMMON_MODULE.has(d.module) && mayOpen(perms, d.module, d));
  return (
    <>
      {COMPANY_SECTIONS.map((section) => {
        const rows = section.keys
          .map((key) => DESTINATIONS.find((d) => d.key === key))
          .filter((d) => d && mayOpen(perms, d.module, d));
        if (!rows.length) return null;
        return (
          <section key={section.title} className="mb-6 space-y-3" data-testid={section.testId}>
            <h2 className="text-sm font-semibold">{section.title}</h2>
            <div className="grid gap-4 sm:grid-cols-2">
              {rows.map((r) => (
                <Card key={r!.path}>
                  <CardHeader title={r!.title} description={r!.description} />
                  <CardBody>
                    <Link href={href(r!.path)} className={buttonClass("outline", "sm")}>
                      Open {r!.title}
                      <ArrowRight />
                    </Link>
                  </CardBody>
                </Card>
              ))}
            </div>
          </section>
        );
      })}
      {extra.length > 0 && (
        <section className="mb-6 space-y-3" data-testid="business-masters">
          <h2 className="text-sm font-semibold">Business masters</h2>
          <div className="grid gap-4 sm:grid-cols-2">
            {extra.map((r) => (
              <Card key={r.path}>
                <CardHeader title={r.title} description={r.description} />
                <CardBody>
                  <Link href={href(r.path)} className={buttonClass("outline", "sm")}>
                    Open {r.title}
                    <ArrowRight />
                  </Link>
                </CardBody>
              </Card>
            ))}
          </div>
        </section>
      )}
    </>
  );
}

function DashboardBody({ hide = [] }: { hide?: string[] }) {
  const query = useMasters<MasterDashboard>("");
  const { href } = useMasterScope();
  return (
    <Loaded query={query}>
      {(d) => {
        const masters = d.masters.filter((m) => !hide.includes(m.key)).slice().sort((a, b) => {
          const ai = MASTER_CARD_ORDER.indexOf(a.key as (typeof MASTER_CARD_ORDER)[number]);
          const bi = MASTER_CARD_ORDER.indexOf(b.key as (typeof MASTER_CARD_ORDER)[number]);
          return (ai < 0 ? MASTER_CARD_ORDER.length : ai) - (bi < 0 ? MASTER_CARD_ORDER.length : bi);
        });
        return (
        <div className="space-y-4">
          <Alert tone="info" title={`Group: ${d.group.name}`}>
            {d.group.companies === 1 ? "1 company uses" : `${d.group.companies} companies use`} these lists. A change made here
            shows in every company of the group at once, so adding or changing an entry needs the right given at the group itself.
          </Alert>
          {d.masters.length === 0 ? (
            <Card>
              <EmptyState icon={<Database />} title="No group masters to show">
                You do not have the right to view any group master yet.
              </EmptyState>
            </Card>
          ) : masters.length === 0 ? null : (
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {masters.map((m) => (
                <Card key={m.key} className="flex flex-col" data-master={m.key}>
                  <CardHeader title={m.title} description={rightsLabel(m.can)} />
                  <CardBody className="flex flex-1 flex-col gap-4">
                    <div className="flex flex-wrap gap-2">
                      <Badge tone="success">{m.active} active</Badge>
                      <Badge tone="neutral">{m.inactive} inactive</Badge>
                      {!!m.blocked && <Badge tone="warning">{m.blocked} not available</Badge>}
                    </div>
                    <Link href={href(m.path)} className={buttonClass("outline", "sm", "mt-auto self-start")}>
                      Open {m.title}
                      <ArrowRight />
                    </Link>
                  </CardBody>
                </Card>
              ))}
            </div>
          )}
          <ModuleMasters />
          <ReferenceLists />
        </div>
        );
      }}
    </Loaded>
  );
}

/**
 * Masters of the business modules on in this company (Petroleum: tanks, nozzles, dispensers, pump
 * rates), for a user who may view them. None in a Common-only build, with the module off, or in
 * the group view (no company).
 */
function ModuleMasters() {
  const company = useContext(CompanyContext);
  if (!company) return null;
  const shown = MODULE_MASTERS.filter((m) => moduleEnabled(company.perms, m.module) && can(company.perms, m.resource, "VIEW"));
  if (!shown.length) return null;
  return (
    <div className="space-y-3" data-testid="module-masters">
      <h2 className="text-sm font-semibold">Business module masters</h2>
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {shown.map((m) => (
          <Card key={m.module} data-module-master={m.module}>
            <CardHeader title={m.title} description="Kept by each branch that runs the module." />
            <CardBody>
              <ul className="space-y-1.5 text-sm">
                {m.links.map((l) => (
                  <li key={l.path}>
                    <Link href={company.href(l.path)} className="text-primary hover:underline">{l.title}</Link>
                  </li>
                ))}
              </ul>
            </CardBody>
          </Card>
        ))}
      </div>
    </div>
  );
}

/** The reference catalogues (Duet D2.2) the user may view, by section. */
function ReferenceLists() {
  const query = useMasters<{ catalogues: RefCatalogueRow[] }>("ref");
  const { href } = useMasterScope();
  const rows = query.data?.catalogues ?? [];
  if (!rows.length) return null;
  const sections = [...new Set(rows.map((r) => r.section))];
  return (
    <div className="space-y-3" data-testid="reference-lists">
      <h2 className="text-sm font-semibold">Reference lists</h2>
      {rows.some((r) => r.resource === "master.geography") && (
        <Link href={href("masters/geography-import")} className="text-sm text-primary hover:underline" data-testid="geo-import-link">
          India geography import: preview and apply the package
        </Link>
      )}
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {sections.map((sec) => (
          <Card key={sec} data-section={sec}>
            <CardHeader title={sec} />
            <CardBody>
              <ul className="space-y-1.5 text-sm">
                {rows
                  .filter((r) => r.section === sec)
                  .map((r) => (
                    <li key={r.key} className="flex items-center justify-between gap-2">
                      <Link href={href(`masters/ref/${r.key}`)} className="text-primary hover:underline">
                        {r.title}
                      </Link>
                      <span className="text-[0.75rem] tabular-nums text-muted-foreground">{r.count}</span>
                    </li>
                  ))}
              </ul>
            </CardBody>
          </Card>
        ))}
      </div>
    </div>
  );
}

"use client";

import Link from "next/link";
import { useContext } from "react";
import { ArrowRight, Database } from "lucide-react";
import { CompanyContext } from "@/components/shell/context";
import { MODULE_MASTERS } from "@/lib/menu";
import { can, moduleEnabled } from "@/lib/permissions";
import { MASTER_RESOURCES, useMasters, type MasterDashboard, type MasterRights } from "@/lib/masters";
import type { RefCatalogueRow } from "@/lib/refcat";
import { buttonClass } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Loaded } from "@/components/admin/shared";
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
  const { permissions } = useMasterScope();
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

function DashboardBody() {
  const query = useMasters<MasterDashboard>("");
  const { href } = useMasterScope();
  return (
    <Loaded query={query}>
      {(d) => (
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
          ) : (
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {d.masters.map((m) => (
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
      )}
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

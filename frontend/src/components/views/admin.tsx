"use client";

import { adminDashboardOpen } from "@/lib/navigation";
import { useAdmin, type CompanySettings } from "@/lib/admin";
import { useDocumentTitle } from "@/lib/use-document-title";
import { Card, CardBody } from "@/components/ui/display";
import { AdminPage, Loaded } from "@/components/admin/shared";
import { ModulesCard } from "@/components/admin/organisation";
import { PluginsCard } from "@/components/admin/plugins";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";

/** Admin Dashboard: organisation, users, roles, audit, backup and the existing module switches. */
export function AdminDashboardView() {
  const { company, perms } = useCompany();
  useDocumentTitle(`Admin Dashboard · ${company.name} · SPJ GROUP ERP`);
  if (!adminDashboardOpen(perms)) {
    return (
      <Card className="mx-auto mt-10 max-w-lg">
        <CardBody className="py-12 text-center text-sm text-muted-foreground">You cannot open Admin Dashboard</CardBody>
      </Card>
    );
  }
  return (
    <PageHeader
      title="Admin Dashboard"
      description="Organisation setup, company and branch settings, users, roles, audit, backup and module control."
      crumbs={[{ label: "Admin Dashboard" }]}
    />
  );
}

/** Admin → Business Modules: the company module switches already used on Company settings. */
export function BusinessModulesView() {
  const settings = useAdmin<CompanySettings>("company");
  return (
    <AdminPage
      resource="admin.company"
      title="Business Module"
      description="Install a business module, switch it on or off for this company, or remove it from the project. A switch grants no right. Off or removed, that module's screens and calls stop."
    >
      <div className="space-y-4">
        <PluginsCard />
        <Loaded query={settings} rows={6}>{(s) => <ModulesCard s={s} />}</Loaded>
      </div>
    </AdminPage>
  );
}

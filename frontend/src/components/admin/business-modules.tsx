"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { AdminPage } from "./shared";

// Duet D3 (demo): the plug-in business modules of this deployment. Install and remove change the
// whole deployment (a super admin does them); switching a module on for the company is the
// company's Modules card; here a module is switched on or off at each branch whose business type it
// serves. Nothing is deleted when a module is switched off or removed.

type BranchRow = { id: string; code: string; name: string; types: string[]; eligible: boolean; reason?: string; enabled: boolean; blocker?: string };
type ModuleRow = { code: string; name: string; version: string; compiled: boolean; requires: string[]; status: string; installedVersion: string | null;
  schemaVersion: number; packageSchema: number; companyOn: boolean; blocker: string; installedAt: string | null; removedAt: string | null; backupRef: string | null; branches: BranchRow[];
  lastBackupCheck: { name: string; result: "passed" | "failed"; reason: string | null; moduleTables: number; checkedAt: string } | null };

const statusText: Record<string, string> = { not_installed: "Not installed", install_requested: "Install asked; applied at the next release", installed: "Installed", removed: "Removed (data kept)" };

export function BusinessModulesView() {
  return (
    <AdminPage resource="admin.company" title="Business modules"
      description="Each business, such as the Fuel station, is a separate module: installed once for the whole system, then switched on for a company and at the branches it serves.">
      <Body />
    </AdminPage>
  );
}

function Body() {
  const { companyId, perms } = useCompany();
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["admin", companyId, "business-modules"], queryFn: () => api<ModuleRow[]>(`/c/${companyId}/business-modules/`) });
  const act = useMutation({
    mutationFn: ({ path, method, body }: { path: string; method: "POST" | "PUT"; body?: unknown }) => api(path, { method, body }),
    onSuccess: () => { toast.success("Saved."); qc.invalidateQueries({ queryKey: ["admin", companyId] }); qc.invalidateQueries({ queryKey: ["permissions", companyId] }); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  if (q.isLoading) return <p className="text-sm text-muted-foreground">Loading…</p>;
  if (q.error) return <Alert tone="error" title="Could not load the modules">{errorMessage(q.error)}</Alert>;
  const rows = q.data ?? [];
  if (rows.length === 0) return <Card className="p-4 text-sm text-muted-foreground">This system carries Common only: no business module is installed or available.</Card>;
  return (
    <div className="space-y-4">
      {rows.map((m) => (
        <Card key={m.code} className="space-y-2 p-4" data-module={m.code}>
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="font-medium">{m.name}</h2>
            {m.version && <Badge tone="neutral">v{m.version}</Badge>}
            <Badge tone={m.status === "installed" ? "success" : m.status === "removed" ? "danger" : "warning"}>{statusText[m.status] ?? m.status}</Badge>
            <Badge tone={m.companyOn ? "success" : "neutral"}>{m.companyOn ? "On for this company" : "Off for this company"}</Badge>
          </div>
          <p className="text-sm text-muted-foreground">
            {m.compiled ? `Schema ${m.schemaVersion} of ${m.packageSchema} applied.` : "This build does not carry it."}
            {m.requires.length > 0 && ` Needs ${m.requires.join(", ")}.`}
            {m.backupRef && ` Backup before removal: ${m.backupRef}.`}
          </p>
          {m.lastBackupCheck && (
            <p className="text-sm" data-backup-check={m.lastBackupCheck.result}>
              Last backup check: {m.lastBackupCheck.name}, {m.lastBackupCheck.result === "passed" ? `passed (${m.lastBackupCheck.moduleTables} module tables found)` : `failed: ${m.lastBackupCheck.reason ?? ""}`}
            </p>
          )}
          {m.blocker && <Alert tone="info" title="Cannot be switched off now">{m.blocker}</Alert>}
          {perms.superAdmin && (
            <div className="flex gap-2">
              {m.compiled && m.status !== "installed" && m.status !== "install_requested" && (
                <Button size="sm" loading={act.isPending} onClick={() => act.mutate({ path: `/c/${companyId}/business-modules/${m.code}/install`, method: "POST" })}>Install</Button>
              )}
              {m.status === "installed" && (
                <Button size="sm" variant="ghost" onClick={() => {
                  const backupName = window.prompt("Take a database backup first (Administration › Backups). Give the backup file's name; it is checked before anything is removed:");
                  if (backupName) act.mutate({ path: `/c/${companyId}/business-modules/${m.code}/remove`, method: "POST", body: { backupName } });
                }}>Remove</Button>
              )}
            </div>
          )}
          {m.status === "installed" && (
            <Table>
              <THead><tr><TH>Branch</TH><TH>Business types</TH><TH>Serves it</TH><TH>Switched on</TH><TH /></tr></THead>
              <tbody>
                {m.branches.map((b) => (
                  <TR key={b.id} data-module-branch={b.code}>
                    <TD>{b.code} · {b.name}</TD>
                    <TD>{b.types.join(", ") || "None mapped"}</TD>
                    <TD>{b.eligible ? <Badge tone="success">Yes</Badge> : <span className="text-xs text-muted-foreground">{b.reason}</span>}</TD>
                    <TD>{b.enabled ? <Badge tone="success">On</Badge> : <Badge tone="neutral">Off</Badge>}{b.blocker && <div className="text-xs text-muted-foreground">{b.blocker}</div>}</TD>
                    <TD>
                      <Button size="sm" variant="ghost" disabled={!m.companyOn || (!b.enabled && !b.eligible)}
                        onClick={() => act.mutate({ path: `/c/${companyId}/business-modules/${m.code}/branches/${b.id}`, method: "PUT", body: { enabled: !b.enabled } })}>
                        {b.enabled ? "Switch off" : "Switch on"}
                      </Button>
                    </TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          )}
        </Card>
      ))}
    </div>
  );
}

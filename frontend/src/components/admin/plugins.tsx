"use client";

import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useAdmin, useAdminCall } from "@/lib/admin";
import { api, errorMessage } from "@/lib/api";
import { useCompany } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import { Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Loaded } from "./shared";

type PluginRow = {
  code: string;
  name: string;
  kind: "common" | "business";
  version: string;
  status: "installed" | "removed" | "available" | "install_requested";
  removable: boolean;
  inBuild: boolean;
  compiled: boolean;
};

/** Project install and remove. Company on/off stays on the Modules card below. */
export function PluginsCard() {
  const query = useAdmin<{ plugins: PluginRow[]; canManageModules: boolean; canInstall: boolean }>("plugins");
  const { call, refresh } = useAdminCall();
  const { companyId } = useCompany();
  const change = useMutation({
    mutationFn: ({ code, install, compiled }: { code: string; install: boolean; compiled: boolean }) => {
      if (!install && compiled) {
        const backupName = window.prompt("Take a database backup first, then give its file name.");
        if (!backupName) return Promise.reject(new Error("Remove cancelled."));
        return api(`/c/${companyId}/business-modules/${code}/remove`, { method: "POST", body: { backupName } });
      }
      if (install && compiled) {
        return api(`/c/${companyId}/business-modules/${code}/install`, { method: "POST" });
      }
      return call(`plugins/${code}/${install ? "install" : "remove"}`, "POST");
    },
    onSuccess: (_, v) => {
      toast.success(v.install ? "Business module installed. Switch it on for this company to start work." : "Business module removed. Its records are kept.");
      refresh(true);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <Loaded query={query} rows={3}>
      {(data) => {
        const business = data.plugins.filter((p) => p.kind === "business");
        return (
          <Card data-testid="plugin-registry">
            <CardHeader
              title="Business modules"
              description="A specific business is installed here, then switched on for a company. Remove takes it out of the project and keeps its records. Common modules stay installed and use the switches below."
            />
            <CardBody className="pt-2">
              {business.length === 0 ? (
                <p className="py-3 text-sm text-muted-foreground">No specific business is in this build yet. When one is added, it appears here to install, switch on or off, and remove.</p>
              ) : (
                <ul className="divide-y">
                  {business.map((p) => (
                    <li key={p.code} className="flex items-center justify-between gap-4 py-3">
                      <div>
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-sm font-medium">{p.name}</span>
                          <Badge tone={p.status === "installed" ? "success" : "neutral"}>{p.status}</Badge>
                        </div>
                        <p className="text-[0.8125rem] text-muted-foreground">Version {p.version}</p>
                      </div>
                      {data.canInstall && p.status !== "installed" && p.inBuild && (
                        <Button size="sm" disabled={change.isPending} onClick={() => change.mutate({ code: p.code, install: true, compiled: p.compiled })}>
                          Install
                        </Button>
                      )}
                      {data.canInstall && p.removable && (
                        <Button size="sm" variant="outline" disabled={change.isPending} onClick={() => change.mutate({ code: p.code, install: false, compiled: p.compiled })}>
                          Remove
                        </Button>
                      )}
                    </li>
                  ))}
                </ul>
              )}
            </CardBody>
          </Card>
        );
      }}
    </Loaded>
  );
}

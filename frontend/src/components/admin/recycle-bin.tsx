"use client";

import { useDeferredValue, useMemo, useState } from "react";
import { useRouter } from "next/navigation";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArchiveRestore, Search, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { api, errorMessage } from "@/lib/api";
import { matchesSearch } from "@/lib/search";
import { useAdmin, useAdminCall } from "@/lib/admin";
import { formatAmount } from "@/lib/documents";
import { GROUP_LEVEL, type BinItem, type GroupBinItem } from "@/lib/recyclebin";
import { formatDateTime } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, EmptyState, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { AdminPage, Loaded, Segmented, formatDate } from "./shared";

type Tab = "voucher" | "master" | "group";

export function RecycleBinView() {
  const { perms } = useCompany();
  const [tab, setTab] = useState<Tab>("voucher");
  const [search, setSearch] = useState("");
  const q = useDeferredValue(search.trim().toLowerCase());
  const options: { value: Tab; label: string }[] = [
    { value: "voucher", label: "Deleted vouchers" },
    { value: "master", label: "Closed and deleted masters" },
  ];
  if (perms.groupAdmin) options.push({ value: "group", label: "Group setup" });

  return (
    <AdminPage
      resource="admin.recycle_bin"
      section="Recycle Bin"
      title="Recycle Bin"
      description="Nothing is deleted for good. Deleted vouchers and closed masters wait here, and Restore puts them back where they were."
    >
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Segmented label="What to show" value={tab} onChange={setTab} options={options} />
          <div className="relative w-full sm:w-64">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input className="pl-8" placeholder="Search number or name" value={search} onChange={(e) => setSearch(e.target.value)} />
          </div>
        </div>
        {tab === "group" ? <GroupBin q={q} /> : <CompanyBin group={tab} q={q} />}
      </div>
    </AdminPage>
  );
}

function matches(q: string, ...parts: (string | null)[]) {
  const [code, name, ...rest] = parts;
  return matchesSearch(q, { code: code ?? "", name: name ?? "", letters: rest.filter(Boolean).join(" ") });
}

function CompanyBin({ group, q }: { group: "voucher" | "master"; q: string }) {
  const { companyId, href } = useCompany();
  const router = useRouter();
  const qc = useQueryClient();
  const [restoring, setRestoring] = useState<BinItem | null>(null);
  const query = useQuery({
    queryKey: ["recycle-bin", companyId],
    queryFn: ({ signal }) => api<{ items: BinItem[] }>(`/c/${companyId}/recycle-bin`, { signal }),
  });
  const restore = useMutation({
    mutationFn: (it: BinItem) => api(`/c/${companyId}/recycle-bin/${it.kind}/${it.id}/restore`, { method: "POST" }),
    onSuccess: (_, it) => {
      const what = `${it.kindLabel} ${it.number ?? it.name ?? ""}`.trim();
      const path = it.path.replace("{id}", it.id);
      toast.success(it.closed ? `${what} is open again.` : `${what} is back.`, {
        action: { label: "Open", onClick: () => router.push(href(path)) },
      });
      // Every list may now show it again.
      qc.invalidateQueries();
      setRestoring(null);
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setRestoring(null);
    },
  });

  return (
    <Loaded query={query}>
      {(d) => {
        const items = d.items.filter((it) => it.group === group && matches(q, it.number, it.name, it.kindLabel, it.branch));
        return (
          <Card className="overflow-hidden">
            {items.length === 0 ? (
              <EmptyState icon={<Trash2 />} title={q ? "Nothing matches" : "The Recycle Bin is empty"}>
                {group === "voucher"
                  ? "Draft vouchers you delete come here. Numbered vouchers are cancelled, not deleted, and stay on their own screens."
                  : "Customers, suppliers, items, ledger accounts and bills of materials you close or delete come here."}
              </EmptyState>
            ) : (
              <Table>
                <THead>
                  <tr>
                    <TH>What</TH>
                    <TH>{group === "voucher" ? "Party or details" : "Name"}</TH>
                    {group === "voucher" && <TH className="text-right">Amount</TH>}
                    <TH>{group === "voucher" ? "Deleted" : "Closed or deleted"}</TH>
                    <TH className="w-32">
                      <span className="sr-only">Actions</span>
                    </TH>
                  </tr>
                </THead>
                <tbody>
                  {items.map((it) => (
                    <TR key={`${it.kind}:${it.id}`}>
                      <TD>
                        <div className="font-medium">{it.kindLabel}</div>
                        <div className="text-[0.8125rem] text-muted-foreground">
                          {it.number ?? (group === "voucher" ? "Draft, no number yet" : "")}
                          {it.date && ` · ${formatDate(it.date)}`}
                          {it.branch && ` · ${it.branch}`}
                        </div>
                      </TD>
                      <TD className="max-w-72 truncate">{it.name || "—"}</TD>
                      {group === "voucher" && <TD className="text-right tabular-nums whitespace-nowrap">{it.amount ? formatAmount(it.amount) : "—"}</TD>}
                      <TD className="whitespace-nowrap">
                        <div>{formatDateTime(it.when)}</div>
                        <div className="text-[0.8125rem] text-muted-foreground">
                          {it.closed ? <Badge tone="outline">Closed</Badge> : null} {it.by ?? ""}
                        </div>
                      </TD>
                      <TD>
                        <div className="flex justify-end">
                          <Button
                            variant="ghost"
                            size="sm"
                            disabled={!it.canRestore}
                            title={it.canRestore ? undefined : "You do not have the right to put this back."}
                            onClick={() => setRestoring(it)}
                          >
                            <ArchiveRestore />
                            {it.closed ? "Reopen" : "Restore"}
                          </Button>
                        </div>
                      </TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
            )}
            {restoring && (
              <ConfirmDialog
                open
                onOpenChange={(o) => !o && !restore.isPending && setRestoring(null)}
                title={`${restoring.closed ? "Reopen" : "Restore"} ${restoring.kindLabel.toLowerCase()} ${restoring.number ?? restoring.name ?? ""}?`}
                confirmLabel={restoring.closed ? "Reopen" : "Restore"}
                loading={restore.isPending}
                onConfirm={() => restore.mutate(restoring)}
              >
                {restoring.closed
                  ? "It becomes active again and can be picked on new vouchers."
                  : restoring.group === "voucher"
                    ? "It goes back to its own screen as a draft, exactly as it was when it was deleted."
                    : "It goes back to its own screen, exactly as it was when it was deleted."}
              </ConfirmDialog>
            )}
          </Card>
        );
      }}
    </Loaded>
  );
}

function GroupBin({ q }: { q: string }) {
  const query = useAdmin<{ items: GroupBinItem[] }>("group/recycle-bin");
  const { call, refresh } = useAdminCall();
  const { href } = useCompany();
  const router = useRouter();
  const [restoring, setRestoring] = useState<GroupBinItem | null>(null);
  const restore = useMutation({
    mutationFn: (it: GroupBinItem) => call(`group/recycle-bin/${it.level}/${it.id}/restore`, "POST"),
    onSuccess: (_, it) => {
      toast.success(`${GROUP_LEVEL[it.level].label} ${it.name} is back.`, {
        action: { label: "Open", onClick: () => router.push(href(GROUP_LEVEL[it.level].path)) },
      });
      refresh(true);
      setRestoring(null);
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setRestoring(null);
    },
  });
  const items = useMemo(() => query.data?.items.filter((it) => matches(q, it.code, it.name, it.parent)) ?? [], [query.data, q]);

  return (
    <Loaded query={query}>
      {() => (
        <Card className="overflow-hidden">
          {items.length === 0 ? (
            <EmptyState icon={<Trash2 />} title={q ? "Nothing matches" : "Nothing from the group setup is deleted"}>
              Branch locations and business categories, sub-categories and types you delete come here.
            </EmptyState>
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH>What</TH>
                  <TH>Name</TH>
                  <TH>Deleted</TH>
                  <TH className="w-32">
                    <span className="sr-only">Actions</span>
                  </TH>
                </tr>
              </THead>
              <tbody>
                {items.map((it) => (
                  <TR key={`${it.level}:${it.id}`}>
                    <TD>
                      <div className="font-medium">{GROUP_LEVEL[it.level].label}</div>
                      <div className="text-[0.8125rem] text-muted-foreground">{it.code}</div>
                    </TD>
                    <TD>
                      <div>{it.name}</div>
                      {it.parent && (
                        <div className="text-[0.8125rem] text-muted-foreground">
                          Under {it.parent} {it.parentDeleted && <Badge tone="warning">also deleted</Badge>}
                        </div>
                      )}
                    </TD>
                    <TD className="whitespace-nowrap">
                      <div>{formatDateTime(it.when)}</div>
                      <div className="text-[0.8125rem] text-muted-foreground">{it.by ?? ""}</div>
                    </TD>
                    <TD>
                      <div className="flex justify-end">
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled={it.parentDeleted}
                          title={it.parentDeleted ? "Restore what it sits under first." : undefined}
                          onClick={() => setRestoring(it)}
                        >
                          <ArchiveRestore />
                          Restore
                        </Button>
                      </div>
                    </TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          )}
          {restoring && (
            <ConfirmDialog
              open
              onOpenChange={(o) => !o && !restore.isPending && setRestoring(null)}
              title={`Restore ${GROUP_LEVEL[restoring.level].label.toLowerCase()} ${restoring.name}?`}
              confirmLabel="Restore"
              loading={restore.isPending}
              onConfirm={() => restore.mutate(restoring)}
            >
              It goes back to the group setup as it was.
            </ConfirmDialog>
          )}
        </Card>
      )}
    </Loaded>
  );
}

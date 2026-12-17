"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { DatabaseBackup, Download, History, Plus, Trash2, Upload } from "lucide-react";
import { toast } from "sonner";
import { useAdmin, useAdminCall } from "@/lib/admin";
import { errorMessage } from "@/lib/api";
import { BACKUP_KIND, downloadBackup, formatSize, uploadBackup, type BackupFile, type BackupList } from "@/lib/backup";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, EmptyState, FormDialog, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { AdminPage, Loaded, fieldErrors } from "./shared";

function formatWhen(value: string) {
  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(new Date(value));
}

export function BackupsView() {
  const { perms } = useCompany();
  return (
    <AdminPage
      resource="admin.company"
      title="Database Backup"
      description="Make a backup of the whole database, save it to your computer, or bring the data back from a backup."
    >
      {perms.superAdmin ? (
        <BackupsBody />
      ) : (
        <Alert tone="error" title="Only a super admin can open this page">
          A backup holds every company of the group, so only a super admin can make, download or restore one.
        </Alert>
      )}
    </AdminPage>
  );
}

function BackupsBody() {
  const query = useAdmin<BackupList>("backups/");
  const { companyId } = useCompany();
  const { call, refresh } = useAdminCall();
  const [restoring, setRestoring] = useState<BackupFile | null>(null);
  const [deleting, setDeleting] = useState<BackupFile | null>(null);
  const [downloading, setDownloading] = useState<string | null>(null);

  const create = useMutation({
    mutationFn: () => call<BackupFile>("backups/", "POST"),
    onSuccess: (f) => {
      toast.success(`Backup made: ${f.name}`);
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const upload = useMutation({
    mutationFn: (file: File) => uploadBackup(companyId, file),
    onSuccess: (f) => {
      toast.success(`Uploaded as ${f.name}. Use Restore on it to bring its data back.`);
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  async function download(name: string) {
    setDownloading(name);
    try {
      await downloadBackup(companyId, name);
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setDownloading(null);
    }
  }

  return (
    <Loaded query={query}>
      {(d) => (
        <div className="space-y-4">
          {d.problem && (
            <Alert tone="error" title="Backups cannot be made yet">
              <p>{d.problem}</p>
              <p className="mt-1">
                Add a line such as <code>PG_BIN=D:\PostgreSQL-17\pgsql\bin</code> to backend\.env and start the API again.
              </p>
            </Alert>
          )}
          <Alert tone="info">
            A backup holds every company, branch, user and document. Restoring one replaces all of today&apos;s data with
            the backup&apos;s, so a backup of the current data is made first. Backups are kept in <code>{d.folder}</code>.
          </Alert>
          <div className="flex flex-wrap justify-end gap-2">
            <label
              className={`inline-flex h-9 cursor-pointer items-center gap-2 rounded-md border px-3 text-sm font-medium hover:bg-hover ${
                upload.isPending || !!d.problem ? "pointer-events-none opacity-50" : ""
              }`}
            >
              <Upload className="size-4" />
              {upload.isPending ? "Uploading…" : "Upload a backup"}
              <input
                type="file"
                accept=".dump"
                className="sr-only"
                disabled={upload.isPending || !!d.problem}
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  e.target.value = "";
                  if (file) upload.mutate(file);
                }}
              />
            </label>
            <Button loading={create.isPending} disabled={!!d.problem} onClick={() => create.mutate()}>
              <Plus />
              Make a backup now
            </Button>
          </div>
          <Card className="overflow-hidden">
            {d.files.length === 0 ? (
              <EmptyState icon={<DatabaseBackup />} title="No backups yet">
                Make a backup now, or upload one you saved earlier.
              </EmptyState>
            ) : (
              <Table>
                <THead>
                  <tr>
                    <TH>Backup</TH>
                    <TH>Made</TH>
                    <TH className="text-right">Size</TH>
                    <TH className="w-64">
                      <span className="sr-only">Actions</span>
                    </TH>
                  </tr>
                </THead>
                <tbody>
                  {d.files.map((f) => (
                    <TR key={f.name}>
                      <TD>
                        <div className="font-medium break-all">{f.name}</div>
                        <Badge tone={f.kind === "beforeRestore" || f.kind === "beforeRelease" ? "warning" : f.kind === "uploaded" ? "outline" : "neutral"}>
                          {BACKUP_KIND[f.kind]}
                        </Badge>
                      </TD>
                      <TD className="whitespace-nowrap">{formatWhen(f.createdAt)}</TD>
                      <TD className="text-right tabular-nums whitespace-nowrap">{formatSize(f.size)}</TD>
                      <TD>
                        <div className="flex justify-end gap-1">
                          <Button variant="ghost" size="sm" loading={downloading === f.name} onClick={() => download(f.name)}>
                            <Download />
                            Download
                          </Button>
                          <Button variant="ghost" size="sm" disabled={!!d.problem} onClick={() => setRestoring(f)}>
                            <History />
                            Restore
                          </Button>
                          <Button variant="ghost" size="icon-sm" aria-label={`Delete ${f.name}`} onClick={() => setDeleting(f)}>
                            <Trash2 className="text-muted-foreground" />
                          </Button>
                        </div>
                      </TD>
                    </TR>
                  ))}
                </tbody>
              </Table>
            )}
          </Card>
          {restoring && <RestoreDialog file={restoring} onClose={() => setRestoring(null)} />}
          {deleting && <DeleteBackup file={deleting} onClose={() => setDeleting(null)} />}
        </div>
      )}
    </Loaded>
  );
}

function RestoreDialog({ file, onClose }: { file: BackupFile; onClose: () => void }) {
  const { call } = useAdminCall();
  const { href } = useCompany();
  const [confirm, setConfirm] = useState("");
  const restore = useMutation({
    mutationFn: () => call<{ restored: string; safetyCopy: string }>(`backups/${encodeURIComponent(file.name)}/restore`, "POST", { confirm }),
    onSuccess: (r) => {
      toast.success(`Restored. Today's data before the restore is kept as ${r.safetyCopy}.`);
      // A full page load: every list, permission and even the sign-in may differ in the restored data.
      window.setTimeout(() => window.location.assign(href("dashboard")), 1500);
    },
  });
  const field = fieldErrors(restore.error).confirm;
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && !restore.isPending && !restore.isSuccess && onClose()}
      title={`Restore ${file.name}?`}
      footer={
        <>
          <Button variant="ghost" disabled={restore.isPending || restore.isSuccess} onClick={onClose}>
            Cancel
          </Button>
          <Button
            variant="destructive"
            loading={restore.isPending}
            disabled={confirm !== "RESTORE" || restore.isSuccess}
            onClick={() => restore.mutate()}
          >
            Restore
          </Button>
        </>
      }
    >
      <div className="space-y-4 text-sm">
        <p>
          All of today&apos;s data, in every company, is replaced with this backup from {formatWhen(file.createdAt)}. Anything
          entered after it is lost, unless you restore the copy that is made first.
        </p>
        <p>Users sign in with the passwords they had in the backup. You may be asked to sign in again.</p>
        {restore.isError && !field && <Alert tone="error">{errorMessage(restore.error)}</Alert>}
        {restore.isSuccess && <Alert tone="success">Restored. Opening the dashboard…</Alert>}
        <Field label="Type RESTORE to confirm" htmlFor="restore-confirm" error={field}>
          <Input
            id="restore-confirm"
            autoComplete="off"
            value={confirm}
            disabled={restore.isPending || restore.isSuccess}
            onChange={(e) => setConfirm(e.target.value)}
          />
        </Field>
      </div>
    </FormDialog>
  );
}

function DeleteBackup({ file, onClose }: { file: BackupFile; onClose: () => void }) {
  const { call, refresh } = useAdminCall();
  const del = useMutation({
    mutationFn: () => call(`backups/${encodeURIComponent(file.name)}`, "DELETE"),
    onSuccess: () => {
      toast.success(`${file.name} deleted.`);
      refresh();
      onClose();
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      onClose();
    },
  });
  return (
    <ConfirmDialog open onOpenChange={(o) => !o && onClose()} title={`Delete ${file.name}?`} confirmLabel="Delete" destructive loading={del.isPending} onConfirm={() => del.mutate()}>
      The file is removed from the backup folder for good. Download it first if you may need it.
    </ConfirmDialog>
  );
}

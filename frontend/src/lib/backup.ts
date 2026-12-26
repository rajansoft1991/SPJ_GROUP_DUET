"use client";

import { ApiError } from "./api";

export type BackupKind =
  | "manual"
  | "beforeRestore"
  | "beforeRelease"
  | "uploaded"
  | "daily";

export type BackupFile = {
  name: string;
  size: number;
  createdAt: string;
  kind: BackupKind;
};

export type BackupList = {
  files: BackupFile[];
  /** Display label for server storage. The private path stays on the server. */
  folder: string;
  /** Why backups cannot be made, such as pg_dump not being found; empty when they work. */
  problem: string;
};

export const BACKUP_KIND: Record<BackupKind, string> = {
  manual: "Backup",
  beforeRestore: "Before a restore",
  beforeRelease: "Before an upgrade",
  uploaded: "Uploaded",
  daily: "Daily on the server",
};

export function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB"];
  let v = bytes / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(v < 10 ? 1 : 0)} ${units[i]}`;
}

async function failure(res: Response, fallback: string) {
  const data = await res.json().catch(() => null);
  const e = data?.error ?? {};
  return new ApiError(
    res.status,
    e.code ?? "error",
    e.message ?? fallback,
    e.fields,
  );
}

/** Saves a backup file to the user's computer. */
export async function downloadBackup(
  companyId: string,
  name: string,
  retried = false,
) {
  const res = await fetch(
    `/api/v1/c/${companyId}/admin/backups/${encodeURIComponent(name)}/download`,
    {
      headers: { "X-Requested-With": "XMLHttpRequest" },
      credentials: "same-origin",
      cache: "no-store",
    },
  );
  if (res.status === 401 && !retried) {
    const { refreshSession } = await import("@/lib/api");
    if (await refreshSession()) return downloadBackup(companyId, name, true);
  }
  if (!res.ok)
    throw await failure(res, "The download failed. Please try again.");
  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Sends a backup file from the user's computer to the backup folder. */
export async function uploadBackup(
  companyId: string,
  file: File,
): Promise<BackupFile> {
  if (!file.name.toLowerCase().endsWith(".dump"))
    throw new Error("Choose a .dump backup.");
  if (file.size > 2 ** 31) throw new Error("The backup exceeds 2 GiB.");
  // Keep the original name out of URLs and proxy logs.
  const res = await fetch(
    `/api/v1/c/${companyId}/admin/backups/upload?filename=backup.dump`,
    {
      method: "POST",
      headers: {
        "X-Requested-With": "XMLHttpRequest",
        "Content-Type": "application/octet-stream",
        Accept: "application/json",
      },
      body: file,
      credentials: "same-origin",
      cache: "no-store",
    },
  );
  if (!res.ok) throw await failure(res, "The upload failed. Please try again.");
  return res.json();
}

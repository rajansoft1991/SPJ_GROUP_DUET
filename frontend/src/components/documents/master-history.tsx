"use client";

import { FormDialog } from "@/components/ui/controls";
import { Button } from "@/components/ui/button";
import { formatIST } from "@/lib/utils";

export type MasterHistoryEntry = {
  at: string;
  action: string;
  details: Record<string, unknown>;
  userName: string | null;
};

export function changeText(details: Record<string, unknown>) {
  const parts: string[] = [];
  let hasNameChange = false;
  for (const [key, value] of Object.entries(details)) {
    if (value && typeof value === "object" && "from" in (value as object) && "to" in (value as object)) {
      const c = value as { from: unknown; to: unknown };
      parts.push(`${key}: ${String(c.from ?? "")} → ${String(c.to ?? "")}`);
      if (key === "name") hasNameChange = true;
    }
  }
  if (!hasNameChange && typeof details.previousName === "string") {
    parts.push(`name: ${details.previousName} → ${String(details.customer ?? details.supplier ?? details.item ?? "")}`);
  }
  return parts.join(", ");
}

/** T11 / T34: before and after values of one company master, newest first. */
export function MasterHistoryDialog({
  title,
  history,
  onClose,
}: {
  title: string;
  history: MasterHistoryEntry[] | undefined;
  onClose: () => void;
}) {
  return (
    <FormDialog open onOpenChange={(o) => !o && onClose()} title={title} footer={<Button variant="ghost" onClick={onClose}>Close</Button>}>
      {!history ? (
        <p className="text-sm text-muted-foreground">Loading history…</p>
      ) : history.length === 0 ? (
        <p className="text-sm text-muted-foreground">No changes recorded yet.</p>
      ) : (
        <ol className="space-y-3 text-sm">
          {history.map((e, i) => (
            <li key={i} className="border-b pb-2">
              <div className="font-medium">
                V{history.length - i} · {e.action}
              </div>
              <div className="text-[0.8125rem] text-muted-foreground">
                {e.userName ?? "—"} · {formatIST(e.at)}
              </div>
              {changeText(e.details) && <div className="mt-1 text-[0.8125rem]">{changeText(e.details)}</div>}
            </li>
          ))}
        </ol>
      )}
    </FormDialog>
  );
}

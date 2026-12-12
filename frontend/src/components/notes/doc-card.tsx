"use client";

import Link from "next/link";
import { Plus } from "lucide-react";
import { can } from "@/lib/permissions";
import { formatAmount, NOTE_KINDS, noteHref, useNotes, type NoteKindKey, type NotesResponse } from "@/lib/notes";
import { buttonClass } from "@/components/ui/button";
import { Card, CardBody, CardHeader } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate, StatusBadge } from "./shared";

/** On an approved invoice or bill: the notes made against it, and a button to make one. */
export function DocNotesCard({ kind: key, docId, canMake }: { kind: NoteKindKey; docId: string; canMake: boolean }) {
  const k = NOTE_KINDS[key];
  const { perms, href } = useCompany();
  const canSee = can(perms, k.resource, "VIEW");
  const list = useNotes<NotesResponse>(k, `?${new URLSearchParams({ document: docId })}`, { enabled: canSee });
  const items = list.data?.items ?? [];
  if (!canMake && items.length === 0) return null;
  return (
    <Card className="h-fit">
      <CardHeader title={k.title} />
      <CardBody className="space-y-3 text-sm">
        {items.length === 0 ? (
          <p className="text-muted-foreground">
            None yet. Make one when goods come back or a lower price is agreed on this {k.doc.noun}.
          </p>
        ) : (
          <ul className="space-y-1.5 text-[0.8125rem]">
            {items.map((n) => (
              <li key={n.id} className="flex items-center justify-between gap-2">
                <span className="min-w-0">
                  <Link href={href(noteHref(k, n.id))} className="font-medium hover:underline">
                    {n.number ?? "Draft"}
                  </Link>
                  <span className="text-muted-foreground"> · {formatDate(n.noteDate)}</span>
                </span>
                <span className="flex items-center gap-2">
                  {n.status !== "posted" && <StatusBadge status={n.status} />}
                  <span className="tabular-nums">₹{formatAmount(n.total)}</span>
                </span>
              </li>
            ))}
          </ul>
        )}
        {canMake && (
          <Link href={href(`${noteHref(k, "new")}?document=${docId}`)} className={buttonClass("outline", "sm", "w-full")}>
            <Plus />
            Make {k.noun}
          </Link>
        )}
      </CardBody>
    </Card>
  );
}

"use client";

import { useParams } from "next/navigation";
import type { NoteKindKey } from "@/lib/notes";
import { NoteDetailView } from "./detail";
import { NoteFormView } from "./form";
import { NotePrintView } from "./print";

// The note id comes from the address; keyed on it so moving between notes starts fresh.

export function NoteDetailRoute({ kind }: { kind: NoteKindKey }) {
  const { noteId } = useParams<{ noteId: string }>();
  return <NoteDetailView key={noteId} kind={kind} noteId={noteId} />;
}

export function NoteEditRoute({ kind }: { kind: NoteKindKey }) {
  const { noteId } = useParams<{ noteId: string }>();
  return <NoteFormView key={noteId} kind={kind} noteId={noteId} />;
}

export function NotePrintRoute({ kind }: { kind: NoteKindKey }) {
  const { noteId } = useParams<{ noteId: string }>();
  return <NotePrintView key={noteId} kind={kind} noteId={noteId} />;
}

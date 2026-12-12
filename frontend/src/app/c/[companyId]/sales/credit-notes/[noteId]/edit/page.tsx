import type { Metadata } from "next";
import { NoteEditRoute } from "@/components/notes/routes";

export const metadata: Metadata = { title: "Edit credit note" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <NoteEditRoute kind="credit_note" />;
}

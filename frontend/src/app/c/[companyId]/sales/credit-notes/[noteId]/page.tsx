import type { Metadata } from "next";
import { NoteDetailRoute } from "@/components/notes/routes";

export const metadata: Metadata = { title: "Credit note" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <NoteDetailRoute kind="credit_note" />;
}

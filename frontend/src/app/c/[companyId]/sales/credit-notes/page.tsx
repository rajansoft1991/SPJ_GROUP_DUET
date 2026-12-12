import type { Metadata } from "next";
import { Suspense } from "react";
import { NotesView } from "@/components/notes/list";

export const metadata: Metadata = { title: "Credit notes" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // The list keeps its filters in the address, which is read in the browser.
    <Suspense>
      <NotesView kind="credit_note" />
    </Suspense>
  );
}

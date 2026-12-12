import type { Metadata } from "next";
import { Suspense } from "react";
import { NoteFormView } from "@/components/notes/form";

export const metadata: Metadata = { title: "New credit note" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // The document to start from can come in the address (?document=), which is read in the browser.
    <Suspense>
      <NoteFormView kind="credit_note" />
    </Suspense>
  );
}

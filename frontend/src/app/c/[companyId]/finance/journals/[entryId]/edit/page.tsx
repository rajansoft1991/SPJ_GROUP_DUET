import type { Metadata } from "next";
import { JournalEditRoute } from "@/components/finance/journal-form";

export const metadata: Metadata = { title: "Edit journal" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <JournalEditRoute />;
}

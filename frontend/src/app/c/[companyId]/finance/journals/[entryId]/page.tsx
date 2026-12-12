import type { Metadata } from "next";
import { JournalDetailRoute } from "@/components/finance/journal-detail";

export const metadata: Metadata = { title: "Journal entry" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <JournalDetailRoute />;
}

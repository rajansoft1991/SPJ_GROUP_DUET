import type { Metadata } from "next";
import { JournalPrintRoute } from "@/components/finance/journal-print";

export const metadata: Metadata = { title: "Print journal" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <JournalPrintRoute />;
}

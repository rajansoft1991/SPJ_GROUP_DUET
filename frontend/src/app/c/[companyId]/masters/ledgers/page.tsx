import type { Metadata } from "next";
import { LedgersView } from "@/components/masters/ledgers";

export const metadata: Metadata = { title: "Group ledgers" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <LedgersView />;
}

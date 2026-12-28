import type { Metadata } from "next";
import { ConsolidatedReportView } from "@/components/reports/consolidated";

export const metadata: Metadata = { title: "Consolidated report" };

// Drawn from the user's companies and rights, which load in the browser.
export const instant = false;

export default function Page() {
  return <ConsolidatedReportView />;
}

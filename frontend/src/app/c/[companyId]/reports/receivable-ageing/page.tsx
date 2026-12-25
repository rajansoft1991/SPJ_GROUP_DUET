import type { Metadata } from "next";
import { Suspense } from "react";
import { DueReportView } from "@/components/reports/ageing";

export const metadata: Metadata = { title: "Receivable ageing" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // Filters live in the address, which is read in the browser.
    <Suspense>
      <DueReportView side="receivable" />
    </Suspense>
  );
}

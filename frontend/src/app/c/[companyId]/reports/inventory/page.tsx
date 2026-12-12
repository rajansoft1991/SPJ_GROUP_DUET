import type { Metadata } from "next";
import { Suspense } from "react";
import { InventoryReportView } from "@/components/reports/inventory";

export const metadata: Metadata = { title: "Inventory reports" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // Filters live in the address, which is read in the browser.
    <Suspense>
      <InventoryReportView />
    </Suspense>
  );
}

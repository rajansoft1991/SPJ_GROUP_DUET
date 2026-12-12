import type { Metadata } from "next";
import { Suspense } from "react";
import { StockDocsView } from "@/components/inventory/docs";

export const metadata: Metadata = { title: "Stock adjustments" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // The list keeps its filters in the address, which is read in the browser.
    <Suspense>
      <StockDocsView kind="adjustment" />
    </Suspense>
  );
}

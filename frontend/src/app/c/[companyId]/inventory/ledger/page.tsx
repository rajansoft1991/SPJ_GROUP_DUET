import type { Metadata } from "next";
import { Suspense } from "react";
import { StockView } from "@/components/inventory/stock";

export const metadata: Metadata = { title: "Stock ledger" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // The ledger keeps its filters in the address, which is read in the browser.
    <Suspense>
      <StockView />
    </Suspense>
  );
}

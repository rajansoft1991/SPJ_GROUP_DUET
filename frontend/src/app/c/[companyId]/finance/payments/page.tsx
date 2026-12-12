import type { Metadata } from "next";
import { Suspense } from "react";
import { PaymentsView } from "@/components/finance/payments";

export const metadata: Metadata = { title: "Payments and receipts" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // Filters live in the address, which is read in the browser.
    <Suspense>
      <PaymentsView />
    </Suspense>
  );
}

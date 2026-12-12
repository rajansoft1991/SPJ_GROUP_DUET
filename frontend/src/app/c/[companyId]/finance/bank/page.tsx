import type { Metadata } from "next";
import { Suspense } from "react";
import { BankView } from "@/components/finance/bank";

export const metadata: Metadata = { title: "Bank reconciliation" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // The account and statement date live in the address, which is read in the browser.
    <Suspense>
      <BankView />
    </Suspense>
  );
}

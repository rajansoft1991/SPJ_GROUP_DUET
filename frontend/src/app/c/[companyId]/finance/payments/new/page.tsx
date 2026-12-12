import type { Metadata } from "next";
import { Suspense } from "react";
import { PaymentFormView } from "@/components/finance/payment-form";

export const metadata: Metadata = { title: "New payment or receipt" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // What it starts from (an invoice or bill) is in the address, read in the browser.
    <Suspense>
      <PaymentFormView />
    </Suspense>
  );
}

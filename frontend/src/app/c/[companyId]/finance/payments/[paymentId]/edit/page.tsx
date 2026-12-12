import type { Metadata } from "next";
import { Suspense } from "react";
import { PaymentEditRoute } from "@/components/finance/payment-form";

export const metadata: Metadata = { title: "Edit payment or receipt" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    <Suspense>
      <PaymentEditRoute />
    </Suspense>
  );
}

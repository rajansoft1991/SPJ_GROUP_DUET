import type { Metadata } from "next";
import { Suspense } from "react";
import { ReceiptFormView } from "@/components/receipts/form";

export const metadata: Metadata = { title: "New goods receipt" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    <Suspense>
      <ReceiptFormView />
    </Suspense>
  );
}

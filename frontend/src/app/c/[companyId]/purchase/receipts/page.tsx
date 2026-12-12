import type { Metadata } from "next";
import { Suspense } from "react";
import { ReceiptsView } from "@/components/receipts/list";

export const metadata: Metadata = { title: "Goods receipts" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    <Suspense>
      <ReceiptsView />
    </Suspense>
  );
}

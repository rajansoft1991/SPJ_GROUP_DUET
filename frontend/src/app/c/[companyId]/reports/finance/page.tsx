import type { Metadata } from "next";
import { Suspense } from "react";
import { StatementsView } from "@/components/finance/statements";

export const metadata: Metadata = { title: "Financial statements" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // Filters live in the address, which is read in the browser.
    <Suspense>
      <StatementsView />
    </Suspense>
  );
}

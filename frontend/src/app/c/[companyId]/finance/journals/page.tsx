import type { Metadata } from "next";
import { Suspense } from "react";
import { JournalsView } from "@/components/finance/journals";

export const metadata: Metadata = { title: "Journal entries" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // Filters live in the address, which is read in the browser.
    <Suspense>
      <JournalsView />
    </Suspense>
  );
}

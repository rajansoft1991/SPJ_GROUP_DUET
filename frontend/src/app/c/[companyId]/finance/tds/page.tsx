import type { Metadata } from "next";
import { Suspense } from "react";
import { TDSView } from "@/components/finance/tds";

export const metadata: Metadata = { title: "TDS register" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // The period lives in the address, which is read in the browser.
    <Suspense>
      <TDSView />
    </Suspense>
  );
}

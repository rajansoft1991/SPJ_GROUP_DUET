import type { Metadata } from "next";
import { Suspense } from "react";
import { GSTView } from "@/components/finance/gst";

export const metadata: Metadata = { title: "GST returns" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // The month and state live in the address, which is read in the browser.
    <Suspense>
      <GSTView />
    </Suspense>
  );
}

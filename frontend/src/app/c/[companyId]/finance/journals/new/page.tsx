import type { Metadata } from "next";
import { Suspense } from "react";
import { JournalFormView } from "@/components/finance/journal-form";

export const metadata: Metadata = { title: "New journal voucher" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return (
    // ?type=contra makes a contra voucher; read in the browser.
    <Suspense>
      <JournalFormView />
    </Suspense>
  );
}

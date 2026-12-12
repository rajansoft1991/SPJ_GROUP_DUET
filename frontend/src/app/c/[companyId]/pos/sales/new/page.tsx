import type { Metadata } from "next";
import { BillingView } from "@/components/pos/billing";

export const metadata: Metadata = { title: "Bill at the counter" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <BillingView />;
}

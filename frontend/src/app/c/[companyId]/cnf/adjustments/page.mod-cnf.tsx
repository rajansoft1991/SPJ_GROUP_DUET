import type { Metadata } from "next";
import { CNFAdjustmentsView } from "@/components/cnf/cnf";

export const metadata: Metadata = { title: "Stock adjustments" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CNFAdjustmentsView />;
}

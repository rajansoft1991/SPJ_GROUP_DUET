import type { Metadata } from "next";
import { CNFReconciliationView } from "@/components/cnf/cnf";

export const metadata: Metadata = { title: "Book vs physical" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CNFReconciliationView />;
}

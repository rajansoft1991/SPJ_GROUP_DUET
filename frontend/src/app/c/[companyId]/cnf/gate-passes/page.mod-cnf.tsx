import type { Metadata } from "next";
import { CNFGatePassesView } from "@/components/cnf/cnf";

export const metadata: Metadata = { title: "Gate passes" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CNFGatePassesView />;
}

import type { Metadata } from "next";
import { CNFSetupView } from "@/components/cnf/cnf";

export const metadata: Metadata = { title: "Warehouse masters" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CNFSetupView />;
}

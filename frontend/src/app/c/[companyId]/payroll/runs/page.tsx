import type { Metadata } from "next";
import { RunsView } from "@/components/payroll/runs";

export const metadata: Metadata = { title: "Payroll runs" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <RunsView />;
}

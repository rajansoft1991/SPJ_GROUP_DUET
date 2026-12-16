import type { Metadata } from "next";
import { MasterDashboardView } from "@/components/masters/dashboard";

export const metadata: Metadata = { title: "Master Dashboard" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <MasterDashboardView />;
}

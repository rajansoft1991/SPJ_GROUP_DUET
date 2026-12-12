import type { Metadata } from "next";
import { DashboardView } from "@/components/views/dashboard";

export const metadata: Metadata = { title: "Dashboard" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function DashboardPage() {
  return <DashboardView />;
}

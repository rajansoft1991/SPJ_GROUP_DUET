import type { Metadata } from "next";
import { MasterDashboardView } from "@/components/masters/dashboard";

export const metadata: Metadata = { title: "Master Dashboard" };

export const instant = false;

export default function Page() {
  return <MasterDashboardView />;
}

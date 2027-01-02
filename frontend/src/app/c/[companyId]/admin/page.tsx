import type { Metadata } from "next";
import { AdminDashboardView } from "@/components/views/admin";

export const metadata: Metadata = { title: "Admin Dashboard" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <AdminDashboardView />;
}

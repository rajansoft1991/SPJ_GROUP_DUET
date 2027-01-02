import type { Metadata } from "next";
import { HandlingReportView } from "@/components/handling/handling";

export const metadata: Metadata = { title: "Rake turnaround" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <HandlingReportView part="turnaround" />;
}

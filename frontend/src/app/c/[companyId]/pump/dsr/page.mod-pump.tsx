import type { Metadata } from "next";
import { PumpReportView } from "@/components/pump/pump";

export const metadata: Metadata = { title: "Daily Stock Register" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <PumpReportView part="dsr" />;
}

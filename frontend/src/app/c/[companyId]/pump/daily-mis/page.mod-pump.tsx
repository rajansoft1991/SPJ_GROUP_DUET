import type { Metadata } from "next";
import { DailyMisView } from "@/components/pump/daily";

export const metadata: Metadata = { title: "MIS Report" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <DailyMisView />;
}

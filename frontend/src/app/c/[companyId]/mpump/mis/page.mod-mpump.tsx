import type { Metadata } from "next";
import { MpMisView } from "@/components/mpump/daily";

export const metadata: Metadata = { title: "Moving Pump MIS Report" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <MpMisView />;
}

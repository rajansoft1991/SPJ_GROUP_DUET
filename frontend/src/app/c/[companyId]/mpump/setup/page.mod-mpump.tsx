import type { Metadata } from "next";
import { MpSetupView } from "@/components/mpump/masters";

export const metadata: Metadata = { title: "Moving Pump masters" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <MpSetupView />;
}

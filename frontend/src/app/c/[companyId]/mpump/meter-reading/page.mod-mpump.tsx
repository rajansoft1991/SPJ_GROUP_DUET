import type { Metadata } from "next";
import { MpMeterReadingView } from "@/components/mpump/daily";

export const metadata: Metadata = { title: "Moving Pump Meter Reading" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <MpMeterReadingView />;
}

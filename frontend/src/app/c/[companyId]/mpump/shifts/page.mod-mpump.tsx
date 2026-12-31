import type { Metadata } from "next";
import { MpShiftRecordsView } from "@/components/mpump/shift";

export const metadata: Metadata = { title: "Moving Pump Shift Sale Records" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <MpShiftRecordsView />;
}

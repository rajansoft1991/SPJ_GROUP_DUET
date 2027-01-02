import type { Metadata } from "next";
import { MpShiftRoute } from "@/components/mpump/shift";

export const metadata: Metadata = { title: "Moving Pump shift" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <MpShiftRoute />;
}

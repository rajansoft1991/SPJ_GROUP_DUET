import type { Metadata } from "next";
import { MpTankPositionView } from "@/components/mpump/daily";

export const metadata: Metadata = { title: "Moving Pump Tank Position" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <MpTankPositionView />;
}

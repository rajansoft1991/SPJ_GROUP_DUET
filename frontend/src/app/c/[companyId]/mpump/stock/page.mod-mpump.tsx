import type { Metadata } from "next";
import { MpStockView } from "@/components/mpump/masters";

export const metadata: Metadata = { title: "Moving Pump unit stock" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <MpStockView />;
}

import type { Metadata } from "next";
import { ShiftRecordsView } from "@/components/pump/daily";

export const metadata: Metadata = { title: "Shift Sale Records" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <ShiftRecordsView />;
}

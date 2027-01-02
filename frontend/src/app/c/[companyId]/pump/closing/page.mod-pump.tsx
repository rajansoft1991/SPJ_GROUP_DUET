import type { Metadata } from "next";
import { PumpDaysView } from "@/components/pump/pump";

export const metadata: Metadata = { title: "Shift and day closing" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <PumpDaysView mode="closing" />;
}

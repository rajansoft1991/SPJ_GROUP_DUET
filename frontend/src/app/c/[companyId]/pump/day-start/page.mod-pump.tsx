import type { Metadata } from "next";
import { DayStartView } from "@/components/pump/daily";

export const metadata: Metadata = { title: "Day Start" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <DayStartView />;
}

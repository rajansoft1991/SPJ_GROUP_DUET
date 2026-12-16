import type { Metadata } from "next";
import { UnitsView } from "@/components/masters/units";

export const metadata: Metadata = { title: "Units of measure" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <UnitsView />;
}

import type { Metadata } from "next";
import { UnitsView } from "@/components/masters/units";

export const metadata: Metadata = { title: "Units of measure" };

export const instant = false;

export default function Page() {
  return <UnitsView />;
}

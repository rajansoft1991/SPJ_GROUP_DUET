import type { Metadata } from "next";
import { PartiesView } from "@/components/masters/parties";

export const metadata: Metadata = { title: "Parties" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <PartiesView />;
}

import type { Metadata } from "next";
import { OperationsView } from "@/components/views/operations";

export const metadata: Metadata = { title: "Business Operations" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <OperationsView />;
}

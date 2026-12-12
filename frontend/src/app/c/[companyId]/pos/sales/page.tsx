import type { Metadata } from "next";
import { SalesView } from "@/components/pos/sales";

export const metadata: Metadata = { title: "POS sales" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <SalesView />;
}

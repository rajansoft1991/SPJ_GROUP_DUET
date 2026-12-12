import type { Metadata } from "next";
import { ClosingView } from "@/components/finance/closing";

export const metadata: Metadata = { title: "Year-end closing" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <ClosingView />;
}

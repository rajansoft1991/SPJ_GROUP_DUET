import type { Metadata } from "next";
import { PackOpeningView } from "@/components/stockpick/stock-picker";

export const metadata: Metadata = { title: "New pack conversion" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <PackOpeningView fresh />;
}

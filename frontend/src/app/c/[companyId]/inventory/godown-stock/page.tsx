import type { Metadata } from "next";
import { GodownStockView } from "@/components/stockpick/godown";

export const metadata: Metadata = { title: "Godown stock" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <GodownStockView />;
}

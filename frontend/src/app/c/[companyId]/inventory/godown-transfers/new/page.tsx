import type { Metadata } from "next";
import { GodownTransfersView } from "@/components/stockpick/godown";

export const metadata: Metadata = { title: "New godown transfer" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <GodownTransfersView fresh />;
}

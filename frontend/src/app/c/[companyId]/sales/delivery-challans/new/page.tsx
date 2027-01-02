import type { Metadata } from "next";
import { DeliveryChallansView } from "@/components/stockpick/godown";

export const metadata: Metadata = { title: "New delivery challan" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <DeliveryChallansView fresh />;
}

import type { Metadata } from "next";
import { HandlingDeliveryChallanRoute } from "@/components/handling/handling";

export const metadata: Metadata = { title: "Delivery challan" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <HandlingDeliveryChallanRoute />;
}

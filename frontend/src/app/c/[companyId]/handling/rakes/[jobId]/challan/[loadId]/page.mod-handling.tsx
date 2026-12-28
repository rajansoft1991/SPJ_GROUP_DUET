import type { Metadata } from "next";
import { HandlingChallanRoute } from "@/components/handling/handling";

export const metadata: Metadata = { title: "Truck challan" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <HandlingChallanRoute />;
}

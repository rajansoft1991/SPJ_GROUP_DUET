import type { Metadata } from "next";
import { OrderPrintRoute } from "@/components/manufacturing/routes";

export const metadata: Metadata = { title: "Print production order" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <OrderPrintRoute />;
}

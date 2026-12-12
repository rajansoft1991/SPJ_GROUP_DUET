import type { Metadata } from "next";
import { OrderPrintRoute } from "@/components/orders/routes";

export const metadata: Metadata = { title: "Print purchase order" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <OrderPrintRoute kind="purchase_order" />;
}

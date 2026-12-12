import type { Metadata } from "next";
import { OrderDetailRoute } from "@/components/orders/routes";

export const metadata: Metadata = { title: "Purchase order" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <OrderDetailRoute kind="purchase_order" />;
}

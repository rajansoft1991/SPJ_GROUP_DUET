import type { Metadata } from "next";
import { OrderEditRoute } from "@/components/orders/routes";

export const metadata: Metadata = { title: "Edit purchase order" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <OrderEditRoute kind="purchase_order" />;
}

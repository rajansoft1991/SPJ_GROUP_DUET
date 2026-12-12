import type { Metadata } from "next";
import { OrdersView } from "@/components/manufacturing/orders";

export const metadata: Metadata = { title: "Production orders" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <OrdersView />;
}

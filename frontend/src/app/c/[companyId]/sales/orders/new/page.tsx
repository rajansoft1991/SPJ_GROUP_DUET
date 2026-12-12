import type { Metadata } from "next";
import { OrderFormView } from "@/components/orders/form";

export const metadata: Metadata = { title: "New sales order" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <OrderFormView kind="sales_order" />;
}

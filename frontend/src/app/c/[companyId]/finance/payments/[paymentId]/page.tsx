import type { Metadata } from "next";
import { PaymentDetailRoute } from "@/components/finance/payment-detail";

export const metadata: Metadata = { title: "Payment or receipt" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <PaymentDetailRoute />;
}

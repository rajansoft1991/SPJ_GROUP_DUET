import type { Metadata } from "next";
import { PaymentPrintRoute } from "@/components/finance/payment-print";

export const metadata: Metadata = { title: "Print payment or receipt" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <PaymentPrintRoute />;
}

import type { Metadata } from "next";
import { ReceiptDetailRoute } from "@/components/receipts/routes";

export const metadata: Metadata = { title: "Goods receipt" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <ReceiptDetailRoute />;
}

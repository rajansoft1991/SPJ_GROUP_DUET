import type { Metadata } from "next";
import { ReceiptEditRoute } from "@/components/receipts/routes";

export const metadata: Metadata = { title: "Edit goods receipt" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <ReceiptEditRoute />;
}

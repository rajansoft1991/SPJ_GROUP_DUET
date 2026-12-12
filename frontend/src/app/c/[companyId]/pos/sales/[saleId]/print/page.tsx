import type { Metadata } from "next";
import { ReceiptRoute } from "@/components/pos/routes";

export const metadata: Metadata = { title: "Print receipt" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <ReceiptRoute />;
}

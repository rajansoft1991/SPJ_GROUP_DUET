import type { Metadata } from "next";
import { BillFormView } from "@/components/purchase/bill-form";

export const metadata: Metadata = { title: "New purchase bill" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <BillFormView />;
}

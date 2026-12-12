import type { Metadata } from "next";
import { BillDetailRoute } from "@/components/purchase/routes";

export const metadata: Metadata = { title: "Purchase bill" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <BillDetailRoute />;
}

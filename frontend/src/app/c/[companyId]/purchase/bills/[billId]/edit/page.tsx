import type { Metadata } from "next";
import { BillEditRoute } from "@/components/purchase/routes";

export const metadata: Metadata = { title: "Edit bill" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <BillEditRoute />;
}

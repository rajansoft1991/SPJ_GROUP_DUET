import type { Metadata } from "next";
import { CNFSaleOrderRoute } from "@/components/cnf/sale-order";

export const metadata: Metadata = { title: "Sale Order" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CNFSaleOrderRoute />;
}

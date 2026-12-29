import type { Metadata } from "next";
import { CNFStockView } from "@/components/cnf/cnf";

export const metadata: Metadata = { title: "Warehouse stock" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CNFStockView />;
}

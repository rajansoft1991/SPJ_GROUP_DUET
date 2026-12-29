import type { Metadata } from "next";
import { CNFOrdersView } from "@/components/cnf/cnf";

export const metadata: Metadata = { title: "Principal's sale orders" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CNFOrdersView />;
}

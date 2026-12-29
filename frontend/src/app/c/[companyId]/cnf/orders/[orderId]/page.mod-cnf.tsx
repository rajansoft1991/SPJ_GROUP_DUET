import type { Metadata } from "next";
import { CNFOrderRoute } from "@/components/cnf/cnf";

export const metadata: Metadata = { title: "Sale order" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CNFOrderRoute />;
}

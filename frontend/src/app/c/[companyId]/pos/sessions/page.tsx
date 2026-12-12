import type { Metadata } from "next";
import { SessionsView } from "@/components/pos/sessions";

export const metadata: Metadata = { title: "Cash sessions" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <SessionsView />;
}

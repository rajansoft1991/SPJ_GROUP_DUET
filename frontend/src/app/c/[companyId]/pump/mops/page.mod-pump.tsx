import type { Metadata } from "next";
import { MopsView } from "@/components/pump/pump";

export const metadata: Metadata = { title: "Modes of payment" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <MopsView />;
}

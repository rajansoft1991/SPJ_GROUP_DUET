import type { Metadata } from "next";
import { HandlingClaimsView } from "@/components/handling/handling";

export const metadata: Metadata = { title: "Shortage claims" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <HandlingClaimsView />;
}

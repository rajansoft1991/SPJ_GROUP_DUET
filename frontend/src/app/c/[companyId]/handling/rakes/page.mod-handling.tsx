import type { Metadata } from "next";
import { HandlingRakesView } from "@/components/handling/handling";

export const metadata: Metadata = { title: "Rakes" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <HandlingRakesView />;
}

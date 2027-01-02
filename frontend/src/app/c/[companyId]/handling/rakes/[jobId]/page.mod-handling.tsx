import type { Metadata } from "next";
import { HandlingRakeRoute } from "@/components/handling/handling";

export const metadata: Metadata = { title: "Rake" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <HandlingRakeRoute />;
}

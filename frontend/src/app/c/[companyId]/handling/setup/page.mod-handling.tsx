import type { Metadata } from "next";
import { HandlingSetupView } from "@/components/handling/handling";

export const metadata: Metadata = { title: "H&T masters" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <HandlingSetupView />;
}

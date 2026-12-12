import type { Metadata } from "next";
import { BomsView } from "@/components/manufacturing/boms";

export const metadata: Metadata = { title: "Bills of materials" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <BomsView />;
}

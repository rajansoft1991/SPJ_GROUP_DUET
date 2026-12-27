import type { Metadata } from "next";
import { GodownsView } from "@/components/places/places";

export const metadata: Metadata = { title: "Godowns" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <GodownsView />;
}

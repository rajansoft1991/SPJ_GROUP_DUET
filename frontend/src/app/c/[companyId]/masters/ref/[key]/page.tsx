import type { Metadata } from "next";
import { RefCatalogueRoute } from "@/components/masters/refcat";

export const metadata: Metadata = { title: "Reference list" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <RefCatalogueRoute />;
}

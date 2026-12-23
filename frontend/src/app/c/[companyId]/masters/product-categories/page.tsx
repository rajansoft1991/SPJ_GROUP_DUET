import type { Metadata } from "next";
import { CatalogueView } from "@/components/masters/catalogue";

export const metadata: Metadata = { title: "Product categories" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CatalogueView catalogueKey="product-categories" />;
}

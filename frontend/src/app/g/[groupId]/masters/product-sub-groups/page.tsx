import type { Metadata } from "next";
import { CatalogueView } from "@/components/masters/catalogue";

export const metadata: Metadata = { title: "Product sub-groups" };

export const instant = false;

export default function Page() {
  return <CatalogueView catalogueKey="product-sub-groups" />;
}

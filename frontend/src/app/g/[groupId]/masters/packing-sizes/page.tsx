import type { Metadata } from "next";
import { CatalogueView } from "@/components/masters/catalogue";

export const metadata: Metadata = { title: "Packing sizes" };

export const instant = false;

export default function Page() {
  return <CatalogueView catalogueKey="packing-sizes" />;
}

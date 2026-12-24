import type { Metadata } from "next";
import { CatalogueView } from "@/components/masters/catalogue";

export const metadata: Metadata = { title: "Manufacturers" };

export const instant = false;

export default function Page() {
  return <CatalogueView catalogueKey="manufacturers" />;
}

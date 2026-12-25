import type { Metadata } from "next";
import { ProductsView } from "@/components/masters/products";

export const metadata: Metadata = { title: "Products" };

export const instant = false;

export default function Page() {
  return <ProductsView />;
}

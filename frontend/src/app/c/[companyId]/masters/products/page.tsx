import type { Metadata } from "next";
import { ProductsView } from "@/components/masters/products";

export const metadata: Metadata = { title: "Products" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <ProductsView />;
}

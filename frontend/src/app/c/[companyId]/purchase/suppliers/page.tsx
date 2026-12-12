import type { Metadata } from "next";
import { SuppliersView } from "@/components/purchase/suppliers";

export const metadata: Metadata = { title: "Suppliers" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <SuppliersView />;
}

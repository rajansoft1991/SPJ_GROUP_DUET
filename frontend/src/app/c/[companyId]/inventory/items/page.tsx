import type { Metadata } from "next";
import { ItemsView } from "@/components/inventory/items";

export const metadata: Metadata = { title: "Items" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <ItemsView />;
}

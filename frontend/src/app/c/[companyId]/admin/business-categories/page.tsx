import type { Metadata } from "next";
import { CategoriesView } from "@/components/admin/group-nodes";

export const metadata: Metadata = { title: "Business categories" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CategoriesView />;
}

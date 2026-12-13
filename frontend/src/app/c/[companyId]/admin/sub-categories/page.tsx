import type { Metadata } from "next";
import { SubCategoriesView } from "@/components/admin/group-nodes";

export const metadata: Metadata = { title: "Business sub-categories" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <SubCategoriesView />;
}

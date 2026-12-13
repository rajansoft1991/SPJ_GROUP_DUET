import type { Metadata } from "next";
import { BusinessTypesView } from "@/components/admin/group-nodes";

export const metadata: Metadata = { title: "Types of business" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <BusinessTypesView />;
}

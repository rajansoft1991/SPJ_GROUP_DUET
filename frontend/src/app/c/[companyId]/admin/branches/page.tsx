import type { Metadata } from "next";
import { BranchesView } from "@/components/admin/organisation";

export const metadata: Metadata = { title: "Branch Setting" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <BranchesView />;
}

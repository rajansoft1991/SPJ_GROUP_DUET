import type { Metadata } from "next";
import { GroupBranchesView } from "@/components/admin/group";

export const metadata: Metadata = { title: "Branch Location" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <GroupBranchesView />;
}

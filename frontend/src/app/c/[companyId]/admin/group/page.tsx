import type { Metadata } from "next";
import { GroupView } from "@/components/admin/group";

export const metadata: Metadata = { title: "Group overview" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <GroupView />;
}

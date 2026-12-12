import type { Metadata } from "next";
import { RoleDetailView } from "@/components/admin/roles";

export const metadata: Metadata = { title: "Role" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <RoleDetailView />;
}

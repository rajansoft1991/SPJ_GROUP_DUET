import type { Metadata } from "next";
import { RolesView } from "@/components/admin/roles";

export const metadata: Metadata = { title: "Roles" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <RolesView />;
}

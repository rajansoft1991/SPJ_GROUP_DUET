import type { Metadata } from "next";
import { StaffRolesView } from "@/components/pump/correction";

export const metadata: Metadata = { title: "Pump staff roles" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <StaffRolesView />;
}

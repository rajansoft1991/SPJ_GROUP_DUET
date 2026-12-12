import type { Metadata } from "next";
import { AuditView } from "@/components/admin/audit";

export const metadata: Metadata = { title: "Audit log" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <AuditView />;
}

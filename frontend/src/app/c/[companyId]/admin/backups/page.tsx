import type { Metadata } from "next";
import { BackupsView } from "@/components/admin/backups";

export const metadata: Metadata = { title: "Database Backup" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <BackupsView />;
}

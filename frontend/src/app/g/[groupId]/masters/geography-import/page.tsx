import type { Metadata } from "next";
import { GeographyImportView } from "@/components/masters/geography-import";

export const metadata: Metadata = { title: "India geography import" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <GeographyImportView />;
}

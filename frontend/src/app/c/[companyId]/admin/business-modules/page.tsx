import type { Metadata } from "next";
import { BusinessModulesView } from "@/components/admin/business-modules";

export const metadata: Metadata = { title: "Business modules" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <BusinessModulesView />;
}

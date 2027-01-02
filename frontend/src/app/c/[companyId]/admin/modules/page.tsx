import type { Metadata } from "next";
import { BusinessModulesView } from "@/components/views/admin";

export const metadata: Metadata = { title: "Business Modules" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <BusinessModulesView />;
}

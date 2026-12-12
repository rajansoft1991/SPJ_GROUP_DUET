import type { Metadata } from "next";
import { CompanyView } from "@/components/admin/organisation";

export const metadata: Metadata = { title: "Company settings" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CompanyView />;
}

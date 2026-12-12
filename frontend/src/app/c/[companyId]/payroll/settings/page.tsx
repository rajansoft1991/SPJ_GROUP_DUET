import type { Metadata } from "next";
import { PayrollSettingsView } from "@/components/payroll/settings";

export const metadata: Metadata = { title: "Payroll rules" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <PayrollSettingsView />;
}

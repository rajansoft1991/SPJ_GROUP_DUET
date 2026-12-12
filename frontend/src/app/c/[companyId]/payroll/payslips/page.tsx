import type { Metadata } from "next";
import { PayslipsView } from "@/components/payroll/payslips";

export const metadata: Metadata = { title: "Payslips" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <PayslipsView />;
}

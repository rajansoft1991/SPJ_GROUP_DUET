import type { Metadata } from "next";
import { PayslipRoute } from "@/components/payroll/routes";

export const metadata: Metadata = { title: "Payslip" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <PayslipRoute />;
}

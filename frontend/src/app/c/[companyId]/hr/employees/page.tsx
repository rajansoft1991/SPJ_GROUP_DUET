import type { Metadata } from "next";
import { EmployeesView } from "@/components/hr/employees";

export const metadata: Metadata = { title: "Employees" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <EmployeesView />;
}

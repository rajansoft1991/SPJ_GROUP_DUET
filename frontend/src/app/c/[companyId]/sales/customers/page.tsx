import type { Metadata } from "next";
import { CustomersView } from "@/components/sales/customers";

export const metadata: Metadata = { title: "Customers" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <CustomersView />;
}

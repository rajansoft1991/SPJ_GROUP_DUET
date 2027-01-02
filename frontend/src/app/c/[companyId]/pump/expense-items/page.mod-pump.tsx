import type { Metadata } from "next";
import { ExpenseItemsView } from "@/components/pump/correction";

export const metadata: Metadata = { title: "Expense heads" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <ExpenseItemsView />;
}

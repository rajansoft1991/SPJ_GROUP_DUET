import type { Metadata } from "next";
import { AccountsView } from "@/components/finance/accounts";

export const metadata: Metadata = { title: "Chart of accounts" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <AccountsView />;
}

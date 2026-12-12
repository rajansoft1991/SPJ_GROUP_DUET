import { Suspense } from "react";
import { AccountView } from "@/components/views/account";
import type { Metadata } from "next";

export const metadata: Metadata = { title: "My account" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function AccountPage() {
  return (
    <Suspense>
      <AccountView />
    </Suspense>
  );
}

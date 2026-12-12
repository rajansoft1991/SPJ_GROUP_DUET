import type { Metadata } from "next";
import { UsersView } from "@/components/admin/users";

export const metadata: Metadata = { title: "Users and access" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <UsersView />;
}

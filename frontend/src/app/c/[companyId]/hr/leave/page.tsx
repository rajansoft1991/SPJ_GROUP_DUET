import type { Metadata } from "next";
import { LeaveView } from "@/components/hr/leave";

export const metadata: Metadata = { title: "Leave" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <LeaveView />;
}

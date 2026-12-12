import type { Metadata } from "next";
import { AttendanceView } from "@/components/hr/attendance";

export const metadata: Metadata = { title: "Attendance" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <AttendanceView />;
}

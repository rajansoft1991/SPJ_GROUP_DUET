import type { Metadata } from "next";
import { SmsSetupView } from "@/components/admin/channels";

export const metadata: Metadata = { title: "SMS setup" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <SmsSetupView />;
}

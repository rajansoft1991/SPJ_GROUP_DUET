import type { Metadata } from "next";
import { WhatsAppSetupView } from "@/components/admin/channels";

export const metadata: Metadata = { title: "WhatsApp" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <WhatsAppSetupView />;
}

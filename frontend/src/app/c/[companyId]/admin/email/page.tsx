import type { Metadata } from "next";
import { EmailSetupView } from "@/components/admin/channels";

export const metadata: Metadata = { title: "Email setup" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <EmailSetupView />;
}

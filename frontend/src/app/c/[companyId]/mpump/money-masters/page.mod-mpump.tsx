import type { Metadata } from "next";
import { MpMoneyMastersView } from "@/components/mpump/money";

export const metadata: Metadata = { title: "Moving Pump money masters" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <MpMoneyMastersView />;
}

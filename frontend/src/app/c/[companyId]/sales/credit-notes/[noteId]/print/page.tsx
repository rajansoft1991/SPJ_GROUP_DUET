import type { Metadata } from "next";
import { NotePrintRoute } from "@/components/notes/routes";

export const metadata: Metadata = { title: "Print credit note" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <NotePrintRoute kind="credit_note" />;
}

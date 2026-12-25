import type { Metadata } from "next";
import { YearsView } from "@/components/finance/years";

export const metadata: Metadata = { title: "Financial years" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <YearsView />;
}

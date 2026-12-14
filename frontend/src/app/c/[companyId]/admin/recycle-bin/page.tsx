import type { Metadata } from "next";
import { RecycleBinView } from "@/components/admin/recycle-bin";

export const metadata: Metadata = { title: "Recycle Bin" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function Page() {
  return <RecycleBinView />;
}

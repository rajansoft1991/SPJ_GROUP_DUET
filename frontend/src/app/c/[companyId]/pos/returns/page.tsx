import type { Metadata } from "next";
import { ReturnsView } from "@/components/pos/returns";

export const metadata: Metadata = { title: "Counter returns" };

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default async function Page({ searchParams }: { searchParams: Promise<{ session?: string; sale?: string }> }) {
  const { session, sale } = await searchParams;
  return <ReturnsView sessionId={session} saleId={sale} />;
}

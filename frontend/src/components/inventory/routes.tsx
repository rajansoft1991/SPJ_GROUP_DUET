"use client";

import { useParams } from "next/navigation";
import type { StockDocKind } from "@/lib/inventory";
import { StockDocDetailView } from "./doc-detail";
import { StockDocFormView } from "./doc-form";
import { StockDocPrintView } from "./doc-print";

// The document id comes from the address; keyed on it so moving between documents starts fresh.

export function StockDocDetailRoute({ kind }: { kind: StockDocKind }) {
  const { docId } = useParams<{ docId: string }>();
  return <StockDocDetailView key={docId} kind={kind} docId={docId} />;
}

export function StockDocEditRoute({ kind }: { kind: StockDocKind }) {
  const { docId } = useParams<{ docId: string }>();
  return <StockDocFormView key={docId} kind={kind} docId={docId} />;
}

export function StockDocPrintRoute({ kind }: { kind: StockDocKind }) {
  const { docId } = useParams<{ docId: string }>();
  return <StockDocPrintView key={docId} kind={kind} docId={docId} />;
}

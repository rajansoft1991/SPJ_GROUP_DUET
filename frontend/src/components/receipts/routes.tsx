"use client";

import { useParams } from "next/navigation";
import { ReceiptDetailView } from "./detail";
import { ReceiptFormView } from "./form";
import { ReceiptPrintView } from "./print";

// The receipt id comes from the address; keyed on it so moving between receipts starts fresh.

export function ReceiptDetailRoute() {
  const { receiptId } = useParams<{ receiptId: string }>();
  return <ReceiptDetailView key={receiptId} receiptId={receiptId} />;
}

export function ReceiptEditRoute() {
  const { receiptId } = useParams<{ receiptId: string }>();
  return <ReceiptFormView key={receiptId} receiptId={receiptId} />;
}

export function ReceiptPrintRoute() {
  const { receiptId } = useParams<{ receiptId: string }>();
  return <ReceiptPrintView key={receiptId} receiptId={receiptId} />;
}

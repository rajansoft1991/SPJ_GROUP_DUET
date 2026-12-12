"use client";

import { useParams } from "next/navigation";
import { BillDetailView } from "./bill-detail";
import { BillFormView } from "./bill-form";
import { BillPrintView } from "./bill-print";

// The bill id comes from the address; keyed on it so moving between bills starts fresh.

export function BillDetailRoute() {
  const { billId } = useParams<{ billId: string }>();
  return <BillDetailView key={billId} billId={billId} />;
}

export function BillEditRoute() {
  const { billId } = useParams<{ billId: string }>();
  return <BillFormView key={billId} billId={billId} />;
}

export function BillPrintRoute() {
  const { billId } = useParams<{ billId: string }>();
  return <BillPrintView key={billId} billId={billId} />;
}

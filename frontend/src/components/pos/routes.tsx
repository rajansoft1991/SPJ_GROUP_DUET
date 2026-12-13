"use client";

import { useParams } from "next/navigation";
import { ReceiptView } from "./receipt";
import { ReturnDetailView } from "./returns";
import { SaleDetailView } from "./sale-detail";
import { SessionDetailView } from "./session-detail";

// Ids come from the address; keyed on them so moving between records starts fresh.

export function SessionDetailRoute() {
  const { sessionId } = useParams<{ sessionId: string }>();
  return <SessionDetailView key={sessionId} sessionId={sessionId} />;
}

export function SaleDetailRoute() {
  const { saleId } = useParams<{ saleId: string }>();
  return <SaleDetailView key={saleId} saleId={saleId} />;
}

export function ReceiptRoute() {
  const { saleId } = useParams<{ saleId: string }>();
  return <ReceiptView key={saleId} saleId={saleId} />;
}

export function ReturnDetailRoute() {
  const { returnId } = useParams<{ returnId: string }>();
  return <ReturnDetailView key={returnId} returnId={returnId} />;
}

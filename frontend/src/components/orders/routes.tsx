"use client";

import { useParams } from "next/navigation";
import type { OrderKindKey } from "@/lib/orders";
import { OrderDetailView } from "./detail";
import { OrderFormView } from "./form";
import { OrderPrintView } from "./print";

// The order id comes from the address; keyed on it so moving between orders starts fresh.

export function OrderDetailRoute({ kind }: { kind: OrderKindKey }) {
  const { orderId } = useParams<{ orderId: string }>();
  return <OrderDetailView key={orderId} kind={kind} orderId={orderId} />;
}

export function OrderEditRoute({ kind }: { kind: OrderKindKey }) {
  const { orderId } = useParams<{ orderId: string }>();
  return <OrderFormView key={orderId} kind={kind} orderId={orderId} />;
}

export function OrderPrintRoute({ kind }: { kind: OrderKindKey }) {
  const { orderId } = useParams<{ orderId: string }>();
  return <OrderPrintView key={orderId} kind={kind} orderId={orderId} />;
}

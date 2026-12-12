"use client";

import { useParams } from "next/navigation";
import { OrderDetailView } from "./order-detail";
import { OrderPrintView } from "./order-print";

// Ids come from the address; keyed on them so moving between orders starts fresh.

export function OrderDetailRoute() {
  const { orderId } = useParams<{ orderId: string }>();
  return <OrderDetailView key={orderId} orderId={orderId} />;
}

export function OrderPrintRoute() {
  const { orderId } = useParams<{ orderId: string }>();
  return <OrderPrintView key={orderId} orderId={orderId} />;
}

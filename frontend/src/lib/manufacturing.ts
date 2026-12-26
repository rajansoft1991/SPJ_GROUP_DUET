"use client";

import { useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { api } from "./api";
import { mulDiv, parseFixed, useModuleQuery } from "./documents";
import { useCompany } from "@/components/shell/context";

export * from "./documents";

// Manufacturing: bills of materials and production orders. Quantities are strings with up to three
// decimals and amounts rupee strings with two, as the server sends them.

export type BranchRef = { id: string; code: string; name: string };

/** A goods item, with what one unit costs now (average cost, else the purchase price). */
export type ItemRef = {
  id: string;
  code: string;
  name: string;
  unit: string;
  rate: string;
};

export type Bom = {
  id: string;
  code: string;
  name: string;
  item: ItemRef;
  outputQty: string;
  overhead: string;
  notes: string;
  isActive: boolean;
  components: number;
  orders: number;
  createdBy: string;
  createdAt: string;
  updatedBy: string | null;
  updatedAt: string | null;
};

export type BomLine = {
  lineNo: number;
  item: ItemRef;
  qty: string;
  note: string;
};

export type BomCan = { create: boolean; edit: boolean; delete: boolean };
export type BomsResponse = { boms: Bom[]; can: BomCan };
export type BomResponse = { bom: Bom; lines: BomLine[]; can: BomCan };

export type OrderStatus = "draft" | "completed" | "cancelled";

export const ORDER_STATUS_LABEL: Record<OrderStatus, string> = {
  draft: "Draft",
  completed: "Completed",
  cancelled: "Cancelled",
};
export const ORDER_TONE: Record<
  OrderStatus,
  "warning" | "success" | "outline"
> = { draft: "warning", completed: "success", cancelled: "outline" };

export type OrderCan = {
  edit: boolean;
  delete: boolean;
  complete: boolean;
  cancel: boolean;
  print: boolean;
};

export type Order = {
  id: string;
  number: string | null;
  branchId: string;
  branch: string;
  bomId: string | null;
  bomCode: string | null;
  bomName: string | null;
  item: ItemRef;
  qty: string;
  date: string;
  reference: string;
  notes: string;
  overhead: string;
  materialCost: string;
  totalCost: string;
  /** What the by-products and scrap came into stock at, taken off the cost of the finished goods. */
  byproductValue: string;
  status: OrderStatus;
  version: number;
  printCount: number;
  createdBy: string;
  createdAt: string;
  completedBy: string | null;
  completedAt: string | null;
  cancelledAt: string | null;
  cancelReason: string | null;
  entryId: string | null;
};

export type OrderLine = {
  lineNo: number;
  item: ItemRef;
  qty: string;
  value: string;
  note: string;
  onHand: string | null;
};

/** A by-product or scrap of an order, valued at the rate per unit it is given. */
export type OutputLine = {
  lineNo: number;
  item: ItemRef;
  qty: string;
  rate: string;
  value: string;
  note: string;
};

export type OrdersResponse = {
  orders: (Order & { can: OrderCan })[];
  total: number;
  page: number;
  pageSize: number;
  counts: Partial<Record<OrderStatus, number>>;
  branches: BranchRef[];
  can: { create: boolean };
};

export type BomOption = {
  id: string;
  code: string;
  name: string;
  item: ItemRef;
  outputQty: string;
  overhead: string;
  lines: BomLine[];
};
export type OrderOptions = {
  branches: BranchRef[];
  boms: BomOption[];
  today: string;
};

export type OrderResponse = {
  order: Order;
  lines: OrderLine[];
  outputs: OutputLine[];
  can: OrderCan;
  company: { name: string; address: string; gstin: string };
};

export function useMfg<T>(
  path: string,
  opts: { enabled?: boolean; keepPrevious?: boolean } = {},
) {
  return useModuleQuery<T>("manufacturing", path, opts);
}

/** Calls a manufacturing endpoint and, on success, refreshes manufacturing, stock and the books. */
export function useMfgCall() {
  const { companyId, branchId } = useCompany();
  const qc = useQueryClient();
  const call = useCallback(
    <T>(
      path: string,
      method: "POST" | "PUT" | "DELETE",
      body?: unknown,
      headers?: Record<string, string>,
    ) =>
      api<T>(`/c/${companyId}/manufacturing/${path}`, {
        method,
        body,
        branchId,
        headers,
      }),
    [companyId, branchId],
  );
  const refresh = useCallback(
    () =>
      Promise.all(
        ["manufacturing", "inventory", "finance"].map((m) =>
          qc.invalidateQueries({ queryKey: [m, companyId] }),
        ),
      ),
    [qc, companyId],
  );
  return { call, refresh };
}

/** Quantity text to thousandths; null when not a valid quantity. */
export const parseQty = (s: string) => parseFixed(s, 3);

/** The cost of a quantity at a rate, in paise: qty in thousandths, rate as rupee text. */
export function costOf(qty: bigint, rate: string): bigint {
  const r = parseFixed(rate, 2) ?? BigInt(0);
  return mulDiv(qty, r, BigInt(1), BigInt(1000));
}

/** Scales a quantity per batch to the quantity made: per × made ÷ batch, rounded to thousandths. */
export function scaleQty(per: string, made: bigint, batch: string): string {
  const p = parseQty(per),
    b = parseQty(batch);
  if (p === null || b === null || b === BigInt(0)) return per;
  const v = mulDiv(p, made, BigInt(1), b);
  return trimQty(v > BigInt(0) ? v : BigInt(1));
}

/** Thousandths to text without trailing zeros: 12500 is "12.5". */
export function trimQty(v: bigint) {
  const neg = v < BigInt(0);
  const s = (neg ? -v : v).toString().padStart(4, "0");
  const out = `${s.slice(0, -3)}.${s.slice(-3)}`.replace(/\.?0+$/, "");
  return neg ? `-${out}` : out;
}

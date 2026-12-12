"use client";

import { useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { api } from "./api";
import { mulDiv, parseFixed, useModuleQuery } from "./documents";
import { useCompany } from "@/components/shell/context";

export * from "./documents";

// Point of sale: cash sessions and counter sales. Amounts are rupee strings with two decimals and
// quantities strings with up to three, as the server sends them.

export type BranchRef = { id: string; code: string; name: string };

export type SessionStatus = "open" | "closed";

export type Session = {
  id: string;
  number: string;
  branchId: string;
  branch: string;
  date: string;
  openingCash: string;
  status: SessionStatus;
  countedCash: string | null;
  expectedCash: string;
  difference: string | null;
  closeNotes: string;
  version: number;
  openedById: string;
  openedBy: string;
  openedAt: string;
  closedBy: string | null;
  closedAt: string | null;
  sales: number;
  cancelled: number;
  cash: string;
  upi: string;
  card: string;
  total: string;
  entryId: string | null;
};

export type SessionCan = { close: boolean; bill: boolean };

export type SessionsResponse = {
  sessions: (Session & { can: SessionCan })[];
  total: number;
  page: number;
  pageSize: number;
  counts: Partial<Record<SessionStatus, number>>;
  branches: BranchRef[];
  openBranches: BranchRef[];
  can: { open: boolean };
};

export type SaleStatus = "posted" | "cancelled";
export type SaleCan = { cancel: boolean; print: boolean };

export type Sale = {
  id: string;
  number: string;
  branchId: string;
  branch: string;
  sessionId: string;
  sessionNo: string;
  sessionOpen: boolean;
  date: string;
  customerName: string;
  customerPhone: string;
  items: number;
  subtotal: string;
  cgst: string;
  sgst: string;
  roundOff: string;
  total: string;
  cash: string;
  upi: string;
  card: string;
  tendered: string;
  change: string;
  paymentRef: string;
  status: SaleStatus;
  printCount: number;
  createdBy: string;
  createdAt: string;
  cancelledBy: string | null;
  cancelledAt: string | null;
  cancelReason: string | null;
};

export type SessionResponse = { session: Session; sales: Sale[]; can: SessionCan };

export type SalesResponse = {
  sales: (Sale & { can: SaleCan })[];
  total: number;
  page: number;
  pageSize: number;
  counts: Partial<Record<SaleStatus, number>>;
  branches: BranchRef[];
  amount: string;
  can: { create: boolean };
};

export type SaleLine = {
  lineNo: number;
  itemId: string;
  code: string;
  name: string;
  hsn: string;
  qty: string;
  unit: string;
  price: string;
  discountPct: string;
  gstRate: string;
  taxable: string;
  cgst: string;
  sgst: string;
  total: string;
};

export type SaleResponse = {
  sale: Sale;
  lines: SaleLine[];
  can: SaleCan;
  company: { name: string; address: string; gstin: string; phone: string; state: string };
  entryId: string | null;
};

export type CounterResponse = { sessions: Session[]; openBranches: BranchRef[]; today: string };

/** An item at the counter: the price includes GST. onHand is null for services. */
export type CounterItem = { id: string; code: string; name: string; hsn: string; unit: string; kind: string; gstRate: string; price: string; onHand: string | null };

export const SALE_STATUS_LABEL: Record<SaleStatus, string> = { posted: "Paid", cancelled: "Cancelled" };
export const SALE_TONE: Record<SaleStatus, "success" | "outline"> = { posted: "success", cancelled: "outline" };

export function usePOS<T>(path: string, opts: { enabled?: boolean; keepPrevious?: boolean } = {}) {
  return useModuleQuery<T>("pos", path, opts);
}

/** Calls a point-of-sale endpoint and, on success, refreshes it, stock and the books. */
export function usePOSCall() {
  const { companyId, branchId } = useCompany();
  const qc = useQueryClient();
  const call = useCallback(
    <T,>(path: string, method: "POST" | "PUT" | "DELETE", body?: unknown) => api<T>(`/c/${companyId}/pos/${path}`, { method, body, branchId }),
    [companyId, branchId],
  );
  const refresh = useCallback(
    () => Promise.all(["pos", "inventory", "finance"].map((m) => qc.invalidateQueries({ queryKey: [m, companyId] }))),
    [qc, companyId],
  );
  return { call, refresh };
}

const N = (n: number) => BigInt(n);

export type LineMath = { total: bigint; taxable: bigint; cgst: bigint; sgst: bigint };

/**
 * The same arithmetic as the server: the line total is quantity × the GST-inclusive price less the
 * discount; the taxable value is total × 100 ÷ (100 + rate); the GST is the rest, split in two with
 * CGST taking the odd paisa. All in paise. Null when an input is not a valid number.
 */
export function lineMath(qty: string, price: string, discountPct: string, gstRate: string): LineMath | null {
  const q = parseFixed(qty, 3), p = parseFixed(price, 2), d = discountPct.trim() === "" ? N(0) : parseFixed(discountPct, 2), r = parseFixed(gstRate, 2);
  if (q === null || p === null || d === null || r === null || q <= N(0) || p < N(0) || d < N(0) || d > N(10000)) return null;
  const gross = mulDiv(q, p, N(1), N(1000));
  const total = gross - mulDiv(gross, d, N(1), N(10000));
  const taxable = mulDiv(total, N(10000), N(1), N(10000) + r);
  const gst = total - taxable;
  const cgst = (gst + N(1)) / N(2);
  return { total, taxable, cgst, sgst: gst - cgst };
}

/** Rounds paise to the nearest rupee, half up, as the bill total is. */
export const roundRupee = (paise: bigint) => ((paise + N(50)) / N(100)) * N(100);

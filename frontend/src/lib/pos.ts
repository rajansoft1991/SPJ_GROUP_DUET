"use client";

import type { UnitQty } from "@/lib/documents";
import { useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { api } from "./api";
import {
  GST_START,
  mulDiv,
  parseFixed,
  useModuleQuery,
  usesGST,
} from "./documents";
import { useCompany } from "@/components/shell/context";
import type { EInvoicePrint } from "./einvoice";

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
  /** Counter returns paid back from the session, and the cash of them, which left the drawer. */
  returns: number;
  refundCash: string;
  refunds: string;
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
export type SaleCan = { cancel: boolean; print: boolean; return: boolean };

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
  /** The buyer's GSTIN, for a business buyer; "" otherwise. */
  customerGstin: string;
  placeOfSupply: string;
  /** Goods sent to another state: IGST in place of CGST and SGST. */
  inter: boolean;
  items: number;
  subtotal: string;
  cgst: string;
  sgst: string;
  igst: string;
  /** What counter returns of the sale have paid back so far. */
  returned: string;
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
  /** DUET-FIX 11: quantity per unit, from the server. */
  quantity?: UnitQty[];
};

export type SessionResponse = {
  session: Session;
  sales: Sale[];
  can: SessionCan;
};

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
  igst: string;
  total: string;
  /** Quantity already taken back on counter returns, and what they paid back for the line. */
  returned: string;
  returnedTotal: string;
};

export type StoreHeader = {
  name: string;
  address: string;
  gstin: string;
  phone: string;
  state: string;
  stateCode: string;
};

export type SaleResponse = {
  sale: Sale;
  lines: SaleLine[];
  can: SaleCan;
  company: StoreHeader;
  entryId: string | null;
  /** The IRN of a B2B counter sale once it is e-invoiced. */
  einvoice: EInvoicePrint | null;
};

/** storeStates gives the GST state of each session's store, by branch id. */
export type CounterResponse = {
  sessions: Session[];
  openBranches: BranchRef[];
  today: string;
  storeStates: Record<string, string>;
};

export type ReturnStatus = "posted" | "cancelled";
export type ReturnCan = { cancel: boolean; print: boolean };

/** Goods of a counter sale taken back, with the money paid back. A credit note for GST. */
export type CounterReturn = {
  id: string;
  number: string;
  branchId: string;
  branch: string;
  sessionId: string;
  sessionNo: string;
  sessionOpen: boolean;
  saleId: string;
  saleNo: string;
  saleDate: string;
  date: string;
  placeOfSupply: string;
  customerGstin: string;
  customerName: string;
  customerPhone: string;
  reason: string;
  items: number;
  subtotal: string;
  cgst: string;
  sgst: string;
  igst: string;
  roundOff: string;
  total: string;
  cash: string;
  upi: string;
  card: string;
  paymentRef: string;
  status: ReturnStatus;
  createdBy: string;
  createdAt: string;
  cancelledBy: string | null;
  cancelledAt: string | null;
  cancelReason: string | null;
  /** DUET-FIX 11: quantity per unit, from the server. */
  quantity?: UnitQty[];
};

export type ReturnLine = {
  lineNo: number;
  saleLineNo: number;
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
  igst: string;
  total: string;
};

export type ReturnsResponse = {
  returns: CounterReturn[];
  total: number;
  page: number;
  pageSize: number;
  counts: Partial<Record<ReturnStatus, number>>;
  amount: string;
  branches: BranchRef[];
};

export type ReturnResponse = {
  return: CounterReturn;
  lines: ReturnLine[];
  can: ReturnCan;
  company: StoreHeader;
  entryId: string | null;
};

export const RETURN_STATUS_LABEL: Record<ReturnStatus, string> = {
  posted: "Paid back",
  cancelled: "Cancelled",
};

/** An item at the counter: the price includes GST. onHand is null for services. */
export type CounterItem = {
  id: string;
  code: string;
  name: string;
  hsn: string;
  unit: string;
  kind: string;
  gstRate: string;
  price: string;
  onHand: string | null;
};

export const SALE_STATUS_LABEL: Record<SaleStatus, string> = {
  posted: "Paid",
  cancelled: "Cancelled",
};
export const SALE_TONE: Record<SaleStatus, "success" | "outline"> = {
  posted: "success",
  cancelled: "outline",
};

export function usePOS<T>(
  path: string,
  opts: { enabled?: boolean; keepPrevious?: boolean } = {},
) {
  return useModuleQuery<T>("pos", path, opts);
}

/** Calls a point-of-sale endpoint and, on success, refreshes it, stock and the books. */
export function usePOSCall() {
  const { companyId, branchId } = useCompany();
  const qc = useQueryClient();
  const call = useCallback(
    <T>(path: string, method: "POST" | "PUT" | "DELETE", body?: unknown) =>
      api<T>(`/c/${companyId}/pos/${path}`, { method, body, branchId }),
    [companyId, branchId],
  );
  const refresh = useCallback(
    () =>
      Promise.all(
        ["pos", "inventory", "finance"].map((m) =>
          qc.invalidateQueries({ queryKey: [m, companyId] }),
        ),
      ),
    [qc, companyId],
  );
  return { call, refresh };
}

const N = (n: number) => BigInt(n);

export type LineMath = {
  total: bigint;
  taxable: bigint;
  cgst: bigint;
  sgst: bigint;
  igst: bigint;
};

/**
 * The same arithmetic as the server: the line total is quantity × the tax-inclusive price less the
 * discount; the taxable value is total × 100 ÷ (100 + rate); the tax is the rest. From 1 July 2017
 * that tax is IGST for goods sent to another state, otherwise split in two with CGST taking the odd
 * paisa. Before that day intra-state tax is VAT, stored in CGST, and inter-state tax is CST, stored
 * in IGST. All in paise. Null when an input is not a valid number.
 */
export function lineMath(
  qty: string,
  price: string,
  discountPct: string,
  gstRate: string,
  inter = false,
  date = GST_START,
): LineMath | null {
  const q = parseFixed(qty, 3),
    p = parseFixed(price, 2),
    d = discountPct.trim() === "" ? N(0) : parseFixed(discountPct, 2),
    r = parseFixed(gstRate, 2);
  if (
    q === null ||
    p === null ||
    d === null ||
    r === null ||
    q <= N(0) ||
    p < N(0) ||
    d < N(0) ||
    d > N(10000)
  )
    return null;
  const gross = mulDiv(q, p, N(1), N(1000));
  const total = gross - mulDiv(gross, d, N(1), N(10000));
  const taxable = mulDiv(total, N(10000), N(1), N(10000) + r);
  const gst = total - taxable;
  if (inter) return { total, taxable, cgst: N(0), sgst: N(0), igst: gst };
  if (!usesGST(date))
    return { total, taxable, cgst: gst, sgst: N(0), igst: N(0) };
  const cgst = (gst + N(1)) / N(2);
  return { total, taxable, cgst, sgst: gst - cgst, igst: N(0) };
}

/**
 * Line amount taken back for a quantity, in paise. Each posted component is allocated on its own,
 * the same way as the server, so a later part cannot make cumulative GST fall.
 */
export function returnShare(
  line: {
    qty: string;
    taxable: string;
    cgst: string;
    sgst: string;
    igst: string;
    total: string;
    returned?: string;
    returnedTotal?: string;
  },
  qty: bigint,
): bigint {
  const sold = parseFixed(line.qty, 3) ?? N(0);
  const back = parseFixed(line.returned || "0", 3) ?? N(0);
  const already = parseFixed(line.returnedTotal || "0", 2) ?? N(0);
  const cum = back + qty;
  const part = (amount: string) => {
    const soldAmt = parseFixed(amount, 2) ?? N(0);
    if (cum === sold || sold <= N(0)) return soldAmt;
    return mulDiv(soldAmt, cum, N(1), sold);
  };
  const taxable = part(line.taxable);
  const cgst = part(line.cgst);
  const sgst = part(line.sgst);
  const igst = part(line.igst);
  const total =
    cum === sold || sold <= N(0)
      ? (parseFixed(line.total, 2) ?? N(0))
      : taxable + cgst + sgst + igst;
  return total - already;
}

/** Adds money strings in paise. A bad amount counts as zero, so a receipt line cannot turn the sum into NaN. */
export function sumMoney(values: string[]) {
  return values.reduce((sum, v) => sum + (parseFixed(v, 2) ?? N(0)), N(0));
}

/** Rounds paise to the nearest rupee, half up, as the bill total is. */
export const roundRupee = (paise: bigint) =>
  ((paise + N(50)) / N(100)) * N(100);

/**
 * Money to pay back for this return, in paise. The same rule as the server: round the cumulative
 * line entitlement of everything returned so far, then subtract refunds already paid. When the
 * whole sale is back, pay back whatever of the sale total is still unpaid. A negative result
 * means the sale was already refunded for more than it cost.
 */
export function refundDue(
  priorLineTotals: bigint,
  thisLineTotals: bigint,
  priorRefunds: bigint,
  saleTotal: bigint,
  whole: boolean,
): bigint {
  if (whole) return saleTotal - priorRefunds;
  return roundRupee(priorLineTotals + thisLineTotals) - priorRefunds;
}

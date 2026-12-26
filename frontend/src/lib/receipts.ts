"use client";

import type { UnitQty } from "@/lib/documents";
import {
  useModuleCall,
  useModuleQuery,
  type Address,
  type DocumentStatus,
  type CallOpts,
  type QueryOpts,
} from "./documents";

export * from "./documents";

// Goods receipts (GRN): goods that came in against an approved purchase order. A receipt puts the
// goods into stock at the order rate; the supplier's bill is made from it later.

export const RECEIPTS_PATH = "receipts";
export const RECEIPT_RESOURCE = "purchase.goods_receipt";

export const receiptHref = (rest = "") =>
  `purchase/receipts${rest ? `/${rest}` : ""}`;

/** How much of an approved receipt approved bills have taken. */
export type Billing = "none" | "part" | "full";

export const BILLING_LABEL: Record<Billing, string> = {
  none: "Not billed",
  part: "Part billed",
  full: "Billed",
};

export type ReceiptTab = "" | DocumentStatus | "unbilled";

export type DocRef = {
  id: string;
  number: string | null;
  date: string;
  status: string;
  total?: string;
};

export type ReceiptRow = {
  id: string;
  number: string | null;
  status: DocumentStatus;
  receiptDate: string;
  order: DocRef;
  supplier: string;
  challanNo: string;
  branch: { id: string; code: string; name: string };
  totalValue: string;
  billing: Billing;
  /** DUET-FIX 11: quantity per unit, from the server. */
  quantity?: UnitQty[];
  /** DUET-FIX 11: who last edited it; null when never edited. */
  updatedBy?: string | null;
  updatedAt?: string | null;
};

export type ReceiptsResponse = {
  items: ReceiptRow[];
  total: number;
  page: number;
  pageSize: number;
  counts: Record<"all" | DocumentStatus | "unbilled", number>;
  unbilledValue: string;
  can: { create: boolean };
};

export type ReceiptSupplier = {
  name: string;
  gstin?: string;
  stateCode?: string;
  state?: string;
  address?: Partial<Address>;
};

export type ReceiptLine = {
  lineNo: number;
  orderLineNo: number;
  itemId: string;
  description: string;
  hsn: string;
  quantity: string;
  unit: string;
  rate: string;
  value: string;
  ordered: string;
  /** On approved bills. */
  billed: string;
  /** On draft bills. */
  onDrafts: string;
  /** Average taxable rate of the approved bills, when billed. */
  billedRate: string | null;
};

export type Receipt = {
  id: string;
  number: string | null;
  status: DocumentStatus;
  branch: { id: string; code?: string; name: string };
  businessType: { id: string; name: string };
  order: DocRef;
  supplierId: string;
  supplier: ReceiptSupplier;
  receiptDate: string;
  challanNo: string;
  challanDate: string;
  vehicleNo: string;
  notes: string;
  lines: ReceiptLine[];
  totalValue: string;
  billing: Billing;
  bills: DocRef[];
  version: number;
  createdBy: string;
  createdAt: string;
  updatedBy: string | null;
  updatedAt: string | null;
  postedBy: string | null;
  postedAt: string | null;
  cancelledBy: string | null;
  cancelledAt: string | null;
  cancelReason: string | null;
  can: {
    edit: boolean;
    delete: boolean;
    approve: boolean;
    cancel: boolean;
    print: boolean;
    bill: boolean;
    openOrder: boolean;
    openBill: boolean;
  };
};

export type ReceiptPrint = {
  receipt: Receipt;
  company: {
    legalName: string;
    gstin: string;
    address: Record<string, string>;
  };
  branch: { name: string; address: Record<string, string> };
};

export type OrderOption = {
  id: string;
  number: string;
  date: string;
  supplier: string;
  branch: string;
  total: string;
};

export type OrderSourceLine = {
  lineNo: number;
  itemId: string;
  description: string;
  hsn: string;
  unit: string;
  ordered: string;
  received: string;
  left: string;
  /** The order rate after discount, per unit. */
  rate: string;
};

export type OrderSource = {
  id: string;
  number: string;
  date: string;
  branch: string;
  /** The order's branch: the receipt is made, approved and checked there. */
  branchId: string;
  supplier: ReceiptSupplier;
  lines: OrderSourceLine[];
  today: string;
};

/** Reads a receipt endpoint: path is under /purchase/receipts, like "123" or "?status=draft". */
export function useReceipts<T>(path: string, opts: QueryOpts = {}) {
  return useModuleQuery<T>(
    "purchase",
    !path
      ? RECEIPTS_PATH
      : path.startsWith("?")
        ? RECEIPTS_PATH + path
        : `${RECEIPTS_PATH}/${path}`,
    opts,
  );
}

export function useReceiptsCall(opts: CallOpts = {}) {
  const { call, refresh } = useModuleCall("purchase", opts);
  return {
    call: <T>(
      path: string,
      method: "POST" | "PUT" | "DELETE",
      body?: unknown,
      headers?: Record<string, string>,
    ) =>
      call<T>(
        path ? `${RECEIPTS_PATH}/${path}` : RECEIPTS_PATH,
        method,
        body,
        headers,
      ),
    refresh,
  };
}

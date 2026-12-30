"use client";

import type { TaxRule } from "./tax-rules";

import type { UnitQty } from "@/lib/documents";
import type { BusinessTypeOption } from "./form-context";
import { formatFixed, parseFixed, useModuleCall, useModuleQuery, type Address, type DocumentStatus, type PaymentStatus, type Settlement, type State, type CallOpts, type QueryOpts } from "./documents";

export * from "./documents";

// ---------- Types of the /c/{companyId}/purchase API ----------

export type Supplier = {
  id: string;
  code: string;
  name: string;
  gstin: string;
  /** Permanent account number; the middle of the GSTIN for a registered supplier. */
  pan: string;
  stateCode: string;
  state: string;
  address: Address;
  email: string;
  phone: string;
  creditDays: number;
  isActive: boolean;
  createdAt: string;
  updatedAt: string | null;
  createdBy: string;
  updatedBy: string | null;
  bills: number;
  purchased: string;
};

export type SuppliersResponse = { items: Supplier[]; total: number; page: number; pageSize: number; canCreate: boolean; canEdit: boolean; canImport?: boolean };

export type BillStatus = DocumentStatus;

export type BillRow = {
  id: string;
  number: string | null;
  status: BillStatus;
  billDate: string;
  dueDate: string;
  supplier: string;
  gstin: string;
  supplierInvoiceNo: string;
  supplierInvoiceDate: string;
  branch: { id: string; code: string; name: string };
  reverseCharge: boolean;
  subtotal: string;
  tax: string;
  total: string;
  createdBy: string;
  /** Still owed: total less what payments settle. */
  balance: string;
  paymentStatus: PaymentStatus;
  /** DUET-FIX 11: quantity per unit, from the server. */
  quantity?: UnitQty[];
  /** DUET-FIX 11: who last edited it; null when never edited. */
  updatedBy?: string | null;
  updatedAt?: string | null;
};

export type BillsResponse = {
  items: BillRow[];
  total: number;
  page: number;
  pageSize: number;
  counts: Record<"all" | BillStatus, number>;
  postedValue: string;
  /** Still owed on the approved bills that match the filters. */
  outstanding: string;
  today: string;
  can: { create: boolean; download: boolean; import?: boolean };
};

export type SupplierSnapshot = {
  id: string;
  code: string;
  name: string;
  gstin: string;
  stateCode: string;
  state: string;
  address: Address;
  email: string;
  phone: string;
};

export type BillLine = {
  itemId: string | null;
  description: string;
  hsn: string;
  quantity: string;
  unit: string;
  rate: string;
  discountPct: string;
  taxable: string;
  gstRate: string;
  cgst: string;
  sgst: string;
  igst: string;
  total: string;
  /** Set on a line billed from a goods receipt: its line on the receipt. */
  receiptLineNo?: number;
  /** Duet D2.4: the approved manufacturer and pack picked for the line. */
  manufacturerId?: string | null;
  packId?: string | null;
};

export type Bill = {
  id: string;
  number: string | null;
  status: BillStatus;
  branch: { id: string; code: string; name: string };
  businessType: { id: string; name: string };
  /** Made from another document: keeps that document's type of business. */
  linked: boolean;
  billDate: string;
  supplierId: string;
  supplier: SupplierSnapshot;
  supplierInvoiceNo: string;
  supplierInvoiceDate: string;
  dueDate: string;
  placeOfSupply: string;
  placeOfSupplyName: string;
  supplyType: "intra" | "inter";
  reverseCharge: boolean;
  reference: string;
  notes: string;
  supplierIrn: string;
  supplierIrnDate: string;
  supplierEwbNo: string;
  supplierEwbDate: string;
  lines: BillLine[];
  /** The goods receipt the bill was made from, if any. */
  receipt: { id: string; number: string | null; date: string } | null;
  subtotal: string;
  cgst: string;
  sgst: string;
  igst: string;
  roundOff: string;
  total: string;
  amountPaid: string;
  /** Taken off by approved credit (debit) notes. */
  amountCredited: string;
  balance: string;
  paymentStatus: PaymentStatus;
  /** Approved payments that settle it; empty for a user who cannot see payments. */
  payments: Settlement[];
  printCount: number;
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
  can: { edit: boolean; delete: boolean; approve: boolean; cancel: boolean; print: boolean; pay: boolean; note: boolean };
};

export type BillPrint = {
  bill: Bill;
  company: { legalName: string; gstin: string; address: Record<string, string> };
  branch: { name: string; address: Record<string, string>; stateCode: string; state: string };
};

export type BranchOption = { id: string; code: string; name: string; stateCode: string; canCreate: boolean; canEdit: boolean; types: string[] };
export type BillOptions = {
  branches: BranchOption[];
  businessTypes: BusinessTypeOption[];
  /** The operational scope rule is switched on at the server (OPERATIONAL_SCOPE=enforce). */
  enforced: boolean;
  states: State[];
  gstRates: string[];
  taxRules?: TaxRule[];
  today: string;
};

export type ItemOption = { id: string; code: string; name: string; hsn: string; unit: string; rate: string; gstRate: string };

export type ImportedBill = {
  key: string;
  row: number;
  branch: string;
  supplier: string;
  supplierInvoiceNo: string;
  billDate: string;
  lines: number;
  taxable: string;
  tax: string;
  total: string;
  reverseCharge: boolean;
  id?: string;
};

// ---------- Data hooks ----------

/** Reads a purchase endpoint of the current company, in the working branch. */
export function usePurchase<T>(path: string, opts: QueryOpts = {}) {
  return useModuleQuery<T>("purchase", path, opts);
}

/** Calls a purchase endpoint and, on success, refreshes every purchase query of the company. */
export function usePurchaseCall(opts: CallOpts = {}) {
  return useModuleCall("purchase", opts);
}

/** Sum of the GST heads of a bill or line, in exact paise, as "1234.50". */
export function gstTotal(b: Pick<BillLine, "cgst" | "sgst" | "igst">) {
  const p = (v: string) => parseFixed(v.replace("-", ""), 2) ?? BigInt(0);
  return formatFixed(p(b.cgst) + p(b.sgst) + p(b.igst), 2);
}

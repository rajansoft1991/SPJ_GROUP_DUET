"use client";

import type { TaxRule } from "./tax-rules";

import type { UnitQty } from "@/lib/documents";
import type { BusinessTypeOption } from "./form-context";
import type { EInvoicePrint } from "./einvoice";
import type { EWayBillPrint } from "./ewaybill";
import { useModuleCall, useModuleQuery, type Address, type DocumentStatus, type PaymentStatus, type Settlement, type State, type CallOpts, type QueryOpts } from "./documents";

export * from "./documents";

// ---------- Types of the /c/{companyId}/sales API ----------

export type Customer = {
  id: string;
  code: string;
  name: string;
  gstin: string;
  stateCode: string;
  state: string;
  address: Address;
  email: string;
  phone: string;
  creditDays: number;
  creditLimit: string;
  creditBlocked: boolean;
  isActive: boolean;
  createdAt: string;
  updatedAt: string | null;
  createdBy: string;
  updatedBy: string | null;
  invoices: number;
  billed: string;
};

export type CustomersResponse = { items: Customer[]; total: number; page: number; pageSize: number; canCreate: boolean; canEdit: boolean; canImport?: boolean };

export type InvoiceStatus = DocumentStatus;

export type InvoiceRow = {
  id: string;
  number: string | null;
  status: InvoiceStatus;
  invoiceDate: string;
  dueDate: string;
  customer: string;
  gstin: string;
  branch: { id: string; code: string; name: string };
  subtotal: string;
  tax: string;
  total: string;
  createdBy: string;
  /** Still owed: total less what receipts settle. */
  balance: string;
  paymentStatus: PaymentStatus;
  /** DUET-FIX 11: quantity per unit, from the server. */
  quantity?: UnitQty[];
  /** DUET-FIX 11: who last edited it; null when never edited. */
  updatedBy?: string | null;
  updatedAt?: string | null;
};

export type InvoicesResponse = {
  items: InvoiceRow[];
  total: number;
  page: number;
  pageSize: number;
  counts: Record<"all" | InvoiceStatus, number>;
  postedValue: string;
  /** Still owed on the approved invoices that match the filters. */
  outstanding: string;
  can: { create: boolean; download: boolean; import: boolean };
};

export type InvoiceEmail = { to: string[]; cc: string[]; sentBy: string; sentAt: string };

/** One invoice found in an import file. */
export type ImportedInvoice = {
  key: string;
  row: number;
  branch: string;
  customer: string;
  invoiceDate: string;
  lines: number;
  taxable: string;
  tax: string;
  total: string;
  id?: string;
};

/** What the import endpoint answers: ok false lists the mistakes, row by row; nothing is saved then. */
export type ImportResult = {
  ok: boolean;
  committed: boolean;
  errors: { row: number; column?: string; message: string }[];
  invoices: ImportedInvoice[];
};

export type CustomerSnapshot = {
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

export type InvoiceLine = {
  itemId: string | null;
  description: string;
  hsn: string;
  quantity: string;
  unit: string;
  altUnit?: string;
  altFactor?: string;
  rate: string;
  discountPct: string;
  taxable: string;
  gstRate: string;
  cgst: string;
  sgst: string;
  igst: string;
  total: string;
  challanLineNo?: number | null;
  godownId?: string | null;
  manufacturerId?: string | null;
  packId?: string | null;
};

export type Invoice = {
  id: string;
  number: string | null;
  status: InvoiceStatus;
  branch: { id: string; code: string; name: string };
  businessType: { id: string; name: string };
  /** Made from another document: keeps that document's type of business. */
  linked: boolean;
  customerId: string;
  customer: CustomerSnapshot;
  invoiceDate: string;
  dueDate: string;
  placeOfSupply: string;
  placeOfSupplyName: string;
  /** Duet D2.5: the delivery challan this invoice bills, if any. */
  challanId?: string | null;
  supplyType: "intra" | "inter";
  reference: string;
  notes: string;
  lines: InvoiceLine[];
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
  /** Approved receipts that settle it; empty for a user who cannot see receipts. */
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
  /** Times the approved invoice was sent by email from the server, newest first. */
  emails: InvoiceEmail[];
  can: { edit: boolean; delete: boolean; approve: boolean; cancel: boolean; print: boolean; email: boolean; receive: boolean; note: boolean };
};

export type PrintResponse = {
  invoice: Invoice;
  company: { legalName: string; gstin: string; address: Record<string, string>; currency: string };
  branch: { name: string; address: Record<string, string>; stateCode: string; state: string };
  einvoice?: EInvoicePrint | null;
  ewaybill?: EWayBillPrint | null;
};

export type BranchOption = { id: string; code: string; name: string; stateCode: string; canCreate: boolean; canEdit: boolean; types: string[] };
export type InvoiceOptions = {
  branches: BranchOption[];
  businessTypes: BusinessTypeOption[];
  /** The operational scope rule is switched on at the server (OPERATIONAL_SCOPE=enforce). */
  enforced: boolean;
  states: State[];
  gstRates: string[];
  taxRules?: TaxRule[];
  today: string;
};

export type ItemOption = { id: string; code: string; name: string; hsn: string; unit: string; rate: string; gstRate: string; altUnit?: string; altFactor?: string; kind?: "goods" | "service" };

// ---------- Data hooks ----------

/** Reads a sales endpoint of the current company, in the working branch. */
export function useSales<T>(path: string, opts: QueryOpts = {}) {
  return useModuleQuery<T>("sales", path, opts);
}

/** Calls a sales endpoint and, on success, refreshes every sales query of the company. */
export function useSalesCall(opts: CallOpts = {}) {
  return useModuleCall("sales", opts);
}

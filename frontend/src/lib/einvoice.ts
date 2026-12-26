// E-invoicing: the IRN the GST portal gives a B2B invoice, credit note or counter sale. The server builds the
// portal's JSON, checks it, reports it and keeps the IRN and signed QR it gets back.

export type EInvoiceMode = "sandbox" | "live";
export type EInvoiceKind = "invoice" | "credit-note" | "pos-sale";
export type EInvoiceDocType =
  | "sales.invoice"
  | "sales.credit_note"
  | "pos.sale";
export type EInvoiceStatus = "generated" | "failed" | "cancelled";

export interface EInvoiceSettings {
  enabled: boolean;
  appliesFrom: string | null;
  mode: EInvoiceMode;
  provider: string;
  apiUrl: string;
  clientId: string;
  username: string;
}

export interface EInvoiceSecret {
  name: string;
  set: boolean;
}

export interface EInvoiceProblem {
  field: string;
  message: string;
}

export interface EInvoiceRecord {
  id: string;
  status: EInvoiceStatus;
  mode: EInvoiceMode;
  irn: string | null;
  ackNo: string | null;
  ackAt: string | null;
  signedQr: string | null;
  error: string | null;
  cancelReason: string | null;
  cancelRemark: string | null;
  cancelledAt: string | null;
  cancelledBy: string | null;
  createdBy: string;
  createdAt: string;
}

export interface EInvoiceView {
  docType: EInvoiceDocType;
  docId: string;
  number: string;
  docStatus: string;
  applicable: boolean;
  reason?: string;
  problems: EInvoiceProblem[];
  payload: unknown;
  record: EInvoiceRecord | null;
  mode: EInvoiceMode;
  cancelBy: string | null;
  can: { generate: boolean; cancel: boolean };
}

/** What a print carries once the document has an IRN. */
export interface EInvoicePrint {
  irn: string;
  ackNo: string;
  ackAt: string;
  signedQr: string;
  sandbox: boolean;
}

export type EInvoiceListStatus = "" | "pending" | EInvoiceStatus;

export interface EInvoiceRow {
  docType: EInvoiceDocType;
  docId: string;
  number: string;
  date: string;
  branch: string;
  customer: string;
  gstin: string;
  total: string;
  status: "pending" | EInvoiceStatus;
  irn: string | null;
  ackNo: string | null;
  ackAt: string | null;
  mode: EInvoiceMode | null;
  error: string | null;
}

export interface EInvoicesResponse {
  settings: {
    enabled: boolean;
    mode: EInvoiceMode;
    appliesFrom: string | null;
  };
  items: EInvoiceRow[];
  counts: Record<string, number>;
  page: number;
  pageSize: number;
  total: number;
}

/** The portal's cancellation reasons, by its codes. */
export const CANCEL_REASONS: Record<string, string> = {
  "1": "Duplicate",
  "2": "Data entry mistake",
  "3": "Order cancelled",
  "4": "Other",
};

export const MODE_LABEL: Record<EInvoiceMode, string> = {
  sandbox: "Sandbox (test)",
  live: "Live (GST portal)",
};

export const kindOf = (docType: EInvoiceDocType): EInvoiceKind =>
  docType === "sales.invoice"
    ? "invoice"
    : docType === "pos.sale"
      ? "pos-sale"
      : "credit-note";

/** What each kind of document is called on screen. */
export const KIND_LABEL: Record<EInvoiceKind, string> = {
  invoice: "Invoice",
  "credit-note": "Credit note",
  "pos-sale": "Counter sale",
};

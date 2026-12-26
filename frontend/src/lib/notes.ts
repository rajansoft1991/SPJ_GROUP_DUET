"use client";

import type { UnitQty } from "@/lib/documents";
import type { EInvoicePrint } from "./einvoice";
import {
  useModuleCall,
  useModuleQuery,
  type Address,
  type DocumentStatus,
  type CallOpts,
  type QueryOpts,
} from "./documents";

export * from "./documents";

// Credit notes (against sales invoices) and debit notes (against purchase bills) share one set of
// screens; NoteKind holds what differs.

export type NoteKindKey = "credit_note" | "debit_note";

export type NoteKind = {
  key: NoteKindKey;
  module: "sales" | "purchase";
  path: string;
  resource: string;
  title: string;
  singular: string;
  noun: string;
  description: string;
  party: "Customer" | "Supplier";
  partyHeading: string;
  /** The document a note is made against. */
  doc: { noun: string; title: string; href: (id: string) => string };
};

export const NOTE_KINDS: Record<NoteKindKey, NoteKind> = {
  credit_note: {
    key: "credit_note",
    module: "sales",
    path: "credit-notes",
    resource: "sales.credit_note",
    title: "Credit notes",
    singular: "Credit note",
    noun: "credit note",
    description:
      "Goods returned by customers, or a lower price agreed after the invoice. Each note reduces what the customer owes on one invoice.",
    party: "Customer",
    partyHeading: "Credit to",
    doc: {
      noun: "invoice",
      title: "Sales invoice",
      href: (id) => `sales/invoices/${id}`,
    },
  },
  debit_note: {
    key: "debit_note",
    module: "purchase",
    path: "debit-notes",
    resource: "purchase.debit_note",
    title: "Debit notes",
    singular: "Debit note",
    noun: "debit note",
    description:
      "Goods sent back to suppliers, or a lower price agreed after the bill. Each note reduces what you owe on one purchase bill.",
    party: "Supplier",
    partyHeading: "Debit to",
    doc: {
      noun: "bill",
      title: "Purchase bill",
      href: (id) => `purchase/bills/${id}`,
    },
  },
};

export const noteHref = (k: NoteKind, rest = "") =>
  `${k.module}/${k.path}${rest ? `/${rest}` : ""}`;

export type NoteReason = "return" | "price" | "other";

export type DocRef = {
  id: string;
  number: string | null;
  date: string;
  status: string;
  total: string;
};

export type NoteRow = {
  id: string;
  number: string | null;
  status: DocumentStatus;
  noteDate: string;
  document: DocRef;
  party: string;
  gstin: string;
  branch: { id: string; code: string; name: string };
  reason: NoteReason;
  subtotal: string;
  tax: string;
  total: string;
  /** DUET-FIX 11: quantity per unit, from the server. */
  quantity?: UnitQty[];
  /** DUET-FIX 11: who last edited it; null when never edited. */
  updatedBy?: string | null;
  updatedAt?: string | null;
};

export type NotesResponse = {
  items: NoteRow[];
  total: number;
  page: number;
  pageSize: number;
  counts: Record<"all" | DocumentStatus, number>;
  postedValue: string;
  reasons: Record<NoteReason, string>;
  can: { create: boolean; download: boolean };
};

export type NoteParty = {
  name: string;
  gstin?: string;
  stateCode?: string;
  state?: string;
  address?: Partial<Address>;
};

export type NoteLine = {
  docLineNo: number;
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
};

export type Note = {
  id: string;
  kind: NoteKindKey;
  number: string | null;
  status: DocumentStatus;
  branch: { id: string; code?: string; name: string };
  businessType: { id: string; name: string };
  document: DocRef;
  partyId: string;
  party: NoteParty;
  noteDate: string;
  placeOfSupply: string;
  placeOfSupplyName: string;
  supplyType: "intra" | "inter";
  reverseCharge: boolean;
  reason: NoteReason;
  reasonLabel: string;
  notes: string;
  lines: NoteLine[];
  subtotal: string;
  cgst: string;
  sgst: string;
  igst: string;
  roundOff: string;
  total: string;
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
    openDocument: boolean;
  };
};

export type NotePrint = {
  note: Note;
  company: {
    legalName: string;
    gstin: string;
    address: Record<string, string>;
  };
  branch: {
    name: string;
    address: Record<string, string>;
    stateCode: string;
    state: string;
  };
  einvoice?: EInvoicePrint | null;
};

export type DocOption = {
  id: string;
  number: string;
  date: string;
  party: string;
  branch: string;
  total: string;
};

export type SourceLine = {
  lineNo: number;
  itemId: string | null;
  description: string;
  hsn: string;
  unit: string;
  quantity: string;
  rate: string;
  discountPct: string;
  gstRate: string;
  taxable: string;
  returnLeft: string;
  creditLeft: string;
};

export type NoteSource = {
  id: string;
  number: string | null;
  date: string;
  branch: string;
  /** The source document's branch: the note is made, approved and checked there. */
  branchId: string;
  party: NoteParty;
  placeOfSupply: string;
  placeOfSupplyName: string;
  supplyType: "intra" | "inter";
  reverseCharge: boolean;
  lines: SourceLine[];
  reasons: Record<NoteReason, string>;
  today: string;
};

/** Reads a note endpoint: path is under the kind, like "123" or "documents/abc". */
export function useNotes<T>(k: NoteKind, path: string, opts: QueryOpts = {}) {
  return useModuleQuery<T>(
    k.module,
    !path ? k.path : path.startsWith("?") ? k.path + path : `${k.path}/${path}`,
    opts,
  );
}

export function useNotesCall(k: NoteKind, opts: CallOpts = {}) {
  const { call, refresh } = useModuleCall(k.module, opts);
  return {
    call: <T>(
      path: string,
      method: "POST" | "PUT" | "DELETE",
      body?: unknown,
      headers?: Record<string, string>,
    ) => call<T>(path ? `${k.path}/${path}` : k.path, method, body, headers),
    refresh,
  };
}

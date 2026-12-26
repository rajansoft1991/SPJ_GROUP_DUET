"use client";

import type { UnitQty } from "@/lib/documents";
import type { BusinessTypeOption } from "./form-context";
import {
  useModuleCall,
  useModuleQuery,
  type Address,
  type DocumentStatus,
  type State,
  type CallOpts,
  type QueryOpts,
} from "./documents";

export * from "./documents";

// Quotations, sales orders and purchase orders share one set of screens; OrderKind holds what differs.

export type OrderKindKey = "quotation" | "sales_order" | "purchase_order";

export type OrderKind = {
  key: OrderKindKey;
  module: "sales" | "purchase";
  /** Path under the module, in the API and in the address. */
  path: string;
  resource: string;
  title: string;
  singular: string;
  /** Lower case, for sentences. */
  noun: string;
  description: string;
  party: "Customer" | "Supplier";
  partyHeading: string;
  untilLabel: string;
  untilShort: string;
  /** What an approved order is turned into. */
  next: { noun: string; button: string; href: (id: string) => string };
};

export const ORDER_KINDS: Record<OrderKindKey, OrderKind> = {
  quotation: {
    key: "quotation",
    module: "sales",
    path: "quotations",
    resource: "sales.quotation",
    title: "Quotations",
    singular: "Quotation",
    noun: "quotation",
    description:
      "Price offers to customers. Once the customer agrees, turn an approved quotation into a sales order.",
    party: "Customer",
    partyHeading: "Quote to",
    untilLabel: "Valid until",
    untilShort: "Valid till",
    next: {
      noun: "sales order",
      button: "Make sales order",
      href: (id) => `sales/orders/${id}`,
    },
  },
  sales_order: {
    key: "sales_order",
    module: "sales",
    path: "orders",
    resource: "sales.order",
    title: "Sales orders",
    singular: "Sales order",
    noun: "sales order",
    description:
      "Orders confirmed by customers. When the goods go out, turn an approved order into a sales invoice.",
    party: "Customer",
    partyHeading: "Order from",
    untilLabel: "Delivery by",
    untilShort: "Deliver by",
    next: {
      noun: "sales invoice",
      button: "Make invoice",
      href: (id) => `sales/invoices/${id}`,
    },
  },
  purchase_order: {
    key: "purchase_order",
    module: "purchase",
    path: "orders",
    resource: "purchase.order",
    title: "Purchase orders",
    singular: "Purchase order",
    noun: "purchase order",
    description:
      "Orders placed with suppliers. When the supplier's invoice arrives, turn an approved order into a purchase bill.",
    party: "Supplier",
    partyHeading: "Order to",
    untilLabel: "Expected by",
    untilShort: "Expected",
    next: {
      noun: "purchase bill",
      button: "Make bill",
      href: (id) => `purchase/bills/${id}`,
    },
  },
};

/** Where a page of this kind lives, relative to the company: sales/quotations/123/edit. */
export const orderHref = (k: OrderKind, rest = "") =>
  `${k.module}/${k.path}${rest ? `/${rest}` : ""}`;

export type OrderTab = "" | DocumentStatus | "open" | "converted";

export type OrderRow = {
  id: string;
  number: string | null;
  status: DocumentStatus;
  converted: boolean;
  orderDate: string;
  untilDate: string;
  party: string;
  gstin: string;
  branch: { id: string; code: string; name: string };
  subtotal: string;
  tax: string;
  total: string;
  createdBy: string;
  /** DUET-FIX 11: quantity per unit, from the server. */
  quantity?: UnitQty[];
  /** DUET-FIX 11: who last edited it; null when never edited. */
  updatedBy?: string | null;
  updatedAt?: string | null;
};

export type OrdersResponse = {
  items: OrderRow[];
  total: number;
  page: number;
  pageSize: number;
  counts: Record<"all" | DocumentStatus | "open" | "converted", number>;
  /** Value of the approved orders not yet turned into the next document. */
  openValue: string;
  can: { create: boolean; download: boolean };
};

export type Party = {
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
};

export type OrderLine = {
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

export type DocLink = {
  type:
    | "quotation"
    | "sales_order"
    | "sales_invoice"
    | "purchase_bill"
    | "goods_receipt";
  id: string;
  number: string | null;
  status: string;
};

export type Order = {
  id: string;
  kind: OrderKindKey;
  number: string | null;
  status: DocumentStatus;
  branch: { id: string; code: string; name: string };
  businessType: { id: string; name: string };
  partyId: string;
  party: Omit<Party, "creditDays">;
  orderDate: string;
  untilDate: string;
  placeOfSupply: string;
  placeOfSupplyName: string;
  supplyType: "intra" | "inter";
  reverseCharge: boolean;
  reference: string;
  notes: string;
  lines: OrderLine[];
  subtotal: string;
  cgst: string;
  sgst: string;
  igst: string;
  roundOff: string;
  total: string;
  source: DocLink | null;
  convertedTo: DocLink | null;
  /** Goods receipts against a purchase order. */
  receipts?: DocLink[];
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
    convert: boolean;
    receive?: boolean;
  };
};

export type OrderPrint = {
  order: Order;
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
};

export type OrderOptions = {
  branches: {
    id: string;
    code: string;
    name: string;
    stateCode: string;
    canCreate: boolean;
    canEdit: boolean;
    types: string[];
  }[];
  businessTypes: BusinessTypeOption[];
  /** The operational scope rule is switched on at the server (OPERATIONAL_SCOPE=enforce). */
  enforced: boolean;
  states: State[];
  gstRates: string[];
  today: string;
};

export type ItemOption = {
  id: string;
  code: string;
  name: string;
  hsn: string;
  unit: string;
  rate: string;
  gstRate: string;
};

/** Reads an order endpoint: path is under the kind, like "123" or "options". */
export function useOrders<T>(k: OrderKind, path: string, opts: QueryOpts = {}) {
  return useModuleQuery<T>(
    k.module,
    !path ? k.path : path.startsWith("?") ? k.path + path : `${k.path}/${path}`,
    opts,
  );
}

export function useOrdersCall(k: OrderKind, opts: CallOpts = {}) {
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

/** The address of a linked document, relative to the company. */
export function linkHref(l: DocLink) {
  switch (l.type) {
    case "quotation":
      return `sales/quotations/${l.id}`;
    case "sales_order":
      return `sales/orders/${l.id}`;
    case "sales_invoice":
      return `sales/invoices/${l.id}`;
    case "goods_receipt":
      return `purchase/receipts/${l.id}`;
    default:
      return `purchase/bills/${l.id}`;
  }
}

export const LINK_NOUN: Record<DocLink["type"], string> = {
  quotation: "quotation",
  sales_order: "sales order",
  sales_invoice: "sales invoice",
  purchase_bill: "purchase bill",
  goods_receipt: "goods receipt",
};

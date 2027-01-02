"use client";

import type { UnitQty } from "@/lib/documents";
import { formatAmount, useModuleCall, useModuleQuery, type DocumentStatus, type State, type CallOpts, type QueryOpts } from "./documents";
import type { EWayBillPrint } from "./ewaybill";

export * from "./documents";

// ---------- Types of the /c/{companyId}/inventory API ----------

export type ItemKind = "goods" | "service";

/** A group product a new item can be made from (PM-02). */
export type GroupProductChoice = {
  id: string;
  code: string;
  name: string;
  kind: ItemKind;
  hsn: string;
  gstRate: string;
  unit: string;
};

export type Item = {
  id: string;
  code: string;
  name: string;
  kind: ItemKind;
  hsn: string;
  unit: string;
  /** Alternate unit, or empty when the item has none. */
  altUnit: string;
  /** 1 alternate unit equals this many of the item unit. Empty when there is no alternate unit. */
  altFactor: string;
  salePrice: string;
  purchasePrice: string;
  gstRate: string;
  reorderLevel: string;
  /** Branch id to reorder level, where a branch overrides the item's level (0: not watched there). */
  branchLevels: Record<string, string>;
  isActive: boolean;
  /** Stock over the branches the user may see (or the working branch); null for services. */
  onHand: string | null;
  low: boolean;
  /** Has stock movements: kind and unit are fixed. */
  moved: boolean;
  /** The group product this item is linked to; its name, kind, HSN, GST rate and unit are then set in Product Master. */
  product: { id: string; code: string; name: string } | null;
  createdAt: string;
  updatedAt: string | null;
  createdBy: string;
  updatedBy: string | null;
};

export type Unit = { code: string; name: string };

export type ItemsResponse = {
  items: Item[];
  total: number;
  page: number;
  pageSize: number;
  lowCount: number;
  /** Name of the working branch the stock column counts, or null for every branch the user may see. */
  stockAt: string | null;
  units: Unit[];
  gstRates: string[];
  can: { create: boolean; edit: boolean; download: boolean; import?: boolean; cost?: boolean };
};

export type StockBranch = { id: string; code: string; name: string; stateCode: string };

export type StockRow = {
  id: string;
  code: string;
  name: string;
  unit: string;
  reorderLevel: string;
  purchasePrice: string;
  /** Value ÷ quantity on hand, whatever the costing method; null when nothing is on hand. */
  averageCost: string | null;
  /** On hand by branch id; a branch without movements is missing. */
  byBranch: Record<string, string>;
  total: string;
  value: string;
  low: boolean;
  /** Branches where it is at or below the reorder level that applies there. */
  lowAt: string[];
  negative: boolean;
  /** What approved transfers are bringing to these branches and they have not received. */
  inTransit?: string;
};

export type StockFilter = "" | "instock" | "low" | "negative";

export type StockResponse = {
  branches: StockBranch[];
  items: StockRow[];
  total: number;
  page: number;
  pageSize: number;
  counts: Record<StockFilter, number>;
  value: string;
  today: string;
  /** weighted_average or fifo, set by the admin under Company settings. */
  costingMethod: string;
  can: { download: boolean; cost?: boolean };
};

/** One receipt still in stock under FIFO costing; the first is the next to leave. */
export type CostLayer = { branchId: string; branch: string; seq: number; received: string; qty: string; value: string; rate: string };
export type CostLayersResponse = { costingMethod: string; layers: CostLayer[] };

export type DocType =
  | "sales.invoice"
  | "purchase.bill"
  | "inventory.stock_adjustment"
  | "inventory.stock_transfer"
  | "sales.credit_note"
  | "purchase.debit_note"
  | "purchase.goods_receipt"
  | "manufacturing.production_order"
  | "pos.sale"
  | "pos.return";

export type Move = {
  id: string;
  date: string;
  docType: DocType;
  docId: string;
  docNo: string;
  branch: { id: string; code: string; name: string };
  item: { id: string; code: string; name: string; unit: string };
  narration: string;
  /** Zero for a change of value only, such as a bill priced differently from its goods receipt. */
  qty: string;
  /** Cost per unit. */
  rate: string;
  /** At cost: positive in, negative out. */
  value: string;
  /** Running balance, when the ledger is for one item. */
  balance: string | null;
  reversal: boolean;
};

export type LedgerResponse = {
  branches: StockBranch[];
  items: Move[];
  total: number;
  page: number;
  pageSize: number;
  summary: {
    item: { id: string; code: string; name: string; unit: string };
    kind: ItemKind;
    reorderLevel: string;
    purchasePrice: string;
    opening: string;
    closing: string;
    closingValue: string;
    in: string;
    out: string;
  } | null;
  docTypes: Record<DocType, string>;
  can: { download: boolean; cost?: boolean };
};

export type LedgerItemOption = { id: string; code: string; name: string; unit: string; isActive: boolean };

// ---------- Stock adjustments and transfers ----------

export type StockDocKind = "adjustment" | "transfer";

export const DOC_KIND: Record<
  StockDocKind,
  { path: string; resource: string; title: string; noun: string; voucher: string; empty: string }
> = {
  adjustment: {
    path: "inventory/adjustments",
    resource: "inventory.stock_adjustment",
    title: "Stock adjustments",
    noun: "adjustment",
    voucher: "Stock adjustment voucher",
    empty: "Record opening stock, count differences, damage or loss.",
  },
  transfer: {
    path: "inventory/transfers",
    resource: "inventory.stock_transfer",
    title: "Stock transfers",
    noun: "transfer",
    voucher: "Delivery challan",
    empty: "Send goods from one branch to another in the same state.",
  },
};

export type Reason = "opening" | "count" | "damage" | "expiry" | "loss" | "other";
export type ReasonOption = { value: Reason; label: string };

type BranchRef = { id: string; code: string; name: string };

export type StockDocRow = {
  id: string;
  number: string | null;
  status: DocumentStatus;
  date: string;
  branch: BranchRef;
  toBranch: BranchRef | null;
  reason: Reason | null;
  reasonLabel: string;
  reference: string;
  lines: number;
  value: string;
  createdBy: string;
  /** Transfers: approved, and the receiving branch has not received the goods yet. */
  inTransit: boolean;
  /** DUET-FIX 11: quantity per unit, from the server. */
  quantity?: UnitQty[];
  /** DUET-FIX 11: who last edited it; null when never edited. */
  updatedBy?: string | null;
  updatedAt?: string | null;
};

export type StockDocsResponse = {
  items: StockDocRow[];
  total: number;
  page: number;
  pageSize: number;
  counts: Record<"all" | DocumentStatus, number> & { in_transit?: number };
  reasons: ReasonOption[];
  today: string;
  can: { create: boolean; cost?: boolean };
};

export type StockDocLine = {
  itemId: string;
  code: string;
  name: string;
  hsn: string;
  unit: string;
  quantity: string;
  rate: string;
  value: string;
  /** Transfers to another state, once approved: the item's GST rate and the integrated tax on the line. */
  gstRate: string | null;
  igst: string;
  note: string;
  /** Drafts: stock at the (sending) branch now. */
  onHand: string | null;
  /** Duet D2.4: the approved manufacturer and pack picked for the line. */
  manufacturerId?: string | null;
  packId?: string | null;
};

export type StockDoc = {
  id: string;
  kind: StockDocKind;
  number: string | null;
  status: DocumentStatus;
  branch: BranchRef;
  toBranch: BranchRef | null;
  date: string;
  reason: Reason | null;
  reasonLabel: string;
  reference: string;
  notes: string;
  lines: StockDocLine[];
  value: string;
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
  /** Transfers: approved, and the receiving branch has not received the goods yet. */
  inTransit: boolean;
  receivedDate: string | null;
  receivedBy: string | null;
  receivedAt: string | null;
  receiptNote: string | null;
  /** Transfers: "inter" is a tax invoice to a branch in another state, with integrated tax. */
  supplyType: "intra" | "inter";
  igst: string;
  /** Value plus integrated tax. */
  total: string;
  fromGstin: string;
  toGstin: string;
  can: { edit: boolean; delete: boolean; approve: boolean; cancel: boolean; print: boolean; receive: boolean; cost?: boolean };
};

type PrintBranch = { name: string; address: Record<string, string>; stateCode: string; state: string };

export type StockDocPrint = {
  doc: StockDoc;
  company: { legalName: string; gstin: string; address: Record<string, string> };
  branch: PrintBranch;
  toBranch: PrintBranch | null;
  ewaybill?: EWayBillPrint | null;
};

export type DocBranchOption = { id: string; code: string; name: string; stateCode: string; hasGstin: boolean; canCreate: boolean; canEdit: boolean };

export type StockDocOptions = {
  branches: DocBranchOption[];
  toBranches?: DocBranchOption[];
  reasons?: ReasonOption[];
  states: State[];
  today: string;
};

export type DocItemOption = { id: string; code: string; name: string; hsn: string; unit: string; rate: string; onHand: string };

// ---------- Data hooks ----------

/** Reads an inventory endpoint of the current company, in the working branch. */
export function useInventory<T>(path: string, opts: QueryOpts = {}) {
  return useModuleQuery<T>("inventory", path, opts);
}

/** Calls an inventory endpoint and, on success, refreshes every inventory query of the company. */
export function useInventoryCall(opts: CallOpts = {}) {
  return useModuleCall("inventory", opts);
}

// ---------- Quantities ----------

/** Reads a quantity that may carry a sign, "-2.5" → -2500n, or null when it is not one. */
export function parseSignedQty(s: string): bigint | null {
  const t = s.trim();
  const neg = t.startsWith("-");
  const body = t.replace(/^[+-]/, "");
  if (/^[+-]/.test(body)) return null;
  const v = parseQty(body);
  return v === null ? null : neg ? -v : v;
}

/** Reads a quantity in thousandths of its unit. */
export function parseQty(s: string): bigint | null {
  const t = s.replaceAll(",", "").trim();
  if (t === "" || t === ".") return null;
  const [whole0, frac = "", extra] = t.split(".");
  if (extra !== undefined || frac.length > 3) return null;
  const whole = whole0 === "" ? "0" : whole0;
  if (whole.length > 13 || !/^\d+$/.test(whole) || !/^\d*$/.test(frac)) return null;
  return BigInt(whole + frac.padEnd(3, "0"));
}

/** "1250.500" → "1,250.5": Indian digit grouping, without trailing zeros. */
export function formatQty(value: string | null | undefined) {
  if (value === null || value === undefined || value === "") return "—";
  let s = value;
  const neg = s.startsWith("-");
  if (neg) s = s.slice(1);
  const [whole, frac = ""] = s.split(".");
  const last3 = whole.slice(-3);
  const rest = whole.slice(0, -3).replace(/\B(?=(\d{2})+(?!\d))/g, ",");
  const f = frac.replace(/0+$/, "");
  const out = `${rest ? `${rest},` : ""}${last3}${f ? `.${f}` : ""}`;
  return neg && out !== "0" ? `-${out}` : out;
}

/** Thousandths as decimal text: 2500n → "2.500". */
export function qtyText(v: bigint) {
  const neg = v < BigInt(0);
  const s = (neg ? -v : v).toString().padStart(4, "0");
  return `${neg ? "-" : ""}${s.slice(0, -3)}.${s.slice(-3)}`;
}

/** Whether a quantity text is below zero. */
export const isNegative = (q: string | null | undefined) => !!q && q.startsWith("-") && /[1-9]/.test(q);

/** An amount in rupees with its sign in front: "-960.00" → "-₹960.00". */
export function rupees(v: string | bigint) {
  const s = formatAmount(v);
  return s.startsWith("-") ? `-₹${s.slice(1)}` : `₹${s}`;
}

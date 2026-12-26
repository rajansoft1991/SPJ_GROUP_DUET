"use client";

import {
  formatAmount,
  useModuleCall,
  useModuleQuery,
  type DocumentStatus,
  type CallOpts,
  type QueryOpts,
} from "./documents";

export * from "./documents";

// ---------- Types of the /c/{companyId}/finance and /reports/finance API ----------

export type Nature = "asset" | "liability" | "equity" | "income" | "expense";
export type PartyType = "customer" | "supplier";

export type AccountGroup = { code: string; name: string; nature: Nature };

type BranchRef = { id: string; code: string; name: string };
type Ref = { id: string; code?: string; name: string };

export type Account = {
  id: string;
  code: string;
  name: string;
  group: string;
  groupName: string;
  nature: Nature;
  /** Set on the accounts postings use: their group is fixed and they cannot be closed. */
  systemKey: string | null;
  partyType?: PartyType;
  active: boolean;
  description: string;
  debit: string;
  credit: string;
  /** Debits less credits. */
  balance: string;
  moved: boolean;
  ownerBranchId?: string | null;
};

export type AccountsResponse = {
  accounts: Account[];
  groups: AccountGroup[];
  branches: BranchRef[];
  branch: string | null;
  asOf: string;
  today: string;
  can: { create: boolean; edit: boolean; download: boolean; ledger: boolean };
};

export type Source =
  | "manual"
  | "contra"
  | "refund"
  | "sales.invoice"
  | "purchase.bill"
  | "inventory.stock_adjustment"
  | "inventory.stock_transfer"
  | "inventory.stock_transfer_receipt"
  | "finance.payment"
  | "finance.closing"
  | "sales.credit_note"
  | "purchase.debit_note"
  | "purchase.goods_receipt"
  | "payroll.run"
  | "manufacturing.production_order"
  | "pos.sale"
  | "pos.return"
  | "pos.session"
  | "finance.allocation";

export const SOURCE_LABEL: Record<Source, string> = {
  manual: "Journal voucher",
  contra: "Contra",
  refund: "Refund",
  "sales.invoice": "Sales invoice",
  "purchase.bill": "Purchase bill",
  "inventory.stock_adjustment": "Stock adjustment",
  "inventory.stock_transfer": "Stock transfer",
  "inventory.stock_transfer_receipt": "Stock transfer received",
  "finance.payment": "Payment or receipt",
  "finance.closing": "Year-end closing",
  "sales.credit_note": "Credit note",
  "purchase.debit_note": "Debit note",
  "purchase.goods_receipt": "Goods receipt",
  "payroll.run": "Payroll run",
  "manufacturing.production_order": "Production order",
  "pos.sale": "Counter sale",
  "pos.return": "Counter return",
  "pos.session": "Cash session",
  "finance.allocation": "Expense allocation",
};

/** Where the document that posted an entry opens. */
export const SOURCE_PATH: Record<
  Exclude<Source, "manual" | "contra" | "refund">,
  (id: string) => string
> = {
  "sales.invoice": (id) => `sales/invoices/${id}`,
  "purchase.bill": (id) => `purchase/bills/${id}`,
  "inventory.stock_adjustment": (id) => `inventory/adjustments/${id}`,
  "inventory.stock_transfer": (id) => `inventory/transfers/${id}`,
  "inventory.stock_transfer_receipt": (id) => `inventory/transfers/${id}`,
  "finance.payment": (id) => `finance/payments/${id}`,
  "finance.closing": () => "finance/closing",
  "sales.credit_note": (id) => `sales/credit-notes/${id}`,
  "purchase.debit_note": (id) => `purchase/debit-notes/${id}`,
  "purchase.goods_receipt": (id) => `purchase/receipts/${id}`,
  "payroll.run": (id) => `payroll/runs/${id}`,
  "manufacturing.production_order": (id) => `manufacturing/production/${id}`,
  "pos.sale": (id) => `pos/sales/${id}`,
  "pos.return": (id) => `pos/returns/${id}`,
  "pos.session": (id) => `pos/sessions/${id}`,
  "finance.allocation": () => "finance/journals",
};

export type LedgerRow = {
  date: string;
  entryId: string;
  number: string | null;
  source: Source;
  sourceId: string | null;
  narration: string;
  note: string;
  party: Ref | null;
  branch: BranchRef;
  debit: string;
  credit: string;
  balance: string;
  reversal: boolean;
  status: DocumentStatus;
};

export type AccountLedgerResponse = {
  ledger: {
    account: Account;
    from: string;
    to: string;
    party: Ref | null;
    opening: string;
    debit: string;
    credit: string;
    closing: string;
    rows: LedgerRow[];
    truncated: boolean;
  };
  branches: BranchRef[];
  branch: string | null;
  today: string;
  can: { download: boolean; journal: boolean };
};

export type Party = {
  id: string;
  code: string;
  name: string;
  gstin: string;
  active: boolean;
};

export type JournalRow = {
  id: string;
  number: string | null;
  status: DocumentStatus;
  date: string;
  source: Source;
  sourceId: string | null;
  branch: BranchRef;
  toBranch: BranchRef | null;
  narration: string;
  reference: string;
  total: string;
  reversal: boolean;
  createdBy: string;
  /** DUET-FIX 11: who last edited it; null when never edited. */
  updatedBy?: string | null;
  updatedAt?: string | null;
};

export type JournalsResponse = {
  items: JournalRow[];
  total: number;
  page: number;
  pageSize: number;
  counts: Record<"all" | DocumentStatus, number>;
  sources: { value: Source; label: string }[];
  branches: BranchRef[];
  today: string;
  can: { create: boolean; download: boolean; import: boolean };
};

/** DAYBOOK-01: GET /finance/day-book. Every voucher posted over a period, day by day. */
export type DayBookEntry = {
  id: string;
  number: string;
  source: string;
  type: string;
  sourceId: string | null;
  status: "posted" | "cancelled";
  reversal: boolean;
  branch: BranchRef;
  party: string;
  narration: string;
  debit: string;
  credit: string;
};

export type DayBookOrder = {
  id: string;
  date: string;
  number: string;
  kind: "quotation" | "sales_order" | "purchase_order";
  type: string;
  party: string;
  branch: BranchRef;
  total: string;
};

export type DayBook = {
  from: string;
  to: string;
  days: {
    date: string;
    debit: string;
    credit: string;
    entries: DayBookEntry[];
  }[];
  entries: number;
  debit: string;
  credit: string;
  limited: boolean;
  limit: number;
  hideCancelled: boolean;
  nonAccounting: boolean;
  orders?: DayBookOrder[];
  orderKinds?: DayBookOrder["kind"][];
  /** More documents that post nothing than ordersLimit: only the first are listed (DUET-FIX 08). */
  ordersLimited?: boolean;
  ordersLimit?: number;
};

export type DayBookResponse = {
  report: DayBook;
  branches: BranchRef[];
  today: string;
  can: { download: boolean };
};

export type JournalLine = {
  lineNo: number;
  account: Ref & { code: string };
  systemKey: string | null;
  partyType?: PartyType;
  party: Ref | null;
  branch: BranchRef;
  debit: string;
  credit: string;
  narration: string;
};

/**
 * JV is a journal voucher; CT a contra, which moves money only between cash and bank accounts; RF a
 * refund, money paid back to a customer or received back from a supplier.
 */
export type VoucherType = "JV" | "CT" | "RF";

export type Journal = {
  id: string;
  source: Source;
  voucherType: VoucherType;
  sourceLabel: string;
  sourceId: string | null;
  number: string | null;
  status: DocumentStatus;
  branch: BranchRef;
  toBranch: BranchRef | null;
  companyCommon?: boolean;
  date: string;
  narration: string;
  reference: string;
  total: string;
  lines: JournalLine[];
  /** Of the lines the user can see. */
  debit: string;
  credit: string;
  /** A user limited to one branch sees only that end of a transfer between branches. */
  partial: boolean;
  reversalOf: Ref | null;
  reversedBy: Ref | null;
  /** The advance a refund pays back: a receipt or payment (DUET-FIX 03). */
  refundOf?: Ref | null;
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
  can: {
    edit: boolean;
    delete: boolean;
    approve: boolean;
    cancel: boolean;
    print: boolean;
    ledger: boolean;
    source: boolean;
  };
};

export type JournalPrint = {
  entry: Journal;
  company: {
    legalName: string;
    gstin: string;
    address: Record<string, string>;
  };
};

export type AccountOption = {
  id: string;
  code: string;
  name: string;
  group: string;
  groupName: string;
  nature: Nature;
  partyType?: PartyType;
  /** False for Stock in hand, which only stock documents move. */
  postable: boolean;
};

export type JournalOptions = {
  branches: {
    id: string;
    code: string;
    name: string;
    canCreate: boolean;
    canEdit: boolean;
  }[];
  accounts: AccountOption[];
  today: string;
  headOffice: { id: string; code: string; name: string } | null;
  companyWide: boolean;
};

// ---------- Payments and receipts ----------

export type PaymentKind = "receipt" | "payment";
export type PaymentMode = "transfer" | "upi" | "cheque" | "cash" | "card";

export const KIND_LABEL: Record<PaymentKind, string> = {
  receipt: "Receipt",
  payment: "Payment",
};

export type PaymentRow = {
  id: string;
  kind: PaymentKind;
  number: string | null;
  status: DocumentStatus;
  date: string;
  branch: BranchRef;
  party: Ref;
  account: string;
  mode: PaymentMode;
  modeLabel: string;
  instrumentNo: string;
  amount: string;
  allocated: string;
  unallocated: string;
  /** DUET-FIX 11: who last edited it; null when never edited. */
  updatedBy?: string | null;
  updatedAt?: string | null;
};

export type PaymentsResponse = {
  items: PaymentRow[];
  total: number;
  page: number;
  pageSize: number;
  counts: Record<"all" | DocumentStatus, number>;
  /** Approved amounts matching the filters. */
  totals: { receipts: string; payments: string };
  branches: BranchRef[];
  today: string;
  can: { create: boolean; download: boolean };
};

export type Allocation = {
  docId: string;
  number: string;
  date: string;
  dueDate: string;
  /** A bill's supplier invoice number. */
  partyRef: string;
  total: string;
  paid: string;
  outstanding: string;
  amount: string;
  status: DocumentStatus;
};

export type Payment = {
  id: string;
  kind: PaymentKind;
  number: string | null;
  status: DocumentStatus;
  branch: BranchRef;
  party: Ref;
  partyType: PartyType;
  account: BranchRef;
  date: string;
  amount: string;
  mode: PaymentMode;
  modeLabel: string;
  instrumentNo: string;
  instrumentDate: string;
  reference: string;
  narration: string;
  /** Tax deducted at source on a payment to a supplier; "" when none. */
  tdsSection: string;
  tdsLabel: string;
  tdsRate: string;
  tdsBase: string;
  tdsAmount: string;
  /** What went through the cash or bank account: the amount less TDS. */
  netPaid: string;
  partyPan: string;
  allocations: Allocation[];
  allocated: string;
  unallocated: string;
  /** Paid back by approved refund vouchers (DUET-FIX 03). */
  refunded?: string;
  refunds?: {
    id: string;
    number: string;
    date: string;
    status: DocumentStatus;
    amount: string;
  }[];
  entryId: string | null;
  reversalId: string | null;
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
  /** The day the cancellation took effect, when its reversal posts; empty for one reversed on its own date. */
  cancelDate: string;
  bounced: boolean;
  can: {
    edit: boolean;
    delete: boolean;
    approve: boolean;
    cancel: boolean;
    allocate: boolean;
    print: boolean;
    journal: boolean;
  };
};

export type PaymentOptions = {
  branches: {
    id: string;
    code: string;
    name: string;
    canCreate: boolean;
    canEdit: boolean;
  }[];
  accounts: {
    id: string;
    code: string;
    name: string;
    cash: boolean;
    ownerBranchId?: string | null;
  }[];
  modes: { value: PaymentMode; label: string }[];
  today: string;
  tdsSections: TDSSection[];
};

export type TDSSection = {
  code: string;
  label: string;
  reference: string;
  rate: string;
  threshold: string;
};

/** Tax at a rate in hundredths of a percent on a base in paise, rounded to the rupee. */
export function tdsOn(base: bigint, rate: bigint) {
  const p = (base * rate) / BigInt(10000);
  return ((p + BigInt(50)) / BigInt(100)) * BigInt(100);
}

export type TDSRow = {
  paymentId: string;
  number: string;
  date: string;
  branch: string;
  supplier: string;
  pan: string;
  section: string;
  label: string;
  base: string;
  rate: string;
  tds: string;
  paid: string;
};

export type TDSResponse = {
  from: string;
  to: string;
  rows: TDSRow[];
  totals: {
    section: string;
    label: string;
    payments: number;
    base: string;
    tds: string;
    noPan: number;
  }[];
  total: string;
  sections: TDSSection[];
  can: { download: boolean };
};

export type OpenDocument = {
  id: string;
  number: string;
  date: string;
  dueDate: string;
  partyRef: string;
  total: string;
  paid: string;
  /** Still owed, leaving out what the payment being edited settles. */
  outstanding: string;
  /** What the payment being edited settles on it. */
  allocated: string;
};

export type OpenDocuments = {
  items: OpenDocument[];
  /** What the customer owes (a receipt) or what is owed to the supplier (a payment) at the branch; negative: an advance. */
  balance: string;
};

export type PaymentPrint = {
  payment: Payment;
  company: {
    legalName: string;
    gstin: string;
    address: Record<string, string>;
  };
  party: { gstin: string; address: Record<string, string>; state: string };
  branchAddress: Record<string, string>;
};

// ---------- Statements ----------

export type StatementAccount = {
  id: string;
  code: string;
  name: string;
  debit?: string;
  credit?: string;
  amount?: string;
};

export type StatementGroup = {
  code: string;
  name: string;
  nature: Nature;
  debit?: string;
  credit?: string;
  total?: string;
  accounts: StatementAccount[];
};

export type TrialBalance = {
  asOf: string;
  groups: StatementGroup[];
  debit: string;
  credit: string;
  balanced: boolean;
};

export type ProfitLoss = {
  from: string;
  to: string;
  revenue: StatementGroup[];
  costOfSales: StatementGroup[];
  grossProfit: string;
  otherIncome: StatementGroup[];
  expenses: StatementGroup[];
  netProfit: string;
  totalIncome: string;
  totalCosts: string;
};

export type BalanceSheet = {
  asOf: string;
  assets: StatementGroup[];
  equity: StatementGroup[];
  liabilities: StatementGroup[];
  profitToDate: string;
  totalAssets: string;
  totalEquity: string;
  totalLiabilities: string;
  totalEquityAndLiabilities: string;
  balanced: boolean;
};

export type StatementResponse<T> = {
  statement: T;
  branches: BranchRef[];
  branch: string | null;
  today: string;
  can: { download: boolean; print: boolean; ledger: boolean };
};

// ---------- Data hooks ----------

/** Reads a finance endpoint of the current company, in the working branch. */
export function useFinance<T>(path: string, opts: QueryOpts = {}) {
  return useModuleQuery<T>("finance", path, opts);
}

/** Calls a finance endpoint and, on success, refreshes every finance query of the company. */
export function useFinanceCall(opts: CallOpts = {}) {
  return useModuleCall("finance", opts);
}

/** Reads a financial statement: /reports/finance/{path}. */
export function useStatement<T>(path: string) {
  return useModuleQuery<StatementResponse<T>>("reports", `finance/${path}`, {
    keepPrevious: true,
  });
}

// ---------- Money ----------

const isNeg = (v: string) => v.startsWith("-") && /[1-9]/.test(v);

/** A signed balance (debits less credits) as "12,500.00 Dr" or "3,000.00 Cr"; "0.00" for nil. */
export function drCr(balance: string) {
  if (!/[1-9]/.test(balance)) return "0.00";
  return isNeg(balance)
    ? `${formatAmount(balance.slice(1))} Cr`
    : `${formatAmount(balance)} Dr`;
}

/** Whether a balance sits on the side its nature normally has: assets and expenses debit, the rest credit. */
export function usualSide(nature: Nature, balance: string) {
  if (!/[1-9]/.test(balance)) return true;
  const debit = !isNeg(balance);
  return nature === "asset" || nature === "expense" ? debit : !debit;
}

/** "-845.00" → "-₹845.00". */
export function rupees(v: string | bigint) {
  const s = formatAmount(v);
  return s.startsWith("-") ? `-₹${s.slice(1)}` : `₹${s}`;
}

/** Blank for a zero amount, so a debit/credit table shows only the side used. */
export const amountOrBlank = (v: string | undefined) =>
  v && /[1-9]/.test(v) ? formatAmount(v) : "";

export const NATURE_LABEL: Record<Nature, string> = {
  asset: "Assets",
  liability: "Liabilities",
  equity: "Capital",
  income: "Income",
  expense: "Expenses",
};

// ---------- Bank reconciliation ----------

export type BankLine = {
  entryId: string;
  lineNo: number;
  date: string;
  number: string | null;
  source: Source;
  sourceId: string | null;
  narration: string;
  party: string;
  /** Cheque number or UTR of a receipt or payment. */
  instrument: string;
  branch: string;
  /** Into the account: a receipt. */
  debit: string;
  /** Out of the account: a payment. */
  credit: string;
  clearedOn: string | null;
  reversal: boolean;
  cancelled: boolean;
};

export type BankSummary = {
  bookBalance: string;
  unclearedReceipts: string;
  unclearedPayments: string;
  /** What the statement should show: books less receipts not yet shown plus payments not yet shown. */
  bankBalance: string;
  unclearedReceiptsCount: number;
  unclearedPaymentsCount: number;
};

export type Reconciliation = {
  id: string;
  statementDate: string;
  statementBalance: string;
  bookBalance: string;
  unclearedReceipts: string;
  unclearedPayments: string;
  difference: string;
  createdBy: string;
  createdAt: string;
};

export type BankResponse = {
  accounts: { id: string; code: string; name: string }[];
  account: { id: string; code: string; name: string } | null;
  asOf: string;
  from: string;
  show: "uncleared" | "cleared";
  today: string;
  summary: BankSummary;
  lines: BankLine[];
  truncated: boolean;
  history: Reconciliation[];
  can: {
    clear: boolean;
    save: boolean;
    download: boolean;
    journal: boolean;
    import: boolean;
  };
};

export type StatementMatch = {
  entryId: string;
  lineNo: number;
  date: string;
  number: string;
  narration: string;
  party: string;
  instrument: string;
  byReference: boolean;
};

export type StatementRow = {
  row: number;
  date: string;
  description: string;
  reference: string;
  withdrawal: string;
  deposit: string;
  match: StatementMatch | null;
  reason?: string;
};

export type StatementImportResult = {
  ok: boolean;
  committed: boolean;
  errors: { row: number; column?: string; message: string }[];
  rows: StatementRow[];
  matched?: number;
  unmatched?: number;
};

// ---------- Year-end closing ----------

export type FiscalYearRow = {
  fiscalYear: string;
  label: string;
  start: string;
  end: string;
  status: "open" | "closed";
  closingId: string | null;
  profit: string | null;
  closedBy: string | null;
  closedAt: string | null;
  entries: number;
};

export type ClosingResponse = {
  years: FiscalYearRow[];
  /** The last day of the latest closed year: nothing on or before it can be posted. */
  lockedThrough: string | null;
  /** The year that can be closed now, with the profit the closing would move; null when none has ended. */
  next: {
    fiscalYear: string;
    label: string;
    start: string;
    end: string;
    profit: string;
  } | null;
  latestClosed: string | null;
  drafts: {
    kind: string;
    label: string;
    count: number;
    path: string;
    filter: string;
  }[];
  branches: { branch: string; profit: string }[];
  history: {
    id: string;
    fiscalYear: string;
    label: string;
    profit: string;
    closedBy: string;
    closedAt: string;
    reopenedBy: string | null;
    reopenedAt: string | null;
    reopenReason: string | null;
  }[];
  today: string;
  can: { close: boolean; reopen: boolean; statements: boolean };
};

// ---------- GST returns ----------

export type GSTAmounts = {
  taxable: string;
  igst: string;
  cgst: string;
  sgst: string;
  cess: string;
};
export type GSTInvoice = {
  gstin?: string;
  name?: string;
  number: string;
  date: string;
  value: string;
  pos: string;
  posName: string;
  /** Exports: WPAY with tax paid, WOPAY under a bond or LUT. */
  type?: "WPAY" | "WOPAY";
  rows: ({ rate: string } & GSTAmounts)[];
};
/** A credit note in GSTR-1 table 9B, with the invoice it reduces. */
export type GSTNote = GSTInvoice & {
  noteType: "C" | "D";
  origNumber: string;
  origDate: string;
  urType?: "B2CL" | "EXPWP" | "EXPWOP";
};

export type GSTR3BRow = { key: string; label: string } & GSTAmounts;

export type GSTResponse = {
  month: string;
  from: string;
  to: string;
  state: string;
  /** The company's GSTIN when it is registered in this state; "" when none is on record. */
  gstin: string;
  branches: string[];
  /** DUET-FIX 07: one entry per GST registration (state and GSTIN); historical when only documents carry it. */
  states: {
    code: string;
    name: string;
    gstin: string;
    branches: string[];
    historical?: boolean;
  }[];
  /** Documents of the month with no known registration: listed, counted nowhere, and they hold the final return. */
  exceptions?: {
    kind: string;
    number: string;
    date: string;
    branch: string;
    reason: string;
  }[];
  /** True when the CSV and JSON may be downloaded as the final return. */
  final?: boolean;
  gstr1: {
    b2b: GSTInvoice[];
    b2cl: GSTInvoice[];
    b2cs: ({
      pos: string;
      posName: string;
      inter: boolean;
      rate: string;
    } & GSTAmounts)[];
    exports: GSTInvoice[];
    cdnr: GSTNote[];
    cdnur: GSTNote[];
    nil: {
      description: string;
      nilRated: string;
      exempted: string;
      nonGst: string;
    }[];
    hsn: Record<
      "b2b" | "b2c",
      ({
        hsn: string;
        unit: string;
        rate: string;
        quantity: string;
        value: string;
      } & GSTAmounts)[]
    >;
    docs: {
      nature: string;
      series: string;
      from: string;
      to: string;
      total: number;
      cancelled: number;
      net: number;
    }[];
    summary: Record<
      "b2b" | "b2cl" | "b2cs" | "exports" | "nil" | "cdnr" | "cdnur",
      { count: number } & GSTAmounts
    >;
  };
  gstr3b: {
    outward: GSTR3BRow[];
    interStateUnregistered: {
      pos: string;
      posName: string;
      taxable: string;
      igst: string;
    }[];
    itc: GSTR3BRow[];
    itcReversed: GSTR3BRow[];
    netItc: GSTAmounts;
    inwardExempt: { label: string; inter: string; intra: string }[];
    payment: {
      head: string;
      payable: string;
      byIgst: string;
      byCgst: string;
      bySgst: string;
      cash: string;
      rcm: string;
      cashTotal: string;
    }[];
    /** Credit left in the electronic credit ledger from earlier months, the state's opening credit included. */
    broughtForward: GSTAmounts;
    creditLeft: GSTAmounts;
    cashTotal: string;
  };
  due: { gstr1: string; gstr3b: string };
  today: string;
  /** Credit in the state's electronic credit ledger when its returns started here, at the start of month. */
  openingCredit: {
    month: string;
    igst: string;
    cgst: string;
    sgst: string;
    updatedBy: string;
    updatedAt: string;
  } | null;
  can: { download: boolean; editOpening: boolean };
};

export function useGST(query: string) {
  return useModuleQuery<GSTResponse>("reports", `gst?${query}`, {
    keepPrevious: true,
  });
}

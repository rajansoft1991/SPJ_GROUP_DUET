import { useModuleQuery } from "./documents";

type BranchRef = { id: string; code: string; name: string };

export type SummaryKind = "sales" | "purchase";

export type SummaryRow = {
  key: string;
  code: string;
  name: string;
  unit?: string;
  quantity?: string;
  documents: number;
  /** Credit or debit notes in the row; their amounts are already taken off. */
  notes: number;
  taxable: string;
  tax: string;
  total: string;
};

export type Summary = {
  from: string;
  to: string;
  groupBy: string;
  groupLabel: string;
  groupings: string[];
  rows: SummaryRow[];
  documents: number;
  notes: number;
  /** What the notes took off, with GST: a positive amount. */
  notesTotal: string;
  noteLabel: string;
  taxable: string;
  tax: string;
  total: string;
};

export type SummaryResponse = {
  report: Summary;
  branches: BranchRef[];
  branch: string | null;
  today: string;
  can: { download: boolean; print: boolean; documents: boolean };
};

export type MovementRow = {
  itemId: string;
  code: string;
  name: string;
  unit: string;
  price: string;
  opening: string;
  inward: string;
  outward: string;
  closing: string;
  value: string;
};

export type MovementReport = {
  from: string;
  to: string;
  rows: MovementRow[];
  value: string;
};

export type AgeingRow = {
  itemId: string;
  code: string;
  name: string;
  unit: string;
  price: string;
  quantity: string;
  value: string;
  bands: { quantity: string; value: string }[];
};

export type AgeingReport = {
  asOf: string;
  labels: string[];
  rows: AgeingRow[];
  bands: string[];
  value: string;
};

export type InventoryView = "movement" | "ageing";

export type InventoryResponse<T> = {
  view: InventoryView;
  report: T;
  branches: BranchRef[];
  branch: string | null;
  today: string;
  can: { download: boolean; print: boolean; ledger: boolean };
};

/** Reads a report of the current company, in the working branch, keeping the last answer while filters change. */
export function useReport<T>(path: string) {
  return useModuleQuery<T>("reports", path, { keepPrevious: true });
}

/** Receivable or payable ageing (COMMON-05): open bills by overdue days, counted from the due date. */
export type DueSide = "receivable" | "payable";

export type DueBucket = { label: string; from: number; to: number | null };

export type DueRow = {
  partyId: string;
  code: string;
  name: string;
  bills: number;
  notDue: string;
  /** One amount per bucket. */
  amounts: string[];
  /** Open on bills: not due plus every bucket. */
  total: string;
  /** Received or paid but not set against a bill. */
  advance: string;
};

export type DueBill = {
  id: string;
  number: string;
  date: string;
  dueDate: string;
  amount: string;
  settled: string;
  balance: string;
  /** Overdue days; zero or fewer is not due. */
  days: number;
  /** Index into buckets, or -1 when not due. */
  bucket: number;
};

export type DueReport = {
  side: DueSide;
  asOf: string;
  partyLabel: string;
  buckets: DueBucket[];
  defaultBuckets: boolean;
  rows: DueRow[];
  totals: DueRow;
  bills?: DueBill[];
  billsLimit?: number;
};

export type DueResponse = {
  report: DueReport;
  branches: BranchRef[];
  branch: string | null;
  today: string;
  can: { download: boolean; print: boolean; documents: boolean };
};

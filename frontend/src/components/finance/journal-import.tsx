"use client";

import { formatAmount } from "@/lib/finance";
import { ImportButton, type ImportSpec } from "@/components/documents/import-dialog";
import { formatDate } from "./shared";

type ImportedVoucher = { row: number; voucher: string; date: string; branch: string; narration: string; lines: number; total: string; id?: string };

const spec: ImportSpec<ImportedVoucher> = {
  module: "finance",
  path: "journals/import",
  listKey: "vouchers",
  title: "Import journal vouchers",
  description:
    "One row per line. Rows with the same voucher number make one voucher, checked as the voucher form checks it: debits must equal credits, Trade receivables and payables lines name the customer or supplier by code.",
  hint: "Name accounts by their code in the chart. Date, branch and narration come from each voucher's first row.",
  noun: ["voucher", "vouchers"],
  savedAs: "Nothing is saved yet. Import them to save them as drafts, to be approved as usual.",
  columns: [
    { title: "Voucher", cell: (v) => v.voucher },
    { title: "Date", cell: (v) => (v.date ? formatDate(v.date) : "") },
    { title: "Branch", cell: (v) => v.branch },
    { title: "Narration", cell: (v) => v.narration },
    { title: "Lines", right: true, cell: (v) => v.lines },
    { title: "Amount", right: true, cell: (v) => (v.total ? formatAmount(v.total) : "") },
  ],
};

/** Imports journal vouchers from a CSV file as drafts. */
export function JournalImportButton() {
  return <ImportButton spec={spec} />;
}

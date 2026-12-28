"use client";

import { formatAmount, type ImportedInvoice } from "@/lib/sales";
import { ImportButton as DocumentImport, type ImportSpec } from "@/components/documents/import-dialog";
import { formatDate } from "./shared";

const spec: ImportSpec<ImportedInvoice> = {
  module: "sales",
  path: "invoices/import",
  listKey: "invoices",
  title: "Import sales invoices",
  description: "Vertical: one row per invoice line. Horizontal: one row per invoice, with Item code 1, Quantity 1 and later lines. Both use the same check and save invoices as drafts.",
  hint: "Item code fills the description, HSN, unit, rate and GST from the item; a blank due date uses the customer's credit days.",
  noun: ["invoice", "invoices"],
  columns: [
    { title: "Key", cell: (i) => i.key },
    { title: "Customer", cell: (i) => i.customer },
    { title: "Branch", cell: (i) => i.branch },
    { title: "Date", cell: (i) => formatDate(i.invoiceDate) },
    { title: "Lines", right: true, cell: (i) => i.lines },
    { title: "Total", right: true, cell: (i) => `₹${formatAmount(i.total)}` },
  ],
};

/** Imports sales invoices from a CSV file as drafts. */
export function ImportButton() {
  return <DocumentImport spec={spec} />;
}

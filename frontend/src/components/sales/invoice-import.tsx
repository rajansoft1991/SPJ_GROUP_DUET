"use client";

import { formatAmount, type ImportedInvoice } from "@/lib/sales";
import { ImportButton as DocumentImport, type ImportSpec } from "@/components/documents/import-dialog";
import { formatDate } from "./shared";

const spec: ImportSpec<ImportedInvoice> = {
  module: "sales",
  path: "invoices/import",
  listKey: "invoices",
  title: "Import sales invoices",
  description: "One row per invoice line. Rows with the same invoice key make one invoice. Invoices are saved as drafts, to approve as usual.",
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

"use client";

import { formatAmount, type ImportedBill } from "@/lib/purchase";
import { ImportButton as DocumentImport, type ImportSpec } from "@/components/documents/import-dialog";
import { formatDate } from "./shared";

const spec: ImportSpec<ImportedBill> = {
  module: "purchase",
  path: "bills/import",
  listKey: "bills",
  title: "Import purchase bills",
  description:
    "Vertical: one row per bill line. Horizontal: one row per bill, with Item code 1, Quantity 1 and later lines. Both use the same check and save bills as drafts; a supplier invoice already booked is refused.",
  hint: "Item code fills the description, HSN, unit, rate and GST from the item. A blank bill date uses the invoice date, and a blank due date the supplier's credit days. Reverse charge is Y or N.",
  noun: ["bill", "bills"],
  columns: [
    { title: "Key", cell: (b) => b.key },
    { title: "Supplier", cell: (b) => b.supplier },
    { title: "Invoice no.", cell: (b) => b.supplierInvoiceNo + (b.reverseCharge ? " (RCM)" : "") },
    { title: "Branch", cell: (b) => b.branch },
    { title: "Bill date", cell: (b) => formatDate(b.billDate) },
    { title: "Lines", right: true, cell: (b) => b.lines },
    { title: "Total", right: true, cell: (b) => `₹${formatAmount(b.total)}` },
  ],
};

/** Imports purchase bills from a CSV file as drafts. */
export function ImportButton() {
  return <DocumentImport spec={spec} />;
}

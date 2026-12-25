"use client";

import type { ImportedParty } from "@/lib/documents";
import { ImportButton as DocumentImport, type ImportSpec } from "@/components/documents/import-dialog";

const spec: ImportSpec<ImportedParty> = {
  module: "purchase",
  path: "suppliers/import",
  listKey: "suppliers",
  title: "Import suppliers",
  description:
    "One row per supplier, checked as the supplier form checks it. A code or GSTIN that a supplier already has is refused. A retry of the same import does not add the rows twice.",
  hint: "A blank code gets the next free S0001-style code. State may be a name or GST code, or blank when the GSTIN is given.",
  noun: ["supplier", "suppliers"],
  savedAs: "Nothing is saved yet. Import them to add them.",
  done: (n) => `${n} supplier${n === 1 ? "" : "s"} added.`,
  columns: [
    { title: "Row", cell: (p) => p.row },
    { title: "Code", cell: (p) => p.code },
    { title: "Name", cell: (p) => p.name },
    { title: "GSTIN", cell: (p) => p.gstin || "Unregistered" },
    { title: "State", cell: (p) => p.state },
    { title: "Credit days", right: true, cell: (p) => p.creditDays },
  ],
};

/** Imports suppliers from a CSV file. */
export function SupplierImportButton() {
  return <DocumentImport spec={spec} />;
}

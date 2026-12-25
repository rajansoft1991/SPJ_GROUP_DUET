"use client";

import type { ImportedParty } from "@/lib/documents";
import { ImportButton as DocumentImport, type ImportSpec } from "@/components/documents/import-dialog";

const spec: ImportSpec<ImportedParty> = {
  module: "sales",
  path: "customers/import",
  listKey: "customers",
  title: "Import customers",
  description:
    "One row per customer, checked as the customer form checks it. A code or GSTIN that a customer already has is refused. A retry of the same import does not add the rows twice.",
  hint: "A blank code gets the next free C0001-style code. State may be a name or GST code, or blank when the GSTIN is given.",
  noun: ["customer", "customers"],
  savedAs: "Nothing is saved yet. Import them to add them.",
  done: (n) => `${n} customer${n === 1 ? "" : "s"} added.`,
  columns: [
    { title: "Row", cell: (p) => p.row },
    { title: "Code", cell: (p) => p.code },
    { title: "Name", cell: (p) => p.name },
    { title: "GSTIN", cell: (p) => p.gstin || "Unregistered" },
    { title: "State", cell: (p) => p.state },
    { title: "Credit days", right: true, cell: (p) => p.creditDays },
  ],
};

/** Imports customers from a CSV file. */
export function CustomerImportButton() {
  return <DocumentImport spec={spec} />;
}

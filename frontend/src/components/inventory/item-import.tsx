"use client";

import { ImportButton, type ImportSpec } from "@/components/documents/import-dialog";

type ImportedItem = {
  row: number;
  code: string;
  name: string;
  kind: "goods" | "service";
  hsn: string;
  unit: string;
  gstRate: string;
  reorderLevel: string;
  id?: string;
};

const trim = (v: string) => v.replace(/\.?0+$/, "");

const spec: ImportSpec<ImportedItem> = {
  module: "inventory",
  path: "items/import",
  listKey: "items",
  title: "Import items",
  description:
    "One row per item, checked as the item form checks it. A code that an item already has is refused. A retry of the same import does not add the rows twice.",
  hint: "Kind is Goods or Service (blank means goods). A blank code gets the next free ITM001 or SRV001 code. Prices and reorder level may be blank.",
  noun: ["item", "items"],
  savedAs: "Nothing is saved yet. Import them to add them.",
  done: (n) => `${n} item${n === 1 ? "" : "s"} added.`,
  columns: [
    { title: "Row", cell: (i) => i.row },
    { title: "Code", cell: (i) => i.code },
    { title: "Name", cell: (i) => i.name },
    { title: "Kind", cell: (i) => (i.kind === "service" ? "Service" : "Goods") },
    { title: "HSN/SAC", cell: (i) => i.hsn },
    { title: "Unit", cell: (i) => i.unit },
    { title: "GST", right: true, cell: (i) => `${trim(i.gstRate)}%` },
    { title: "Reorder level", right: true, cell: (i) => (i.kind === "service" ? "—" : trim(i.reorderLevel) || "0") },
  ],
};

/** Imports items from a CSV file. */
export function ItemImportButton() {
  return <ImportButton spec={spec} />;
}

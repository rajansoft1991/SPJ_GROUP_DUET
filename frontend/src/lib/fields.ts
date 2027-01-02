/**
 * T24: one field definition for each Common master and voucher. Forms, lists and the field
 * catalogue read the same labels, required flags and order. Adding, removing or reordering an
 * eligible field changes every surface that shows it. Required fields stay on the form.
 * Permissions stay on the screen and the server; a field definition grants nothing.
 */

export type FieldSurface = "form" | "list" | "catalogue";

export type FieldWhen = "parent" | "sub" | "pack" | "states" | "districts" | "goods";

export type FieldDef = {
  key: string;
  label: string;
  /** Stays on the form. A layout change cannot drop it. */
  required?: boolean;
  surfaces: readonly FieldSurface[];
  /** Shown only when the screen already allows this figure, such as purchase price. */
  gate?: "cost";
  /** Shown only for this catalogue kind or item kind. */
  when?: FieldWhen;
  /** Existing form group. Consecutive fields in the same group keep that layout. */
  group?: string;
};

export type FieldSet = {
  id: string;
  title: string;
  fields: readonly FieldDef[];
};

export type FieldOpts = {
  cost?: boolean;
  parent?: boolean;
  kind?: string;
  catalogue?: string;
  goods?: boolean;
};

const ALL: FieldSurface[] = ["form", "list", "catalogue"];
const FORM_CAT: FieldSurface[] = ["form", "catalogue"];
const LIST_CAT: FieldSurface[] = ["list", "catalogue"];

function allowed(field: FieldDef, opts?: FieldOpts): boolean {
  if (field.gate === "cost" && !opts?.cost) return false;
  if (!field.when) return true;
  if (field.when === "parent") return !!opts?.parent;
  if (field.when === "sub") return opts?.kind === "sub";
  if (field.when === "pack") return opts?.kind === "pack";
  if (field.when === "states") return opts?.catalogue === "states";
  if (field.when === "districts") return opts?.catalogue === "districts";
  if (field.when === "goods") return opts?.goods !== false && opts?.kind !== "service";
  return true;
}

export function fieldsOn(defs: readonly FieldDef[], surface: FieldSurface, opts?: FieldOpts): FieldDef[] {
  return defs.filter((f) => f.surfaces.includes(surface) && allowed(f, opts));
}

export function shows(defs: readonly FieldDef[], key: string, surface: FieldSurface, opts?: FieldOpts): boolean {
  return fieldsOn(defs, surface, opts).some((f) => f.key === key);
}

export function labelOf(defs: readonly FieldDef[], key: string): string {
  const field = defs.find((f) => f.key === key);
  if (!field) throw new Error(`unknown field ${key}`);
  return field.label;
}

export function formFields(defs: readonly FieldDef[], opts?: FieldOpts): FieldDef[] {
  const shown = fieldsOn(defs, "form", opts);
  const missing = defs.filter((f) => f.required && allowed(f, opts) && !shown.some((s) => s.key === f.key));
  return missing.length ? [...missing, ...shown] : shown;
}

export function addField(defs: readonly FieldDef[], field: FieldDef, at = defs.length): FieldDef[] {
  if (defs.some((f) => f.key === field.key)) throw new Error(`${field.key} is already defined.`);
  const next = defs.slice();
  next.splice(Math.max(0, Math.min(at, next.length)), 0, field);
  return next;
}

export function removeField(defs: readonly FieldDef[], key: string): FieldDef[] {
  const field = defs.find((f) => f.key === key);
  if (!field) return defs.slice();
  if (field.required) throw new Error(`${field.label} is required and stays on the form.`);
  return defs.filter((f) => f.key !== key);
}

export function moveField(defs: readonly FieldDef[], key: string, toIndex: number): FieldDef[] {
  const from = defs.findIndex((f) => f.key === key);
  if (from < 0) throw new Error(`unknown field ${key}`);
  const next = defs.slice();
  const [field] = next.splice(from, 1);
  next.splice(Math.max(0, Math.min(toIndex, next.length)), 0, field!);
  return next;
}

/** A declared field with no renderer would draw a header and no cell. */
export function missingRenderers(defs: readonly FieldDef[], surface: FieldSurface, keys: readonly string[], opts?: FieldOpts): string[] {
  const have = new Set(keys);
  return fieldsOn(defs, surface, opts).filter((f) => !have.has(f.key)).map((f) => f.key);
}

export function rendererOf<T>(key: string, renderers: Record<string, T>): T {
  if (!(key in renderers)) throw new Error(`missing renderer ${key}`);
  return renderers[key]!;
}

/** Eligible fields keep the same label and relative order on every surface that shows them. */
export function surfacesAgree(defs: readonly FieldDef[]): boolean {
  const eligible = defs.filter((f) => f.surfaces.length > 1 && !f.gate && !f.when);
  for (const surface of ["form", "list", "catalogue"] as const) {
    const shown = fieldsOn(defs, surface, { cost: true, parent: true, kind: "sub", goods: true }).filter((f) => f.surfaces.length > 1 && !f.gate && !f.when);
    const expected = eligible.filter((f) => f.surfaces.includes(surface));
    if (shown.map((f) => `${f.key}:${f.label}`).join("|") !== expected.map((f) => `${f.key}:${f.label}`).join("|")) return false;
  }
  return formFields(defs).filter((f) => f.required).every((f) => f.required);
}

export const CUSTOMER_FIELDS: FieldDef[] = [
  { key: "code", label: "Code", required: true, surfaces: FORM_CAT, group: "identity" },
  { key: "name", label: "Name", required: true, surfaces: FORM_CAT, group: "identity" },
  { key: "customer", label: "Customer", surfaces: LIST_CAT },
  { key: "gstin", label: "GSTIN", surfaces: ALL, group: "tax" },
  { key: "state", label: "State", required: true, surfaces: ALL, group: "tax" },
  { key: "address", label: "Billing address", surfaces: FORM_CAT, group: "address" },
  { key: "city", label: "City", surfaces: FORM_CAT, group: "place" },
  { key: "pin", label: "PIN code", surfaces: FORM_CAT, group: "place" },
  { key: "email", label: "Email", surfaces: FORM_CAT, group: "contact" },
  { key: "phone", label: "Phone", surfaces: FORM_CAT, group: "contact" },
  { key: "creditDays", label: "Credit days", surfaces: FORM_CAT, group: "contact" },
  { key: "creditLimit", label: "Credit limit", surfaces: FORM_CAT, group: "contact" },
  { key: "creditBlocked", label: "Credit block", surfaces: FORM_CAT, group: "contact" },
  { key: "credit", label: "Credit", surfaces: LIST_CAT },
  { key: "approvedInvoices", label: "Approved invoices", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
];

export const SUPPLIER_FIELDS: FieldDef[] = [
  { key: "code", label: "Code", required: true, surfaces: FORM_CAT, group: "identity" },
  { key: "name", label: "Name", required: true, surfaces: FORM_CAT, group: "identity" },
  { key: "supplier", label: "Supplier", surfaces: LIST_CAT },
  { key: "gstin", label: "GSTIN", surfaces: ALL, group: "tax" },
  { key: "pan", label: "PAN", surfaces: FORM_CAT, group: "tax" },
  { key: "state", label: "State", required: true, surfaces: ALL, group: "tax" },
  { key: "address", label: "Address", surfaces: FORM_CAT, group: "address" },
  { key: "city", label: "City", surfaces: FORM_CAT, group: "place" },
  { key: "pin", label: "PIN or postal code", surfaces: FORM_CAT, group: "place" },
  { key: "email", label: "Email", surfaces: FORM_CAT, group: "contact" },
  { key: "phone", label: "Phone", surfaces: FORM_CAT, group: "contact" },
  { key: "creditDays", label: "Credit days", surfaces: FORM_CAT, group: "contact" },
  { key: "credit", label: "Credit", surfaces: LIST_CAT },
  { key: "approvedBills", label: "Approved bills", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
];

export const ITEM_FIELDS: FieldDef[] = [
  { key: "item", label: "Item", surfaces: LIST_CAT },
  { key: "kind", label: "Kind", required: true, surfaces: ALL, group: "kind" },
  { key: "code", label: "Code", required: true, surfaces: FORM_CAT, group: "identity" },
  { key: "name", label: "Name", required: true, surfaces: FORM_CAT, group: "identity" },
  { key: "hsn", label: "HSN code", surfaces: FORM_CAT, group: "tax" },
  { key: "unit", label: "Unit", required: true, surfaces: FORM_CAT, group: "tax" },
  { key: "altUnit", label: "Alternate unit", surfaces: FORM_CAT, group: "tax" },
  { key: "altFactor", label: "1 alternate unit equals", surfaces: FORM_CAT, group: "tax" },
  { key: "gstRate", label: "GST rate", surfaces: FORM_CAT, group: "tax" },
  { key: "salePrice", label: "Sale price", surfaces: ALL, group: "price" },
  { key: "purchasePrice", label: "Purchase price", surfaces: ALL, gate: "cost", group: "price" },
  { key: "gst", label: "GST", surfaces: LIST_CAT },
  { key: "onHand", label: "On hand", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
  { key: "reorder", label: "Reorder level", surfaces: FORM_CAT, when: "goods", group: "price" },
];

export const UNIT_FIELDS: FieldDef[] = [
  { key: "code", label: "Code", required: true, surfaces: ALL, group: "identity" },
  { key: "name", label: "Name", required: true, surfaces: ALL, group: "identity" },
  { key: "dimension", label: "Dimension", surfaces: FORM_CAT, group: "measure" },
  { key: "measures", label: "Measures", surfaces: LIST_CAT },
  { key: "decimals", label: "Decimals", surfaces: FORM_CAT, group: "measure" },
  { key: "itemsHere", label: "Items here", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
];

export const CATALOGUE_FIELDS: FieldDef[] = [
  { key: "code", label: "Code", required: true, surfaces: ALL, group: "identity" },
  { key: "name", label: "Name", required: true, surfaces: ALL, group: "identity" },
  { key: "productGroup", label: "Product group", required: true, surfaces: ALL, when: "sub", group: "parent" },
  { key: "packKind", label: "Kind of pack", required: true, surfaces: FORM_CAT, when: "pack", group: "pack" },
  { key: "quantity", label: "Quantity", required: true, surfaces: FORM_CAT, when: "pack", group: "packSize" },
  { key: "unit", label: "Unit of measure", required: true, surfaces: FORM_CAT, when: "pack", group: "packSize" },
  { key: "pack", label: "Pack", surfaces: LIST_CAT, when: "pack" },
  { key: "status", label: "Status", surfaces: LIST_CAT },
];

export const REF_FIELDS: FieldDef[] = [
  { key: "code", label: "Code", required: true, surfaces: ALL, group: "identity" },
  { key: "name", label: "Name", required: true, surfaces: ALL, group: "identity" },
  { key: "parent", label: "Under", surfaces: ALL, when: "parent", group: "parent" },
  { key: "stateExtra", label: "Type and capital", surfaces: LIST_CAT, when: "states" },
  { key: "districtExtra", label: "Short code and LGD", surfaces: LIST_CAT, when: "districts" },
  { key: "status", label: "Status", surfaces: LIST_CAT },
];

export const INVOICE_FIELDS: FieldDef[] = [
  { key: "number", label: "Number", surfaces: LIST_CAT },
  { key: "date", label: "Date", surfaces: LIST_CAT },
  { key: "customer", label: "Customer", required: true, surfaces: ALL, group: "billTo" },
  { key: "branchList", label: "Branch", surfaces: LIST_CAT },
  { key: "taxable", label: "Taxable", surfaces: LIST_CAT },
  { key: "gst", label: "GST", surfaces: LIST_CAT },
  { key: "total", label: "Total", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
  { key: "placeOfSupply", label: "Place of supply", surfaces: FORM_CAT, group: "billTo" },
  { key: "reference", label: "Reference", surfaces: FORM_CAT, group: "billTo" },
  { key: "branch", label: "Issued by branch", required: true, surfaces: FORM_CAT, group: "invoice" },
  { key: "businessType", label: "Line of business", surfaces: FORM_CAT, group: "invoice" },
  { key: "invoiceDate", label: "Invoice date", required: true, surfaces: FORM_CAT, group: "invoice" },
  { key: "dueDate", label: "Due date", surfaces: FORM_CAT, group: "invoice" },
  { key: "notes", label: "Notes", surfaces: FORM_CAT, group: "notes" },
];

export const BILL_FIELDS: FieldDef[] = [
  { key: "number", label: "Bill no.", surfaces: LIST_CAT },
  { key: "date", label: "Booked", surfaces: LIST_CAT },
  { key: "supplier", label: "Supplier", required: true, surfaces: ALL, group: "supplier" },
  { key: "branchList", label: "Branch", surfaces: LIST_CAT },
  { key: "taxable", label: "Taxable", surfaces: LIST_CAT },
  { key: "gst", label: "GST", surfaces: LIST_CAT },
  { key: "total", label: "Payable", surfaces: LIST_CAT },
  { key: "due", label: "Due", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
  { key: "supplierInvoiceNo", label: "Invoice number", required: true, surfaces: FORM_CAT, group: "supplier" },
  { key: "supplierInvoiceDate", label: "Invoice date", surfaces: FORM_CAT, group: "supplier" },
  { key: "supplierIrn", label: "Supplier IRN", surfaces: FORM_CAT, group: "supplierTax" },
  { key: "supplierIrnDate", label: "IRN date", surfaces: FORM_CAT, group: "supplierTax" },
  { key: "supplierEwb", label: "Supplier e-way bill", surfaces: FORM_CAT, group: "supplierTax" },
  { key: "supplierEwbDate", label: "E-way bill date", surfaces: FORM_CAT, group: "supplierTax" },
  { key: "branch", label: "Received at branch", required: true, surfaces: FORM_CAT, group: "bill" },
  { key: "businessType", label: "Line of business", surfaces: FORM_CAT, group: "bill" },
  { key: "billDate", label: "Bill date", required: true, surfaces: FORM_CAT, group: "bill" },
  { key: "dueDate", label: "Due date", surfaces: FORM_CAT, group: "bill" },
  { key: "placeOfSupply", label: "Place of supply", surfaces: FORM_CAT, group: "bill" },
  { key: "reference", label: "Reference", surfaces: FORM_CAT, group: "bill" },
  { key: "notes", label: "Notes", surfaces: FORM_CAT, group: "notes" },
];

export const FIELD_SETS: FieldSet[] = [
  { id: "customers", title: "Customers", fields: CUSTOMER_FIELDS },
  { id: "suppliers", title: "Suppliers", fields: SUPPLIER_FIELDS },
  { id: "items", title: "Items", fields: ITEM_FIELDS },
  { id: "units", title: "Units of measure", fields: UNIT_FIELDS },
  { id: "catalogues", title: "Product catalogues", fields: CATALOGUE_FIELDS },
  { id: "reference-catalogues", title: "Reference catalogues", fields: REF_FIELDS },
  { id: "sales-invoices", title: "Sales invoices", fields: INVOICE_FIELDS },
  { id: "purchase-bills", title: "Purchase bills", fields: BILL_FIELDS },
];

const PUBLISHED: Record<string, readonly FieldDef[]> = Object.fromEntries(FIELD_SETS.map((s) => [s.id, s.fields]));
const live: Record<string, readonly FieldDef[]> = { ...PUBLISHED };

export function liveFields(id: string): readonly FieldDef[] {
  const fields = live[id];
  if (!fields) throw new Error(`unknown field set ${id}`);
  return fields;
}

/** Test-only layout change. Production screens read the published definitions. */
export function setLiveFields(id: string, fields: readonly FieldDef[] | null): void {
  if (!(id in PUBLISHED)) throw new Error(`unknown field set ${id}`);
  live[id] = fields ?? PUBLISHED[id]!;
}

export function catalogueLines(set: FieldSet): string[] {
  return fieldsOn(set.fields, "catalogue", { cost: true, parent: true, kind: "sub", goods: true }).map((f) => f.label);
}

export function coveredListColumns(set: FieldSet): string {
  if (set.id === "items") {
    return fieldsOn(set.fields, "list", { cost: true })
      .map((f) => (f.gate === "cost" ? `${f.label} (cost right only)` : f.label))
      .join(", ");
  }
  if (set.id === "catalogues") {
    return `${labelOf(set.fields, "code")}, ${labelOf(set.fields, "name")}, ${labelOf(set.fields, "productGroup")} or ${labelOf(set.fields, "pack")} where the catalogue has one, ${labelOf(set.fields, "status")}`;
  }
  if (set.id === "reference-catalogues") {
    return `${labelOf(set.fields, "code")}, ${labelOf(set.fields, "name")}, ${labelOf(set.fields, "parent")} where the catalogue has a parent, ${labelOf(set.fields, "stateExtra")} for a state, ${labelOf(set.fields, "districtExtra")} for a district, ${labelOf(set.fields, "status")}`;
  }
  return fieldsOn(set.fields, "list", { cost: true }).map((f) => f.label).join(", ");
}

export function coveredCatalogueTable(): string {
  const rows = FIELD_SETS.map((set) => `| ${set.title} | ${coveredListColumns(set)} |`).join("\n");
  return `| Covered list | Columns from the shared definitions |\n|---|---|\n${rows}`;
}

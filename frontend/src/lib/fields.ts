/**
 * T24: one field definition for each Common master and voucher. Forms, lists and the field
 * catalogue read the same labels, required flags and order. Adding, removing or reordering an
 * eligible field changes every surface that shows it. Required fields stay on the form.
 * Permissions stay on the screen and the server; a field definition grants nothing.
 */

export type FieldSurface = "form" | "list" | "catalogue";

export type FieldDef = {
  key: string;
  label: string;
  /** Stays on the form. A layout change cannot drop it. */
  required?: boolean;
  surfaces: readonly FieldSurface[];
  /** Shown only when the screen already allows this figure, such as purchase price. */
  gate?: "cost";
};

export type FieldSet = {
  id: string;
  title: string;
  fields: readonly FieldDef[];
};

const ALL: FieldSurface[] = ["form", "list", "catalogue"];
const FORM_CAT: FieldSurface[] = ["form", "catalogue"];
const LIST_CAT: FieldSurface[] = ["list", "catalogue"];

export function fieldsOn(defs: readonly FieldDef[], surface: FieldSurface, opts?: { cost?: boolean }): FieldDef[] {
  return defs.filter((f) => f.surfaces.includes(surface) && (f.gate !== "cost" || opts?.cost));
}

export function shows(defs: readonly FieldDef[], key: string, surface: FieldSurface, opts?: { cost?: boolean }): boolean {
  return fieldsOn(defs, surface, opts).some((f) => f.key === key);
}

export function labelOf(defs: readonly FieldDef[], key: string): string {
  const field = defs.find((f) => f.key === key);
  if (!field) throw new Error(`unknown field ${key}`);
  return field.label;
}

export function formFields(defs: readonly FieldDef[]): FieldDef[] {
  const shown = fieldsOn(defs, "form");
  const missing = defs.filter((f) => f.required && !shown.some((s) => s.key === f.key));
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

/** Eligible fields keep the same label and relative order on every surface that shows them. */
export function surfacesAgree(defs: readonly FieldDef[]): boolean {
  const eligible = defs.filter((f) => f.surfaces.length > 1 && !f.gate);
  for (const surface of ["form", "list", "catalogue"] as const) {
    const shown = fieldsOn(defs, surface, { cost: true }).filter((f) => f.surfaces.length > 1 && !f.gate);
    const expected = eligible.filter((f) => f.surfaces.includes(surface));
    if (shown.map((f) => `${f.key}:${f.label}`).join("|") !== expected.map((f) => `${f.key}:${f.label}`).join("|")) return false;
  }
  return formFields(defs).filter((f) => f.required).every((f) => f.required);
}

export const CUSTOMER_FIELDS: FieldDef[] = [
  { key: "code", label: "Code", required: true, surfaces: FORM_CAT },
  { key: "name", label: "Name", required: true, surfaces: FORM_CAT },
  { key: "customer", label: "Customer", surfaces: LIST_CAT },
  { key: "gstin", label: "GSTIN", surfaces: ALL },
  { key: "state", label: "State", required: true, surfaces: ALL },
  { key: "address", label: "Billing address", surfaces: FORM_CAT },
  { key: "city", label: "City", surfaces: FORM_CAT },
  { key: "pin", label: "PIN code", surfaces: FORM_CAT },
  { key: "email", label: "Email", surfaces: FORM_CAT },
  { key: "phone", label: "Phone", surfaces: FORM_CAT },
  { key: "creditDays", label: "Credit days", surfaces: FORM_CAT },
  { key: "credit", label: "Credit", surfaces: LIST_CAT },
  { key: "approvedInvoices", label: "Approved invoices", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
];

export const SUPPLIER_FIELDS: FieldDef[] = [
  { key: "code", label: "Code", required: true, surfaces: FORM_CAT },
  { key: "name", label: "Name", required: true, surfaces: FORM_CAT },
  { key: "supplier", label: "Supplier", surfaces: LIST_CAT },
  { key: "gstin", label: "GSTIN", surfaces: ALL },
  { key: "state", label: "State", required: true, surfaces: ALL },
  { key: "address", label: "Address", surfaces: FORM_CAT },
  { key: "city", label: "City", surfaces: FORM_CAT },
  { key: "pin", label: "PIN or postal code", surfaces: FORM_CAT },
  { key: "email", label: "Email", surfaces: FORM_CAT },
  { key: "phone", label: "Phone", surfaces: FORM_CAT },
  { key: "creditDays", label: "Credit days", surfaces: FORM_CAT },
  { key: "credit", label: "Credit", surfaces: LIST_CAT },
  { key: "approvedBills", label: "Approved bills", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
];

export const ITEM_FIELDS: FieldDef[] = [
  { key: "item", label: "Item", surfaces: LIST_CAT },
  { key: "kind", label: "Kind", required: true, surfaces: ALL },
  { key: "code", label: "Code", required: true, surfaces: FORM_CAT },
  { key: "name", label: "Name", required: true, surfaces: FORM_CAT },
  { key: "hsn", label: "HSN code", surfaces: FORM_CAT },
  { key: "unit", label: "Unit", required: true, surfaces: FORM_CAT },
  { key: "gstRate", label: "GST rate", surfaces: FORM_CAT },
  { key: "salePrice", label: "Sale price", surfaces: ALL },
  { key: "purchasePrice", label: "Purchase price", surfaces: ALL, gate: "cost" },
  { key: "gst", label: "GST", surfaces: LIST_CAT },
  { key: "onHand", label: "On hand", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
  { key: "reorder", label: "Reorder level", surfaces: FORM_CAT },
];

export const UNIT_FIELDS: FieldDef[] = [
  { key: "code", label: "Code", required: true, surfaces: ALL },
  { key: "name", label: "Name", required: true, surfaces: ALL },
  { key: "dimension", label: "Dimension", surfaces: FORM_CAT },
  { key: "measures", label: "Measures", surfaces: LIST_CAT },
  { key: "decimals", label: "Decimals", surfaces: FORM_CAT },
  { key: "itemsHere", label: "Items here", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
];

export const CATALOGUE_FIELDS: FieldDef[] = [
  { key: "code", label: "Code", required: true, surfaces: ALL },
  { key: "name", label: "Name", required: true, surfaces: ALL },
  { key: "productGroup", label: "Product group", required: true, surfaces: ALL },
  { key: "packKind", label: "Kind of pack", required: true, surfaces: FORM_CAT },
  { key: "quantity", label: "Quantity", required: true, surfaces: FORM_CAT },
  { key: "unit", label: "Unit of measure", required: true, surfaces: FORM_CAT },
  { key: "pack", label: "Pack", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
];

export const REF_FIELDS: FieldDef[] = [
  { key: "code", label: "Code", required: true, surfaces: ALL },
  { key: "name", label: "Name", required: true, surfaces: ALL },
  { key: "parent", label: "Under", surfaces: ALL },
  { key: "status", label: "Status", surfaces: LIST_CAT },
];

export const INVOICE_FIELDS: FieldDef[] = [
  { key: "number", label: "Number", surfaces: LIST_CAT },
  { key: "date", label: "Date", surfaces: LIST_CAT },
  { key: "customer", label: "Customer", required: true, surfaces: ALL },
  { key: "branchList", label: "Branch", surfaces: LIST_CAT },
  { key: "taxable", label: "Taxable", surfaces: LIST_CAT },
  { key: "gst", label: "GST", surfaces: LIST_CAT },
  { key: "total", label: "Total", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
  { key: "placeOfSupply", label: "Place of supply", surfaces: FORM_CAT },
  { key: "reference", label: "Reference", surfaces: FORM_CAT },
  { key: "branch", label: "Issued by branch", required: true, surfaces: FORM_CAT },
  { key: "businessType", label: "Line of business", surfaces: FORM_CAT },
  { key: "invoiceDate", label: "Invoice date", required: true, surfaces: FORM_CAT },
  { key: "dueDate", label: "Due date", surfaces: FORM_CAT },
  { key: "notes", label: "Notes", surfaces: FORM_CAT },
];

export const BILL_FIELDS: FieldDef[] = [
  { key: "number", label: "Bill no.", surfaces: LIST_CAT },
  { key: "date", label: "Booked", surfaces: LIST_CAT },
  { key: "supplier", label: "Supplier", required: true, surfaces: ALL },
  { key: "branchList", label: "Branch", surfaces: LIST_CAT },
  { key: "taxable", label: "Taxable", surfaces: LIST_CAT },
  { key: "gst", label: "GST", surfaces: LIST_CAT },
  { key: "total", label: "Payable", surfaces: LIST_CAT },
  { key: "due", label: "Due", surfaces: LIST_CAT },
  { key: "status", label: "Status", surfaces: LIST_CAT },
  { key: "supplierInvoiceNo", label: "Invoice number", required: true, surfaces: FORM_CAT },
  { key: "supplierInvoiceDate", label: "Invoice date", surfaces: FORM_CAT },
  { key: "supplierIrn", label: "Supplier IRN", surfaces: FORM_CAT },
  { key: "supplierIrnDate", label: "IRN date", surfaces: FORM_CAT },
  { key: "supplierEwb", label: "Supplier e-way bill", surfaces: FORM_CAT },
  { key: "supplierEwbDate", label: "E-way bill date", surfaces: FORM_CAT },
  { key: "branch", label: "Received at branch", required: true, surfaces: FORM_CAT },
  { key: "businessType", label: "Line of business", surfaces: FORM_CAT },
  { key: "billDate", label: "Bill date", required: true, surfaces: FORM_CAT },
  { key: "placeOfSupply", label: "Place of supply", surfaces: FORM_CAT },
  { key: "reference", label: "Reference", surfaces: FORM_CAT },
  { key: "notes", label: "Notes", surfaces: FORM_CAT },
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

export function catalogueLines(set: FieldSet): string[] {
  return fieldsOn(set.fields, "catalogue").map((f) => f.label);
}

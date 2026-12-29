/**
 * T24: eligible fields stay in sync across form, list and catalogue. Required fields stay.
 * Synthetic definitions only.
 */
import { describe, expect, it } from "vitest";
import {
  BILL_FIELDS,
  CATALOGUE_FIELDS,
  CUSTOMER_FIELDS,
  FIELD_SETS,
  INVOICE_FIELDS,
  ITEM_FIELDS,
  addField,
  catalogueLines,
  fieldsOn,
  formFields,
  labelOf,
  moveField,
  removeField,
  surfacesAgree,
} from "./fields";

describe("shared field definitions", () => {
  it("keeps every published set in agreement, with required fields on the form", () => {
    for (const set of FIELD_SETS) {
      expect(surfacesAgree(set.fields), set.id).toBe(true);
      for (const field of set.fields.filter((f) => f.required)) {
        expect(formFields(set.fields).some((f) => f.key === field.key), `${set.id}.${field.key}`).toBe(true);
      }
    }
  });

  it("adds, removes and reorders an eligible field on every surface that shows it", () => {
    const added = addField(CUSTOMER_FIELDS, { key: "alias", label: "Alias", surfaces: ["form", "list", "catalogue"] }, 4);
    expect(fieldsOn(added, "form").map((f) => f.key)).toContain("alias");
    expect(fieldsOn(added, "list").map((f) => f.key)).toContain("alias");
    expect(fieldsOn(added, "catalogue").map((f) => f.key)).toContain("alias");

    const moved = moveField(added, "alias", 0);
    expect(fieldsOn(moved, "form")[0]?.key).toBe("alias");
    expect(fieldsOn(moved, "list")[0]?.key).toBe("alias");
    expect(fieldsOn(moved, "catalogue")[0]?.key).toBe("alias");

    const removed = removeField(moved, "alias");
    expect(fieldsOn(removed, "form").some((f) => f.key === "alias")).toBe(false);
    expect(fieldsOn(removed, "list").some((f) => f.key === "alias")).toBe(false);
    expect(fieldsOn(removed, "catalogue").some((f) => f.key === "alias")).toBe(false);
  });

  it("refuses to remove a required field and keeps it on the form", () => {
    expect(() => removeField(CUSTOMER_FIELDS, "name")).toThrow(/required/);
    expect(() => removeField(INVOICE_FIELDS, "customer")).toThrow(/required/);
    expect(() => removeField(BILL_FIELDS, "supplier")).toThrow(/required/);
    expect(formFields(CUSTOMER_FIELDS).some((f) => f.key === "name")).toBe(true);
  });

  it("hides a cost-gated field unless the screen already allows cost", () => {
    expect(fieldsOn(ITEM_FIELDS, "list").some((f) => f.key === "purchasePrice")).toBe(false);
    expect(fieldsOn(ITEM_FIELDS, "list", { cost: true }).some((f) => f.key === "purchasePrice")).toBe(true);
    expect(labelOf(ITEM_FIELDS, "purchasePrice")).toBe("Purchase price");
  });

  it("publishes catalogue labels from the same definitions", () => {
    const customers = FIELD_SETS.find((s) => s.id === "customers")!;
    expect(catalogueLines(customers)).toEqual(fieldsOn(CUSTOMER_FIELDS, "catalogue").map((f) => f.label));
    expect(labelOf(CATALOGUE_FIELDS, "productGroup")).toBe("Product group");
    expect(labelOf(INVOICE_FIELDS, "customer")).toBe("Customer");
  });

  it("keeps invoice and bill list order on the shared definitions", () => {
    expect(fieldsOn(INVOICE_FIELDS, "list").map((f) => f.label)).toEqual([
      "Number",
      "Date",
      "Customer",
      "Branch",
      "Taxable",
      "GST",
      "Total",
      "Status",
    ]);
    expect(fieldsOn(BILL_FIELDS, "list").map((f) => f.label)).toEqual([
      "Bill no.",
      "Booked",
      "Supplier",
      "Branch",
      "Taxable",
      "GST",
      "Payable",
      "Due",
      "Status",
    ]);
  });
});

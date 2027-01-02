/**
 * T24: a layout change on a covered master and voucher must show on the rendered form, list and
 * catalogue. Required fields stay. Cost stays gated. Synthetic data only.
 */
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Component, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import { branchRights, docOptions } from "@/test/forms";
import { saveContext } from "@/lib/operational-context";
import {
  CUSTOMER_FIELDS,
  FIELD_SETS,
  INVOICE_FIELDS,
  ITEM_FIELDS,
  coveredCatalogueTable,
  fieldsOn,
  liveFields,
  moveField,
  removeField,
  setLiveFields,
} from "@/lib/fields";
import type { Customer } from "@/lib/sales";
import type { Item } from "@/lib/inventory";
import type { Action } from "@/lib/types";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn(), back: vi.fn(), prefetch: vi.fn() }),
  useParams: () => ({ companyId: "c-sdfa" }),
  usePathname: () => "/c/c-sdfa/sales/invoices",
  useSearchParams: () => new URLSearchParams(),
}));

const { CustomersView } = await import("@/components/sales/customers");
const { InvoicesView } = await import("@/components/sales/invoices");
const { InvoiceFormView } = await import("@/components/sales/invoice-form");
const { ItemsView } = await import("@/components/inventory/items");

const customer: Customer = {
  id: "cu1", code: "C0001", name: "Synthetic buyer", gstin: "20AABCS1234F1Z5", stateCode: "20", state: "Jharkhand",
  address: { line1: "Synthetic road", line2: "", city: "Daltonganj", postalCode: "822101" },
  email: "", phone: "", creditDays: 7, creditLimit: "", creditBlocked: false, isActive: true, createdAt: "2026-06-01T00:00:00Z", updatedAt: null,
  createdBy: "Synthetic admin", updatedBy: null, invoices: 0, billed: "0.00",
};

const item = (extra: Partial<Item> = {}): Item => ({
  id: "i1", code: "ITM001", name: "PPC Cement", kind: "goods", hsn: "2523", unit: "KGS", salePrice: "350.00", purchasePrice: "300.00",
  gstRate: "18.00", altUnit: "", altFactor: "", reorderLevel: "0.000", branchLevels: {}, isActive: true, onHand: "0.000", low: false, moved: false,
  product: null, createdAt: "2026-12-24T10:00:00Z", createdBy: "Synthetic admin", updatedAt: null, updatedBy: null, ...extra,
});

const invoice = {
  id: "inv1", number: null, status: "draft" as const, invoiceDate: "2026-06-02", dueDate: "2026-06-09",
  customer: "Synthetic buyer", gstin: "", branch: { id: "b-pl", code: "OVPL", name: "Palamu" },
  subtotal: "100.00", tax: "18.00", total: "118.00", createdBy: "Synthetic admin", balance: "118.00",
  paymentStatus: "unpaid" as const, quantity: [], updatedBy: null, updatedAt: null,
};

function resetLive() {
  for (const set of FIELD_SETS) setLiveFields(set.id, null);
}

function client() {
  return new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
}

function showCustomers() {
  const { sdfa } = world();
  return render(
    <QueryClientProvider client={client()}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["sales"], permissions: { "sales.customer": ["VIEW", "CREATE", "EDIT"] } }) }}>
        <CustomersView />
      </Harness>
    </QueryClientProvider>,
  );
}

function showInvoices() {
  const { sdfa } = world();
  return render(
    <QueryClientProvider client={client()}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["sales"], permissions: { "sales.invoice": ["VIEW", "CREATE", "EDIT"] } }) }}>
        <InvoicesView />
      </Harness>
    </QueryClientProvider>,
  );
}

function showInvoiceForm() {
  const w = world();
  saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: "t-mfms" });
  return render(
    <QueryClientProvider client={client()}>
      <Harness m={me([w.sdfa])} companyId={w.sdfa.id} initial={{ view: "company", companyId: w.sdfa.id, branchId: "b-pl", typeId: "t-mfms" }}
        extra={{ perms: branchRights(w.sdfa, "sales.invoice", { "b-pl": ["VIEW", "CREATE", "EDIT", "APPROVE"] }, { operationalScope: "enforce" }) }}>
        <InvoiceFormView />
      </Harness>
    </QueryClientProvider>,
  );
}

function showItems(cost: boolean) {
  const { sdfa } = world();
  const permissions: Record<string, Action[]> = { "inventory.item": ["VIEW", "CREATE", "EDIT"] };
  if (cost) permissions["inventory.cost"] = ["VIEW"];
  return render(
    <QueryClientProvider client={client()}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["inventory"], permissions }) }}>
        <ItemsView />
      </Harness>
    </QueryClientProvider>,
  );
}

class Catch extends Component<{ children: ReactNode; onError: (message: string) => void }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  componentDidCatch(error: Error) {
    this.props.onError(error.message);
  }
  render() {
    return this.state.failed ? <p>caught</p> : this.props.children;
  }
}

function headers() {
  return screen.getAllByRole("columnheader").map((h) => h.textContent?.replace(/\s+/g, " ").trim() ?? "");
}

function firstDataCells() {
  const row = screen.getAllByRole("row")[1]!;
  return within(row).getAllByRole("cell").map((c) => c.textContent?.replace(/\s+/g, " ").trim() ?? "");
}

function cellUnder(header: string) {
  const cols = headers();
  const at = cols.findIndex((h) => h === header || h.startsWith(header));
  return firstDataCells()[at] ?? "";
}

function formLabels(root: HTMLElement) {
  return [...root.querySelectorAll("label")].map((el) => el.textContent?.trim() ?? "").filter(Boolean);
}

let server: ReturnType<typeof installServer>;

beforeEach(() => {
  resetLive();
  server = installServer();
});

afterEach(() => {
  resetLive();
});

describe("T24 shared fields on the screens", () => {
  it("reorders and hides an eligible customer field on the form, list and catalogue", async () => {
    const hidden = removeField(CUSTOMER_FIELDS, "gstin");
    const moved = moveField(hidden, "state", hidden.findIndex((f) => f.key === "customer"));
    setLiveFields("customers", moved);
    server.on("GET", /\/sales\/customers\?/, { items: [customer], total: 1, page: 1, pageSize: 50, canCreate: true, canEdit: true });
    showCustomers();
    expect(await screen.findByText("Synthetic buyer")).toBeTruthy();
    const cols = headers();
    expect(cols).not.toContain("GSTIN");
    expect(cols.indexOf("State")).toBeLessThan(cols.indexOf("Customer"));
    expect(firstDataCells()).toHaveLength(cols.length);
    expect(cellUnder("State")).toBe("Jharkhand");
    expect(cellUnder("Customer")).toContain("Synthetic buyer");
    expect(screen.queryByText("20AABCS1234F1Z5")).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: /Add customer/ }));
    const dialog = screen.getByRole("dialog");
    const labels = formLabels(dialog);
    expect(labels).not.toContain("GSTIN");
    expect(labels).toContain("State");
    expect(labels).toContain("Name");

    const catalogue = fieldsOn(liveFields("customers"), "catalogue").map((f) => f.label);
    expect(catalogue).not.toContain("GSTIN");
    expect(catalogue.indexOf("State")).toBeLessThan(catalogue.indexOf("Customer"));
    const doc = readFileSync(join(dirname(fileURLToPath(import.meta.url)), "../../../../docs/FIELD_CATALOGUE.md"), "utf8");
    expect(doc).toContain(coveredCatalogueTable());
  });

  it("refuses to drop a required customer field and keeps Name on the form", async () => {
    expect(() => removeField(liveFields("customers"), "name")).toThrow(/required/);
    server.on("GET", /\/sales\/customers\?/, { items: [customer], total: 1, page: 1, pageSize: 50, canCreate: true, canEdit: true });
    showCustomers();
    await screen.findByText("Synthetic buyer");
    await userEvent.click(screen.getByRole("button", { name: /Add customer/ }));
    expect(within(screen.getByRole("dialog")).getByLabelText("Name")).toBeTruthy();
  });

  it("reorders and hides an eligible invoice field on the form, list and catalogue", async () => {
    const hidden = removeField(INVOICE_FIELDS, "reference");
    const moved = moveField(hidden, "placeOfSupply", hidden.findIndex((f) => f.key === "customer"));
    setLiveFields("sales-invoices", moved);
    const listHidden = removeField(moved, "gst");
    setLiveFields("sales-invoices", moveField(listHidden, "total", listHidden.findIndex((f) => f.key === "customer")));

    server.on("GET", /\/sales\/invoices\?/, {
      items: [invoice], total: 1, page: 1, pageSize: 50,
      counts: { all: 1, draft: 1, posted: 0, cancelled: 0 }, postedValue: "0.00", outstanding: "0.00",
      can: { create: true, download: false, import: false },
    });
    showInvoices();
    expect(await screen.findByText("Synthetic buyer")).toBeTruthy();
    const cols = headers();
    expect(cols.some((c) => c.includes("GST") && !c.includes("Customer"))).toBe(false);
    expect(cols.findIndex((c) => c.includes("Total"))).toBeLessThan(cols.findIndex((c) => c.includes("Customer")));
    expect(firstDataCells()).toHaveLength(cols.length);
    expect(cellUnder("Total")).toContain("118.00");
    expect(cellUnder("Customer")).toContain("Synthetic buyer");
    expect(screen.getByText("₹118.00")).toBeTruthy();

    const catalogue = fieldsOn(liveFields("sales-invoices"), "catalogue").map((f) => f.label);
    expect(catalogue).not.toContain("GST");
    expect(catalogue.indexOf("Total")).toBeLessThan(catalogue.indexOf("Customer"));
  });

  it("hides Reference on the invoice form and keeps the required Customer field", async () => {
    const hidden = removeField(INVOICE_FIELDS, "reference");
    setLiveFields("sales-invoices", moveField(hidden, "placeOfSupply", hidden.findIndex((f) => f.key === "customer")));
    const w = world();
    server.on("GET", /\/sales\/invoices\/options$/, docOptions(w.sdfa, { "b-pl": ["VIEW", "CREATE", "EDIT", "APPROVE"] }, true));
    server.otherwise({ rows: [], items: [], total: 0 });
    showInvoiceForm();
    expect(await screen.findByLabelText("Customer")).toBeTruthy();
    expect(screen.queryByLabelText("Reference")).toBeNull();
    const labels = formLabels(document.body);
    expect(labels.indexOf("Place of supply")).toBeLessThan(labels.indexOf("Customer"));
    expect(() => removeField(liveFields("sales-invoices"), "customer")).toThrow(/required/);
  });

  it("hides purchase price on items when the user has no cost right", async () => {
    server.on("GET", /\/inventory\/items\?/, {
      items: [item()], total: 1, page: 1, pageSize: 50, lowCount: 0, stockAt: null,
      units: [{ code: "KGS", name: "Kilograms" }], gstRates: ["18.00"],
      can: { create: true, edit: true, download: false, import: false, cost: false },
    });
    showItems(false);
    expect(await screen.findByText("PPC Cement")).toBeTruthy();
    expect(headers()).not.toContain("Purchase price");
    expect(screen.queryByText("300.00")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Edit PPC Cement" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByLabelText("Sale price")).toBeTruthy();
    expect(within(dialog).queryByLabelText("Purchase price")).toBeNull();
    expect(fieldsOn(ITEM_FIELDS, "list").some((f) => f.key === "purchasePrice")).toBe(false);
  });

  it("keeps an existing customer GSTIN when that field is hidden and the draft is saved", async () => {
    setLiveFields("customers", removeField(CUSTOMER_FIELDS, "gstin"));
    server.on("GET", /\/sales\/customers\?/, { items: [customer], total: 1, page: 1, pageSize: 50, canCreate: true, canEdit: true });
    server.on("PUT", /\/sales\/customers\/cu1$/, {}, 204);
    showCustomers();
    await screen.findByText("Synthetic buyer");
    await userEvent.click(screen.getByRole("button", { name: "Edit Synthetic buyer" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).queryByLabelText("GSTIN")).toBeNull();
    expect((within(dialog).getByLabelText("Name") as HTMLInputElement).value).toBe("Synthetic buyer");
    await userEvent.clear(within(dialog).getByLabelText("Name"));
    await userEvent.type(within(dialog).getByLabelText("Name"), "Synthetic buyer edited");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ name: "Synthetic buyer edited", gstin: "20AABCS1234F1Z5", stateCode: "20" });
  });

  it("keeps an existing invoice draft reference when that field is hidden and the draft is saved", async () => {
    setLiveFields("sales-invoices", removeField(INVOICE_FIELDS, "reference"));
    const w = world();
    const draft = {
      id: "inv-1", number: null, status: "draft", branch: { id: "b-pl", code: "OVPL", name: "Palamu" },
      businessType: { id: "t-mfms", name: "Fertilizer Wholesale MFMS" }, linked: false, customerId: "cu1",
      customer: { name: "Synthetic buyer", gstin: "", stateCode: "20", state: "Jharkhand", address: customer.address },
      invoiceDate: "2026-12-10", dueDate: "2026-12-10", placeOfSupply: "20", placeOfSupplyName: "Jharkhand", supplyType: "intra",
      reference: "PO-9", notes: "Existing draft note",
      lines: [{ itemId: null, description: "Urea 45kg", hsn: "3102", quantity: "1", unit: "BAG", rate: "266.50", discountPct: "0", taxable: "266.50", gstRate: "5.00", cgst: "6.66", sgst: "6.66", igst: "0", total: "279.82" }],
      subtotal: "266.50", cgst: "6.66", sgst: "6.66", igst: "0", roundOff: "0.18", total: "280.00", amountPaid: "0", amountCredited: "0", balance: "280.00",
      paymentStatus: "", payments: [], printCount: 0, version: 3, createdBy: "Test", createdAt: "", updatedBy: null, updatedAt: null,
      can: { edit: true, delete: true, approve: true, cancel: false, print: true, email: false, receive: false, note: false },
    };
    server.on("GET", /\/sales\/invoices\/inv-1$/, draft);
    server.on("GET", /\/sales\/invoices\/options$/, docOptions(w.sdfa, { "b-pl": ["VIEW", "CREATE", "EDIT", "APPROVE"] }, true));
    server.on("PUT", /\/sales\/invoices\/inv-1$/, { id: "inv-1" });
    server.otherwise({ rows: [], items: [], total: 0 });
    const { InvoiceFormView: EditInvoice } = await import("@/components/sales/invoice-form");
    render(
      <QueryClientProvider client={client()}>
        <Harness m={me([w.sdfa])} companyId={w.sdfa.id} initial={{ view: "company", companyId: w.sdfa.id, branchId: "b-pl", typeId: "t-mfms" }}
          extra={{ perms: branchRights(w.sdfa, "sales.invoice", { "b-pl": ["VIEW", "CREATE", "EDIT", "APPROVE"] }, { operationalScope: "enforce" }) }}>
          <EditInvoice invoiceId="inv-1" />
        </Harness>
      </QueryClientProvider>,
    );
    expect(await screen.findByDisplayValue("Existing draft note")).toBeTruthy();
    expect(screen.queryByLabelText("Reference")).toBeNull();
    expect(screen.getByText("Synthetic buyer")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Save draft" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ reference: "PO-9", notes: "Existing draft note", customerId: "cu1" });
  });

  it("refuses a list header whose cell renderer is missing", async () => {
    setLiveFields("customers", [...CUSTOMER_FIELDS, { key: "alias", label: "Alias", surfaces: ["list", "catalogue"] }]);
    server.on("GET", /\/sales\/customers\?/, { items: [customer], total: 1, page: 1, pageSize: 50, canCreate: true, canEdit: true });
    const seen: string[] = [];
    const { sdfa } = world();
    render(
      <QueryClientProvider client={client()}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["sales"], permissions: { "sales.customer": ["VIEW", "CREATE", "EDIT"] } }) }}>
          <Catch onError={(message) => seen.push(message)}>
            <CustomersView />
          </Catch>
        </Harness>
      </QueryClientProvider>,
    );
    await waitFor(() => expect(seen.join("\n")).toMatch(/missing renderer alias/));
    expect(screen.getByText("caught")).toBeTruthy();
  });
});

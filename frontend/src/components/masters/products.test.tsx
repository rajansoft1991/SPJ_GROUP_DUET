/**
 * PM-01: the Product Master screen. Buttons follow the server's rights; a linked product shows its
 * name, HSN, GST and unit locked; items are linked only by a person's choice from the review list.
 * Synthetic data only; the API is a test double that records each request.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import { productChanges, type MasterRights, type Product } from "@/lib/masters";
import type { Action } from "@/lib/types";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));

const { ProductsView } = await import("./products");

const VIEW: MasterRights = { view: true, create: false, edit: false };
const EDIT: MasterRights = { view: true, create: true, edit: true };

const product = (extra: Partial<Product> = {}): Product => ({
  id: "p-CEM", code: "CEM-PPC", name: "PPC Cement", kind: "goods", hsn: "2523", gstRate: "18", unit: "KGS",
  productGroup: { id: "g1", code: "CEM", name: "Cement", active: true }, productSubGroup: null, category: null, manufacturer: null, packingSize: null,
  active: true, version: 2, createdAt: "2026-12-24T10:00:00Z", updatedAt: null, linkedItems: 0, locked: false,
  approval: "approved", submittedBy: null, submittedByYou: false, approvedBy: "Synthetic approver", approvedAt: "2026-12-24T10:00:00Z", rejectionReason: null, ...extra,
});
const choices = {
  productGroups: [{ id: "g1", code: "CEM", name: "Cement", active: true }], subGroups: [], categories: [], manufacturers: [], packingSizes: [],
  units: [{ code: "KGS", name: "Kilograms" }, { code: "NOS", name: "Numbers" }], gstRates: ["0", "5", "18", "28"],
};

let server: ReturnType<typeof installServer>;

function show(permissions: Record<string, Action[]>) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["admin", "inventory"], permissions }) }}>
        <ProductsView />
      </Harness>
    </QueryClientProvider>,
  );
}

const list = (can: MasterRights, products: Product[], canLink = false, canApprove = false) => ({ products, total: products.length, page: 1, pageSize: 25, can, canLink, canApprove });

beforeEach(() => {
  server = installServer();
  server.on("GET", /\/masters\/products\/choices$/, choices);
});

describe("Products", () => {
  it("view only: lists products with HSN, GST, unit and linked count, and no Add or Edit", async () => {
    server.on("GET", /\/masters\/products\?/, list(VIEW, [product({ linkedItems: 3, locked: true })]));
    show({ "master.product": ["VIEW"] });
    const row = (await screen.findByText("PPC Cement")).closest("[data-product]") as HTMLElement;
    expect(within(row).getByText("2523 · 18% · KGS")).toBeTruthy();
    expect(within(row).getByText("locked")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Add product/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Edit/ })).toBeNull();
  });

  it("adds a product with every required field", async () => {
    server.on("GET", /\/masters\/products\?/, list(EDIT, []));
    server.on("POST", /\/masters\/products$/, { id: "p1", code: "SUGAR" }, 201);
    show({ "master.product": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: /Add product/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "sugar");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Sugar");
    await userEvent.type(within(dialog).getByLabelText(/HSN/), "1701");
    await waitFor(() => expect(within(dialog).getByRole("option", { name: "5%" })).toBeTruthy());
    await userEvent.selectOptions(within(dialog).getByLabelText("GST rate"), "5");
    await userEvent.selectOptions(within(dialog).getByLabelText("Base unit"), "KGS");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add product" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ code: "SUGAR", name: "Sugar", kind: "goods", hsn: "1701", gstRate: "5", unit: "KGS" });
  });

  it("keeps a linked product's identity locked and sends only the classification", async () => {
    server.on("GET", /\/masters\/products\?/, list(EDIT, [product({ linkedItems: 2, locked: true, productGroup: null })]));
    server.on("PUT", /\/masters\/products\/p-CEM$/, product({ linkedItems: 2, locked: true, version: 3 }));
    show({ "master.product": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: "Edit CEM-PPC" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/2 company items are linked/)).toBeTruthy();
    for (const label of ["Name", "Kind", "GST rate", "Base unit"]) {
      expect((within(dialog).getByLabelText(label) as HTMLInputElement).disabled).toBe(true);
    }
    await waitFor(() => expect(within(dialog).getByRole("option", { name: "CEM · Cement" })).toBeTruthy());
    await userEvent.selectOptions(within(dialog).getByLabelText("Product group"), "g1");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ productGroupId: "g1", version: 2 });
  });

  it("links an item only after a person chooses the product and confirms, showing the rename", async () => {
    server.on("GET", /\/masters\/products\?/, list(VIEW, [], true));
    server.on("GET", /\/masters\/products\/link-review/, {
      total: 2, canLink: true,
      items: [
        { id: "i1", code: "CEM1", name: "ppc cement", kind: "goods", hsn: "2523", gstRate: "18", unit: "KGS", candidates: [{ id: "p-CEM", code: "CEM-PPC", name: "PPC Cement", sameName: true }] },
        { id: "i2", code: "SOAP", name: "Soap", kind: "goods", hsn: "3401", gstRate: "18", unit: "NOS", candidates: [] },
      ],
    });
    server.on("POST", /\/masters\/products\/p-CEM\/links$/, { itemId: "i1", productId: "p-CEM", name: "PPC Cement" });
    show({ "master.product": ["VIEW"], "inventory.item": ["VIEW", "EDIT"] });
    await userEvent.click(await screen.findByRole("radio", { name: "Link this company's items" }));
    const row = (await screen.findByText("ppc cement")).closest("[data-item]") as HTMLElement;
    expect(server.mutations()).toHaveLength(0);
    expect(screen.getByText(/No product with the same HSN, GST and unit/)).toBeTruthy();
    // A product with the same name is marked, but nothing is chosen until the person picks it.
    const pick = within(row).getByLabelText("Product for CEM1") as HTMLSelectElement;
    expect(pick.value).toBe("");
    expect((within(row).getByRole("button", { name: "Link" }) as HTMLButtonElement).disabled).toBe(true);
    await userEvent.selectOptions(pick, "p-CEM");
    await userEvent.click(within(row).getByRole("button", { name: "Link" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/renamed from ppc cement to PPC Cement/)).toBeTruthy();
    await userEvent.click(within(dialog).getByRole("button", { name: "Link" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ itemId: "i1" });
  });

  it("describes history entries in words", () => {
    expect(productChanges("master.product_item_linked", { item: { code: "CEM1" }, itemName: { from: "ppc cement", to: "PPC Cement" } })).toEqual([
      "CEM1", "renamed from ppc cement to PPC Cement",
    ]);
    expect(productChanges("master.product_updated", { gstRate: { from: "18", to: "28" }, productGroup: { from: null, to: "x" } })).toEqual([
      "GST changed from 18 to 28", "product group changed",
    ]);
  });
  it("PM-03: view only shows a product's other units without Add or Change", async () => {
    server.on("GET", /\/masters\/products\?/, list(VIEW, [product()]));
    server.on("GET", /\/masters\/products\/p-CEM\/units$/, {
      unit: "KGS", locked: false,
      units: [{ id: "u1", unit: "BAG", unitName: "Bag", quantity: "50", active: true, version: 1, createdAt: "2026-12-24T10:00:00Z", updatedAt: null }],
    });
    show({ "master.product": ["VIEW"] });
    await userEvent.click(await screen.findByRole("button", { name: "Other units of CEM-PPC" }));
    const dialog = screen.getByRole("dialog");
    expect(await within(dialog).findByText(/1 BAG =/)).toBeTruthy();
    expect(within(dialog).queryByRole("button", { name: "Add unit" })).toBeNull();
    expect(within(dialog).queryByRole("button", { name: "Change" })).toBeNull();
  });

  it("PM-03: adds an other unit, and a locked product offers no Change", async () => {
    server.on("GET", /\/masters\/products\?/, list(EDIT, [product({ linkedItems: 1, locked: true })]));
    server.on("GET", /\/masters\/products\/p-CEM\/units$/, {
      unit: "KGS", locked: true,
      units: [{ id: "u1", unit: "BOX", unitName: "Box", quantity: "25", active: true, version: 1, createdAt: "2026-12-24T10:00:00Z", updatedAt: null }],
    });
    server.replace("GET", /\/masters\/products\/choices$/, { ...choices, units: [...choices.units, { code: "BAG", name: "Bag" }] });
    server.on("POST", /\/masters\/products\/p-CEM\/units$/, { id: "u2", unit: "BAG", unitName: "Bag", quantity: "50", active: true, version: 1, createdAt: "2026-12-24T10:00:00Z", updatedAt: null }, 201);
    show({ "master.product": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: "Other units of CEM-PPC" }));
    const dialog = screen.getByRole("dialog");
    await within(dialog).findByText(/1 BOX =/);
    expect(within(dialog).queryByRole("button", { name: "Change" })).toBeNull();
    expect(within(dialog).getByRole("button", { name: "Make BOX inactive" })).toBeTruthy();
    await waitFor(() => expect(within(dialog).getByRole("option", { name: "BAG · Bag" })).toBeTruthy());
    expect(within(dialog).queryByRole("option", { name: "KGS · Kilograms" })).toBeNull();
    await userEvent.selectOptions(within(dialog).getByLabelText("Other unit"), "BAG");
    await userEvent.type(within(dialog).getByLabelText("KGS in 1 BAG"), "50");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ unit: "BAG", quantity: "50" });
  });

  it("PM-03: describes unit history entries in words", () => {
    expect(productChanges("master.product_unit_added", { unit: "BAG", quantity: "50", productUnit: "KGS" })).toEqual(["1 BAG = 50 KGS"]);
    expect(productChanges("master.product_unit_changed", { unit: "BAG", quantity: { from: "50", to: "49.5" }, active: false })).toEqual([
      "BAG", "quantity 50 to 49.5", "made inactive",
    ]);
  });
  it("PM-04: lists a product's codes and adds a barcode for one of its units", async () => {
    server.on("GET", /\/masters\/products\?/, list(EDIT, [product()]));
    server.on("GET", /\/masters\/products\/p-CEM\/codes$/, {
      unit: "KGS", units: ["KGS", "BAG"], types: ["barcode", "supplier", "oil_company", "mfms", "other"],
      codes: [{ id: "c1", type: "supplier", code: "ACC-PPC-50", unit: null, source: "ACC Limited", active: true, version: 1, createdAt: "2026-12-24T10:00:00Z", updatedAt: null }],
    });
    server.on("POST", /\/masters\/products\/p-CEM\/codes$/, { id: "c2", type: "barcode", code: "8901234567890", unit: "BAG", source: null, active: true, version: 1, createdAt: "2026-12-24T10:00:00Z", updatedAt: null }, 201);
    show({ "master.product": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: "Codes of CEM-PPC" }));
    const dialog = screen.getByRole("dialog");
    expect(await within(dialog).findByText("ACC-PPC-50")).toBeTruthy();
    expect(within(dialog).getByText(/per KGS · ACC Limited/)).toBeTruthy();
    await userEvent.type(within(dialog).getByLabelText("Code"), "8901234567890");
    await userEvent.selectOptions(within(dialog).getByLabelText("Unit it means"), "BAG");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add code" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ type: "barcode", code: "8901234567890", unit: "BAG", source: "" });
  });

  it("PM-04: view only shows codes without Add", async () => {
    server.on("GET", /\/masters\/products\?/, list(VIEW, [product()]));
    server.on("GET", /\/masters\/products\/p-CEM\/codes$/, { unit: "KGS", units: ["KGS"], types: ["barcode"], codes: [] });
    show({ "master.product": ["VIEW"] });
    await userEvent.click(await screen.findByRole("button", { name: "Codes of CEM-PPC" }));
    const dialog = screen.getByRole("dialog");
    expect(await within(dialog).findByText("No other code yet.")).toBeTruthy();
    expect(within(dialog).queryByRole("button", { name: "Add code" })).toBeNull();
    expect(productChanges("master.product_code_changed", { codeType: "barcode", otherCode: "8901", active: false })).toEqual(["Barcode 8901", "made inactive"]);
  });
  it("PM-05: adds an attribute with its values for one category", async () => {
    server.on("GET", /\/masters\/products\?/, list(EDIT, []));
    server.on("GET", /\/masters\/products\/attributes$/, { attributes: [], can: EDIT });
    server.replace("GET", /\/masters\/products\/choices$/, { ...choices, categories: [{ id: "c1", code: "CEMENT", name: "Cement", active: true }] });
    server.on("POST", /\/masters\/products\/attributes$/, { id: "a1", code: "GRADE", name: "Grade", category: null, active: true, version: 1, values: [], createdAt: "2026-12-24T10:00:00Z", updatedAt: null }, 201);
    show({ "master.product": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("radio", { name: "Attributes" }));
    await userEvent.click(await screen.findByRole("button", { name: /Add attribute/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "grade");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Grade");
    await waitFor(() => expect(within(dialog).getByRole("option", { name: "Cement" })).toBeTruthy());
    await userEvent.selectOptions(within(dialog).getByLabelText("For"), "c1");
    await userEvent.type(within(dialog).getByLabelText("Values"), "43, 53{enter}OPC 53");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add attribute" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ code: "GRADE", name: "Grade", categoryId: "c1", values: ["43", "53", "OPC 53"] });
  });

  it("PM-05: sets a product's value and sends only the changed attribute", async () => {
    const grade = {
      id: "a1", code: "GRADE", name: "Grade", category: null, active: true, version: 1, createdAt: "2026-12-24T10:00:00Z", updatedAt: null,
      values: [{ id: "v43", value: "43", active: true }, { id: "v53", value: "53", active: true }, { id: "vold", value: "33", active: false }],
    };
    server.on("GET", /\/masters\/products\?/, list(EDIT, [product()]));
    server.on("GET", /\/masters\/products\/p-CEM\/attributes$/, { attributes: [{ attribute: grade, valueId: "v43", value: "43" }] });
    server.on("PUT", /\/masters\/products\/p-CEM\/attributes$/, { attributes: [] });
    show({ "master.product": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: "Attributes of CEM-PPC" }));
    const dialog = screen.getByRole("dialog");
    const select = (await within(dialog).findByLabelText("Grade")) as HTMLSelectElement;
    expect(select.value).toBe("v43");
    expect(within(dialog).queryByRole("option", { name: "33" })).toBeNull();
    await userEvent.selectOptions(select, "v53");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ values: { a1: "v53" } });
    expect(productChanges("master.product_attributes_changed", { attributes: { GRADE: { from: "43", to: "53" }, QUALITY: { from: "Premium", to: "" } } })).toEqual([
      "GRADE 53", "QUALITY cleared",
    ]);
  });
  it("PM-06: an approver approves a product someone else sent, and never their own", async () => {
    server.on("GET", /\/masters\/products\?/, list(VIEW, [
      product({ approval: "pending", submittedBy: "Synthetic maker", approvedBy: null, approvedAt: null }),
      product({ id: "p-SUG", code: "SUGAR", name: "Sugar", approval: "pending", submittedBy: "Me", submittedByYou: true, approvedBy: null, approvedAt: null }),
    ], false, true));
    server.on("POST", /\/masters\/products\/p-CEM\/approve$/, product());
    show({ "master.product": ["VIEW", "APPROVE"] });
    const cem = (await screen.findByText("PPC Cement")).closest("[data-product]") as HTMLElement;
    expect(within(cem).getByText("Waiting for approval")).toBeTruthy();
    expect(within(cem).getByText(/sent by Synthetic maker/)).toBeTruthy();
    const sugar = screen.getByText("Sugar").closest("[data-product]") as HTMLElement;
    expect(within(sugar).getByText(/sent by you/)).toBeTruthy();
    expect(within(sugar).queryByRole("button", { name: /Approve/ })).toBeNull();
    await userEvent.click(within(cem).getByRole("button", { name: "Approve CEM-PPC" }));
    const dialog = screen.getByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ version: 2, reason: "" });
  });

  it("PM-06: a rejection carries a reason; the maker sends it again", async () => {
    server.on("GET", /\/masters\/products\?/, list(EDIT, [product({ approval: "rejected", rejectionReason: "HSN should be 252329", approvedBy: null, approvedAt: null })]));
    server.on("POST", /\/masters\/products\/p-CEM\/submit$/, product({ approval: "pending" }));
    show({ "master.product": ["VIEW", "CREATE", "EDIT"] });
    const row = (await screen.findByText("PPC Cement")).closest("[data-product]") as HTMLElement;
    expect(within(row).getByText("Rejected")).toBeTruthy();
    expect(within(row).getByText(/HSN should be 252329/)).toBeTruthy();
    expect(within(row).queryByRole("button", { name: /Approve/ })).toBeNull();
    await userEvent.click(within(row).getByRole("button", { name: "Send again" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ version: 2 });
  });

  it("D2.4: a sub-group chosen first selects its group, and the base unit may wait", async () => {
    server.replace("GET", /\/masters\/products\/choices$/, { ...choices, productGroups: [...choices.productGroups, { id: "g2", code: "FERT", name: "Fertilizer", active: true }],
      subGroups: [{ id: "s1", code: "UREA", name: "Urea", active: true, parentId: "g2" }] });
    server.on("GET", /\/masters\/products\?/, list(EDIT, []));
    server.on("POST", /\/masters\/products$/, { id: "p1", code: "UREA45" }, 201);
    show({ "master.product": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: /Add product/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "urea45");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Urea 45");
    await userEvent.type(within(dialog).getByLabelText(/HSN/), "3102");
    await waitFor(() => expect(within(dialog).getByRole("option", { name: "UREA · Urea" })).toBeTruthy());
    await userEvent.selectOptions(within(dialog).getByLabelText("GST rate"), "5");
    await userEvent.selectOptions(within(dialog).getByLabelText("Product sub-group"), "s1");
    expect((within(dialog).getByLabelText("Product group") as HTMLSelectElement).value).toBe("g2");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add product" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ productGroupId: "g2", productSubGroupId: "s1", unit: "" });
  });

  it("D2.4: each stock setting goes to its own contract endpoint, with the reason", async () => {
    server.on("GET", /\/masters\/products\?/, list(EDIT, [product({ allowNegativeStock: false, allowLooseSale: false, manufacturerRequired: false })]));
    server.on("GET", /\/products\/p-CEM\/manufacturers$/, { manufacturers: [], manufacturerRequired: false, unit: "KGS", canEdit: true });
    server.on("PUT", /\/products\/p-CEM\/loose-sale$/, { id: "p-CEM", allowLooseSale: true });
    show({ "master.product": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: "Stock settings of CEM-PPC" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getAllByText("No")).toHaveLength(3);
    await userEvent.click(within(dialog).getByLabelText("Allow Loose Sale"));
    await userEvent.type(within(dialog).getByLabelText("Reason"), "Counter sale");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save settings" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].path).toMatch(/\/products\/p-CEM\/loose-sale$/);
    expect(server.mutations()[0].body).toEqual({ allowLooseSale: true, reason: "Counter sale" });
  });
});

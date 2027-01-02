/**
 * PM-02: the Items screen with group products. A linked item shows its group product and keeps the
 * product's name, kind, HSN, GST rate and unit locked; a new item can be made from a group product.
 * Synthetic data only; the API is a test double that records each request.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import type { GroupProductChoice, Item } from "@/lib/inventory";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));

const { ItemsView } = await import("./items");

const item = (extra: Partial<Item> = {}): Item => ({
  id: "i1", code: "ITM001", name: "PPC Cement", kind: "goods", hsn: "2523", unit: "KGS", salePrice: "350.00", purchasePrice: "300.00",
  gstRate: "18.00", altUnit: "", altFactor: "", reorderLevel: "0.000", branchLevels: {}, isActive: true, onHand: "0.000", low: false, moved: false,
  product: null, createdAt: "2026-12-24T10:00:00Z", createdBy: "Synthetic admin", updatedAt: null, updatedBy: null, ...extra,
});
const sugar: GroupProductChoice = { id: "p-SUG", code: "SUGAR", name: "Sugar", kind: "goods", hsn: "1701", gstRate: "5.00", unit: "KGS" };

const list = (items: Item[]) => ({
  items, total: items.length, page: 1, pageSize: 50, lowCount: 0, stockAt: null,
  units: [{ code: "KGS", name: "Kilograms" }, { code: "NOS", name: "Numbers" }], gstRates: ["0.00", "5.00", "18.00", "28.00"],
  can: { create: true, edit: true, download: false, import: false, cost: true },
});

let server: ReturnType<typeof installServer>;

function show() {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["inventory"], permissions: { "inventory.item": ["VIEW", "CREATE", "EDIT"] } }) }}>
        <ItemsView />
      </Harness>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  server = installServer();
});

describe("Items and group products", () => {
  it("a linked item shows its group product and keeps the product's fields locked", async () => {
    server.on("GET", /\/inventory\/items\?/, list([item({ product: { id: "p-CEM", code: "CEM-PPC", name: "PPC Cement" } })]));
    server.on("PUT", /\/inventory\/items\/i1$/, {}, 204);
    show();
    expect(await screen.findByText("Group product CEM-PPC")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Edit PPC Cement" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/Linked to the group product CEM-PPC/)).toBeTruthy();
    for (const label of ["Name", "HSN code", "Unit", "GST rate"]) {
      expect((within(dialog).getByLabelText(label) as HTMLInputElement).disabled).toBe(true);
    }
    const sale = within(dialog).getByLabelText("Sale price") as HTMLInputElement;
    expect(sale.disabled).toBe(false);
    await userEvent.clear(sale);
    await userEvent.type(sale, "360");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ name: "PPC Cement", hsn: "2523", gstRate: "18.00", unit: "KGS", salePrice: "360" });
  });

  it("an item of the company only has no badge and its fields stay open", async () => {
    server.on("GET", /\/inventory\/items\?/, list([item()]));
    show();
    await screen.findByText("PPC Cement");
    expect(screen.queryByText(/Group product/)).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Edit PPC Cement" }));
    expect((within(screen.getByRole("dialog")).getByLabelText("Name") as HTMLInputElement).disabled).toBe(false);
  });

  it("makes a new item from a group product, sending the product and the company's prices", async () => {
    server.on("GET", /\/inventory\/items\/group-products/, { products: [sugar] });
    server.on("GET", /\/inventory\/items\?/, list([]));
    server.on("POST", /\/inventory\/items$/, { id: "i9", code: "ITM009" }, 201);
    show();
    await userEvent.click(await screen.findByRole("button", { name: /Add item/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.click(await within(dialog).findByRole("button", { name: /Sugar/ }));
    const name = within(dialog).getByLabelText("Name") as HTMLInputElement;
    expect(name.value).toBe("Sugar");
    expect(name.disabled).toBe(true);
    expect((within(dialog).getByLabelText("HSN code") as HTMLInputElement).value).toBe("1701");
    await userEvent.type(within(dialog).getByLabelText("Sale price"), "45");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add item" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ productId: "p-SUG", name: "Sugar", hsn: "1701", gstRate: "5.00", unit: "KGS", salePrice: "45" });
    expect(server.mutations()[0].key).toMatch(/^[0-9a-f-]{36}$/i);
  });

  it("offers no group product picker when the group has none left for this company", async () => {
    server.on("GET", /\/inventory\/items\/group-products/, { products: [] });
    server.on("GET", /\/inventory\/items\?/, list([]));
    show();
    await userEvent.click(await screen.findByRole("button", { name: /Add item/ }));
    const dialog = screen.getByRole("dialog");
    await waitFor(() => expect(server.calls.some((c) => c.path.includes("group-products"))).toBe(true));
    expect(within(dialog).queryByLabelText("Group product")).toBeNull();
    expect((within(dialog).getByLabelText("Name") as HTMLInputElement).disabled).toBe(false);
  });
});

/**
 * Duet D2.5 screens on Cursor's DC, GT and godown-stock routes: a godown transfer sends both
 * godowns, its lines and one request identity; godown stock marks what no move placed; a challan
 * is approved with its version. Synthetic data only.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
const { DeliveryChallansView, GodownStockView, GodownTransfersView } = await import("./godown");

const godowns = { godowns: [
  { id: "g1", branchId: "b-rn", code: "MAIN", name: "Main godown", active: true },
  { id: "g2", branchId: "b-rn", code: "YARD", name: "Back yard", active: true },
] };
const stockRow = { itemId: "i1", itemCode: "CEM", itemName: "Synthetic cement", unit: "BAG", productId: null, productCode: null, manufacturerId: null, linked: false,
  quantity: "40", negativeOpen: false, packedPacks: "0", looseQty: "40", allowLooseSale: true };

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
});

function wrap(node: ReactNode) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["inventory", "sales"], permissions: { "inventory.stock_transfer": ["VIEW", "CREATE", "APPROVE"], "inventory.stock_ledger": ["VIEW"], "sales.invoice": ["VIEW", "CREATE", "APPROVE"] } }) }}>
        {node}
      </Harness>
    </QueryClientProvider>,
  );
}

describe("godown screens", () => {
  it("saves a godown transfer with both godowns and one request identity", async () => {
    server.on("GET", /\/places\/godowns\?/, godowns);
    server.on("GET", /\/inventory\/godown-transfers$/, { transfers: [] });
    server.on("GET", /\/inventory\/product-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", purpose: "transfer", rows: [stockRow] });
    server.on("GET", /\/inventory\/maker-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", rows: [
      { itemId: "i1", manufacturerId: null, packId: null, godownId: "g1", quantity: "40", unassigned: true },
    ] });
    server.on("POST", /\/inventory\/godown-transfers$/, { id: "t1", version: 1 }, 201);
    server.on("GET", /\/pick-options\/i1$/, { itemId: "i1", unit: "BAG", productId: null, manufacturerRequired: false, manufacturers: [], units: [{ code: "BAG", name: "BAG", factor: "1", source: "item" }] });
    wrap(<GodownTransfersView />);
    await screen.findAllByRole("option", { name: "MAIN · Main godown" });
    await userEvent.selectOptions(screen.getByLabelText("From godown"), "g1");
    await userEvent.selectOptions(screen.getByLabelText("To godown"), "g2");
    await userEvent.click(screen.getByRole("button", { name: "Pick from stock" }));
    await waitFor(() => expect(document.querySelector('[data-item="CEM"]')).toBeTruthy());
    const r = document.querySelector('[data-item="CEM"]') as HTMLElement;
    expect(r.textContent).toContain("Unassigned 40");
    expect(server.calls.some((c) => c.path.includes("maker-stock?") && c.path.includes("godown=g1"))).toBe(true);
    await userEvent.click(within(r).getByRole("button", { name: "Choose" }));
    await userEvent.type(await screen.findByLabelText("Quantity"), "10");
    await userEvent.click(screen.getByRole("button", { name: "Add line" }));
    await userEvent.click(screen.getByRole("button", { name: "Save transfer" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    const m = server.mutations()[0];
    expect(m.body).toMatchObject({ fromGodownId: "g1", toGodownId: "g2", lines: [{ itemId: "i1", quantity: "10", manufacturerId: null, packId: null }] });
    expect(m.key).toBeTruthy();
  });

  it("marks stock that no move placed in a godown", async () => {
    server.on("GET", /\/inventory\/godown-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", rows: [
      { itemId: "i1", itemCode: "CEM", itemName: "Synthetic cement", godownId: "g1", godownCode: "MAIN", quantity: "30", unassigned: false },
      { itemId: "i1", itemCode: "CEM", itemName: "Synthetic cement", godownId: null, godownCode: null, quantity: "10", unassigned: true },
    ] });
    wrap(<GodownStockView />);
    const placed = (await screen.findAllByText("CEM · Synthetic cement"))[0].closest("tr") as HTMLElement;
    expect(placed.textContent).toContain("MAIN");
    const loose = document.querySelector('[data-row="CEM/none"]') as HTMLElement;
    expect(loose.textContent).toContain("Not placed");
    expect(loose.textContent).toContain("10");
  });

  it("saves a challan line with the picked manufacturer and pack", async () => {
    server.on("GET", /\/places\/godowns\?/, godowns);
    server.on("GET", /\/sales\/delivery-challans$/, { challans: [] });
    server.on("GET", /\/sales\/invoices\/customers\?/, { items: [{ id: "cu1", code: "CU1", name: "Synthetic customer" }] });
    server.on("GET", /\/inventory\/product-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", purpose: "sale", rows: [stockRow] });
    server.on("GET", /\/inventory\/maker-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", rows: [
      { itemId: "i1", manufacturerId: "m1", packId: "k1", godownId: null, quantity: "40", unassigned: false },
    ] });
    server.on("GET", /\/pick-options\/i1$/, { itemId: "i1", unit: "BAG", productId: "p1", manufacturerRequired: true,
      manufacturers: [{ id: "m1", code: "MKA", name: "Maker A", packs: [{ id: "k1", code: "BAG1", name: "Bag", quantity: "1", unit: "BAG", itemQuantity: "1" }] }],
      units: [{ code: "BAG", name: "BAG", factor: "1", source: "item" }] });
    server.on("POST", /\/sales\/delivery-challans$/, { id: "dc1", version: 1 }, 201);
    wrap(<DeliveryChallansView />);
    await userEvent.type(await screen.findByLabelText("Customer"), "CU");
    await userEvent.click(await screen.findByText("Synthetic customer"));
    await userEvent.click(screen.getByRole("button", { name: "Pick from stock" }));
    await waitFor(() => expect(document.querySelector('[data-item="CEM"]')).toBeTruthy());
    const r = document.querySelector('[data-item="CEM"]') as HTMLElement;
    await userEvent.click(within(r).getByRole("button", { name: "Choose" }));
    await screen.findByLabelText("Pack");
    expect((screen.getByLabelText("Manufacturer (required)") as HTMLSelectElement).value).toBe("m1");
    expect((screen.getByLabelText("Pack") as HTMLSelectElement).value).toBe("k1");
    await userEvent.clear(screen.getByLabelText("Packs"));
    await userEvent.type(screen.getByLabelText("Packs"), "4");
    await userEvent.click(screen.getByRole("button", { name: "Add line" }));
    await userEvent.click(screen.getByRole("button", { name: "Save challan" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ customerId: "cu1", lines: [{ itemId: "i1", quantity: "4", manufacturerId: "m1", packId: "k1" }] });
  });

  it("approves a draft challan with its version", async () => {
    server.on("GET", /\/places\/godowns\?/, godowns);
    server.on("GET", /\/sales\/delivery-challans$/, { challans: [{ id: "c1", status: "draft", number: null, version: 3, branchId: "b-rn", customerId: "cu1", challanDate: "2026-06-15" }] });
    server.on("POST", /\/sales\/delivery-challans\/c1\/approve$/, { id: "c1", number: "RNDC2627000001" });
    wrap(<DeliveryChallansView />);
    const row = (await screen.findByText("Draft", { selector: "td" })).closest("tr") as HTMLElement;
    await userEvent.click(within(row).getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ version: 3 });
  });
});

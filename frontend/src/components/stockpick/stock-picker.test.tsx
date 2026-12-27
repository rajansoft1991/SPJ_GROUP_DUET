/**
 * Duet D2.4/D2.5 on Cursor's stock contracts: the outward picker shows the branch's stock with its
 * packed and loose split, a manufacturer's pack fills the base quantity exactly, and opening packs
 * sends one request identity. Synthetic data only.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
const { PackOpeningView, StockPicker, convertQuantity, packQuantity } = await import("./stock-picker");

const row = { itemId: "i1", itemCode: "UREA", itemName: "Synthetic urea", unit: "KGS", productId: "p1", productCode: "P-UREA", manufacturerId: null, linked: true,
  quantity: "900", negativeOpen: false, packedPacks: "18", looseQty: "0", allowLooseSale: false };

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
        extra={{ perms: perms(sdfa, { modules: ["inventory"], permissions: { "inventory.stock_ledger": ["VIEW"], "inventory.stock_adjustment": ["VIEW", "CREATE"] } }) }}>
        {node}
      </Harness>
    </QueryClientProvider>,
  );
}

describe("stock picker", () => {
  it("multiplies packs exactly", () => {
    expect(packQuantity("50", "3")).toBe("150");
    expect(packQuantity("0.045", "7")).toBe("0.315");
    expect(packQuantity("45", "0")).toBeNull();
    expect(packQuantity("45", "1.5")).toBeNull();
  });

  const options = {
    itemId: "i1", unit: "KGS", productId: "p1", manufacturerRequired: true,
    manufacturers: [{ id: "m1", code: "IFFCO", name: "IFFCO", packs: [
      { id: "k50", code: "BAG50", name: "Bag 50 kg", quantity: "50", unit: "KGS", itemQuantity: "50" },
      { id: "g500", code: "PKT500", name: "Packet 500 g", quantity: "500", unit: "GMS", itemQuantity: "0.5" },
    ] }],
    units: [{ code: "KGS", name: "KGS", factor: "1", source: "item" }, { code: "GMS", name: "Gram", factor: "0.001", source: "dimension" }],
  };

  it("needs the approved manufacturer and fills the exact quantity from its pack", async () => {
    server.on("GET", /\/inventory\/product-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", purpose: "sale", rows: [row] });
    server.on("GET", /\/pick-options\/i1$/, options);
    const onPick = vi.fn();
    wrap(<StockPicker branchId="b-rn" asOf="2026-06-15" purpose="sale" onPick={onPick} onClose={() => {}} />);
    const r = (await screen.findByText("Synthetic urea")).closest("[data-item]") as HTMLElement;
    expect(r.textContent).toContain("900 KGS");
    expect(r.textContent).toContain("Whole packs only");
    expect(server.calls[0].path).toContain("branch=b-rn&purpose=sale&asOf=2026-06-15");
    await userEvent.click(within(r).getByRole("button", { name: "Choose" }));
    // Manufacturer Required: no line until one is chosen.
    await userEvent.type(await screen.findByLabelText("Quantity"), "10");
    expect(screen.getByTestId("line-result").textContent).toContain("needs one");
    expect((screen.getByRole("button", { name: "Add line" }) as HTMLButtonElement).disabled).toBe(true);
    await userEvent.selectOptions(screen.getByLabelText("Manufacturer (required)"), "m1");
    await userEvent.selectOptions(screen.getByLabelText("Pack"), "k50");
    await userEvent.clear(screen.getByLabelText("Packs"));
    await userEvent.type(screen.getByLabelText("Packs"), "3");
    expect(screen.getByTestId("line-result").textContent).toBe("Line quantity: 150 KGS");
    await userEvent.click(screen.getByRole("button", { name: "Add line" }));
    expect(onPick).toHaveBeenCalledWith({ row, quantity: "150", note: "IFFCO, 3 × Bag 50 kg", manufacturerId: "m1", packId: "k50" });
  });

  it("converts 500 g to 0.5 kg exactly and refuses what does not fit 3 decimals", async () => {
    server.on("GET", /\/inventory\/product-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", purpose: "inward", rows: [{ ...row, quantity: "0" }] });
    server.on("GET", /\/pick-options\/i1$/, options);
    const onPick = vi.fn();
    wrap(<StockPicker branchId="b-rn" purpose="inward" onPick={onPick} onClose={() => {}} />);
    const r = (await screen.findByText("Synthetic urea")).closest("[data-item]") as HTMLElement;
    expect(r.textContent).toContain("0 KGS");
    await userEvent.click(within(r).getByRole("button", { name: "Choose" }));
    await userEvent.selectOptions(await screen.findByLabelText("Manufacturer (required)"), "m1");
    await userEvent.selectOptions(screen.getByLabelText("In unit"), "GMS");
    await userEvent.type(screen.getByLabelText("Quantity"), "0.5");
    expect(screen.getByTestId("line-result").textContent).toContain("does not convert exactly");
    expect((screen.getByRole("button", { name: "Add line" }) as HTMLButtonElement).disabled).toBe(true);
    await userEvent.clear(screen.getByLabelText("Quantity"));
    await userEvent.type(screen.getByLabelText("Quantity"), "500");
    expect(screen.getByTestId("line-result").textContent).toBe("Line quantity: 0.5 KGS");
    await userEvent.click(screen.getByRole("button", { name: "Add line" }));
    expect(onPick).toHaveBeenCalledWith({ row: { ...row, quantity: "0" }, quantity: "0.5", note: "IFFCO, 500 GMS", manufacturerId: "m1", packId: null });
  });
});

describe("exact quantities", () => {
  it("multiplies exactly and never rounds", () => {
    expect(convertQuantity("500", "0.001")).toBe("0.5");
    expect(convertQuantity("1", "0.001")).toBe("0.001");
    expect(convertQuantity("0.5", "0.001")).toBeNull();
    expect(convertQuantity("3", "45")).toBe("135");
    expect(packQuantity("0.5", "3")).toBe("1.5");
    expect(packQuantity("0.5", "1.5")).toBeNull();
  });
});

describe("opening packs", () => {
  it("sends one request identity and keeps it for a retry", async () => {
    server.on("GET", /\/inventory\/product-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", purpose: "inward", rows: [row] });
    server.on("GET", /\/inventory\/pack-conversions$/, { conversions: [] });
    server.on("POST", /\/inventory\/pack-conversions$/, { error: { code: "error", message: "Try again." } }, 500);
    wrap(<PackOpeningView />);
    await screen.findByRole("option", { name: "UREA · Synthetic urea" });
    await userEvent.selectOptions(screen.getByLabelText("Item"), "i1");
    await userEvent.type(screen.getByLabelText("Packs"), "2");
    await userEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    await userEvent.click(screen.getByRole("button", { name: "Confirm" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(2));
    const [a, b] = server.mutations();
    expect(a.body).toEqual({ branchId: expect.any(String), itemId: "i1", kind: "break", packs: "2" });
    expect(a.key).toBeTruthy();
    expect(b.key).toBe(a.key);
  });
});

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
import { installServer, type Call } from "@/test/server";
import { matchesSearch } from "@/lib/search";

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
    server.on("GET", /\/inventory\/maker-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", rows: [
      { itemId: "i1", manufacturerId: "m1", packId: "k50", godownId: null, quantity: "900", unassigned: false },
    ] });
    server.on("GET", /\/pick-options\/i1$/, options);
    const onPick = vi.fn();
    wrap(<StockPicker branchId="b-rn" asOf="2026-06-15" purpose="sale" onPick={onPick} onClose={() => {}} />);
    await waitFor(() => expect(document.querySelector('[data-item="UREA"]')).toBeTruthy());
    const r = document.querySelector('[data-item="UREA"]') as HTMLElement;
    expect(r.textContent).toContain("900 KGS");
    expect(r.textContent).toContain("Whole packs only");
    expect(server.calls.some((c) => c.path.includes("product-stock?") && c.path.includes("branch=b-rn&purpose=sale&asOf=2026-06-15"))).toBe(true);
    expect(server.calls.some((c) => c.path.includes("maker-stock?") && c.path.includes("branch=b-rn") && c.path.includes("asOf=2026-06-15"))).toBe(true);
    await userEvent.click(within(r).getByRole("button", { name: "Choose" }));
    // One manufacturer and one pack with stock are taken at once.
    await screen.findByLabelText("Pack");
    expect((screen.getByLabelText("Manufacturer (required)") as HTMLSelectElement).value).toBe("m1");
    expect((screen.getByLabelText("Pack") as HTMLSelectElement).value).toBe("k50");
    await userEvent.clear(screen.getByLabelText("Packs"));
    await userEvent.type(screen.getByLabelText("Packs"), "3");
    expect(screen.getByTestId("line-result").textContent).toBe("Line quantity: 150 KGS");
    await userEvent.click(screen.getByRole("button", { name: "Add line" }));
    expect(onPick).toHaveBeenCalledWith({ row, quantity: "150", note: "IFFCO, 3 × Bag 50 kg", manufacturerId: "m1", packId: "k50", godownId: null, godownName: "Not placed" });
  });

  it("converts 500 g to 0.5 kg exactly and refuses what does not fit 3 decimals", async () => {
    server.on("GET", /\/inventory\/product-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", purpose: "inward", rows: [{ ...row, quantity: "0" }] });
    server.on("GET", /\/pick-options\/i1$/, options);
    const onPick = vi.fn();
    wrap(<StockPicker branchId="b-rn" purpose="inward" onPick={onPick} onClose={() => {}} />);
    await waitFor(() => expect(document.querySelector('[data-item="UREA"]')).toBeTruthy());
    const r = document.querySelector('[data-item="UREA"]') as HTMLElement;
    expect(r.textContent).toContain("0 KGS");
    await userEvent.click(within(r).getByRole("button", { name: "Choose" }));
    await screen.findByLabelText("Manufacturer (required)");
    expect((screen.getByLabelText("Manufacturer (required)") as HTMLSelectElement).value).toBe("m1");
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

  it("shows two manufacturers, packs and godowns, and never gives unassigned stock to a manufacturer", async () => {
    const urea = { ...row, quantity: "160" };
    const dap = { itemId: "i2", itemCode: "DAP", itemName: "Synthetic DAP", unit: "KGS", productId: "p2", productCode: "P-DAP", manufacturerId: null, linked: true,
      quantity: "50", negativeOpen: false, packedPacks: "2", looseQty: "0", allowLooseSale: false };
    server.on("GET", /\/inventory\/product-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", purpose: "sale", rows: [urea, dap] });
    server.on("GET", /\/inventory\/maker-stock\?/, (call: Call) => {
      const godown = new URL(call.path, "http://local").searchParams.get("godown");
      const rows = [
        { itemId: "i1", manufacturerId: "m1", packId: "k50", godownId: "g1", quantity: "100", unassigned: false },
        { itemId: "i2", manufacturerId: "m2", packId: "k25", godownId: "g2", quantity: "50", unassigned: false },
        { itemId: "i1", manufacturerId: null, packId: null, godownId: "g1", quantity: "10", unassigned: true },
      ];
      return { branchId: "b-rn", asOf: "2026-06-15", rows: godown ? rows.filter((x) => x.godownId === godown) : rows };
    });
    server.on("GET", /\/pick-options\/i1$/, {
      itemId: "i1", unit: "KGS", productId: "p1", manufacturerRequired: true,
      manufacturers: [
        { id: "m1", code: "IFFCO", name: "IFFCO", packs: [{ id: "k50", code: "BAG50", name: "Bag 50 kg", quantity: "50", unit: "KGS", itemQuantity: "50" }] },
        { id: "m2", code: "KRIBHCO", name: "KRIBHCO", packs: [{ id: "k25", code: "BAG25", name: "Bag 25 kg", quantity: "25", unit: "KGS", itemQuantity: "25" }] },
      ],
      units: [{ code: "KGS", name: "KGS", factor: "1", source: "item" }],
    });
    server.on("GET", /\/pick-options\/i2$/, {
      itemId: "i2", unit: "KGS", productId: "p2", manufacturerRequired: true,
      manufacturers: [
        { id: "m2", code: "KRIBHCO", name: "KRIBHCO", packs: [{ id: "k25", code: "BAG25", name: "Bag 25 kg", quantity: "25", unit: "KGS", itemQuantity: "25" }] },
      ],
      units: [{ code: "KGS", name: "KGS", factor: "1", source: "item" }],
    });
    wrap(<StockPicker branchId="b-rn" asOf="2026-06-15" purpose="sale" godownId="g1" onPick={() => {}} onClose={() => {}} />);
    await waitFor(() => expect(document.querySelector('[data-item="UREA"]')).toBeTruthy());
    const ureaRow = document.querySelector('[data-item="UREA"]') as HTMLElement;
    expect(ureaRow.textContent).toContain("IFFCO Bag 50 kg 100");
    expect(ureaRow.textContent).toContain("Unassigned 10");
    expect(ureaRow.textContent).toContain("110 KGS");
    expect(document.querySelector('[data-item="DAP"]')).toBeNull();
    expect(server.calls.some((c) => c.path.includes("maker-stock?") && c.path.includes("godown=g1"))).toBe(true);
    await userEvent.click(within(ureaRow).getByRole("button", { name: "Choose" }));
    expect((await screen.findByTestId("unassigned-stock")).textContent).toContain("Unassigned: 10 KGS");
    expect((screen.getByLabelText("Manufacturer (required)") as HTMLSelectElement).value).toBe("");
    expect(screen.queryByRole("option", { name: /KRIBHCO/ })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Manufacturer first" }));
    expect(await screen.findByRole("button", { name: /IFFCO · 100/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: /Unassigned · 10/ })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /KRIBHCO/ })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: /Unassigned · 10/ }));
    await waitFor(() => expect(document.querySelector('[data-item="UREA"]')).toBeTruthy());
    await userEvent.click(within(document.querySelector('[data-item="UREA"]') as HTMLElement).getByRole("button", { name: "Choose" }));
    expect(await screen.findByText(/Unassigned stock is not a manufacturer's stock/)).toBeTruthy();
    expect(screen.queryByLabelText("Manufacturer (required)")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Item first" }));
    await waitFor(() => expect(document.querySelector('[data-item="UREA"]')).toBeTruthy());
    await userEvent.click(within(document.querySelector('[data-item="UREA"]') as HTMLElement).getByRole("button", { name: "Choose" }));
    await userEvent.selectOptions(await screen.findByLabelText("Manufacturer (required)"), "m1");
    expect((screen.getByLabelText("Pack") as HTMLSelectElement).value).toBe("k50");
  });

  it("hides goods with no godown stock, shows them disabled while searching, lists services, and offers only stocked godowns", async () => {
    const rice = { itemId: "i3", itemCode: "RICE", itemName: "Basmati rice", unit: "BAG", productId: null, productCode: null, manufacturerId: null, linked: false,
      quantity: "0", negativeOpen: false, packedPacks: "0", looseQty: "0", allowLooseSale: true };
    server.on("GET", /\/inventory\/product-stock\?/, (call: Call) => {
      const purpose = new URL(call.path, "http://local").searchParams.get("purpose");
      return { branchId: "b-rn", asOf: "2026-06-15", purpose, rows: purpose === "inward" ? [row, rice] : [row] };
    });
    server.on("GET", /\/inventory\/maker-stock\?/, { branchId: "b-rn", asOf: "2026-06-15", rows: [
      { itemId: "i1", manufacturerId: "m1", packId: "k50", godownId: "g1", quantity: "900", unassigned: false },
    ] });
    server.on("GET", /\/inventory\/godown-stock\?/, { rows: [
      { itemId: "i1", godownId: "g1", godownCode: "MAIN", quantity: "900", unassigned: false },
      { itemId: "i1", godownId: "g2", godownCode: "YARD", quantity: "0", unassigned: false },
      { itemId: "i3", godownId: "g1", godownCode: "MAIN", quantity: "0", unassigned: false },
    ] });
    server.on("GET", /\/places\/godowns\?/, { godowns: [
      { id: "g1", code: "MAIN", name: "Main godown", active: true },
      { id: "g2", code: "YARD", name: "Back yard", active: true },
    ] });
    server.on("GET", /\/sales\/invoices\/items\?q=/, (call: Call) => {
      const q = new URL(call.path, "http://local").searchParams.get("q") ?? "";
      const items = [
        { id: "i1", code: "UREA", name: "Synthetic urea", unit: "KGS", hsn: "3102", kind: "goods" },
        { id: "i3", code: "RICE", name: "Basmati rice", unit: "BAG", hsn: "1006", kind: "goods" },
        { id: "s1", code: "SRV", name: "Freight and handling", unit: "JOB", hsn: "9965", kind: "service" },
      ];
      return { items: items.filter((it) => matchesSearch(q, { code: it.code, name: it.name, digits: it.hsn })) };
    });
    server.on("GET", /\/pick-options\/i1$/, options);
    server.on("GET", /\/pick-options\/i3$/, { itemId: "i3", unit: "BAG", productId: null, manufacturerRequired: false, manufacturers: [{ id: "m9", code: "NONE", name: "No stock mills", packs: [] }], units: [{ code: "BAG", name: "BAG", factor: "1", source: "item" }] });
    server.on("GET", /\/pick-options\/s1$/, { itemId: "s1", unit: "JOB", productId: null, manufacturerRequired: false, manufacturers: [], units: [{ code: "JOB", name: "JOB", factor: "1", source: "item" }] });
    const onPick = vi.fn();
    wrap(<StockPicker branchId="b-rn" asOf="2026-06-15" purpose="sale" onPick={onPick} onClose={() => {}} />);
    await waitFor(() => expect(document.querySelector('[data-item="UREA"]')).toBeTruthy());
    expect(document.querySelector('[data-item="RICE"]')).toBeNull();
    expect(await screen.findByText("Freight and handling")).toBeTruthy();
    await userEvent.type(screen.getByLabelText("Search stock"), "Basmati");
    const riceRow = await waitFor(() => {
      const found = document.querySelector('[data-item="RICE"]') as HTMLElement | null;
      expect(found).toBeTruthy();
      return found as HTMLElement;
    });
    expect(riceRow.textContent).toContain("No godown stock");
    expect((within(riceRow).getByRole("button", { name: "Choose" }) as HTMLButtonElement).disabled).toBe(true);
    await userEvent.clear(screen.getByLabelText("Search stock"));
    await userEvent.click(within(document.querySelector('[data-item="UREA"]') as HTMLElement).getByRole("button", { name: "Choose" }));
    const godown = await screen.findByLabelText("Godown");
    expect(godown.textContent).toContain("Main godown · 900 KGS");
    expect(godown.textContent).not.toContain("Back yard");
    await userEvent.click(screen.getByRole("button", { name: "Manufacturer first" }));
    expect(await screen.findByRole("button", { name: /IFFCO · 900/ })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /No stock mills/ })).toBeNull();
    await userEvent.type(screen.getByLabelText("Search stock"), "No stock");
    expect((await screen.findByRole("button", { name: "No stock mills" }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText("This manufacturer has no item with godown stock.")).toBeTruthy();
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

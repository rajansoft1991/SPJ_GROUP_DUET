/**
 * H&T (local demo): the rake screen shows the server's close check and the vendor's bill counted the
 * way the contract bills (bags, tonne-km), offers Close only to the approver, and saves a truck with
 * its vehicle and Distance Master route. Synthetic data only.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({ useParams: () => ({ jobId: "j1" }) }));
const { HandlingRakeView } = await import("./handling");

const job = {
  id: "j1", no: 7, branchId: "b1", contractId: "c1", contract: "VCEM Cement", customerId: "v1", customer: "Synthetic cement company", siteId: "rp2", site: "RP2 Synthetic siding",
  rrNo: "RR-SYN-2001", placedAt: "2026-12-28T04:00:00Z", releasedAt: null, freeHours: 7, hoursAtSiding: null, lateHours: null, status: "open", cancelReason: null,
  closedBy: null, invoiceId: null, invoiceNo: null, invoiceTotal: null, version: 3,
  wagons: [{ id: "w1", wagonNo: "BCN-201", goods: "Cement", rrQty: "64.000", rrBags: 1280, direct: "64.000", indirect: "0.000", balance: "0.000" },
    { id: "w2", wagonNo: "BCN-202", goods: "Cement", rrQty: "64.000", rrBags: 1280, direct: "0.000", indirect: "64.000", balance: "0.000" }],
  unloads: [{ id: "u1", date: "2026-12-28", wagonId: "w2", wagonNo: "BCN-202", goods: "Cement", gangId: "g2", gang: "G2 Gang 2", operation: "indirect", quantity: "64.000", bags: 1280, wages: "1920.00", wageRate: "1.50", wageBasis: "BAG", labourEntryNo: null }],
  loads: [],
  position: [{ goods: "Cement", rrQty: "128.000", direct: "64.000", indirect: "64.000", inWagons: "0.000", fromWagon: "0.000", fromPlatform: "0.000", onPlatform: "64.000", directOpen: "64.000", toGodown: "0.000", toParty: "0.000" }],
  bill: [{ kind: "indirect", service: "Indirect unloading", basis: "BAG", quantity: "1280.000", rate: "4.50", amount: "5760.00", rcm: false }],
  transportInvoiceId: null, transportInvoiceNo: null, transportInvoiceTotal: null, transportGst: "rcm",
  railwayCharges: [{ id: "rc1", kind: "demurrage", date: "2026-12-28", units: "2", period: "3.5", rate: "150", amount: "1050.00", circular: "Synthetic circular 1/2026", receiptNo: "MR-1", purchaseBillNo: "HTR1PI2627000005", entryNo: "HTR1/HRC/R7-1" }],
  railwayAmount: "1050.00", hire: "0.00", otherExpensesAmount: "950.00", damagedBags: 0, transitShort: "0.000", extras: [],
  otherExpenses: [{ id: "x1", date: "2026-12-28", party: "SJCB Synthetic loader owner", item: "Loader hire", description: "JCB loader", quantity: "1", rate: "950.00", amount: "950.00", purchaseBillNo: "HTR1PI2627000006", entryNo: "HTR1/HOX/R7-1", cancelReason: null }],
  amount: "5760.00", wages: "1920.00", problems: ["Cement: 64.000 MT is still on the platform.", "Enter when the rake was released."],
  rack: { refNo: "RR00000007", seqNo: "HTR1/7/26-27", rakeDate: "2026-12-28", daNo: "26JD0042", daDate: "2026-12-27", rrDate: "2026-12-28", crrNo: null, crrDate: null, wagonCount: 21,
    rakeTypeId: "rt1", rakeType: "01-21 Wagon", demurrageTypeId: null, demurrageType: null, demurrageHours: "5.00", wharfageHours: "0.00", demurrageAmount: "16538.00", wharfageAmount: "0.00",
    customerAddress: "1 Synthetic Road, Ranchi", crrFile: null,
    products: [{ id: "p1", itemId: "i1", item: "SUREA Synthetic Neem Urea (45 Kg)", manufacturerId: null, manufacturer: null, packingSizeId: null, pack: null, unit: "KGS", batchDate: "2026-12-28",
      quantity: "29642.000", altQuantity: "1333.890", wagons: 20, version: 1 }],
    productTotal: { quantity: "29642.000", altQuantity: "1333.890", wagons: 20 } },
};
const setup = {
  services: [], sites: [{ id: "rp2", code: "RP2", name: "Synthetic siding", kind: "rake_point", active: true }, { id: "wh1", code: "WH1", name: "Synthetic warehouse", kind: "warehouse", active: true }],
  gangTypes: [], gangs: [], labourRates: [], settings: null,
  contracts: [{ id: "c1", code: "VCEM", name: "Cement", customerId: "v1", customer: "Synthetic cement company", validFrom: "2026-04-01", validTo: null, freeHours: 7, transportGst: "rcm", active: true, rates: [] }],
  rakeLookups: [{ id: "rt1", kind: "rake_type", name: "01-21 Wagon", active: true }, { id: "dt1", kind: "demurrage_type", name: "Round O Clock DC", active: true }],
  goodsItems: [{ id: "i1", name: "SUREA Synthetic Neem Urea (45 Kg)" }], transporters: [], truckRates: [], suppliers: [], serviceItems: [],
  vehicles: [{ id: "t1", vehicleNo: "JH02AB1001", kind: "own", owner: null, capacity: "30", active: true, transporter: null, transporterId: null, party: null }],
  distances: [{ id: "d1", fromSiteId: "rp2", from: "RP2 Synthetic siding", toSiteId: "wh1", to: "WH1 Synthetic warehouse", km: "18", active: true }],
};

const byId = (id: string) => document.getElementById(id) as HTMLElement;
let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
});

function show(permissions: Record<string, string[]>) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["handling"], permissions: permissions as never }) }}>
        <HandlingRakeView jobId="j1" />
      </Harness>
    </QueryClientProvider>,
  );
}

describe("H&T rake", () => {
  it("shows the close check, the bill by the bag and saves a truck on a route", async () => {
    server.on("GET", /\/handling\/jobs\/j1$/, job);
    server.on("GET", /\/handling\/setup\?branch=b1$/, setup);
    server.on("POST", /\/handling\/jobs\/j1\/loads$/, { id: "l1" }, 201);
    show({ "handling.job": ["VIEW", "EDIT", "APPROVE"] });
    expect(await screen.findByText("Cement: 64.000 MT is still on the platform.")).toBeTruthy();
    expect(screen.getByText("1280.000 bags")).toBeTruthy();
    expect(document.querySelector("[data-profit]")?.textContent).toContain("1840.00");
    expect(screen.getByRole("button", { name: "Close Rack" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Bill the vendor" })).toBeNull();
    // The detailed entries (under the rack's popups): the gang's wage by the bag, railway charges, the rake's other costs.
    expect(screen.getByText("₹1.50 a bag")).toBeTruthy();
    expect(screen.getByText("Synthetic circular 1/2026")).toBeTruthy();
    expect(screen.getByText("HTR1PI2627000005")).toBeTruthy();
    expect(screen.getAllByText("Other costs of the rake").length).toBe(2);
    expect(screen.getByText("JCB loader")).toBeTruthy();
    // A truck on a route.
    await waitFor(() => expect(byId("al-goods")).toBeTruthy());
    await userEvent.selectOptions(byId("al-goods"), "Cement");
    await userEvent.selectOptions(byId("al-src"), "platform");
    await userEvent.type(byId("al-qty"), "25");
    await userEvent.selectOptions(byId("al-gd"), "wh1");
    await waitFor(() => expect(screen.getByRole("option", { name: "JH02AB1001" })).toBeTruthy());
    await userEvent.selectOptions(byId("al-veh"), "t1");
    await userEvent.selectOptions(byId("al-route"), "d1");
    await userEvent.click(screen.getByRole("button", { name: "Save truck" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    const body = server.mutations()[0].body;
    expect(body).toMatchObject({ goods: "Cement", source: "platform", quantity: "25", toKind: "godown", godownId: "wh1", vehicleId: "t1", distanceId: "d1", transport: true });
  });

  it("shows Rack Details and saves them with the product line", async () => {
    server.on("GET", /\/handling\/jobs\/j1$/, job);
    server.on("GET", /\/handling\/setup\?branch=b1$/, setup);
    server.on("PUT", /\/handling\/jobs\/j1\/rack$/, null, 204);
    server.on("POST", /\/handling\/jobs\/j1\/products$/, { id: "p2" }, 201);
    show({ "handling.job": ["VIEW", "EDIT"] });
    expect(await screen.findByText("Rack Details")).toBeTruthy();
    expect(document.querySelector("[data-rack-bar]")?.textContent).toContain("HTR1/7/26-27");
    expect((byId("rd-ref") as HTMLInputElement).value).toBe("RR00000007");
    expect(document.querySelector("[data-product-total]")?.textContent).toContain("1333.890");
    await waitFor(() => expect(screen.getByRole("option", { name: "Round O Clock DC" })).toBeTruthy());
    await userEvent.selectOptions(byId("rd-demurrageTypeId"), "dt1");
    await userEvent.clear(byId("rd-crrNo"));
    await userEvent.type(byId("rd-crrNo"), "CJRN20000325");
    await userEvent.click(screen.getByRole("button", { name: "Update Rack" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ customerId: "v1", siteId: "rp2", crrNo: "CJRN20000325", demurrageTypeId: "dt1", wagonCount: 21, version: 3, placedAt: "2026-12-28T09:30:00+05:30" });
    await userEvent.selectOptions(byId("rp-item"), "i1");
    await userEvent.type(byId("rp-qty"), "100");
    await userEvent.type(byId("rp-wag"), "1");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(2));
    expect(server.mutations()[1].body).toMatchObject({ itemId: "i1", quantity: "100", wagons: 1 });
  });

  it("enters a wagon and a local movement challan in the popups", async () => {
    const rackJob = { ...job, rack: { ...job.rack, wagonEntries: [], distributions: [], adminCharges: [],
      challans: [{ id: "c1", movement: "local", challanNo: "LMV01", manualNo: "1922/26-27", date: "2026-12-28", productId: "p1", product: "Synthetic Neem Urea (45 Kg)", quantity: "320.000",
        altQuantity: "14.400", vehicleId: null, truckNo: "BR09504", transporterId: "t9", transporter: "Synthetic Chetna Enterprises", warehouseId: "wh1", warehouse: "Synthetic warehouse",
        godownId: "gd1", godown: "Bazar Samiti (WH1)", shortage: "0.000", excess: "0.000", total: "320.000", gangId: null, gang: null, remarks: null, whPartyId: null, whParty: null,
        consigneeId: null, consignee: null, consignorId: null, consignor: null, status: "active", version: 1 }],
      totals: { received: "29642.000", handled: "0.000", handledNet: "29623.000", distributed: "0.000", moved: "320.000", adminAmount: "0.00" } } };
    const popSetup = { ...setup, gangs: [{ id: "g1", code: "G1", name: "Shambhu Prasad", gangTypeId: "gt", gangType: "Fci", party: "x", leader: null, headcount: 5, active: true }],
      transporters: [{ id: "t9", code: "CHT", name: "Synthetic Chetna Enterprises", phone: null, party: "x", active: true }],
      sites: [...setup.sites, { id: "gd1", code: "BZS", name: "Bazar Samiti", kind: "godown", active: true, parentId: "wh1" }] };
    server.on("GET", /\/handling\/jobs\/j1$/, rackJob);
    server.on("GET", /\/handling\/setup\?branch=b1$/, popSetup);
    server.on("GET", /\/handling\/parties$/, { parties: [] });
    server.on("POST", /\/handling\/jobs\/j1\/wagon-entries$/, { id: "w9" }, 201);
    server.on("POST", /\/handling\/jobs\/j1\/challans$/, { id: "c2", challanNo: "LMV02" }, 201);
    server.on("POST", /\/handling\/jobs\/j1\/challans\/c1\/cancel$/, null, 204);
    show({ "handling.job": ["VIEW", "EDIT"] });
    expect(await screen.findByText("Rack Details")).toBeTruthy();
    await userEvent.click(document.querySelector("[data-tile=wagon]") as HTMLElement);
    await waitFor(() => expect(byId("we-wagonNo")).toBeTruthy());
    await userEvent.type(byId("we-wagonNo"), "ec56177");
    await userEvent.selectOptions(byId("we-productId"), "p1");
    await userEvent.type(byId("we-quantity"), "1418");
    await userEvent.type(byId("we-shortage"), "1");
    await userEvent.type(byId("we-indirect"), "217");
    expect((byId("we-alt") as HTMLInputElement).value).toBe("63.810");
    expect((byId("we-total") as HTMLInputElement).value).toBe("1417.000");
    expect((byId("we-direct") as HTMLInputElement).value).toBe("1200.000");
    await waitFor(() => expect(screen.getAllByRole("option", { name: "Shambhu Prasad (Fci)" }).length).toBeGreaterThan(0));
    await userEvent.selectOptions(byId("we-gangId"), "g1");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ wagonNo: "EC56177", productId: "p1", quantity: "1418", shortage: "1", indirect: "217", gangId: "g1" });
    await userEvent.click(screen.getByRole("button", { name: "Close" }));
    await userEvent.click(document.querySelector("[data-tile=challan]") as HTMLElement);
    await waitFor(() => expect(byId("ch-productId")).toBeTruthy());
    expect((byId("ch-no") as HTMLInputElement).value).toBe("LMV02");
    expect(document.querySelector("[data-remaining]")?.textContent).toBe("29303");
    await userEvent.selectOptions(byId("ch-productId"), "p1");
    await userEvent.type(byId("ch-quantity"), "500");
    await userEvent.selectOptions(byId("ch-reg"), "no");
    await userEvent.type(byId("ch-truckNo"), "jh19a1133");
    await userEvent.selectOptions(byId("ch-transporterId"), "t9");
    await userEvent.selectOptions(byId("ch-warehouseId"), "wh1");
    await userEvent.selectOptions(byId("ch-godownId"), "gd1");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(2));
    expect(server.mutations()[1].body).toMatchObject({ movement: "local", productId: "p1", quantity: "500", truckNo: "JH19A1133", vehicleId: "", transporterId: "t9", warehouseId: "wh1", godownId: "gd1" });
    await userEvent.click(screen.getByRole("button", { name: "Cancel LMV01" }));
    await waitFor(() => expect(server.mutations().length).toBe(3));
  });

  it("a viewer sees the rake but no work buttons", async () => {
    server.on("GET", /\/handling\/jobs\/j1$/, job);
    show({ "handling.job": ["VIEW"] });
    expect(await screen.findByText("Rack Status: Open")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Close Rack" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Update Rack" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Save truck" })).toBeNull();
  });
});

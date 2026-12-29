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
const nav = vi.hoisted(() => ({ query: "", push: vi.fn() }));
vi.mock("next/navigation", () => ({ useParams: () => ({ jobId: "j1" }), useSearchParams: () => new URLSearchParams(nav.query), useRouter: () => ({ push: nav.push }) }));
const { HandlingRakeView, HandlingRakesView } = await import("./handling");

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
    papers: [{ daNo: "26JD0042", daDate: "2026-12-27", rrNo: "RR-SYN-2001", rrDate: "2026-12-28", crrNo: null, crrDate: null },
      { daNo: "26JD0043", daDate: "2026-12-27", rrNo: "RR-SYN-2002", rrDate: "2026-12-28", crrNo: "CJRN9", crrDate: "2026-12-28" }],
    products: [{ id: "p1", itemId: "i1", item: "SUREA Synthetic Neem Urea (45 Kg)", manufacturerId: null, manufacturer: null, packingSizeId: null, pack: null, unit: "KGS", unitLabel: "Bag", batchDate: "2026-12-28",
      quantity: "29642.000", altQuantity: "1333.890", wagons: 20, version: 1 }],
    productTotal: { unit: "Bag", quantity: "29642.000", altQuantity: "1333.890", wagons: 20 } },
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
  nav.query = "";
  vi.spyOn(window, "confirm").mockReturnValue(true);
});

function show(permissions: Record<string, string[]>, node: ReactNode = <HandlingRakeView jobId="j1" />) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["handling"], permissions: permissions as never }) }}>
        {node}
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
    await waitFor(() => expect(screen.getByRole("option", { name: "Round O Clock DC" })).toBeTruthy());
    await userEvent.selectOptions(byId("rd-demurrageTypeId"), "dt1");
    // Both DA/RR/CRR sets are kept on edit.
    expect(document.querySelectorAll("[data-paper-row]").length).toBe(2);
    expect((byId("rd-p1-rrNo") as HTMLInputElement).value).toBe("RR-SYN-2002");
    await userEvent.type(byId("rd-p0-crrNo"), "cjrn20000325");
    await userEvent.click(screen.getByRole("button", { name: "Update Rack" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ customerId: "v1", siteId: "rp2", demurrageTypeId: "dt1", wagonCount: 21, version: 3, placedAt: "2026-12-28T09:30:00+05:30",
      papers: [{ rrNo: "RR-SYN-2001", crrNo: "CJRN20000325" }, { rrNo: "RR-SYN-2002", crrNo: "CJRN9" }] });
    // Accordion: Products opens and Rack Update folds.
    await userEvent.click(document.querySelector("[data-panel=products]") as HTMLElement);
    expect(document.querySelector("[data-rack-details]")).toBeNull();
    expect(document.querySelector("[data-product-total]")?.textContent).toContain("29642 Bag");
    await userEvent.selectOptions(byId("rp-item"), "i1");
    await userEvent.type(byId("rp-qty"), "100");
    await userEvent.type(byId("rp-wag"), "1");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(2));
    expect(server.mutations()[1].body).toMatchObject({ itemId: "i1", quantity: "100", wagons: 1 });
    expect(server.mutations()[1].key).toBeTruthy();
  });

  it("enters a wagon and a local movement challan in the popups", async () => {
    const rackJob = { ...job, rack: { ...job.rack, wagonEntries: [], distributions: [], adminCharges: [],
      challans: [{ id: "c1", movement: "local", challanNo: "LMV01", manualNo: "1922/26-27", date: "2026-12-28", productId: "p1", product: "Synthetic Neem Urea (45 Kg)", quantity: "320.000",
        altQuantity: "14.400", vehicleId: null, truckNo: "BR09504", transporterId: "t9", transporter: "Synthetic Chetna Enterprises", warehouseId: "wh1", warehouse: "Synthetic warehouse",
        godownId: "gd1", godown: "Bazar Samiti (WH1)", shortage: "0.000", excess: "0.000", total: "320.000", gangId: null, gang: null, remarks: null, whPartyId: null, whParty: null,
        consigneeId: null, consignee: null, consignorId: null, consignor: null, status: "active", version: 1, wagons: [], matched: "0.000" }],
      totals: { received: "29642.000", handled: "0.000", handledNet: "29623.000", distributed: "0.000", moved: "320.000", movedNet: "320.000", adminAmount: "0.00" } } };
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
    expect(server.mutations()[0].key).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Close" }));
    await userEvent.click(document.querySelector("[data-tile=challan]") as HTMLElement);
    await waitFor(() => expect(byId("ch-productId")).toBeTruthy());
    expect((byId("ch-no") as HTMLInputElement).value).toBe("LMV02");
    expect(document.querySelector("[data-remaining]")?.textContent).toBe("29303 Bag");
    // Godown waits for the transporter and the warehouse.
    expect((byId("ch-godownId") as HTMLSelectElement).disabled).toBe(true);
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

// The full voucher on Rajan's synthetic numbers: 1,000 bags in two wagons, 10 short and 2 excess, 992 net.
const W = (id: string, wagonNo: string, q: string, sh: string, ex: string, tot: string, dir: string, ind: string, matched: string) => ({ id, wagonNo, productId: "p1", product: "Synthetic cement 50 kg",
  quantity: q, altQuantity: (Number(q) * 0.05).toFixed(3), shortage: sh, excess: ex, total: tot, direct: dir, indirect: ind, gangId: "g1", gang: "Synthetic gang", remarks: null, billed: false, matched });
const voucher = {
  ...job, problems: ["Challan LMV01 is matched to wagons for 400 of 600."],
  rack: { ...job.rack, products: [{ ...job.rack.products[0], item: "Synthetic cement 50 kg", quantity: "1000.000", altQuantity: "50.000", wagons: 2 }],
    productTotal: { unit: "Bag", quantity: "1000.000", altQuantity: "50.000", wagons: 2 },
    adminCharges: [{ id: "a1", particularId: "ac1", particular: "Synthetic siding fee", amount: "1500.00", remarks: null }],
    wagonEntries: [W("we1", "BCN-SYN-1", "500.000", "10.000", "0.000", "490.000", "298.000", "192.000", "490.000"), W("we2", "BCN-SYN-2", "500.000", "0.000", "2.000", "502.000", "502.000", "0.000", "110.000")],
    distributions: [], challans: [{ id: "c1", movement: "local", challanNo: "LMV01", manualNo: "M1", date: "2026-12-29", productId: "p1", product: "Synthetic cement 50 kg", quantity: "600.000",
      altQuantity: "30.000", vehicleId: null, truckNo: "JH01SYN1", transporterId: "t9", transporter: "Synthetic transporter", warehouseId: "wh1", warehouse: "Synthetic warehouse",
      godownId: "gd1", godown: "Synthetic godown A", shortage: "0.000", excess: "0.000", total: "600.000", gangId: null, gang: null, remarks: null, whPartyId: null, whParty: null,
      consigneeId: null, consignee: null, consignorId: null, consignor: null, status: "active", version: 1,
      wagons: [{ wagonId: "we1", wagonNo: "BCN-SYN-1", quantity: "400.000" }], matched: "400.000" }],
    totals: { received: "1000.000", handled: "1000.000", handledNet: "992.000", distributed: "0.000", moved: "600.000", movedNet: "600.000", adminAmount: "1500.00" } },
};
const vSetup = { ...setup,
  sites: [...setup.sites, { id: "gd1", code: "GDA", name: "Synthetic godown A", kind: "godown", active: true, parentId: "wh1" }, { id: "gd2", code: "GDB", name: "Synthetic godown B", kind: "godown", active: true, parentId: "wh1" }],
  gangs: [{ id: "g1", code: "G1", name: "Synthetic gang", gangTypeId: "gt", gangType: "Fci", party: "x", leader: null, headcount: 5, active: true }],
  transporters: [{ id: "t9", code: "SYT", name: "Synthetic transporter", phone: null, party: "x", active: true }],
  rakeLookups: [...setup.rakeLookups, { id: "ac1", kind: "admin_charge", name: "Synthetic siding fee", active: true }] };
const parties = { parties: [
  { id: "pa1", name: "Synthetic warehousing party", address: "Plot 1, Synthetic Nagar", gstin: null, warehousing: true, consignee: false, consignor: false, active: true },
  { id: "pa2", name: "Synthetic consignee", address: "Shop 2, Synthetic Bazar", gstin: null, warehousing: false, consignee: true, consignor: false, active: true },
  { id: "pa3", name: "Synthetic closed consignee", address: null, gstin: null, warehousing: false, consignee: true, consignor: false, active: false },
  { id: "pa4", name: "Synthetic consignor", address: "Depot 3", gstin: null, warehousing: false, consignee: false, consignor: true, active: true },
] };

describe("H&T Rack Receive voucher", () => {
  it("the register lists racks, views one without change and receives a new rack with two DA/RR/CRR sets", async () => {
    server.on("GET", /\/handling\/jobs\?branch=/, { jobs: [{ id: "j1", no: 7, rrNo: "RR-SYN-2001", customer: "Synthetic cement company", site: "Synthetic siding", goods: "Cement", wagons: 2, rrQty: "50.000", unloaded: "0.000",
      placedAt: "2026-12-28T04:00:00Z", status: "open", invoiceNo: null, refNo: "RR00000007", seqNo: "HTR1/7/26-27", crrNo: "CJRN9", crrDate: "2026-12-28", product: "Multiple", altQuantity: "50.000",
      rakeDate: "2026-12-28", wagonCount: 2, createdBy: "Synthetic supervisor", createdAt: "2026-12-28T04:00:00Z", updatedBy: null, updatedAt: null }] });
    server.on("GET", /\/handling\/setup\?branch=/, setup);
    server.on("POST", /\/handling\/jobs$/, { id: "j2", no: 8 }, 201);
    show({ "handling.job": ["VIEW", "CREATE", "EDIT"] }, <HandlingRakesView />);
    const row = await screen.findByText("RR00000007");
    expect(row.closest("tr")?.textContent).toContain("Multiple");
    expect(screen.getByRole("link", { name: "View rack HTR1/7/26-27" }).getAttribute("href")).toContain("handling/rakes/j1?mode=view");
    await userEvent.click(screen.getByRole("button", { name: "Receive New Rack" }));
    expect((byId("rr-ref") as HTMLInputElement).value).toBe("Made on Receive");
    await userEvent.selectOptions(byId("rr-siteId"), "rp2");
    await userEvent.type(byId("rr-p0-rrNo"), "rr-syn-4001");
    await userEvent.click(screen.getByRole("button", { name: "Add another DA, RR and CRR set" }));
    await userEvent.type(byId("rr-p1-rrNo"), "RR-SYN-4002");
    await userEvent.type(byId("rr-p1-daNo"), "DA-SYN-2");
    await userEvent.type(byId("rr-arrDate"), "2026-12-29");
    await userEvent.type(byId("rr-arrTime"), "06:00");
    await userEvent.type(byId("rr-depDate"), "2026-12-29");
    await userEvent.type(byId("rr-depTime"), "14:30");
    expect((byId("rr-hh") as HTMLInputElement).value).toBe("8.50");
    await userEvent.selectOptions(byId("rr-customerId"), "v1");
    await userEvent.click(screen.getByRole("button", { name: "Receive" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    const m = server.mutations()[0];
    expect(m.body).toMatchObject({ siteId: "rp2", customerId: "v1", placedAt: "2026-12-29T06:00:00+05:30", releasedAt: "2026-12-29T14:30:00+05:30",
      papers: [{ rrNo: "RR-SYN-4001" }, { rrNo: "RR-SYN-4002", daNo: "DA-SYN-2" }] });
    expect(m.key).toBeTruthy();
    await waitFor(() => expect(nav.push).toHaveBeenCalledWith(expect.stringContaining("handling/rakes/j2")));
  });

  it("opens in view mode from the register: nothing to change until Close View Mode", async () => {
    nav.query = "mode=view";
    server.on("GET", /\/handling\/jobs\/j1$/, voucher);
    server.on("GET", /\/handling\/setup\?branch=b1$/, vSetup);
    show({ "handling.job": ["VIEW", "EDIT", "APPROVE"] });
    expect(await screen.findByText("Rack Details")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Update Rack" })).toBeNull();
    // Compact: services, billing, wages and costs folded by default, still on the page.
    const more = document.querySelector("[data-more-sections]") as HTMLDetailsElement;
    expect(more.open).toBe(false);
    expect(more.textContent).toContain("Billing & Cost Details");
    expect(screen.getByRole("link", { name: "Back to Rack Records" })).toBeTruthy();
    expect(more.querySelector("[data-profit]")).toBeTruthy();
    // Close Rack waits while the rack does not reconcile, and says why.
    expect((screen.getByRole("button", { name: "Close Rack" }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText("Challan LMV01 is matched to wagons for 400 of 600.")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Close View Mode" }));
    expect(await screen.findByRole("button", { name: "Update Rack" })).toBeTruthy();
  });

  it("admin charge takes a particular from the charge master; wagon entry keeps original and net apart", async () => {
    nav.query = "popup=admin";
    server.on("GET", /\/handling\/jobs\/j1$/, voucher);
    server.on("GET", /\/handling\/setup\?branch=b1$/, vSetup);
    server.on("POST", /\/handling\/jobs\/j1\/admin-charges$/, { id: "a2" }, 201);
    show({ "handling.job": ["VIEW", "EDIT"] });
    await waitFor(() => expect(byId("ac-item")).toBeTruthy());
    expect(document.querySelector("[data-admin-total]")?.textContent).toContain("1500.00");
    expect(document.querySelector("[data-list-tools]")).toBeNull();
    await waitFor(() => expect(screen.getByRole("option", { name: "Synthetic siding fee" })).toBeTruthy());
    await userEvent.selectOptions(byId("ac-item"), "ac1");
    await userEvent.type(byId("ac-amt"), "250");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ particularId: "ac1", amount: "250" });
    await userEvent.click(screen.getAllByRole("button", { name: "Close" }).at(-1)!);
    await userEvent.click(document.querySelector("[data-tile=wagon]") as HTMLElement);
    await waitFor(() => expect(document.querySelector("[data-wagon-total]")).toBeTruthy());
    const total = document.querySelector("[data-wagon-total]")!.textContent!;
    expect(total).toContain("1000");
    expect(total).toContain("992");
    expect(total).toContain("800");
    expect(total).toContain("192");
    expect(document.querySelector("[data-remaining]")?.textContent).toBe("0 Bag");
    expect(document.querySelector("[data-net-note]")?.textContent).toContain("Net Handled Qty after Shortage/Excess: 992 Bag (from 1000 Bag original handled)");
    expect(document.querySelectorAll("[data-qty-tiles]")[0].textContent).toContain("Remaining to Handle0 Bag");
    expect(document.querySelector("[data-qty-tiles]")?.textContent).toContain("Original Received Qty1000 Bag");
  });

  it("distribution splits a line by two godowns in Transfer, kept in the draft until Add", async () => {
    nav.query = "popup=distribution";
    server.on("GET", /\/handling\/jobs\/j1$/, voucher);
    server.on("GET", /\/handling\/setup\?branch=b1$/, vSetup);
    server.on("POST", /\/handling\/jobs\/j1\/distributions$/, { id: "d1" }, 201);
    show({ "handling.job": ["VIEW", "EDIT"] });
    await waitFor(() => expect(byId("di-productId")).toBeTruthy());
    expect(screen.getByRole("option", { name: /Synthetic cement 50 kg \(1000 Bag, 2 wagons\)/ })).toBeTruthy();
    await userEvent.selectOptions(byId("di-productId"), "p1");
    await userEvent.type(byId("di-wagons"), "2");
    await userEvent.type(byId("di-quantity"), "1000");
    await userEvent.type(byId("di-shortage"), "10");
    await userEvent.type(byId("di-excess"), "2");
    await waitFor(() => expect(screen.getAllByRole("option", { name: "Synthetic transporter" }).length).toBeGreaterThan(0));
    await userEvent.selectOptions(byId("di-transporterId"), "t9");
    await userEvent.selectOptions(byId("di-warehouseId"), "wh1");
    await userEvent.click(screen.getByRole("button", { name: "Transfer" }));
    expect(document.querySelector("[data-nested-bar]")?.textContent).toContain("Net Qty to Allocate: 992 Bag");
    await userEvent.selectOptions(byId("tr-wh"), "wh1");
    await userEvent.selectOptions(byId("tr-gd"), "gd1");
    await userEvent.type(byId("tr-qty"), "600");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    // The same godown twice, and more than the net, are refused here before the server.
    await userEvent.selectOptions(byId("tr-gd"), "gd1");
    await userEvent.type(byId("tr-qty"), "1");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(screen.getByText("This godown is already in the split; change its quantity on its row.")).toBeTruthy();
    await userEvent.selectOptions(byId("tr-gd"), "gd2");
    await userEvent.clear(byId("tr-qty"));
    await userEvent.type(byId("tr-qty"), "393");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(screen.getByText("The split would be 993, more than the net 992.")).toBeTruthy();
    await userEvent.clear(byId("tr-qty"));
    await userEvent.type(byId("tr-qty"), "392");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(document.querySelectorAll("[data-transfer-row]").length).toBe(2);
    expect(document.querySelector("[data-nested-bar]")?.textContent).toContain("Allocated to Godowns: 992 BagRemaining to Allocate: 0 Bag");
    await userEvent.click(screen.getAllByRole("button", { name: "Close" }).at(-1)!);
    expect(byId("di-transfer").textContent).toBe("Transfer (2)");
    expect(server.mutations().length).toBe(0);
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ productId: "p1", quantity: "1000", shortage: "10", excess: "2", warehouseId: "wh1",
      godowns: [{ warehouseId: "wh1", godownId: "gd1", quantity: "600" }, { warehouseId: "wh1", godownId: "gd2", quantity: "392" }] });
  });

  it("matches a challan to wagons, keeping its own earlier match, and picks Rack Movement parties by role", async () => {
    nav.query = "popup=challan";
    server.on("GET", /\/handling\/jobs\/j1$/, voucher);
    server.on("GET", /\/handling\/setup\?branch=b1$/, vSetup);
    server.on("GET", /\/handling\/parties$/, parties);
    server.on("PUT", /\/handling\/jobs\/j1\/challans\/c1$/, null, 204);
    server.on("POST", /\/handling\/jobs\/j1\/challans$/, { id: "c2", challanNo: "RMV01" }, 201);
    show({ "handling.job": ["VIEW", "EDIT"] });
    await waitFor(() => expect(document.querySelector("[data-challan=LMV01]")).toBeTruthy());
    // Net basis, combined movement, and what is left to move.
    const tiles = document.querySelector("[data-qty-tiles]")!.textContent!;
    expect(tiles).toContain("Net Qty Available for Movement992 Bag");
    expect(tiles).toContain("Moved Qty (Local + Rack)600 Bag");
    expect(tiles).toContain("Remaining to Move392 Bag");
    expect(document.querySelector("[data-challan-total]")?.textContent).toContain("Local Movement Total");
    // No movement flip: a challan keeps its tab.
    expect(screen.queryByRole("button", { name: /Move .* to/ })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Match LMV01" }));
    const bar = () => document.querySelector("[data-nested-bar]")!.textContent!;
    expect(bar()).toContain("Challan Qty: 600 Bag");
    // BCN-SYN-1 holds 490, all this challan's 400 plus 90 elsewhere... its own 400 is given back.
    const rem = (w: string) => document.querySelector(`[data-match-row="${w}"] [data-remaining-qty]`)!.textContent;
    expect(rem("BCN-SYN-1")).toBe("0");
    expect(rem("BCN-SYN-2")).toBe("392");
    await userEvent.clear(screen.getByRole("textbox", { name: "Load qty from BCN-SYN-1" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Load qty from BCN-SYN-1" }), "490");
    await userEvent.type(screen.getByRole("textbox", { name: "Load qty from BCN-SYN-2" }), "110");
    expect(rem("BCN-SYN-1")).toBe("-90");
    expect(bar()).toContain("Unmatched Qty: 0 Bag");
    await userEvent.clear(screen.getByRole("textbox", { name: "Load qty from BCN-SYN-1" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Load qty from BCN-SYN-1" }), "400");
    await userEvent.clear(screen.getByRole("textbox", { name: "Load qty from BCN-SYN-2" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Load qty from BCN-SYN-2" }), "200");
    await userEvent.click(screen.getAllByRole("button", { name: "Close" }).at(-1)!);
    await userEvent.click(screen.getByRole("button", { name: "Update" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ movement: "local", quantity: "600", wagons: [{ wagonId: "we1", quantity: "400" }, { wagonId: "we2", quantity: "200" }] });
    // Rack Movement: parties from the master, by role, active by default.
    await userEvent.click(screen.getByRole("tab", { name: "Rack Movement" }));
    expect((byId("ch-no") as HTMLInputElement).value).toBe("RMV01");
    const pick = document.querySelector("[data-party=consignee]") as HTMLElement;
    await userEvent.click(pick.querySelector("button") as HTMLElement);
    expect(document.querySelector("[data-party-row='Synthetic consignee']")).toBeTruthy();
    expect(document.querySelector("[data-party-row='Synthetic warehousing party']")).toBeNull();
    expect(document.querySelector("[data-party-row='Synthetic closed consignee']")).toBeNull();
    await userEvent.selectOptions(screen.getByRole("combobox", { name: "Active or closed" }), "closed");
    expect(document.querySelector("[data-party-row='Synthetic closed consignee']")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Reset" }));
    await userEvent.click((document.querySelector("[data-party-row='Synthetic consignee'] button") as HTMLElement));
    expect((byId("ch-consignee-addr") as HTMLTextAreaElement).value).toBe("Shop 2, Synthetic Bazar");
    expect(screen.queryByRole("button", { name: "Add party" })).toBeNull();
  });

  it("a cancelled challan stays listed under its number, can be activated, and is never deleted; Export Local + Rack asks for Excel", async () => {
    nav.query = "popup=challan";
    const c = voucher.rack.challans[0];
    const v = { ...voucher, rack: { ...voucher.rack, challans: [{ ...c, status: "cancelled" }, { ...c, id: "c3", challanNo: "LMV02", status: "active" }] } };
    server.on("GET", /\/handling\/jobs\/j1$/, v);
    server.on("GET", /\/handling\/setup\?branch=b1$/, vSetup);
    server.on("GET", /\/handling\/parties$/, parties);
    server.on("POST", /\/handling\/jobs\/j1\/challans\/c1\/activate$/, null, 204);
    const fetched: string[] = [];
    const real = globalThis.fetch;
    globalThis.fetch = ((u: RequestInfo | URL, i?: RequestInit) => { fetched.push(String(u)); return real(u, i); }) as typeof fetch;
    show({ "handling.job": ["VIEW", "EDIT"] });
    await waitFor(() => expect(document.querySelector("[data-challan=LMV01]")).toBeTruthy());
    const row = (no: string) => document.querySelector(`[data-challan=${no}]`) as HTMLElement;
    expect(row("LMV01").textContent).toContain("Cancelled");
    expect(document.querySelector("[aria-label=Delete]")).toBeNull();
    // The next number never reuses an issued one, cancelled or not.
    expect((byId("ch-no") as HTMLInputElement).value).toBe("LMV03");
    expect(document.querySelector("[data-net-note]")?.textContent).toContain("Net Qty is the quantity handled so far in Wagon Entry (1000 Bag) less shortage plus excess");
    await userEvent.click(screen.getByRole("button", { name: "Activate LMV01" }));
    await waitFor(() => expect(server.mutations().map((m) => `${m.method} ${m.path.split("/handling/")[1]}`)).toEqual(["POST jobs/j1/challans/c1/activate"]));
    await userEvent.click(screen.getByRole("button", { name: "Export Local + Rack" }));
    await waitFor(() => expect(fetched.some((u) => u.includes("/handling/jobs/j1/challans/export?format=xlsx"))).toBe(true));
    globalThis.fetch = real;
  });

});

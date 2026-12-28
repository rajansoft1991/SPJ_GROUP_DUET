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
};
const setup = {
  services: [], sites: [{ id: "rp2", code: "RP2", name: "Synthetic siding", kind: "rake_point", active: true }, { id: "wh1", code: "WH1", name: "Synthetic warehouse", kind: "warehouse", active: true }],
  gangTypes: [], gangs: [], labourRates: [], contracts: [], settings: null, transporters: [], truckRates: [], suppliers: [], serviceItems: [],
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
    expect(screen.getByText("₹1.50 a bag")).toBeTruthy();
    expect(screen.getByText("Synthetic circular 1/2026")).toBeTruthy();
    expect(screen.getByText("HTR1PI2627000005")).toBeTruthy();
    expect(screen.getAllByText("Other costs of the rake").length).toBe(2);
    expect(screen.getByText("JCB loader")).toBeTruthy();
    expect(document.querySelector("[data-profit]")?.textContent).toContain("1840.00");
    expect(screen.getByRole("button", { name: "Close rake" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Bill the vendor" })).toBeNull();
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

  it("a viewer sees the rake but no work buttons", async () => {
    server.on("GET", /\/handling\/jobs\/j1$/, job);
    show({ "handling.job": ["VIEW"] });
    expect(await screen.findByText("Rake 7 · RR RR-SYN-2001")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Close rake" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Save truck" })).toBeNull();
  });
});

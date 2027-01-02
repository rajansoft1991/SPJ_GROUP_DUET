/**
 * MP-15 on synthetic data: a shift in a correction that keeps its postings says what this build can
 * correct. Without Common's amendment the screen shows why the postings stay and offers no rate
 * correction; with it, a posted delivery's rate is corrected on the same line in one request.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({ useParams: () => ({ shiftId: "s1" }), useSearchParams: () => new URLSearchParams() }));
const { MpShiftView } = await import("./shift");
const { resetMpCancelHolds } = await import("./shared");

const tanker = { unitId: "u1", code: "TA", name: "Tanker A", kind: "tanker", vehicle: "XX00AA0001", itemId: "hsd", item: "HSD", opening: "1000.000", closing: "1120.000",
  dispensed: "120.000", pumpTest: "5.000", transfer: "15.000", netSales: "100.000", delivered: "100.000", shortage: "0.000", excess: "0.000", difference: "0.000", amount: "10000.00",
  billedQty: "100.000", billedAmount: "10000.00", differenceAmount: "0.00", driverId: "dr1", driver: "Synthetic driver", lines: 3, transferIn: "0.000", book: "2880.000" };
const shiftAt = (version: number, o: Record<string, unknown> = {}) => ({ id: "s1", ref: "DIBR/MDU/2627/0001/S1", dayId: "d1", branchId: "b1", no: 1, status: "correction", correctionRound: 1, state: "Correction", version, eodNo: 7,
  day: "2026-12-31", manager: "Synthetic day manager", dayStart: "2026-12-31T00:30:01Z", dayEnd: "2027-01-01T00:29:59Z", supervisorId: "e2", supervisor: "Synthetic supervisor",
  startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", rates: [{ itemId: "hsd", item: "HSD", rate: "100.00" }], tankers: [tanker],
  totals: { pumpTest: "5.000", transfer: "15.000", sale: "100.000", nozzleSaleAmount: "10000.00", billedAmount: "10000.00" }, ...o });

const delivery = { id: "l1", kind: "delivery", status: "active", unit: "TA", particular: "Synthetic 15-day site", vehicleNo: "XX01ZZ9101", item: "HSD", rateType: "manual", rate: "110.00",
  opening: "1000.000", closing: "1100.000", qty: "100.000", amount: "11000.00", billedQty: "98.000", billedRate: "110.00", billedRateType: "manual", billedAmount: "10780.00", differenceAmount: "220.00" };
let server: ReturnType<typeof installServer>;
let version = 3;
beforeEach(() => {
  version = 3;
  resetMpCancelHolds();
  server = installServer();
  
  server.on("GET", /\/mpump\/shifts\/s1\/units\/u1$/, { tanker, lines: [delivery], available: "2880.000", categories: { customer: "Credit Customer Party Name" },
    shift: { ref: "R", eodNo: 7, day: "2026-12-31", startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", status: "open", version: 4, correctionRound: 1, rates: [{ itemId: "hsd", item: "HSD", rate: "100.00" }] } });
  server.on("GET", /\/mpump\/people/, { options: [{ id: "dr1", name: "Synthetic driver" }, { id: "dr2", name: "Second driver" }] });
  server.on("GET", /\/mpump\/shifts\/s1\/reconciliation$/, () => ({ blockers: [], missing: [], unaccounted: "0.00", money: {}, totals: {}, postings: [], corrections: [], version }));
  server.on("GET", /\/mpump\/money-masters/, { mops: [{ id: "m1", name: "Cash", kind: "cash", active: true, receipt: true, payment: true }], expenseItems: [], fleetCards: [],
    mopKinds: {}, mopSources: {}, accounts: [], postingAccounts: {}, postingLabels: [] });
  server.on("GET", /\/mpump\/shifts\/s1\/entries$/, { entries: [], totals: {}, money: {}, deliveries: [], kinds: {}, categories: {}, categoriesFor: {} });
  server.on("POST", /\/mpump\/shifts\/s1\/close$/, { posted: [] });
  server.otherwise({ options: [], units: [] });
});

function show() {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["mpump"], permissions: { "mpump.shift": ["VIEW", "CREATE", "EDIT", "APPROVE"] } }) }}>
        <MpShiftView shiftId="s1" />
      </Harness>
    </QueryClientProvider>,
  );
  return client;
}


const openDelivery = async (u: ReturnType<typeof userEvent.setup>) => { await u.click(screen.getByRole("button", { name: "Transfer" })); await u.click(await screen.findByRole("tab", { name: "Net Sale Qty" })); };

describe("MP-15 correction guard", () => {
  it("shows why the postings stay and offers no rate correction where amendment is not supported", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, shiftAt(4, { correctionSave: { supported: false, reason: "What this shift posted stays posted: C-AMEND-1 is not in this build." } }));
    const u = userEvent.setup();
    show();
    expect(await screen.findByText("What this shift posted stays posted")).toBeTruthy();
    expect(document.querySelector("[data-correction-guard='kept']")?.textContent).toContain("C-AMEND-1");
    await openDelivery(u);
    await screen.findByText("Synthetic 15-day site");
    expect(screen.queryByRole("button", { name: "Correct rate" })).toBeNull();
  });

  it("corrects a posted delivery's rate on the same line where amendment is supported", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, shiftAt(4, { correctionSave: { supported: true, reason: "Rates, billed amounts and money are corrected in place." } }));
    server.on("POST", /\/mpump\/lines\/l1\/correct$/, { id: "l1", rate: "105.00", billedRate: "105.00", billedQty: "98.000", billedAmount: "10290.00" });
    const u = userEvent.setup();
    show();
    expect(await screen.findByText("Corrected in place")).toBeTruthy();
    await openDelivery(u);
    await u.click(await screen.findByRole("button", { name: "Correct rate" }));
    for (const [k, v] of [["Corrected rate", "105"], ["Corrected billed rate", "105"], ["Correction reason", "Rate was wrong"]] as const) { const el = screen.getByLabelText(k); await u.clear(el); await u.type(el, v); }
    const box = document.querySelector("[data-delivery-correct='l1']") as HTMLElement;
    await u.click(within(box).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.calls.filter((c) => c.method === "POST" && c.path.endsWith("/lines/l1/correct"))).toHaveLength(1));
    expect(server.calls.find((c) => c.path.endsWith("/lines/l1/correct"))?.body).toEqual({ rateType: "manual", rate: "105", billedRateType: "manual", billedRate: "105", billedQty: "98.000", reason: "Rate was wrong",
      version: 4, round: 1, requestKey: expect.any(String) });
  });
});

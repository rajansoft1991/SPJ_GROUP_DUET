/**
 * MP-18 and MP-19 on synthetic data: correcting a posted delivery is a shift edit (EDIT), a manual rate
 * needs APPROVE, a line's own day-rate type is kept, billed litres are locked with the reason, and the
 * correction carries its key, the shift version and the round; a lost answer is sent again with the same
 * key, a refusal starts a new correction.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer, type Call } from "@/test/server";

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

function show(rights: ("VIEW" | "CREATE" | "EDIT" | "APPROVE")[] = ["VIEW", "CREATE", "EDIT", "APPROVE"]) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["mpump"], permissions: { "mpump.shift": rights } }) }}>
        <MpShiftView shiftId="s1" />
      </Harness>
    </QueryClientProvider>,
  );
  return client;
}


const openDelivery = async (u: ReturnType<typeof userEvent.setup>) => { await u.click(screen.getByRole("button", { name: "Transfer" })); await u.click(await screen.findByRole("tab", { name: "Net Sale Qty" })); };

const supported = () => shiftAt(4, { correctionSave: { supported: true, reason: "Rates, billed amounts and money are corrected in place." } });
const posts = () => server.calls.filter((c: Call) => c.method === "POST" && c.path.endsWith("/lines/l1/correct"));
const dayLine = { ...delivery, rateType: "up", rate: "101.00", billedRateType: "down", billedRate: "100.00" };

describe("Moving Pump delivery correction rights (MP-19) and operation (MP-18)", () => {
  it("a create-only operator is not offered the correction", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, supported());
    const u = userEvent.setup();
    show(["VIEW", "CREATE"]);
    await screen.findByText("Corrected in place");
    await openDelivery(u);
    await screen.findByText("Synthetic 15-day site");
    expect(screen.queryByRole("button", { name: "Correct rate" })).toBeNull();
  });

  it("an editor without APPROVE keeps the line's day-rate types, is not offered a manual rate, and sees billed litres locked", async () => {
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, { tanker, lines: [dayLine], available: "2880.000", categories: {}, shift: { ref: "R", eodNo: 7, day: "2026-12-31", startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", status: "open", version: 4, correctionRound: 1, rates: [] } });
    server.on("GET", /\/mpump\/shifts\/s1$/, supported());
    server.on("POST", /\/mpump\/lines\/l1\/correct$/, { id: "l1" });
    const u = userEvent.setup();
    show(["VIEW", "EDIT"]);
    await screen.findByText("Corrected in place");
    await openDelivery(u);
    await u.click(await screen.findByRole("button", { name: "Correct rate" }));
    const rt = screen.getByLabelText("Corrected rate type") as HTMLSelectElement;
    expect(rt.value).toBe("up");
    expect([...rt.options].map((o) => o.value)).not.toContain("manual");
    expect((screen.getByLabelText("Corrected billed rate type") as HTMLSelectElement).value).toBe("down");
    expect(screen.getByLabelText("Billed litres").matches(":disabled")).toBe(true);
    expect(document.querySelector("[data-qty-locked]")?.textContent).toContain("Common cannot amend");
    await u.selectOptions(rt, "day");
    await u.type(screen.getByLabelText("Correction reason"), "Day rate applies");
    await u.click(within(document.querySelector("[data-delivery-correct='l1']") as HTMLElement).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    expect(posts()[0].body).toMatchObject({ rateType: "day", rate: "", billedRateType: "down", billedRate: "", billedQty: "98.000", version: 4, round: 1 });
  });

  it("a lost answer is sent again with the same key; a refusal makes the next Save a new correction", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, supported());
    let n = 0;
    server.on("POST", /\/mpump\/lines\/l1\/correct$/, () => { n += 1; if (n === 1) throw new TypeError("Failed to fetch"); if (n === 2) return { id: "l1", replay: true }; throw Object.assign(new Error("x"), {}); });
    const u = userEvent.setup();
    show();
    await screen.findByText("Corrected in place");
    await openDelivery(u);
    await u.click(await screen.findByRole("button", { name: "Correct rate" }));
    const rate = screen.getByLabelText("Corrected rate");
    await u.clear(rate); await u.type(rate, "105");
    await u.type(screen.getByLabelText("Correction reason"), "Rate was wrong");
    await u.click(within(document.querySelector("[data-delivery-correct='l1']") as HTMLElement).getByRole("button", { name: "Save" }));
    await screen.findByText(/No answer came/);
    expect(screen.getByLabelText("Corrected rate").matches(":disabled")).toBe(true);
    await u.click(within(document.querySelector("[data-delivery-correct='l1']") as HTMLElement).getByRole("button", { name: "Send again" }));
    await waitFor(() => expect(posts()).toHaveLength(2));
    expect(posts()[1].body).toEqual(posts()[0].body);
  });

  it("a stale version is refused and the next correction uses a new key", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, supported());
    server.on("POST", /\/mpump\/lines\/l1\/correct$/, { error: { code: "changed_meanwhile", message: "Someone saved this shift after you opened it." } }, 409);
    const u = userEvent.setup();
    show();
    await screen.findByText("Corrected in place");
    await openDelivery(u);
    await u.click(await screen.findByRole("button", { name: "Correct rate" }));
    await u.type(screen.getByLabelText("Correction reason"), "Rate was wrong");
    const box = () => within(document.querySelector("[data-delivery-correct='l1']") as HTMLElement);
    await u.click(box().getByRole("button", { name: "Save" }));
    await screen.findByText(/Someone saved this shift/);
    await u.click(box().getByRole("button", { name: "Save" }));
    await waitFor(() => expect(posts()).toHaveLength(2));
    expect((posts()[1].body as { requestKey: string }).requestKey).not.toBe((posts()[0].body as { requestKey: string }).requestKey);
  });
});

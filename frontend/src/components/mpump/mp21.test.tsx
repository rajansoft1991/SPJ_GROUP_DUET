/**
 * MP-21 and MP-22 on synthetic data: a delivery correction is bound to the snapshot it was started on
 * and, from its first send, to one frozen request; a stale first Save sends nothing; a lost answer is
 * sent again exactly after a refresh or a remount; an unresolved correction holds the shift's close.
 * Without APPROVE at the shift's branch a manual rate already on the line is kept as it is.
 */
import { act, render, screen, waitFor, within } from "@testing-library/react";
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
const { resetMpCancelHolds, setClose, unsavedOf, readCorrections, emptyStore } = await import("./shared");
const holding = () => unsavedOf({ ...emptyStore, corrections: readCorrections() }).map((d) => d.what);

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

function show(rights: ("VIEW" | "CREATE" | "EDIT" | "APPROVE")[] = ["VIEW", "CREATE", "EDIT", "APPROVE"], byBranch?: Record<string, Record<string, ("VIEW" | "CREATE" | "EDIT" | "APPROVE")[]>>) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const view = render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["mpump"], permissions: { "mpump.shift": rights }, ...(byBranch ? { branchPermissions: byBranch, scopedBranchPermissions: byBranch } : {}) }) }}>
        <MpShiftView shiftId="s1" />
      </Harness>
    </QueryClientProvider>,
  );
  return { client, ...view };
}


const openDelivery = async (u: ReturnType<typeof userEvent.setup>) => { await u.click(screen.getByRole("button", { name: "Transfer" })); await u.click(await screen.findByRole("tab", { name: "Net Sale Qty" })); };

const posts = () => server.calls.filter((c: Call) => c.method === "POST" && c.path.endsWith("/lines/l1/correct"));


const box = () => within(document.querySelector("[data-delivery-correct='l1']") as HTMLElement);
const unitAt = (v: number, lines: unknown[] = [delivery]) => ({ tanker, lines, available: "2880.000", categories: {},
  shift: { ref: "R", eodNo: 7, day: "2026-12-31", startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", status: "correction", version: v, correctionRound: 1, rates: [{ itemId: "hsd", item: "HSD", rate: "100.00" }] } });
const sup = (v: number) => shiftAt(v, { correctionSave: { supported: true, reason: "Rates, billed amounts and money are corrected in place." } });
async function startCorrection(u: ReturnType<typeof userEvent.setup>, rate = "105") {
  await screen.findByText("Corrected in place");
  await openDelivery(u);
  await u.click(await screen.findByRole("button", { name: "Correct rate" }));
  const r = screen.getByLabelText("Corrected rate");
  await u.clear(r); await u.type(r, rate);
  await u.type(screen.getByLabelText("Correction reason"), "Rate was wrong");
}

describe("Moving Pump delivery correction bound to one snapshot (MP-21)", () => {
  it("a shift saved after the correction started blocks the first Save; nothing is sent", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, sup(4));
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, unitAt(4));
    const u = userEvent.setup();
    const { client } = show();
    await startCorrection(u);
    server.replace("GET", /\/mpump\/shifts\/s1$/, sup(5));
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, unitAt(5));
    await client.invalidateQueries();
    await waitFor(() => expect(document.querySelector("[data-correct-stale]")).not.toBeNull());
    expect(box().getByRole("button", { name: "Save" }).matches(":disabled")).toBe(true);
    expect(posts()).toHaveLength(0);
  });

  it("a lost answer is sent again exactly (version 4, same key) after a refresh to v5 and a remount; one press sends once", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, sup(4));
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, unitAt(4));
    let n = 0;
    server.on("POST", /\/mpump\/lines\/l1\/correct$/, () => { n += 1; if (n === 1) throw new TypeError("Failed to fetch"); return { id: "l1", replay: true, version: 5 }; });
    const u = userEvent.setup();
    const first = show();
    await startCorrection(u);
    const save = box().getByRole("button", { name: "Save" });
    save.click(); save.click();
    await screen.findByText(/No answer came/);
    expect(posts()).toHaveLength(1);
    // The save did commit: the screen reads v5. Tab away and the screen starts again.
    server.replace("GET", /\/mpump\/shifts\/s1$/, sup(5));
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, unitAt(5));
    first.unmount();
    show();
    await screen.findByText("Corrected in place");
    await openDelivery(u);
    await u.click(await box().findByRole("button", { name: "Send again" }));
    await waitFor(() => expect(posts()).toHaveLength(2));
    expect(posts()[1].body).toEqual(posts()[0].body);
    expect((posts()[1].body as { version: number }).version).toBe(4);
    await waitFor(() => expect(document.querySelector("[data-delivery-correct='l1']")).toBeNull());
  });

  it("an unresolved correction holds the close and cannot be dropped with Back; an unsaved one is dropped by Back", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, sup(4));
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, unitAt(4));
    server.on("POST", /\/mpump\/lines\/l1\/correct$/, () => { throw new TypeError("Failed to fetch"); });
    const u = userEvent.setup();
    show();
    await startCorrection(u);
    expect(holding()).toEqual(["correction unsaved"]);
    await u.click(box().getByRole("button", { name: "Back" }));
    expect(holding()).toEqual([]);
    expect(document.querySelector("[data-delivery-correct='l1']")).toBeNull();
    await u.click(screen.getByRole("button", { name: "Correct rate" }));
    await u.type(screen.getByLabelText("Correction reason"), "Rate was wrong");
    await u.click(box().getByRole("button", { name: "Save" }));
    await screen.findByText(/No answer came/);
    expect(box().getByRole("button", { name: "Back" }).matches(":disabled")).toBe(true);
    expect(holding()).toEqual(["correction not confirmed"]);
  });

  it("while a close is held nothing in the correction changes and Send again waits", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, sup(4));
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, unitAt(4));
    server.on("POST", /\/mpump\/lines\/l1\/correct$/, () => { throw new TypeError("Failed to fetch"); });
    const u = userEvent.setup();
    show();
    await startCorrection(u);
    await u.click(box().getByRole("button", { name: "Save" }));
    await screen.findByText(/No answer came/);
    act(() => setClose("s1", { hold: "unknown" }));
    await waitFor(() => expect(box().getByRole("button", { name: "Send again" }).matches(":disabled")).toBe(true));
    expect(posts()).toHaveLength(1);
  });

  it("a voucher read at another version than the shift offers no correction until they agree", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, sup(5));
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, unitAt(4));
    const u = userEvent.setup();
    show();
    await screen.findByText("Corrected in place");
    await openDelivery(u);
    expect((await screen.findByRole("button", { name: "Correct rate" })).matches(":disabled")).toBe(true);
    expect(document.querySelector("[data-correct-wait]")).not.toBeNull();
  });
});

describe("Moving Pump manual pricing and branch rights (MP-22)", () => {
  it("EDIT without APPROVE: a manual ₹110 on both sides is kept as it is, never replaced by the day rate", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, sup(4));
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, unitAt(4));
    server.on("POST", /\/mpump\/lines\/l1\/correct$/, { id: "l1" });
    const u = userEvent.setup();
    show(["VIEW", "EDIT"]);
    await screen.findByText("Corrected in place");
    await openDelivery(u);
    await u.click(await screen.findByRole("button", { name: "Correct rate" }));
    const rt = screen.getByLabelText("Corrected rate type") as HTMLSelectElement, bt = screen.getByLabelText("Corrected billed rate type") as HTMLSelectElement;
    expect(rt.value).toBe("manual"); expect(bt.value).toBe("manual");
    expect(rt.matches(":disabled") && bt.matches(":disabled")).toBe(true);
    expect((screen.getByLabelText("Corrected rate") as HTMLInputElement).value).toBe("110.00");
    expect(document.querySelector("[data-manual-kept]")).not.toBeNull();
    await u.type(screen.getByLabelText("Correction reason"), "Reason only");
    await u.click(box().getByRole("button", { name: "Save" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    expect(posts()[0].body).toMatchObject({ rateType: "manual", rate: "110.00", billedRateType: "manual", billedRate: "110.00", billedQty: "98.000" });
  });

  it("EDIT without APPROVE on a mixed line: the manual side stays, the day side may change", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, sup(4));
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, unitAt(4, [{ ...delivery, billedRateType: "day", billedRate: "100.00" }]));
    server.on("POST", /\/mpump\/lines\/l1\/correct$/, { id: "l1" });
    const u = userEvent.setup();
    show(["VIEW", "EDIT"]);
    await screen.findByText("Corrected in place");
    await openDelivery(u);
    await u.click(await screen.findByRole("button", { name: "Correct rate" }));
    const bt = screen.getByLabelText("Corrected billed rate type") as HTMLSelectElement;
    expect([...bt.options].map((o) => o.value)).not.toContain("manual");
    await u.selectOptions(bt, "up");
    await u.type(screen.getByLabelText("Correction reason"), "Round up");
    await u.click(box().getByRole("button", { name: "Save" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    expect(posts()[0].body).toMatchObject({ rateType: "manual", rate: "110.00", billedRateType: "up", billedRate: "" });
  });

  it("APPROVE held only at another branch does not unlock a manual change at this shift's branch; EDIT only elsewhere offers nothing", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, sup(4));
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, unitAt(4));
    const u = userEvent.setup();
    const a = show(["VIEW"], { b1: { "mpump.shift": ["VIEW", "EDIT"] }, b2: { "mpump.shift": ["VIEW", "EDIT", "APPROVE"] } });
    await screen.findByText("Corrected in place");
    await openDelivery(u);
    await u.click(await screen.findByRole("button", { name: "Correct rate" }));
    expect((screen.getByLabelText("Corrected rate type") as HTMLSelectElement).matches(":disabled")).toBe(true);
    a.unmount();
    resetMpCancelHolds();
    show(["VIEW"], { b1: { "mpump.shift": ["VIEW"] }, b2: { "mpump.shift": ["VIEW", "EDIT", "APPROVE"] } });
    await screen.findByText("Corrected in place");
    await openDelivery(u);
    await screen.findByText("Synthetic 15-day site");
    expect(screen.queryByRole("button", { name: "Correct rate" })).toBeNull();
  });
});

/**
 * MP-17 on synthetic data: what a close answered is what the screen shows before anything is offered
 * again. A closed answer or read-back is put into the shift's cache at once and the close stays held
 * until the screen shows that revision, so a slow or failing refresh leaves no second Close and no
 * false Ready; a newer open revision holds the close until the shift and its reconciliation are both
 * that revision; a refusal frees it; another shift is not held.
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
vi.mock("next/navigation", () => ({ useParams: () => ({ shiftId: "s1" }), useSearchParams: () => new URLSearchParams() }));
const { MpShiftView } = await import("./shift");
const { resetMpCancelHolds } = await import("./shared");

const tanker = { unitId: "u1", code: "TA", name: "Tanker A", kind: "tanker", vehicle: "XX00AA0001", itemId: "hsd", item: "HSD", opening: "1000.000", closing: "1120.000",
  dispensed: "120.000", pumpTest: "5.000", transfer: "15.000", netSales: "100.000", delivered: "100.000", shortage: "0.000", excess: "0.000", difference: "0.000", amount: "10000.00",
  billedQty: "100.000", billedAmount: "10000.00", differenceAmount: "0.00", driverId: "dr1", driver: "Synthetic driver", lines: 3, transferIn: "0.000", book: "2880.000" };
const shiftAt = (version: number) => ({ id: "s1", ref: "DIBR/MDU/2627/0001/S1", dayId: "d1", branchId: "b1", no: 1, status: "open", correctionRound: 0, state: "Open", version, eodNo: 7,
  day: "2026-12-31", manager: "Synthetic day manager", dayStart: "2026-12-31T00:30:01Z", dayEnd: "2027-01-01T00:29:59Z", supervisorId: "e2", supervisor: "Synthetic supervisor",
  startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", rates: [{ itemId: "hsd", item: "HSD", rate: "100.00" }], tankers: [tanker],
  totals: { pumpTest: "5.000", transfer: "15.000", sale: "100.000", nozzleSaleAmount: "10000.00", billedAmount: "10000.00" } });

let server: ReturnType<typeof installServer>;
let version = 3;
beforeEach(() => {
  version = 3;
  resetMpCancelHolds();
  server = installServer();
  server.on("GET", /\/mpump\/shifts\/s1$/, () => shiftAt(version));
  server.on("GET", /\/mpump\/shifts\/s1\/units\/u1$/, { tanker, lines: [], available: "2880.000", categories: { customer: "Credit Customer Party Name" },
    shift: { ref: "R", eodNo: 7, day: "2026-12-31", startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", status: "open", rates: [{ itemId: "hsd", item: "HSD", rate: "100.00" }] } });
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
const closes = () => server.calls.filter((c) => c.method === "POST" && c.path.endsWith("/close"));
const closeBtn = () => screen.getByRole("button", { name: "Close shift" }) as HTMLButtonElement;
const openVoucher = async (u: ReturnType<typeof userEvent.setup>) => u.click(screen.getByRole("button", { name: "Transfer" }));

const ready = () => screen.queryByText("Ready to close");
const shiftClosed = (v: number) => ({ ...shiftAt(v), status: "closed", state: "Closed" });

describe("MP-17 close confirmation", () => {
  it("a closed answer with a slow refresh offers no second Close and no Ready until the closed shift shows", async () => {
    let release: () => void = () => {};
    let closed = false;
    server.replace("POST", /\/mpump\/shifts\/s1\/close$/, () => { closed = true; return { posted: ["MS-1"] }; });
    server.replace("GET", /\/mpump\/shifts\/s1$/, () => (closed ? new Promise((r) => { release = () => r(shiftClosed(4)); }) : shiftAt(version)));
    const u = userEvent.setup();
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    expect(ready()).not.toBeNull();
    await u.click(closeBtn());
    await waitFor(() => expect(closes()).toHaveLength(1));
    await waitFor(() => expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("has an answer"));
    expect(closeBtn().disabled).toBe(true);
    expect(ready()).toBeNull();
    await u.click(closeBtn());
    expect(closes()).toHaveLength(1);
    release();
    await waitFor(() => expect(screen.queryByRole("button", { name: "Close shift" })).toBeNull());
    expect(closes()).toHaveLength(1);
  });

  it("a lost answer read back as closed shows the closed shift at once though later refreshes fail", async () => {
    let reads = 0;
    server.replace("POST", /\/mpump\/shifts\/s1\/close$/, () => { throw new TypeError("Failed to fetch"); });
    const u = userEvent.setup();
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    server.replace("GET", /\/mpump\/shifts\/s1$/, () => { reads += 1; if (reads === 1) return shiftClosed(4); throw new TypeError("Failed to fetch"); });
    await u.click(closeBtn());
    await waitFor(() => expect(screen.queryByRole("button", { name: "Close shift" })).toBeNull());
    expect(ready()).toBeNull();
    expect(closes()).toHaveLength(1);
  });

  it("a refusal frees the close with its reason", async () => {
    server.replace("POST", /\/mpump\/shifts\/s1\/close$/, { error: { code: "not_reconciled", message: "Tanker A is not reconciled." } }, 409);
    const u = userEvent.setup();
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await u.click(closeBtn());
    expect(await screen.findByText(/Not closed: Tanker A is not reconciled\./)).toBeTruthy();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
  });

  it("a newer open revision holds the close until the shift and its reconciliation are both that revision", async () => {
    let recon = 3;
    server.replace("POST", /\/mpump\/shifts\/s1\/close$/, () => { throw new TypeError("Failed to fetch"); });
    server.replace("GET", /\/mpump\/shifts\/s1\/reconciliation$/, () => ({ blockers: [], missing: [], unaccounted: "0.00", money: {}, totals: {}, postings: [], corrections: [], version: recon }));
    const u = userEvent.setup();
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    version = 5; // someone saved the shift meanwhile: the read-back is open at 5
    await u.click(closeBtn());
    expect(await screen.findByText(/Not closed: the shift is still open/)).toBeTruthy();
    // The screen shows 5 now, the reconciliation is still 3: no Close, no Ready.
    await waitFor(() => expect(document.querySelector("[data-recon-revision]")).not.toBeNull());
    expect(closeBtn().disabled).toBe(true);
    expect(ready()).toBeNull();
    recon = 5;
    await u.click(screen.getByRole("button", { name: "Transfer" }));
    await u.click(screen.getByRole("button", { name: "Transfer" })); // the panel reads the reconciliation again
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    expect(closes()).toHaveLength(1);
  });

  it("a close held on one shift does not hold another shift", async () => {
    let answer: (v: unknown) => void = () => {};
    server.replace("POST", /\/mpump\/shifts\/s1\/close$/, () => new Promise((r) => { answer = r; }));
    const u = userEvent.setup();
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await u.click(closeBtn());
    await waitFor(() => expect(closeBtn().disabled).toBe(true));
    const { readClose } = await import("./shared");
    expect(readClose("s1").hold).toBe("sending");
    expect(readClose("s2").hold).toBeNull();
    answer({ posted: [] });
  });
});

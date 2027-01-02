/**
 * MP-13 on synthetic data: a close of a Moving Pump shift stays held across navigation. The close
 * panel is not shown while a tanker's voucher (Tanker Detail > Transfer) is open, and it remounts when
 * the voucher closes; the close on its way, being read back or unknown is kept by shift in a store the
 * screen subscribes to, so the remounted panel and the Tanker Detail grid both see it, and an answer
 * that arrives while the panel is not shown settles it.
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

describe("MP-13 close status across navigation", () => {
  it("a close on its way stays held while Tanker Detail is open and after coming back; its late answer settles it", async () => {
    let answer: (v: unknown) => void = () => {};
    server.replace("POST", /\/mpump\/shifts\/s1\/close$/, () => new Promise((r) => { answer = r; }));
    const u = userEvent.setup();
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await u.click(closeBtn());
    await waitFor(() => expect(closes()).toHaveLength(1));
    await openVoucher(u);
    // The close panel is not shown now; the grid still knows a close is on its way.
    await waitFor(() => expect(screen.queryByRole("button", { name: "Close shift" })).toBeNull());
    expect(document.querySelector("[data-close-held]")).not.toBeNull();
    expect((screen.getByLabelText("Closing TA") as HTMLInputElement).disabled).toBe(true);
    await openVoucher(u); // back to the shift: the panel remounts
    await waitFor(() => expect(screen.getByRole("button", { name: "Close shift" })).toBeTruthy());
    expect(closeBtn().disabled).toBe(true);
    await u.click(closeBtn());
    expect(closes()).toHaveLength(1);
    await openVoucher(u); // the answer arrives while the panel is not shown
    version = 4;
    answer({ posted: ["MS-1"] });
    await waitFor(() => expect(document.querySelector("[data-close-held]")).toBeNull());
    await openVoucher(u);
    await waitFor(() => expect(screen.getByRole("button", { name: "Close shift" })).toBeTruthy());
    expect(closes()).toHaveLength(1);
  });

  it("a lost answer read back as unknown stays unknown after navigation, and Check status settles it", async () => {
    let reads = 0;
    server.replace("POST", /\/mpump\/shifts\/s1\/close$/, () => { throw new TypeError("Failed to fetch"); });
    const u = userEvent.setup();
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    server.replace("GET", /\/mpump\/shifts\/s1$/, () => { reads += 1; if (reads <= 1) throw new TypeError("Failed to fetch"); return { ...shiftAt(version), status: "closed" }; });
    await u.click(closeBtn());
    await waitFor(() => expect(screen.getByRole("button", { name: "Check status" })).toBeTruthy());
    await openVoucher(u);
    await waitFor(() => expect(screen.queryByRole("button", { name: "Check status" })).toBeNull());
    expect(document.querySelector("[data-close-held]")?.textContent).toContain("Close status unknown");
    await openVoucher(u);
    await waitFor(() => expect(screen.getByRole("button", { name: "Check status" })).toBeTruthy());
    expect(closes()).toHaveLength(1);
    await u.click(screen.getByRole("button", { name: "Check status" }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Check status" })).toBeNull());
    expect(closes()).toHaveLength(1);
  });

  it("two views of the same shift share one close state", async () => {
    let answer: (v: unknown) => void = () => {};
    server.replace("POST", /\/mpump\/shifts\/s1\/close$/, () => new Promise((r) => { answer = r; }));
    const u = userEvent.setup();
    show();
    show();
    await waitFor(() => expect(screen.getAllByRole("button", { name: "Close shift" }).every((b) => !(b as HTMLButtonElement).disabled)).toBe(true));
    await u.click(screen.getAllByRole("button", { name: "Close shift" })[0]);
    await waitFor(() => expect(screen.getAllByRole("button", { name: "Close shift" }).every((b) => (b as HTMLButtonElement).disabled)).toBe(true));
    await u.click(screen.getAllByRole("button", { name: "Close shift" })[1]);
    expect(closes()).toHaveLength(1);
    answer({ posted: [] });
  });
});

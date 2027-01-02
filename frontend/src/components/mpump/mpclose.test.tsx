/**
 * MP-01 on synthetic data: the Moving Pump shift does not close while anything typed on it is
 * unsaved (Tanker Detail closing meter or driver, a tanker line, a money entry), saving or stale.
 * Drafts survive switching the tanker voucher; a late save answer clears only what it confirmed;
 * a save names the version the edit was typed against, and a newer save by someone else is never
 * taken over.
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

describe("Moving Pump close with unsaved edits (MP-01)", () => {
  it("sends no close while the closing meter or driver is unsaved, then one close with the saved version", async () => {
    server.on("PUT", /\/mpump\/shifts\/s1\/tankers$/, () => { version = 4; return { version }; });
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await userEvent.clear(await screen.findByLabelText("Closing TA"));
    await userEvent.type(screen.getByLabelText("Closing TA"), "1125");
    expect(closeBtn().disabled).toBe(true);
    expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("Tanker Detail");
    await userEvent.click(closeBtn());
    await userEvent.click(screen.getByRole("button", { name: "Clear" }));
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await userEvent.selectOptions(await screen.findByLabelText("Driver TA"), "dr2");
    expect(closeBtn().disabled).toBe(true);
    await userEvent.click(closeBtn());
    expect(closes()).toHaveLength(0);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations().find((m) => m.path.endsWith("/tankers"))?.body).toMatchObject({ version: 3, lines: [{ unitId: "u1", driverId: "dr2" }] }));
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await userEvent.click(closeBtn());
    await waitFor(() => expect(closes()).toHaveLength(1));
    expect(closes()[0].body).toEqual({ version: 4 });
  });

  it("keeps a tanker line draft across switching the voucher, and the draft holds the close", async () => {
    show();
    await userEvent.click(await screen.findByRole("button", { name: "Transfer" }));
    await userEvent.click(await screen.findByRole("tab", { name: "Net Sale Qty" }));
    await userEvent.type(screen.getByLabelText("Opening Meter"), "1100");
    // Close the voucher: the money and close come back, and the draft holds the close.
    await userEvent.click(screen.getByRole("button", { name: "Transfer" }));
    await waitFor(() => expect(closeBtn().disabled).toBe(true));
    expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("TA Net Sale Qty");
    await userEvent.click(closeBtn());
    expect(closes()).toHaveLength(0);
    // Back to the tanker and tab: the typed meter is still there.
    await userEvent.click(screen.getByRole("button", { name: "Transfer" }));
    await userEvent.click(await screen.findByRole("tab", { name: "Net Sale Qty" }));
    expect((screen.getByLabelText("Opening Meter") as HTMLInputElement).value).toBe("1100");
  });

  it("keeps typing made while a save is on its way, and blocks the close meanwhile", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("PUT", /\/mpump\/shifts\/s1\/tankers$/, () => new Promise((r) => { answer = r; }));
    show();
    await userEvent.clear(await screen.findByLabelText("Closing TA"));
    await userEvent.type(screen.getByLabelText("Closing TA"), "1125");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("Wait until"));
    await userEvent.type(screen.getByLabelText("Closing TA"), "0");
    version = 4;
    answer({ version: 4 });
    await waitFor(() => expect(server.calls.filter((c) => c.method === "GET" && c.path.endsWith("/shifts/s1")).length).toBeGreaterThan(1));
    expect((screen.getByLabelText("Closing TA") as HTMLInputElement).value).toBe("11250");
    expect(closeBtn().disabled).toBe(true);
    expect(closes()).toHaveLength(0);
  });

  it("does not take over another user's save: the stale edit names its own version and the close waits", async () => {
    server.on("PUT", /\/mpump\/shifts\/s1\/tankers$/, { error: { code: "version_conflict", message: "Someone changed this shift since you opened it." } }, 409);
    const client = show();
    await userEvent.clear(await screen.findByLabelText("Closing TA"));
    await userEvent.type(screen.getByLabelText("Closing TA"), "1125");
    version = 5;
    await client.refetchQueries();
    expect(await screen.findByText(/Someone saved this shift after you changed Tanker Detail here/)).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations().find((m) => m.path.endsWith("/tankers"))?.body).toMatchObject({ version: 3 }));
    expect((screen.getByLabelText("Closing TA") as HTMLInputElement).value).toBe("1125");
    expect(closeBtn().disabled).toBe(true);
    expect(closes()).toHaveLength(0);
  });
});

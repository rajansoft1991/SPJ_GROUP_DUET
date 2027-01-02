/**
 * MP-10 on synthetic data. A cancel or a close whose answer is lost is settled only by reading this
 * shift and this row back. While that read is on its way, or fails, the hold stays: no second cancel,
 * no close, no Ready banner, and Check status reads again. The hold survives a tab change and a
 * remount of the shift screen; a reload starts afresh from the saved rows. A retry is offered only
 * when the row is confirmed active; a confirmed cancel refreshes the totals once. A close that timed
 * out is never reported as Not closed: it is read back, and only the shift's status says closed.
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
const { toast } = await import("sonner");

const tk = (unitId: string, code: string) => ({ unitId, code, name: `Tanker ${code}`, kind: "tanker", vehicle: `XX00AA000${code}`, itemId: "hsd", item: "HSD", opening: "1000.000",
  closing: "1120.000", dispensed: "120.000", pumpTest: "5.000", transfer: "15.000", netSales: "100.000", delivered: "100.000", shortage: "0.000", excess: "0.000", difference: "0.000",
  amount: "10000.00", billedQty: "100.000", billedAmount: "10000.00", differenceAmount: "0.00", driverId: "dr1", driver: "Synthetic driver", lines: 3, transferIn: "0.000", book: "2880.000" });
const TA = tk("u1", "TA");
const TB = tk("u2", "TB");
const shift = { id: "s1", ref: "R/S1", dayId: "d1", branchId: "b1", no: 1, status: "open", correctionRound: 0, state: "Open", version: 3, eodNo: 7, day: "2026-12-31",
  manager: "Synthetic day manager", dayStart: "2026-12-31T00:30:01Z", dayEnd: "2027-01-01T00:29:59Z", supervisorId: "e2", supervisor: "Synthetic supervisor",
  startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", rates: [{ itemId: "hsd", item: "HSD", rate: "100.00" }], tankers: [TA, TB],
  totals: { pumpTest: "5.000", transfer: "15.000", sale: "100.000", nozzleSaleAmount: "10000.00", billedAmount: "10000.00" } };
const voucher = (t: typeof TA) => ({ tanker: t, lines: [], available: "2880.000", categories: { customer: "Credit Customer Party Name" },
  shift: { ref: "R", eodNo: 7, day: "2026-12-31", startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", status: "open", rates: [{ itemId: "hsd", item: "HSD", rate: "100.00" }] } });

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  vi.clearAllMocks();
  resetMpCancelHolds?.();
  server = installServer();
  server.on("GET", /\/mpump\/shifts\/s1$/, shift);
  server.on("GET", /\/mpump\/shifts\/s1\/units\/u1$/, voucher(TA));
  server.on("GET", /\/mpump\/shifts\/s1\/units\/u2$/, voucher(TB));
  server.on("GET", /\/mpump\/stock/, { units: [{ id: "u1", code: "TA", name: "Tanker TA", kind: "tanker", itemId: "hsd", active: true }, { id: "u2", code: "TB", name: "Tanker TB", kind: "tanker", itemId: "hsd", active: true },
    { id: "u3", code: "ST", name: "Storage", kind: "storage", itemId: "hsd", active: true }] });
  server.on("GET", /\/mpump\/people/, { options: [{ id: "dr1", name: "Synthetic driver" }] });
  server.on("GET", /\/mpump\/shifts\/s1\/reconciliation$/, { blockers: [], missing: [], unaccounted: "0.00", money: {}, totals: {}, postings: [], corrections: [], version: 3 });
  server.on("GET", /\/mpump\/money-masters/, { mops: [{ id: "m1", name: "Cash", kind: "cash", active: true, receipt: true, payment: true }, { id: "m2", name: "PhonePe", kind: "upi", active: true, receipt: true, payment: true }],
    expenseItems: [], fleetCards: [], mopKinds: {}, mopSources: {}, accounts: [], postingAccounts: {}, postingLabels: [] });
  server.on("GET", /\/mpump\/shifts\/s1\/entries$/, { entries: [{ id: "e1", kind: "mop", amount: "300.00", mop: "Cash", status: "active", reconciled: "0.00", at: "2026-12-31T05:00:00Z" }],
    totals: {}, money: {}, deliveries: [], kinds: {}, categories: {}, categoriesFor: {} });
  server.otherwise({ options: [], units: [] });
});

function show(): () => void {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const r = render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["mpump"], permissions: { "mpump.shift": ["VIEW", "CREATE", "EDIT", "APPROVE"] } }) }}>
        <MpShiftView shiftId="s1" />
      </Harness>
    </QueryClientProvider>,
  );
  return r.unmount;
}

const closeBtn = () => screen.getByRole("button", { name: /^(Close|Reclose) shift$/ }) as HTMLButtonElement;
const posts = (re: RegExp) => server.calls.filter((c) => c.method === "POST" && re.test(c.path));
const gets = (re: RegExp) => server.calls.filter((c) => c.method === "GET" && re.test(c.path));
const ready = () => screen.queryByText("Ready to close");
const cancelState = () => document.querySelector("[data-cancel-state]")?.getAttribute("data-cancel-state") ?? null;
const entries = (status: string) => ({ entries: [{ id: "e1", kind: "mop", amount: "300.00", mop: "Cash", status, reconciled: "0.00", at: "2026-12-31T05:00:00Z" }],
  totals: {}, money: {}, deliveries: [], kinds: {}, categories: {}, categoriesFor: {} });

describe("Moving Pump cancel with an unknown result (MP-10)", () => {
  it("keeps holding after a failed read, across a remount, and Check status settles it as cancelled once", async () => {
    let mode: "active" | "fail" | "cancelled" = "active";
    // Only the read-back right after the cancel fails; the list itself stays readable.
    server.on("POST", /\/mpump\/entries\/e1\/cancel$/, () => { throw new TypeError("Failed to fetch"); });
    server.replace("GET", /\/mpump\/shifts\/s1\/entries$/, () => { if (mode === "fail") { mode = "active"; throw new TypeError("Failed to fetch"); } return entries(mode); });
    let unmount = show();
    await userEvent.type(await screen.findByLabelText("Reason to cancel e1"), "Wrong mode");
    await waitFor(() => expect(ready()).not.toBeNull());
    mode = "fail";
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(cancelState()).toBe("unknown"));
    // The hold stays: no second cancel, no close, no Ready banner, Check status offered.
    expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
    expect(closeBtn().disabled).toBe(true);
    expect(ready()).toBeNull();
    expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("cancel not confirmed");
    // A remount of the shift screen keeps the hold.
    unmount();
    unmount = show();
    await waitFor(() => expect(cancelState()).toBe("unknown"));
    expect(closeBtn().disabled).toBe(true);
    // Check status: the read now answers cancelled. The totals are read once more, the hold ends.
    mode = "cancelled";
    const before = gets(/\/shifts\/s1\/entries$/).length;
    await userEvent.click(screen.getByRole("button", { name: "Check status" }));
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalledWith("The entry was cancelled; nothing more to do."));
    await waitFor(() => expect(cancelState()).toBeNull());
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    expect(gets(/\/shifts\/s1\/entries$/).length - before).toBeLessThanOrEqual(3);
    expect(posts(/\/entries\/e1\/cancel$/)).toHaveLength(1);
    unmount();
  });

  it("offers a retry only once the entry is confirmed active, and two quick presses send one cancel", async () => {
    let mode: "active" | "fail" = "active";
    let n = 0;
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/mpump\/entries\/e1\/cancel$/, () => { n += 1; if (n === 1) throw new TypeError("Failed to fetch"); return new Promise((r) => { answer = r; }); });
    server.replace("GET", /\/mpump\/shifts\/s1\/entries$/, () => { if (mode === "fail") throw new TypeError("Failed to fetch"); return entries("active"); });
    show();
    await userEvent.type(await screen.findByLabelText("Reason to cancel e1"), "Wrong mode");
    mode = "fail";
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(cancelState()).toBe("unknown"));
    mode = "active";
    await userEvent.click(screen.getByRole("button", { name: "Check status" }));
    await waitFor(() => expect(vi.mocked(toast.error)).toHaveBeenCalledWith("The cancel got no answer and the entry is still active; cancel it again if it is wrong."));
    // Confirmed active: Cancel is offered again; a double press sends one.
    const again = await screen.findByRole("button", { name: "Cancel" });
    await userEvent.dblClick(again);
    await waitFor(() => expect(cancelState()).toBe("sending"));
    expect(posts(/\/entries\/e1\/cancel$/)).toHaveLength(2);
    expect(closeBtn().disabled).toBe(true);
    answer({});
    await waitFor(() => expect(cancelState()).toBeNull());
  });

  it("starts afresh after a reload: the saved row decides, nothing is held", async () => {
    server.on("POST", /\/mpump\/entries\/e1\/cancel$/, () => { throw new TypeError("Failed to fetch"); });
    let mode: "active" | "fail" | "cancelled" = "active";
    server.replace("GET", /\/mpump\/shifts\/s1\/entries$/, () => { if (mode === "fail") throw new TypeError("Failed to fetch"); return entries(mode); });
    const unmount = show();
    await userEvent.type(await screen.findByLabelText("Reason to cancel e1"), "Wrong mode");
    mode = "fail";
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(cancelState()).toBe("unknown"));
    unmount();
    resetMpCancelHolds?.(); // a reload
    mode = "cancelled";
    show();
    await waitFor(() => expect(screen.getByText("cancelled")).toBeTruthy());
    expect(cancelState()).toBeNull();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
  });

  it("holds the close for a tanker line cancel with an unknown result", async () => {
    const line = (status: string) => ({ id: "l1", kind: "test", unit: "TA", qty: "5.000", opening: "1000.000", closing: "1005.000", status, remarks: "" });
    let mode: "ok" | "fail" = "ok";
    server.replace("GET", /\/mpump\/shifts\/s1\/units\/u1$/, () => { if (mode === "fail") { mode = "ok"; throw new TypeError("Failed to fetch"); } return { ...voucher(TA), lines: [line("active")] }; });
    server.on("POST", /\/mpump\/lines\/l1\/cancel$/, () => { throw new TypeError("Failed to fetch"); });
    vi.spyOn(window, "prompt").mockReturnValue("Typed wrong");
    show();
    await userEvent.click((await waitFor(() => { const b = document.querySelector('[data-unit="TA"]')?.querySelector("button"); expect(b).toBeTruthy(); return b; })) as HTMLButtonElement);
    const box = await waitFor(() => { const v = document.querySelector('[data-tanker-voucher="u1"]'); expect(v?.querySelector('[data-line="test"]')).toBeTruthy(); return v as HTMLElement; });
    const cancel = within(box).getByRole("button", { name: "Cancel" });
    mode = "fail";
    await userEvent.click(cancel);
    await waitFor(() => expect(box.querySelector("[data-cancel-state]")?.getAttribute("data-cancel-state")).toBe("unknown"));
    expect(within(box).queryByRole("button", { name: "Cancel" })).toBeNull();
    await userEvent.click(within(box).getByRole("button", { name: "Check status" }));
    await waitFor(() => expect(box.querySelector("[data-cancel-state]")).toBeNull());
    expect(posts(/\/lines\/l1\/cancel$/)).toHaveLength(1);
  });
});

describe("Moving Pump close with an unknown result (MP-10)", () => {
  it("reads a lost close back: closed is reported, never Not closed", async () => {
    let status = "open";
    server.replace("GET", /\/mpump\/shifts\/s1$/, () => ({ ...shift, status }));
    server.on("POST", /\/mpump\/shifts\/s1\/close$/, () => { status = "closed"; throw new TypeError("Failed to fetch"); });
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await userEvent.click(closeBtn());
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalledWith("The shift was closed; nothing more to do."));
    expect(screen.queryByText(/Not closed/)).toBeNull();
    expect(posts(/\/shifts\/s1\/close$/)).toHaveLength(1);
  });

  it("keeps Close status unknown across a remount when the read fails, then reports still open", async () => {
    let fail = false;
    server.replace("GET", /\/mpump\/shifts\/s1$/, () => { if (fail) throw new TypeError("Failed to fetch"); return shift; });
    server.on("POST", /\/mpump\/shifts\/s1\/close$/, () => { fail = true; throw new TypeError("Failed to fetch"); });
    let unmount = show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await userEvent.click(closeBtn());
    await waitFor(() => expect(document.querySelector("[data-check-close]")).not.toBeNull());
    expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("Close status unknown");
    expect(closeBtn().disabled).toBe(true);
    expect(ready()).toBeNull();
    expect(screen.queryByText(/Not closed/)).toBeNull();
    fail = false;
    unmount();
    unmount = show();
    await waitFor(() => expect(document.querySelector("[data-check-close]")).not.toBeNull());
    expect(closeBtn().disabled).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: "Check status" }));
    await waitFor(() => expect(screen.getByText(/Not closed: the shift is still open/)).toBeTruthy());
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    expect(posts(/\/shifts\/s1\/close$/)).toHaveLength(1);
    unmount();
  });

  it("shows a refused close as Not closed with the server's reason", async () => {
    server.on("POST", /\/mpump\/shifts\/s1\/close$/, { error: { code: "changed_meanwhile", message: "Someone saved this shift meanwhile." } }, 409);
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await userEvent.click(closeBtn());
    await waitFor(() => expect(screen.getByText(/Not closed: Someone saved this shift meanwhile/)).toBeTruthy());
  });
});

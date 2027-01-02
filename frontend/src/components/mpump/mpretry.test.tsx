/**
 * MP-09 on synthetic data. Retry is single-flight: two presses send one request. Each send carries
 * its own attempt identity, so a late answer to an older send never changes a newer one (success or
 * error). A cancel whose answer is lost keeps the close held while the saved status is read back,
 * and says what the server holds: cancelled, or still active. MP-08: no close is sent while the
 * reconciliation shown and the shift are different revisions; the close names the revision shown.
 */
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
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
const { MpDraftContext, useDraft, useMpDraftStore } = await import("./shared");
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
}
const closeBtn = () => screen.getByRole("button", { name: "Close shift" }) as HTMLButtonElement;
const entryPosts = () => server.calls.filter((c) => c.method === "POST" && c.path.endsWith("/entries"));


function Store({ children }: { children: ReactNode }) {
  const s = useMpDraftStore();
  return <MpDraftContext.Provider value={s}>{children}</MpDraftContext.Provider>;
}

describe("Moving Pump Retry and lost answers (MP-09)", () => {
  it("sends one request for two quick Retry presses", async () => {
    let n = 0;
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/mpump\/shifts\/s1\/entries$/, () => { n += 1; if (n === 1) throw new TypeError("Failed to fetch"); return new Promise((r) => { answer = r; }); });
    show();
    await userEvent.selectOptions(await screen.findByLabelText("Transaction Mode"), "m1");
    await userEvent.type(screen.getByLabelText("Amount"), "500");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    const retry = await screen.findByRole("button", { name: "Retry" });
    act(() => { fireEvent.click(retry); fireEvent.click(retry); });
    await waitFor(() => expect(entryPosts()).toHaveLength(2));
    await new Promise((r) => setTimeout(r, 50));
    expect(entryPosts()).toHaveLength(2);
    expect(closeBtn().disabled).toBe(true);
    answer({ id: "e2" });
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
  });

  it("lets no older send's answer change a newer one", () => {
    const { result } = renderHook(() => {
      const store = useMpDraftStore();
      return { store, draft: useDraft("s1|entry|mop", "MOP", { amount: "" }) };
    }, { wrapper: Store });
    const sent = { amount: "500" };
    let a1 = null as ReturnType<typeof result.current.draft.submit>;
    act(() => { a1 = result.current.draft.submit(sent); });
    expect(a1).not.toBeNull();
    // A second submit while the first is on its way sends nothing.
    let again = null as ReturnType<typeof result.current.draft.submit>;
    act(() => { again = result.current.draft.submit(sent); });
    expect(again).toBeNull();
    act(() => result.current.draft.fail(a1!, new TypeError("Failed to fetch")));
    expect(result.current.draft.pending?.unconfirmed).toBe(true);
    let a2 = null as ReturnType<typeof result.current.draft.retry>;
    act(() => { a2 = result.current.draft.retry(); });
    expect(a2?.key).toBe(a1!.key);
    expect(a2?.attempt).not.toBe(a1!.attempt);
    // A late second answer to the first send (error or success) does not touch the retry.
    act(() => result.current.draft.fail(a1!, Object.assign(new Error("refused"), { status: 422 })));
    act(() => result.current.draft.confirm(a1!, sent, { amount: "" }));
    expect(result.current.draft.pending?.attempt).toBe(a2!.attempt);
    expect(result.current.draft.pending?.unconfirmed).toBeFalsy();
    act(() => result.current.draft.confirm(a2!, sent, { amount: "" }));
    expect(result.current.draft.pending).toBeUndefined();
  });

  for (const saved of ["cancelled", "active"]) {
    it(`reads a lost cancel back and reports the saved status (${saved})`, async () => {
      let release: () => void = () => {};
      let reads = 0;
      const entries = (status: string) => ({ entries: [{ id: "e1", kind: "mop", amount: "300.00", mop: "Cash", status, reconciled: "0.00", at: "2026-12-31T05:00:00Z" }],
        totals: {}, money: {}, deliveries: [], kinds: {}, categories: {}, categoriesFor: {} });
      server.on("POST", /\/mpump\/entries\/e1\/cancel$/, () => { throw new TypeError("Failed to fetch"); });
      server.replace("GET", /\/mpump\/shifts\/s1\/entries$/, () => { reads += 1; return reads === 1 ? entries("active") : new Promise((r) => { release = () => r(entries(saved)); }); });
      show();
      await userEvent.type(await screen.findByLabelText("Reason to cancel e1"), "Typed twice");
      await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
      // While the saved status is read back, the close stays held.
      await waitFor(() => expect(reads).toBeGreaterThan(1));
      expect(closeBtn().disabled).toBe(true);
      release();
      if (saved === "cancelled") await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalledWith("The entry was cancelled; nothing more to do."));
      else await waitFor(() => expect(vi.mocked(toast.error)).toHaveBeenCalledWith("The cancel got no answer and the entry is still active; cancel it again if it is wrong."));
    });
  }
});

describe("Moving Pump close names the reconciled revision (MP-08)", () => {
  it("sends no close while the reconciliation and the shift are different revisions", async () => {
    let reconVersion = 2;
    server.replace("GET", /\/mpump\/shifts\/s1\/reconciliation$/, () => ({ blockers: [], missing: [], unaccounted: "0.00", money: {}, totals: {}, postings: [], corrections: [], version: reconVersion }));
    server.on("POST", /\/mpump\/shifts\/s1\/close$/, { posted: [] });
    show();
    await waitFor(() => expect(document.querySelector("[data-recon-revision]")).not.toBeNull());
    expect(closeBtn().disabled).toBe(true);
    fireEvent.click(closeBtn());
    expect(server.calls.filter((c) => c.path.endsWith("/close"))).toHaveLength(0);
    // Read again, both answer revision 3: the close names it.
    reconVersion = 3;
    await waitFor(() => expect(closeBtn().disabled).toBe(false), { timeout: 3000 });
    await userEvent.click(closeBtn());
    await waitFor(() => expect(server.calls.filter((c) => c.path.endsWith("/close"))).toHaveLength(1));
    expect(server.calls.find((c) => c.path.endsWith("/close"))?.body).toEqual({ version: 3 });
  });
});

/**
 * MP-06 and MP-07 on synthetic data.
 * MP-06: each draft has a visible Discard that returns its form to its baseline and drops exactly
 * that draft (a transfer destination picked then changed, a changed shortage/excess line, an
 * abandoned MOP choice); the close blocker names each draft and opens its tanker and tab, or its
 * money voucher; discarding never cancels a saved voucher or clears another draft.
 * MP-07: an Add answered after its form was switched away works on what is typed now: newer typing
 * stays, the same entry is not left ready to be sent twice, and the close stays held; A, B, A across
 * two tankers with a delayed answer; a lost answer is retried with the same request key, so one
 * logical Add makes one entry, while an intentional equal entry gets a new key.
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
const blockedText = () => document.querySelector("[data-close-blocked]")?.textContent ?? "";
const transferButton = (code: string) => (document.querySelector(`[data-unit="${code}"]`)?.querySelector("button") as HTMLButtonElement);
const entryPosts = () => server.calls.filter((c) => c.method === "POST" && c.path.endsWith("/entries"));
const linePosts = () => server.calls.filter((c) => c.method === "POST" && c.path.endsWith("/lines"));

describe("Moving Pump drafts can be discarded (MP-06)", () => {
  it("discards a transfer destination picked then changed, and a changed shortage line, one draft at a time", async () => {
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await userEvent.click(transferButton("TA"));
    await userEvent.click(await screen.findByRole("tab", { name: "Transfer Qty" }));
    await userEvent.selectOptions(await screen.findByLabelText("To Tanker"), "u2");
    await userEvent.selectOptions(screen.getByLabelText("To Tanker"), "u3");
    await userEvent.click(screen.getByRole("tab", { name: "Shortage/Excess" }));
    await userEvent.selectOptions(screen.getByLabelText("Status"), "excess");
    // Back on the shift: both drafts hold the close, each named.
    await userEvent.click(screen.getByRole("button", { name: "Close" }));
    await waitFor(() => expect(closeBtn().disabled).toBe(true));
    expect(blockedText()).toContain("TA Transfer Qty");
    expect(blockedText()).toContain("TA Shortage/Excess");
    // The blocker opens the right tanker and tab.
    await userEvent.click(screen.getByRole("button", { name: "Open TA Transfer Qty" }));
    expect(await screen.findByRole("tab", { name: "Transfer Qty", selected: true })).toBeTruthy();
    expect((screen.getByLabelText("To Tanker") as HTMLSelectElement).value).toBe("u3");
    await userEvent.click(screen.getByRole("button", { name: "Discard" }));
    expect((screen.getByLabelText("To Tanker") as HTMLSelectElement).value).toBe("");
    // The shortage draft is untouched by the other discard.
    await userEvent.click(screen.getByRole("tab", { name: "Shortage/Excess" }));
    expect((screen.getByLabelText("Status") as HTMLSelectElement).value).toBe("excess");
    await userEvent.click(screen.getByRole("button", { name: "Discard" }));
    expect((screen.getByLabelText("Status") as HTMLSelectElement).value).toBe("shortage");
    await userEvent.click(screen.getByRole("button", { name: "Close" }));
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    expect(server.mutations()).toHaveLength(0);
  });

  it("discards an abandoned MOP choice without cancelling the saved entry, and the blocker opens the voucher", async () => {
    show();
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    await userEvent.selectOptions(await screen.findByLabelText("Transaction Mode"), "m2");
    await userEvent.click(screen.getByRole("tab", { name: /Credit Receipt/ }));
    await waitFor(() => expect(closeBtn().disabled).toBe(true));
    expect(blockedText()).toContain("Sales By MOP");
    await userEvent.click(screen.getByRole("button", { name: "Open Sales By MOP" }));
    expect((await screen.findByLabelText("Transaction Mode") as HTMLSelectElement).value).toBe("m2");
    await userEvent.click(screen.getByRole("button", { name: "Discard" }));
    expect((screen.getByLabelText("Transaction Mode") as HTMLSelectElement).value).toBe("");
    await waitFor(() => expect(closeBtn().disabled).toBe(false));
    expect(server.mutations()).toHaveLength(0);
    expect(screen.getByText("300.00")).toBeTruthy();
  });
});

describe("Moving Pump late answers after switching (MP-07)", () => {
  it("keeps a newer money entry typed after switching away and back, and holds the close", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/mpump\/shifts\/s1\/entries$/, () => new Promise((r) => { answer = r; }));
    show();
    await userEvent.selectOptions(await screen.findByLabelText("Transaction Mode"), "m1");
    await userEvent.type(screen.getByLabelText("Amount"), "500");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(entryPosts()).toHaveLength(1));
    const key = entryPosts()[0].key;
    expect(key).toMatch(/^[0-9a-f-]{36}$/);
    // Switch away and back before the answer: the same entry cannot be sent again meanwhile.
    await userEvent.click(screen.getByRole("tab", { name: /Credit Receipt/ }));
    await userEvent.click(screen.getByRole("tab", { name: /Sales By MOP/ }));
    expect((screen.getByRole("button", { name: /Adding/ }) as HTMLButtonElement).disabled).toBe(true);
    expect(blockedText()).toContain("being added");
    // A second entry typed now.
    await userEvent.clear(screen.getByLabelText("Amount"));
    await userEvent.type(screen.getByLabelText("Amount"), "700");
    answer({ id: "e2" });
    await waitFor(() => expect(screen.getByRole("button", { name: "Add" })).toBeTruthy());
    expect((screen.getByLabelText("Amount") as HTMLInputElement).value).toBe("700");
    expect(closeBtn().disabled).toBe(true);
    expect(blockedText()).toContain("Sales By MOP");
    expect(entryPosts()).toHaveLength(1);
  });

  it("A, B, A across two tankers: a delayed line answer never moves values between tankers", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/mpump\/shifts\/s1\/lines$/, () => new Promise((r) => { answer = r; }));
    show();
    await waitFor(() => expect(transferButton("TA")).toBeTruthy());
    await userEvent.click(transferButton("TA"));
    await userEvent.click(await screen.findByRole("tab", { name: "Pump Test" }));
    await userEvent.type(screen.getByLabelText("Opening Meter"), "1000");
    await userEvent.type(screen.getByLabelText("Closing Meter"), "1005");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(linePosts()).toHaveLength(1));
    // To tanker B (warm cache), type there, then back to A before the answer.
    await userEvent.click(screen.getByRole("button", { name: "Close" }));
    await userEvent.click(transferButton("TB"));
    await userEvent.click(await screen.findByRole("tab", { name: "Pump Test" }));
    expect((screen.getByLabelText("Opening Meter") as HTMLInputElement).value).toBe("");
    await userEvent.type(screen.getByLabelText("Opening Meter"), "2000");
    await userEvent.click(screen.getByRole("button", { name: "Close" }));
    await userEvent.click(transferButton("TA"));
    await userEvent.click(await screen.findByRole("tab", { name: "Pump Test" }));
    expect((screen.getByRole("button", { name: /Adding/ }) as HTMLButtonElement).disabled).toBe(true);
    await userEvent.type(screen.getByLabelText("Remarks"), "second");
    answer({ id: "l9" });
    await waitFor(() => expect(screen.getByRole("button", { name: "Add" })).toBeTruthy());
    // A: the sent meters cleared to the next line (opening follows the sent closing), the new remark stays.
    expect((screen.getByLabelText("Opening Meter") as HTMLInputElement).value).toBe("1005");
    expect((screen.getByLabelText("Closing Meter") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("Remarks") as HTMLInputElement).value).toBe("second");
    // B keeps its own draft.
    await userEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(blockedText()).toContain("TB Pump Test");
    await userEvent.click(screen.getByRole("button", { name: "Open TB Pump Test" }));
    expect((await screen.findByLabelText("Opening Meter") as HTMLInputElement).value).toBe("2000");
    expect(linePosts()).toHaveLength(1);
    expect(linePosts()[0].body).toMatchObject({ unitId: "u1", opening: "1000", closing: "1005" });
  });

  it("retries a lost answer with the same key (one entry), and gives an intentional equal entry a new key", async () => {
    let n = 0;
    server.on("POST", /\/mpump\/shifts\/s1\/entries$/, () => { n += 1; if (n === 1) throw new TypeError("Failed to fetch"); return { id: "e2" }; });
    show();
    await userEvent.selectOptions(await screen.findByLabelText("Transaction Mode"), "m1");
    await userEvent.type(screen.getByLabelText("Amount"), "500");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(await screen.findByText("Not confirmed")).toBeTruthy();
    expect(closeBtn().disabled).toBe(true);
    expect(screen.queryByRole("button", { name: "Add" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(entryPosts()).toHaveLength(2));
    expect(entryPosts()[1].key).toBe(entryPosts()[0].key);
    expect(entryPosts()[1].body).toEqual(entryPosts()[0].body);
    await waitFor(() => expect(screen.queryByText("Not confirmed")).toBeNull());
    // The same amount again, on purpose: a new logical entry with a new key.
    await userEvent.type(screen.getByLabelText("Amount"), "500");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(entryPosts()).toHaveLength(3));
    expect(entryPosts()[2].key).not.toBe(entryPosts()[0].key);
  });
});

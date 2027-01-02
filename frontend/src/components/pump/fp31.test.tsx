/**
 * FP-31 and FP-32 on the Fixed Pump correction form, synthetic data only. The form keeps the figures it
 * was opened at as its baseline: a newer version read while it holds changes blocks saving and keeps
 * the changes; reviewing them on the newer figures keeps what the other operator saved where this one
 * changed nothing. Attempts belong to one company, branch, operator, shift and correction round;
 * a late answer for an attempt that was set aside settles nothing; the figures never go to browser
 * storage, and after a hard reload the server's version says whether an earlier save went through.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer, type Call } from "@/test/server";
import { correctionBody, postedValues, reconcile, resetCorrectionAttempts, type CorrectionShift } from "./correctionform";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({ useParams: () => ({ shiftId: "s1" }) }));
const { PumpShiftView } = await import("./pump");

const header = { ref: "R1/S1", dayRef: "R1", eodNo: 1, day: "2027-01-01", manager: "Synthetic day manager", dayStart: "2027-01-01T00:30:00Z", dayEnd: null,
  sequence: 1, shiftsPlanned: 1, supervisorId: "e1", supervisor: "Synthetic supervisor", startAt: "2027-01-01T00:30:00Z", endAt: "2027-01-01T08:30:00Z", rates: [] };
// A shift in correction: 10 L of MS sold at ₹100 as one summary sale (invoice i1), ₹1,000 cash (receipt p1), a ₹100 tea expense (line x1).
const shiftAt = (version: number, litres = "10", o: Record<string, unknown> = {}) => ({
  id: "s1", dayId: "d1", branchId: "b1", no: 1, status: "correction", state: "Correction", correctionRound: 1, openingCash: "0.00", countedCash: "900.00", version, header,
  readings: [{ nozzleId: "n1", nozzle: "N1", tankId: "t1", itemId: "ms", item: "Motor spirit", opening: "0", closing: litres, testing: "0", operator: "Synthetic salesman" }],
  bills: [], allocations: [{ tankId: "t1", litres }], slips: [],
  resolutions: [{ itemId: "ms", kind: "summary_sale", litres, rate: "100.00", amount: null, reason: "Walk-in sales", invoiceId: "i1", invoiceNo: "DIBRSI2627000001" }],
  tenders: [{ receiptId: "p1", mode: "cash", amount: `${Number(litres) * 100}.00`, reference: null, receiptNo: "DIBRRC2627000001" }],
  cashLines: [{ id: "x1", kind: "expense", amount: "40.00", note: "", expense: "Office: Tea" }],
  corrections: [{ round: 1, reason: "Meter slip read wrong", openedBy: "Synthetic admin", openedAt: "2 Jan 2027 10:00", closedBy: null, closedAt: null, before: null, after: null }],
  declared: [], correctionSave: { supported: true },
  check: { products: [], summarySales: "1000.00", tendered: "1000.00", expectedCash: "900.00", countedCash: "900.00", problems: [] as string[] },
  ...o,
});

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  vi.clearAllMocks();
  resetCorrectionAttempts();
  server = installServer();
  server.on("GET", /\/pump\/staff/, { staff: [] });
  server.on("GET", /\/pump\/shifts\/s1\/cash-options$/, { employees: [], customers: [], accounts: [] });
  server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, []);
  server.on("GET", /\/pump\/shifts\/s1\/mop$/, { lines: [], grandTotal: "1000.00", nozzleSale: "1000.00", counterSales: "0.00", difference: "0.00", dsmShortage: "0.00", expenses: "100.00" });
  server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, { nozzleSale: "1000.00", cashLoading: "0.00", duesReceipt: "0.00", collectionTotal: "1000.00", paymentMade: "0.00", grandTotal: "1000.00",
    overview: [], problems: [], canClose: true, status: "correction", recovery: null });
  server.on("GET", /\/pump\/days\//, { vouchers: [] });
  server.otherwise({ mops: [], tanks: [], items: [], lines: [], rows: [], nozzles: [], rates: [], days: [] });
});

function mount(client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } }), user = "u1", rights: ("VIEW" | "EDIT" | "APPROVE")[] = ["VIEW", "EDIT", "APPROVE"]) {
  const { sdfa } = world();
  const view = render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa], user)} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": rights, "pump.day": ["VIEW", "APPROVE"] } }) }}>
        <PumpShiftView shiftId="s1" />
      </Harness>
    </QueryClientProvider>,
  );
  return { ...view, client };
}
const puts = () => server.calls.filter((c) => c.method === "PUT" && /\/pump\/shifts\/s1$/.test(c.path));
const form = () => screen.getByText("Correct the posted entries").closest("[data-correction-form]") as HTMLElement;
const type = async (label: string, value: string) => { const el = within(form()).getByLabelText(label); await userEvent.clear(el); await userEvent.type(el, value); };

const sv = (v: number, o: Record<string, unknown> = {}) => shiftAt(v, "10", o) as unknown as CorrectionShift;
const withExpense = (v: number, amount: string, o: Record<string, unknown> = {}) => shiftAt(v, "10", { cashLines: [{ id: "x1", kind: "expense", amount, note: "", expense: "Office: Tea" }], ...o });

describe("Fixed Pump correction baseline (FP-31)", () => {
  it("a rate-only change put on a newer version keeps the other operator's expense and sends no expense", () => {
    const base = postedValues(sv(7));
    const mine = { ...base, ss: { i1: { litres: "10", rate: "105" } } };
    const next = postedValues(withExpense(8, "65.00") as unknown as CorrectionShift);
    // The old way (comparing the old draft with v8) would send expense 40 back.
    expect(correctionBody(next, mine, "Rate", "k").body.expenses).toEqual([{ id: "x1", amount: "40.00" }]);
    const r = reconcile(base, mine, next);
    expect(r.values.ex.x1).toBe("65.00");
    expect(r.conflicts).toEqual([]);
    const { body } = correctionBody(next, r.values, "Rate", "k");
    expect(body.expenses).toBeUndefined();
    expect(body.summarySales).toEqual([{ invoiceId: "i1", litres: "10", rate: "105" }]);
    // A row the baseline does not have (the invoice is gone) is not sent and does not fail.
    expect(() => correctionBody({ ...base, ss: {} }, mine, "Rate", "k")).not.toThrow();
    expect(correctionBody({ ...base, ss: {} }, mine, "Rate", "k").body.summarySales).toBeUndefined();
  });

  it("names rows both changed, drops a change to a removed row, and takes an added row's figure", () => {
    const base = postedValues(sv(7));
    const mine = { ...base, ex: { x1: "45.00" }, cash: "950.00" };
    const next = postedValues(shiftAt(8, "10", { countedCash: "910.00", cashLines: [{ id: "x2", kind: "expense", amount: "30.00", note: "", expense: "Office: Water" }] }) as unknown as CorrectionShift);
    const r = reconcile(base, mine, next);
    expect(r.dropped).toEqual(["expenses:x1"]);
    expect(r.conflicts).toEqual(["countedCash"]);
    expect(r.values.ex).toEqual({ x2: "30.00" });
    expect(r.values.cash).toBe("950.00");
  });

  it("a newer version read while the form holds a change blocks saving; review keeps 65 and sends only the rate", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    server.on("PUT", /\/pump\/shifts\/s1$/, (c: Call) => { const v = (c.body as { version: number }).version + 1; return { ...withExpense(v, "65.00"), amended: { replay: false, result: { amendments: [] } } }; });
    const { client } = mount();
    await screen.findByText("Correct the posted entries");
    await type("Rate DIBRSI2627000001", "105");
    await type("Correction reason", "Rate was wrong");
    // Operator B saves expense 65 as v8; the screen reads it.
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "65.00"));
    await client.invalidateQueries();
    await waitFor(() => expect(form().querySelector("[data-correction-stale]")).not.toBeNull());
    expect((within(form()).getByLabelText("Rate DIBRSI2627000001") as HTMLInputElement).value).toBe("105");
    expect(within(form()).getByRole("button", { name: "Save correction" }).matches(":disabled")).toBe(true);
    await userEvent.click(within(form()).getByRole("button", { name: "Review my changes on the newer figures" }));
    expect((within(form()).getByLabelText("Expense Office: Tea") as HTMLInputElement).value).toBe("65.00");
    expect(form().querySelector("[data-correction-conflicts]")).toBeNull();
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    await waitFor(() => expect(puts()).toHaveLength(1));
    const sent = puts()[0].body as { version: number; correctionRound: number; corrections: Record<string, unknown> };
    expect(sent.version).toBe(8);
    expect(sent.correctionRound).toBe(1);
    expect(sent.corrections.expenses).toBeUndefined();
    expect(sent.corrections.summarySales).toEqual([{ invoiceId: "i1", litres: "10", rate: "105" }]);
  });

  it("discard takes the newer figures and drops the change", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    const { client } = mount();
    await screen.findByText("Correct the posted entries");
    await type("Expense Office: Tea", "50");
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "65.00"));
    await client.invalidateQueries();
    await userEvent.click(await within(form()).findByRole("button", { name: "Discard my changes" }));
    expect((within(form()).getByLabelText("Expense Office: Tea") as HTMLInputElement).value).toBe("65.00");
    expect(puts()).toHaveLength(0);
  });
});

describe("Fixed Pump correction attempts (FP-32)", () => {
  const start = async (user = "u1") => {
    const m = mount(undefined, user);
    await screen.findByText("Correct the posted entries");
    await type("Rate DIBRSI2627000001", "105");
    await type("Correction reason", "Rate was wrong");
    return m;
  };

  it("a lost answer survives a remount, is sent again once with the same key, body and version, and a double press sends once", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    let n = 0;
    let release: (v: unknown) => void = () => {};
    server.on("PUT", /\/pump\/shifts\/s1$/, () => { n += 1; if (n === 1) throw new TypeError("Failed to fetch"); return new Promise((r) => { release = r; }); });
    const first = await start();
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    await screen.findByText("Answer not received");
    first.unmount();
    mount();
    const again = await screen.findByRole("button", { name: "Send again" });
    again.click();
    again.click();
    await waitFor(() => expect(puts()).toHaveLength(2));
    await new Promise((r) => setTimeout(r, 30));
    expect(puts()).toHaveLength(2);
    expect(puts()[1].body).toEqual(puts()[0].body);
    release({ ...withExpense(8, "40.00"), amended: { replay: true, result: { amendments: [] } } });
    expect(await screen.findByText("Already saved")).toBeTruthy();
  });

  it("a late answer for an attempt the page no longer holds (cleared at logout) settles nothing", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    let release: (v: unknown) => void = () => {};
    server.on("PUT", /\/pump\/shifts\/s1$/, () => new Promise((r) => { release = r; }));
    await start();
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    await waitFor(() => expect(puts()).toHaveLength(1));
    resetCorrectionAttempts(); // the operator signed out: the attempt is gone
    release({ ...withExpense(8, "40.00"), amended: { replay: false, result: { amendments: [] } } });
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByText("Correction saved")).toBeNull();
  });

  it("another operator, or a new correction round, does not see or send the first operator's attempt", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    server.on("PUT", /\/pump\/shifts\/s1$/, () => { throw new TypeError("Failed to fetch"); });
    const a = await start("u1");
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    await screen.findByText("Answer not received");
    a.unmount();
    const b = mount(undefined, "u2");
    await screen.findByText("Correct the posted entries");
    expect(screen.queryByText("Answer not received")).toBeNull();
    b.unmount();
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(9, "40.00", { correctionRound: 2 }));
    mount(undefined, "u1");
    await screen.findByText("Correct the posted entries");
    expect(screen.queryByText("Answer not received")).toBeNull();
    expect(puts()).toHaveLength(1);
  });

  it("without the EDIT right the form is read only and sends nothing", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    mount(undefined, "u1", ["VIEW"]);
    await screen.findByText("Correct the posted entries");
    expect(within(form()).getByLabelText("Rate DIBRSI2627000001").matches(":disabled")).toBe(true);
    expect(puts()).toHaveLength(0);
  });

  it("after a hard reload the figures are not in browser storage, and the server is asked by the save's key (FP-34)", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    server.on("PUT", /\/pump\/shifts\/s1$/, () => { throw new TypeError("Failed to fetch"); });
    const a = await start();
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    await screen.findByText("Answer not received");
    const stored = Object.keys(sessionStorage).map((k) => sessionStorage.getItem(k) ?? "").join("|") + Object.keys(localStorage).map((k) => localStorage.getItem(k) ?? "").join("|");
    expect(stored).not.toMatch(/105|Rate was wrong|summarySales/);
    a.unmount();
    resetCorrectionAttempts(); // the page's memory is gone
    server.on("GET", /correction-status/, { found: false, version: 7, correctionRound: 1 });
    const b = mount();
    expect(await screen.findByText("An earlier save was not answered")).toBeTruthy();
    expect(await screen.findByText(/not known yet/)).toBeTruthy();
    b.unmount();
    resetCorrectionAttempts();
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "40.00"));
    server.replace("GET", /correction-status/, { found: true, version: 8, correctionRound: 1, round: 1, result: {} });
    mount();
    expect(await screen.findByText(/It was saved/)).toBeTruthy();
    expect(puts()).toHaveLength(1);
  });
});

/**
 * FP-33 and FP-34 on the Fixed Pump correction form, synthetic data only. A save whose answer was lost
 * keeps the baseline it was made from (version, round, rows and figures) with its draft, so a form
 * opened again on a newer version compares the draft with that baseline, not with the newer figures.
 * What became of a lost save is read from the server by its exact request key; the version alone
 * proves nothing. The form takes no input while the shift is closing or another part of it saves, and
 * the EDIT right is checked for the shift's own branch.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import { resetCorrectionAttempts } from "./correctionform";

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

const withExpense = (v: number, amount: string, o: Record<string, unknown> = {}) => shiftAt(v, "10", { cashLines: [{ id: "x1", kind: "expense", amount, note: "", expense: "Office: Tea" }], ...o });


// A v8 where operator B changed the expense to 65 and a second summary sale (invoice i2) was added.
const v8 = (o: Record<string, unknown> = {}) => withExpense(8, "65.00", { resolutions: [
  { itemId: "ms", kind: "summary_sale", litres: "10", rate: "100.00", amount: null, reason: "Walk-in sales", invoiceId: "i1", invoiceNo: "DIBRSI2627000001" },
  { itemId: "ms", kind: "summary_sale", litres: "0", rate: "100.00", amount: null, reason: "Added later", invoiceId: "i2", invoiceNo: "DIBRSI2627000002" }], ...o });
const statusCalls = () => server.calls.filter((c) => c.method === "GET" && /correction-status/.test(c.path));

async function loseAt7(user = "u1") {
  server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
  const m = mount(undefined, user);
  await screen.findByText("Correct the posted entries");
  await type("Rate DIBRSI2627000001", "105");
  await type("Correction reason", "Rate was wrong");
  await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
  await screen.findByText("Answer not received");
  return m;
}

describe("Fixed Pump lost save keeps its baseline (FP-33)", () => {
  it("reopened on v8 after a lost save, a stale refusal keeps the edit, blocks Save, and review sends only the rate with 65 kept", async () => {
    server.on("PUT", /\/pump\/shifts\/s1$/, () => { throw new TypeError("Failed to fetch"); });
    const first = await loseAt7();
    first.unmount();
    server.replace("GET", /\/pump\/shifts\/s1$/, v8());
    mount();
    await screen.findByText("Correct the posted entries");
    // The form shows the rows the save was made from, with its draft: no crash on the added invoice.
    expect((within(form()).getByLabelText("Rate DIBRSI2627000001") as HTMLInputElement).value).toBe("105");
    expect((within(form()).getByLabelText("Expense Office: Tea") as HTMLInputElement).value).toBe("40.00");
    server.replace("PUT", /\/pump\/shifts\/s1$/, { error: { code: "changed_meanwhile", message: "The shift was saved meanwhile." } }, 409);
    await userEvent.click(within(form()).getByRole("button", { name: "Send again" }));
    await waitFor(() => expect(puts()).toHaveLength(2));
    expect(puts()[1].body).toEqual(puts()[0].body);
    await waitFor(() => expect(form().querySelector("[data-correction-stale]")).not.toBeNull());
    expect((within(form()).getByLabelText("Rate DIBRSI2627000001") as HTMLInputElement).value).toBe("105");
    expect(within(form()).getByRole("button", { name: "Save correction" }).matches(":disabled")).toBe(true);
    await userEvent.click(within(form()).getByRole("button", { name: "Review my changes on the newer figures" }));
    expect((within(form()).getByLabelText("Expense Office: Tea") as HTMLInputElement).value).toBe("65.00");
    expect(within(form()).getByLabelText("Rate DIBRSI2627000002")).toBeTruthy();
    server.replace("PUT", /\/pump\/shifts\/s1$/, { ...v8({ version: 9 }), amended: { replay: false, result: { amendments: [{}] } } });
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    await waitFor(() => expect(puts()).toHaveLength(3));
    const sent = puts()[2].body as { version: number; corrections: Record<string, unknown> };
    expect(sent.version).toBe(8);
    expect(sent.corrections.expenses).toBeUndefined();
    expect(sent.corrections.summarySales).toEqual([{ invoiceId: "i1", litres: "10", rate: "105" }]);
    expect(await screen.findByText("Correction saved")).toBeTruthy();
  });

  it("rows added or removed on v8 (receipt, expense, meter) do not break the reopened form or leak into the save", async () => {
    server.on("PUT", /\/pump\/shifts\/s1$/, () => { throw new TypeError("Failed to fetch"); });
    const first = await loseAt7();
    first.unmount();
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "65.00", {
      tenders: [{ receiptId: "p2", mode: "upi", amount: "1000.00", reference: null, receiptNo: "DIBRRC2627000002" }],
      cashLines: [{ id: "x2", kind: "expense", amount: "15.00", note: "", expense: "Office: Water" }],
      readings: [{ nozzleId: "n2", nozzle: "N2", tankId: "t1", itemId: "ms", item: "Motor spirit", opening: "0", closing: "10", testing: "0", operator: "Synthetic salesman" }] }));
    mount();
    await screen.findByText("Correct the posted entries");
    expect(within(form()).getByLabelText("Receipt DIBRRC2627000001")).toBeTruthy();
    expect(within(form()).queryByLabelText("Receipt DIBRRC2627000002")).toBeNull();
    await userEvent.click(within(form()).getByRole("button", { name: "Send again" }));
    await waitFor(() => expect(puts()).toHaveLength(2));
    expect(puts()[1].body).toEqual(puts()[0].body);
  });

  it("a successful replay after reopening shows the saved result once", async () => {
    let n = 0;
    server.on("PUT", /\/pump\/shifts\/s1$/, () => { n += 1; if (n === 1) throw new TypeError("Failed to fetch"); return { ...withExpense(8, "40.00"), amended: { replay: true, result: { amendments: [{}] } } }; });
    const first = await loseAt7();
    first.unmount();
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "40.00"));
    mount();
    await userEvent.click(await screen.findByRole("button", { name: "Send again" }));
    expect(await screen.findByText("Already saved")).toBeTruthy();
    expect(puts()).toHaveLength(2);
  });

  it("after the operator signs out and another signs in, the figures are gone from memory; a later round starts clean", async () => {
    server.on("PUT", /\/pump\/shifts\/s1$/, () => { throw new TypeError("Failed to fetch"); });
    const a = await loseAt7("u1");
    a.unmount();
    const b = mount(undefined, "u2");
    await screen.findByText("Correct the posted entries");
    expect(screen.queryByText("Answer not received")).toBeNull();
    expect((within(form()).getByLabelText("Rate DIBRSI2627000001") as HTMLInputElement).value).toBe("100.00");
    b.unmount();
    // u1 again: the page no longer holds u1's figures (another operator used it meanwhile).
    mount(undefined, "u1");
    await screen.findByText("Correct the posted entries");
    expect(screen.queryByText("Answer not received")).toBeNull();
    expect((within(form()).getByLabelText("Rate DIBRSI2627000001") as HTMLInputElement).value).toBe("100.00");
  });
});

describe("Fixed Pump lost save outcome by request key (FP-34)", () => {
  const reload = async (status: unknown) => {
    server.on("PUT", /\/pump\/shifts\/s1$/, () => { throw new TypeError("Failed to fetch"); });
    const a = await loseAt7();
    a.unmount();
    resetCorrectionAttempts(); // hard reload: memory gone, only the marker remains
    server.on("GET", /correction-status/, status);
  };

  it("same version after reload: the outcome is not known yet; checking again asks the server by the exact key", async () => {
    await reload({ found: false, version: 7, correctionRound: 1 });
    mount();
    expect(await screen.findByText(/not known yet/)).toBeTruthy();
    const key = (puts()[0].body as { corrections: { requestKey: string } }).corrections.requestKey;
    await waitFor(() => expect(statusCalls().length).toBeGreaterThan(0));
    expect(statusCalls()[0].path).toContain(`requestKey=${key}`);
    expect(screen.queryByText(/so it was not saved/)).toBeNull();
  });

  it("a newer version without the key: not saved, proven; the marker is cleared", async () => {
    await reload({ found: false, version: 8, correctionRound: 1 });
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "65.00"));
    mount();
    expect(await screen.findByText(/was not saved/)).toBeTruthy();
    await waitFor(() => expect(Object.keys(sessionStorage).filter((k) => k.startsWith("pump.correction-pending.")).length).toBe(0));
  });

  it("a newer version is not taken as our save: only the record with our key says it was saved", async () => {
    await reload({ found: true, version: 8, correctionRound: 1, round: 1, result: { amendments: [{}] } });
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "40.00"));
    mount();
    expect(await screen.findByText(/was saved/)).toBeTruthy();
  });

  it("clears only the marker of the same save: a newer save's marker written meanwhile stays", async () => {
    await reload({});
    const k = Object.keys(sessionStorage).find((x) => x.startsWith("pump.correction-pending."))!;
    let answer: (v: unknown) => void = () => {};
    server.replace("GET", /correction-status/, () => new Promise((r) => { answer = r; }));
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "65.00"));
    mount();
    await waitFor(() => expect(statusCalls().length).toBeGreaterThan(0));
    sessionStorage.setItem(k, JSON.stringify({ key: "a-newer-key", version: 8, round: 1 }));
    answer({ found: false, version: 8, correctionRound: 1 });
    await screen.findByText(/was not saved/);
    expect(JSON.parse(sessionStorage.getItem(k)!).key).toBe("a-newer-key");
  });

  it("with EDIT only on another branch the form is read only and no status is asked", async () => {
    const { sdfa } = world();
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <Harness m={me([sdfa], "u1")} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW"], "pump.day": ["VIEW"] }, branchPermissions: { b2: { "pump.shift": ["VIEW", "EDIT"] } } }) }}>
        <PumpShiftView shiftId="s1" /></Harness></QueryClientProvider>);
    await screen.findByText("Correct the posted entries");
    expect(within(form()).getByLabelText("Rate DIBRSI2627000001").matches(":disabled")).toBe(true);
    expect(statusCalls()).toHaveLength(0);
  });

  it("while the shift is reclosing the form takes no input; with an unanswered save Reclose stays blocked", async () => {
    let release: (v: unknown) => void = () => {};
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    server.on("POST", /\/pump\/shifts\/s1\/close$/, () => new Promise((r) => { release = r; }));
    mount();
    await screen.findByText("Correct the posted entries");
    await userEvent.click(screen.getByRole("button", { name: "Reclose shift" }));
    await waitFor(() => expect(form().querySelector("[data-correction-held]")).not.toBeNull());
    expect(within(form()).getByLabelText("Rate DIBRSI2627000001").matches(":disabled")).toBe(true);
    release({});
  });

  it("with an unanswered save the shift cannot be reclosed", async () => {
    server.on("PUT", /\/pump\/shifts\/s1$/, () => { throw new TypeError("Failed to fetch"); });
    await loseAt7();
    expect(screen.getByRole("button", { name: "Reclose shift" }).matches(":disabled")).toBe(true);
    expect(server.calls.filter((c) => c.method === "POST" && /close$/.test(c.path))).toHaveLength(0);
  });

});

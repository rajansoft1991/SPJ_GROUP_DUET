/**
 * FP-35 and FP-36 on the Fixed Pump shift screen, synthetic data only. A correction save whose outcome
 * is not settled holds the whole shift (Reclose, the main Save, approvals) from the first render, also
 * after a hard reload with only the marker left; only the server settles it, by the status read or by
 * Release. A save confirmed by Check status finishes once: the saved shift is read and becomes the
 * baseline, so the committed edit never shows as a competing one. The approve right is the one at the
 * shift's own branch.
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
const closes = () => server.calls.filter((c) => c.method === "POST" && /\/close$/.test(c.path));
const reclose = () => screen.getByRole("button", { name: "Reclose shift" });
const markers = () => Object.keys(sessionStorage).filter((k) => k.startsWith("pump.correction-pending."));

// Expense 40 -> 60 at v7; the save's answer is lost.
async function loseExpense(user = "u1") {
  server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
  server.on("PUT", /\/pump\/shifts\/s1$/, () => { throw new TypeError("Failed to fetch"); });
  const m = mount(undefined, user);
  await screen.findByText("Correct the posted entries");
  await type("Expense Office: Tea", "60");
  await type("Correction reason", "Tea bill was 60");
  await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
  await screen.findByText("Answer not received");
  return m;
}
// A hard reload after that: memory gone, only the marker of the lost save is left in the tab.
async function hardReload(status: unknown) {
  const m = await loseExpense();
  m.unmount();
  resetCorrectionAttempts();
  server.on("GET", /correction-status/, status);
}

describe("Fixed Pump unsettled correction holds the shift (FP-35)", () => {
  it("after a hard reload with found=false at v7 and nothing else dirty, Reclose is blocked from the first render and sends nothing", async () => {
    await hardReload({ found: false, version: 7, correctionRound: 1 });
    let answer: (v: unknown) => void = () => {};
    server.replace("GET", /correction-status/, () => new Promise((r) => { answer = r; }));
    mount();
    await screen.findByText("Correct the posted entries");
    // Before the status read answers: held already.
    expect(reclose().matches(":disabled")).toBe(true);
    expect(screen.getByText(/Until then the shift does not close/)).toBeTruthy();
    answer({ found: false, version: 7, correctionRound: 1 });
    expect(await screen.findByText(/not known yet/)).toBeTruthy();
    expect(reclose().matches(":disabled")).toBe(true);
    await userEvent.click(reclose());
    expect(closes()).toHaveLength(0);
    // The other parts of the shift take no input either.
    expect(screen.getAllByText("Nozzle Sale")[0].closest("fieldset")!.matches(":disabled")).toBe(true);
    // Nothing on the screen dismisses the evidence: there is no set-aside while the outcome is unknown.
    expect(screen.queryByRole("button", { name: "Set it aside" })).toBeNull();
    expect(markers()).toHaveLength(1);
  });

  it("Release settles a save that never arrived: the server moves the version on, the marker goes, and the hold ends on the newer shift", async () => {
    await hardReload({ found: false, version: 7, correctionRound: 1 });
    server.on("POST", /correction-release$/, { found: false, version: 8, released: true });
    mount();
    await userEvent.click(await screen.findByRole("button", { name: "Release the earlier save" }));
    const rel = server.calls.find((c) => c.method === "POST" && /correction-release$/.test(c.path))!;
    expect(rel.body).toMatchObject({ version: 7 });
    expect(await screen.findByText(/It was not saved/)).toBeTruthy();
    expect(markers()).toHaveLength(0);
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "40.00"));
    await waitFor(() => expect(reclose().matches(":disabled")).toBe(false));
  });

  it("a status read that times out keeps the hold; a late commit found on Check again finishes on the saved shift", async () => {
    await hardReload({});
    server.replace("GET", /correction-status/, () => { throw new TypeError("timeout"); });
    mount();
    expect(await screen.findByText(/not known yet/)).toBeTruthy();
    expect(reclose().matches(":disabled")).toBe(true);
    server.replace("GET", /correction-status/, { found: true, version: 8, correctionRound: 1, round: 1, result: { amendments: [{}] } });
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "60.00"));
    await userEvent.click(screen.getByRole("button", { name: "Check again" }));
    expect(await screen.findByText(/It was saved/)).toBeTruthy();
    expect(screen.getByText("Correction saved")).toBeTruthy();
    await waitFor(() => expect(reclose().matches(":disabled")).toBe(false));
    expect((within(form()).getByLabelText("Expense Office: Tea") as HTMLInputElement).value).toBe("60.00");
    expect(form().querySelector("[data-correction-stale]")).toBeNull();
    expect(markers()).toHaveLength(0);
  });

  it("another operator's marker neither holds this operator nor is read or cleared by them", async () => {
    await hardReload({ found: false, version: 7, correctionRound: 1 });
    mount(undefined, "u2");
    await screen.findByText("Correct the posted entries");
    expect(reclose().matches(":disabled")).toBe(false);
    expect(statusCalls()).toHaveLength(0);
    expect(markers()).toHaveLength(1);
  });

  it("without the EDIT right the lookup waits and the shift stays held; when the right comes back it is looked up by itself", async () => {
    await hardReload({ found: false, version: 8, correctionRound: 1 });
    const { sdfa } = world();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = (rights: ("VIEW" | "EDIT" | "APPROVE")[]) => <QueryClientProvider client={client}>
      <Harness m={me([sdfa], "u1")} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": rights, "pump.day": ["VIEW", "APPROVE"] } }) }}>
        <PumpShiftView shiftId="s1" /></Harness></QueryClientProvider>;
    const r = render(view(["VIEW", "APPROVE"]));
    await screen.findByText("Correct the posted entries");
    expect(await screen.findByText(/needs the right to edit this shift/)).toBeTruthy();
    expect(reclose().matches(":disabled")).toBe(true);
    expect(statusCalls()).toHaveLength(0);
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "65.00"));
    r.rerender(view(["VIEW", "EDIT", "APPROVE"]));
    await waitFor(() => expect(statusCalls()).toHaveLength(1));
    expect(await screen.findByText(/It was not saved/)).toBeTruthy();
    expect(markers()).toHaveLength(0);
  });

  it("a newer marker written by another tab during the lookup is looked up in its turn and keeps the shift held", async () => {
    await hardReload({});
    const k = markers()[0];
    let answer: (v: unknown) => void = () => {};
    server.replace("GET", /correction-status/, () => new Promise((r) => { answer = r; }));
    mount();
    await waitFor(() => expect(statusCalls()).toHaveLength(1));
    sessionStorage.setItem(k, JSON.stringify({ key: "a-newer-key", version: 7, round: 1 }));
    answer({ found: false, version: 8, correctionRound: 1 });
    await screen.findByText(/It was not saved/);
    await waitFor(() => expect(statusCalls().some((c) => c.path.includes("requestKey=a-newer-key"))).toBe(true));
    expect(reclose().matches(":disabled")).toBe(true);
  });
});

describe("Fixed Pump confirmed save finishes once (FP-36)", () => {
  it("Check status finding the save reads the saved shift: the edit is acknowledged, nothing is dirty or stale, and Reclose is free", async () => {
    await loseExpense();
    server.on("GET", /correction-status/, { found: true, version: 8, correctionRound: 1, round: 1, result: { amendments: [{}] } });
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "60.00"));
    await userEvent.click(within(form()).getByRole("button", { name: "Check status" }));
    expect(await screen.findByText("Correction saved")).toBeTruthy();
    await waitFor(() => expect(reclose().matches(":disabled")).toBe(false));
    expect(screen.getByText("0 changes")).toBeTruthy();
    expect(form().querySelector("[data-correction-stale]")).toBeNull();
    expect((within(form()).getByLabelText("Expense Office: Tea") as HTMLInputElement).value).toBe("60.00");
    expect(puts()).toHaveLength(1);
  });

  it("a failed read of the saved shift keeps the hold, offers no save, and Load the saved figures finishes it", async () => {
    await loseExpense();
    server.on("GET", /correction-status/, { found: true, version: 8, correctionRound: 1, round: 1, result: {} });
    server.replace("GET", /\/pump\/shifts\/s1$/, { error: { code: "unavailable", message: "Down" } }, 503);
    await userEvent.click(within(form()).getByRole("button", { name: "Check status" }));
    expect(await screen.findByRole("button", { name: "Load the saved figures" })).toBeTruthy();
    expect(within(form()).getByRole("button", { name: "Save correction" }).matches(":disabled")).toBe(true);
    expect(reclose().matches(":disabled")).toBe(true);
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "60.00"));
    await userEvent.click(screen.getByRole("button", { name: "Load the saved figures" }));
    await waitFor(() => expect(reclose().matches(":disabled")).toBe(false));
    expect(screen.getByText("0 changes")).toBeTruthy();
    expect(puts()).toHaveLength(1);
  });

  it("when the shift is already at v9 (someone saved after the confirmed v8) the form takes v9 without a stale warning", async () => {
    await loseExpense();
    server.on("GET", /correction-status/, { found: true, version: 8, correctionRound: 1, round: 1, result: {} });
    server.replace("GET", /\/pump\/shifts\/s1$/, shiftAt(9, "10", { countedCash: "950.00", cashLines: [{ id: "x1", kind: "expense", amount: "60.00", note: "", expense: "Office: Tea" }] }));
    await userEvent.click(within(form()).getByRole("button", { name: "Check status" }));
    await waitFor(() => expect((within(form()).getByLabelText("Corrected counted cash") as HTMLInputElement).value).toBe("950.00"));
    expect(form().querySelector("[data-correction-stale]")).toBeNull();
    expect(screen.getByText("0 changes")).toBeTruthy();
  });

  it("Send again is not offered while Check status is reading, and a confirmed save is not sent again", async () => {
    await loseExpense();
    let answer: (v: unknown) => void = () => {};
    server.on("GET", /correction-status/, () => new Promise((r) => { answer = r; }));
    await userEvent.click(within(form()).getByRole("button", { name: "Check status" }));
    expect(within(form()).getByRole("button", { name: "Send again" }).matches(":disabled")).toBe(true);
    await userEvent.click(within(form()).getByRole("button", { name: "Send again" }));
    server.replace("GET", /\/pump\/shifts\/s1$/, withExpense(8, "60.00"));
    answer({ found: true, version: 8, correctionRound: 1, round: 1, result: {} });
    expect(await screen.findByText("Correction saved")).toBeTruthy();
    expect(puts()).toHaveLength(1);
  });

  it("a refusal because the shift moved asks for the newer figures before another save is offered", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    server.on("PUT", /\/pump\/shifts\/s1$/, { error: { code: "changed_meanwhile", message: "Saved meanwhile." } }, 409);
    mount();
    await screen.findByText("Correct the posted entries");
    await type("Expense Office: Tea", "60");
    await type("Correction reason", "Tea bill was 60");
    // The refusal's own read still answers v7 (a slow replica): no save is offered until newer figures are in.
    let n = 0;
    server.replace("GET", /\/pump\/shifts\/s1$/, () => { n += 1; return n === 1 ? withExpense(7, "40.00") : withExpense(8, "65.00"); });
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    expect(await screen.findByText(/Reading the newer figures/)).toBeTruthy();
    expect(within(form()).getByRole("button", { name: "Save correction" }).matches(":disabled")).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: "Read them again" }));
    // With the newer figures in, review is offered; still no save without it.
    await waitFor(() => expect(form().querySelector("[data-correction-stale]")).not.toBeNull());
    expect(within(form()).getByRole("button", { name: "Save correction" }).matches(":disabled")).toBe(true);
    expect(puts()).toHaveLength(1);
  });
});

describe("Fixed Pump approve right at the shift's branch (FP-36)", () => {
  const rightsAtB2 = () => {
    const { sdfa } = world();
    return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <Harness m={me([sdfa], "u1")} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW", "EDIT"], "pump.day": ["VIEW"] }, branchPermissions: { b2: { "pump.shift": ["VIEW", "EDIT", "APPROVE"] } } }) }}>
        <PumpShiftView shiftId="s1" /></Harness></QueryClientProvider>);
  };
  it("APPROVE only at another branch: Reclose is blocked and sends nothing", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, withExpense(7, "40.00"));
    rightsAtB2();
    await screen.findByText("Correct the posted entries");
    expect(reclose().matches(":disabled")).toBe(true);
    await userEvent.click(reclose());
    expect(closes()).toHaveLength(0);
  });
  it("APPROVE only at another branch: an open shift's Close and the variance approval send nothing", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, shiftAt(7, "10", { status: "open", state: "Open", correctionRound: 0, corrections: [],
      check: { products: [], summarySales: "1000.00", tendered: "1000.00", expectedCash: "900.00", countedCash: "900.00", problems: ["MS variance waits for approval"] } }));
    rightsAtB2();
    const close = await screen.findByRole("button", { name: "Close shift" });
    expect(close.matches(":disabled")).toBe(true);
    await userEvent.click(close);
    expect(screen.queryByRole("button", { name: /Approve variances/ })).toBeNull();
    expect(server.mutations()).toHaveLength(0);
  });
});

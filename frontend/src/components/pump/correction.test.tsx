/**
 * Fixed Pump Correction Mode rework (Rajan's prompt of 31 Dec 2026), on synthetic data: the rate and
 * quantity engine of the fuel forms, a closed shift reopened for correction with a reason, a shift in
 * correction that recloses, its declared totals and history, and a Particular that waits for its
 * category.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import type { Action } from "@/lib/types";
import { CorrectionHistory, amountOf, litresOf, rateFor } from "./correction";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({ useParams: () => ({ shiftId: "s1" }) }));
const { PumpShiftView } = await import("./pump");

describe("rate types and litres from the amount", () => {
  it("rounds the day rate and works litres and amount out of each other", () => {
    expect(rateFor("day", "90.45", "")).toBe("90.45");
    expect(rateFor("up", "90.45", "")).toBe("91.00");
    expect(rateFor("down", "90.45", "")).toBe("90.00");
    expect(rateFor("up", "90.00", "")).toBe("90.00");
    expect(rateFor("manual", "90.45", "89")).toBe("89");
    expect(amountOf("2.5", "90.45")).toBe("226.13"); // 226.125 half up, as the server rounds
    expect(litresOf("1000", "90.45")).toBe("11.056");
    expect(amountOf("1.0005", "90")).toBe(""); // four decimals of litres are refused
    expect(litresOf("abc", "90")).toBe("");
  });
});

const base = {
  id: "s1", dayId: "d1", branchId: "b1", no: 1, openingCash: "0.00", countedCash: "7115.00", version: 7,
  readings: [{ nozzleId: "n1", nozzle: "N1", tankId: "t1", itemId: "hsd", item: "High speed diesel", opening: "1000", closing: "1100", testing: "0", operator: "Salesman A", rate: "90.00", amount: "9000.00", netSale: "100.000" }],
  bills: [], allocations: [], resolutions: [], tenders: [], cashLines: [], slips: [],
  check: { products: [], summarySales: "0.00", tendered: "0.00", expectedCash: "0.00", countedCash: null, problems: [] as string[] },
  corrections: [{ round: 1, reason: "Customer slip c-2 was 12 L, not 10 L", openedBy: "Synthetic admin", openedAt: "31 Dec 2026 10:00", closedBy: null, closedAt: null,
    before: { grandTotal: "9100.00", invoices: ["INV-1", "INV-2"], receipts: ["RC-1"] }, after: null }],
  declared: [{ field: "nozzle_sale", label: "Nozzle Sale", amount: "9100.00", calculated: "9000.00", difference: "100.00", reason: "Paper sheet", setBy: "Synthetic admin", setAt: "2026-12-31T04:30:00Z" }],
};

// A pending handover to this user (u1), and an accepted ₹100 shortage counted by another manager.
const handovers = [
  { id: "h1", shiftId: "s1", shiftNo: 1, stage: "day", from: "Shift manager", to: "You", toUserId: "u1", amount: "8800", handedAt: "2027-01-01T04:00:00Z", counted: null, acceptedAt: null, difference: null, note: null },
  { id: "h2", shiftId: "s1", shiftNo: 1, stage: "day", from: "Shift manager", to: "Other manager", toUserId: "u2", amount: "3500", handedAt: "2027-01-01T04:00:00Z", counted: "3400", acceptedAt: "2027-01-01T05:00:00Z",
    difference: "-100.00", note: "Short", responsible: "Synthetic salesman", responsibleEmployeeId: null },
];

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
  server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, []);
  server.on("GET", /\/pump\/shifts\/s1\/mop$/, { lines: [], grandTotal: "0.00", nozzleSale: "9000.00", counterSales: "0.00", difference: "0.00", dsmShortage: "0.00", expenses: "0.00" });
  server.on("GET", /\/pump\/days\//, { vouchers: [] });
  server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, { nozzleSale: "9000.00", cashLoading: "0.00", duesReceipt: "0.00", collectionTotal: "9000.00", paymentMade: "0.00", grandTotal: "9000.00", overview: [] });
  server.otherwise({ options: [], mops: [], cards: [], items: [], customers: [], employees: [], accounts: [], staff: [], roles: [] });
});

function show(permissions: Record<string, Action[]>) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["pump"], permissions }) }}>
        <PumpShiftView shiftId="s1" />
      </Harness>
    </QueryClientProvider>,
  );
}

describe("Correction Mode", () => {
  it("reopens a closed shift for correction with a reason", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, { ...base, status: "closed", state: "Reclosed", correctionRound: 1, corrections: [{ ...base.corrections[0], closedBy: "Synthetic admin", closedAt: "31 Dec 2026 10:20", after: { grandTotal: "8920.00", invoices: ["INV-3"], receipts: [] } }] });
    server.on("POST", /\/pump\/shifts\/s1\/reopen$/, { ...base, status: "correction" });
    vi.spyOn(window, "prompt").mockReturnValue("Driver credit was 12 L");
    show({ "pump.shift": ["VIEW", "EDIT", "APPROVE"], "pump.day": ["VIEW", "APPROVE"] });
    await userEvent.click(await screen.findByRole("button", { name: "Reopen for correction" }));
    await waitFor(() => expect(server.mutations().find((c) => c.path.endsWith("/reopen"))?.body).toEqual({ reason: "Driver credit was 12 L" }));
    expect(screen.getAllByText("Reclosed").length).toBeGreaterThan(0);
    expect(screen.getByText("Customer slip c-2 was 12 L, not 10 L")).toBeTruthy();
  });

  it("keeps a shift's posted entries in correction, shows why and its declared totals, and recloses it", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, { ...base, status: "correction", state: "Correction", correctionRound: 1 });
    server.replace("GET", /\/pump\/shifts\/s1\/reconciliation$/, { nozzleSale: "9000.00", cashLoading: "0.00", duesReceipt: "0.00", collectionTotal: "9000.00", paymentMade: "0.00", grandTotal: "9000.00",
      overview: [], problems: [], canClose: true, state: "Correction", correctionRound: 1 });
    server.on("POST", /\/pump\/shifts\/s1\/close$/, { ...base, status: "closed" });
    show({ "pump.shift": ["VIEW", "EDIT", "APPROVE"] });
    const reclose = await screen.findAllByRole("button", { name: "Reclose shift" });
    // Posted entries stay as posted until Common can amend a posted voucher (C-AMEND-1).
    expect((screen.getByLabelText("Closing N1") as HTMLInputElement).disabled).toBe(true);
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    expect(screen.getByText("Posted entries stay as posted")).toBeTruthy();
    expect((screen.getByLabelText("Declared Nozzle Sale") as HTMLInputElement).value).toBe("9100.00");
    expect(screen.getByText("In correction")).toBeTruthy();
    await userEvent.click(reclose[0]);
    await waitFor(() => expect(server.mutations().some((c) => c.path.endsWith("/close"))).toBe(true));
    // The close names the version the screen read, so a close against totals saved since is refused.
    expect(server.mutations().find((c) => c.path.endsWith("/close"))?.body).toEqual({ version: 7 });
  });

  it("shows a shift reopened under an earlier version as recovery required, with no reclose or reopen", async () => {
    server.on("GET", /\/me$/, me([world().sdfa]));
    server.on("GET", /\/pump\/shifts\/s1$/, { ...base, status: "recovery", state: "Recovery required", correctionRound: 1, dayStatus: "open", handovers,
      recovery: { cause: "legacy_reversed", since: "2027-01-01T04:00:00Z", message: "It was reopened under an earlier version, which cancelled its posted invoices and receipts." } });
    server.replace("GET", /\/pump\/shifts\/s1\/reconciliation$/, { nozzleSale: "9000.00", cashLoading: "0.00", duesReceipt: "0.00", collectionTotal: "9000.00", paymentMade: "0.00", grandTotal: "9000.00",
      overview: [], problems: [], canClose: false, state: "Recovery required", correctionRound: 1 });
    show({ "pump.shift": ["VIEW", "EDIT", "APPROVE"], "pump.day": ["VIEW", "APPROVE"] });
    expect(await screen.findByText(/cancelled its posted invoices and receipts/)).toBeTruthy();
    expect(screen.getAllByText("Recovery required").length).toBeGreaterThan(1); // the state and the notice
    expect(screen.getByText(/cancelled its posted invoices and receipts/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Reclose shift" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Close shift" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Reopen for correction" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    // No cash handover action on a shift needing recovery.
    for (const name of ["Hand over", "Accept as day manager", "Resolve difference", "Name employee", "Take cash"]) expect(screen.queryByRole("button", { name })).toBeNull();
  });

  it("offers the day manager Accept and another manager Resolve only, on a closed shift of an open day", async () => {
    server.on("GET", /\/me$/, me([world().sdfa]));
    server.on("GET", /\/pump\/shifts\/s1$/, { ...base, status: "closed", state: "Closed", dayStatus: "open", handovers });
    show({ "pump.shift": ["VIEW", "EDIT", "APPROVE"], "pump.day": ["VIEW", "APPROVE"] });
    // The pending handover is to this user (u1): Accept. The accepted shortage was counted by u2 and
    // has no employee: this user may name the employee and resolve it.
    expect(await screen.findByRole("button", { name: "Accept as day manager" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Resolve difference" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Name employee" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Take cash" })).toBeNull();
    // The acceptance form: a count equal in paise (8800.00 against 8800) asks for no reason or employee.
    await userEvent.click(screen.getByRole("button", { name: "Accept as day manager" }));
    await userEvent.type(screen.getByLabelText("You counted (₹)", { selector: "#ho-acnt" }), "8800.00");
    expect(screen.queryByLabelText("Employee who answers for it")).toBeNull();
    await userEvent.clear(screen.getByLabelText("You counted (₹)", { selector: "#ho-acnt" }));
    await userEvent.type(screen.getByLabelText("You counted (₹)", { selector: "#ho-acnt" }), "8700");
    expect(screen.getByLabelText("Employee who answers for it")).toBeTruthy();
  });

  it("keeps a credit slip's Particular off until its category is chosen", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, { ...base, status: "open", state: "Open", corrections: [], declared: [] });
    server.on("GET", /\/pump\/people\?branch=b1&category=driver/, { options: [{ id: "e9", name: "DRV01 Synthetic driver" }] });
    show({ "pump.shift": ["VIEW", "EDIT", "APPROVE"] });
    await screen.findByLabelText("Closing N1");
    await userEvent.click(screen.getAllByRole("button", { name: "Add line" })[0]);
    const cat = screen.getByLabelText("Credit category") as HTMLSelectElement;
    await userEvent.selectOptions(cat, "");
    expect((screen.getByLabelText("Credit particular") as HTMLSelectElement).disabled).toBe(true);
    await userEvent.selectOptions(cat, "driver");
    expect((screen.getByLabelText("Credit particular") as HTMLSelectElement).disabled).toBe(false);
    expect(await screen.findByRole("option", { name: "DRV01 Synthetic driver" })).toBeTruthy();
  });
});

describe("Correction history", () => {
  it("shows kept vouchers as kept, legacy cancellations and unproven rounds apart, and each round's changes row by row", async () => {
    const rounds = [
      { round: 1, reason: "Old cancel-and-repost round", openedBy: "A", openedAt: "30 Dec 2026 10:00", closedBy: "A", closedAt: "30 Dec 2026 11:00",
        before: { grandTotal: "9000.00", cancelled: { invoices: ["INV-1"], receipts: ["RC-1"], journals: 1 } }, after: { grandTotal: "9100.00", invoices: ["INV-2"], receipts: ["RC-2"] } },
      { round: 2, reason: "Supervisor name", openedBy: "B", openedAt: "31 Dec 2026 10:00", closedBy: "B", closedAt: "31 Dec 2026 10:30",
        before: { grandTotal: "9100.00", vouchersKept: true, invoices: ["INV-2"], receipts: ["RC-2"], journals: ["JV-9"] },
        after: { grandTotal: "9100.00", invoices: ["INV-2"], receipts: ["RC-2"], changes: [
          { section: "header", line: 1, action: "changed", fields: { supervisor: ["Old sup", "New sup"] } },
          { section: "declared", line: 1, action: "added", row: { field: "nozzle_sale", amount: "9100.00", reason: "Paper sheet" } },
          { section: "handovers", line: 2, action: "deleted", row: { stage: "day", amount: "8800.00" } },
        ] } },
      { round: 3, reason: "No record", openedBy: "C", openedAt: "1 Jan 2027 09:00", closedBy: null, closedAt: null, before: { grandTotal: "9100.00" }, after: null },
    ];
    render(<CorrectionHistory rounds={rounds} />);
    const kept = document.querySelector('[data-round="2"] [data-vouchers="kept"]')!;
    expect(kept.textContent).toContain("Kept as posted: invoices INV-2; receipts RC-2; journals JV-9");
    expect(kept.textContent).not.toMatch(/cancel/i);
    expect(document.querySelector('[data-round="1"] [data-vouchers="legacy"]')!.textContent).toContain("Cancelled by the earlier version: invoices INV-1");
    expect(document.querySelector('[data-round="3"] [data-vouchers="unproven"]')).not.toBeNull();
    const changes = document.querySelector("[data-changes]")!;
    expect(changes.querySelector('[data-section="header"]')!.textContent).toContain("supervisor Old sup → New sup");
    expect(changes.querySelector('[data-section="declared"]')!.textContent).toContain("Line 1 added: field nozzle_sale; amount 9100.00; reason Paper sheet");
    expect(changes.querySelector('[data-section="handovers"]')!.textContent).toContain("Line 2 deleted");
    // A round recorded by an earlier version, and an open round, say so instead of failing.
    expect(screen.getByText("This round was recorded by an earlier version, without row-by-row changes.")).toBeTruthy();
    expect(screen.getByText("In correction: the changes show once the shift closes again.")).toBeTruthy();
  });
});

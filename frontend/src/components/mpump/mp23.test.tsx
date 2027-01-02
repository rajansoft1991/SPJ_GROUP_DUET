/**
 * MP-23 on synthetic data: a delivery correction belongs to one company, operator, branch, shift,
 * correction round, tanker and line. Another operator's kept correction neither holds this operator's
 * close nor shows, and starting one never replaces it. Open returns to the right tanker, the Net Sale
 * Qty tab and the row. A correction that cannot be reached (an earlier round, a line gone, the edit
 * right withdrawn, no answer) is settled by its key with the view right. Tanker edits, close controls
 * and the correction use the rights at the shift's branch.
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
const { resetMpCancelHolds, setCorrection, readCorrections, correctionKey } = await import("./shared");

const unit = (id: string, code: string) => ({ unitId: id, code, name: `Tanker ${code}`, kind: "tanker", vehicle: null, itemId: "hsd", item: "HSD", opening: "1000.000", closing: "1100.000",
  dispensed: "100.000", pumpTest: "0.000", transfer: "0.000", netSales: "100.000", delivered: "100.000", shortage: "0.000", excess: "0.000", difference: "0.000", amount: "10000.00",
  billedQty: "100.000", billedAmount: "10000.00", differenceAmount: "0.00", driverId: "dr1", driver: "Synthetic driver", lines: 1, transferIn: "0.000", book: "2000.000" });
const shiftAt = (version: number, round: number, o: Record<string, unknown> = {}) => ({ id: "s1", ref: "R/S1", dayId: "d1", branchId: "b1", no: 1, status: "correction", correctionRound: round, state: "Correction", version, eodNo: 7,
  day: "2026-12-31", manager: "Synthetic day manager", dayStart: "2026-12-31T00:30:01Z", dayEnd: "2027-01-01T00:29:59Z", supervisorId: "e2", supervisor: "Synthetic supervisor",
  startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", rates: [{ itemId: "hsd", item: "HSD", rate: "100.00" }], tankers: [unit("u1", "TA"), unit("u2", "TB")],
  totals: { pumpTest: "0.000", transfer: "0.000", sale: "200.000", nozzleSaleAmount: "20000.00", billedAmount: "20000.00" },
  correctionSave: { supported: true, reason: "Rates, billed amounts and money are corrected in place." }, ...o });
const delivery = (id: string, u: string, vehicle: string) => ({ id, kind: "delivery", status: "active", unit: u, particular: "Synthetic site", vehicleNo: vehicle, item: "HSD", rateType: "day", rate: "100.00",
  opening: "1000.000", closing: "1100.000", qty: "100.000", amount: "10000.00", billedQty: "100.000", billedRate: "100.00", billedRateType: "day", billedAmount: "10000.00", differenceAmount: "0.00" });
const voucher = (u: string, code: string, lines: unknown[], version: number, round: number) => ({ tanker: unit(u, code), lines, available: "2000.000", categories: {},
  shift: { ref: "R", eodNo: 7, day: "2026-12-31", startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", status: "correction", version, correctionRound: round, rates: [] } });

let server: ReturnType<typeof installServer>;
const company = () => world().sdfa.id;
beforeEach(() => {
  resetMpCancelHolds();
  server = installServer();
  server.on("GET", /\/mpump\/people/, { options: [{ id: "dr1", name: "Synthetic driver" }] });
  server.on("GET", /\/mpump\/shifts\/s1\/reconciliation$/, () => ({ blockers: [], missing: [], unaccounted: "0.00", money: {}, totals: {}, postings: [], corrections: [], version: 6 }));
  server.on("GET", /\/mpump\/money-masters/, { mops: [], expenseItems: [], fleetCards: [], mopKinds: {}, mopSources: {}, accounts: [], postingAccounts: {}, postingLabels: [] });
  server.on("GET", /\/mpump\/shifts\/s1\/entries$/, { entries: [], totals: {}, money: {}, deliveries: [], kinds: {}, categories: {}, categoriesFor: {} });
  server.otherwise({ options: [], units: [] });
});
type Right = "VIEW" | "CREATE" | "EDIT" | "APPROVE";
function show(user = "u1", rights: Right[] = ["VIEW", "CREATE", "EDIT", "APPROVE"], byBranch?: Record<string, Record<string, Right[]>>) {
  const { sdfa } = world();
  return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
    <Harness m={me([sdfa], user)} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
      extra={{ perms: perms(sdfa, { modules: ["mpump"], permissions: { "mpump.shift": rights }, ...(byBranch ? { branchPermissions: byBranch, scopedBranchPermissions: byBranch } : {}) }) }}>
      <MpShiftView shiftId="s1" /></Harness></QueryClientProvider>);
}
const kept = (o: { actor: string; round: number; unitId: string; lineId: string; state: "editing" | "unknown"; version?: number; sent?: boolean }) => {
  const k = correctionKey({ shiftId: "s1", unitId: o.unitId, tab: "delivery", lineId: o.lineId, company: company(), actor: o.actor, round: o.round });
  setCorrection(k, { label: `Delivery rate correction, ${o.unitId === "u1" ? "TA" : "TB"}`, actor: o.actor, state: o.state, version: o.version ?? 6, round: o.round,
    line: { rateType: "day", rate: "", billedRateType: "day", billedRate: "", billedQty: "100.000" }, f: { rateType: "manual", rate: "105", billedRateType: "day", billedRate: "", reason: "Rate was wrong" },
    ...(o.sent || o.state === "unknown" ? { sent: { requestKey: `key-${o.actor}-${o.lineId}`, version: o.version ?? 6, round: o.round } } : {}),
    company: company(), branch: "b1", unitId: o.unitId, tab: "delivery", lineId: o.lineId });
  return k;
};
const closeBlocked = () => document.querySelector("[data-close-blocked]")?.textContent ?? "";

describe("Moving Pump held delivery corrections, scoped and reachable (MP-23)", () => {
  it("another operator's unknown round-2 correction neither holds nor shows for a second operator in round 3, and starting one keeps it", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, shiftAt(6, 3));
    server.on("GET", /\/mpump\/shifts\/s1\/units\/u1$/, voucher("u1", "TA", [delivery("l1", "TA", "XX01ZZ0001")], 6, 3));
    const theirs = kept({ actor: "u9", round: 2, unitId: "u1", lineId: "l1", state: "unknown" });
    const u = userEvent.setup();
    show("u2");
    await screen.findByText("Corrected in place");
    expect(closeBlocked()).not.toMatch(/correction/);
    expect(document.querySelector("[data-correction-recovery]")).toBeNull();
    await u.click(screen.getAllByRole("button", { name: "Transfer" })[0]);
    await u.click(await screen.findByRole("tab", { name: "Net Sale Qty" }));
    await u.click(await screen.findByRole("button", { name: "Correct rate" }));
    expect(Object.keys(readCorrections())).toHaveLength(2);
    expect(readCorrections()[theirs].state).toBe("unknown");
    expect(readCorrections()[theirs].actor).toBe("u9");
  });

  it("with two tankers and a pending line on each, Open goes to that tanker, the Net Sale Qty tab and the row", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, shiftAt(6, 1));
    server.on("GET", /\/mpump\/shifts\/s1\/units\/u1$/, voucher("u1", "TA", [delivery("l1", "TA", "XX01ZZ0001")], 6, 1));
    server.on("GET", /\/mpump\/shifts\/s1\/units\/u2$/, voucher("u2", "TB", [delivery("l0", "TB", "XX01ZZ0000"), delivery("l2", "TB", "XX01ZZ0002")], 6, 1));
    kept({ actor: "u1", round: 1, unitId: "u1", lineId: "l1", state: "editing" });
    kept({ actor: "u1", round: 1, unitId: "u2", lineId: "l2", state: "editing" });
    const u = userEvent.setup();
    show("u1");
    await screen.findByText("Corrected in place");
    await waitFor(() => expect(closeBlocked()).toMatch(/Delivery rate correction, TA/));
    await u.click(await screen.findByRole("button", { name: "Open Delivery rate correction, TB" }));
    const v = await screen.findByText(/Transfer:/);
    expect(v.closest("[data-tanker-voucher]")!.getAttribute("data-tanker-voucher")).toBe("u2");
    expect(screen.getByRole("tab", { name: "Net Sale Qty" }).getAttribute("aria-selected")).toBe("true");
    const row = await waitFor(() => { const r = document.querySelector("[data-line-id='l2']"); if (!r) throw new Error("row"); return r as HTMLElement; });
    expect(row.hasAttribute("data-focus")).toBe(true);
    expect(within(row).getByLabelText("Correction reason")).toBeTruthy();
    expect(document.querySelector("[data-line-id='l0']")!.hasAttribute("data-focus")).toBe(false);
  });

  it("an earlier round's unanswered correction is settled by its key: not saved once the round moved, and the close is free", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, shiftAt(8, 2));
    server.on("GET", /\/mpump\/lines\/l1\/correction-status/, { found: false, version: 8, round: 2, lineActive: true });
    kept({ actor: "u1", round: 1, unitId: "u1", lineId: "l1", state: "unknown" });
    const u = userEvent.setup();
    show("u1");
    const rec = await screen.findByText("Delivery corrections to settle");
    await waitFor(() => expect(closeBlocked()).toMatch(/correction not confirmed/));
    await u.click(within(rec.closest("[data-correction-recovery]") as HTMLElement).getByRole("button", { name: "Check status" }));
    const call = server.calls.find((c) => /correction-status/.test(c.path))!;
    expect(call.path).toContain("requestKey=key-u1-l1");
    expect(await screen.findByText(/It was not saved/)).toBeTruthy();
    expect(Object.keys(readCorrections())).toHaveLength(0);
    await waitFor(() => expect(closeBlocked()).not.toMatch(/correction/));
  });

  it("with the edit right withdrawn, the hold is settled by the status read: saved", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, shiftAt(7, 1));
    server.on("GET", /\/mpump\/lines\/l1\/correction-status/, { found: true, savedRound: 1, version: 7, round: 1, lineActive: true });
    kept({ actor: "u1", round: 1, unitId: "u1", lineId: "l1", state: "editing", sent: true });
    const u = userEvent.setup();
    show("u1", ["VIEW", "APPROVE"]);
    await u.click(await screen.findByRole("button", { name: "Check status" }));
    expect(await screen.findByText(/It was saved, in correction round 1/)).toBeTruthy();
    expect(Object.keys(readCorrections())).toHaveLength(0);
  });

  it("a line no longer active settles an unanswered correction as not saved; one never sent is discarded", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, shiftAt(6, 2));
    server.on("GET", /\/mpump\/lines\/l1\/correction-status/, { found: false, version: 6, round: 2, lineActive: false });
    kept({ actor: "u1", round: 2, unitId: "u1", lineId: "l1", state: "unknown" });
    kept({ actor: "u1", round: 1, unitId: "u2", lineId: "l2", state: "editing" });
    const u = userEvent.setup();
    show("u1");
    const rec = (await screen.findByText("Delivery corrections to settle")).closest("[data-correction-recovery]") as HTMLElement;
    await u.click(within(rec).getByRole("button", { name: "Discard" }));
    await u.click(within(rec).getByRole("button", { name: "Check status" }));
    expect(await screen.findByText(/It was not saved/)).toBeTruthy();
    expect(screen.getByText(/Nothing of it was sent/)).toBeTruthy();
    expect(Object.keys(readCorrections())).toHaveLength(0);
    expect(server.mutations()).toHaveLength(0);
  });

  it("with rights only at another branch: no tanker edit, no correction, no reclose, nothing sent", async () => {
    server.on("GET", /\/mpump\/shifts\/s1$/, shiftAt(6, 1));
    server.on("GET", /\/mpump\/shifts\/s1\/units\/u1$/, voucher("u1", "TA", [delivery("l1", "TA", "XX01ZZ0001")], 6, 1));
    const u = userEvent.setup();
    show("u1", ["VIEW"], { b2: { "mpump.shift": ["VIEW", "CREATE", "EDIT", "APPROVE"] } });
    await screen.findByText("Corrected in place");
    expect(screen.getByLabelText("Closing TA").matches(":disabled")).toBe(true);
    expect(screen.queryByRole("button", { name: /Reclose shift/ })).toBeNull();
    await u.click(screen.getAllByRole("button", { name: "Transfer" })[0]);
    await u.click(await screen.findByRole("tab", { name: "Net Sale Qty" }));
    await screen.findByText("XX01ZZ0001");
    expect(screen.queryByRole("button", { name: "Correct rate" })).toBeNull();
    expect(server.mutations()).toHaveLength(0);
  });
});

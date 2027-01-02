/**
 * FP-22 and FP-23 on the Fixed Pump shift screen, synthetic data only. A close with no clear answer is
 * settled only by reading this shift: closed is what the read shows, never a newer version or
 * another state; a failed read keeps the outcome unknown, both close buttons and Save held, with
 * Check status; a refusal (409) is explained and the form kept. A cash handover sends once; its
 * late answer clears only what was sent, keeps what was typed meanwhile, and a failed send keeps all.
 */
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({ useParams: () => ({ shiftId: "s1" }) }));
const { PumpShiftView } = await import("./pump");
const { toast } = await import("sonner");

const header = { ref: "R1/S1", dayRef: "R1", eodNo: 1, day: "2027-01-01", manager: "Synthetic day manager", dayStart: "2027-01-01T00:30:00Z", dayEnd: "2027-01-02T00:30:00Z",
  sequence: 1, shiftsPlanned: 1, supervisorId: "e1", supervisor: "Synthetic supervisor", startAt: "2027-01-01T00:30:00Z", endAt: null, rates: [] };
const reading = (closing: string) => ({ nozzleId: "n1", nozzle: "N1", tankId: "t1", itemId: "hsd", item: "High speed diesel", opening: "1000", closing, testing: "0", operator: "Salesman A" });
const shiftAt = (version: number, closing = "1090") => ({
  id: "s1", dayId: "d1", branchId: "b1", no: 1, status: "open", openingCash: "0.00", countedCash: "8100", version, header,
  readings: [reading(closing)], bills: [], allocations: [{ tankId: "t1", litres: "90" }], cashLines: [],
  resolutions: [{ itemId: "hsd", kind: "summary_sale", litres: "90", rate: "90.00", amount: "8100.00", reason: "Walk-in sales", invoiceId: null, invoiceNo: null }],
  tenders: [{ mode: "cash", amount: "8100.00", reference: null, receiptNo: null }], declared: [],
  check: { products: [], summarySales: "8100.00", tendered: "8100.00", expectedCash: "8100.00", countedCash: "8100", problems: [] as string[] },
});
const recon = (version: number) => ({ nozzleSale: "8100.00", cashLoading: "0.00", duesReceipt: "0.00", collectionTotal: "8100.00", paymentMade: "0.00", grandTotal: "8100.00",
  overview: [], problems: [], canClose: true, version, status: "open", recovery: null });

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  vi.clearAllMocks();
  server = installServer();
  server.on("GET", /\/pump\/staff/, { staff: [{ id: "e1", code: "SV01", name: "Synthetic supervisor" }, { id: "e2", code: "SV02", name: "Supervisor two" }] });
  server.on("GET", /\/pump\/shifts\/s1\/cash-options$/, { employees: [], customers: [], accounts: [] });
  server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, []);
  server.on("GET", /\/pump\/shifts\/s1\/mop$/, { lines: [], grandTotal: "8100.00", nozzleSale: "8100.00", counterSales: "0.00", difference: "0.00", dsmShortage: "0.00", expenses: "0.00" });
  server.on("GET", /\/pump\/days\//, { vouchers: [] });
  server.otherwise({ mops: [], tanks: [], items: [], lines: [], rows: [], nozzles: [], rates: [], days: [] });
});

function mount(client: QueryClient, grants: ReturnType<typeof perms>["permissions"] = { "pump.shift": ["VIEW", "EDIT", "APPROVE"] }) {
  const { sdfa } = world();
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: grants }) }}>
        <PumpShiftView shiftId="s1" />
      </Harness>
    </QueryClientProvider>,
  );
}
const client = () => new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
const closes = () => server.calls.filter((c) => c.method === "POST" && /\/close$/.test(c.path));
const closeButtons = () => screen.getAllByRole("button", { name: /^(Close|Reclose) shift$/ }) as HTMLButtonElement[];
const closing = () => within((screen.getByText("N1").closest("[data-nozzle]") as HTMLElement)).getByLabelText("Closing N1") as HTMLInputElement;

async function typeClosing(v: string) {
  await userEvent.clear(closing());
  await userEvent.type(closing(), v);
}



const shiftGets = () => server.calls.filter((c) => c.method === "GET" && /\/pump\/shifts\/s1$/.test(c.path));
const note = () => document.querySelector("[data-close-note]")?.textContent ?? "";

describe("Fixed Pump close with an unclear answer (FP-22)", () => {
  it("reads a committed close whose reply was lost as closed, and sends no second close", async () => {
    let closed = false;
    server.on("GET", /\/pump\/shifts\/s1$/, () => (closed ? { ...shiftAt(3), status: "closed" } : shiftAt(2)));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => ({ ...recon(closed ? 3 : 2), status: closed ? "closed" : "open" }));
    server.on("POST", /\/pump\/shifts\/s1\/close$/, () => { closed = true; throw new TypeError("Failed to fetch"); });
    mount(client());
    await screen.findByText("N1");
    await userEvent.click(closeButtons()[0]);
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalledWith("Shift 1 was closed; nothing more to do."), { timeout: 4000 });
    expect(closes()).toHaveLength(1);
  });

  it("explains a refused close (409) and keeps the form", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, () => shiftAt(2));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    server.on("POST", /\/pump\/shifts\/s1\/close$/, { error: { code: "changed_meanwhile", message: "Someone else saved this shift." } }, 409);
    mount(client());
    await screen.findByText("N1");
    await userEvent.click(closeButtons()[0]);
    await waitFor(() => expect(note()).toContain("someone saved this shift after you opened it"));
    expect(closes()).toHaveLength(1);
    expect(closing().value).toBe("1090");
  });

  it("keeps the outcome unknown when the read fails: both close buttons and Save held, Check status settles it", async () => {
    let readFails = false;
    server.on("GET", /\/pump\/shifts\/s1$/, () => { if (readFails) throw new TypeError("Failed to fetch"); return shiftAt(2); });
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    server.on("POST", /\/pump\/shifts\/s1\/close$/, () => { readFails = true; return { error: { code: "internal", message: "Something went wrong." } }; }, 502);
    mount(client());
    await screen.findByText("N1");
    await userEvent.click(closeButtons()[0]);
    const check = await screen.findByRole("button", { name: "Check status" }, { timeout: 4000 });
    expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("Close status unknown");
    for (const b of closeButtons()) { expect(b.disabled).toBe(true); fireEvent.click(b); }
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
    expect(closes()).toHaveLength(1);
    // Switching away and back (the shift loads again) keeps it unknown until it is checked.
    cleanup();
    readFails = false;
    mount(client());
    expect(await screen.findByRole("button", { name: "Check status" }, { timeout: 4000 })).toBeTruthy();
    for (const b of closeButtons()) expect(b.disabled).toBe(true);
    // The shift reads as still open: the unknown state ends and Close is offered again.
    await userEvent.click(screen.getByRole("button", { name: "Check status" }));
    await waitFor(() => expect(note()).toContain("was not closed; it is still open"), { timeout: 4000 });
    await waitFor(() => expect(closeButtons()[0].disabled).toBe(false));
    expect(closes()).toHaveLength(1);
    void check;
  });

  it("holds everything while the read is delayed, then reports what it shows", async () => {
    let release: () => void = () => {};
    let held = false;
    server.on("GET", /\/pump\/shifts\/s1$/, () => (held ? new Promise((r) => { release = () => r({ ...shiftAt(3), status: "closed" }); }) : shiftAt(2)));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    server.on("POST", /\/pump\/shifts\/s1\/close$/, () => { held = true; throw new TypeError("Failed to fetch"); });
    mount(client());
    await screen.findByText("N1");
    await userEvent.click(closeButtons()[0]);
    await waitFor(() => expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("Checking whether the last close went through"));
    for (const b of closeButtons()) expect(b.disabled).toBe(true);
    act(() => release());
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalledWith("Shift 1 was closed; nothing more to do."), { timeout: 4000 });
    expect(closes()).toHaveLength(1);
  });

  it("never reads a newer correction state as closed", async () => {
    let after = false;
    server.on("GET", /\/pump\/shifts\/s1$/, () => (after ? { ...shiftAt(3), status: "correction" } : shiftAt(2)));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => ({ ...recon(after ? 3 : 2), status: after ? "correction" : "open" }));
    server.on("POST", /\/pump\/shifts\/s1\/close$/, () => { after = true; throw new TypeError("Failed to fetch"); });
    mount(client());
    await screen.findByText("N1");
    await userEvent.click(closeButtons()[0]);
    await waitFor(() => expect(note()).toContain("is in correction now"), { timeout: 4000 });
    expect(vi.mocked(toast.success)).not.toHaveBeenCalledWith("Shift 1 was closed; nothing more to do.");
    expect(closes()).toHaveLength(1);
  });

  it("reports the recovery guard the read shows", async () => {
    let after = false;
    server.on("GET", /\/pump\/shifts\/s1$/, () => (after ? { ...shiftAt(2), recovery: { cause: "inconsistent", message: "Its postings do not stand.", reasons: [] } } : shiftAt(2)));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    server.on("POST", /\/pump\/shifts\/s1\/close$/, () => { after = true; throw new TypeError("Failed to fetch"); });
    mount(client());
    await screen.findByText("N1");
    await userEvent.click(closeButtons()[0]);
    await waitFor(() => expect(note()).toContain("needs recovery. Its postings do not stand."), { timeout: 4000 });
    expect(closes()).toHaveLength(1);
    expect(shiftGets().length).toBeGreaterThan(1);
  });
});

describe("Fixed Pump cash handover while its request is on its way (FP-23)", () => {
  async function fill() {
    await userEvent.selectOptions(screen.getByLabelText("Salesman", { selector: "#ho-sm" }), "Salesman A");
    await userEvent.type(screen.getByLabelText("Handed over (₹)"), "500");
    await userEvent.type(screen.getByLabelText("You counted (₹)"), "500");
  }
  const handovers = () => server.calls.filter((c) => c.method === "POST" && c.path.endsWith("/cash-handovers"));

  it("sends once on a double click and keeps what was typed while it was on its way", async () => {
    let answer: () => void = () => {};
    server.on("GET", /\/pump\/shifts\/s1$/, () => shiftAt(2));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    server.on("POST", /\/pump\/shifts\/s1\/cash-handovers$/, () => new Promise((r) => { answer = () => r({ id: "h1" }); }));
    mount(client());
    await screen.findByText("N1");
    await fill();
    const take = screen.getByRole("button", { name: "Take cash" });
    act(() => { fireEvent.click(take); fireEvent.click(take); });
    await waitFor(() => expect(handovers()).toHaveLength(1));
    // While it is on its way, the user types a note for the next handover.
    await userEvent.type(screen.getByLabelText("Why they differ"), "Next one");
    act(() => answer());
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalledWith("Handover recorded."));
    expect((screen.getByLabelText("Why they differ") as HTMLInputElement).value).toBe("Next one");
    expect((screen.getByLabelText("Handed over (₹)") as HTMLInputElement).value).toBe("");
    expect(handovers()).toHaveLength(1);
  });

  it("keeps the whole form when the send fails", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, () => shiftAt(2));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    server.on("POST", /\/pump\/shifts\/s1\/cash-handovers$/, { error: { code: "internal", message: "Something went wrong." } }, 500);
    mount(client());
    await screen.findByText("N1");
    await fill();
    await userEvent.click(screen.getByRole("button", { name: "Take cash" }));
    await waitFor(() => expect(vi.mocked(toast.error)).toHaveBeenCalled());
    expect((screen.getByLabelText("Handed over (₹)") as HTMLInputElement).value).toBe("500");
    for (const b of closeButtons()) expect(b.disabled).toBe(true);
  });
});

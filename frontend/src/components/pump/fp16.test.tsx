/**
 * FP-16 on the Fixed Pump shift screen, synthetic data only: nothing typed while the main Save is
 * still running may be lost silently. The main form, Shift Details and Shift totals are locked
 * while the main PUT runs; after it answers, the form starts from the version the server answered
 * and never from an older refetch that lands later. A refused or failed save unlocks with every
 * value kept. Closing stays blocked throughout.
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
vi.mock("next/navigation", () => ({ useParams: () => ({ shiftId: "s1" }) }));
const { PumpShiftView } = await import("./pump");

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
  server = installServer();
  server.on("GET", /\/pump\/staff/, { staff: [{ id: "e1", code: "SV01", name: "Synthetic supervisor" }, { id: "e2", code: "SV02", name: "Supervisor two" }] });
  server.on("GET", /\/pump\/shifts\/s1\/cash-options$/, { employees: [], customers: [], accounts: [] });
  server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, []);
  server.on("GET", /\/pump\/shifts\/s1\/mop$/, { lines: [], grandTotal: "8100.00", nozzleSale: "8100.00", counterSales: "0.00", difference: "0.00", dsmShortage: "0.00", expenses: "0.00" });
  server.otherwise({ mops: [], tanks: [], items: [], lines: [], rows: [], nozzles: [], rates: [], days: [] });
});

function mount(client: QueryClient) {
  const { sdfa } = world();
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW", "EDIT", "APPROVE"] } }) }}>
        <PumpShiftView shiftId="s1" />
      </Harness>
    </QueryClientProvider>,
  );
}
const client = () => new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
const closes = () => server.calls.filter((c) => c.method === "POST" && /\/close$/.test(c.path));
const closeButtons = () => screen.getAllByRole("button", { name: "Close shift" }) as HTMLButtonElement[];
const closing = () => within((screen.getByText("N1").closest("[data-nozzle]") as HTMLElement)).getByLabelText("Closing N1") as HTMLInputElement;
const mainPuts = () => server.mutations().filter((m) => m.method === "PUT" && m.path.endsWith("/shifts/s1"));

async function typeClosing(v: string) {
  await userEvent.clear(closing());
  await userEvent.type(closing(), v);
}

describe("Fixed Pump main Save in flight (FP-16)", () => {
  it("never drops a nozzle or child edit typed before the main Save answers", async () => {
    let version = 2;
    let saved = "1090";
    let release: () => void = () => {};
    server.on("GET", /\/pump\/shifts\/s1$/, () => shiftAt(version, saved));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(version));
    server.on("PUT", /\/pump\/shifts\/s1$/, (c: { body: { readings: { closing: string }[] } }) => new Promise((r) => {
      release = () => { version += 1; saved = c.body.readings[0].closing; r(shiftAt(version, saved)); };
    }));
    mount(client());
    await screen.findByText("N1");
    await typeClosing("1100");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(mainPuts()).toHaveLength(1));
    expect(mainPuts()[0].body).toMatchObject({ version: 2, readings: [{ closing: "1100" }] });
    // Before the reply: a later nozzle entry and a Shift Details change.
    await userEvent.type(closing(), "5");
    const sup = screen.getByLabelText("Shift Supervisor Incharge") as HTMLSelectElement;
    if (!sup.matches(":disabled")) await userEvent.selectOptions(sup, "e2");
    const lockedNozzle = closing().matches(":disabled");
    const lockedChild = sup.matches(":disabled");
    for (const b of closeButtons()) await userEvent.click(b);
    release();
    await waitFor(() => expect(mainPuts()).toHaveLength(1));
    await waitFor(() => expect(closing().matches(":disabled")).toBe(false));
    await waitFor(() => expect(closing().value === "11005" || closeButtons().every((b) => !b.disabled)).toBe(true));
    // Either the later entry was refused while saving (locked), or it is still here and unsaved.
    if (closing().value === "11005") {
      expect(closeButtons().every((b) => b.disabled)).toBe(true);
    } else {
      expect(lockedNozzle).toBe(true);
      expect(lockedChild).toBe(true);
      expect(closing().value).toBe("1100");
      expect((screen.getByLabelText("Shift Supervisor Incharge") as HTMLSelectElement).value).toBe("e1");
    }
    expect(closes()).toHaveLength(0);
    // The next edit saves against the version the server answered.
    await typeClosing("1105");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(mainPuts()).toHaveLength(2));
    expect(mainPuts()[1].body).toMatchObject({ version: 3, readings: [{ closing: "1105" }] });
    release();
  });

  it("does not go back to an older version when a refetch started before the save lands after it", async () => {
    let release: () => void = () => {};
    let lateGet: (() => void) | null = null;
    let gets = 0;
    server.on("GET", /\/pump\/shifts\/s1$/, () => {
      gets += 1;
      if (gets === 2) return new Promise((r) => { lateGet = () => r(shiftAt(2, "1090")); });
      return shiftAt(gets === 1 ? 2 : 3, gets === 1 ? "1090" : "1100");
    });
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(3));
    server.on("PUT", /\/pump\/shifts\/s1$/, () => new Promise((r) => { release = () => r(shiftAt(3, "1100")); }));
    const c = client();
    mount(c);
    await screen.findByText("N1");
    await typeClosing("1100");
    // A refetch starts (another screen saved nothing; a focus refetch) and is held back.
    void c.refetchQueries({ queryKey: undefined });
    await waitFor(() => expect(lateGet).not.toBeNull());
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(mainPuts()).toHaveLength(1));
    release();
    await waitFor(() => expect(closing().value).toBe("1100"));
    // The older answer lands after the save: the form stays at version 3 with the saved value.
    (lateGet as unknown as () => void)();
    await new Promise((r) => setTimeout(r, 50));
    expect(closing().value).toBe("1100");
    await typeClosing("1101");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(mainPuts()).toHaveLength(2));
    expect(mainPuts()[1].body).toMatchObject({ version: 3 });
  });

  it.each([[409, "changed_meanwhile"], [500, "internal"]] as const)("unlocks with every value kept when the main Save answers %s", async (status, code) => {
    let release: () => void = () => {};
    server.on("GET", /\/pump\/shifts\/s1$/, () => shiftAt(2));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    server.on("PUT", /\/pump\/shifts\/s1$/, () => new Promise((r) => { release = () => r({ error: { code, message: "Not saved." } }); }), status);
    mount(client());
    await screen.findByText("N1");
    await typeClosing("1100");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(mainPuts()).toHaveLength(1));
    release();
    await waitFor(() => expect(closing().matches(":disabled")).toBe(false));
    expect(closing().value).toBe("1100");
    expect(closeButtons().every((b) => b.disabled)).toBe(true);
    expect(closes()).toHaveLength(0);
  });
  it("keeps a Shift Details change typed while its own save runs, unsaved and blocking the close", async () => {
    let version = 2;
    let release: () => void = () => {};
    server.on("GET", /\/pump\/shifts\/s1$/, () => shiftAt(version));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(version));
    server.on("PUT", /\/pump\/shifts\/s1\/header$/, () => new Promise((r) => { release = () => { version += 1; r({ version }); }; }));
    server.on("PUT", /\/pump\/shifts\/s1$/, () => shiftAt(version + 1));
    mount(client());
    await userEvent.selectOptions(await screen.findByLabelText("Shift Supervisor Incharge"), "e2");
    await userEvent.click(screen.getByRole("button", { name: "Save shift details" }));
    await waitFor(() => expect(server.mutations().filter((m) => m.path.endsWith("/header"))).toHaveLength(1));
    // Before the header save answers: another supervisor.
    await userEvent.selectOptions(screen.getByLabelText("Shift Supervisor Incharge"), "e1");
    release();
    await waitFor(() => expect(screen.getByRole("button", { name: "Save shift details" })).toBeTruthy());
    await new Promise((r) => setTimeout(r, 30));
    expect((screen.getByLabelText("Shift Supervisor Incharge") as HTMLSelectElement).value).toBe("e1");
    expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("Shift Details");
    for (const b of closeButtons()) await userEvent.click(b);
    expect(closes()).toHaveLength(0);
    // Saving it again names the version the server answered for the first save.
    await userEvent.click(screen.getByRole("button", { name: "Save shift details" }));
    await waitFor(() => expect(server.mutations().filter((m) => m.path.endsWith("/header"))).toHaveLength(2));
    expect(server.mutations().filter((m) => m.path.endsWith("/header"))[1].body).toMatchObject({ supervisorId: "e1", version: 3 });
    release();
  });
});

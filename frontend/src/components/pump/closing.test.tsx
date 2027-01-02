/**
 * FPR-09 and FPR-10 on the Fixed Pump shift screen, synthetic data only.
 * FPR-09: the header's Close and the Final Reconciliation's Close are one action. While a nozzle,
 * Shift Details or Shift totals edit is unsaved, or a save is still running, neither sends a close;
 * after a valid save and a fresh reconciliation one close goes, with the saved version.
 * FPR-10: two tabs at version 2. Tab B saves version 3. Tab A's stale Shift Details save is refused;
 * A keeps its values and never takes B's version 3 as its own, so its main Save still names 2.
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
const { PumpShiftView, closeBlock } = await import("./pump");

const header = { ref: "R1/S1", dayRef: "R1", eodNo: 1, day: "2027-01-01", manager: "Synthetic day manager", dayStart: "2027-01-01T00:30:00Z", dayEnd: "2027-01-02T00:30:00Z",
  sequence: 1, shiftsPlanned: 1, supervisorId: "e1", supervisor: "Synthetic supervisor", startAt: "2027-01-01T00:30:00Z", endAt: null, rates: [] };
const base = {
  id: "s1", dayId: "d1", branchId: "b1", no: 1, status: "open", openingCash: "0.00", countedCash: "26100", version: 2, header,
  readings: [{ nozzleId: "n1", nozzle: "N1", tankId: "t1", itemId: "hsd", item: "High speed diesel", opening: "10000", closing: "10290", testing: "0", operator: "Salesman A" }],
  bills: [], allocations: [{ tankId: "t1", litres: "290" }], cashLines: [],
  resolutions: [{ itemId: "hsd", kind: "summary_sale", litres: "290", rate: "90.00", amount: "26100.00", reason: "Walk-in sales", invoiceId: null, invoiceNo: null }],
  tenders: [{ mode: "cash", amount: "26100.00", reference: null, receiptNo: null }], declared: [],
  check: { products: [], summarySales: "26100.00", tendered: "26100.00", expectedCash: "26100.00", countedCash: "26100", problems: [] as string[] },
};
const recon = (version: number) => ({ nozzleSale: "26100.00", cashLoading: "0.00", duesReceipt: "0.00", collectionTotal: "26100.00", paymentMade: "0.00", grandTotal: "26100.00",
  overview: [], problems: [], canClose: true, version, status: "open", recovery: null });

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
  server.on("GET", /\/pump\/staff/, { staff: [{ id: "e1", code: "SV01", name: "Synthetic supervisor" }, { id: "e2", code: "SV02", name: "Supervisor two" }] });
  server.on("GET", /\/pump\/shifts\/s1\/cash-options$/, { employees: [], customers: [], accounts: [] });
  server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, []);
  // Lists and lookups the screen reads besides the shift: empty.
  server.on("GET", /\/pump\/shifts\/s1\/mop$/, { lines: [], grandTotal: "26100.00", nozzleSale: "26100.00", counterSales: "0.00", difference: "0.00", dsmShortage: "0.00", expenses: "0.00" });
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
const closes = () => server.calls.filter((c) => c.method === "POST" && /\/close$/.test(c.path));
const closeButtons = () => screen.getAllByRole("button", { name: "Close shift" }) as HTMLButtonElement[];

describe("Fixed Pump shift closing (FPR-09)", () => {
  it("sends no close from either button while a nozzle, Shift Details or Shift totals edit is unsaved", async () => {
    let version = 2;
    server.on("GET", /\/pump\/shifts\/s1$/, () => ({ ...base, version }));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(version));
    server.on("PUT", /\/pump\/shifts\/s1$/, () => { version += 1; return { ...base, version }; });
    server.on("POST", /\/pump\/shifts\/s1\/close$/, () => ({ ...base, status: "closed", version }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    mount(client);
    const row = (await screen.findByText("N1")).closest("[data-nozzle]") as HTMLElement;
    // Reconciled and saved: both entry points are the same enabled action.
    await waitFor(() => expect(closeButtons()).toHaveLength(2));
    await waitFor(() => expect(closeButtons().every((b) => !b.disabled)).toBe(true));

    // 1. An unsaved nozzle edit.
    await userEvent.clear(within(row).getByLabelText("Closing N1"));
    await userEvent.type(within(row).getByLabelText("Closing N1"), "10300");
    expect(closeButtons().every((b) => b.disabled)).toBe(true);
    expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("Save your changes first");
    for (const b of closeButtons()) await userEvent.click(b);
    await userEvent.clear(within(row).getByLabelText("Closing N1"));
    await userEvent.type(within(row).getByLabelText("Closing N1"), "10290");

    // 2. An unsaved Shift Details edit.
    await waitFor(() => expect(closeButtons().every((b) => !b.disabled)).toBe(true));
    await userEvent.selectOptions(await screen.findByLabelText("Shift Supervisor Incharge"), "e2");
    expect(closeButtons().every((b) => b.disabled)).toBe(true);
    expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("Shift Details");
    for (const b of closeButtons()) await userEvent.click(b);
    await userEvent.selectOptions(screen.getByLabelText("Shift Supervisor Incharge"), "e1");

    // 3. An unsaved declared total.
    await waitFor(() => expect(closeButtons().every((b) => !b.disabled)).toBe(true));
    await userEvent.type(screen.getByLabelText("Declared Nozzle Sale"), "26000");
    expect(closeButtons().every((b) => b.disabled)).toBe(true);
    expect(document.querySelector("[data-close-blocked]")?.textContent).toContain("Shift totals");
    for (const b of closeButtons()) await userEvent.click(b);
    await userEvent.clear(screen.getByLabelText("Declared Nozzle Sale"));

    expect(closes()).toHaveLength(0);

    // A valid save, then a fresh reconciliation of the saved version: one close, with that version.
    await userEvent.clear(within(row).getByLabelText("Closing N1"));
    await userEvent.type(within(row).getByLabelText("Closing N1"), "10290.0");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations().filter((m) => m.method === "PUT")).toHaveLength(1));
    await waitFor(() => expect(closeButtons().every((b) => !b.disabled)).toBe(true));
    await userEvent.click(closeButtons()[1]);
    await waitFor(() => expect(closes()).toHaveLength(1));
    expect(closes()[0].body).toEqual({ version: 3 });
  });

  it("sends no close while a save is still running", async () => {
    let release: () => void = () => {};
    server.on("GET", /\/pump\/shifts\/s1$/, { ...base });
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, recon(2));
    server.on("PUT", /\/pump\/shifts\/s1\/header$/, () => new Promise((r) => { release = () => r({ version: 3 }); }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    mount(client);
    await userEvent.selectOptions(await screen.findByLabelText("Shift Supervisor Incharge"), "e2");
    await userEvent.click(screen.getByRole("button", { name: "Save shift details" }));
    await waitFor(() => expect(closeButtons().every((b) => b.disabled)).toBe(true));
    for (const b of closeButtons()) await userEvent.click(b);
    expect(closes()).toHaveLength(0);
    release();
  });

  it("answers one reason for every entry point, recovery included", () => {
    const ok = { status: "open", canApprove: true, recovery: null, problems: [], mainDirty: false, childDirty: [], saving: false, stale: false, behind: false,
      reconReady: true, reconCanClose: true, reconVersion: 4, base: 4 };
    expect(closeBlock(ok)).toBeNull();
    expect(closeBlock({ ...ok, canApprove: false })).toContain("approve right");
    expect(closeBlock({ ...ok, status: "correction", recovery: { message: "Its postings do not stand." } })).toContain("Recovery required: Its postings do not stand.");
    expect(closeBlock({ ...ok, reconVersion: 3 })).toContain("another version");
    expect(closeBlock({ ...ok, reconCanClose: false })).toContain("does not allow");
    expect(closeBlock({ ...ok, stale: true })).toContain("Open it again");
    expect(closeBlock({ ...ok, childDirty: ["Shift totals"] })).toContain("Shift totals");
  });
});

describe("Fixed Pump concurrent editing (FPR-10)", () => {
  it("keeps tab A's values after B saves and never adopts B's version after A's refused save", async () => {
    let version = 2;
    let supervisor = "e1";
    server.on("GET", /\/pump\/shifts\/s1$/, () => ({ ...base, version, header: { ...header, supervisorId: supervisor } }));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(version));
    // The server refuses a save against an older version (changed_meanwhile).
    server.on("PUT", /\/pump\/shifts\/s1\/header$/, { error: { code: "changed_meanwhile", message: "Someone else saved this shift." } }, 409);
    server.on("PUT", /\/pump\/shifts\/s1$/, { error: { code: "changed_meanwhile", message: "Someone else saved this shift." } }, 409);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    mount(client);
    const row = (await screen.findByText("N1")).closest("[data-nozzle]") as HTMLElement;
    // Tab A edits the nozzle and Shift Details at version 2.
    await userEvent.clear(within(row).getByLabelText("Closing N1"));
    await userEvent.type(within(row).getByLabelText("Closing N1"), "10300");
    await userEvent.selectOptions(await screen.findByLabelText("Shift Supervisor Incharge"), "e2");
    // Tab B saves version 3 meanwhile; tab A refetches.
    version = 3;
    supervisor = "e1";
    await client.refetchQueries();
    expect(await screen.findByText("Saved elsewhere since you opened it")).toBeTruthy();
    expect(document.querySelector("[data-header-stale]")).not.toBeNull();
    // A's stale Shift Details save names version 2 and is refused: A keeps its values.
    await userEvent.click(screen.getByRole("button", { name: "Save shift details" }));
    await waitFor(() => expect(server.mutations().find((m) => m.path.endsWith("/header"))?.body).toMatchObject({ supervisorId: "e2", version: 2 }));
    expect((screen.getByLabelText("Shift Supervisor Incharge") as HTMLSelectElement).value).toBe("e2");
    expect((within(row).getByLabelText("Closing N1") as HTMLInputElement).value).toBe("10300");
    // A never takes B's version 3 as its own: its main Save still names 2, and the server refuses it.
    await userEvent.selectOptions(screen.getByLabelText("Shift Supervisor Incharge"), "e1");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations().find((m) => m.method === "PUT" && m.path.endsWith("/shifts/s1"))?.body).toMatchObject({ version: 2 }));
    expect((within(row).getByLabelText("Closing N1") as HTMLInputElement).value).toBe("10300");
    expect(closes()).toHaveLength(0);
    expect(closeButtons().every((b) => b.disabled)).toBe(true);
  });
});

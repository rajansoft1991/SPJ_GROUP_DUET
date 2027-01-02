/**
 * FP-19 and FP-20 on the Fixed Pump shift screen, synthetic data only. An approval names the version
 * the approver reviewed and is refused by the server if the figures changed since; it is not offered
 * while the form is unsaved, stale or busy, nor to a user without the approve right, and Take back
 * shows only with the day approve right. A cash handover typed or on its way holds Close (zero close
 * requests), in correction too, and a close whose answer is unknown is settled by reading the shift.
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


const pending = (version: number, status = "open") => ({ ...shiftAt(version), status,
  check: { ...shiftAt(version).check, problems: ["A variance of 5 L of High speed diesel waits for approval by someone other than who entered it."] } });
const approvals = () => server.mutations().filter((m) => m.method === "POST" && m.path.endsWith("/approve"));
const approveButton = () => screen.getByRole("button", { name: /Approve variances/ }) as HTMLButtonElement;

describe("Fixed Pump approval of reviewed figures (FP-19)", () => {
  it("sends the reviewed version and does not approve newer figures", async () => {
    let version = 2;
    server.on("GET", /\/pump\/shifts\/s1$/, () => pending(version));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(version));
    server.on("POST", /\/pump\/shifts\/s1\/approve$/, () => { version = 3; return { error: { code: "changed_meanwhile", message: "Someone saved this shift after you opened it." } }; }, 409);
    mount(client());
    await screen.findByText("N1");
    await userEvent.click(approveButton());
    await waitFor(() => expect(approvals()).toHaveLength(1));
    expect(approvals()[0].body).toEqual({ version: 2 });
    // Nothing was approved; the screen reads the shift again and shows v3's figures, so a second
    // approval names v3, the version now on screen, and never v2.
    const { toast } = await import("sonner");
    expect(vi.mocked(toast.success)).not.toHaveBeenCalledWith("Approved.");
    await waitFor(() => expect(server.calls.filter((c) => c.method === "GET" && /\/shifts\/s1$/.test(c.path)).length).toBeGreaterThan(1));
    await waitFor(async () => { await userEvent.click(approveButton()); expect(approvals().length).toBeGreaterThan(1); });
    expect(approvals()[1].body).toEqual({ version: 3 });
  });

  it("is not offered while the form is behind the server (stale)", async () => {
    let version = 2;
    server.on("GET", /\/pump\/shifts\/s1$/, () => pending(version));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(version));
    const qc = client();
    mount(qc);
    await screen.findByText("N1");
    await typeClosing("1095");
    // B saves meanwhile: the form has unsaved typing, so it is not remounted, and it is stale.
    version = 3;
    await qc.invalidateQueries();
    await userEvent.clear(closing()); await userEvent.type(closing(), "1090");
    await waitFor(() => expect(screen.getByText(/Open it again and review the figures first|Save your changes first/)).toBeTruthy());
    expect(approveButton().disabled).toBe(true);
    expect(approvals()).toHaveLength(0);
  });

  it("is not offered while the form has unsaved changes", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, () => pending(2));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    mount(client());
    await screen.findByText("N1");
    await typeClosing("1095");
    expect(approveButton().disabled).toBe(true);
    await userEvent.click(approveButton());
    expect(approvals()).toHaveLength(0);
  });

  it("matches the server's rights: no Approve without shift approve, no Take back without day approve", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, () => pending(2));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    mount(client(), { "pump.shift": ["VIEW", "EDIT"] });
    await screen.findByText("N1");
    expect(screen.queryByRole("button", { name: /Approve variances/ })).toBeNull();
  });

  it("hides Take back from a user with shift approve but not day approve", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, () => ({ ...shiftAt(4), status: "closed" }));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => ({ ...recon(4), status: "closed" }));
    mount(client(), { "pump.shift": ["VIEW", "EDIT", "APPROVE"] });
    await screen.findByText(/Opening cash/);
    expect(screen.queryByRole("button", { name: "Take back" })).toBeNull();
  });
});

describe("Fixed Pump cash handover and Close (FP-20)", () => {
  async function typeHandover() {
    await userEvent.selectOptions(screen.getByLabelText("Salesman", { selector: "#ho-sm" }), "Salesman A");
    await userEvent.type(screen.getByLabelText("Handed over (₹)"), "500");
  }

  for (const status of ["open", "correction"]) {
    it(`holds Close while a handover is typed and not taken (${status})`, async () => {
      server.on("GET", /\/pump\/shifts\/s1$/, () => ({ ...shiftAt(2), status }));
      server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => ({ ...recon(2), status }));
      mount(client());
      await screen.findByText("N1");
      await typeHandover();
      for (const b of closeButtons()) { expect(b.disabled).toBe(true); await userEvent.click(b); }
      expect(closes()).toHaveLength(0);
      await userEvent.click(screen.getByRole("button", { name: "Discard" }));
      await waitFor(() => expect(closeButtons()[0].disabled).toBe(false));
    });
  }

  it("holds Close while a handover is on its way, and after it fails", async () => {
    let fail: () => void = () => {};
    server.on("GET", /\/pump\/shifts\/s1$/, () => shiftAt(2));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    server.on("POST", /\/pump\/shifts\/s1\/cash-handovers$/, () => new Promise((r) => { fail = () => r({ error: { code: "internal", message: "Something went wrong." } }); }), 500);
    mount(client());
    await screen.findByText("N1");
    await typeHandover();
    await userEvent.type(screen.getByLabelText("You counted (₹)"), "500");
    await userEvent.click(screen.getByRole("button", { name: "Take cash" }));
    await waitFor(() => expect(server.mutations().some((m) => m.path.endsWith("/cash-handovers"))).toBe(true));
    for (const b of closeButtons()) { expect(b.disabled).toBe(true); await userEvent.click(b); }
    fail();
    await waitFor(() => expect(screen.getByRole("button", { name: "Take cash" })).toBeTruthy());
    // The handover typed is still unsaved, so Close still waits.
    for (const b of closeButtons()) { expect(b.disabled).toBe(true); await userEvent.click(b); }
    expect(closes()).toHaveLength(0);
  });

  it("settles a close with no answer by reading the shift, and never closes twice", async () => {
    let closed = false;
    const { toast } = await import("sonner");
    server.on("GET", /\/pump\/shifts\/s1$/, () => (closed ? { ...shiftAt(3), status: "closed" } : shiftAt(2)));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(closed ? 3 : 2));
    server.on("POST", /\/pump\/shifts\/s1\/close$/, () => { closed = true; return { error: { code: "bad_gateway", message: "No answer from the server." } }; }, 502);
    mount(client());
    await screen.findByText("N1");
    await userEvent.click(closeButtons()[0]);
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalledWith("Shift 1 was closed; nothing more to do."));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Close shift" })).toBeNull());
    expect(closes()).toHaveLength(1);
  });
});

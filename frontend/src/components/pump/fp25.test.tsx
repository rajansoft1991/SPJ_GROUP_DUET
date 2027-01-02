/**
 * FP-25 on the Fixed Pump shift screen, synthetic data only. After a close with no clear answer, the
 * read-back's revision is what the editor must show before anything is offered again: the verified
 * shift goes into its cache at once, so a slow or failed refresh cannot leave the older, open
 * revision closable; with unsaved entries the editor keeps them and holds Save, approval and both
 * close buttons until the newer revision is opened.
 */
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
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








const shiftGets = () => server.calls.filter((c) => c.method === "GET" && /\/pump\/shifts\/s1$/.test(c.path));
const enabledCloses = () => screen.queryAllByRole("button", { name: /^(Close|Reclose) shift$/ }).filter((b) => !(b as HTMLButtonElement).disabled);

describe("Fixed Pump close decision matches the screen (FP-25)", () => {
  for (const after of ["slow", "failing"] as const) {
    it(`shows the verified closed revision though the refresh is ${after}, and offers no second close`, async () => {
      let n = 0;
      let closed = false;
      server.on("GET", /\/pump\/shifts\/s1$/, () => {
        n += 1;
        if (!closed) return shiftAt(2);
        if (n === 2 || shiftGets().length <= 2) return { ...shiftAt(3), status: "closed" }; // the read-back
        if (after === "slow") return new Promise(() => {});
        throw new TypeError("Failed to fetch");
      });
      // The reconciliation's refresh is as slow or failing as the shift's.
      server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => {
        if (!closed) return recon(2);
        if (after === "slow") return new Promise(() => {});
        throw new TypeError("Failed to fetch");
      });
      server.on("POST", /\/pump\/shifts\/s1\/close$/, () => { closed = true; throw new TypeError("Failed to fetch"); });
      mount(client());
      await screen.findByText("N1");
      await waitFor(() => expect(enabledCloses().length).toBeGreaterThan(0));
      fireEvent.click(enabledCloses()[0]);
      await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalledWith("Shift 1 was closed; nothing more to do."));
      await new Promise((r) => setTimeout(r, 300));
      expect(enabledCloses()).toHaveLength(0);
      expect(closes()).toHaveLength(1);
    });
  }

  it("offers the next close only from the revision the read-back found, never from the older props", async () => {
    let sent = false;
    let gets = 0;
    server.on("GET", /\/pump\/shifts\/s1$/, () => {
      gets += 1;
      if (!sent) return shiftAt(2);
      if (gets === 2) return shiftAt(3); // the read-back: still open, someone saved meanwhile
      return new Promise(() => {}); // the refresh never answers
    });
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(sent ? 3 : 2));
    server.on("POST", /\/pump\/shifts\/s1\/close$/, () => { if (!sent) { sent = true; throw new TypeError("Failed to fetch"); } return {}; });
    mount(client());
    await screen.findByText("N1");
    await waitFor(() => expect(enabledCloses().length).toBeGreaterThan(0));
    fireEvent.click(enabledCloses()[0]);
    await waitFor(() => expect(document.querySelector("[data-close-note]")?.textContent).toContain("was not closed"));
    await waitFor(() => expect(enabledCloses().length).toBeGreaterThan(0));
    fireEvent.click(enabledCloses()[0]);
    await waitFor(() => expect(closes()).toHaveLength(2));
    expect(closes()[1].body).toEqual({ version: 3 });
  });
});

describe("Fixed Pump salesman handover retries (FP-26)", () => {
  async function fill(amount = "500") {
    await userEvent.selectOptions(screen.getByLabelText("Salesman", { selector: "#ho-sm" }), "Salesman A");
    await userEvent.clear(screen.getByLabelText("Handed over (₹)"));
    await userEvent.type(screen.getByLabelText("Handed over (₹)"), amount);
    await userEvent.clear(screen.getByLabelText("You counted (₹)"));
    await userEvent.type(screen.getByLabelText("You counted (₹)"), amount);
  }
  const handovers = () => server.calls.filter((c) => c.method === "POST" && c.path.endsWith("/shifts/s1/cash-handovers")).map((c) => c.body as Record<string, string>);

  it("resends the same request after a lost answer, and a changed value gets a new request", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, () => shiftAt(2));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    let n = 0;
    server.on("POST", /\/pump\/shifts\/s1\/cash-handovers$/, () => { n += 1; if (n === 1) throw new TypeError("Failed to fetch"); return { id: "h1", replay: n === 2 }; });
    mount(client());
    await screen.findByText("N1");
    await fill();
    await userEvent.click(screen.getByRole("button", { name: "Take cash" }));
    await waitFor(() => expect(handovers()).toHaveLength(1));
    await waitFor(() => expect((screen.getByRole("button", { name: "Take cash" }) as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(screen.getByRole("button", { name: "Take cash" }));
    await waitFor(() => expect(handovers()).toHaveLength(2));
    const [a, b] = handovers();
    expect(a.requestKey).toMatch(/^[0-9a-f-]{36}$/);
    expect(b.requestKey).toBe(a.requestKey);
    expect(a.replaces).toBe("");
    // A new handover with other values is a new request.
    await fill("600");
    await userEvent.click(screen.getByRole("button", { name: "Take cash" }));
    await waitFor(() => expect(handovers()).toHaveLength(3));
    expect(handovers()[2].requestKey).not.toBe(a.requestKey);
  });

  it("names the handover on screen it corrects, and keeps the form when the server says it changed", async () => {
    const rec = { id: "h-a", shiftId: "s1", shiftNo: 1, stage: "salesman", from: "Salesman A", to: "Synthetic manager", toUserId: "u1", amount: "400.00", handedAt: "2027-01-01T05:00:00Z",
      counted: "400.00", acceptedAt: "2027-01-01T05:00:00Z", difference: "0.00", note: null, responsible: null, responsibleEmployeeId: null, resolution: null, resolutionNote: null, resolvedBy: null, resolvedAt: null, entryNo: null };
    server.on("GET", /\/pump\/shifts\/s1$/, () => ({ ...shiftAt(2), handovers: [rec] }));
    server.on("GET", /\/pump\/shifts\/s1\/reconciliation$/, () => recon(2));
    server.on("POST", /\/pump\/shifts\/s1\/cash-handovers$/, { error: { code: "handover_changed", message: "Salesman A's handover on record is not the one on your screen." } }, 409);
    mount(client());
    await screen.findByText("N1");
    await fill();
    await userEvent.click(screen.getByRole("button", { name: "Take cash" }));
    await waitFor(() => expect(handovers()).toHaveLength(1));
    expect(handovers()[0].replaces).toBe("h-a");
    await waitFor(() => expect(vi.mocked(toast.error)).toHaveBeenCalled());
    expect((screen.getByLabelText("Handed over (₹)") as HTMLInputElement).value).toBe("500");
  });
});

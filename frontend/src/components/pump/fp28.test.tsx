/**
 * FP-28 on the Fixed Pump shift screen, synthetic data only: the correction of a closed shift's posted
 * sale, money and meters. Where the server says the save is not supported (this branch alone, without
 * Common's amendment), the form is read only with the server's reason and sends nothing. Where it is
 * supported (the integration build over Common), the form sends only the changed rows by their ids,
 * with the version it was opened at; shows what was posted next to what it becomes and the totals
 * again; shows a refusal next to the row it names and keeps what was typed; and after a lost answer
 * sends the same save again, with its key, version and body, and shows the server's retry answer.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer, type Call } from "@/test/server";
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
  cashLines: [{ id: "x1", kind: "expense", amount: "100.00", note: "", expense: "Office: Tea" }],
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

function mount(client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })) {
  const { sdfa } = world();
  const view = render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW", "EDIT", "APPROVE"], "pump.day": ["VIEW", "APPROVE"] } }) }}>
        <PumpShiftView shiftId="s1" />
      </Harness>
    </QueryClientProvider>,
  );
  return view;
}
const puts = () => server.calls.filter((c) => c.method === "PUT" && /\/pump\/shifts\/s1$/.test(c.path));
const form = () => screen.getByText("Correct the posted entries").closest("[data-correction-form]") as HTMLElement;
const type = async (label: string, value: string) => { const el = within(form()).getByLabelText(label); await userEvent.clear(el); await userEvent.type(el, value); };
const saved = (version: number, litres: string, replay = false) => ({ ...shiftAt(version, litres), amended: { replay, result: { round: 1, amendments: [{ kind: "invoice" }, { kind: "receipt" }, { kind: "journal" }] } } });

describe("Fixed Pump correction of posted entries (FP-28)", () => {
  it("is read only with the server's reason where the save is not supported, and sends nothing", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, shiftAt(7, "10", { correctionSave: { supported: false, reason: "Saving a correction needs Common's amendment of posted vouchers (C-AMEND-1), which is not in this build." } }));
    mount();
    await screen.findByText("Correct the posted entries");
    const guard = form().querySelector("[data-correction-guard]") as HTMLElement;
    expect(guard.textContent).toContain("not in this build");
    expect(within(form()).getByLabelText("Litres DIBRSI2627000001").matches(":disabled")).toBe(true);
    expect(within(form()).getByLabelText("Receipt DIBRRC2627000001").matches(":disabled")).toBe(true);
    expect(within(form()).queryByRole("button", { name: "Save correction" })).toBeNull();
    expect(puts()).toHaveLength(0);
  });

  it("corrects 10 L to 15 L and then to 8 L through the screen, sending only the changed rows by id", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, shiftAt(7));
    server.on("PUT", /\/pump\/shifts\/s1$/, (c: Call) => {
      const litres = (c.body as { corrections: { summarySales: { litres: string }[] } }).corrections.summarySales[0].litres;
      const v = (c.body as { version: number }).version + 1;
      server.replace("GET", /\/pump\/shifts\/s1$/, shiftAt(v, litres));
      return saved(v, litres);
    });
    mount();
    await screen.findByText("Correct the posted entries");
    for (const [label, v] of [["Litres DIBRSI2627000001", "15"], ["Receipt DIBRRC2627000001", "1500"], ["Corrected closing N1", "15"], ["Corrected tank litres t1", "15"], ["Correction reason", "Meter slip corrected"]] as const) await type(label, v);
    // Before and after, and the totals worked out again.
    expect((form().querySelector("[data-correction-row='summarySales:i1'] [data-amount-after]") as HTMLElement).textContent).toBe("1500.00");
    expect((form().querySelector("[data-total='summarySales']") as HTMLElement).textContent).toBe("Summary sales ₹1000.00 → ₹1500.00");
    expect((form().querySelector("[data-total='receipts']") as HTMLElement).textContent).toBe("Receipts ₹1000.00 → ₹1500.00");
    expect(form().querySelector("[data-product='Motor spirit']")?.getAttribute("data-agrees")).toBe("yes");
    const button = within(form()).getByRole("button", { name: "Save correction" });
    button.click();
    button.click(); // a double press sends one save
    await waitFor(() => expect(puts()).toHaveLength(1));
    const first = puts()[0].body as { version: number; corrections: Record<string, unknown> };
    expect(first.version).toBe(7);
    const { requestKey, ...rest } = first.corrections;
    expect(typeof requestKey).toBe("string");
    expect(rest).toEqual({ reason: "Meter slip corrected", summarySales: [{ invoiceId: "i1", litres: "15", rate: "100.00" }], receipts: [{ receiptId: "p1", amount: "1500" }],
      readings: [{ nozzleId: "n1", closing: "15" }], allocations: [{ tankId: "t1", litres: "15" }] });
    expect(await screen.findByText("Correction saved")).toBeTruthy();
    expect((within(form()).getByLabelText("Litres DIBRSI2627000001") as HTMLInputElement).value).toBe("15");
    // The second correction starts from the saved version, with a new key.
    for (const [label, v] of [["Litres DIBRSI2627000001", "8"], ["Receipt DIBRRC2627000001", "800"], ["Corrected closing N1", "8"], ["Corrected tank litres t1", "8"], ["Correction reason", "Slip was 8 L"]] as const) await type(label, v);
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    await waitFor(() => expect(puts()).toHaveLength(2));
    const second = puts()[1].body as { version: number; corrections: { requestKey: string; summarySales: unknown } };
    expect(second.version).toBe(8);
    expect(second.corrections.requestKey).not.toBe(requestKey);
    expect(second.corrections.summarySales).toEqual([{ invoiceId: "i1", litres: "8", rate: "100.00" }]);
    await waitFor(() => expect((within(form()).getByLabelText("Litres DIBRSI2627000001") as HTMLInputElement).value).toBe("8"));
  });

  it("after a lost answer sends the same save again, key, version and body, and shows the retry answer", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, shiftAt(7));
    let n = 0;
    server.on("PUT", /\/pump\/shifts\/s1$/, () => {
      n++;
      if (n === 1) throw new TypeError("Failed to fetch"); // committed on the server, answer lost
      server.replace("GET", /\/pump\/shifts\/s1$/, shiftAt(8, "15"));
      return saved(8, "15", true);
    });
    const view = mount();
    await screen.findByText("Correct the posted entries");
    await type("Receipt DIBRRC2627000001", "1400");
    await type("Correction reason", "Cash was ₹1,400");
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    expect(await screen.findByText("Answer not received")).toBeTruthy();
    // Nothing in the form can change while the answer is unknown, and it survives the screen starting again.
    expect(within(form()).getByLabelText("Receipt DIBRRC2627000001").matches(":disabled")).toBe(true);
    expect(within(form()).getByRole("button", { name: "Save correction" }).matches(":disabled")).toBe(true);
    view.unmount();
    mount();
    expect(await screen.findByText("Answer not received")).toBeTruthy();
    expect((within(form()).getByLabelText("Receipt DIBRRC2627000001") as HTMLInputElement).value).toBe("1400");
    await userEvent.click(within(form()).getByRole("button", { name: "Send again" }));
    await waitFor(() => expect(puts()).toHaveLength(2));
    expect(puts()[1].body).toEqual(puts()[0].body);
    expect(await screen.findByText("Already saved")).toBeTruthy();
    expect(screen.queryByText("Answer not received")).toBeNull();
  });

  it("shows a refusal next to the row it names, keeps what was typed and adopts no version", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, shiftAt(7));
    server.on("PUT", /\/pump\/shifts\/s1$/, { error: { code: "validation", message: "Check the highlighted fields.", fields: { "expenses.0.amount": "An expense cannot be more than the cash it came from." } } }, 422);
    mount();
    await screen.findByText("Correct the posted entries");
    await type("Expense Office: Tea", "5000");
    await type("Correction reason", "Tea bill");
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    expect(await screen.findByText("An expense cannot be more than the cash it came from.")).toBeTruthy();
    expect(within(form().querySelector("[data-correction-row='expenses:x1']") as HTMLElement).getByText("An expense cannot be more than the cash it came from.")).toBeTruthy();
    expect((within(form()).getByLabelText("Expense Office: Tea") as HTMLInputElement).value).toBe("5000");
    expect(within(form()).getByRole("button", { name: "Save correction" }).matches(":disabled")).toBe(false);
  });

  it("says plainly when the shift was saved elsewhere meanwhile", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, shiftAt(7));
    server.on("PUT", /\/pump\/shifts\/s1$/, { error: { code: "changed_meanwhile", message: "Someone else saved this shift." } }, 409);
    mount();
    await screen.findByText("Correct the posted entries");
    await type("Corrected counted cash", "950");
    await type("Correction reason", "Recount");
    await userEvent.click(within(form()).getByRole("button", { name: "Save correction" }));
    expect((await screen.findByText("Not saved")).closest("[data-correction-refused]")?.textContent).toContain("Nothing of this correction was saved");
    expect((puts()[0].body as { corrections: { countedCash: string } }).corrections.countedCash).toBe("950");
  });

  it("keeps meters, tanks and litres as posted on a shift that later shifts follow", async () => {
    server.on("GET", /\/pump\/shifts\/s1$/, shiftAt(7, "10", { metersLocked: true }));
    mount();
    await screen.findByText("Correct the posted entries");
    expect(within(form()).getByLabelText("Corrected closing N1").matches(":disabled")).toBe(true);
    expect(within(form()).getByLabelText("Corrected tank litres t1").matches(":disabled")).toBe(true);
    expect(within(form()).getByLabelText("Litres DIBRSI2627000001").matches(":disabled")).toBe(true);
    expect(within(form()).getByLabelText("Rate DIBRSI2627000001").matches(":disabled")).toBe(false);
    expect(within(form()).getByLabelText("Receipt DIBRRC2627000001").matches(":disabled")).toBe(false);
  });
});

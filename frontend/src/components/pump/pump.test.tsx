/**
 * Duet D3: the Fixed Pump shift screen shows the server's close check, keeps Close shift off while
 * anything is open, saves the meter readings and salesman it was given, and counts an approved bill
 * line once: a line another shift counted cannot be ticked. Synthetic data only.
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
const { PumpShiftView, PumpDipsView, PumpOrdersView } = await import("./pump");

const shift = {
  id: "s1", dayId: "d1", branchId: "b1", no: 1, status: "open", openingCash: "1000.00", countedCash: null, version: 2,
  readings: [{ nozzleId: "n1", nozzle: "N1", tankId: "t1", itemId: "hsd", item: "High speed diesel", opening: "10000", closing: null, testing: "0", operator: null }],
  bills: [], allocations: [],
  cashLines: [{ kind: "shortage", amount: "50.00", note: "Short", customerId: null, employeeId: "e1", accountId: null, for: "E001 Salesman A", receiptNo: null }],
  resolutions: [{ itemId: "hsd", kind: "summary_sale", litres: "290", rate: "90.00", amount: "26100.00", reason: "Walk-in sales", invoiceId: null, invoiceNo: null }],
  tenders: [{ mode: "cash", amount: "26100.00", reference: null, receiptNo: null }],
  check: { products: [{ itemId: "hsd", meter: "0.000", testing: "0.000", sold: "0.000", billed: "0.000", left: "0.000", resolved: "0.000", open: "0.000", tanks: "0.000" }],
    summarySales: "0.00", tendered: "0.00", expectedCash: "1000.00", countedCash: null, problems: ["Nozzle N1 has no closing reading.", "Count the cash in the drawer."] },
};

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
});

describe("Fixed Pump shift", () => {
  it("shows why it cannot close and saves the closing reading", async () => {
    const { sdfa } = world();
    server.on("GET", /\/pump\/shifts\/s1$/, shift);
    server.on("PUT", /\/pump\/shifts\/s1$/, shift);
    server.on("GET", /\/pump\/shifts\/s1\/cash-options$/, { employees: [{ id: "e1", name: "E001 Salesman A" }], customers: [], accounts: [] });
    server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, [
      { invoiceId: "i1", lineNo: 1, invoiceNo: "DIBRSI2627000001", customer: "Synthetic customer", itemId: "hsd", item: "High speed diesel", litres: "500", countedInShift: null, thisShift: false },
      { invoiceId: "i2", lineNo: 1, invoiceNo: "DIBRSI2627000002", customer: "Synthetic customer", itemId: "hsd", item: "High speed diesel", litres: "200", countedInShift: 1, thisShift: false },
    ]);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW", "EDIT", "APPROVE"] } }) }}>
          <PumpShiftView shiftId="s1" />
        </Harness>
      </QueryClientProvider>,
    );
    expect(await screen.findByText("Nozzle N1 has no closing reading.")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Close shift" }) as HTMLButtonElement).disabled).toBe(true);
    const row = screen.getByText("N1").closest("[data-nozzle]") as HTMLElement;
    await userEvent.type(within(row).getByLabelText("Closing N1"), "10600");
    await userEvent.type(within(row).getByLabelText("Testing N1"), "5");
    await userEvent.type(within(row).getByLabelText("Salesman N1"), "Salesman A");
    // A bill line counted by another shift cannot be counted again.
    expect((await screen.findByLabelText("Bill DIBRSI2627000002 line 1") as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByText("Counted in shift 1")).toBeTruthy();
    await userEvent.click(screen.getByLabelText("Bill DIBRSI2627000001 line 1"));
    await userEvent.type(screen.getByLabelText("Counted cash (₹)"), "21000");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ version: 2, readings: [{ nozzleId: "n1", closing: "10600", testing: "5", operator: "Salesman A" }],
      bills: [{ invoiceId: "i1", lineNo: 1 }], countedCash: "21000" });
    // Only the fields the server takes go back: amounts, invoice and receipt numbers are its own.
    const body = server.mutations()[0].body as { resolutions: object[]; tenders: object[] };
    expect(body.resolutions).toEqual([{ itemId: "hsd", kind: "summary_sale", litres: "290", rate: "90.00", reason: "Walk-in sales" }]);
    expect(body.tenders).toEqual([{ mopId: "", mode: "cash", amount: "26100.00", reference: "", salesman: "" }]);
    expect((server.mutations()[0].body as { counterSales: object[] }).counterSales).toEqual([]);
    expect((server.mutations()[0].body as { slips: object[] }).slips).toEqual([]);
    expect((server.mutations()[0].body as { rateReadings: object[] }).rateReadings).toEqual([]);
    // A cash line goes back with only who it is for, by kind.
    expect((server.mutations()[0].body as { cashLines: object[] }).cashLines).toEqual([{ kind: "shortage", amount: "50.00", note: "Short", employeeId: "e1" }]);
  });

  it("keeps unsaved nozzle edits when Shift Details is saved, warns when saved elsewhere, and closes only with the version read", async () => {
    const { sdfa } = world();
    const header = { ref: "R1/S1", dayRef: "R1", eodNo: 1, day: "2027-01-01", manager: "Synthetic day manager", dayStart: "2027-01-01T00:30:00Z", dayEnd: "2027-01-02T00:30:00Z",
      sequence: 1, shiftsPlanned: 1, supervisorId: "e1", supervisor: "Synthetic supervisor", startAt: "2027-01-01T00:30:00Z", endAt: null, rates: [] };
    let version = 2;
    server.on("GET", /\/pump\/shifts\/s1$/, () => ({ ...shift, header, version, check: { ...shift.check, problems: [] } }));
    server.on("PUT", /\/pump\/shifts\/s1\/header$/, () => { version += 1; return { version }; });
    server.on("GET", /\/pump\/staff/, { staff: [{ id: "e1", code: "SV01", name: "Synthetic supervisor" }, { id: "e2", code: "SV02", name: "Supervisor two" }] });
    server.on("POST", /\/pump\/shifts\/s1\/close$/, { ...shift, status: "closed" });
    server.on("GET", /\/pump\/shifts\/s1\/cash-options$/, { employees: [], customers: [], accounts: [] });
    server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, []);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW", "EDIT", "APPROVE"] } }) }}>
          <PumpShiftView shiftId="s1" />
        </Harness>
      </QueryClientProvider>,
    );
    const row = (await screen.findByText("N1")).closest("[data-nozzle]") as HTMLElement;
    await userEvent.type(within(row).getByLabelText("Closing N1"), "10600");
    // Unsaved: the shift does not close against its saved totals.
    expect((screen.getByRole("button", { name: "Close shift" }) as HTMLButtonElement).disabled).toBe(true);
    expect(document.querySelector("[data-unsaved]")).not.toBeNull();
    // Shift Details saved here: the version moves on, the nozzle edit stays, and Save sends the new version.
    await userEvent.selectOptions(await screen.findByLabelText("Shift Supervisor Incharge"), "e2");
    await userEvent.click(screen.getByRole("button", { name: "Save shift details" }));
    await waitFor(() => expect(server.mutations().find((m) => m.path.endsWith("/header"))?.body).toMatchObject({ supervisorId: "e2", version: 2 }));
    await waitFor(() => expect(document.querySelector("[data-stale]")).toBeNull());
    expect((within(row).getByLabelText("Closing N1") as HTMLInputElement).value).toBe("10600");
    // Someone else saves meanwhile (another tab): the edit stays and the screen says so.
    version = 7;
    await client.refetchQueries();
    expect(await screen.findByText("Saved elsewhere since you opened it")).toBeTruthy();
    expect((within(row).getByLabelText("Closing N1") as HTMLInputElement).value).toBe("10600");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations().find((m) => m.method === "PUT" && m.path.endsWith("/shifts/s1"))?.body).toMatchObject({ version: 3 }));
  });

  it("counts the cash note by note and sends the count with its total", async () => {
    const { sdfa } = world();
    server.on("GET", /\/pump\/shifts\/s1$/, shift);
    server.on("PUT", /\/pump\/shifts\/s1$/, shift);
    server.on("GET", /\/pump\/shifts\/s1\/cash-options$/, { employees: [], customers: [], accounts: [] });
    server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, []);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW", "EDIT", "APPROVE"] } }) }}>
          <PumpShiftView shiftId="s1" />
        </Harness>
      </QueryClientProvider>,
    );
    await userEvent.type(await screen.findByLabelText("₹500 ×"), "10");
    await userEvent.type(screen.getByLabelText("₹100 ×"), "3");
    expect(screen.getByText("Notes and coins add up to ₹5300.")).toBeTruthy();
    expect((screen.getByLabelText("Counted cash (₹)") as HTMLInputElement).value).toBe("5300");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ countedCash: "5300", cashCount: { "500": 10, "100": 3 } });
  });

  it("sells lubricants over the counter, names the salesman on a tender and shows the settlement", async () => {
    const { sdfa } = world();
    const withSettlement = { ...shift, readings: [{ ...shift.readings[0], operator: "Salesman A" }],
      settlement: [{ salesman: "Salesman A", litres: "600", value: "54000.00", tendered: "53900.00", slips: "0.00", difference: "-100.00" }] };
    server.on("GET", /\/pump\/shifts\/s1$/, withSettlement);
    server.on("PUT", /\/pump\/shifts\/s1$/, withSettlement);
    server.on("GET", /\/pump\/shifts\/s1\/cash-options$/, { employees: [], customers: [], accounts: [] });
    server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, []);
    server.on("GET", /\/inventory\/items/, { items: [{ id: "hsd", code: "HSD", name: "High speed diesel", kind: "goods" }, { id: "lube", code: "LUBE1", name: "Engine oil 1 L", kind: "goods" }] });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW", "EDIT", "APPROVE"] } }) }}>
          <PumpShiftView shiftId="s1" />
        </Harness>
      </QueryClientProvider>,
    );
    const row = (await screen.findByText("Salesman A", { selector: "td" })).closest("[data-settlement]") as HTMLElement;
    expect(within(row).getByText("₹-100.00")).toBeTruthy();
    const card = screen.getByText("Counter sales (lubricants and other products)").parentElement as HTMLElement;
    await userEvent.click(within(card).getByRole("button", { name: "Add line" }));
    await screen.findByRole("option", { name: "LUBE1 · Engine oil 1 L" });
    await userEvent.selectOptions(screen.getByLabelText("Counter product"), "lube");
    await userEvent.type(screen.getByLabelText("Counter quantity"), "2");
    await userEvent.type(screen.getByLabelText("Counter rate"), "250");
    await userEvent.selectOptions(screen.getByLabelText("Tender salesman"), "Salesman A");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ counterSales: [{ itemId: "lube", qty: "2", rate: "250" }],
      tenders: [{ mode: "cash", amount: "26100.00", reference: "", salesman: "Salesman A" }] });
  });

  it("offers the approval of a variance that waits for someone else", async () => {
    const { sdfa } = world();
    const waiting = { ...shift, check: { ...shift.check, problems: ["The variance of 5 L of High speed diesel waits for approval by someone other than who entered it."] } };
    server.on("GET", /\/pump\/shifts\/s1$/, waiting);
    server.on("POST", /\/pump\/shifts\/s1\/approve$/, shift);
    server.on("GET", /\/pump\/shifts\/s1\/cash-options$/, { employees: [], customers: [], accounts: [] });
    server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, []);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW", "EDIT", "APPROVE"] } }) }}>
          <PumpShiftView shiftId="s1" />
        </Harness>
      </QueryClientProvider>,
    );
    await userEvent.click(await screen.findByRole("button", { name: /Approve variances/ }));
    await waitFor(() => expect(server.mutations().some((m) => /shifts\/s1\/approve$/.test(m.path))).toBe(true));
  });

  it("records a tanker receipt against an approved bill line and offers its check", async () => {
    const { sdfa } = world();
    server.on("GET", /\/pump\/setup/, { tanks: [{ id: "t1", code: "T1", item: "High speed diesel", itemId: "hsd", active: true }], nozzles: [], rates: [], days: [], summaryParty: null, tenderAccounts: [] });
    server.on("GET", /\/pump\/dips\?/, []);
    server.on("GET", /\/pump\/receipts\?/, [{ id: "r1", tank: "T1", item: "High speed diesel", billNo: "DIBRPB2627000001", supplier: "Synthetic OMC", vehicle: "JH02C5678",
      receivedAt: "2026-12-27T05:00:00Z", billed: "4000", received: "3990", difference: "-10.000", densityChallan: "830.0", densityMeasured: "829.0", temperature: "31.5",
      status: "pending", reason: "litres -10.000 against the bill", adjustmentNo: null }]);
    server.on("GET", /\/pump\/receipt-lines\?tank=t1/, [{ billId: "pb1", transferId: null, lineNo: 1, billNo: "DIBRPB2627000002", billDate: "2026-12-27", supplier: "Synthetic OMC", supplierInvoiceNo: "OMC-4002", litres: "4000" }]);
    server.on("POST", /\/pump\/receipts$/, { status: "matched", difference: "0.000" });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.dip": ["VIEW", "CREATE", "APPROVE"] } }) }}>
          <PumpDipsView />
        </Harness>
      </QueryClientProvider>,
    );
    const row = (await screen.findByText("JH02C5678")).closest("[data-receipt]") as HTMLElement;
    expect(within(row).getByText("-10.000")).toBeTruthy();
    expect(within(row).getByRole("button", { name: "Approve" })).toBeTruthy();
    await userEvent.selectOptions(screen.getByLabelText("Unload into tank"), "t1");
    await waitFor(() => expect(screen.getByRole("option", { name: /OMC-4002/ })).toBeTruthy());
    await userEvent.selectOptions(screen.getByLabelText("Purchase bill or transfer"), "bill:pb1:1");
    await userEvent.type(screen.getByLabelText("Tanker no"), "JH02D1111");
    await userEvent.type(screen.getByLabelText("Dip before (L)"), "100");
    await userEvent.type(screen.getByLabelText("Dip after (L)"), "4100");
    await userEvent.type(screen.getByLabelText("Challan density"), "830");
    await userEvent.type(screen.getByLabelText("Measured density"), "830");
    await userEvent.click(screen.getByRole("button", { name: "Record receipt" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    const body = server.mutations()[0].body as Record<string, unknown>;
    expect(body).toMatchObject({ tankId: "t1", billId: "pb1", lineNo: 1, vehicle: "JH02D1111", dipBefore: "100", dipAfter: "4100", densityChallan: "830", densityMeasured: "830" });
    expect(body).not.toHaveProperty("line");
  });

  it("asks each nozzle's reading at a rate change inside the shift and saves it", async () => {
    const { sdfa } = world();
    const changed = { ...shift, rateChanges: [{ rateId: "r2", itemId: "hsd", item: "High speed diesel", rate: "92.00", from: "2026-12-27T06:00:00Z" }], rateReadings: [] };
    server.on("GET", /\/pump\/shifts\/s1$/, changed);
    server.on("PUT", /\/pump\/shifts\/s1$/, changed);
    server.on("GET", /\/pump\/shifts\/s1\/cash-options$/, { employees: [], customers: [], accounts: [] });
    server.on("GET", /\/pump\/shifts\/s1\/bill-lines$/, []);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW", "EDIT", "APPROVE"] } }) }}>
          <PumpShiftView shiftId="s1" />
        </Harness>
      </QueryClientProvider>,
    );
    await userEvent.type(await screen.findByLabelText("Reading N1 at ₹92.00"), "10300");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect((server.mutations()[0].body as { rateReadings: object[] }).rateReadings).toEqual([{ nozzleId: "n1", rateId: "r2", reading: "10300" }]);
  });

  it("books a Fuel On Call order and cancels a booked one with a reason", async () => {
    const { sdfa } = world();
    server.on("GET", /\/pump\/setup/, { tanks: [{ id: "b1", code: "B1", item: "High speed diesel", itemId: "hsd", kind: "bowser", vehicle: "JH03B4000", active: true }],
      nozzles: [], rates: [], days: [], summaryParty: null, tenderAccounts: [] });
    server.on("GET", /\/pump\/orders\?/, [{ id: "o1", no: 1, customerId: "c1", customer: "Synthetic kiln", site: "Kiln road", vehicle: "DG SET 1", itemId: "hsd",
      item: "High speed diesel", litres: "300", wantedAt: "2026-12-27T08:00:00Z", note: null, status: "booked", cancelReason: null, deliveredLitres: "0", pendingLitres: "0", cancelledLitres: "0", remainingLitres: "300", attempts: 0, invoiceNos: [] }]);
    server.on("GET", /\/sales\/customers/, { items: [{ id: "c1", code: "C1", name: "Synthetic kiln" }] });
    server.on("POST", /\/pump\/orders$/, { id: "o2", no: 2 });
    server.on("POST", /\/pump\/orders\/o1\/cancel$/, null);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["pump"], permissions: { "pump.shift": ["VIEW", "CREATE", "EDIT"] } }) }}>
          <PumpOrdersView />
        </Harness>
      </QueryClientProvider>,
    );
    const row = (await screen.findByText("Kiln road")).closest("[data-order]") as HTMLElement;
    expect((within(row).getByRole("button", { name: "Cancel" }) as HTMLButtonElement).disabled).toBe(true);
    await waitFor(() => expect(screen.getByRole("option", { name: /Synthetic kiln/ })).toBeTruthy());
    await userEvent.selectOptions(screen.getByLabelText("Customer"), "c1");
    await userEvent.type(screen.getByLabelText("Litres"), "500");
    await userEvent.type(screen.getByLabelText("Site"), "Mine gate");
    await userEvent.type(screen.getByLabelText("Vehicle or machine"), "EXC 7");
    await userEvent.type(screen.getByLabelText("Wanted at"), "2026-12-28T09:00");
    await userEvent.click(screen.getByRole("button", { name: "Book order" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ branchId: expect.any(String), customerId: "c1", itemId: "hsd", litres: "500", site: "Mine gate", vehicle: "EXC 7" });
    await userEvent.type(within(row).getByLabelText("Cancel reason 1"), "Called off");
    await userEvent.click(within(row).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(server.mutations().length).toBe(2));
    expect(server.mutations()[1].body).toEqual({ reason: "Called off" });
  });
});

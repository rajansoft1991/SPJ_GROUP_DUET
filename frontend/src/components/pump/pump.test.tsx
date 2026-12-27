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
const { PumpShiftView } = await import("./pump");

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
    expect(body.tenders).toEqual([{ mode: "cash", amount: "26100.00", reference: "" }]);
    expect((server.mutations()[0].body as { slips: object[] }).slips).toEqual([]);
    // A cash line goes back with only who it is for, by kind.
    expect((server.mutations()[0].body as { cashLines: object[] }).cashLines).toEqual([{ kind: "shortage", amount: "50.00", note: "Short", employeeId: "e1" }]);
  });
});

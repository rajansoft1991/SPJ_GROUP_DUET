/**
 * Moving Pump Shift Update (stage 2) on synthetic data: Tanker Detail and a tanker's Net Sale Qty with
 * the actual and billed valuation (the legacy check: 10 L at ₹100 = ₹1,000, billed 10 L at ₹110 =
 * ₹1,100, Difference −₹100), and the Pump Test tab asking a reason when the quantity differs.
 */
import { render, screen, waitFor } from "@testing-library/react";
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

const tanker = { unitId: "u1", code: "TA", name: "Tanker A", kind: "tanker", vehicle: "XX00AA0001", itemId: "hsd", item: "HSD", opening: "1000.000", closing: "1500.000",
  dispensed: "500.000", pumpTest: "5.000", transfer: "200.000", netSales: "295.000", delivered: "285.000", shortage: "0.000", excess: "0.000", difference: "10.000", amount: "28500.00",
  billedQty: "285.000", billedAmount: "28500.00", differenceAmount: "0.00", driverId: null, driver: null, lines: 4, transferIn: "0.000", book: "2800.000" };
const shift = { id: "s1", ref: "DIBR/MDU/2627/0001/S1", dayId: "d1", branchId: "b1", no: 1, status: "open", correctionRound: 0, state: "Open", version: 3, eodNo: 7, day: "2026-12-31",
  manager: "Synthetic day manager", dayStart: "2026-12-31T00:30:01Z", dayEnd: "2027-01-01T00:29:59Z", supervisorId: "e2", supervisor: "Synthetic supervisor",
  startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", rates: [{ itemId: "hsd", item: "HSD", rate: "100.00" }], tankers: [tanker],
  totals: { pumpTest: "5.000", transfer: "200.000", sale: "285.000", nozzleSaleAmount: "28500.00", billedAmount: "28500.00" } };

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
  server.on("GET", /\/mpump\/shifts\/s1$/, shift);
  server.on("GET", /\/mpump\/shifts\/s1\/units\/u1$/, { tanker, lines: [], available: "2505.000", categories: { customer: "Credit Customer Party Name", driver: "Driver Name" },
    shift: { ref: shift.ref, eodNo: 7, day: "2026-12-31", startAt: shift.startAt, endAt: shift.endAt, status: "open", rates: shift.rates } });
  server.on("GET", /\/mpump\/people\?branch=b1&role=customer/, { options: [{ id: "c1", name: "SITE1 Synthetic site" }] });
  server.on("POST", /\/mpump\/shifts\/s1\/lines$/, { id: "l9" });
  server.on("GET", /\/mpump\/shifts\/s1\/reconciliation$/, { blockers: [], missing: [], unaccounted: "0.00", money: {}, totals: {}, postings: [], corrections: [], version: 3 });
  server.on("GET", /\/mpump\/money-masters/, { mops: [], expenseItems: [], fleetCards: [], mopKinds: {}, mopSources: {}, accounts: [], postingAccounts: {}, postingLabels: [] });
  server.on("GET", /\/mpump\/shifts\/s1\/entries$/, { entries: [], totals: {}, money: {}, deliveries: [], kinds: {}, categories: {}, categoriesFor: {} });
  server.otherwise({ options: [], units: [] });
});

function show() {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["mpump"], permissions: { "mpump.shift": ["VIEW", "CREATE", "EDIT", "APPROVE"] } }) }}>
        <MpShiftView shiftId="s1" />
      </Harness>
    </QueryClientProvider>,
  );
}

describe("Moving Pump Tanker Detail", () => {
  it("shows the tanker's quantities and the unreconciled difference", async () => {
    show();
    expect(await screen.findByText("295.000")).toBeTruthy();
    expect(screen.getByText("10.000")).toBeTruthy();
    expect((screen.getByLabelText("Closing TA") as HTMLInputElement).value).toBe("1500.000");
  });

  it("works out a Net Sale's actual and billed amounts and their difference", async () => {
    show();
    await userEvent.click(await screen.findByRole("button", { name: "Transfer" }));
    await userEvent.click(await screen.findByRole("tab", { name: "Net Sale Qty" }));
    await userEvent.type(screen.getByLabelText("Opening Meter"), "1490");
    await userEvent.type(screen.getByLabelText("Closing Meter"), "1500");
    expect((screen.getByLabelText("Quantity") as HTMLInputElement).value).toBe("10.000");
    expect((screen.getByLabelText("Amount") as HTMLInputElement).value).toBe("1000.00");
    await userEvent.selectOptions(screen.getByLabelText("Billed Rate Type"), "manual");
    await userEvent.type(screen.getByLabelText("Billed Rate"), "110");
    expect((screen.getByLabelText("Difference Amount") as HTMLInputElement).value).toBe("-100.00");
    await userEvent.selectOptions(screen.getByLabelText("Particular"), "c1");
    await userEvent.type(screen.getByLabelText("Vehicle No."), "xx01zz1234");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().find((c) => c.path.endsWith("/lines"))?.body).toMatchObject({ kind: "delivery", unitId: "u1", opening: "1490", closing: "1500",
      category: "customer", partyId: "c1", vehicleNo: "XX01ZZ1234", billedRateType: "manual", billedRate: "110" }));
  });

  it("asks the reason when a pump test's quantity differs from its meter", async () => {
    show();
    await userEvent.click(await screen.findByRole("button", { name: "Transfer" }));
    await userEvent.type(await screen.findByLabelText("Opening Meter"), "1000");
    await userEvent.type(screen.getByLabelText("Closing Meter"), "1005");
    expect(screen.queryByLabelText("Reason for the quantity")).toBeNull();
    await userEvent.type(screen.getByLabelText("Quantity"), "4");
    expect(screen.getByLabelText("Reason for the quantity")).toBeTruthy();
  });
});

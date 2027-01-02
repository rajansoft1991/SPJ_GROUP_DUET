/**
 * Moving Pump (Fuel On Call Delivery) stage 1 screens on synthetic data: Day Start with Past Days
 * Records, Tank Position read from each unit's own chart, Morning Meter Reading and the MIS Report.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import type { Action } from "@/lib/types";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({ useParams: () => ({}), useSearchParams: () => new URLSearchParams() }));
const { MpDayStartView, MpTankPositionView, MpMeterReadingView, MpMisView } = await import("./daily");

const day = (status: string, state: string) => ({
  id: "d1", ref: "DIBR/MDU/2627/0001", eodNo: 7, day: "2026-12-31", status, correctionRound: 0, state, managerId: "e1", manager: "Synthetic day manager",
  startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z", shiftsPlanned: 1, shifts: 0, rates: [{ itemId: "hsd", item: "High speed diesel", rate: "100.00" }],
  enteredBy: "Synthetic admin", enteredAt: "2026-12-31T01:00:00Z", updatedBy: null, updatedAt: null, closedBy: null, closedAt: null,
});

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
  server.on("GET", /\/mpump\/people\?branch=.*role=day_manager/, { options: [{ id: "e1", name: "MDM1 Synthetic day manager" }] });
  server.otherwise({ options: [], units: [], meters: [], products: [] });
});

function show(view: ReactNode, permissions: Record<string, Action[]>) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["mpump"], permissions }) }}>
        {view}
      </Harness>
    </QueryClientProvider>,
  );
}

describe("Moving Pump Daily Update", () => {
  it("starts a day from the filled Day Start and lists Past Days Records", async () => {
    server.on("GET", /\/mpump\/days\?branch=/, { days: [{ ...day("closed", "Closed"), id: "d0", eodNo: 6, day: "2026-12-30" }] });
    server.on("GET", /\/mpump\/days\/new\?branch=/, { day: "2026-12-31", eodNo: 7, managerId: "e1", shifts: 1, maxShifts: 1, startAt: "2026-12-31T00:30:01Z", endAt: "2027-01-01T00:29:59Z",
      rates: [{ itemId: "hsd", item: "High speed diesel", rate: "100.00" }], openDay: null });
    server.on("POST", /\/mpump\/days$/, { id: "d1" });
    show(<MpDayStartView />, { "mpump.day": ["VIEW", "CREATE", "EDIT"] });
    expect(await screen.findByText("Past Days Records")).toBeTruthy();
    await userEvent.click(await screen.findByRole("button", { name: "New Day Start" }));
    expect((await screen.findByLabelText("EOD Start Time") as HTMLInputElement).value).toContain("06:00:01");
    expect((screen.getByLabelText("Shift Operated in EOD") as HTMLSelectElement).disabled).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: "Start the day" }));
    await waitFor(() => expect(server.mutations().find((c) => c.path.endsWith("/mpump/days"))?.body).toMatchObject({ eodNo: 7, managerId: "e1", shifts: 1, rates: { hsd: "100.00" } }));
  });

  it("says the previous day is open instead of starting another", async () => {
    server.on("GET", /\/mpump\/days\?branch=/, { days: [day("open", "Open")] });
    server.on("GET", /\/mpump\/days\/new\?branch=/, { day: "2027-01-01", eodNo: 8, managerId: "e1", shifts: 1, maxShifts: 1, startAt: "", endAt: "", rates: [], openDay: "2026-12-31" });
    show(<MpDayStartView />, { "mpump.day": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: "New Day Start" }));
    expect(await screen.findByText(/still open/)).toBeTruthy();
  });

  it("reads a charted unit's stocks from its chart and takes typed stocks where there is none", async () => {
    server.on("GET", /\/mpump\/days\?branch=/, { days: [day("open", "Open")] });
    server.on("GET", /\/mpump\/days\/d1\/units$/, { units: [
      { unitId: "u1", code: "TA", name: "Tanker A", kind: "tanker", vehicle: "XX00AA0001", item: "HSD", capacity: "6000.000", hasChart: true, atgTemp: null, atgHeight: null, atgStock: null, dipCm: null, manualStock: null, atgWater: null, density: null, book: "3000.000" },
      { unitId: "u2", code: "TB", name: "Tanker B", kind: "tanker", vehicle: "XX00AA0002", item: "HSD", capacity: "4000.000", hasChart: false, atgTemp: null, atgHeight: null, atgStock: null, dipCm: null, manualStock: null, atgWater: null, density: null, book: "900.000" }] });
    server.on("PUT", /\/mpump\/days\/d1\/units$/, null);
    show(<MpTankPositionView />, { "mpump.day": ["VIEW", "CREATE"] });
    expect((await screen.findByLabelText("Manual stock TA") as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByLabelText("Manual stock TB") as HTMLInputElement).disabled).toBe(false);
    await userEvent.type(screen.getByLabelText("Manual dip TA"), "59.4");
    await userEvent.type(screen.getByLabelText("Morning density TA"), "835");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations().find((c) => c.path.endsWith("/units"))?.body).toMatchObject({ lines: [{ unitId: "u1", dipCm: "59.4", density: "835" }, { unitId: "u2" }] }));
  });

  it("asks for the event and reason when an opening meter differs from the last closing", async () => {
    server.on("GET", /\/mpump\/days\?branch=/, { days: [day("open", "Open")] });
    server.on("GET", /\/mpump\/days\/d1\/meters$/, { meters: [{ unitId: "u1", code: "TA", name: "Tanker A", kind: "tanker", vehicle: "XX00AA0001", item: "HSD", meterCode: "MTR-A", opening: null, carried: "1500.000", event: null, reason: null }] });
    show(<MpMeterReadingView />, { "mpump.day": ["VIEW", "CREATE"] });
    const opening = await screen.findByLabelText("Opening TA") as HTMLInputElement;
    expect(opening.value).toBe("1500.000");
    expect(screen.queryByLabelText("Event TA")).toBeNull();
    await userEvent.clear(opening);
    await userEvent.type(opening, "0");
    expect(screen.getByLabelText("Event TA")).toBeTruthy();
  });

  it("keeps the MIS of a closed day locked", async () => {
    server.on("GET", /\/mpump\/days\?branch=/, { days: [day("closed", "Closed")] });
    server.on("GET", /\/mpump\/days\/d1\/mis$/, { roCode: "RO-SYN-1", roName: "Synthetic", day: "2026-12-31", eodNo: 7, status: "closed", narration: "Done", remark: null,
      products: [{ item: "HSD", previousDaySale: "295.000", openingStock: "4865.000", openingFrom: "tank position", rate: "100.00" }] });
    show(<MpMisView />, { "mpump.day": ["VIEW", "EDIT"] });
    expect(((await screen.findByLabelText("Narration")) as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByText("295.000")).toBeTruthy();
  });
});

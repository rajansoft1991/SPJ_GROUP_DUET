/**
 * Fixed Pump Day-level Correction Mode (Rajan's yes of 31 Dec 2026), on synthetic data: Past Days
 * Records shows each day's state, reopens the latest closed day for correction with a reason, lets a
 * day in correction be corrected, shows its history, and the Daily Update screens unlock for it.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import type { Action } from "@/lib/types";
import { dayEditable, dayStateOf } from "./daily";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({ useParams: () => ({}), useSearchParams: () => new URLSearchParams() }));
const { DayStartView, DailyMisView } = await import("./daily");

const day = (id: string, d: string, status: string, state: string, round = 0) => ({
  id, day: d, status, state, correctionRound: round, openedBy: "Synthetic admin", openedAt: "2026-12-30T00:30:00Z", closedBy: status === "open" ? null : "Synthetic admin",
  closedAt: null, shifts: [{ id: "s1", no: 1, status: "closed" }], ref: "DU-1", eodNo: 11, managerId: "e1", manager: "Synthetic day manager", startAt: null, endAt: null,
  shiftsPlanned: 1, rates: [], updatedBy: null, updatedAt: null,
});

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
  server.otherwise({ staff: [], options: [], products: [], roCode: "R1", roName: "Synthetic RO", day: "2026-12-30", narration: "", remark: "", corrections: [] });
});

function show(view: ReactNode, permissions: Record<string, Action[]>) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["pump"], permissions }) }}>
        {view}
      </Harness>
    </QueryClientProvider>,
  );
}

describe("Day-level Correction Mode", () => {
  it("names each day's state and which days may be changed", () => {
    expect(dayStateOf({ status: "open" })).toBe("Open");
    expect(dayStateOf({ status: "correction" })).toBe("Correction");
    expect(dayStateOf({ status: "closed", state: "Reclosed" })).toBe("Reclosed");
    expect(dayEditable({ status: "correction" })).toBe(true);
    expect(dayEditable({ status: "closed" })).toBe(false);
  });

  it("reopens only the latest closed day, with a reason", async () => {
    server.on("GET", /\/pump\/days\?branch=/, { days: [day("d2", "2026-12-30", "closed", "Closed"), day("d1", "2026-12-29", "closed", "Reclosed", 1)] });
    server.on("POST", /\/pump\/days\/d2\/reopen$/, { id: "d2" });
    vi.spyOn(window, "prompt").mockReturnValue("Day manager was named wrong");
    show(<DayStartView />, { "pump.day": ["VIEW", "CREATE", "EDIT", "APPROVE"] });
    const reopen = await screen.findAllByRole("button", { name: "Reopen for correction" });
    expect(reopen).toHaveLength(1);
    expect(screen.getAllByText(/Reclosed/).length).toBeGreaterThan(0);
    await userEvent.click(reopen[0]);
    await waitFor(() => expect(server.mutations().find((c) => c.path.endsWith("/days/d2/reopen"))?.body).toEqual({ reason: "Day manager was named wrong" }));
  });

  it("corrects a day in correction and shows its history", async () => {
    server.on("GET", /\/pump\/days\?branch=/, { days: [day("d2", "2026-12-30", "correction", "Correction", 1)] });
    server.on("GET", /\/pump\/days\/d2\/corrections$/, { state: "Correction", corrections: [{ round: 1, reason: "Day manager was named wrong", openedBy: "Synthetic admin", openedAt: "31 Dec 2026 10:00",
      closedBy: null, closedAt: null, before: { manager: "Synthetic day manager", eodNo: 11, tanks: [{ tank: "T1", manualStock: "4900", atgStock: "4895", density: "830.5" }],
        meters: [{ nozzle: "N1", opening: "1000" }], narration: "Old narration" }, after: null }] });
    show(<DayStartView />, { "pump.day": ["VIEW", "CREATE", "EDIT", "APPROVE"] });
    expect(screen.queryByRole("button", { name: "Reopen for correction" })).toBeNull();
    await userEvent.click(await screen.findByRole("button", { name: "Correct" }));
    expect(await screen.findByText("Day manager was named wrong")).toBeTruthy();
    expect(screen.getByText("In correction")).toBeTruthy();
    // The round's details: tank, meter and MIS before; rates an older record did not keep.
    const detail = document.querySelector('[data-day-round-detail="1"]')!;
    expect(detail.textContent).toContain("T1: manualStock 4900, atgStock 4895, density 830.5");
    expect(detail.textContent).toContain("N1: opening 1000");
    expect(detail.textContent).toContain("Old narration");
    expect(detail.textContent).toContain("not recorded");
  });

  it("keeps the MIS of a closed day locked and opens it in correction", async () => {
    server.on("GET", /\/pump\/days\?branch=/, { days: [day("d2", "2026-12-30", "closed", "Closed")] });
    show(<DailyMisView />, { "pump.day": ["VIEW", "EDIT"] });
    expect(((await screen.findByLabelText("Narration")) as HTMLInputElement).disabled).toBe(true);
  });

  it("opens the MIS of a day in correction", async () => {
    server.on("GET", /\/pump\/days\?branch=/, { days: [day("d2", "2026-12-30", "correction", "Correction", 1)] });
    show(<DailyMisView />, { "pump.day": ["VIEW", "EDIT"] });
    expect(((await screen.findByLabelText("Narration")) as HTMLInputElement).disabled).toBe(false);
  });
});

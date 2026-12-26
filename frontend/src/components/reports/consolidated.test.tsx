/**
 * View 10 Consolidated (Duet D2): each company is read through its own scoped report API, a
 * refusal leaves that figure out and says so, totals add only what was read, and a CSV cell can
 * never run as a formula. Synthetic companies only.
 */
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Harness, me, world } from "@/test/world";

const calls: { path: string; branchId?: string }[] = [];
vi.mock("@/lib/api", () => ({
  api: vi.fn(async (path: string, opts: { branchId?: string } = {}) => {
    calls.push({ path, branchId: opts.branchId });
    const refused = path.startsWith("/c/c-sdct/reports/sales");
    if (refused) throw Object.assign(new Error("forbidden"), { status: 403 });
    const company = path.split("/")[2];
    const amount = company === "c-sdfa" ? "1000.50" : "200.25";
    if (path.includes("ageing")) return { report: { totals: { total: company === "c-sdfa" ? "50.00" : "-10.00" } } };
    return { report: { total: amount, rows: [{ key: "t-mfms", total: amount }] } };
  }),
}));

vi.mock("@/components/reports/shared", async (orig) => {
  const real = await orig<typeof import("./shared")>();
  return { ...real, ReportsPage: ({ children }: { children: React.ReactNode }) => <div>{children}</div> };
});

import { ConsolidatedReportView, inertCell } from "./consolidated";

afterEach(() => {
  cleanup();
  calls.length = 0;
});

describe("consolidated report", () => {
  it("reads each company with its own rights and leaves out what it may not open", async () => {
    const { sdfa, sdct } = world();
    const m = me([sdfa, sdct]);
    const user = userEvent.setup();
    render(
      <Harness m={m} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}>
        <ConsolidatedReportView />
      </Harness>,
    );
    await user.click(screen.getByTestId("cons-company-SDCT"));
    await user.click(screen.getByTestId("cons-run"));
    const table = await screen.findByTestId("consolidated-table");
    // Every request went to that company's own API.
    expect(calls.every((c) => c.path.startsWith("/c/c-sdfa/") || c.path.startsWith("/c/c-sdct/"))).toBe(true);
    expect(within(table).getByText(/Sales not included: you cannot open it here/)).toBeTruthy();
    // Only SDFA's sales were read, so the total is SDFA's alone.
    expect(screen.getByTestId("cons-total-sales").textContent).toBe("1,000.50");
  });

  it("asks each chosen branch through that branch, never the whole company", async () => {
    const { sdfa } = world();
    const user = userEvent.setup();
    render(
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}>
        <ConsolidatedReportView />
      </Harness>,
    );
    await user.click(screen.getByLabelText(/Ranchi \(OVRN\)/));
    await user.click(screen.getByTestId("cons-run"));
    await screen.findByTestId("consolidated-table");
    expect(calls.length).toBeGreaterThan(0);
    expect(calls.every((c) => c.branchId === "b-rn")).toBe(true);
  });

  it("keeps spreadsheet cells as text", () => {
    expect(inertCell("=SUM(A1)")).toBe("'=SUM(A1)");
    expect(inertCell("-10.00")).toBe("'-10.00");
    expect(inertCell("0042")).toBe("0042");
    expect(inertCell('a "b", c')).toBe('"a ""b"", c"');
  });
});

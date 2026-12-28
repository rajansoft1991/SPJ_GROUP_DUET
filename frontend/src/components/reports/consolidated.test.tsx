/**
 * View 10 Consolidated (Duet D2, corrected 27 December 2026): the screen asks the server once for
 * the group with one filter snapshot; a figure the server marks not included is shown as such and
 * never as ₹0; the total says how many are missing; the CSV is fetched from the server with the
 * same snapshot and its key; a spreadsheet cell can never run as a formula. Synthetic companies.
 */
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Harness, me, world } from "@/test/world";

const calls: string[] = [];
const downloads: string[] = [];
const included = (amount: string) => ({ included: true, amount });
const out = { included: false, amount: null, reason: "Not included: you cannot open this report here." };
vi.mock("@/lib/api", async (orig) => {
  const real = await orig<typeof import("@/lib/api")>();
  return {
    ...real,
    api: vi.fn(async (path: string) => {
      calls.push(path);
      return {
        snapshot: { from: "2026-04-01", to: "2026-06-30", typeIds: [], companies: [], key: "k123" },
        lines: [
          { companyId: "c-sdfa", code: "SDFA", name: "SDFA", branchIds: [], sales: included("1000.50"), purchase: included("200.25"), receivable: included("50.00"), payable: included("0.00") },
          { companyId: "c-sdct", code: "SDCT", name: "SDCT", branchIds: [], sales: out, purchase: included("10.00"), receivable: out, payable: included("5.00") },
        ],
        totals: { sales: { amount: "1000.50", missing: 1 }, purchase: { amount: "210.25", missing: 0 }, receivable: { amount: "50.00", missing: 1 }, payable: { amount: "5.00", missing: 0 } },
      };
    }),
  };
});
vi.mock("@/lib/documents", async (orig) => {
  const real = await orig<typeof import("@/lib/documents")>();
  return { ...real, downloadFile: vi.fn(async (path: string) => { downloads.push(path); }) };
});
vi.mock("@/components/reports/shared", async (orig) => {
  const real = await orig<typeof import("./shared")>();
  return { ...real, ReportsPage: ({ children }: { children: React.ReactNode }) => <div>{children}</div> };
});

import { ConsolidatedReportView, inertCell, snapshotQuery } from "./consolidated";

afterEach(() => {
  cleanup();
  calls.length = 0;
  downloads.length = 0;
});

describe("consolidated report", () => {
  it("shows a refused figure as not included, never as zero, and exports the same snapshot", async () => {
    const { sdfa, sdct } = world();
    const user = userEvent.setup();
    render(
      <Harness m={me([sdfa, sdct])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}>
        <ConsolidatedReportView />
      </Harness>,
    );
    await user.click(screen.getByTestId("cons-company-SDCT"));
    await user.click(screen.getByTestId("cons-run"));
    const table = await screen.findByTestId("consolidated-table");
    expect(calls).toHaveLength(1);
    expect(calls[0]).toMatch(/^\/g\/[^/]+\/reports\/consolidated\?/);
    expect(calls[0]).toContain(`c=${sdfa.id}%3A`);
    expect(calls[0]).toContain(`c=${sdct.id}%3A`);
    const row = within(table).getByText("SDCT (SDCT)").closest("tr") as HTMLElement;
    expect(within(row).getAllByText("Not included")).toHaveLength(2);
    const cells = row.querySelectorAll("td[data-included]");
    expect([...cells].map((c) => c.textContent)).toEqual(["Not included", "10.00", "Not included", "5.00"]);
    expect(screen.getByTestId("cons-total-sales").textContent).toBe("1,000.50 (1 not included)");
    // Changing the form after the run does not change what the CSV asks for.
    await user.clear(screen.getByLabelText("From"));
    await user.type(screen.getByLabelText("From"), "2026-05-01");
    await user.click(screen.getByRole("button", { name: "Download CSV" }));
    expect(downloads).toHaveLength(1);
    expect(downloads[0]).toContain("/reports/consolidated/export?from=2026-04-01&to=2026-06-30");
    expect(downloads[0]).toContain("key=k123");
  });

  it("builds one query for a snapshot", () => {
    expect(snapshotQuery({ from: "2026-04-01", to: "2026-06-30", typeIds: ["t1", "t2"], companies: [{ id: "c1", branchIds: ["b1"] }, { id: "c2", branchIds: [] }] })).toBe(
      "from=2026-04-01&to=2026-06-30&types=t1%2Ct2&c=c1%3Ab1&c=c2%3A",
    );
  });

  it("keeps spreadsheet cells as text", () => {
    expect(inertCell("=SUM(A1)")).toBe("'=SUM(A1)");
    expect(inertCell("-10.00")).toBe("'-10.00");
    expect(inertCell("0042")).toBe("0042");
    expect(inertCell('a "b", c')).toBe('"a ""b"", c"');
  });
});

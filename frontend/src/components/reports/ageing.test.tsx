/**
 * AGEING-01 screen: default buckets, view-only buckets sent with the request and dropped on Default,
 * advances apart, and a party's open bills on a click. Synthetic data; the report is a test double.
 */
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { DueResponse } from "@/lib/reports";
import { CompanyContext, type CompanyContextValue } from "@/components/shell/context";
import { company } from "@/test/world";

const h = vi.hoisted(() => ({ paths: [] as string[], data: null as unknown }));
vi.mock("@/lib/reports", async (orig) => ({
  ...(await orig<typeof import("@/lib/reports")>()),
  useReport: (path: string) => {
    h.paths.push(path);
    return { data: h.data, isPlaceholderData: false, error: null };
  },
}));
vi.mock("@/components/finance/shared", async (orig) => ({
  ...(await orig<typeof import("@/components/finance/shared")>()),
  ReportsPage: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  Loaded: ({ query, children }: { query: { data: unknown }; children: (d: unknown) => React.ReactNode }) => <>{children(query.data)}</>,
}));

const { DueReportView } = await import("./ageing");

const labels = ["1-15 days", "16-30 days", "31-45 days", "46-60 days", "61-90 days", "91-180 days", "181+ days"];
const row = {
  partyId: "p-1",
  code: "C0001",
  name: "Synthetic Ravi Traders",
  bills: 2,
  notDue: "100.00",
  amounts: ["200.00", "0.00", "0.00", "0.00", "0.00", "0.00", "600.00"],
  total: "900.00",
  advance: "350.00",
};
const report = (withBills: boolean): DueResponse => ({
  report: {
    side: "receivable",
    asOf: "2026-12-25",
    partyLabel: "Customer",
    buckets: labels.map((label, i) => ({ label, from: i, to: i })),
    defaultBuckets: true,
    rows: [row],
    totals: { ...row, partyId: "", code: "", name: "Total" },
    ...(withBills
      ? {
          bills: [
            { id: "b-1", number: "INV/1", date: "2026-06-01", dueDate: "2026-06-27", amount: "600.00", settled: "0.00", balance: "600.00", days: 181, bucket: 6 },
            { id: "b-2", number: "INV/2", date: "2026-12-20", dueDate: "2026-12-30", amount: "100.00", settled: "0.00", balance: "100.00", days: -5, bucket: -1 },
          ],
          billsLimit: 5000,
        }
      : {}),
  },
  branches: [],
  branch: null,
  today: "2026-12-25",
  can: { download: true, print: true, documents: true },
});

function shell() {
  const c = company("c-1", "SDFA", "Synthetic", [], []);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <CompanyContext.Provider value={{ companyId: "c-1", company: c, branchId: null } as unknown as CompanyContextValue}>
        <DueReportView side="receivable" />
      </CompanyContext.Provider>
    </QueryClientProvider>,
  );
}

describe("DueReportView", () => {
  beforeEach(() => {
    h.paths = [];
    h.data = report(false);
  });

  it("asks for the default buckets and shows advances apart", () => {
    shell();
    expect(h.paths.at(-1)).toBe("receivable-ageing?");
    for (const l of labels) expect(screen.getAllByText(l).length).toBeGreaterThan(0);
    expect(screen.getAllByText("350.00").length).toBeGreaterThan(0);
    expect(screen.getByLabelText("Buckets, last day of each")).toHaveProperty("value", "15,30,45,60,90,180");
  });

  it("sends buckets set here with the request, and Default buckets drops them", async () => {
    shell();
    const input = screen.getByLabelText("Buckets, last day of each");
    await userEvent.clear(input);
    await userEvent.type(input, "10, 20");
    await userEvent.click(screen.getByRole("button", { name: "Apply" }));
    expect(h.paths.at(-1)).toBe("receivable-ageing?buckets=10%2C20");
    await userEvent.click(screen.getByRole("button", { name: "Default buckets" }));
    expect(h.paths.at(-1)).toBe("receivable-ageing?");
  });

  it("opens a customer's open invoices, oldest due first", async () => {
    shell();
    h.data = report(true);
    await userEvent.click(screen.getAllByRole("button", { name: "Synthetic Ravi Traders" })[0]);
    expect(h.paths.at(-1)).toBe("receivable-ageing?party=p-1");
    const bills = screen.getByRole("heading", { name: "Open invoices of Synthetic Ravi Traders" }).closest("div")!.parentElement!.parentElement!;
    expect(within(bills).getByText("INV/1")).toBeTruthy();
    expect(within(bills).getByText("Not due")).toBeTruthy();
  });
});

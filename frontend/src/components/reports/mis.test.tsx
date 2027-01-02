/**
 * Duet D3: the MIS shows each month's sales, purchases and spread, and says so where a side is
 * outside the user's rights instead of showing a figure. Synthetic data only.
 */
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("next/navigation", () => ({ useRouter: () => ({ replace: vi.fn() }), usePathname: () => "/x", useSearchParams: () => new URLSearchParams() }));
const { MisReportView } = await import("./mis");

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
});

function show(body: unknown) {
  const { sdfa } = world();
  server.on("GET", /\/reports\/mis/, body);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["reports"], permissions: { "reports.sales": ["VIEW"], "reports.purchase": ["VIEW"] } }) }}>
        <MisReportView />
      </Harness>
    </QueryClientProvider>,
  );
}

describe("MIS by month", () => {
  it("shows sales, purchases and spread", async () => {
    show({ from: "2026-04-01", to: "2026-04-30", sales: true, purchase: true,
      months: [{ month: "2026-04", label: "April 2026", salesTaxable: "450.00", salesDocs: 1, purchaseTaxable: "1000.00", purchaseDocs: 1, spread: "-550.00" }],
      topCustomers: [{ code: "C1", name: "Synthetic customer", taxable: "450.00" }], topItems: [] });
    const row = (await screen.findByText("April 2026")).closest("tr") as HTMLElement;
    expect(row.textContent).toContain("450.00");
    expect(row.textContent).toContain("-550.00");
    expect(screen.getByText("Synthetic customer")).toBeTruthy();
  });

  it("marks a side the user may not see", async () => {
    show({ from: "2026-04-01", to: "2026-04-30", sales: true, purchase: false,
      months: [{ month: "2026-04", label: "April 2026", salesTaxable: "450.00", salesDocs: 1, purchaseTaxable: null, purchaseDocs: null, spread: null }],
      topCustomers: [], topItems: [] });
    const row = (await screen.findByText("April 2026")).closest("tr") as HTMLElement;
    expect(row.textContent).toContain("Not in your rights");
  });
});

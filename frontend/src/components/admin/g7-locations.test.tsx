/**
 * G7-01: every branch location belongs to one company. A new company may start only at an
 * unassigned location, and the Add a branch dialog says that each ticked company gets its own
 * location. Synthetic data only; the API is a test double.
 */
import { render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";
import type { GroupSetup } from "@/lib/admin";
import { CompanyContext, type CompanyContextValue } from "@/components/shell/context";

const h = vi.hoisted(() => ({ call: vi.fn(), refresh: vi.fn(), api: vi.fn() }));
vi.mock("@/lib/admin", async (orig) => ({ ...(await orig<typeof import("@/lib/admin")>()), useAdminCall: () => ({ call: h.call, refresh: h.refresh }) }));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), api: h.api }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }));

const { CompanyDialog, GroupBranchDialog } = await import("./group");

const addr = { line1: "", line2: "", city: "Ranchi", state: "Jharkhand", postalCode: "" };
const setup = {
  group: { id: "g-1", code: "GRP1", name: "Synthetic group" },
  categories: [],
  companies: [{ id: "co-a", code: "ALPH", shortName: "Alpha", status: "active", types: [], locations: [] }],
  locations: [
    {
      id: "loc-owned",
      companyId: "co-a",
      code: "RNCH",
      name: "Alpha Ranchi",
      address: addr,
      companies: [{ companyId: "co-a", shortName: "Alpha", branchId: "b-1", kind: "branch", isActive: true, types: [] }],
    },
    { id: "loc-free", companyId: null, code: "HZBG", name: "Hazaribagh", address: addr, companies: [] },
  ],
  modules: [],
  canEdit: true,
  current: "co-a",
} as unknown as GroupSetup;

function shell(ui: React.ReactNode) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { mutations: { retry: false }, queries: { retry: false } } })}>
      <CompanyContext.Provider value={{ companyId: "co-a" } as CompanyContextValue}>{ui}</CompanyContext.Provider>
    </QueryClientProvider>,
  );
  return screen.getByRole("dialog");
}

describe("G7 company-owned locations", () => {
  it("offers a new company only unassigned locations as its head office", () => {
    const dialog = shell(<CompanyDialog d={setup} onClose={vi.fn()} />);
    const select = within(dialog).getByLabelText("Head office") as HTMLSelectElement;
    const values = Array.from(select.options).map((o) => o.value);
    expect(values).toContain("loc-free");
    expect(values).not.toContain("loc-owned");
    expect(within(dialog).getByRole("group", { name: "Use an unassigned location as head office" })).toBeTruthy();
  });

  it("tells the person that each ticked company gets its own location", () => {
    const dialog = shell(<GroupBranchDialog d={setup} location={null} onClose={vi.fn()} />);
    expect(within(dialog).getByText(/Each ticked company gets its own location/)).toBeTruthy();
  });
});

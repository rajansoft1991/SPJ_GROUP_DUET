/**
 * DAYBOOK-01: the Day Book shows every voucher posted over the period, day by day with each day's
 * debit and credit; documents that post nothing show only behind the switch, in their own section.
 * Synthetic data only; the API is a test double that records each request.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import type { DayBook, DayBookResponse } from "@/lib/finance";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));

// The address holds the filters; this double keeps it, so a change re-renders the screen.
const address = vi.hoisted(() => {
  let search = new URLSearchParams();
  const listeners = new Set<() => void>();
  return {
    get: () => search,
    set(url: string) {
      search = new URLSearchParams(url.split("?")[1] ?? "");
      listeners.forEach((l) => l());
    },
    reset() {
      search = new URLSearchParams();
    },
    subscribe(l: () => void) {
      listeners.add(l);
      return () => listeners.delete(l);
    },
  };
});
vi.mock("next/navigation", async () => {
  const { useSyncExternalStore } = await import("react");
  return {
    useRouter: () => ({ push: vi.fn(), replace: (url: string) => address.set(url), refresh: vi.fn(), back: vi.fn(), prefetch: vi.fn() }),
    useParams: () => ({}),
    usePathname: () => "/",
    useSearchParams: () => useSyncExternalStore(address.subscribe, address.get),
  };
});

const { DayBookView } = await import("./daybook");

const branch = { id: "b1", code: "HOMB", name: "Synthetic Main" };
const entry = (number: string, debit: string, extra = {}) => ({
  id: number, number, source: "manual", type: "Journal voucher", sourceId: null, status: "posted" as const, reversal: false, branch,
  party: "", narration: "Synthetic", debit, credit: debit, ...extra,
});
const book = (extra: Partial<DayBook> = {}): DayBookResponse => ({
  report: {
    from: "2026-12-23", to: "2026-12-24", entries: 3, debit: "2180.00", credit: "2180.00", limited: false, limit: 5000, hideCancelled: false, nonAccounting: false,
    days: [
      { date: "2026-12-23", debit: "1180.00", credit: "1180.00", entries: [entry("HOMBSI2627000001", "1180.00", { type: "Sales invoice", party: "Synthetic Mohan Stores" })] },
      { date: "2026-12-24", debit: "1000.00", credit: "1000.00", entries: [entry("HOMBJV2627000001", "500.00", { status: "cancelled" }), entry("HOMBJV2627000002", "500.00", { reversal: true })] },
    ],
    ...extra,
  },
  branches: [branch], today: "2026-12-24", can: { download: true },
});

let server: ReturnType<typeof installServer>;

function show() {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["finance"], permissions: { "finance.journal": ["VIEW", "DOWNLOAD"] } }) }}>
        <DayBookView />
      </Harness>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  address.reset();
  server = installServer();
});

describe("Day Book", () => {
  it("shows each day's vouchers with the day's totals and the period total", async () => {
    server.on("GET", /\/finance\/day-book/, book());
    show();
    expect(await screen.findByText("HOMBSI2627000001")).toBeTruthy();
    expect(screen.getByText("Sales invoice")).toBeTruthy();
    expect(screen.getByText("Synthetic Mohan Stores")).toBeTruthy();
    expect(screen.getByText(/Journal voucher · Cancelled/)).toBeTruthy();
    expect(screen.getByText("Reversal of a journal voucher")).toBeTruthy();
    expect(screen.getAllByText("Day total")).toHaveLength(2);
    expect(screen.getByText("Total of 3 vouchers")).toBeTruthy();
    expect(screen.getAllByText("2,180.00")).toHaveLength(2);
    expect(screen.queryByText("Documents that post nothing")).toBeNull();
    expect(server.mutations()).toHaveLength(0);
  });

  it("asks for documents that post nothing only when the switch is on, and shows them apart", async () => {
    server.on("GET", /\/finance\/day-book\?.*nonAccounting=1/, book({
      nonAccounting: true, orderKinds: ["sales_order"],
      orders: [{ id: "o1", date: "2026-12-24", number: "HOMBSO2627000001", kind: "sales_order", type: "Sales order", party: "Synthetic Mohan Stores", branch, total: "900.00" }],
    }));
    server.on("GET", /\/finance\/day-book/, book());
    show();
    await screen.findByText("HOMBSI2627000001");
    expect(server.calls.some((c) => c.path.includes("nonAccounting"))).toBe(false);
    await userEvent.click(screen.getByLabelText("Show documents that post nothing"));
    const section = await screen.findByRole("region", { name: "Documents that post nothing" });
    expect(within(section).getByText("HOMBSO2627000001").closest("a")?.getAttribute("href")).toMatch(/sales\/orders\/o1$/);
    expect(within(section).getByText("900.00")).toBeTruthy();
    await waitFor(() => expect(server.calls.some((c) => c.path.includes("nonAccounting=1"))).toBe(true));
  });

  it("opens on today and offers the voucher lists' presets, without All Dates", async () => {
    server.on("GET", /\/finance\/day-book/, book());
    show();
    await screen.findByText("HOMBSI2627000001");
    const today = server.calls.find((c) => c.path.includes("day-book"))!.path;
    const [, from, to] = /from=([\d-]+)&to=([\d-]+)/.exec(today)!;
    expect(from).toBe(to);
    const period = screen.getByLabelText("Period") as HTMLSelectElement;
    expect([...period.options].map((o) => o.value)).not.toContain("all");
    await userEvent.selectOptions(period, "fy");
    await waitFor(() => expect(server.calls.some((c) => /day-book\?from=\d{4}-04-01&to=/.test(c.path))).toBe(true));
    await userEvent.click(screen.getByRole("button", { name: "Today" }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Today" })).toBeNull());
  });

  it("says when the period has too many vouchers", async () => {
    server.on("GET", /\/finance\/day-book/, book({ limited: true }));
    show();
    expect(await screen.findByText("Only the first vouchers are shown")).toBeTruthy();
  });

  it("says when the documents that post nothing pass their own limit", async () => {
    server.on("GET", /\/finance\/day-book\?.*nonAccounting=1/, book({
      nonAccounting: true, orderKinds: ["sales_order"], ordersLimited: true, ordersLimit: 5000,
      orders: [{ id: "o1", date: "2026-12-24", number: "HOMBSO2627000001", kind: "sales_order", type: "Sales order", party: "Synthetic Mohan Stores", branch, total: "900.00" }],
    }));
    server.on("GET", /\/finance\/day-book/, book());
    show();
    await screen.findByText("HOMBSI2627000001");
    await userEvent.click(screen.getByLabelText("Show documents that post nothing"));
    const section = await screen.findByRole("region", { name: "Documents that post nothing" });
    expect(await within(section).findByText("Only the first documents are shown")).toBeTruthy();
    expect(within(section).getByText(/more than 5000 quotations and orders/)).toBeTruthy();
  });
});

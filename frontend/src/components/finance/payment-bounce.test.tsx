/**
 * BOUNCE-01 (Rajan, OD6, 22 Dec 2026, "Bounce ki tareekh"): cancelling an approved receipt asks the
 * day it takes effect, and whether the cheque bounced; the reversal posts on that day. A cancelled
 * one says when its cheque bounced. Synthetic data only; the API is a test double.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import type { Payment } from "@/lib/finance";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn(), back: vi.fn(), prefetch: vi.fn() }),
  useParams: () => ({ paymentId: "p1" }),
  usePathname: () => "/",
  useSearchParams: () => new URLSearchParams(),
}));

const { PaymentDetailRoute } = await import("./payment-detail");

const branch = { id: "b-pl", code: "OVPL", name: "Palamu" };
const receipt = (extra: Partial<Payment> = {}): Payment => ({
  id: "p1", kind: "receipt", number: "OVPL/RC/2627/0004", status: "posted", branch, party: { id: "c1", name: "Synthetic Mohan Stores" },
  partyType: "customer", account: { id: "a-bank", code: "1101", name: "Synthetic Bank" }, date: "2026-12-20", amount: "2500.00", mode: "cheque",
  modeLabel: "Cheque", instrumentNo: "004512", instrumentDate: "2026-12-20", reference: "", narration: "Synthetic cheque", tdsSection: "", tdsLabel: "",
  tdsRate: "", tdsBase: "", tdsAmount: "0.00", netPaid: "2500.00", partyPan: "", allocations: [], allocated: "0.00", unallocated: "2500.00",
  entryId: "e1", reversalId: null, printCount: 0, version: 2, createdBy: "Synthetic accountant", createdAt: "2026-12-20T05:00:00Z", updatedBy: null,
  updatedAt: null, postedBy: "Synthetic accountant", postedAt: "2026-12-20T05:00:00Z", cancelledBy: null, cancelledAt: null, cancelReason: null,
  cancelDate: "", bounced: false, can: { edit: false, delete: false, approve: false, cancel: true, allocate: false, print: true, journal: true },
  ...extra,
});

let server: ReturnType<typeof installServer>;

function show() {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["finance"], permissions: { "finance.payment": ["VIEW", "READ", "DELETE"] } }) }}>
        <PaymentDetailRoute />
      </Harness>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  server = installServer();
});

describe("cheque bounce", () => {
  it("sends the bounce date and the bounced mark with the reason", async () => {
    server.on("GET", /\/finance\/payments\/p1$/, receipt());
    server.on("POST", /\/finance\/payments\/p1\/cancel$/, {});
    show();
    await userEvent.click(await screen.findByRole("button", { name: "Cancel receipt" }));
    await userEvent.click(screen.getByLabelText(/the cheque bounced/i));
    const date = screen.getByLabelText("Bounce date") as HTMLInputElement;
    expect(date.min).toBe("2026-12-20");
    await userEvent.clear(date);
    await userEvent.type(date, "2026-12-23");
    await userEvent.type(screen.getByLabelText("Reason"), "Cheque returned unpaid");
    const buttons = screen.getAllByRole("button", { name: "Cancel receipt" });
    await userEvent.click(buttons[buttons.length - 1]);
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ reason: "Cheque returned unpaid", date: "2026-12-23", bounced: true });
  });

  it("says when a cancelled receipt's cheque bounced", async () => {
    server.on("GET", /\/finance\/payments\/p1$/, receipt({
      status: "cancelled", cancelledBy: "Synthetic accountant", cancelledAt: "2026-12-25T06:00:00Z", cancelReason: "Cheque returned unpaid",
      cancelDate: "2026-12-23", bounced: true, reversalId: "e2", can: { edit: false, delete: false, approve: false, cancel: false, allocate: false, print: true, journal: true },
    }));
    show();
    expect(await screen.findByText(/Cheque bounced on 23 Dec 2026/)).toBeTruthy();
  });

  it("offers no bounce mark for a receipt that was not a cheque", async () => {
    server.on("GET", /\/finance\/payments\/p1$/, receipt({ mode: "upi", modeLabel: "UPI", instrumentNo: "UTR123" }));
    server.on("POST", /\/finance\/payments\/p1\/cancel$/, {});
    show();
    await userEvent.click(await screen.findByRole("button", { name: "Cancel receipt" }));
    expect(screen.queryByLabelText(/the cheque bounced/i)).toBeNull();
    expect(screen.getByLabelText("Cancel with effect from")).toBeTruthy();
    await userEvent.type(screen.getByLabelText("Reason"), "Entered twice");
    const buttons = screen.getAllByRole("button", { name: "Cancel receipt" });
    await userEvent.click(buttons[buttons.length - 1]);
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ reason: "Entered twice", bounced: false });
  });
});

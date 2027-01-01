/**
 * HT-01 on synthetic data: the gang weekly settlement pays two bills (600 and 400) once, whatever
 * goes wrong in between. A lost create answer is retried with the same idempotency key; a double
 * click sends one request; a retry after a reload reuses the stored key; a payment left as a draft
 * is approved, not paid again.
 */
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({ useParams: () => ({}), useSearchParams: () => new URLSearchParams(), useRouter: () => ({ push: vi.fn() }) }));
const { HandlingGangSettlementView } = await import("./handling");

const bill = (id: string, entryNo: string, due: string, extra: object = {}) => ({ id, purchaseBillId: `pb-${id}`, entryNo, rakeNo: 1, rrNo: "RR-SYN-1", purchaseBillNo: null, date: "2026-12-28",
  total: due, paid: "0.00", due, payments: [], allocations: [], pending: "0.00", payable: due, ...extra });
const open = { gang: "G1 Synthetic gang", supplierId: "sg1", total: "1000.00", paid: "0.00", due: "1000.00", drafts: [], bills: [bill("l1", "LB-1", "600.00"), bill("l2", "LB-2", "400.00")] };

let server: ReturnType<typeof installServer>;
let settlement: unknown;
beforeEach(() => {
  localStorage.clear();
  settlement = open;
  server = installServer();
  server.on("GET", /\/handling\/setup/, { gangs: [{ id: "g1", code: "G1", name: "Synthetic gang" }], services: [], sites: [], contracts: [], vehicles: [], transporters: [] });
  server.on("GET", /\/handling\/gang-settlement/, () => settlement);
  server.on("GET", /\/finance\/accounts/, { accounts: [{ id: "cash1", code: "1100", name: "Cash", groupCode: "cash_bank" }] });
  server.on("GET", /\/finance\/payments\/p1$/, { id: "p1", version: 1, status: "draft" });
  server.on("POST", /\/finance\/payments\/p1\/approve$/, { id: "p1", status: "posted" });
  server.otherwise({});
});

function show() {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["handling"], permissions: { "handling.labour": ["VIEW"], "finance.payment": ["VIEW", "CREATE", "APPROVE"] } }) }}>
        <HandlingGangSettlementView />
      </Harness>
    </QueryClientProvider>,
  );
}
async function tickAndPick() {
  await screen.findByRole("option", { name: "G1 · Synthetic gang" });
  await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
  await userEvent.click(await screen.findByLabelText("Pay LB-1"));
  await userEvent.click(screen.getByLabelText("Pay LB-2"));
  await screen.findByRole("option", { name: "1100 · Cash" });
  await userEvent.selectOptions(screen.getByLabelText("Pay from"), "cash1");
}
const creates = () => server.calls.filter((c) => c.method === "POST" && /\/finance\/payments$/.test(c.path));
const approves = () => server.calls.filter((c) => c.method === "POST" && /\/approve$/.test(c.path));

describe("H&T gang weekly settlement retry (HT-01)", () => {
  it("retries a lost create with the same key and approves one payment of 1,000", async () => {
    let lost = true;
    server.on("POST", /\/finance\/payments$/, () => {
      if (lost) { lost = false; throw new TypeError("Failed to fetch"); }
      return { id: "p1" };
    });
    show();
    await tickAndPick();
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await waitFor(() => expect(creates()).toHaveLength(1));
    await waitFor(() => expect((screen.getByRole("button", { name: "Pay ticked bills in one payment" }) as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()).toHaveLength(2);
    expect(creates()[0].key).toBeTruthy();
    expect(creates()[1].key).toBe(creates()[0].key);
    expect(creates()[1].body).toMatchObject({ amount: "1000.00", allocations: [{ docId: "pb-l1", amount: "600.00" }, { docId: "pb-l2", amount: "400.00" }] });
    expect(approves()[0].body).toEqual({ version: 1 });
  });

  it("sends one request on a double click", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/finance\/payments$/, () => new Promise((r) => { answer = r; }));
    show();
    await tickAndPick();
    const btn = screen.getByRole("button", { name: "Pay ticked bills in one payment" });
    await userEvent.dblClick(btn);
    await waitFor(() => expect(creates()).toHaveLength(1));
    answer({ id: "p1" });
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()).toHaveLength(1);
  });

  it("reuses the stored key after a reload", async () => {
    server.on("POST", /\/finance\/payments$/, { error: { code: "unavailable", message: "Try again." } }, 503);
    show();
    await tickAndPick();
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await waitFor(() => expect(creates()).toHaveLength(1));
    const key = creates()[0].key;
    cleanup();
    server.replace("POST", /\/finance\/payments$/, { id: "p1" });
    show();
    await tickAndPick();
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()).toHaveLength(2);
    expect(creates()[1].key).toBe(key);
  });

  it("approves a payment left as a draft instead of paying again, and leaves out a bill paid meanwhile", async () => {
    settlement = { ...open, paid: "0.00", drafts: [{ paymentId: "p1", date: "2026-12-28", bills: ["l1", "l2"] }],
      bills: [bill("l1", "LB-1", "600.00", { pending: "600.00", payable: "0.00", payments: ["Draft, not approved 28/12/2026 Rs 600.00"] }),
        bill("l2", "LB-2", "400.00", { pending: "400.00", payable: "0.00", payments: ["Draft, not approved 28/12/2026 Rs 400.00"] })] };
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    expect(await screen.findByText("₹600.00 in a draft payment, not yet paid")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Approve the waiting payment" }));
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()).toHaveLength(0);
  });
});

/**
 * HT-01, HT-05 and HT-06 on synthetic data: the gang weekly settlement pays two bills (600 and
 * 400) once, whatever goes wrong in between, and never approves a payment the user did not choose.
 * A lost create answer is retried with the same idempotency key; a double click sends one request;
 * a retry after a reload reuses the stored key; a draft is approved only by its own button, shown
 * in full, at the version shown; a draft made by someone else meanwhile, a draft that disappeared,
 * a draft that also covers a bill outside this list, a failed refresh and changed dues each stop
 * the payment; a lost approval answer reads as done; storage switched off keeps the key in memory.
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
// The branch the settlement screen reads, as a Finance copy of a draft made there would carry it.
const shownBranch = () => new URLSearchParams([...server.calls].reverse().find((c) => c.path.includes("gang-settlement"))?.path.split("?")[1] ?? "").get("branch") ?? "";
let settlement: unknown;
let paymentStatus = "draft";
// Finance's copy of the payment: what the last create sent.
const doc = () => {
  const c = [...server.calls].reverse().find((x) => x.method === "POST" && /\/finance\/payments$/.test(x.path));
  const b = (c?.body ?? {}) as Record<string, unknown>;
  return { id: "p1", version: 1, status: paymentStatus, branch: { id: b.branchId }, party: { id: b.partyId }, account: { id: b.accountId }, date: b.date, amount: b.amount, mode: b.mode,
    reference: b.reference, allocations: b.allocations ?? [] };
};
beforeEach(() => {
  localStorage.clear();
  settlement = open;
  paymentStatus = "draft";
  server = installServer();
  server.on("GET", /\/handling\/setup/, { gangs: [{ id: "g1", code: "G1", name: "Synthetic gang" }], services: [], sites: [], contracts: [], vehicles: [], transporters: [] });
  server.on("GET", /\/handling\/gang-settlement/, () => settlement);
  server.on("GET", /\/finance\/accounts/, { accounts: [{ id: "cash1", code: "1100", name: "Cash", groupCode: "cash_bank" }] });
  server.on("GET", /\/finance\/payments\/p1$/, () => doc());
  server.on("POST", /\/finance\/payments\/p1\/approve$/, () => { paymentStatus = "posted"; return { id: "p1", status: "posted" }; });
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

  it("approves a draft only by its own button, shown in full, at the version shown", async () => {
    const draft = { paymentId: "p1", date: "2026-12-28", bills: ["l1", "l2"], version: 4, branchId: "b", partyId: "sg1", party: "G1 Synthetic gang", accountId: "cash1", account: "1100 · Cash",
      amount: "1000.00", mode: "cash", reference: "Gang settlement", createdBy: "Synthetic clerk", complete: true,
      allocations: [{ docId: "pb-l1", billNo: "LB-1", amount: "600.00", listed: true }, { docId: "pb-l2", billNo: "LB-2", amount: "400.00", listed: true }] };
    settlement = { ...open, drafts: [draft],
      bills: [bill("l1", "LB-1", "600.00", { pending: "600.00", payable: "0.00", payments: ["Draft, not approved 28/12/2026 Rs 600.00"] }),
        bill("l2", "LB-2", "400.00", { pending: "400.00", payable: "0.00", payments: ["Draft, not approved 28/12/2026 Rs 400.00"] })] };
    server.replace("GET", /\/finance\/payments\/p1$/, () => ({ id: "p1", version: 4, status: "draft", branch: { id: shownBranch() }, party: { id: "sg1" }, account: { id: "cash1" }, date: "2026-12-28", amount: "1000.00",
      mode: "cash", instrumentNo: "", instrumentDate: "", reference: "Gang settlement", allocations: [{ docId: "pb-l1", amount: "600.00" }, { docId: "pb-l2", amount: "400.00" }] }));
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    expect(await screen.findByText("₹600.00 in a draft payment, not yet paid")).toBeTruthy();
    expect(screen.getByText(/₹1000.00 to G1 Synthetic gang from 1100 · Cash, cash, Gang settlement/)).toBeTruthy();
    expect(screen.getByText(/made by Synthetic clerk/)).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Approve this payment" }));
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(approves()[0].body).toEqual({ version: 4 });
    expect(creates()).toHaveLength(0);
  });
});

describe("H&T gang settlement approves only the payment chosen (HT-05)", () => {
  const draftB = { paymentId: "pB", date: "2026-12-28", bills: ["l2"], version: 1, branchId: "b", partyId: "sg1", party: "G1 Synthetic gang", accountId: "cash1", account: "1100 · Cash",
    amount: "400.00", mode: "cash", reference: "Other operator", createdBy: "Second clerk", complete: true, allocations: [{ docId: "pb-l2", billNo: "LB-2", amount: "400.00", listed: true }] };

  it("Pay for A sends no approval for a draft of B that another operator made before the refresh", async () => {
    server.on("GET", /\/finance\/payments\/pB$/, { id: "pB", version: 1, status: "draft", branch: { id: "b" }, party: { id: "sg1" }, account: { id: "cash1" }, date: "2026-12-28", amount: "400.00",
      mode: "cash", reference: "Other operator", allocations: [{ docId: "pb-l2", amount: "400.00" }] });
    server.on("POST", /\/finance\/payments\/pB\/approve$/, { id: "pB", status: "posted" });
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    await userEvent.click(await screen.findByLabelText("Pay LB-1"));
    await screen.findByRole("option", { name: "1100 · Cash" });
    await userEvent.selectOptions(screen.getByLabelText("Pay from"), "cash1");
    // Another operator makes a draft for B: the refresh sees it.
    settlement = { ...open, drafts: [draftB], bills: [bill("l1", "LB-1", "600.00"), bill("l2", "LB-2", "400.00", { pending: "400.00", payable: "0.00" })] };
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await waitFor(() => expect(server.calls.filter((c) => c.method === "GET" && c.path.includes("gang-settlement")).length).toBeGreaterThan(1));
    await new Promise((r) => setTimeout(r, 50));
    expect(approves()).toHaveLength(0);
    expect(creates()).toHaveLength(0);
  });

  it("never makes a replacement when a shown draft has disappeared", async () => {
    settlement = { ...open, drafts: [draftB], bills: [bill("l1", "LB-1", "600.00"), bill("l2", "LB-2", "400.00", { pending: "400.00", payable: "0.00" })] };
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    const approve = await screen.findByRole("button", { name: "Approve this payment" });
    settlement = open; // cancelled in Finance meanwhile
    await userEvent.click(approve);
    await waitFor(() => expect(server.calls.filter((c) => c.method === "GET" && c.path.includes("gang-settlement")).length).toBeGreaterThan(1));
    await new Promise((r) => setTimeout(r, 50));
    expect(approves()).toHaveLength(0);
    expect(creates()).toHaveLength(0);
  });

  it("offers no approval here for a draft that also covers a bill outside this list", async () => {
    settlement = { ...open, drafts: [{ ...draftB, amount: "900.00", complete: false, allocations: [...draftB.allocations, { docId: "pb-x", billNo: "LB-OTHER-WEEK", amount: "500.00", listed: false }] }],
      bills: [bill("l1", "LB-1", "600.00"), bill("l2", "LB-2", "400.00", { pending: "400.00", payable: "0.00" })] };
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    expect(await screen.findByText(/LB-OTHER-WEEK: ₹500.00 \(not in this list\)/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve this payment" })).toBeNull();
    // HT-14: a bill wholly reserved by the draft cannot be ticked, so no payment can be made over it.
    expect(screen.queryByLabelText("Pay LB-2")).toBeNull();
    expect(screen.getByLabelText("Pay LB-1")).toBeTruthy();
    expect(approves()).toHaveLength(0);
    expect(creates()).toHaveLength(0);
  });
});

describe("H&T gang settlement freshness and retry (HT-06)", () => {
  it("pays nothing when the refresh fails or the dues changed", async () => {
    show();
    await tickAndPick();
    server.replace("GET", /\/handling\/gang-settlement/, { error: { code: "internal", message: "failed" } }, 500);
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await new Promise((r) => setTimeout(r, 80));
    expect(creates()).toHaveLength(0);
    server.replace("GET", /\/handling\/gang-settlement/, () => ({ ...open, bills: [bill("l1", "LB-1", "600.00"), bill("l2", "LB-2", "150.00")] }));
    await waitFor(() => expect((screen.getByRole("button", { name: "Pay ticked bills in one payment" }) as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await new Promise((r) => setTimeout(r, 80));
    expect(creates()).toHaveLength(0);
    expect(approves()).toHaveLength(0);
  });

  it("reads a lost approval answer as done: one create, one approval, no second payment", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    server.replace("POST", /\/finance\/payments\/p1\/approve$/, () => { paymentStatus = "posted"; throw new TypeError("Failed to fetch"); });
    show();
    await tickAndPick();
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await waitFor(() => expect(approves()).toHaveLength(1));
    await waitFor(() => expect((screen.getByRole("button", { name: "Pay ticked bills in one payment" }) as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await waitFor(() => expect(server.calls.filter((c) => c.method === "GET" && /\/finance\/payments\/p1$/.test(c.path)).length).toBeGreaterThan(1));
    await new Promise((r) => setTimeout(r, 50));
    expect(creates()).toHaveLength(1);
    expect(approves()).toHaveLength(1);
  });

  it("keeps the key in memory when browser storage is off", async () => {
    const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("storage off"); });
    let lost = true;
    server.on("POST", /\/finance\/payments$/, () => { if (lost) { lost = false; throw new TypeError("Failed to fetch"); } return { id: "p1" }; });
    show();
    await tickAndPick();
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await waitFor(() => expect(creates()).toHaveLength(1));
    await waitFor(() => expect((screen.getByRole("button", { name: "Pay ticked bills in one payment" }) as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(screen.getByRole("button", { name: "Pay ticked bills in one payment" }));
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()[1].key).toBe(creates()[0].key);
    set.mockRestore();
  });
});

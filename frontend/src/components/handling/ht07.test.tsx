/**
 * HT-07 on synthetic data: Pay never resumes an older selection. After bill A's payment was made and
 * its approval answer lost, ticking bill B and pressing Pay approves nothing and makes nothing; the
 * earlier payment is finished only by "Resume previous payment", which approves exactly A's payment.
 * An intent stored by another operator is never resumed. A lost create for A, then A and B ticked,
 * makes nothing until the earlier one is resumed or forgotten; then A and B are one payment of 1,000.
 * HT-08: an answer without Finance details shows amounts and "waits for approval", and no Pay.
 */
import { render, screen, waitFor } from "@testing-library/react";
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
const { toast } = await import("sonner");

const bill = (id: string, entryNo: string, due: string, extra: object = {}) => ({ id, purchaseBillId: `pb-${id}`, entryNo, rakeNo: 1, rrNo: "RR-SYN-1", purchaseBillNo: null, date: "2026-12-28",
  total: due, paid: "0.00", due, payments: [], allocations: [], pending: "0.00", payable: due, ...extra });
const open = { gang: "G1 Synthetic gang", supplierId: "sg1", total: "1000.00", paid: "0.00", due: "1000.00", drafts: [], bills: [bill("l1", "LB-1", "600.00"), bill("l2", "LB-2", "400.00")] };

let server: ReturnType<typeof installServer>;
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
async function tick(...bills: string[]) {
  await screen.findByRole("option", { name: "G1 · Synthetic gang" });
  await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
  for (const b of bills) await userEvent.click(await screen.findByLabelText(`Pay ${b}`));
  await screen.findByRole("option", { name: "1100 · Cash" });
  await userEvent.selectOptions(screen.getByLabelText("Pay from"), "cash1");
}
const payBtn = () => screen.getByRole("button", { name: "Pay ticked bills in one payment" }) as HTMLButtonElement;
const creates = () => server.calls.filter((c) => c.method === "POST" && /\/finance\/payments$/.test(c.path));
const approves = () => server.calls.filter((c) => c.method === "POST" && /\/approve$/.test(c.path));


describe("H&T gang settlement never resumes an older selection (HT-07)", () => {
  it("does not approve A's payment when B is ticked; Resume previous payment approves exactly A", async () => {
    let lostApproval = true;
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    server.replace("POST", /\/finance\/payments\/p1\/approve$/, () => { if (lostApproval) { lostApproval = false; throw new TypeError("Failed to fetch"); } paymentStatus = "posted"; return { id: "p1" }; });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()[0].body).toMatchObject({ amount: "600.00", allocations: [{ docId: "pb-l1", amount: "600.00" }] });
    await waitFor(() => expect(payBtn().disabled).toBe(false));
    // The user now ticks B only and presses Pay.
    await userEvent.click(screen.getByLabelText("Pay LB-1"));
    await userEvent.click(screen.getByLabelText("Pay LB-2"));
    await userEvent.click(payBtn());
    await new Promise((r) => setTimeout(r, 300));
    await waitFor(() => expect(payBtn().disabled).toBe(false));
    // Nothing was approved or made for B, and A's payment was not approved from Pay.
    expect(approves()).toHaveLength(1);
    expect(creates()).toHaveLength(1);
    expect(vi.mocked(toast.error)).toHaveBeenCalledWith(expect.stringContaining("not the one ticked now"));
    // Resume previous payment finishes exactly A's payment, once.
    await userEvent.click(await screen.findByRole("button", { name: "Resume previous payment" }));
    await waitFor(() => expect(approves()).toHaveLength(2));
    expect(approves()[1].path).toMatch(/\/finance\/payments\/p1\/approve$/);
    expect(creates()).toHaveLength(1);
    await waitFor(() => expect(screen.queryByRole("button", { name: "Resume previous payment" })).toBeNull());
  });

  it("never resumes an intent stored by another operator", async () => {
    const { sdfa } = world();
    // Stored under this screen's key but made by operator u2: it must not be resumed by u1.
    localStorage.setItem(`handling.gang-pay.${sdfa.id}.u1.${""}.g1.x.y`, JSON.stringify({ sig: "s", key: "k-u2", paymentId: "p-u2", actor: "u2" }));
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    show();
    await tick("LB-1", "LB-2");
    await userEvent.click(payBtn());
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()).toHaveLength(1);
    expect(creates()[0].key).not.toBe("k-u2");
    expect(server.calls.some((c) => c.path.includes("p-u2"))).toBe(false);
    expect(screen.queryByRole("button", { name: "Resume previous payment" })).toBeNull();
  });

  it("after a lost create for A, A and B ticked make nothing until the earlier one is forgotten; then one payment of 1,000", async () => {
    let n = 0;
    server.on("POST", /\/finance\/payments$/, () => { n += 1; if (n === 1) throw new TypeError("Failed to fetch"); return { id: "p1" }; });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(creates()).toHaveLength(1));
    await waitFor(() => expect(payBtn().disabled).toBe(false));
    await userEvent.click(screen.getByLabelText("Pay LB-2"));
    await userEvent.click(payBtn());
    expect(await screen.findByRole("button", { name: "Resume previous payment" })).toBeTruthy();
    expect(creates()).toHaveLength(1);
    expect(approves()).toHaveLength(0);
    expect(screen.getByText(/1 bill, ₹600.00/)).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Forget it" }));
    await userEvent.click(payBtn());
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()).toHaveLength(2);
    expect(creates()[1].key).not.toBe(creates()[0].key);
    expect(creates()[1].body).toMatchObject({ amount: "1000.00", allocations: [{ docId: "pb-l1", amount: "600.00" }, { docId: "pb-l2", amount: "400.00" }] });
  });
});

describe("H&T gang settlement shows Finance's details by right (HT-08)", () => {
  it("shows a labour-only answer as amounts and 'waits for approval', with no Pay", async () => {
    settlement = { ...open, financeHidden: true, canPay: false, drafts: [],
      bills: [bill("l1", "LB-1", "600.00", { pending: undefined, payable: undefined, awaiting: true, payments: [] }), bill("l2", "LB-2", "400.00", { pending: undefined, payable: undefined, payments: [] })] };
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    expect(await screen.findByText("A payment waits for approval")).toBeTruthy();
    expect(document.querySelector("[data-finance-hidden]")).not.toBeNull();
    // The user holds Finance approve elsewhere (company grant in this fixture), but not at this branch: no Pay.
    expect(screen.queryByRole("button", { name: "Pay ticked bills in one payment" })).toBeNull();
    expect(document.querySelector("[data-draft-payments]")).toBeNull();
  });
});

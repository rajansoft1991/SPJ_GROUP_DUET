/**
 * HT-11 and HT-12 on synthetic data. HT-11: a draft is this screen's own payment only by identity
 * (its payment id, or the request key the screen sent, answered only to its maker); a draft with equal
 * values made by someone else is never taken for it, in Pay, Resume previous payment or Approve this
 * payment, and nothing is sent beside it. HT-12: a real calendar date, and the branch, gang and week
 * stay as sent while a payment is being made. Earlier notes on HT-09 and HT-10 follow: HT-09: a cheque needs its number (trimmed, at most 40) and may
 * carry its date; both go to Finance, count in the payment's identity, show on drafts and in the
 * earlier payment, and are compared before approval; a change of mode clears them. HT-10: Resume
 * previous payment reads the bills again before it makes or approves anything: a bill paid meanwhile,
 * another draft over its bills or a changed supplier each stop it with their own reason; a draft that
 * is exactly its own payment is not counted against it; the inputs stay as sent while it works.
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
const { HandlingGangSettlementView, resetGangPayMemory } = await import("./handling");
const { toast } = await import("sonner");

const bill = (id: string, entryNo: string, due: string, extra: object = {}) => ({ id, purchaseBillId: `pb-${id}`, entryNo, rakeNo: 1, rrNo: "RR-SYN-1", purchaseBillNo: null, date: "2026-12-28",
  total: due, paid: "0.00", due, payments: [], allocations: [], pending: "0.00", payable: due, ...extra });
const open = { gang: "G1 Synthetic gang", supplierId: "sg1", total: "1000.00", paid: "0.00", due: "1000.00", drafts: [], bills: [bill("l1", "LB-1", "600.00"), bill("l2", "LB-2", "400.00")] };

let server: ReturnType<typeof installServer>;
// The branch the settlement screen reads, as a Finance copy of a draft made there would carry it.
const shownBranch = () => new URLSearchParams([...server.calls].reverse().find((c) => c.path.includes("gang-settlement"))?.path.split("?")[1] ?? "").get("branch") ?? "";
let settlement: unknown;
let paymentStatus = "draft";
let docExtra: Record<string, unknown> = {};
let p7: Record<string, unknown> | null = null;
// Finance's copy of the payment: what the last create sent.
const doc = () => {
  const c = [...server.calls].reverse().find((x) => x.method === "POST" && /\/finance\/payments$/.test(x.path));
  const b = (c?.body ?? {}) as Record<string, unknown>;
  return { id: "p1", version: 1, status: paymentStatus, branch: { id: b.branchId }, party: { id: b.partyId }, account: { id: b.accountId }, date: b.date, amount: b.amount, mode: b.mode,
    instrumentNo: (b.instrumentNo as string) ?? "", instrumentDate: (b.instrumentDate as string) ?? "", reference: b.reference, allocations: b.allocations ?? [], ...docExtra };
};
beforeEach(() => {
  p7 = null;
  localStorage.clear();
  resetGangPayMemory?.();
  settlement = open;
  paymentStatus = "draft";
  docExtra = {};
  vi.clearAllMocks();
  server = installServer();
  server.on("GET", /\/handling\/setup/, { gangs: [{ id: "g1", code: "G1", name: "Synthetic gang" }], services: [], sites: [], contracts: [], vehicles: [], transporters: [] });
  server.on("GET", /\/handling\/gang-settlement/, () => settlement);
  server.on("GET", /\/finance\/accounts/, { accounts: [{ id: "cash1", code: "1100", name: "Cash", groupCode: "cash_bank" }] });
  server.on("GET", /\/finance\/payments\/p1$/, () => doc());
  server.on("GET", /\/finance\/payments\/p7$/, () => ({ ...doc(), id: "p7", ...(p7 ?? {}) }));
  server.on("POST", /\/finance\/payments\/p7\/approve$/, { id: "p7", status: "posted" });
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
const errs = () => vi.mocked(toast.error).mock.calls.map((c) => String(c[0]));
const draft = (extra: object) => ({ paymentId: "p9", date: "2026-12-30", bills: ["l1"], version: 1, branchId: "b1", partyId: "sg1", party: "Synthetic gang", accountId: "cash1", account: "1100 · Cash",
  amount: "600.00", mode: "cash", instrumentNo: "", instrumentDate: "", reference: "Someone else's", createdBy: "Synthetic clerk", allocations: [{ docId: "pb-l1", billNo: "LB-1", amount: "600.00", listed: true }], complete: true, ...extra });


async function lostCreate(bills = ["LB-1"]) {
  server.on("POST", /\/finance\/payments$/, () => { throw new TypeError("Failed to fetch"); });
  show();
  await tick(...bills);
  await userEvent.click(payBtn());
  await waitFor(() => expect(document.querySelector("[data-earlier-payment]")).not.toBeNull());
}
const sentBody = () => creates()[0].body as Record<string, unknown>;
const equalDraft = (extra: object = {}) => draft({ paymentId: "p7", reference: sentBody().reference, createdBy: "Synthetic clerk", ...extra });
const pendingBills = [bill("l1", "LB-1", "600.00", { pending: "600.00", payable: "0.00" }), bill("l2", "LB-2", "400.00")];

describe("H&T payment identity (HT-11)", () => {
  it("Resume: a draft with equal values made by someone else is not this payment; nothing is made or approved", async () => {
    await lostCreate();
    settlement = { ...open, drafts: [equalDraft()], bills: pendingBills };
    server.replace("POST", /\/finance\/payments$/, { id: "p1" });
    await userEvent.click(screen.getByRole("button", { name: "Resume previous payment" }));
    await waitFor(() => expect(errs().some((e) => e.startsWith("Another draft payment (₹600.00, made by Synthetic clerk)"))).toBe(true));
    expect(creates()).toHaveLength(1);
    expect(approves()).toHaveLength(0);
  });

  it("Resume: the draft listed with this screen's request key is approved exactly, with nothing sent again", async () => {
    await lostCreate();
    settlement = { ...open, drafts: [equalDraft({ requestKey: creates()[0].key, createdBy: "Synthetic owner" })], bills: pendingBills };
    await userEvent.click(screen.getByRole("button", { name: "Resume previous payment" }));
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(approves()[0].path).toContain("/finance/payments/p7/approve");
    expect(creates()).toHaveLength(1);
  });

  // The lost create's answer: Finance made a draft (or someone else did) before the screen reads again.
  async function lostCreateWith(drafts: (key: string | null) => object[]) {
    server.on("POST", /\/finance\/payments$/, (c: { key: string | null }) => { settlement = { ...open, drafts: drafts(c.key), bills: pendingBills }; throw new TypeError("Failed to fetch"); });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(document.querySelector("[data-draft-payments]")).not.toBeNull());
  }

  it("Pay again: with an equal draft by someone else over the bill, nothing is sent or approved", async () => {
    await lostCreateWith(() => [draft({ paymentId: "p7", reference: "Gang settlement", createdBy: "Synthetic clerk" })]);
    server.replace("POST", /\/finance\/payments$/, { id: "p1" });
    const before = creates().length;
    vi.mocked(toast.error).mockClear();
    await userEvent.click(payBtn());
    await waitFor(() => expect(errs().length).toBeGreaterThan(0));
    expect(creates()).toHaveLength(before);
    expect(approves()).toHaveLength(0);
  });

  it("Approve this payment: refused while another draft also covers its bill", async () => {
    settlement = { ...open, drafts: [draft({}), draft({ paymentId: "p8", reference: "Second", createdBy: "Another clerk" })], bills: pendingBills };
    server.on("GET", /\/finance\/payments\/p9$/, () => ({ id: "p9", version: 1, status: "draft", branch: { id: shownBranch() }, party: { id: "sg1" }, account: { id: "cash1" }, date: "2026-12-30", amount: "600.00",
      mode: "cash", instrumentNo: "", instrumentDate: "", reference: "Someone else's", allocations: [{ docId: "pb-l1", amount: "600.00" }] }));
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    await screen.findByRole("option", { name: "1100 · Cash" });
    const buttons = await screen.findAllByRole("button", { name: "Approve this payment" });
    await userEvent.click(buttons[0]);
    await waitFor(() => expect(errs().some((e) => e.startsWith("Another draft payment"))).toBe(true));
    expect(approves()).toHaveLength(0);
  });
});

describe("H&T dates and frozen scope (HT-12)", () => {
  it("a cheque date that is not on the calendar is refused and nothing is made", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    show();
    await tick("LB-1");
    await userEvent.selectOptions(screen.getByLabelText("Mode"), "cheque");
    await userEvent.type(screen.getByLabelText("Cheque number"), "CHQ-7");
    const date = screen.getByLabelText("Cheque date") as HTMLInputElement;
    // A date input may not take an impossible date, so it is set as a browser would send it.
    Object.defineProperty(date, "value", { configurable: true, get: () => "2027-02-30", set: () => {} });
    date.dispatchEvent(new Event("input", { bubbles: true }));
    date.dispatchEvent(new Event("change", { bubbles: true }));
    await userEvent.click(payBtn());
    await waitFor(() => expect(errs().some((e) => e.includes("real calendar date"))).toBe(true));
    expect(creates()).toHaveLength(0);
  });

  it("branch, gang and week stay as sent while a payment is being made", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/finance\/payments$/, () => new Promise((r) => { answer = r; }));
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(creates()).toHaveLength(1));
    expect((screen.getByLabelText("Gang") as HTMLSelectElement).disabled).toBe(true);
    expect((screen.getByLabelText("Week from") as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByLabelText("To") as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByLabelText("Branch") as HTMLSelectElement).disabled).toBe(true);
    answer({ id: "p1" });
    await waitFor(() => expect(approves()).toHaveLength(1));
  });
});

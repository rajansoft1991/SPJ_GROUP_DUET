/**
 * HT-17 and HT-18 on synthetic data. HT-17: storage is the record every tab shares: an earlier payment
 * another tab cleared does not come back from this page's memory; a late step for payment A never
 * replaces or erases payment B saved meanwhile; where storage refuses writes, this page's memory keeps
 * the intent; nothing uncertain is approved by itself. HT-18: every approval path ends in one final
 * check against Finance's copy read then: a draft edited since it was shown is refused, a payment made
 * earlier is held to the bills' remaining dues and other drafts before it is approved, and an approved
 * copy that differs from what was checked is reported.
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
const pendingBills = [bill("l1", "LB-1", "600.00", { pending: "600.00", payable: "0.00" }), bill("l2", "LB-2", "400.00")];

const slot = () => Object.keys(localStorage).find((k) => k.startsWith("handling.gang-pay.")) ?? "";
const otherTab = (k: string, v: unknown) => {
  if (v === null) localStorage.removeItem(k); else localStorage.setItem(k, JSON.stringify(v));
  window.dispatchEvent(new StorageEvent("storage", { key: k }));
};

describe("H&T payment recovery across tabs (HT-17)", () => {
  it("an earlier payment cleared in another tab does not come back from memory, and the next Pay is a new payment", async () => {
    await lostCreate();
    const k = slot();
    const first = creates()[0].key;
    otherTab(k, null);
    server.replace("POST", /\/finance\/payments$/, { id: "p1" });
    await userEvent.click(payBtn());
    await waitFor(() => expect(creates()).toHaveLength(2));
    expect(creates()[1].key).not.toBe(first);
  });

  it("a late answer for payment A does not replace or erase payment B saved meanwhile in another tab", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/finance\/payments$/, () => new Promise((r) => { answer = r; }));
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(creates()).toHaveLength(1));
    const k = slot();
    const a = JSON.parse(localStorage.getItem(k) ?? "null");
    const b = { ...a, key: "bbbbbbbb-0000-4000-8000-00000000000b", sig: "other", paymentId: undefined };
    otherTab(k, b);
    answer({ id: "p1" });
    await waitFor(() => expect(errs().some((e) => /set aside or replaced|replaced this one meanwhile/.test(e))).toBe(true));
    expect(JSON.parse(localStorage.getItem(k) ?? "null").key).toBe(b.key);
    expect(approves()).toHaveLength(0);
  });

  it("where storage refuses writes, this page's memory keeps the earlier payment; nothing is approved by itself", async () => {
    const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("QuotaExceededError"); });
    try {
      await lostCreate();
      expect(screen.getByRole("button", { name: "Resume previous payment" })).toBeTruthy();
      await new Promise((r) => setTimeout(r, 50));
      expect(approves()).toHaveLength(0);
    } finally {
      set.mockRestore();
    }
  });
});

describe("H&T final approval check (HT-18)", () => {
  it("a draft edited in Finance since it was shown is not approved", async () => {
    settlement = { ...open, drafts: [draft({ paymentId: "p7", reference: "Gang settlement", version: 4 })], bills: pendingBills };
    p7 = { version: 5, branch: { id: "x" } };
    server.replace("GET", /\/finance\/payments\/p7$/, () => ({ id: "p7", version: 5, status: "draft", branch: { id: shownBranch() }, party: { id: "sg1" }, account: { id: "cash1" }, date: "2026-12-30",
      amount: "600.00", mode: "cash", instrumentNo: "", instrumentDate: "", reference: "Gang settlement", allocations: [{ docId: "pb-l1", amount: "600.00" }] }));
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    await screen.findByRole("option", { name: "1100 · Cash" });
    await userEvent.click(await screen.findByRole("button", { name: "Approve this payment" }));
    await waitFor(() => expect(errs().some((e) => /changed since it was shown|changed in Finance after it was checked/.test(e))).toBe(true));
    expect(approves()).toHaveLength(0);
  });

  it("Pay on a payment made earlier is refused when Finance's copy changes while it is being checked", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    server.replace("POST", /\/finance\/payments\/p1\/approve$/, () => { throw new TypeError("Failed to fetch"); });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(approves()).toHaveLength(1));
    // Someone edits the draft in Finance at the same moment: each read shows a newer version.
    let v = 1;
    server.replace("GET", /\/finance\/payments\/p1$/, () => ({ ...doc(), version: (v += 1) }));
    server.replace("POST", /\/finance\/payments\/p1\/approve$/, () => { paymentStatus = "posted"; return { id: "p1", status: "posted" }; });
    vi.mocked(toast.error).mockClear();
    await userEvent.click(payBtn());
    await waitFor(() => expect(errs().some((e) => /changed in Finance (while it was being checked|after it was checked)/.test(e))).toBe(true));
    expect(approves()).toHaveLength(1);
  });

  it("an approved copy that differs from what was checked is reported at once", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    server.replace("POST", /\/finance\/payments\/p1\/approve$/, () => { paymentStatus = "posted"; docExtra = { amount: "599.00" }; return { id: "p1", status: "posted" }; });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(errs().some((e) => e.includes("approved copy differs"))).toBe(true));
  });
});

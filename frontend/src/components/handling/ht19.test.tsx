/**
 * HT-19 and HT-20 on synthetic data. HT-19: only the version the operator reviewed is approved, even
 * where newer reads carry the same amounts; an already approved payment counts as done only when it is
 * exactly the one checked; the approved copy must read back as approved. HT-20: a payment set aside
 * (Forget) in another tab while it was being made is not taken back by the late answer, nothing is
 * approved, and the draft made is left for review; a known payment id is never dropped.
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


const pendingBills = [bill("l1", "LB-1", "600.00", { pending: "600.00", payable: "0.00" }), bill("l2", "LB-2", "400.00")];

const slot = () => Object.keys(localStorage).find((k) => k.startsWith("handling.gang-pay.")) ?? "";
const otherTab = (k: string, v: unknown) => {
  if (v === null) localStorage.removeItem(k); else localStorage.setItem(k, JSON.stringify(v));
  window.dispatchEvent(new StorageEvent("storage", { key: k }));
};


const reviewDraft = async () => {
  show();
  await screen.findByRole("option", { name: "G1 · Synthetic gang" });
  await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
  await screen.findByRole("option", { name: "1100 · Cash" });
  await userEvent.click(await screen.findByRole("button", { name: "Approve this payment" }));
};
const p7doc = (o: Record<string, unknown> = {}) => ({ id: "p7", version: 7, status: "draft", branch: { id: shownBranch() }, party: { id: "sg1" }, account: { id: "cash1" }, date: "2026-12-30",
  amount: "600.00", mode: "cash", instrumentNo: "", instrumentDate: "", reference: "Gang settlement", allocations: [{ docId: "pb-l1", amount: "600.00" }], ...o });

describe("H&T approve only the reviewed version (HT-19)", () => {
  it("shown v7, read v7, then two matching reads of v8: nothing is approved", async () => {
    settlement = { ...open, drafts: [draft({ paymentId: "p7", reference: "Gang settlement", version: 7 })], bills: pendingBills };
    let n = 0;
    server.replace("GET", /\/finance\/payments\/p7$/, () => { n += 1; return p7doc({ version: n === 1 ? 7 : 8 }); });
    await reviewDraft();
    await waitFor(() => expect(errs().length).toBeGreaterThan(0));
    expect(approves()).toHaveLength(0);
  });

  it("an already approved payment with another amount is reported as differing, not as done", async () => {
    settlement = { ...open, drafts: [draft({ paymentId: "p7", reference: "Gang settlement", version: 7 })], bills: pendingBills };
    server.replace("GET", /\/finance\/payments\/p7$/, () => p7doc({ status: "posted", amount: "650.00", allocations: [{ docId: "pb-l1", amount: "650.00" }] }));
    await reviewDraft();
    await waitFor(() => expect(errs().some((e) => e.includes("differs"))).toBe(true));
    expect(errs().some((e) => e.includes("already approved meanwhile"))).toBe(false);
    expect(approves()).toHaveLength(0);
  });

  it("an approval whose read back shows the payment cancelled is not reported as approved", async () => {
    settlement = { ...open, drafts: [draft({ paymentId: "p7", reference: "Gang settlement", version: 7 })], bills: pendingBills };
    let approved = false;
    server.replace("POST", /\/finance\/payments\/p7\/approve$/, () => { approved = true; return { id: "p7", status: "posted" }; });
    server.replace("GET", /\/finance\/payments\/p7$/, () => p7doc(approved ? { status: "cancelled", version: 8 } : {}));
    await reviewDraft();
    await waitFor(() => expect(errs().some((e) => e.includes("cancelled"))).toBe(true));
    expect(vi.mocked(toast.success)).not.toHaveBeenCalled();
    expect(approves()).toHaveLength(1);
  });

  it("the approval carries the reviewed version", async () => {
    settlement = { ...open, drafts: [draft({ paymentId: "p7", reference: "Gang settlement", version: 7 })], bills: pendingBills };
    let approved = false;
    server.replace("POST", /\/finance\/payments\/p7\/approve$/, () => { approved = true; return { id: "p7", status: "posted" }; });
    server.replace("GET", /\/finance\/payments\/p7$/, () => p7doc(approved ? { status: "posted", version: 8 } : {}));
    await reviewDraft();
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(approves()[0].body).toEqual({ version: 7 });
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalled());
  });
});

describe("H&T a set-aside payment stays set aside (HT-20)", () => {
  it("Forget in another tab while the create is slow: the late answer does not bring it back and nothing is approved", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/finance\/payments$/, () => new Promise((r) => { answer = r; }));
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(creates()).toHaveLength(1));
    const k = slot();
    otherTab(k, null); // Forget it, in another tab
    answer({ id: "p1" });
    await waitFor(() => expect(errs().some((e) => /set aside or replaced/.test(e))).toBe(true));
    expect(localStorage.getItem(k)).toBeNull();
    expect(approves()).toHaveLength(0);
    expect(errs().some((e) => e.includes("Draft payments"))).toBe(true);
  });

  it("a replacement B saved in another tab is not overwritten, and A's late answer approves nothing", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/finance\/payments$/, () => new Promise((r) => { answer = r; }));
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(creates()).toHaveLength(1));
    const k = slot();
    const a = JSON.parse(localStorage.getItem(k) ?? "null");
    otherTab(k, { ...a, key: "bbbbbbbb-0000-4000-8000-00000000000b", sig: "b-sig", paymentId: "p2" });
    answer({ id: "p1" });
    await waitFor(() => expect(errs().length).toBeGreaterThan(0));
    expect(JSON.parse(localStorage.getItem(k) ?? "null")).toMatchObject({ key: "bbbbbbbb-0000-4000-8000-00000000000b", paymentId: "p2" });
    expect(approves()).toHaveLength(0);
  });

  it("where storage is denied, a Forget on this page is final: the late answer approves nothing", async () => {
    const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("QuotaExceededError"); });
    try {
      let answer: (v: unknown) => void = () => {};
      server.on("POST", /\/finance\/payments$/, () => new Promise((r) => { answer = r; }));
      show();
      await tick("LB-1");
      await userEvent.click(payBtn());
      await waitFor(() => expect(creates()).toHaveLength(1));
      resetGangPayMemory(); // what Forget leaves where only this page's memory held it
      answer({ id: "p1" });
      await waitFor(() => expect(errs().length).toBeGreaterThan(0));
      expect(approves()).toHaveLength(0);
    } finally {
      set.mockRestore();
    }
  });

  it("a payment made is approved when its intent is still live (the due and its check unchanged)", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()[0].body).toMatchObject({ amount: "600.00", allocations: [{ docId: "pb-l1", amount: "600.00" }] });
  });
});

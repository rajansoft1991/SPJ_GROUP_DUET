/**
 * HT-21 and HT-22 on synthetic data, with the storage rule of CNF-24 repeated for the settlement
 * intent. HT-21: Resume, Pay, a known id and Approve share one verified outcome: a payment Finance
 * shows approved is this one only when its body is at hand and matches in every detail, tax withheld
 * included; otherwise the note stays. Every Finance read names the payment asked for, and the press is
 * bound to the payment shown. HT-22: an intent-based approval is sent only while that intent is still
 * the live one; an approval with no answer is reconciled from what Finance holds. Storage: an intent
 * another tab stored while this page could not write its own survives this page's late steps.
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


const resumeBtn = () => screen.getByRole("button", { name: "Resume previous payment" });
// A payment made for LB-1 (₹600) whose approval was refused once: the intent keeps payment p1 and its body.
async function leaveIntent() {
  server.on("POST", /\/finance\/payments$/, { id: "p1" });
  server.replace("POST", /\/finance\/payments\/p1\/approve$/, { error: { code: "conflict", message: "Try again." } }, 409);
  show();
  await tick("LB-1");
  await userEvent.click(payBtn());
  await waitFor(() => expect(errs().length).toBeGreaterThan(0));
  expect(JSON.parse(localStorage.getItem(slot()) ?? "null")).toMatchObject({ paymentId: "p1" });
  vi.mocked(toast.error).mockClear();
  return slot();
}

describe("H&T Resume verifies the earlier payment (HT-21)", () => {
  it("posted in Finance for ₹650 against a ₹600 intent: reported as differing, not as already approved, and the note stays", async () => {
    const k = await leaveIntent();
    paymentStatus = "posted";
    docExtra = { amount: "650.00", allocations: [{ docId: "pb-l1", amount: "650.00" }] };
    await userEvent.click(await screen.findByRole("button", { name: "Resume previous payment" }));
    await waitFor(() => expect(errs().some((e) => e.includes("differs in amount"))).toBe(true));
    expect(vi.mocked(toast.success)).not.toHaveBeenCalled();
    expect(localStorage.getItem(k)).not.toBeNull();
  });

  it("tax withheld, another bill and another payment id are each reported; nothing is cleared", async () => {
    const k = await leaveIntent();
    paymentStatus = "posted";
    for (const [extra, msg] of [[{ tdsAmount: "6.00" }, "tax withheld"], [{ allocations: [{ docId: "pb-l2", amount: "600.00" }] }, "bills allocated"], [{ id: "p9" }, "another payment"]] as const) {
      docExtra = extra as Record<string, unknown>;
      vi.mocked(toast.error).mockClear();
      await userEvent.click(resumeBtn());
      await waitFor(() => expect(errs().some((e) => e.includes(msg))).toBe(true));
      expect(localStorage.getItem(k)).not.toBeNull();
    }
    expect(vi.mocked(toast.success)).not.toHaveBeenCalled();
  });

  it("after a reload the body is gone: an approved payment is not taken as a match and the note stays", async () => {
    const k = await leaveIntent();
    paymentStatus = "posted";
    resetGangPayMemory();
    document.body.innerHTML = "";
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    await userEvent.click(await screen.findByRole("button", { name: "Resume previous payment" }));
    await waitFor(() => expect(errs().some((e) => e.includes("not on this page any more"))).toBe(true));
    expect(localStorage.getItem(k)).not.toBeNull();
    expect(vi.mocked(toast.success)).not.toHaveBeenCalled();
  });

  it("an intent replaced in another tab before the press is left as it is, and nothing is done", async () => {
    const k = await leaveIntent();
    const a = JSON.parse(localStorage.getItem(k)!);
    localStorage.setItem(k, JSON.stringify({ ...a, key: "bbbbbbbb-0000-4000-8000-00000000000b", sig: "b-sig", paymentId: "p2" }));
    await userEvent.click(resumeBtn());
    await waitFor(() => expect(errs().some((e) => e.includes("replaced meanwhile"))).toBe(true));
    expect(JSON.parse(localStorage.getItem(k)!)).toMatchObject({ key: "bbbbbbbb-0000-4000-8000-00000000000b", paymentId: "p2" });
    expect(approves()).toHaveLength(1);
  });

  it("cancelled in Finance: reported, nothing approved; unavailable: reported and the note stays", async () => {
    const k = await leaveIntent();
    server.replace("GET", /\/finance\/payments\/p1$/, { error: { code: "unavailable", message: "Down" } }, 503);
    await userEvent.click(resumeBtn());
    await waitFor(() => expect(errs().some((e) => e.includes("could not be read"))).toBe(true));
    expect(localStorage.getItem(k)).not.toBeNull();
    server.replace("GET", /\/finance\/payments\/p1$/, () => ({ ...doc(), status: "cancelled" }));
    await userEvent.click(resumeBtn());
    await waitFor(() => expect(errs().some((e) => e.includes("cancelled"))).toBe(true));
    expect(approves()).toHaveLength(1);
  });

  it("approved in Finance exactly as made: done once and the note goes", async () => {
    const k = await leaveIntent();
    paymentStatus = "posted";
    await userEvent.click(resumeBtn());
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalled());
    expect(String(vi.mocked(toast.success).mock.calls[0][0])).toContain("exactly as it was made");
    expect(localStorage.getItem(k)).toBeNull();
  });
});

describe("H&T the final approval window (HT-22)", () => {
  it("the intent forgotten in another tab while its bills are read again: nothing is approved and the draft is left", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    let reads = 0;
    server.replace("GET", /\/handling\/gang-settlement/, () => { if (creates().length > 0) { reads += 1; if (reads === 1) localStorage.removeItem(slot()); } return settlement; });
    show();
    await tick("LB-1");
    const k = slot();
    await userEvent.click(payBtn());
    await waitFor(() => expect(errs().some((e) => e.includes("just before it was approved"))).toBe(true));
    expect(approves()).toHaveLength(0);
    expect(localStorage.getItem(k)).toBeNull();
  });

  it("a replacement saved in another tab in that window is kept, and nothing is approved", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    let done = false;
    server.replace("GET", /\/handling\/gang-settlement/, () => {
      if (creates().length > 0 && !done) { done = true; const k = slot(); const a = JSON.parse(localStorage.getItem(k)!); localStorage.setItem(k, JSON.stringify({ ...a, key: "cccccccc-0000-4000-8000-00000000000c", sig: "c-sig", paymentId: undefined })); }
      return settlement;
    });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(errs().length).toBeGreaterThan(0));
    expect(approves()).toHaveLength(0);
    expect(JSON.parse(localStorage.getItem(slot())!)).toMatchObject({ key: "cccccccc-0000-4000-8000-00000000000c" });
  });

  it("an approval with no answer is read back: approved in Finance and the same, it counts once; still a draft, it is reported", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    server.replace("POST", /\/finance\/payments\/p1\/approve$/, () => { paymentStatus = "posted"; throw new TypeError("Failed to fetch"); });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalled());
    expect(creates()).toHaveLength(1);
  });

  it("an approval with no answer while Finance still shows a draft: reported, nothing more is made", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    server.replace("POST", /\/finance\/payments\/p1\/approve$/, () => { throw new TypeError("Failed to fetch"); });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(errs().some((e) => e.includes("does not show the payment approved yet"))).toBe(true));
    expect(creates()).toHaveLength(1);
    expect(vi.mocked(toast.success)).not.toHaveBeenCalled();
  });
});

describe("H&T settlement intent under a transient storage failure (CNF-24 repeated)", () => {
  it("A's write fails, storage recovers and another tab stores B: A's late answer neither approves nor erases B", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/finance\/payments$/, () => new Promise((r) => { answer = r; }));
    let slotKey = "";
    const real = Storage.prototype.setItem;
    const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(function (this: Storage, k: string, v: string) {
      if (k.startsWith("handling.gang-pay.")) { slotKey = k; throw new Error("QuotaExceededError"); }
      return real.call(this, k, v);
    });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(creates()).toHaveLength(1));
    set.mockRestore();
    expect(slotKey).not.toBe("");
    localStorage.setItem(slotKey, JSON.stringify({ sig: "b-sig", key: "bbbbbbbb-0000-4000-8000-00000000000b", actor: "u1" }));
    answer({ id: "p1" });
    await waitFor(() => expect(errs().length).toBeGreaterThan(0));
    expect(approves()).toHaveLength(0);
    expect(JSON.parse(localStorage.getItem(slotKey)!)).toMatchObject({ key: "bbbbbbbb-0000-4000-8000-00000000000b" });
    expect(await screen.findByText(/could not be kept in the browser's storage/)).toBeTruthy();
  });

  it("a remove that fails leaves the slot; the next press settles it from Finance without a second payment", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    const rm = vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => { throw new Error("SecurityError"); });
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalled());
    rm.mockRestore();
    const k = slot();
    expect(localStorage.getItem(k)).not.toBeNull();
    await userEvent.click(await screen.findByRole("button", { name: "Resume previous payment" }));
    await waitFor(() => expect(localStorage.getItem(k)).toBeNull());
    expect(creates()).toHaveLength(1);
    expect(approves()).toHaveLength(1);
  });
});

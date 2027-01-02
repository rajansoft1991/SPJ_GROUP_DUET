/**
 * HT-13 and HT-14 on synthetic data. HT-13: each bill shows how its due is made as Finance reckons it
 * (total, paid, credit notes, tax withheld on the bill when there is any) and what drafts hold, e.g.
 * ₹1,000 − paid ₹200 − credit notes ₹100 − withheld ₹20 = due ₹680; ₹80 in drafts, ₹600 free to pay.
 * HT-14: Pay, Resume and Approve this payment share one guard claimed at the press, so two presses of
 * different buttons in the same moment send one action; Forget and the inputs wait while it runs; a
 * bill wholly reserved by a draft cannot be ticked.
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

const creates = () => server.calls.filter((c) => c.method === "POST" && /\/finance\/payments$/.test(c.path));
const approvesOf = (id: string) => server.calls.filter((c) => c.method === "POST" && c.path.endsWith(`/finance/payments/${id}/approve`));
const draftB = { paymentId: "p7", date: "2026-12-29", bills: ["l2"], version: 2, branchId: "b", partyId: "sg1", party: "G1 Synthetic gang", accountId: "cash1", account: "1100 · Cash",
  amount: "400.00", mode: "cash", reference: "Earlier", createdBy: "Second clerk", complete: true, allocations: [{ docId: "pb-l2", billNo: "LB-2", amount: "400.00", listed: true }] };

describe("H&T gang settlement breakdown (HT-13)", () => {
  it("shows how each due is made, with tax withheld on the bill when there is any", async () => {
    settlement = { ...open, bills: [bill("l1", "LB-1", "680.00", { total: "1000.00", paid: "200.00", credited: "100.00", withheld: "20.00", pending: "80.00", payable: "600.00" })] };
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    await waitFor(() => expect(document.querySelector("[data-breakdown='LB-1']")).not.toBeNull());
    expect(document.querySelector("[data-breakdown='LB-1']")?.textContent?.replace(/\s+/g, " ").trim())
      .toBe("₹1000.00 − paid ₹200.00 − credit notes ₹100.00 − withheld on the bill ₹20.00 = due ₹680.00 ; in drafts ₹80.00, free to pay ₹600.00".replace(" ;", ";"));
  });
});

describe("H&T one payment action at a time (HT-14)", () => {
  it("two different presses in the same moment send one action", async () => {
    let answer: (v: unknown) => void = () => {};
    settlement = { ...open, drafts: [draftB], bills: [bill("l1", "LB-1", "600.00"), bill("l2", "LB-2", "400.00", { pending: "400.00", payable: "0.00" })] };
    server.on("POST", /\/finance\/payments$/, () => new Promise((r) => { answer = r; }));
    show();
    await tick("LB-1");
    const pay = screen.getByRole("button", { name: "Pay ticked bills in one payment" });
    const approve = screen.getByRole("button", { name: "Approve this payment" });
    pay.click();
    approve.click();
    await new Promise((r) => setTimeout(r, 120));
    expect((toast.error as unknown as { mock: { calls: unknown[][] } }).mock.calls.map((c) => c[0])).toEqual(["A payment is already being made."]);
    await waitFor(() => expect(creates()).toHaveLength(1));
    expect(approvesOf("p7")).toHaveLength(0);
    expect((screen.getByRole("button", { name: "Approve this payment" }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByLabelText("Gang") as HTMLSelectElement).disabled).toBe(true);
    answer({ id: "p1" });
    await waitFor(() => expect(approvesOf("p1")).toHaveLength(1));
    expect(approvesOf("p7")).toHaveLength(0);
    expect(screen.queryByLabelText("Pay LB-2")).toBeNull();
  });
});

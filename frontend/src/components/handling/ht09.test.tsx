/**
 * HT-09 and HT-10 on synthetic data. HT-09: a cheque needs its number (trimmed, at most 40) and may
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
let settlement: unknown;
let paymentStatus = "draft";
let docExtra: Record<string, unknown> = {};
// Finance's copy of the payment: what the last create sent.
const doc = () => {
  const c = [...server.calls].reverse().find((x) => x.method === "POST" && /\/finance\/payments$/.test(x.path));
  const b = (c?.body ?? {}) as Record<string, unknown>;
  return { id: "p1", version: 1, status: paymentStatus, branch: { id: b.branchId }, party: { id: b.partyId }, account: { id: b.accountId }, date: b.date, amount: b.amount, mode: b.mode,
    instrumentNo: (b.instrumentNo as string) ?? "", instrumentDate: (b.instrumentDate as string) ?? "", reference: b.reference, allocations: b.allocations ?? [], ...docExtra };
};
beforeEach(() => {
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

describe("H&T gang settlement cheque details (HT-09)", () => {
  it("refuses a cheque with no number and makes nothing", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    show();
    await tick("LB-1");
    await userEvent.selectOptions(screen.getByLabelText("Mode"), "cheque");
    await userEvent.type(screen.getByLabelText("Cheque number"), "   ");
    await userEvent.click(payBtn());
    await waitFor(() => expect(errs()).toContain("Enter the cheque number. Nothing was paid."));
    expect(creates()).toHaveLength(0);
  });

  it("sends the trimmed cheque number and date, and approves once Finance's copy matches", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    show();
    await tick("LB-1");
    await userEvent.selectOptions(screen.getByLabelText("Mode"), "cheque");
    await userEvent.type(screen.getByLabelText("Cheque number"), "  CHQ-000123 ");
    await userEvent.type(screen.getByLabelText("Cheque date"), "2026-12-31");
    await userEvent.click(payBtn());
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()[0].body).toMatchObject({ mode: "cheque", instrumentNo: "CHQ-000123", instrumentDate: "2026-12-31" });
  });

  it("clears the instrument when the mode changes, and a cash payment carries none", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    show();
    await tick("LB-1");
    await userEvent.selectOptions(screen.getByLabelText("Mode"), "cheque");
    await userEvent.type(screen.getByLabelText("Cheque number"), "CHQ-9");
    await userEvent.selectOptions(screen.getByLabelText("Mode"), "transfer");
    expect((screen.getByLabelText("Instrument number") as HTMLInputElement).value).toBe("");
    await userEvent.selectOptions(screen.getByLabelText("Mode"), "cash");
    expect(screen.queryByLabelText("Instrument number")).toBeNull();
    await userEvent.click(payBtn());
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()[0].body).toMatchObject({ mode: "cash", instrumentNo: "", instrumentDate: "" });
  });

  it("does not approve when Finance holds another cheque number", async () => {
    server.on("POST", /\/finance\/payments$/, { id: "p1" });
    docExtra = { instrumentNo: "CHQ-OTHER" };
    show();
    await tick("LB-1");
    await userEvent.selectOptions(screen.getByLabelText("Mode"), "cheque");
    await userEvent.type(screen.getByLabelText("Cheque number"), "CHQ-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(errs().some((e) => e.includes("differs in instrument number"))).toBe(true));
    expect(approves()).toHaveLength(0);
  });

  it("shows a draft's cheque and keeps the earlier payment's cheque in its identity", async () => {
    settlement = { ...open, drafts: [draft({ mode: "cheque", instrumentNo: "CHQ-77", instrumentDate: "2026-12-29" })] };
    show();
    await screen.findByRole("option", { name: "G1 · Synthetic gang" });
    await userEvent.selectOptions(screen.getByLabelText("Gang"), "g1");
    expect(await screen.findByText(/cheque CHQ-77 dated 29/)).toBeTruthy();
  });
});

describe("H&T Resume previous payment reads the bills again (HT-10)", () => {
  // A create whose answer is lost leaves an earlier payment with no id.
  async function lostCreate(bills = ["LB-1"]) {
    server.on("POST", /\/finance\/payments$/, () => { throw new TypeError("Failed to fetch"); });
    show();
    await tick(...bills);
    await userEvent.selectOptions(screen.getByLabelText("Mode"), "cheque");
    await userEvent.type(screen.getByLabelText("Cheque number"), "CHQ-5");
    await userEvent.click(payBtn());
    await waitFor(() => expect(document.querySelector("[data-earlier-payment]")).not.toBeNull());
  }

  it("shows the earlier payment's bills and cheque, not only its total", async () => {
    await lostCreate();
    const box = document.querySelector("[data-earlier-payment]")!;
    await waitFor(() => expect(box.textContent).toContain("cheque CHQ-5"));
    expect(box.querySelector("[data-earlier-bills]")?.textContent).toContain("LB-1 (rake 1): ₹600.00");
  });

  it("stops when a bill of the earlier payment was paid meanwhile, and makes nothing", async () => {
    await lostCreate();
    settlement = { ...open, bills: [bill("l1", "LB-1", "0.00", { paid: "600.00", payable: "0.00" }), bill("l2", "LB-2", "400.00")] };
    server.replace("POST", /\/finance\/payments$/, { id: "p1" });
    const before = creates().length;
    await userEvent.click(screen.getByRole("button", { name: "Resume previous payment" }));
    await waitFor(() => expect(errs().some((e) => e.startsWith("Bill LB-1 now owes ₹0.00, less than the ₹600.00"))).toBe(true));
    expect(creates().length).toBe(before);
    expect(approves()).toHaveLength(0);
  });

  it("stops when another draft covers its bills", async () => {
    await lostCreate();
    settlement = { ...open, drafts: [draft({})], bills: [bill("l1", "LB-1", "600.00", { pending: "600.00", payable: "0.00" }), bill("l2", "LB-2", "400.00")] };
    server.replace("POST", /\/finance\/payments$/, { id: "p1" });
    const before = creates().length;
    await userEvent.click(screen.getByRole("button", { name: "Resume previous payment" }));
    await waitFor(() => expect(errs().some((e) => e.startsWith("Another draft payment (₹600.00, made by Synthetic clerk)"))).toBe(true));
    expect(creates().length).toBe(before);
  });

  it("stops when the gang's supplier changed", async () => {
    await lostCreate();
    settlement = { ...open, supplierId: "sg2" };
    server.replace("POST", /\/finance\/payments$/, { id: "p1" });
    const before = creates().length;
    await userEvent.click(screen.getByRole("button", { name: "Resume previous payment" }));
    await waitFor(() => expect(errs().some((e) => e.startsWith("The gang's supplier changed"))).toBe(true));
    expect(creates().length).toBe(before);
  });

  it("finishes its own payment when the lost create had made it: the exact draft is not counted against it", async () => {
    await lostCreate();
    const sent = creates()[0].body as Record<string, unknown>;
    // HT-11: it is its own payment by the request key this screen sent, not by equal values.
    settlement = { ...open, drafts: [draft({ paymentId: "p1", mode: "cheque", instrumentNo: "CHQ-5", reference: sent.reference, createdBy: "Synthetic owner", requestKey: creates()[0].key })],
      bills: [bill("l1", "LB-1", "600.00", { pending: "600.00", payable: "0.00" }), bill("l2", "LB-2", "400.00")] };
    server.replace("POST", /\/finance\/payments$/, { id: "p1" });
    await userEvent.click(screen.getByRole("button", { name: "Resume previous payment" }));
    await waitFor(() => expect(approves()).toHaveLength(1));
    expect(creates()).toHaveLength(1);
    expect(approves()[0].path).toContain("/finance/payments/p1/approve");
  });

  it("keeps the inputs as sent while a payment is being made", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/finance\/payments$/, () => new Promise((r) => { answer = r; }));
    show();
    await tick("LB-1");
    await userEvent.click(payBtn());
    await waitFor(() => expect(creates()).toHaveLength(1));
    expect((screen.getByLabelText("Mode") as HTMLSelectElement).disabled).toBe(true);
    expect((screen.getByLabelText("Pay LB-2") as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByLabelText("Pay from") as HTMLSelectElement).disabled).toBe(true);
    answer({ id: "p1" });
    await waitFor(() => expect(approves()).toHaveLength(1));
  });
});

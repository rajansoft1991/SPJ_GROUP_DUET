/**
 * Moving Pump stage 3 on synthetic data: the shift's money summary (Nozzle Sale is the actual amount;
 * Collection = Nozzle + Cash Loading + Dues; Grand = Collection − Payments), a Sales By MOP entry that
 * offers tenders and Cash Loading but no other allocation mode, and the posting preview naming the
 * accounts still to set.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
const { MpShiftClose, MpShiftMoney } = await import("./money");

const shift = { id: "s1", branchId: "b1", rates: [{ itemId: "hsd", item: "HSD", rate: "100.00" }] } as never;
const money = { nozzleSale: "10000.00", billedSale: "11000.00", rateDifference: "-1000.00", cashLoading: "2000.00", duesReceipt: "700.00", collection: "12700.00",
  paymentMade: "200.00", grandTotal: "12500.00", netLoading: "1000.00" };
const totals = { mop: "8000.00", fleet_customer: "0.00", fleet_own: "0.00", apna: "0.00", dsm_shortage: "0.00", expense: "0.00", credit_receipt: "700.00", payment: "200.00", net_loading: "1000.00" };
const mop = (id: string, name: string, kind: string, source: string | null = null) => ({ id, name, kind, source, accountId: null, account: null, receipt: true, payment: true, active: true });

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
  server.on("GET", /\/mpump\/shifts\/s1\/entries$/, { entries: [{ id: "e1", kind: "mop", amount: "5000.00", mop: "Cash", status: "active", reconciled: "0.00", at: "2026-12-31T05:00:00Z" }],
    totals, money, deliveries: [], kinds: {}, categories: {}, categoriesFor: {} });
  server.on("GET", /\/mpump\/money-masters\?branch=b1/, { mops: [mop("m1", "Cash", "cash"), mop("m2", "Credit Sales Party", "allocation", "credit"), mop("m3", "Cash Loading", "allocation", "cash_loading")],
    expenseItems: [], fleetCards: [], mopKinds: {}, mopSources: {}, accounts: [], postingAccounts: {}, postingLabels: [] });
  server.on("GET", /\/mpump\/shifts\/s1\/posting-preview$/, { vouchers: [{ kind: "sales_invoice", what: "Net Sale TA, HSD, vehicle XX01ZZ3333", qty: "100.000", amount: "11000.00",
    lines: [{ account: "Receivables: Synthetic site", debit: "11000.00", narration: "" }], missing: ["summary party"] }] });
  server.on("POST", /\/mpump\/shifts\/s1\/entries$/, { id: "e9" });
  server.on("GET", /\/mpump\/shifts\/s1\/reconciliation$/, { blockers: ["₹500.00 of the Net Sale is not accounted for yet."], missing: [], unaccounted: "500.00", money, totals,
    postings: [], corrections: [], version: 4 });
  server.otherwise({ options: [] });
});

function show() {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["mpump"], permissions: { "mpump.shift": ["VIEW", "CREATE", "EDIT"], "mpump.setup": ["VIEW"] } }) }}>
        <MpShiftMoney shift={shift} edit />
      </Harness>
    </QueryClientProvider>,
  );
}

describe("Moving Pump shift money", () => {
  it("shows the monetary summary from the server", async () => {
    show();
    const box = await screen.findByText((_, el) => el?.hasAttribute("data-money-summary") ?? false);
    expect(within(box).getByText("₹12700.00")).toBeTruthy();
    expect(within(box).getByText("₹12500.00")).toBeTruthy();
    expect(within(box).getByText("₹-1000.00")).toBeTruthy();
  });

  it("offers tenders and Cash Loading but not other allocation modes, and adds the entry", async () => {
    show();
    const select = (await screen.findByLabelText("Transaction Mode")) as HTMLSelectElement;
    const names = Array.from(select.options).map((o) => o.text);
    expect(names).toContain("Cash");
    expect(names).toContain("Cash Loading");
    expect(names).not.toContain("Credit Sales Party");
    await userEvent.selectOptions(select, "m1");
    await userEvent.type(screen.getByLabelText("Amount"), "1500");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations().length).toBe(1));
    expect(server.mutations()[0].body).toMatchObject({ kind: "mop", mopId: "m1", amount: "1500" });
  });

  it("lists the posting preview with what must be set first", async () => {
    show();
    await userEvent.click(await screen.findByRole("button", { name: "Posting preview" }));
    expect(await screen.findByText("Net Sale TA, HSD, vehicle XX01ZZ3333")).toBeTruthy();
    expect(screen.getByText("Set first: summary party")).toBeTruthy();
  });
});

describe("Moving Pump Final Reconciliation", () => {
  it("lists what stops the close and keeps Close shift off until it is clear", async () => {
    const { sdfa } = world();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["mpump"], permissions: { "mpump.shift": ["VIEW", "CREATE", "EDIT", "APPROVE"] } }) }}>
          <MpShiftClose shift={{ id: "s1", status: "open", version: 4 } as never} />
        </Harness>
      </QueryClientProvider>,
    );
    expect(await screen.findByText("₹500.00 of the Net Sale is not accounted for yet.")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Close shift" }) as HTMLButtonElement).disabled).toBe(true);
    expect(server.mutations().length).toBe(0);
  });
});

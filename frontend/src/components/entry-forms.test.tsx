/**
 * Correction round 2, items 1 and 2: the real entry pages inside the real shell and selector.
 * - item 1: a same-company switch never loses an open entry (fields, branch, type); a switch that
 *   would discard work asks first and cancelling changes nothing; unsaved work is tracked by
 *   actual changes (add/remove line, pickers) and cleared after a save
 * - item 2: after the working branch or type was invalidated, a new entry waits for a deliberate
 *   choice: nothing is sent until then, and the saved ids are exactly the ones chosen
 * Synthetic data only; requests go to an in-test server that records them.
 */
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { saveContext } from "@/lib/operational-context";
import type { Action, Company, MeResponse, PermissionsResponse } from "@/lib/types";
import { hasUnsavedChanges } from "@/lib/unsaved";
import { branchRights, docOptions, journalOptions, noteSource, offered, orderSource, paymentOptions, stockOptions, type Rights } from "@/test/forms";
import { installServer } from "@/test/server";
import { me, T, world } from "@/test/world";

const h = vi.hoisted(() => ({
  push: vi.fn(),
  replace: vi.fn(),
  me: null as unknown as MeResponse,
  perms: null as unknown as PermissionsResponse,
  search: "",
}));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: h.push, replace: h.replace, refresh: vi.fn(), back: vi.fn(), prefetch: vi.fn() }),
  useParams: () => ({ companyId: "c-sdfa" }),
  usePathname: () => "/c/c-sdfa/new",
  useSearchParams: () => new URLSearchParams(h.search),
}));
vi.mock("@/lib/session", () => ({
  useMe: () => ({ data: h.me, error: null, refetch: vi.fn() }),
  usePermissions: () => ({ data: h.perms, error: null, refetch: vi.fn() }),
  PreferencesSync: () => null,
  rememberCompany: vi.fn(),
}));
vi.mock("@/lib/preferences", () => ({ usePreferences: () => ({ prefs: { layout: "horizontal", sidebarCollapsed: false } }) }));
vi.mock("@/components/shell/top-nav", async () => {
  const { ContextSelector } = await import("@/components/shell/context-selector");
  return { TopNav: () => <ContextSelector /> };
});
vi.mock("@/components/shell/horizontal-menu", () => ({ HorizontalMenu: () => null }));
vi.mock("@/components/shell/sidebar", () => ({ Sidebar: () => null, MobileNav: () => null, SIDEBAR_WIDTH: "", SIDEBAR_WIDTH_COLLAPSED: "" }));
vi.mock("@/components/shell/appearance", () => ({ Customizer: () => null }));
vi.mock("@/components/shell/command-palette", () => ({ CommandPalette: () => null }));

const { AppShell } = await import("@/components/shell/app-shell");
const { InvoiceFormView } = await import("@/components/sales/invoice-form");
const { BillFormView } = await import("@/components/purchase/bill-form");
const { OrderFormView } = await import("@/components/orders/form");
const { JournalFormView } = await import("@/components/finance/journal-form");
const { PaymentFormView } = await import("@/components/finance/payment-form");
const { StockDocFormView } = await import("@/components/inventory/doc-form");
const { NoteFormView } = await import("@/components/notes/form");
const { ReceiptFormView } = await import("@/components/receipts/form");

type Spec = {
  name: string;
  resource: string;
  page: () => React.ReactNode;
  /** The label of a free-text field to type into. */
  text: string;
  /** Answers the page's GETs. */
  serve: (s: ReturnType<typeof installServer>, c: Company, r: Rights, enforced: boolean) => void;
  /** Path of the create call. */
  create: RegExp;
  /** A change made only by pressing or picking (no typing). */
  press?: (u: ReturnType<typeof userEvent.setup>) => Promise<void>;
  /** Has its own branch and type fields (item 2). */
  typed?: boolean;
  search?: string;
  /** The options route the form reads (refreshed in the round 3 cases). */
  options?: RegExp;
  /** Fills the fields the browser itself requires, so that a save is refused only by the rule under test. */
  fill?: (u: ReturnType<typeof userEvent.setup>) => Promise<void>;
};

const addLine = (u: ReturnType<typeof userEvent.setup>) => u.click(screen.getByRole("button", { name: /add line/i }));
async function saveInvoiceLine(u: ReturnType<typeof userEvent.setup>) {
  if (screen.queryByRole("combobox", { name: /customer/i })) {
    await u.click(screen.getByRole("combobox", { name: /customer/i }));
    await u.type(screen.getByRole("combobox", { name: /customer/i }), "C1");
    await u.click(await screen.findByRole("option", { name: /Test Customer/ }));
  }
  if (screen.queryByRole("button", { name: "Add line" })) await u.click(screen.getByRole("button", { name: "Add line" }));
  const desc = await screen.findByLabelText("New line description");
  await u.click(desc);
  await u.type(desc, "ITM");
  await u.click(await screen.findByRole("option", { name: /Urea 45kg/ }));
  await waitFor(() => expect((screen.getByLabelText("New line godown") as HTMLInputElement).value).not.toBe(""));
  await u.click(screen.getByRole("button", { name: "Add" }));
}
/** Stock documents add a line only by picking an item. */
async function pickItem(u: ReturnType<typeof userEvent.setup>) {
  await u.type(screen.getByRole("combobox", { name: /add an item/i }), "Ur");
  await u.click(await screen.findByRole("option", { name: /Urea 45kg/ }));
}

const SPECS: Spec[] = [
  {
    name: "sales invoice", options: /\/sales\/invoices\/options$/, resource: "sales.invoice", page: () => <InvoiceFormView />, text: "Notes", typed: true, create: /\/sales\/invoices$/, press: saveInvoiceLine,
    serve: (s, c, r, e) => {
      s.on("GET", /\/sales\/invoices\/options$/, docOptions(c, r, e));
      s.on("GET", /\/sales\/invoices\/customers\?q=/, { items: [{ id: "cu1", code: "C1", name: "Test Customer", gstin: "", state: "Jharkhand", stateCode: "20", creditDays: 0, address: { line1: "", line2: "", city: "", postalCode: "" } }] });
      s.on("GET", /\/sales\/invoices\/items\?q=/, { items: [{ id: "i1", code: "ITM", name: "Urea 45kg", hsn: "3102", unit: "BAG", rate: "266.50", gstRate: "5.00" }] });
      s.on("GET", /\/inventory\/godown-stock\?/, { rows: [{ itemId: "i1", godownId: "g1", godownCode: "MAIN", quantity: "20", unassigned: false }] });
      s.on("GET", /\/places\/godowns\?/, { godowns: [{ id: "g1", code: "MAIN", name: "Main godown", active: true }] });
      s.on("GET", /\/pick-options\/i1$/, { itemId: "i1", unit: "BAG", productId: null, manufacturerRequired: false, manufacturers: [], units: [{ code: "BAG", name: "BAG", factor: "1", source: "item" }] });
    },
  },
  {
    name: "purchase bill", options: /\/purchase\/bills\/options$/, resource: "purchase.bill", page: () => <BillFormView />, text: "Notes", typed: true, create: /\/purchase\/bills$/, press: addLine,
    fill: async (u) => {
      await u.type(field("Invoice number"), "SUP-9");
      fireEvent.change(field("Invoice date"), { target: { value: "2026-12-14" } });
    },
    serve: (s, c, r, e) => s.on("GET", /\/purchase\/bills\/options$/, docOptions(c, r, e)),
  },
  {
    name: "quotation", options: /\/sales\/quotations\/options$/, resource: "sales.quotation", page: () => <OrderFormView kind="quotation" />, text: "Notes", typed: true, create: /\/sales\/quotations$/, press: addLine,
    serve: (s, c, r, e) => s.on("GET", /\/sales\/quotations\/options$/, docOptions(c, r, e)),
  },
  {
    name: "sales order", options: /\/sales\/orders\/options$/, resource: "sales.order", page: () => <OrderFormView kind="sales_order" />, text: "Notes", typed: true, create: /\/sales\/orders$/, press: addLine,
    serve: (s, c, r, e) => s.on("GET", /\/sales\/orders\/options$/, docOptions(c, r, e)),
  },
  {
    name: "purchase order", options: /\/purchase\/orders\/options$/, resource: "purchase.order", page: () => <OrderFormView kind="purchase_order" />, text: "Notes", typed: true, create: /\/purchase\/orders$/, press: addLine,
    serve: (s, c, r, e) => s.on("GET", /\/purchase\/orders\/options$/, docOptions(c, r, e)),
  },
  {
    name: "journal", options: /\/finance\/journals\/options$/, resource: "finance.journal", page: () => <JournalFormView />, text: "Narration", create: /\/finance\/journals$/, press: addLine,
    serve: (s, c, r) => s.on("GET", /\/finance\/journals\/options$/, journalOptions(c, r)),
  },
  {
    name: "refund", options: /\/finance\/journals\/options$/, resource: "finance.journal", page: () => <JournalFormView />, text: "Narration", create: /\/finance\/journals$/, press: addLine, search: "type=refund",
    serve: (s, c, r) => s.on("GET", /\/finance\/journals\/options$/, journalOptions(c, r)),
  },
  {
    name: "contra", options: /\/finance\/journals\/options$/, resource: "finance.journal", page: () => <JournalFormView />, text: "Narration", create: /\/finance\/journals$/, press: addLine, search: "type=contra",
    serve: (s, c, r) => s.on("GET", /\/finance\/journals\/options$/, journalOptions(c, r)),
  },
  {
    name: "payment", options: /\/finance\/payments\/options$/, resource: "finance.payment", page: () => <PaymentFormView />, text: "Narration", create: /\/finance\/payments$/,
    serve: (s, c, r) => s.on("GET", /\/finance\/payments\/options$/, paymentOptions(c, r)),
  },
  {
    name: "stock adjustment", options: /\/inventory\/adjustments\/options$/, resource: "inventory.stock_adjustment", page: () => <StockDocFormView kind="adjustment" />, text: "Notes", create: /\/inventory\/adjustments$/, press: pickItem,
    serve: (s, c, r) => {
      s.on("GET", /\/inventory\/adjustments\/options$/, stockOptions(c, r));
      s.on("GET", /\/inventory\/adjustments\/items/, { items: [{ id: "i1", code: "UR45", name: "Urea 45kg", hsn: "3102", unit: "BAG", rate: "266.50", onHand: "40" }] });
    },
  },
  {
    name: "credit note", resource: "sales.credit_note", page: () => <NoteFormView kind="credit_note" />, text: "Notes", create: /\/sales\/credit-notes$/, search: "document=inv-src",
    serve: (s) => s.on("GET", /\/sales\/credit-notes\/documents\/inv-src/, noteSource),
  },
  {
    name: "goods receipt", resource: "purchase.goods_receipt", page: () => <ReceiptFormView />, text: "Notes", create: /\/purchase\/receipts$/, search: "order=po-src",
    serve: (s) => s.on("GET", /\/purchase\/receipts\/orders\/po-src/, orderSource),
  },
];

const ALL: Action[] = ["VIEW", "CREATE", "EDIT", "APPROVE"];

function setup(spec: Spec, rights: Rights, opts: { wide?: boolean; enforced?: boolean; company?: (c: Company) => Company } = {}) {
  const w = world({ wide: opts.wide ?? false });
  const c = opts.company ? opts.company(w.sdfa) : w.sdfa;
  h.me = me([c, w.sdct]);
  h.perms = branchRights(c, spec.resource, rights, { operationalScope: opts.enforced === false ? "off" : "enforce" });
  h.search = spec.search ?? "";
  const server = installServer();
  spec.serve(server, c, rights, opts.enforced ?? true);
  server.on("POST", spec.create, { id: "new-1" });
  server.otherwise({ rows: [], items: [], total: 0 }); // lists and lookups: nothing
  localStorage.removeItem("spj-invoice-line-mode:u1");
  return { server, c, w };
}

function renderPage(spec: Spec) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const ui = () => (
    <QueryClientProvider client={qc}>
      <AppShell>{spec.page()}</AppShell>
    </QueryClientProvider>
  );
  const r = render(ui());
  return { ...r, qc, again: () => r.rerender(ui()) };
}

const panel = () => screen.getByTestId("context-panel");
const openSelector = (u: ReturnType<typeof userEvent.setup>) => u.click(screen.getByRole("button", { name: /choose company, branch and line of business/i }));
async function pickBranch(u: ReturnType<typeof userEvent.setup>, company: RegExp, branch: RegExp, type?: RegExp) {
  await openSelector(u);
  await u.click(within(panel()).getByRole("button", { name: company }));
  // A company whose only branch and type decide everything is applied at once.
  const b = within(panel()).queryByRole("button", { name: branch });
  if (b) await u.click(b);
  if (type) await u.click(within(panel()).getByRole("button", { name: type }));
}
const field = (label: string) => screen.getByLabelText(label) as HTMLInputElement | HTMLTextAreaElement;
const findField = (label: string) => screen.findByLabelText(label) as Promise<HTMLInputElement | HTMLTextAreaElement>;

beforeEach(() => {
  h.push.mockReset();
  h.replace.mockReset();
  vi.restoreAllMocks();
});

describe.each([
  ["mobile 375px", 375],
  ["desktop 1280px", 1280],
])("entry forms at %s", (_l, width) => {
  beforeEach(() => {
    window.innerWidth = width;
  });

  describe.each(SPECS.map((s) => [s.name, s] as const))("%s", (_n, spec) => {
    it("item 1: a same-company switch to a branch without CREATE and back keeps the entry, with no prompt", async () => {
      const rights: Rights = { "b-pl": ALL, "b-pc": ["VIEW"] };
      setup(spec, rights);
      saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
      const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
      const u = userEvent.setup();
      renderPage(spec);
      await u.type(await findField(spec.text), "Keep this text");
      await pickBranch(u, /Sri Durga Fertilizer Agency/, /Palamu Cement \(OVPC\)/);
      await pickBranch(u, /Sri Durga Fertilizer Agency/, /^Palamu \(OVPL\)/, /Fertilizer Wholesale MFMS/);
      expect(confirm).not.toHaveBeenCalled();
      expect(field(spec.text).value).toBe("Keep this text");
      expect(hasUnsavedChanges()).toBe(true);
    });

    if (spec.press) {
      it("item 1: a change made only by pressing (add line) counts as unsaved work; undoing it does not", async () => {
        setup(spec, { "b-pl": ALL });
        saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
        const u = userEvent.setup();
        renderPage(spec);
        await findField(spec.text);
        expect(hasUnsavedChanges()).toBe(false);
        await spec.press!(u);
        expect(hasUnsavedChanges()).toBe(true);
        const removes = screen.getAllByRole("button", { name: /remove line|delete line/i });
        await u.click(removes[removes.length - 1]);
        const change = screen.queryByRole("button", { name: "Change" });
        if (change) await u.click(change);
        expect(hasUnsavedChanges()).toBe(false);
      });
    }

    it("item 1: switching company with unsaved work asks first; cancelling keeps context, form, storage and URL", async () => {
      setup(spec, { "b-pl": ALL });
      saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
      const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
      const u = userEvent.setup();
      renderPage(spec);
      await u.type(await findField(spec.text), "Do not lose me");
      const stored = { s: { ...sessionStorage }, l: { ...localStorage } };
      await pickBranch(u, /Sri Durga Cement Traders/, /Palamu \(OVP2\)/);
      const use = within(panel()).queryByRole("button", { name: /use this context/i });
      if (use) await u.click(use);
      expect(confirm).toHaveBeenCalled();
      expect(h.push).not.toHaveBeenCalled();
      expect({ ...sessionStorage }).toEqual(stored.s);
      expect({ ...localStorage }).toEqual(stored.l);
      expect(field(spec.text).value).toBe("Do not lose me");
    });
  });
});

const draft = {
  id: "inv-1", number: null, status: "draft", branch: { id: "b-pl", code: "OVPL", name: "Palamu" }, businessType: { id: T.mfms.typeId, name: T.mfms.type },
  linked: false, customerId: "cu1", customer: { name: "Test Customer", gstin: "", stateCode: "20", state: "Jharkhand", address: { line1: "", line2: "", city: "", postalCode: "" } },
  invoiceDate: "2026-12-10", dueDate: "2026-12-10", placeOfSupply: "20", placeOfSupplyName: "Jharkhand", supplyType: "intra", reference: "", notes: "Existing",
  lines: [{ itemId: null, description: "Urea 45kg", hsn: "3102", quantity: "1", unit: "BAG", rate: "266.50", discountPct: "0", taxable: "266.50", gstRate: "5.00", cgst: "6.66", sgst: "6.66", igst: "0", total: "279.82" }],
  subtotal: "266.50", cgst: "6.66", sgst: "6.66", igst: "0", roundOff: "0.18", total: "280.00", amountPaid: "0", amountCredited: "0", balance: "280.00",
  paymentStatus: "", payments: [], printCount: 0, version: 3, createdBy: "Test", createdAt: "", updatedBy: null, updatedAt: null, postedBy: null, postedAt: null,
  cancelledBy: null, cancelledAt: null, cancelReason: null, emails: [],
  can: { edit: true, delete: true, approve: true, cancel: false, print: true, email: false, receive: false, note: false },
};

describe("item 1: changes without typing", () => {
  it("an existing draft: adding a line alone is unsaved work, removing it again is not", async () => {
    const spec = SPECS[0];
    const { server } = setup(spec, { "b-pl": ALL });
    server.on("GET", /\/sales\/invoices\/inv-1$/, draft);
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const u = userEvent.setup();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <AppShell>
          <InvoiceFormView invoiceId="inv-1" />
        </AppShell>
      </QueryClientProvider>,
    );
    expect((await findField("Notes")).value).toBe("Existing");
    expect(hasUnsavedChanges()).toBe(false);
    await saveInvoiceLine(u);
    expect(hasUnsavedChanges()).toBe(true);
    await u.click(screen.getByRole("button", { name: /delete line 2/i }));
    expect(hasUnsavedChanges()).toBe(false);
  });

  it("a picker-only edit (choosing a customer) is unsaved work", async () => {
    const spec = SPECS[0];
    const { server } = setup(spec, { "b-pl": ALL });
    server.on("GET", /\/sales\/invoices\/customers/, {
      items: [{ id: "cu1", code: "C1", name: "Test Customer", gstin: "", state: "Jharkhand", stateCode: "20", creditDays: 0, address: { line1: "", line2: "", city: "", postalCode: "" } }],
    });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const u = userEvent.setup();
    renderPage(spec);
    await findField("Notes");
    await u.type(screen.getByRole("combobox", { name: /customer/i }), "Te");
    expect(hasUnsavedChanges()).toBe(false); // a search is not a change
    await u.click(await screen.findByRole("option", { name: /Test Customer/ }));
    expect(hasUnsavedChanges()).toBe(true);
  });
});

describe("item 1: rights refreshed while an entry is open", () => {
  it("the entry stays open with what was typed, and saving at a branch no longer allowed is blocked", async () => {
    const spec = SPECS[0];
    const { server, c } = setup(spec, { "b-pl": ALL });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const u = userEvent.setup();
    const s = renderPage(spec);
    await u.type(await findField("Notes"), "Typed before the refresh");
    h.perms = branchRights(c, spec.resource, { "b-pl": ["VIEW"] });
    act(() => s.again());
    expect(field("Notes").value).toBe("Typed before the refresh");
    expect(screen.getByText(/can no longer make this entry at Palamu/i)).toBeTruthy();
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    expect(server.mutations()).toHaveLength(0);
  });

  it("another user signing in does not get the previous user's open entry", async () => {
    const spec = SPECS[0];
    setup(spec, { "b-pl": ALL });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const u = userEvent.setup();
    const s = renderPage(spec);
    await u.type(await findField("Notes"), "User one's note");
    h.me = { ...h.me, user: { ...h.me.user, id: "u2" } };
    act(() => s.again());
    expect((await findField("Notes")).value).toBe("");
  });

  it("the unsaved warning clears after a successful save", async () => {
    const spec = SPECS[0];
    const { server } = setup(spec, { "b-pl": ALL });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const u = userEvent.setup();
    renderPage(spec);
    await u.type(await findField("Notes"), "Save me");
    expect(hasUnsavedChanges()).toBe(true);
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    await waitFor(() => expect(hasUnsavedChanges()).toBe(false));
  });
});

// ---------- Item 2 ----------

const TYPED = SPECS.filter((s) => s.typed);
const draftButtons = () => screen.queryAllByRole("button", { name: /save draft|save and approve/i });

describe.each([
  ["enforce", true],
  ["off", false],
])("item 2 (%s mode)", (_m, enforced) => {
  describe.each(TYPED.map((s) => [s.name, s] as const))("%s", (_n, spec) => {
    it("A: the remembered branch was removed; a company-wide user is not moved to the one left", async () => {
      // Palamu is gone (closed or no longer reachable); only Palamu Cement may take this entry.
      const without = (c: Company) => ({ ...c, branches: c.branches.filter((b) => b.id !== "b-pl") });
      const { server } = setup(spec, { "b-pc": ALL }, { wide: true, enforced, company: without });
      saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.fret.typeId });
      const u = userEvent.setup();
      renderPage(spec);
      const branchSelect = (await screen.findByRole("combobox", { name: /branch/i })) as HTMLSelectElement;
      expect(branchSelect.value).toBe("");
      await spec.fill?.(u);
      for (const b of draftButtons()) await u.click(b);
      expect(server.mutations()).toHaveLength(0);
      await u.selectOptions(branchSelect, "b-pc");
      await u.click(screen.getByRole("button", { name: /save draft/i }));
      await waitFor(() => expect(server.mutations()).toHaveLength(1));
      const body = server.mutations()[0].body as { branchId: string; businessTypeId: string };
      expect(body.branchId).toBe("b-pc");
      expect(body.businessTypeId).toBe(T.cement.typeId);
    });

    it("B: the remembered type was removed and one other remains; nothing is sent until it is chosen", async () => {
      const onlyRetail = (c: Company) => ({ ...c, branches: c.branches.map((b) => (b.id === "b-pl" ? { ...b, types: [T.fret.typeId] } : b)) });
      const { server } = setup(spec, { "b-pl": ALL }, { enforced, company: onlyRetail });
      saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
      const u = userEvent.setup();
      renderPage(spec);
      const typeSelect = (await screen.findByRole("combobox", { name: /line of business/i })) as HTMLSelectElement;
      expect(typeSelect.value).toBe("");
      await spec.fill?.(u);
      expect(screen.getAllByText(/no longer valid at this branch/i).length).toBeGreaterThan(0);
      for (const b of draftButtons()) await u.click(b);
      expect(server.mutations()).toHaveLength(0);
      await u.selectOptions(typeSelect, T.fret.typeId);
      expect(screen.queryByText(/choose it again below/i)).toBeNull(); // the stale instruction is gone
      await u.click(screen.getByRole("button", { name: /save draft/i }));
      await waitFor(() => expect(server.mutations()).toHaveLength(1));
      const body = server.mutations()[0].body as { branchId: string; businessTypeId: string };
      expect(body.branchId).toBe("b-pl");
      expect(body.businessTypeId).toBe(T.fret.typeId);
    });
  });

  it("a first visit with nothing remembered still takes the only branch and its only type (no extra step)", async () => {
    const spec = SPECS[0];
    const one = (c: Company) => ({ ...c, branches: c.branches.filter((b) => b.id === "b-pc") });
    const { server } = setup(spec, { "b-pc": ALL }, { wide: false, enforced, company: one });
    const u = userEvent.setup();
    renderPage(spec);
    await findField("Notes");
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    const body = server.mutations()[0].body as { branchId: string; businessTypeId: string | null };
    expect(body.branchId).toBe("b-pc");
    expect(body.businessTypeId).toBe(enforced ? T.cement.typeId : T.cement.typeId);
  });
});

// ---------- Round 3 ----------
// The options query is refreshed (or replaced) while the form is open, as the server answers it:
// a branch the user may no longer use has no row at all. Synthetic data only.

/** Palamu (OVPL) carries only Fertilizer Retail (F); Palamu Cement (OVPC) carries Cement (C). */
const apF = (c: Company) => ({ ...c, branches: c.branches.map((b) => (b.id === "b-pl" ? { ...b, types: [T.fret.typeId] } : b)) });
const both: Rights = { "b-pl": ALL, "b-pc": ALL };
const onlyPC: Rights = { "b-pc": ALL };
const select = (name: RegExp) => screen.getByRole("combobox", { name }) as HTMLSelectElement;
const shown = (s: HTMLSelectElement) => ({ id: s.value, text: s.selectedOptions[0]?.textContent ?? "" });
const saveButtons = () => [screen.getByRole("button", { name: /save draft/i }), ...screen.queryAllByRole("button", { name: /save and approve/i })];
const formOf = (label: string) => field(label).closest("form") as HTMLFormElement;
type Body = { branchId: string | null; businessTypeId: string | null; notes?: string };

/** Tries every way of saving: both buttons, and a submit of the form itself (Enter or a script). */
async function trySave(u: ReturnType<typeof userEvent.setup>, label: string) {
  for (const b of saveButtons()) await u.click(b);
  fireEvent.submit(formOf(label));
}

/** Refetches every query, as a refocus or an invalidation would, and lets the answers render. */
async function refetchAll(qc: QueryClient) {
  await act(async () => {
    await qc.refetchQueries();
    await new Promise((r) => setTimeout(r, 0)); // the query cache tells its observers on a timer
  });
}
const refreshOptions = (s: ReturnType<typeof renderPage>) => refetchAll(s.qc);

describe.each([
  ["mobile 375px", 375],
  ["desktop 1280px", 1280],
])("round 3 at %s", (_l, width) => {
  beforeEach(() => {
    window.innerWidth = width;
  });

  describe.each(TYPED.map((s) => [s.name, s] as const))("%s", (_n, spec) => {
    describe.each([["permissions first"], ["options first"], ["both together"]])("item 1: Palamu lost while open, %s", (order) => {
      it("keeps the text, shows Palamu as not available, sends nothing, and saves only after a deliberate allowed branch", async () => {
        const { server, c } = setup(spec, both, { company: apF });
        saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.fret.typeId });
        const u = userEvent.setup();
        const s = renderPage(spec);
        await u.type(await findField("Notes"), "Palamu freight");
        await spec.fill?.(u);
        expect(shown(select(/branch/i)).id).toBe("b-pl");
        const permsNow = () => {
          h.perms = branchRights(c, spec.resource, onlyPC, { operationalScope: "enforce" });
        };
        const optionsNow = () => server.replace("GET", spec.options!, offered(docOptions(c, onlyPC, true)));
        if (order === "permissions first") {
          permsNow();
          act(() => s.again());
          optionsNow();
          await refreshOptions(s);
        } else if (order === "options first") {
          optionsNow();
          await refreshOptions(s);
          permsNow();
          act(() => s.again());
        } else {
          permsNow();
          optionsNow();
          await refreshOptions(s);
          act(() => s.again());
        }
        expect(field("Notes").value).toBe("Palamu freight");
        const branch = shown(select(/branch/i));
        expect(branch.id).toBe("b-pl");
        expect(branch.text).toMatch(/^Palamu \(OVPL\): not available$/);
        expect(screen.getByText(/can no longer make this entry at Palamu \(OVPL\)/i)).toBeTruthy();
        for (const b of saveButtons()) expect((b as HTMLButtonElement).disabled).toBe(true);
        await trySave(u, "Notes");
        expect(server.mutations()).toHaveLength(0);

        await u.selectOptions(select(/branch/i), "b-pc");
        expect(shown(select(/branch/i))).toEqual({ id: "b-pc", text: "Palamu Cement" });
        expect(screen.queryByText(/can no longer make this entry/i)).toBeNull();
        await u.click(screen.getByRole("button", { name: /save draft/i }));
        await waitFor(() => expect(server.mutations()).toHaveLength(1));
        const body = server.mutations()[0].body as Body;
        expect(body.branchId).toBe("b-pc");
        expect(body.businessTypeId).toBe(T.cement.typeId);
        expect(body.notes).toBe("Palamu freight");
      });
    });

    it("item 1 control: options refreshed with Palamu still allowed saves at Palamu / Fertilizer Retail", async () => {
      const { server, c } = setup(spec, both, { company: apF });
      saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.fret.typeId });
      const u = userEvent.setup();
      const s = renderPage(spec);
      await u.type(await findField("Notes"), "Palamu freight");
      await spec.fill?.(u);
      server.replace("GET", spec.options!, offered(docOptions(c, both, true)));
      await refreshOptions(s);
      expect(shown(select(/branch/i))).toEqual({ id: "b-pl", text: "Palamu" });
      await u.click(screen.getByRole("button", { name: /save draft/i }));
      await waitFor(() => expect(server.mutations()).toHaveLength(1));
      const body = server.mutations()[0].body as Body;
      expect([body.branchId, body.businessTypeId]).toEqual(["b-pl", T.fret.typeId]);
    });

    describe.each([
      ["enforce", true],
      ["off", false],
    ])("item 2A (%s): the only mapped type at Palamu changes from F to C while open", (_m, enforced) => {
      it(enforced ? "shows F as not available, sends nothing, then saves exactly the chosen C" : "keeps F as shown and sent (compatibility), with the note", async () => {
        const { server, c } = setup(spec, both, { company: apF, enforced });
        saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.fret.typeId });
        const u = userEvent.setup();
        const s = renderPage(spec);
        await u.type(await findField("Notes"), "Palamu freight");
        await spec.fill?.(u);
        const toC = { ...c, branches: c.branches.map((b) => (b.id === "b-pl" ? { ...b, types: [T.cement.typeId] } : b)) };
        server.replace("GET", spec.options!, offered(docOptions(toC, both, enforced)));
        await refreshOptions(s);
        expect(field("Notes").value).toBe("Palamu freight");
        const type = shown(select(/line of business/i));
        expect(type.id).toBe(T.fret.typeId); // what is shown is what would be sent
        if (enforced) {
          expect(type.text).toMatch(/Fertilizer Retail.*: not available here$/);
          expect(screen.getByText(/Fertilizer Retail is no longer set up at Palamu/i)).toBeTruthy();
          for (const b of saveButtons()) expect((b as HTMLButtonElement).disabled).toBe(true);
          await trySave(u, "Notes");
          expect(server.mutations()).toHaveLength(0);
          await u.selectOptions(select(/line of business/i), T.cement.typeId);
          expect(screen.queryByText(/no longer set up at Palamu/i)).toBeNull();
        } else {
          expect(type.text).not.toMatch(/not available/);
          expect(screen.getByText(/Compatibility mode: this line of business is not set up at this branch/i)).toBeTruthy();
        }
        await u.click(screen.getByRole("button", { name: /save draft/i }));
        await waitFor(() => expect(server.mutations()).toHaveLength(1));
        const body = server.mutations()[0].body as Body;
        expect([body.branchId, body.businessTypeId]).toEqual(["b-pl", enforced ? T.cement.typeId : T.fret.typeId]);
        expect(shown(select(/line of business/i)).id).toBe(body.businessTypeId);
      });
    });

    describe.each([
      ["enforce", true],
      ["off", false],
    ])("item 2B (%s): a branch with two types chosen in the form", (_m, enforced) => {
      for (const start of ["fresh at company level", "remembered Palamu Cement"] as const) {
        const offType = start.startsWith("fresh") ? T.fret.typeId : T.cement.typeId; // off: the primary, or the type kept (any company type is accepted)
      it(`${start}: ${enforced ? "no type is sent until one is chosen" : "the type shown is the type sent, as documented"}`, async () => {
          // Palamu here carries MFMS and Fertilizer Retail.
          const { server } = setup(spec, both, { wide: start.startsWith("fresh"), enforced });
          saveContext(
            "u1",
            start.startsWith("fresh")
              ? { view: "company", companyId: "c-sdfa", branchId: null, typeId: null }
              : { view: "company", companyId: "c-sdfa", branchId: "b-pc", typeId: T.cement.typeId },
          );
          const u = userEvent.setup();
          renderPage(spec);
          await u.type(await findField("Notes"), "Two lines here");
          await spec.fill?.(u);
          await u.selectOptions(select(/branch/i), "b-pl");
          const type = select(/line of business/i);
          if (enforced) {
            expect(shown(type).id).toBe("");
            expect(screen.getByText(/Choose the line of business for this entry before saving/i)).toBeTruthy();
            for (const b of saveButtons()) expect((b as HTMLButtonElement).disabled).toBe(true);
            await trySave(u, "Notes");
            expect(server.mutations()).toHaveLength(0);
            await u.selectOptions(type, T.mfms.typeId);
          } else {
            expect(shown(type).id).toBe(offType);
          }
          await u.click(screen.getByRole("button", { name: /save draft/i }));
          await waitFor(() => expect(server.mutations()).toHaveLength(1));
          const body = server.mutations()[0].body as Body;
          expect([body.branchId, body.businessTypeId]).toEqual(["b-pl", enforced ? T.mfms.typeId : offType]);
          expect(shown(select(/line of business/i)).id).toBe(body.businessTypeId);
        });
      }
    });
  });

  const GUARDED: [string, (c: Company, r: Rights) => unknown][] = [
    ["journal", (c, r) => offered(journalOptions(c, r))],
    ["payment", (c, r) => offered(paymentOptions(c, r))],
    ["stock adjustment", (c, r) => ({ ...offered(stockOptions(c, r)), toBranches: stockOptions(c, r).toBranches })],
  ];
  describe.each(GUARDED)("%s (branch guard)", (name, build) => {
    const spec = SPECS.find((s) => s.name === name)!;
    for (const order of ["permissions first", "options first"] as const) {
      it(`item 1: Palamu lost while open, ${order}: text kept, Palamu shown as not available, nothing sent`, async () => {
        const { server, c } = setup(spec, both);
        saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
        const u = userEvent.setup();
        const s = renderPage(spec);
        await u.type(await findField(spec.text), "Palamu freight");
        if (order === "permissions first") {
          h.perms = branchRights(c, spec.resource, onlyPC, { operationalScope: "enforce" });
          act(() => s.again());
        }
        server.replace("GET", spec.options!, build(c, onlyPC));
        await refreshOptions(s);
        expect(field(spec.text).value).toBe("Palamu freight");
        const branch = shown(select(/branch/i));
        expect(branch).toEqual({ id: "b-pl", text: "Palamu (OVPL): not available" });
        expect(screen.getByText(/can no longer make this entry at Palamu \(OVPL\)/i)).toBeTruthy();
        expect((screen.getByRole("button", { name: /save draft/i }) as HTMLButtonElement).disabled).toBe(true);
        await trySave(u, spec.text);
        expect(server.mutations()).toHaveLength(0);
        await u.selectOptions(select(/branch/i), "b-pc");
        expect(shown(select(/branch/i))).toEqual({ id: "b-pc", text: "Palamu Cement" });
        expect((screen.getByRole("button", { name: /save draft/i }) as HTMLButtonElement).disabled).toBe(false);
      });
    }
  });
});

describe("round 3: existing drafts whose branch is lost", () => {
  const fretDraft = { ...draft, businessType: { id: T.fret.typeId, name: T.fret.type } };
  async function open(linked: boolean) {
    const spec = SPECS[0];
    const { server, c } = setup(spec, both, { company: apF });
    server.on("GET", /\/sales\/invoices\/inv-1$/, { ...fretDraft, linked });
    server.on("PUT", /\/sales\/invoices\/inv-1$/, { id: "inv-1" });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.fret.typeId });
    const u = userEvent.setup();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <AppShell>
          <InvoiceFormView invoiceId="inv-1" />
        </AppShell>
      </QueryClientProvider>,
    );
    await u.type(await findField("Notes"), " and freight");
    server.replace("GET", spec.options!, offered(docOptions(c, onlyPC, true)));
    await refetchAll(qc);
    return { server, u };
  }

  it("a linked draft keeps its branch locked, says why, and sends nothing", async () => {
    const { server, u } = await open(true);
    const b = select(/branch/i);
    expect(b.disabled).toBe(true);
    expect(shown(b)).toEqual({ id: "b-pl", text: "Palamu (OVPL): not available" });
    expect(screen.getByText(/can no longer edit this entry at Palamu \(OVPL\)/i)).toBeTruthy();
    expect(field("Notes").value).toBe("Existing and freight");
    await trySave(u, "Notes");
    expect(server.mutations()).toHaveLength(0);
  });

  it("an unlinked draft can still be corrected to an allowed branch, deliberately", async () => {
    const { server, u } = await open(false);
    await trySave(u, "Notes");
    expect(server.mutations()).toHaveLength(0);
    await u.selectOptions(select(/branch/i), "b-pc");
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    const body = server.mutations()[0].body as Body;
    expect([body.branchId, body.businessTypeId, body.notes]).toEqual(["b-pc", T.cement.typeId, "Existing and freight"]);
  });
});

// ---------- Round 4 ----------
// A saved, unlinked draft needs EDIT where it is saved (the server's CheckSource), whatever
// branch is chosen as its new destination. Rights, the document's own edit flag and the options
// are refetched while the editor stays mounted. Synthetic data only.

const viewOnlyPL: Rights = { "b-pl": ["VIEW"], "b-pc": ALL };
const baseLines = draft.lines;
const DRAFTS = [
  {
    name: "sales invoice",
    spec: SPECS[0],
    doc: { ...draft, businessType: { id: T.fret.typeId, name: T.fret.type }, linked: false },
    path: /\/sales\/invoices\/inv-1$/,
    page: () => <InvoiceFormView invoiceId="inv-1" />,
  },
  {
    name: "purchase bill",
    spec: SPECS[1],
    doc: {
      ...draft, id: "inv-1", billDate: "2026-12-10", supplierId: "su1", supplier: draft.customer, supplierInvoiceNo: "SUP-1", supplierInvoiceDate: "2026-12-09",
      reverseCharge: false, receipt: null, businessType: { id: T.fret.typeId, name: T.fret.type }, linked: false, lines: baseLines,
    },
    path: /\/purchase\/bills\/inv-1$/,
    page: () => <BillFormView billId="inv-1" />,
  },
  {
    name: "sales order",
    spec: SPECS[3],
    doc: {
      ...draft, id: "inv-1", kind: "sales_order", orderDate: "2026-12-10", untilDate: "2026-12-20", partyId: "cu1", party: draft.customer, reverseCharge: false,
      source: null, convertedTo: null, businessType: { id: T.fret.typeId, name: T.fret.type }, lines: baseLines,
      can: { edit: true, delete: true, approve: true, cancel: false, print: true, convert: false },
    },
    path: /\/sales\/orders\/inv-1$/,
    page: () => <OrderFormView kind="sales_order" orderId="inv-1" />,
  },
];

async function openSaved(d: (typeof DRAFTS)[number], enforced: boolean) {
  const { server, c } = setup(d.spec, both, { company: apF, enforced });
  server.on("GET", d.path, d.doc);
  server.on("PUT", d.path, { id: "inv-1" });
  saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.fret.typeId });
  const u = userEvent.setup();
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const ui = () => (
    <QueryClientProvider client={qc}>
      <AppShell>{d.page()}</AppShell>
    </QueryClientProvider>
  );
  const r = render(ui());
  await u.type(await findField("Notes"), " and freight");
  const mode = { operationalScope: enforced ? ("enforce" as const) : ("off" as const) };
  return {
    server, u, c, qc,
    /** The user's rights change (EDIT at Palamu revoked, or restored). */
    rights: (rights: Rights) => {
      h.perms = branchRights(c, d.spec.resource, rights, mode);
      act(() => r.rerender(ui()));
    },
    /** The server's answers change: the document's own edit flag (same version) and the options. */
    serverData: async (rights: Rights, canEdit: boolean) => {
      server.replace("GET", d.path, { ...d.doc, can: { ...d.doc.can, edit: canEdit } });
      server.replace("GET", d.spec.options!, offered(docOptions(c, rights, enforced)));
      await refetchAll(qc);
    },
  };
}

const SOURCE_TEXT = /choosing another branch cannot restore it/i;

describe.each([
  ["enforce", true],
  ["off", false],
])("round 4 (%s mode): saved draft, EDIT revoked where it is saved", (_m, enforced) => {
  describe.each(DRAFTS.map((d) => [d.name, d] as const))("%s", (_n, d) => {
    for (const order of ["rights first", "document first", "after the destination was chosen"] as const) {
      it(`${order}: choosing Palamu Cement does not unlock saving; restored access does, with exact ids`, async () => {
        const s = await openSaved(d, enforced);
        if (order === "after the destination was chosen") await s.u.selectOptions(select(/branch/i), "b-pc");
        if (order === "document first") {
          await s.serverData(viewOnlyPL, false);
          s.rights(viewOnlyPL);
        } else {
          s.rights(viewOnlyPL);
          await s.serverData(viewOnlyPL, false);
        }
        if (order !== "after the destination was chosen") {
          for (const b of saveButtons()) expect((b as HTMLButtonElement).disabled).toBe(true);
          await s.u.selectOptions(select(/branch/i), "b-pc");
        }
        expect(shown(select(/branch/i))).toEqual({ id: "b-pc", text: "Palamu Cement" });
        expect(field("Notes").value).toBe("Existing and freight");
        await trySave(s.u, "Notes");
        expect(s.server.mutations()).toHaveLength(0);
        for (const b of saveButtons()) expect((b as HTMLButtonElement).disabled).toBe(true);
        expect(screen.getByText(SOURCE_TEXT)).toBeTruthy();

        // Access comes back: the rights and the document's flag both allow editing at Palamu.
        s.rights(both);
        await s.serverData(both, true);
        expect(screen.queryByText(SOURCE_TEXT)).toBeNull();
        expect(field("Notes").value).toBe("Existing and freight");
        await s.u.click(screen.getByRole("button", { name: /save draft/i }));
        await waitFor(() => expect(s.server.mutations()).toHaveLength(1));
        const call = s.server.mutations()[0];
        expect(call.method).toBe("PUT");
        const body = call.body as Body;
        // Rule on: Cement, the type mapped at Palamu Cement. Off: the draft's own type is kept, as
        // documented (any type of the company is accepted), and the select shows what is sent.
        expect([body.branchId, body.businessTypeId, body.notes]).toEqual(["b-pc", enforced ? T.cement.typeId : T.fret.typeId, "Existing and freight"]);
        const typeSelect = screen.queryByRole("combobox", { name: /line of business/i }) as HTMLSelectElement | null;
        if (typeSelect) expect(typeSelect.value).toBe(body.businessTypeId);
      });
    }

    it("rights alone revoked (the document not refetched yet) already blocks saving", async () => {
      const s = await openSaved(d, enforced);
      s.rights(viewOnlyPL);
      await s.u.selectOptions(select(/branch/i), "b-pc");
      await trySave(s.u, "Notes");
      expect(s.server.mutations()).toHaveLength(0);
      expect(screen.getByText(SOURCE_TEXT)).toBeTruthy();
    });

    it("the document's refetched edit flag alone (rights unchanged) already blocks saving", async () => {
      const s = await openSaved(d, enforced);
      await s.serverData(both, false);
      await s.u.selectOptions(select(/branch/i), "b-pc");
      await trySave(s.u, "Notes");
      expect(s.server.mutations()).toHaveLength(0);
      expect(screen.getByText(SOURCE_TEXT)).toBeTruthy();
    });

    it("control: EDIT kept at Palamu but Palamu no longer offered (row gone) still allows a deliberate correction", async () => {
      const s = await openSaved(d, enforced);
      // Palamu's row is gone from the options (closed, or its mapping no longer fits); the right to
      // edit where the draft is saved and the document's own flag are unchanged.
      s.server.replace("GET", d.spec.options!, { ...docOptions(s.c, both, enforced), branches: docOptions(s.c, both, enforced).branches.filter((b) => b.id !== "b-pl") });
      await refetchAll(s.qc);
      await s.u.selectOptions(select(/branch/i), "b-pc");
      expect(screen.queryByText(SOURCE_TEXT)).toBeNull();
      await s.u.click(screen.getByRole("button", { name: /save draft/i }));
      await waitFor(() => expect(s.server.mutations()).toHaveLength(1));
      expect((s.server.mutations()[0].body as Body).branchId).toBe("b-pc");
    });
  });
});

describe("round 4: a new entry still moves deliberately (no saved source)", () => {
  it("a new invoice whose branch is lost saves at the chosen allowed branch", async () => {
    const spec = SPECS[0];
    const { server, c } = setup(spec, both, { company: apF });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.fret.typeId });
    const u = userEvent.setup();
    const s = renderPage(spec);
    await u.type(await findField("Notes"), "New one");
    h.perms = branchRights(c, spec.resource, viewOnlyPL, { operationalScope: "enforce" });
    act(() => s.again());
    server.replace("GET", spec.options!, offered(docOptions(c, viewOnlyPL, true)));
    await refreshOptions(s);
    await u.selectOptions(select(/branch/i), "b-pc");
    expect(screen.queryByText(SOURCE_TEXT)).toBeNull();
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].method).toBe("POST");
    expect((server.mutations()[0].body as Body).branchId).toBe("b-pc");
  });
});

describe("REFUND-01: the journal form with ?type=refund makes a refund voucher", () => {
  it("lists cash, bank, customer and supplier accounts only and saves voucher type RF", async () => {
    const spec = SPECS.find((x) => x.name === "refund")!;
    const { server } = setup(spec, { "b-pl": ALL });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const u = userEvent.setup();
    renderPage(spec);
    await u.type(await findField("Narration"), "Advance returned");
    expect(screen.getByRole("heading", { name: "New refund voucher" })).toBeTruthy();
    const names = Array.from((screen.getByRole("combobox", { name: "Line 1 account" }) as HTMLSelectElement).options).map((o) => o.textContent ?? "");
    expect(names.some((n) => n.includes("Synthetic Bank"))).toBe(true);
    expect(names.some((n) => n.includes("Trade receivables"))).toBe(true);
    expect(names.some((n) => n.includes("Freight"))).toBe(false);
    // DUET-FIX 03: the advance being paid back waits for the party, and none is sent without one.
    expect((screen.getByLabelText("Advance paid back") as HTMLSelectElement).disabled).toBe(true);
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect((server.mutations()[0].body as { voucherType: string }).voucherType).toBe("RF");
    expect((server.mutations()[0].body as { refundOf: string | null }).refundOf).toBeNull();
  });
});

describe("CONTRA-01: the journal form with ?type=contra makes a contra voucher", () => {
  it("lists only cash and bank accounts and saves voucher type CT", async () => {
    const spec = SPECS.find((x) => x.name === "contra")!;
    const { server } = setup(spec, { "b-pl": ALL });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const u = userEvent.setup();
    renderPage(spec);
    await u.type(await findField("Narration"), "Cash deposited");
    expect(screen.getByRole("heading", { name: "New contra voucher" })).toBeTruthy();
    const accounts = screen.getByRole("combobox", { name: "Line 1 account" }) as HTMLSelectElement;
    const names = Array.from(accounts.options).map((o) => o.textContent ?? "");
    expect(names.some((n) => n.includes("Synthetic Bank"))).toBe(true);
    expect(names.some((n) => n.includes("Freight"))).toBe(false);
    expect(names.some((n) => n.includes("Trade receivables"))).toBe(false);
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect((server.mutations()[0].body as { voucherType: string }).voucherType).toBe("CT");
  });
});

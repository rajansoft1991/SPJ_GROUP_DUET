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
import { branchRights, docOptions, journalOptions, noteSource, orderSource, paymentOptions, stockOptions, type Rights } from "@/test/forms";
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
  /** Fills the fields the browser itself requires, so that a save is refused only by the rule under test. */
  fill?: (u: ReturnType<typeof userEvent.setup>) => Promise<void>;
};

const addLine = (u: ReturnType<typeof userEvent.setup>) => u.click(screen.getByRole("button", { name: /add line/i }));
/** Stock documents add a line only by picking an item. */
async function pickItem(u: ReturnType<typeof userEvent.setup>) {
  await u.type(screen.getByRole("combobox", { name: /add an item/i }), "Ur");
  await u.click(await screen.findByRole("option", { name: /Urea 45kg/ }));
}

const SPECS: Spec[] = [
  {
    name: "sales invoice", resource: "sales.invoice", page: () => <InvoiceFormView />, text: "Notes", typed: true, create: /\/sales\/invoices$/, press: addLine,
    serve: (s, c, r, e) => s.on("GET", /\/sales\/invoices\/options$/, docOptions(c, r, e)),
  },
  {
    name: "purchase bill", resource: "purchase.bill", page: () => <BillFormView />, text: "Notes", typed: true, create: /\/purchase\/bills$/, press: addLine,
    fill: async (u) => {
      await u.type(field("Invoice number"), "SUP-9");
      fireEvent.change(field("Invoice date"), { target: { value: "2026-12-14" } });
    },
    serve: (s, c, r, e) => s.on("GET", /\/purchase\/bills\/options$/, docOptions(c, r, e)),
  },
  {
    name: "quotation", resource: "sales.quotation", page: () => <OrderFormView kind="quotation" />, text: "Notes", typed: true, create: /\/sales\/quotations$/, press: addLine,
    serve: (s, c, r, e) => s.on("GET", /\/sales\/quotations\/options$/, docOptions(c, r, e)),
  },
  {
    name: "sales order", resource: "sales.order", page: () => <OrderFormView kind="sales_order" />, text: "Notes", typed: true, create: /\/sales\/orders$/, press: addLine,
    serve: (s, c, r, e) => s.on("GET", /\/sales\/orders\/options$/, docOptions(c, r, e)),
  },
  {
    name: "purchase order", resource: "purchase.order", page: () => <OrderFormView kind="purchase_order" />, text: "Notes", typed: true, create: /\/purchase\/orders$/, press: addLine,
    serve: (s, c, r, e) => s.on("GET", /\/purchase\/orders\/options$/, docOptions(c, r, e)),
  },
  {
    name: "journal", resource: "finance.journal", page: () => <JournalFormView />, text: "Narration", create: /\/finance\/journals$/, press: addLine,
    serve: (s, c, r) => s.on("GET", /\/finance\/journals\/options$/, journalOptions(c, r)),
  },
  {
    name: "payment", resource: "finance.payment", page: () => <PaymentFormView />, text: "Narration", create: /\/finance\/payments$/,
    serve: (s, c, r) => s.on("GET", /\/finance\/payments\/options$/, paymentOptions(c, r)),
  },
  {
    name: "stock adjustment", resource: "inventory.stock_adjustment", page: () => <StockDocFormView kind="adjustment" />, text: "Notes", create: /\/inventory\/adjustments$/, press: pickItem,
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
  return { ...r, again: () => r.rerender(ui()) };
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
        const removes = screen.getAllByRole("button", { name: /remove line/i });
        await u.click(removes[removes.length - 1]);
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
    await addLine(u);
    expect(hasUnsavedChanges()).toBe(true);
    await u.click(screen.getByRole("button", { name: /remove line 2/i }));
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

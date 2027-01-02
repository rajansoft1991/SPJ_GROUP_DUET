/**
 * Duet D2.5: Create Invoice from a posted delivery challan brings what is still to bill and keeps
 * challanId and challanLineNo; a reopened draft saves its challan line, godown, manufacturer and
 * pack again. Synthetic data only.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { saveContext } from "@/lib/operational-context";
import { branchRights, docOptions } from "@/test/forms";
import { installServer } from "@/test/server";
import { me, T, world } from "@/test/world";

const h = vi.hoisted(() => ({
  me: null as unknown,
  perms: null as unknown,
}));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn(), back: vi.fn(), prefetch: vi.fn() }),
  useParams: () => ({ companyId: "c-sdfa" }),
  usePathname: () => "/c/c-sdfa/new",
  useSearchParams: () => new URLSearchParams(),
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

const ALL = ["VIEW", "CREATE", "EDIT", "APPROVE"] as const;

function show(page: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <AppShell>{page}</AppShell>
    </QueryClientProvider>,
  );
}

const address = { line1: "Synthetic road", line2: "", city: "Daltonganj", postalCode: "822101" };
const customer = { id: "cu1", code: "CU1", name: "Synthetic customer", gstin: "", stateCode: "20", state: "Jharkhand", address, email: "", phone: "", creditDays: 0,
  isActive: true, createdAt: "2026-06-01T00:00:00Z", updatedAt: null, invoices: 0 };
const item = { id: "i1", code: "ITM", name: "Synthetic cement", hsn: "2523", unit: "BAG", rate: "350.00", gstRate: "18.00" };

function setup() {
  const w = world();
  h.me = me([w.sdfa, w.sdct]);
  h.perms = branchRights(w.sdfa, "sales.invoice", { "b-pl": [...ALL] }, { operationalScope: "enforce" });
  const server = installServer();
  server.on("GET", /\/sales\/invoices\/options$/, docOptions(w.sdfa, { "b-pl": [...ALL] }, true));
  server.on("GET", /\/sales\/invoices\/customers\?q=CU1$/, { items: [customer] });
  server.on("GET", /\/sales\/invoices\/items\?q=ITM$/, { items: [item] });
  server.on("POST", /\/sales\/invoices$/, { id: "new-1" });
  server.on("GET", /\/pick-options\/i1$/, { itemId: "i1", unit: "BAG", productId: "p1", manufacturerRequired: true,
    manufacturers: [{ id: "m1", code: "MKA", name: "Maker A", packs: [{ id: "k1", code: "BAG1", name: "Bag", quantity: "1", unit: "BAG", itemQuantity: "1" }] }],
    units: [{ code: "BAG", name: "BAG", factor: "1", source: "item" }] });
  server.otherwise({ rows: [], items: [], total: 0 });
  saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
  return server;
}

beforeEach(() => {
  vi.restoreAllMocks();
  vi.spyOn(crypto, "randomUUID").mockReturnValue("33333333-3333-4333-8333-333333333333");
});

describe("invoice from a delivery challan", () => {
  it("brings the remaining challan lines and saves them with the challan link, manufacturer and pack", async () => {
    const server = setup();
    server.on("GET", /\/sales\/delivery-challans\/dc1\/billable$/, {
      id: "dc1", number: "OVPLDC2627000001", status: "posted", branchId: "b-pl", customerId: "cu1", customerCode: "CU1", customerName: "Synthetic customer",
      challanDate: "2026-06-15", canBill: true,
      lines: [
        { lineNo: 1, itemId: "i1", itemCode: "ITM", itemName: "Synthetic cement", unit: "BAG", godownId: "g1", manufacturerId: "m1", packId: "k1", quantity: "5", billed: "2", inDrafts: "0", remaining: "3" },
      ],
    });
    const u = userEvent.setup();
    show(<InvoiceFormView challanId="dc1" />);
    expect((await screen.findByTestId("from-challan")).textContent).toContain("OVPLDC2627000001");
    expect(screen.getByTestId("saved-lines").textContent).toContain("Synthetic cement");
    expect(screen.getByTestId("saved-lines").textContent).toContain("3");
    expect(screen.queryByLabelText("New line description")).toBeNull();
    expect(screen.queryByRole("button", { name: "Add line" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Data line" })).toBeNull();
    expect((await screen.findByTestId("maker-locked")).textContent).toContain("Maker A, Bag");
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations().length).toBeGreaterThan(0));
    const post = server.mutations().find((c) => c.method === "POST" && c.path.endsWith("/sales/invoices"));
    expect(post?.body).toMatchObject({ branchId: "b-pl", customerId: "cu1", challanId: "dc1",
      lines: [{ itemId: "i1", quantity: "3", challanLineNo: 1, godownId: "g1", manufacturerId: "m1", packId: "k1" }] });
    expect(post?.body).not.toHaveProperty("lineDraft");
    expect(JSON.stringify(post?.body)).not.toContain("lineDraft");
  });

  it("lets the user choose the approved manufacturer and pack for an older challan line saved without them", async () => {
    const server = setup();
    server.on("GET", /\/sales\/delivery-challans\/dc3\/billable$/, {
      id: "dc3", number: "OVPLDC2627000003", status: "posted", branchId: "b-pl", customerId: "cu1", customerCode: "CU1", customerName: "Synthetic customer",
      challanDate: "2026-06-15", canBill: true,
      lines: [{ lineNo: 1, itemId: "i1", itemCode: "ITM", itemName: "Synthetic cement", unit: "BAG", godownId: null, manufacturerId: null, packId: null,
        quantity: "2", billed: "0", inDrafts: "0", remaining: "2" }],
    });
    const u = userEvent.setup();
    show(<InvoiceFormView challanId="dc3" />);
    await screen.findByTestId("maker-select");
    await u.selectOptions(screen.getByLabelText("Line 1 manufacturer"), "m1");
    await u.selectOptions(screen.getByLabelText("Line 1 pack"), "k1");
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations().length).toBeGreaterThan(0));
    const post = server.mutations().find((c) => c.method === "POST" && c.path.endsWith("/sales/invoices"));
    expect(post?.body).toMatchObject({ challanId: "dc3", lines: [{ challanLineNo: 1, manufacturerId: "m1", packId: "k1" }] });
  });

  it("refuses a challan that has nothing left to bill", async () => {
    const server = setup();
    server.on("GET", /\/sales\/delivery-challans\/dc2\/billable$/, {
      id: "dc2", number: "OVPLDC2627000002", status: "posted", branchId: "b-pl", customerId: "cu1", customerCode: "CU1", customerName: "Synthetic customer",
      challanDate: "2026-06-15", canBill: false, lines: [],
    });
    show(<InvoiceFormView challanId="dc2" />);
    expect(await screen.findByText("Every line of this delivery challan is already billed.")).toBeTruthy();
    expect(server.mutations()).toHaveLength(0);
  });

  it("keeps the challan line, godown, manufacturer and pack when a draft is reopened and saved", async () => {
    const server = setup();
    server.on("GET", /\/sales\/invoices\/inv1$/, {
      id: "inv1", number: null, status: "draft", branch: { id: "b-pl", code: "OVPL", name: "Palamu" }, businessType: { id: T.mfms.typeId, name: "MFMS" },
      linked: false, customerId: "cu1", customer: { ...customer }, invoiceDate: "2026-06-15", dueDate: "2026-06-15", placeOfSupply: "20", placeOfSupplyName: "Jharkhand",
      supplyType: "intra", reference: "", notes: "", challanId: "dc1",
      lines: [{ itemId: "i1", description: "Synthetic cement", hsn: "2523", quantity: "3.000", unit: "BAG", rate: "350.00", discountPct: "0.00", taxable: "1050.00",
        gstRate: "18.00", cgst: "94.50", sgst: "94.50", igst: "0.00", total: "1239.00", challanLineNo: 1, godownId: "g1", manufacturerId: "m1", packId: "k1" }],
      subtotal: "1050.00", cgst: "94.50", sgst: "94.50", igst: "0.00", roundOff: "0.00", total: "1239.00", amountPaid: "0.00", amountCredited: "0.00",
      balance: "1239.00", paymentStatus: "unpaid", payments: [], printCount: 0, version: 2, createdBy: "Synthetic", createdAt: "2026-06-15T00:00:00Z",
      updatedBy: null, updatedAt: null, postedBy: null, postedAt: null, cancelledBy: null, cancelledAt: null, cancelReason: null, emails: [],
      can: { edit: true, delete: true, approve: true, cancel: false, print: true, email: false, note: false, receive: false },
    });
    server.on("PUT", /\/sales\/invoices\/inv1$/, { id: "inv1" });
    const u = userEvent.setup();
    show(<InvoiceFormView invoiceId="inv1" />);
    expect(await screen.findByTestId("from-challan")).toBeTruthy();
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations().some((c) => c.method === "PUT")).toBe(true));
    const put = server.mutations().find((c) => c.method === "PUT");
    expect(put?.body).toMatchObject({ challanId: "dc1", version: 2,
      lines: [{ itemId: "i1", challanLineNo: 1, godownId: "g1", manufacturerId: "m1", packId: "k1" }] });
    expect(put?.body).not.toHaveProperty("lineDraft");
    expect(JSON.stringify(put?.body)).not.toContain("lineDraft");
  });

  it("lets a draft made from an order take the manufacturer and pack on its existing line", async () => {
    const server = setup();
    server.on("GET", /\/sales\/invoices\/inv2$/, {
      id: "inv2", number: null, status: "draft", branch: { id: "b-pl", code: "OVPL", name: "Palamu" }, businessType: { id: T.mfms.typeId, name: "MFMS" },
      linked: true, customerId: "cu1", customer: { ...customer }, invoiceDate: "2026-06-15", dueDate: "2026-06-15", placeOfSupply: "20", placeOfSupplyName: "Jharkhand",
      supplyType: "intra", reference: "SO 7", notes: "", challanId: null,
      lines: [{ itemId: "i1", description: "Synthetic cement", hsn: "2523", quantity: "2.000", unit: "BAG", rate: "350.00", discountPct: "0.00", taxable: "700.00",
        gstRate: "18.00", cgst: "63.00", sgst: "63.00", igst: "0.00", total: "826.00", challanLineNo: null, godownId: null, manufacturerId: null, packId: null }],
      subtotal: "700.00", cgst: "63.00", sgst: "63.00", igst: "0.00", roundOff: "0.00", total: "826.00", amountPaid: "0.00", amountCredited: "0.00",
      balance: "826.00", paymentStatus: "unpaid", payments: [], printCount: 0, version: 1, createdBy: "Synthetic", createdAt: "2026-06-15T00:00:00Z",
      updatedBy: null, updatedAt: null, postedBy: null, postedAt: null, cancelledBy: null, cancelledAt: null, cancelReason: null, emails: [],
      can: { edit: true, delete: true, approve: true, cancel: false, print: true, email: false, note: false, receive: false },
    });
    server.on("PUT", /\/sales\/invoices\/inv2$/, { id: "inv2" });
    const u = userEvent.setup();
    show(<InvoiceFormView invoiceId="inv2" />);
    await screen.findByTestId("maker-select");
    await u.selectOptions(screen.getByLabelText("Line 1 manufacturer"), "m1");
    await u.selectOptions(screen.getByLabelText("Line 1 pack"), "k1");
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations().some((c) => c.method === "PUT")).toBe(true));
    const put = server.mutations().find((c) => c.method === "PUT");
    expect(put?.body).toMatchObject({ version: 1, reference: "SO 7",
      lines: [{ itemId: "i1", quantity: "2", rate: "350.00", manufacturerId: "m1", packId: "k1", challanLineNo: null }] });
  });
});

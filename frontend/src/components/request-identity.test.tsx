/**
 * Request identity on the common entry forms. A missing or throwing generator keeps the form,
 * blocks the write, and recovers on Try again. One identity is reused on an uncertain retry.
 * Synthetic data only.
 */
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { saveContext } from "@/lib/operational-context";
import { branchRights, docOptions, journalOptions, paymentOptions } from "@/test/forms";
import { installServer } from "@/test/server";
import { me, T, world } from "@/test/world";
import { makeRequestIdentity, REQUEST_IDENTITY_ERROR } from "@/lib/request-identity";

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
const { BillFormView } = await import("@/components/purchase/bill-form");
const { JournalFormView } = await import("@/components/finance/journal-form");
const { PaymentFormView } = await import("@/components/finance/payment-form");

const ALL = ["VIEW", "CREATE", "EDIT", "APPROVE"] as const;

function show(page: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <AppShell>{page}</AppShell>
    </QueryClientProvider>,
  );
}

function setupInvoice() {
  const w = world();
  h.me = me([w.sdfa, w.sdct]);
  h.perms = branchRights(w.sdfa, "sales.invoice", { "b-pl": [...ALL] }, { operationalScope: "enforce" });
  const server = installServer();
  server.on("GET", /\/sales\/invoices\/options$/, docOptions(w.sdfa, { "b-pl": [...ALL] }, true));
  server.on("POST", /\/sales\/invoices$/, { id: "new-1" });
  server.otherwise({ rows: [], items: [], total: 0 });
  saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
  return server;
}

beforeEach(() => {
  vi.restoreAllMocks();
});

describe("request identity", () => {
  it("refuses a missing or throwing generator and never invents a weak key", () => {
    vi.spyOn(crypto, "randomUUID").mockImplementation(() => {
      throw new Error("randomUUID unavailable");
    });
    expect(() => makeRequestIdentity()).toThrow(REQUEST_IDENTITY_ERROR);
    Object.defineProperty(crypto, "randomUUID", { configurable: true, value: undefined });
    expect(() => makeRequestIdentity()).toThrow(REQUEST_IDENTITY_ERROR);
  });

  it("keeps a new invoice on screen when randomUUID throws, blocks save, and recovers", async () => {
    const server = setupInvoice();
    vi.spyOn(crypto, "randomUUID").mockImplementation(() => {
      throw new Error("randomUUID unavailable");
    });
    const u = userEvent.setup();
    show(<InvoiceFormView />);
    expect(await screen.findByText(/This entry cannot be saved yet/)).toBeTruthy();
    await u.type(await screen.findByLabelText("Notes"), "Keep this text");
    expect((screen.getByRole("button", { name: /save draft/i }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.submit(screen.getByLabelText("Notes").closest("form") as HTMLFormElement);
    expect(server.mutations()).toHaveLength(0);
    vi.spyOn(crypto, "randomUUID").mockReturnValue("11111111-1111-4111-8111-111111111111");
    await u.click(screen.getByRole("button", { name: "Try again" }));
    expect(screen.queryByText(/This entry cannot be saved yet/)).toBeNull();
    expect((screen.getByLabelText("Notes") as HTMLTextAreaElement).value).toBe("Keep this text");
    expect((screen.getByRole("button", { name: /save draft/i }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("reuses one invoice identity after an uncertain failure and a repeated submit", async () => {
    const server = setupInvoice();
    let posts = 0;
    server.replace("POST", /\/sales\/invoices$/, () => {
      posts += 1;
      if (posts === 1) throw new Error("network");
      return { id: "new-1" };
    });
    vi.spyOn(crypto, "randomUUID").mockReturnValue("22222222-2222-4222-8222-222222222222");
    const u = userEvent.setup();
    show(<InvoiceFormView />);
    await screen.findByLabelText("Notes");
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations().length).toBeGreaterThan(0));
    const first = server.mutations()[0].key;
    expect(first).toBe("22222222-2222-4222-8222-222222222222");
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations().filter((c) => c.method === "POST").length).toBeGreaterThan(1));
    const keys = server.mutations().filter((c) => c.method === "POST" && c.path.endsWith("/sales/invoices")).map((c) => c.key);
    expect(new Set(keys).size).toBe(1);
    expect(keys.every((k) => k === first)).toBe(true);
  });

  it.each([
    ["purchase bill", "purchase.bill", /\/purchase\/bills\/options$/, (c: ReturnType<typeof world>["sdfa"]) => docOptions(c, { "b-pl": [...ALL] }, true), () => <BillFormView />],
    ["journal", "finance.journal", /\/finance\/journals\/options$/, (c: ReturnType<typeof world>["sdfa"]) => journalOptions(c, { "b-pl": [...ALL] }), () => <JournalFormView />],
    ["payment", "finance.payment", /\/finance\/payments\/options$/, (c: ReturnType<typeof world>["sdfa"]) => paymentOptions(c, { "b-pl": [...ALL] }), () => <PaymentFormView />],
  ] as const)("keeps a new %s on screen when randomUUID throws and sends nothing", async (_name, resource, options, body, page) => {
    const w = world();
    h.me = me([w.sdfa, w.sdct]);
    h.perms = branchRights(w.sdfa, resource, { "b-pl": [...ALL] }, { operationalScope: "enforce" });
    const server = installServer();
    server.on("GET", options, body(w.sdfa));
    server.otherwise({ rows: [], items: [], total: 0 });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    vi.spyOn(crypto, "randomUUID").mockImplementation(() => {
      throw new Error("randomUUID unavailable");
    });
    show(page());
    expect(await screen.findByText(/This entry cannot be saved yet/)).toBeTruthy();
    const save = screen.queryByRole("button", { name: /save draft/i }) as HTMLButtonElement | null;
    if (save) expect(save.disabled).toBe(true);
    expect(server.mutations()).toHaveLength(0);
  });
});

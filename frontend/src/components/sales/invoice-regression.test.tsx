/**
 * Invoice save sends only the API payload. Unfinished lines, stale alternate quantities
 * and unsupported charges stay off the request. Synthetic data only.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { writeFileSync } from "node:fs";
import { saveContext } from "@/lib/operational-context";
import { hasUnsavedChanges } from "@/lib/unsaved";
import { branchRights, docOptions } from "@/test/forms";
import { installServer } from "@/test/server";
import { me, T, world } from "@/test/world";

const h = vi.hoisted(() => ({ me: null as unknown, perms: null as unknown }));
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
const item = { id: "i1", code: "ITM", name: "Synthetic cement", hsn: "2523", unit: "KGS", rate: "10.00", gstRate: "18.00", altUnit: "BAG", altFactor: "50", kind: "goods" };
const plain = { id: "i3", code: "PLAIN", name: "Plain cement", hsn: "2523", unit: "KGS", rate: "10.00", gstRate: "18.00", kind: "goods" };
const customer = { id: "cu1", code: "CU1", name: "Synthetic customer", gstin: "", stateCode: "20", state: "Jharkhand", address: { line1: "", line2: "", city: "", postalCode: "" }, email: "", phone: "", creditDays: 0, isActive: true, createdAt: "", updatedAt: null, invoices: 0 };

let server: ReturnType<typeof installServer>;

function show() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <AppShell><InvoiceFormView /></AppShell>
    </QueryClientProvider>,
  );
}

async function pickCustomer(u: ReturnType<typeof userEvent.setup>) {
  await u.click(await screen.findByRole("combobox", { name: /customer/i }));
  await u.type(screen.getByRole("combobox", { name: /customer/i }), "CU1");
  await u.click(await screen.findByRole("option", { name: /Synthetic customer/ }));
}

async function pickItem(u: ReturnType<typeof userEvent.setup>, name: string) {
  const desc = await screen.findByLabelText("New line description");
  await u.click(desc);
  await u.type(desc, name.slice(0, 3));
  await u.click(await screen.findByText(name));
}

beforeEach(() => {
  const w = world();
  h.me = me([w.sdfa]);
  h.perms = branchRights(w.sdfa, "sales.invoice", { "b-pl": [...ALL] }, { operationalScope: "enforce" });
  server = installServer();
  server.on("GET", /\/sales\/invoices\/options$/, docOptions(w.sdfa, { "b-pl": [...ALL] }, true));
  server.on("GET", /\/sales\/invoices\/customers\?q=/, { items: [customer] });
  server.on("GET", /\/sales\/invoices\/items\?q=/, { items: [item, plain] });
  server.on("GET", /\/sales\/invoices\/vehicles\?q=/, { items: [] });
  server.on("GET", /\/inventory\/godown-stock\?/, { rows: [
    { itemId: "i1", godownId: "g1", godownCode: "MAIN", quantity: "500", unassigned: false },
    { itemId: "i3", godownId: "g1", godownCode: "MAIN", quantity: "500", unassigned: false },
  ] });
  server.on("GET", /\/places\/godowns\?/, { godowns: [{ id: "g1", code: "MAIN", name: "Main godown", active: true }] });
  server.on("GET", /\/pick-options\/i1$/, { itemId: "i1", unit: "KGS", productId: null, manufacturerRequired: false, manufacturers: [], units: [{ code: "KGS", name: "KGS", factor: "1", source: "item" }] });
  server.on("GET", /\/pick-options\/i3$/, { itemId: "i3", unit: "KGS", productId: null, manufacturerRequired: false, manufacturers: [], units: [{ code: "KGS", name: "KGS", factor: "1", source: "item" }] });
  server.on("POST", /\/sales\/invoices$/, { id: "inv-1" }, 201);
  server.otherwise({ rows: [], items: [], total: 0 });
  saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
  localStorage.removeItem("spj-invoice-line-mode:u1");
});

describe("sales invoice save contract", () => {
  it("omits lineDraft and keeps an unfinished card from being saved", async () => {
    const u = userEvent.setup();
    show();
    await pickCustomer(u);
    await pickItem(u, "Synthetic cement");
    await waitFor(() => expect((screen.getByLabelText("New line godown") as HTMLInputElement).value).toBe("Main godown"));
    const qty = screen.getByLabelText("New line quantity") as HTMLInputElement;
    await u.clear(qty);
    await u.type(qty, "150");
    await u.click(screen.getByRole("button", { name: "Save draft" }));
    expect(await screen.findByText("Add the line first.")).toBeTruthy();
    expect(server.calls.some((c) => c.method === "POST" && c.path.endsWith("/sales/invoices"))).toBe(false);

    await u.click(screen.getByRole("button", { name: "Add" }));
    await screen.findByTestId("saved-lines");
    await u.click(screen.getByRole("button", { name: "Save draft" }));
    await waitFor(() => expect(server.calls.some((c) => c.method === "POST" && c.path.endsWith("/sales/invoices"))).toBe(true));
    const posted = server.calls.find((c) => c.method === "POST" && c.path.endsWith("/sales/invoices"));
    expect(posted?.body).toBeTruthy();
    expect(posted?.body).not.toHaveProperty("lineDraft");
    expect(JSON.stringify(posted?.body)).not.toContain("lineDraft");
    const body = posted?.body as { lines: { quantity: string; gstRate: string }[] };
    expect(body.lines[0].quantity).toBe("150");
    expect(body.lines[0].gstRate).toBe("18.00");
    writeFileSync("/tmp/invoice-form-card-post.json", JSON.stringify(posted?.body));
  });

  it("omits lineDraft from a rows-mode save and refuses a stale alternate quantity", async () => {
    localStorage.setItem("spj-invoice-line-mode:u1", "rows");
    const u = userEvent.setup();
    show();
    await pickCustomer(u);
    const desc = await screen.findByLabelText("Line 1 description");
    await u.click(desc);
    await u.type(desc, "Syn");
    await u.click(await screen.findByText("Synthetic cement"));
    const alt = screen.getByLabelText("Line 1 alternate quantity") as HTMLInputElement;
    await u.click(alt);
    await u.clear(alt);
    await u.type(alt, "2");
    await waitFor(() => expect((screen.getByLabelText("Line 1 quantity") as HTMLInputElement).value).toBe("100"));
    await u.clear(alt);
    await u.type(alt, "0");
    expect((screen.getByLabelText("Line 1 quantity") as HTMLInputElement).value).not.toBe("100");
    await u.click(screen.getByRole("button", { name: "Save draft" }));
    expect(server.calls.some((c) => c.method === "POST" && c.path.endsWith("/sales/invoices"))).toBe(false);
    await u.clear(alt);
    await u.type(alt, "3");
    await waitFor(() => expect((screen.getByLabelText("Line 1 quantity") as HTMLInputElement).value).toBe("150"));
    await u.click(screen.getByRole("button", { name: "Save draft" }));
    await waitFor(() => expect(server.calls.some((c) => c.method === "POST" && c.path.endsWith("/sales/invoices"))).toBe(true));
    const posted = server.calls.find((c) => c.method === "POST" && c.path.endsWith("/sales/invoices"));
    expect(posted?.body).not.toHaveProperty("lineDraft");
    expect(JSON.stringify(posted?.body)).not.toContain("lineDraft");
    const body = posted?.body as { lines: { quantity: string }[] };
    expect(body.lines[0].quantity).toBe("150");
    writeFileSync("/tmp/invoice-form-rows-post.json", JSON.stringify(posted?.body));
  });

  it("drops a stale base quantity when the alternate quantity no longer converts", async () => {
    const u = userEvent.setup();
    show();
    await pickCustomer(u);
    await pickItem(u, "Synthetic cement");
    await waitFor(() => expect((screen.getByLabelText("New line godown") as HTMLInputElement).value).toBe("Main godown"));
    const alt = screen.getByLabelText("New line alternate quantity") as HTMLInputElement;
    await u.click(alt);
    await u.clear(alt);
    await u.type(alt, "2");
    await waitFor(() => expect((screen.getByLabelText("New line quantity") as HTMLInputElement).value).toBe("100"));
    for (const bad of ["0", "", "0.00001"]) {
      await u.clear(alt);
      if (bad) await u.type(alt, bad);
      expect((screen.getByLabelText("New line quantity") as HTMLInputElement).value).not.toBe("100");
      await u.click(screen.getByRole("button", { name: "Add" }));
      expect(screen.queryByTestId("saved-lines")).toBeNull();
    }
    await u.clear(alt);
    await u.type(alt, "2");
    await waitFor(() => expect((screen.getByLabelText("New line quantity") as HTMLInputElement).value).toBe("100"));
    await u.click(screen.getByRole("button", { name: "Add" }));
    expect((await screen.findByTestId("saved-lines")).textContent).toContain("100");
  });

  it("disables alternate entry when the item has no mapping", async () => {
    const u = userEvent.setup();
    show();
    await pickCustomer(u);
    await pickItem(u, "Plain cement");
    const alt = await screen.findByLabelText("New line alternate quantity") as HTMLInputElement;
    expect(alt.readOnly).toBe(true);
    await u.click(alt);
    expect(alt.readOnly).toBe(true);
  });

  it("keeps dispatch details on the form and says they are not saved", async () => {
    const u = userEvent.setup();
    show();
    await u.click(await screen.findByRole("button", { name: "Dispatch" }));
    expect(screen.getByText("These details stay on this form only. They are not saved with the invoice.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    expect(screen.getByRole("button", { name: "Keep on this form" })).toBeTruthy();
    await u.type(screen.getByLabelText("Driver Name"), "Ramesh");
    await u.click(screen.getByRole("button", { name: "Keep on this form" }));
    expect(hasUnsavedChanges()).toBe(true);
  });
});

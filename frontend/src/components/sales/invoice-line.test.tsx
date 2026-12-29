/**
 * Sales invoice lines take HSN, unit and GST from the item and keep them locked. Quantity can be
 * typed in the item unit or the alternate unit; the other quantity fills from the item's factor.
 * Synthetic data only.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { saveContext } from "@/lib/operational-context";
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
const item = { id: "i1", code: "ITM", name: "Synthetic cement", hsn: "2523", unit: "KGS", rate: "10.00", gstRate: "18.00", altUnit: "BAG", altFactor: "50" };

function show() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <AppShell><InvoiceFormView /></AppShell>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  const w = world();
  h.me = me([w.sdfa]);
  h.perms = branchRights(w.sdfa, "sales.invoice", { "b-pl": [...ALL] }, { operationalScope: "enforce" });
  const server = installServer();
  server.on("GET", /\/sales\/invoices\/options$/, docOptions(w.sdfa, { "b-pl": [...ALL] }, true));
  server.on("GET", /\/sales\/invoices\/items\?q=/, { items: [item] });
  server.on("GET", /\/pick-options\/i1$/, { itemId: "i1", unit: "KGS", productId: null, manufacturerRequired: false, manufacturers: [], units: [{ code: "KGS", name: "KGS", factor: "1", source: "item" }] });
  server.otherwise({ rows: [], items: [], total: 0 });
  saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
});

describe("sales invoice line master fields", () => {
  it("locks HSN, unit and GST from the item and converts quantity both ways", async () => {
    const u = userEvent.setup();
    show();
    const desc = await screen.findByLabelText("New line description");
    expect(screen.getByRole("button", { name: "Pick from stock" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Add line" })).toBeNull();
    expect(screen.getByRole("button", { name: "Add" })).toBeTruthy();
    expect((screen.getByLabelText("New line HSN or SAC code") as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByLabelText("New line unit") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("New line unit") as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByLabelText("New line GST rate") as HTMLSelectElement).value).toBe("");
    expect((screen.getByLabelText("New line alternate quantity") as HTMLInputElement).disabled).toBe(false);
    await u.click(desc);
    await u.type(desc, "ITM");
    await u.click(await screen.findByText("Synthetic cement"));
    expect((screen.getByLabelText("New line HSN or SAC code") as HTMLInputElement).value).toBe("2523");
    expect((screen.getByLabelText("New line unit") as HTMLInputElement).value).toBe("KGS");
    expect((screen.getByLabelText("New line GST rate") as HTMLSelectElement).disabled).toBe(true);
    expect((screen.getByLabelText("New line alternate unit") as HTMLInputElement).value).toBe("BAG");
    expect((screen.getByLabelText("New line alternate unit") as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByLabelText("New line GST rate") as HTMLSelectElement).value).toBe("18.00");
    const qty = screen.getByLabelText("New line quantity") as HTMLInputElement;
    await u.clear(qty);
    await u.type(qty, "100");
    await waitFor(() => expect((screen.getByLabelText("New line alternate quantity") as HTMLInputElement).value).toBe("2"));
    const alt = screen.getByLabelText("New line alternate quantity") as HTMLInputElement;
    await u.clear(alt);
    await u.type(alt, "3");
    await waitFor(() => expect((screen.getByLabelText("New line quantity") as HTMLInputElement).value).toBe("150"));
    expect(screen.queryByTestId("saved-lines")).toBeNull();
    await u.click(screen.getByRole("button", { name: "Add" }));
    const saved = await screen.findByTestId("saved-lines");
    expect(saved.textContent).toContain("Sr. No");
    expect(saved.textContent).toContain("Action");
    expect(saved.textContent).toContain("Synthetic cement");
    expect(saved.textContent).toContain("150");
    expect((screen.getByLabelText("New line description") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("New line unit") as HTMLInputElement).value).toBe("");
    await u.click(screen.getByRole("button", { name: "Edit line 1" }));
    expect((screen.getByLabelText("New line description") as HTMLInputElement).value).toBe("Synthetic cement");
    expect((screen.getByLabelText("New line quantity") as HTMLInputElement).value).toBe("150");
    expect(screen.getByRole("button", { name: "Update" })).toBeTruthy();
    const editQty = screen.getByLabelText("New line quantity") as HTMLInputElement;
    await u.clear(editQty);
    await u.type(editQty, "50");
    await u.click(screen.getByRole("button", { name: "Update" }));
    expect((await screen.findByTestId("saved-lines")).textContent).toContain("50");
    expect(screen.getByRole("button", { name: "Add" })).toBeTruthy();
    await u.click(screen.getByRole("button", { name: "Delete line 1" }));
    expect(screen.queryByTestId("saved-lines")).toBeNull();
  });
});

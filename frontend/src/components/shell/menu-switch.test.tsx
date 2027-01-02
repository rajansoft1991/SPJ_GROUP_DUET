/**
 * MASTER-01: the Business / Modules switch in the real shell (top bar, sidebar, top menu, mobile
 * drawer) around a real entry page. Switching changes navigation only: the open page is never
 * remounted, the URL never changes, focus stays where it was, and nothing is sent. A deliberate save
 * afterwards creates exactly one document. Synthetic data only; requests go to an in-test server.
 */
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { loadContext, saveContext, type OperationalView } from "@/lib/operational-context";
import type { Action, MeResponse, PermissionsResponse } from "@/lib/types";
import { TooltipProvider } from "@/components/ui/overlay";
import { docOptions } from "@/test/forms";
import { installServer } from "@/test/server";
import { me, perms, T, world } from "@/test/world";

const h = vi.hoisted(() => ({
  push: vi.fn(),
  replace: vi.fn(),
  me: null as unknown as MeResponse,
  perms: null as unknown as PermissionsResponse,
  layout: "vertical" as "vertical" | "horizontal",
  path: "/c/c-sdfa/sales/invoices/new",
}));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: h.push, replace: h.replace, refresh: vi.fn(), back: vi.fn(), prefetch: vi.fn() }),
  useParams: () => ({ companyId: "c-sdfa" }),
  usePathname: () => h.path,
  useSearchParams: () => new URLSearchParams(),
}));
vi.mock("@/lib/session", () => ({
  useMe: () => ({ data: h.me, error: null, refetch: vi.fn() }),
  usePermissions: () => ({ data: h.perms, error: null, refetch: vi.fn() }),
  useSignOut: () => vi.fn(),
  PreferencesSync: () => null,
  rememberCompany: vi.fn(),
}));
vi.mock("@/lib/preferences", () => ({
  usePreferences: () => ({ prefs: { layout: h.layout, sidebarCollapsed: false, theme: "light" }, update: vi.fn(), resolvedTheme: "light" }),
}));
// The account, theme and notification menus are not under test here.
vi.mock("@/components/shell/menus", () => ({ CustomizerButton: () => null, NotificationsMenu: () => null, ThemeMenu: () => null, UserMenu: () => null }));
vi.mock("@/components/shell/appearance", () => ({ Customizer: () => null }));
vi.mock("@/components/shell/command-palette", () => ({ CommandPalette: () => null }));

const { AppShell } = await import("@/components/shell/app-shell");
const { InvoiceFormView } = await import("@/components/sales/invoice-form");

const ALL: Action[] = ["VIEW", "CREATE", "EDIT", "APPROVE"];
const MODULES = ["sales", "purchase", "inventory", "manufacturing", "pos", "finance", "hr", "payroll", "reports", "admin"];
const KEY = "spj-menu-style:u1:g1";

function setup(opts: { rights?: PermissionsResponse["permissions"]; modules?: string[] } = {}) {
  const w = world({ wide: false });
  h.me = me([w.sdfa, w.sdct]);
  const rights = opts.rights ?? { "sales.invoice": ALL, "purchase.bill": ALL, "finance.payment": ALL, "reports.sales": ["VIEW"], "sales.customer": ["VIEW"] };
  h.perms = perms(w.sdfa, { modules: opts.modules ?? MODULES, operationalScope: "off", permissions: rights, scopedPermissions: rights });
  const server = installServer();
  server.on("GET", /\/sales\/invoices\/options$/, docOptions(w.sdfa, { "b-pl": ALL }, false));
  server.on("POST", /\/sales\/invoices$/, { id: "new-1" });
  server.otherwise({ rows: [], items: [], total: 0 });
  return { server, w };
}

function renderShell(page: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <AppShell>{page}</AppShell>
      </TooltipProvider>
    </QueryClientProvider>,
  );
}

/** The switch shown in the top bar (desktop) or in the open drawer (mobile). */
const switchIn = (root: HTMLElement = document.body) => within(within(root).getAllByRole("radiogroup", { name: "Menu style" })[0]);
const choose = (u: ReturnType<typeof userEvent.setup>, style: "Business" | "Modules", root?: HTMLElement) => u.click(switchIn(root).getByRole("radio", { name: style }));
const checked = (root?: HTMLElement) => switchIn(root).getByRole("radio", { checked: true }).textContent;
const notes = () => screen.getByLabelText("Notes") as HTMLTextAreaElement;
// hidden: true, because the open mobile drawer hides the page from the accessibility tree.
const lineRows = () => screen.queryAllByRole("button", { name: /delete line/i, hidden: true }).length;

beforeEach(() => {
  localStorage.removeItem("spj-invoice-line-mode:u1");
  h.push.mockReset();
  h.replace.mockReset();
  h.layout = "vertical";
  h.path = "/c/c-sdfa/sales/invoices/new";
  window.innerWidth = 1280;
});

describe.each([
  ["vertical", "desktop 1280px", 1280],
  ["horizontal", "desktop 1280px", 1280],
  ["vertical", "mobile 375px", 375],
  ["horizontal", "mobile 375px", 375],
] as const)("an open sales invoice, %s layout, %s", (layout, _w, width) => {
  it("keeps notes, lines, focus, context and URL across repeated switching, sends nothing, then saves exactly one", async () => {
    h.layout = layout;
    window.innerWidth = width;
    const { server } = setup();
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const before = loadContext("u1", "c-sdfa");
    const u = userEvent.setup();
    renderShell(<InvoiceFormView />);

    const field = await screen.findByLabelText("Notes");
    await u.type(field, "Deliver after 5 PM");
    expect(screen.getByRole("button", { name: "Data line" })).toBeTruthy();
    expect(screen.getByLabelText("New line description")).toBeTruthy();
    const lines = lineRows();
    await u.click(field); // focus back in the notes

    // Mobile: the switch is in the drawer, not behind Settings. Desktop: in the top bar.
    let root: HTMLElement | undefined;
    if (width < 1024) {
      await u.click(screen.getByRole("button", { name: "Open menu" }));
      root = await screen.findByRole("dialog");
    }
    expect(checked(root)).toMatch(/Modules/); // existing user, nothing saved: Modules
    for (const style of ["Business", "Modules", "Business", "Modules", "Business"] as const) {
      await choose(u, style, root);
      expect(checked(root)).toMatch(style);
      expect(notes()).toBe(field); // same element: the editor was never remounted
      expect(notes().value).toBe("Deliver after 5 PM");
      expect(lineRows()).toBe(lines);
      if (!root) expect(document.activeElement).toBe(field); // focus stays in the notes
    }
    expect(localStorage.getItem(KEY)).toBe("business");
    expect(h.push).not.toHaveBeenCalled();
    expect(h.replace).not.toHaveBeenCalled();
    expect(loadContext("u1", "c-sdfa")).toEqual(before);
    expect(server.mutations()).toHaveLength(0);

    if (root) fireEvent.keyDown(root, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await u.click(screen.getByRole("button", { name: /save draft/i }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ notes: "Deliver after 5 PM", branchId: "b-pl" });
  });
});

describe("what each menu shows", () => {
  it("vertical: Business groups by purpose with the context; its Sales invoice opens the editor the list's Add opens", async () => {
    setup();
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const u = userEvent.setup();
    renderShell(<div>page</div>);
    const nav = () => screen.getByRole("navigation", { name: /main/i });
    await screen.findByText("page");
    expect(within(nav()).getByRole("button", { name: "Sales" })).toBeTruthy();
    expect(within(nav()).queryByText("Vouchers & transactions")).toBeNull();
    expect(screen.queryByTestId("business-context")).toBeNull();

    await choose(u, "Business");
    expect(within(nav()).getByRole("button", { name: "Sales" })).toBeTruthy();
    expect(within(nav()).getByRole("button", { name: "Purchase" })).toBeTruthy();
    expect(within(nav()).getByRole("button", { name: "Finance" })).toBeTruthy();
    expect(within(nav()).queryByRole("button", { name: "Registers" })).toBeNull();
    expect(within(nav()).queryByRole("button", { name: "Orders & workflows" })).toBeNull();
    expect(within(nav()).getByRole("button", { name: "Reports" })).toBeTruthy();
    expect(within(nav()).getByText("Reports")).toBeTruthy();
    expect(within(nav()).queryByRole("link", { name: /^Customers$/ })).toBeNull();
    expect(within(nav()).queryByText("Administration")).toBeNull(); // no admin right: not shown in either menu
    const link = within(nav()).getByRole("link", { name: "New Sales invoice" });
    expect(link.getAttribute("href")).toBe("/c/c-sdfa/sales/invoices/new");
    expect(within(nav()).getByRole("link", { name: /^Sales invoices$/ }).getAttribute("href")).toBe("/c/c-sdfa/sales/invoices");
    expect(within(nav()).queryByRole("link", { name: /^Sales invoice$/ })).toBeNull();

    const card = screen.getByTestId("business-context");
    expect(card.textContent).toContain("Sri Durga Fertilizer Agency");
    expect(card.textContent).toContain("Palamu (OVPL)");
    expect(card.textContent).toContain("Agri Inputs › Fertilizer › Fertilizer Wholesale MFMS");
  });

  it("Business shows company-level work honestly and never picks the first or primary type", async () => {
    setup();
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: null, typeId: null });
    localStorage.setItem(KEY, "business");
    renderShell(<div>page</div>);
    const card = await screen.findByTestId("business-context");
    expect(card.textContent).toContain("Company level · no branch chosen");
    expect(card.textContent).toContain("Company-level work · no line of business");
    expect(card.textContent).not.toContain("Fertilizer Retail");
  });

  it("a report-only user sees only Reports in Business, and no new-entry links", async () => {
    setup({ rights: { "reports.sales": ["VIEW"], "reports.gst": ["VIEW"] } });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    localStorage.setItem(KEY, "business");
    renderShell(<div>page</div>);
    const nav = await screen.findByRole("navigation", { name: /main/i });
    expect(within(nav).getByText("Reports")).toBeTruthy();
    for (const t of ["Sales", "Purchase", "Masters", "Administration"]) expect(within(nav).queryByRole("button", { name: t })).toBeNull();
    expect(within(nav).queryByRole("link", { name: "New Sales invoice" })).toBeNull();
  });

  it("a disabled module stays out of Business too", async () => {
    setup({ modules: MODULES.filter((m) => m !== "sales") });
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    localStorage.setItem(KEY, "business");
    renderShell(<div>page</div>);
    const nav = await screen.findByRole("navigation", { name: /main/i });
    expect(within(nav).getByRole("link", { name: "New Purchase bill" })).toBeTruthy();
    expect(within(nav).queryByRole("link", { name: "New Sales invoice" })).toBeNull();
    expect(within(nav).queryByRole("link", { name: /^Customers$/ })).toBeNull();
  });

  it("horizontal: the switch sits in the top bar and the Business groups replace the module menus", async () => {
    h.layout = "horizontal";
    setup();
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const u = userEvent.setup();
    renderShell(<div>page</div>);
    await screen.findByText("page");
    expect(screen.getByRole("button", { name: /^Sales$/ })).toBeTruthy();
    await choose(u, "Business");
    expect(screen.getByRole("button", { name: /^Sales$/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: /^Purchase$/ })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Registers$/ })).toBeNull();
    expect(screen.getByTestId("business-context").textContent).toContain("Palamu (OVPL)");
  });
});

describe("the saved choice", () => {
  it("is remembered per user and group, and another user on the same browser starts from Modules", async () => {
    setup();
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    localStorage.setItem(KEY, "business");
    const first = renderShell(<div>page</div>);
    await screen.findByText("page");
    expect(checked()).toMatch(/Business/);
    first.unmount();

    const w = world({ wide: false });
    h.me = me([w.sdfa], "u2");
    renderShell(<div>page</div>);
    await screen.findByText("page");
    expect(checked()).toMatch(/Modules/);
    expect(localStorage.getItem("spj-menu-style:u2:g1")).toBeNull();
  });
});

describe.each(["company", "type", "branch"] as OperationalView[])("selector view %s", (view) => {
  it("switching keeps the saved context exactly as it was", async () => {
    setup();
    saveContext("u1", { view, companyId: "c-sdfa", branchId: "b-pc", typeId: T.cement.typeId });
    const before = loadContext("u1", "c-sdfa");
    const u = userEvent.setup();
    renderShell(<div>page</div>);
    await screen.findByText("page");
    await choose(u, "Business");
    expect(screen.getByTestId("business-context").textContent).toContain("Construction › Cement › Cement Dealership");
    await choose(u, "Modules");
    await choose(u, "Business");
    expect(loadContext("u1", "c-sdfa")).toEqual(before);
    expect(h.push).not.toHaveBeenCalled();
  });
});

/** A register page with its own state: search, sort, page and scroll. */
function Register() {
  const [q, setQ] = useState("");
  const [sort, setSort] = useState("date");
  const [page, setPage] = useState(1);
  return (
    <div>
      <input aria-label="Search register" value={q} onChange={(e) => setQ(e.target.value)} />
      <button type="button" onClick={() => setSort("amount")}>Sort by amount</button>
      <button type="button" onClick={() => setPage((p) => p + 1)}>Next page</button>
      <div data-testid="state">{`${q}|${sort}|${page}`}</div>
      <div data-testid="scroller" style={{ overflow: "auto", height: 50 }}>
        <div style={{ height: 500 }} />
      </div>
    </div>
  );
}

describe("an open register", () => {
  it("keeps its search, sort, page and scroll across switching", async () => {
    h.path = "/c/c-sdfa/sales/invoices";
    setup();
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const u = userEvent.setup();
    renderShell(<Register />);
    await u.type(await screen.findByLabelText("Search register"), "Urea");
    await u.click(screen.getByRole("button", { name: "Sort by amount" }));
    await u.click(screen.getByRole("button", { name: "Next page" }));
    const scroller = screen.getByTestId("scroller");
    scroller.scrollTop = 120;
    for (const style of ["Business", "Modules", "Business"] as const) await choose(u, style);
    expect(screen.getByTestId("state").textContent).toBe("Urea|amount|2");
    expect(screen.getByTestId("scroller")).toBe(scroller);
    expect(scroller.scrollTop).toBe(120);
    expect(h.push).not.toHaveBeenCalled();
    expect(h.replace).not.toHaveBeenCalled();
  });
});

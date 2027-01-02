/**
 * MASTER-01 correction round 1: which item is current, in the real shell (sidebar expanded and
 * collapsed, horizontal bar, mobile drawer), and the sidebar's sections. Navigation is simulated
 * through the router hooks the shell reads (usePathname / useSearchParams): changing the address
 * notifies the shell exactly as a route change would. These are component tests in jsdom, not a
 * full app in a real browser. Synthetic data only.
 */
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { saveContext } from "@/lib/operational-context";
import { ACTIONS_NEW, DESTINATIONS, ENTRY_HINT, ENTRY_LABEL, visibleMenu, type MenuGroup } from "@/lib/menu";
import { businessMenu, menuFor } from "@/lib/navigation";
import type { Action, MeResponse, PermissionsResponse } from "@/lib/types";
import { TooltipProvider } from "@/components/ui/overlay";
import { installServer } from "@/test/server";
import { me, perms, T, world } from "@/test/world";

const h = vi.hoisted(() => {
  const listeners = new Set<() => void>();
  return {
    listeners,
    path: "/c/c-sdfa/dashboard",
    search: "",
    me: null as unknown as MeResponse,
    perms: null as unknown as PermissionsResponse,
    layout: "vertical" as "vertical" | "horizontal",
    collapsed: false,
  };
});
const subscribe = (f: () => void) => {
  h.listeners.add(f);
  return () => h.listeners.delete(f);
};
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn(), back: vi.fn(), prefetch: vi.fn() }),
  useParams: () => ({ companyId: "c-sdfa" }),
  usePathname: () => useSyncExternalStore(subscribe, () => h.path),
  useSearchParams: () => new URLSearchParams(useSyncExternalStore(subscribe, () => h.search)),
}));
vi.mock("@/lib/session", () => ({
  useMe: () => ({ data: h.me, error: null, refetch: vi.fn() }),
  usePermissions: () => ({ data: h.perms, error: null, refetch: vi.fn() }),
  useSignOut: () => vi.fn(),
  PreferencesSync: () => null,
  rememberCompany: vi.fn(),
}));
vi.mock("@/lib/preferences", () => ({
  usePreferences: () => ({ prefs: { layout: h.layout, sidebarCollapsed: h.collapsed, theme: "light" }, update: vi.fn(), resolvedTheme: "light" }),
}));
vi.mock("@/components/shell/menus", () => ({ CustomizerButton: () => null, NotificationsMenu: () => null, ThemeMenu: () => null, UserMenu: () => null }));
vi.mock("@/components/shell/appearance", () => ({ Customizer: () => null }));
vi.mock("@/components/shell/command-palette", () => ({ CommandPalette: () => null }));

const { AppShell } = await import("@/components/shell/app-shell");
const { NavTree } = await import("@/components/shell/nav-tree");
const { CompanyContext, NavContext } = await import("@/components/shell/context");

const ALL: Action[] = ["VIEW", "CREATE", "EDIT", "APPROVE"];
const MODULES = ["sales", "purchase", "inventory", "manufacturing", "pos", "finance", "hr", "payroll", "reports", "admin"];
const every = (acts: Action[]) => Object.fromEntries([...new Set(DESTINATIONS.map((x) => x.resource))].map((r) => [r, acts]));

function setup(opts: { style?: "business" | "modules"; rights?: Action[]; modules?: string[]; groupAdmin?: boolean } = {}) {
  const w = world({ wide: false });
  h.me = me([w.sdfa, w.sdct]);
  const rights = every(opts.rights ?? ALL);
  h.perms = perms(w.sdfa, {
    modules: opts.modules ?? MODULES, operationalScope: "off", permissions: rights, scopedPermissions: rights,
    groupAdmin: opts.groupAdmin ?? true, superAdmin: false,
  });
  installServer().otherwise({ rows: [], items: [], total: 0 });
  saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
  localStorage.setItem("spj-menu-style:u1:g1", opts.style ?? "business");
  return w;
}

/** Moves to an address the way the router does: the shell's hooks see the new path and query. */
function go(url: string) {
  const [path, search = ""] = url.split("?");
  act(() => {
    h.path = path;
    h.search = search;
    h.listeners.forEach((f) => f());
  });
}

function renderShell() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <AppShell>
          <div>page</div>
        </AppShell>
      </TooltipProvider>
    </QueryClientProvider>,
  );
}

/** Every element marked as the current page (links in the sidebar, menu items in a dropdown). */
const current = (root: HTMLElement) => [...root.querySelectorAll<HTMLElement>('[aria-current="page"]')];
const sidebar = () => screen.getByRole("navigation", { name: "Main menu" });
const href = (path: string) => `/c/c-sdfa/${path}`;

let errors: ReturnType<typeof vi.spyOn>;
beforeEach(() => {
  h.layout = "vertical";
  h.collapsed = false;
  h.path = "/c/c-sdfa/dashboard";
  h.search = "";
  window.innerWidth = 1280;
  errors = vi.spyOn(console, "error");
});
afterEach(() => {
  // No React warning of any kind, duplicate keys included, while menus render and change.
  const keyWarnings = errors.mock.calls.filter((c) => String(c[0]).includes("same key") || String(c.join(" ")).includes("same key"));
  expect(keyWarnings).toEqual([]);
  errors.mockRestore();
});

describe("one current item: sidebar, expanded (point 2)", () => {
  it("on sales/invoices/new with Sales and Purchase open, only Sales invoice is current", async () => {
    setup();
    const u = userEvent.setup();
    renderShell();
    await screen.findByText("page");
    go(href("sales/invoices/new"));
    await u.click(within(sidebar()).getByRole("button", { name: "Purchase" })); // open another group by hand too
    expect(within(sidebar()).getByRole("button", { name: "Sales" }).getAttribute("aria-expanded")).toBe("true");
    expect(within(sidebar()).getByRole("button", { name: "Purchase" }).getAttribute("aria-expanded")).toBe("true");
    expect(current(sidebar())).toHaveLength(1);
    expect(within(sidebar()).getByRole("link", { name: "Sales invoices" })).toBe(current(sidebar())[0]);
    expect(current(sidebar())[0].getAttribute("href")).toBe(href("sales/invoices"));
    expect(within(sidebar()).getByRole("link", { name: "New Sales invoice" }).getAttribute("href")).toBe(href("sales/invoices/new"));
    expect(sidebar().querySelectorAll("[data-active-group]")).toHaveLength(1);
  });

  it("each of the 14 shortcuts is the single current item on its own page, by navigating to it from its link", async () => {
    setup();
    renderShell();
    await screen.findByText("page");
    const shown = ACTIONS_NEW.filter((a, i, all) => all.findIndex((x) => x.of === a.of) === i);
    for (const a of shown) {
      const link = within(sidebar()).getByRole("link", { name: a.title.startsWith("New ") ? a.title : `New ${a.title}`, hidden: true });
      expect(link.getAttribute("href"), a.key).toBe(href(a.path));
      go(link.getAttribute("href")!);
      const cur = current(sidebar());
      expect(cur, a.key).toHaveLength(1);
      expect(cur[0].getAttribute("href"), a.key).toBe(href(DESTINATIONS.find((d) => d.key === a.of)!.path));
      expect(link.getAttribute("title"), a.key).toBe(`${ENTRY_LABEL[a.entry]}. ${ENTRY_HINT[a.entry]}`);
    }
    expect(within(sidebar()).queryByRole("link", { name: "New Payment", hidden: true })).toBeNull();
  });

  it("payments: the action, not the register, is current for either kind; a kind change on the same path, back and forward, and no kind (the form's receipt)", async () => {
    setup();
    renderShell();
    await screen.findByText("page");
    const name = () => current(sidebar()).map((l) => l.getAttribute("href"));
    go(href("finance/payments/new?kind=payment"));
    expect(name()).toEqual([href("finance/payments")]);
    expect(within(sidebar()).getByRole("button", { name: "Finance" }).getAttribute("aria-expanded")).toBe("true");
    go(href("finance/payments/new?kind=receipt&party=p1")); // same path, kind switched, an extra value
    expect(name()).toEqual([href("finance/payments")]);
    go(href("finance/payments/new?kind=payment")); // back
    expect(name()).toEqual([href("finance/payments")]);
    go(href("finance/payments/new")); // deep link with no kind: the form opens a receipt
    expect(name()).toEqual([href("finance/payments")]);
    go(href("finance/payments/x1/edit")); // a draft: its register
    expect(name()).toEqual([href("finance/payments")]);
  });

  it("detail and edit pages make the parent list current; order/new makes its shortcut current", async () => {
    setup();
    renderShell();
    await screen.findByText("page");
    go(href("sales/invoices/i1/edit"));
    expect(current(sidebar()).map((l) => l.getAttribute("href"))).toEqual([href("sales/invoices")]);
    go(href("sales/orders/new"));
    expect(current(sidebar()).map((l) => l.getAttribute("href"))).toEqual([href("sales/orders")]);
    go(href("purchase/orders/o1"));
    expect(current(sidebar()).map((l) => l.getAttribute("href"))).toEqual([href("purchase/orders")]);
  });

  it("a group the user opened stays open across navigation", async () => {
    setup();
    const u = userEvent.setup();
    renderShell();
    await screen.findByText("page");
    await u.click(within(sidebar()).getByRole("button", { name: "Reports" }));
    go(href("sales/invoices/new"));
    go(href("finance/payments/new?kind=payment"));
    expect(within(sidebar()).getByRole("button", { name: "Reports" }).getAttribute("aria-expanded")).toBe("true");
  });

  it("Modules: New falls back to the list, once", async () => {
    setup({ style: "modules" });
    renderShell();
    await screen.findByText("page");
    go(href("sales/invoices/new"));
    expect(current(sidebar()).map((l) => l.getAttribute("href"))).toEqual([href("sales/invoices")]);
    go(href("finance/payments/new?kind=payment"));
    expect(current(sidebar()).map((l) => l.getAttribute("href"))).toEqual([href("finance/payments")]);
  });
});

describe("one current item in the other menus (point 2)", () => {
  it("collapsed sidebar: one active group icon, and its flyout marks only the action", async () => {
    h.collapsed = true;
    setup();
    const u = userEvent.setup();
    renderShell();
    await screen.findByText("page");
    go(href("sales/invoices/new"));
    const active = sidebar().querySelectorAll("[data-active-group]");
    expect(active).toHaveLength(1);
    expect(active[0].getAttribute("aria-label")).toBe("Sales");
    await u.click(active[0] as HTMLElement);
    const menu = await screen.findByRole("menu");
    expect(current(menu).map((l) => l.getAttribute("href"))).toEqual([href("sales/invoices")]);
    expect(within(menu).getByTestId("entry-new.sales-invoice").getAttribute("title")).toContain("Branch and line of business");
  });

  it("horizontal: one highlighted group; on a payment, the action is current and Sales is not highlighted", async () => {
    h.layout = "horizontal";
    setup();
    const u = userEvent.setup();
    renderShell();
    await screen.findByText("page");
    const bar = screen.getByRole("navigation", { name: "Main navigation" });
    for (const [url, item, group] of [
      ["sales/invoices/new", "sales/invoices", "Sales"],
      ["finance/payments/new?kind=payment", "finance/payments", "Finance"],
      ["finance/payments/new", "finance/payments", "Finance"],
    ] as const) {
      go(href(url));
      const active = bar.querySelectorAll("[data-active-group]");
      expect(active, url).toHaveLength(1);
      expect(active[0].textContent).toContain(group);
      await u.click(active[0] as HTMLElement);
      const menu = await screen.findByRole("menu");
      expect(current(menu).map((l) => l.getAttribute("href")), url).toEqual([href(item)]);
      await u.keyboard("{Escape}");
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    }
  });

  it("mobile drawer at 375px: one current item and its group open", async () => {
    window.innerWidth = 375;
    setup();
    const u = userEvent.setup();
    renderShell();
    await screen.findByText("page");
    go(href("finance/payments/new?kind=payment"));
    await u.click(screen.getByRole("button", { name: "Open menu" }));
    const drawer = await screen.findByRole("dialog");
    expect(current(drawer).map((l) => l.getAttribute("href"))).toEqual([href("finance/payments")]);
    expect(within(drawer).getByRole("button", { name: "Finance" }).getAttribute("aria-expanded")).toBe("true");
    expect(within(drawer).getByTestId("entry-new.receipt").getAttribute("title")).toContain("Branch only");
    expect(within(drawer).queryByTestId("entry-new.payment")).toBeNull();
  });
});

describe("sections by stable id, rendered (point 3)", () => {
  const w = world({ wide: false });
  function renderTree(menu: MenuGroup[]) {
    const company = { href: (p: string) => `/c/c-sdfa/${p}`, perms: full() } as unknown as React.ContextType<typeof CompanyContext>;
    const nav = { style: "modules", chosen: true, setStyle: () => {}, menu } as unknown as React.ContextType<typeof NavContext>;
    return render(
      <TooltipProvider>
        <CompanyContext.Provider value={company}>
          <NavContext.Provider value={nav}>
            <NavTree />
          </NavContext.Provider>
        </CompanyContext.Provider>
      </TooltipProvider>,
    );
  }
  const full = (extra: Partial<PermissionsResponse> = {}) =>
    perms(w.sdfa, { modules: MODULES, operationalScope: "off", permissions: every(ALL), scopedPermissions: every(ALL), groupAdmin: true, ...extra });
  const linkKeys = (c: HTMLElement) => within(c).queryAllByRole("link", { hidden: true }).map((l) => l.getAttribute("href"));
  const sectionIds = (c: HTMLElement) => [...c.querySelectorAll("[data-section]")].map((e) => e.getAttribute("data-section"));

  it.each([
    ["normal order", (m: MenuGroup[]) => m],
    ["Reports moved between Sales and Purchase", (m: MenuGroup[]) => [m[0], m.find((g) => g.key === "reports")!, ...m.filter((g) => g.key !== "reports" && g !== m[0])]],
    ["Inventory moved after Reports", (m: MenuGroup[]) => [m[0], m.find((g) => g.key === "reports")!, m.find((g) => g.key === "inventory")!, ...m.filter((g) => g.key !== "reports" && g.key !== "inventory" && g !== m[0])]],
  ])("%s: each permitted page once, sections once each, no duplicate-key warning", (_n, shape) => {
    const menu = shape(visibleMenu(full()));
    const { container } = renderTree(menu);
    const links = linkKeys(container);
    expect(new Set(links).size).toBe(links.length);
    const homes = 2 + (menu.some((g) => g.items.some((i) => i.path === "masters")) ? 0 : 1) + (menu.some((g) => g.items.some((i) => i.path === "admin")) ? 0 : 1);
    expect(links.length).toBe(homes + menu.reduce((n, g) => n + g.items.length, 0)); // Dashboard submenu homes + every item
    const ids = sectionIds(container);
    expect(new Set(ids).size).toBe(ids.length);
    expect(ids).toEqual(ids.slice().sort((a, b) => ["daily", "modules", "insights", "setup", "organisation", "system"].indexOf(a!) - ["daily", "modules", "insights", "setup", "organisation", "system"].indexOf(b!)));
  });

  it("Organisation heading is gone; restricted and disabled-module menus stay unique", () => {
    const { container, unmount } = renderTree(visibleMenu(full()));
    expect(container.querySelector('[data-section="organisation"]')).toBeNull();
    expect(within(container).queryByRole("button", { name: "Group Business" })).toBeNull();
    unmount();
    for (const p of [
      full({ groupAdmin: false }),
      full({ modules: MODULES.filter((m) => m !== "sales" && m !== "reports") }),
      perms(w.sdfa, { modules: MODULES, operationalScope: "off", permissions: { "reports.sales": ["VIEW"] }, scopedPermissions: { "reports.sales": ["VIEW"] } }),
    ]) {
      for (const menu of [visibleMenu(p), businessMenu(p, { branchId: "b-pl" })]) {
        const r = renderTree(menu);
        const links = linkKeys(r.container);
        expect(new Set(links).size).toBe(links.length);
        r.unmount();
      }
    }
  });

  it("repeated switching between the two menus never warns and never repeats an item", async () => {
    setup({ style: "modules" });
    const u = userEvent.setup();
    renderShell();
    await screen.findByText("page");
    for (const style of ["Business", "Modules", "Business", "Modules"]) {
      await u.click(within(screen.getAllByRole("radiogroup", { name: "Menu style" })[0]).getByRole("radio", { name: style }));
      const links = linkKeys(sidebar());
      expect(new Set(links).size, style).toBe(links.length);
    }
  });
});

describe("correction round 2, point 1: navigation dropdowns fit the screen and scroll inside", () => {
  let scrolled: HTMLElement[];
  beforeEach(() => {
    scrolled = [];
    Element.prototype.scrollIntoView = function (this: HTMLElement) {
      scrolled.push(this);
    } as Element["scrollIntoView"];
  });
  afterEach(() => {
    delete (Element.prototype as Partial<Element>).scrollIntoView;
  });

  /** The panel is capped at the height Radix measures between the trigger and the screen edge. */
  function expectScrollablePanel(menu: HTMLElement) {
    expect(menu.hasAttribute("data-nav-menu")).toBe(true);
    expect(menu.className).toContain("max-h-[var(--radix-dropdown-menu-content-available-height)]");
    expect(menu.className).toContain("overflow-y-auto");
    expect(menu.className).not.toMatch(/max-h-\[\d|max-h-\d/); // no fixed desktop height
  }

  async function keyboardWalk(u: ReturnType<typeof userEvent.setup>, menu: HTMLElement) {
    const items = within(menu).getAllByRole("menuitem");
    await u.keyboard("{End}");
    expect(document.activeElement).toBe(items[items.length - 1]);
    expect(scrolled.at(-1)).toBe(items[items.length - 1]);
    await u.keyboard("{Home}");
    expect(document.activeElement).toBe(items[0]);
    expect(scrolled.at(-1)).toBe(items[0]);
    await u.keyboard("{ArrowDown}");
    expect(document.activeElement).toBe(items[1]);
    expect(scrolled.at(-1)).toBe(items[1]);
    return items;
  }

  it("horizontal, full menu: every permitted voucher is in the panel, End reaches the last one and keeps it in view, Enter opens it", async () => {
    h.layout = "horizontal";
    setup({ style: "modules" });
    const u = userEvent.setup();
    renderShell();
    await screen.findByText("page");
    const bar = screen.getByRole("navigation", { name: "Main navigation" });
    await u.click(within(bar).getByRole("button", { name: /^Sales$/ }));
    const menu = await screen.findByRole("menu");
    expectScrollablePanel(menu);
    const sales = menuFor("modules", h.perms, { branchId: "b-pl" }, "operations").find((g) => g.title === "Sales")!;
    const shown = within(menu).getAllByRole("menuitem").map((i) => i.querySelector("a")?.getAttribute("href"));
    expect(shown).toEqual(sales.items.map((i) => `/c/c-sdfa/${i.path}`)); // nothing hidden, same order
    for (const label of ["New Sales invoice", "New Credit note", "New quotation"]) expect(within(menu).getByRole("link", { name: label })).toBeTruthy();
    expect(within(menu).queryByRole("link", { name: /^Sales invoice$/ })).toBeNull();
    const items = await keyboardWalk(u, menu);
    await u.keyboard("{End}");
    expect(items.at(-1)!.textContent).toContain(sales.items.at(-1)!.title);
    await u.keyboard("{Enter}");
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull()); // Enter activates the link and closes the panel
  });

  it("horizontal: pointing at an item does not jump the panel, and Escape closes it back to its button", async () => {
    h.layout = "horizontal";
    setup();
    const u = userEvent.setup();
    renderShell();
    await screen.findByText("page");
    const bar = screen.getByRole("navigation", { name: "Main navigation" });
    const trigger = within(bar).getByRole("button", { name: /^Sales$/ });
    await u.click(trigger);
    const menu = await screen.findByRole("menu");
    await u.hover(within(menu).getAllByRole("menuitem")[3]);
    expect(scrolled).toEqual([]);
    await u.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    expect(document.activeElement).toBe(trigger);
  });

  it("collapsed sidebar flyout: same capped, scrolling panel and the same keyboard behaviour", async () => {
    h.collapsed = true;
    setup();
    const u = userEvent.setup();
    renderShell();
    await screen.findByText("page");
    await u.click(within(sidebar()).getByRole("button", { name: "Sales" }));
    const menu = await screen.findByRole("menu");
    expectScrollablePanel(menu);
    await keyboardWalk(u, menu);
    await u.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
  });

  it("Modules menu style in the horizontal bar uses the same panel", async () => {
    h.layout = "horizontal";
    setup({ style: "modules" });
    const u = userEvent.setup();
    renderShell();
    await screen.findByText("page");
    const bar = screen.getByRole("navigation", { name: "Main navigation" });
    await u.click(within(bar).getAllByRole("button", { expanded: false })[0]);
    expectScrollablePanel(await screen.findByRole("menu"));
  });
});

describe("Dashboard menu and company switch", () => {
  it("keeps Dashboard as a menu with the four home pages under it", async () => {
    setup();
    renderShell();
    await screen.findByText("page");
    const menu = sidebar();
    expect(within(menu).getByRole("button", { name: "Dashboard" }).getAttribute("aria-expanded")).toBe("true");
    expect(within(menu).getByRole("link", { name: "Dashboard" }).getAttribute("href")).toBe(href("dashboard"));
    expect(within(menu).getByRole("link", { name: "Admin Dashboard" }).getAttribute("href")).toBe(href("admin"));
    expect(within(menu).getByRole("link", { name: "Master Dashboard" }).getAttribute("href")).toBe(href("masters"));
    expect(within(menu).getByRole("link", { name: "Business Dashboard" }).getAttribute("href")).toBe(href("operations"));
  });

  it("hides the company and financial-year switch on Admin Dashboard and Master Dashboard", async () => {
    setup();
    renderShell();
    await screen.findByText("page");
    expect(screen.getByRole("button", { name: "Choose company, branch and line of business" })).toBeTruthy();
    go(href("masters"));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Choose company, branch and line of business" })).toBeNull());
    expect(screen.queryByLabelText("Working financial year")).toBeNull();
    go(href("admin"));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Choose company, branch and line of business" })).toBeNull());
    expect(screen.queryByLabelText("Working financial year")).toBeNull();
    go(href("operations"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Choose company, branch and line of business" })).toBeTruthy());
  });

  it("does not mark Master Dashboard current on a geography page", async () => {
    setup();
    renderShell();
    await screen.findByText("page");
    go(href("masters/ref/states"));
    await waitFor(() => expect(within(sidebar()).getByRole("link", { name: "State" }).getAttribute("aria-current")).toBe("page"));
    expect(within(sidebar()).getByRole("link", { name: "Master Dashboard" }).getAttribute("aria-current")).toBeNull();
  });
});

/**
 * Correction 5: the shell keeps open editors when the working context changes, and storage
 * never carries a context across users, companies or tabs. Synthetic data only.
 */
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useEffect } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { loadContext, saveContext } from "@/lib/operational-context";
import type { MeResponse, PermissionsResponse } from "@/lib/types";
import { useUnsavedChanges } from "@/lib/unsaved";
import { me, perms, T, world } from "@/test/world";
import { useCompany } from "./context";

const h = vi.hoisted(() => ({
  push: vi.fn(),
  me: null as unknown as MeResponse,
  perms: null as unknown as PermissionsResponse,
}));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: h.push, replace: vi.fn(), refresh: vi.fn(), back: vi.fn(), prefetch: vi.fn() }),
  useParams: () => ({ companyId: "c-sdfa" }),
  usePathname: () => "/c/c-sdfa/finance/journals/new",
  useSearchParams: () => new URLSearchParams(),
}));
vi.mock("@/lib/session", () => ({
  useMe: () => ({ data: h.me, error: null, refetch: vi.fn() }),
  usePermissions: () => ({ data: h.perms, error: null, refetch: vi.fn() }),
  PreferencesSync: () => null,
  rememberCompany: vi.fn(),
  useSignOut: () => vi.fn(),
}));
vi.mock("@/lib/preferences", () => ({ usePreferences: () => ({ prefs: { layout: "horizontal", sidebarCollapsed: false } }) }));
vi.mock("./top-nav", async () => {
  const { ContextSelector } = await import("./context-selector");
  const { UserMenu } = await import("./menus");
  return { TopNav: () => <><ContextSelector /><UserMenu /></> };
});
vi.mock("./horizontal-menu", () => ({ HorizontalMenu: () => null }));
vi.mock("./sidebar", () => ({ Sidebar: () => null, MobileNav: () => null, SIDEBAR_WIDTH: "", SIDEBAR_WIDTH_COLLAPSED: "" }));
vi.mock("./appearance", () => ({ Customizer: () => null }));

const { AppShell } = await import("./app-shell");
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

let mounts = 0;
/**
 * Stands in for an open editor with unsaved typing. `stable`: it keeps its work through a
 * same-company switch (as the real entry forms do, see entry-forms.test.tsx); an editor not marked
 * so is protected by a question instead.
 */
function Editor({ dirty = false, stable = true }: { dirty?: boolean; stable?: boolean }) {
  const { branchId, pending } = useCompany();
  useUnsavedChanges(dirty, stable);
  useEffect(() => {
    mounts++;
  }, []);
  return (
    <div>
      <input aria-label="narration" defaultValue="" />
      <output data-testid="working">{JSON.stringify({ branchId, pending })}</output>
    </div>
  );
}

function renderShell(dirty = false, stable = true) {
  const qc = new QueryClient();
  // A new element each time, so a rerender reaches the shell as a refetch would.
  const ui = () => (
    <QueryClientProvider client={qc}>
      <AppShell>
        <Editor dirty={dirty} stable={stable} />
      </AppShell>
    </QueryClientProvider>
  );
  const r = render(ui());
  return { ...r, again: () => r.rerender(ui()) };
}
const working = () => JSON.parse(screen.getByTestId("working").textContent!);
const panel = () => screen.getByTestId("context-panel");
const openSelector = (u: ReturnType<typeof userEvent.setup>) => u.click(screen.getByRole("button", { name: /choose company, branch and line of business/i }));

beforeEach(() => {
  mounts = 0;
  h.push.mockReset();
  const w = world();
  h.me = me([w.sdfa, w.sdct]);
  h.perms = perms(w.sdfa);
});

describe("app shell", () => {
  it("keeps a draft on cancelling company changes from the account menu and keyboard search", async () => {
    const u = userEvent.setup();
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    try {
      renderShell(true);
      const input = screen.getByLabelText("narration") as HTMLInputElement;
      await u.type(input, "Pending draft");
      await u.click(screen.getByRole("button", { name: "Account menu" }));
      await u.click(screen.getByText("Switch company"));
      expect(confirm).toHaveBeenCalledTimes(1);
      await u.keyboard("{Control>}k{/Control}");
      await u.click(within(await screen.findByRole("dialog")).getByText(h.me.companies[1].name));
      expect(confirm).toHaveBeenCalledTimes(2);
      expect(h.push).not.toHaveBeenCalled();
      expect(input.value).toBe("Pending draft");
      expect(mounts).toBe(1);
      confirm.mockReturnValue(true);
      await u.keyboard("{Control>}k{/Control}");
      await u.click(within(await screen.findByRole("dialog")).getByText(h.me.companies[1].name));
      expect(h.push).toHaveBeenCalledWith("/c/" + h.me.companies[1].id + "/dashboard");
    } finally {
      confirm.mockRestore();
    }
  });

  it("changing the branch keeps the open editor and what was typed (no remount)", async () => {
    const u = userEvent.setup();
    renderShell(true);
    await u.type(screen.getByLabelText("narration"), "Freight for Palamu");
    await openSelector(u);
    await u.click(within(panel()).getByRole("button", { name: /Sri Durga Fertilizer Agency/ }));
    await u.click(within(panel()).getByRole("button", { name: /Ranchi \(OVRN\)/ }));
    expect(working().branchId).toBe("b-rn");
    expect((screen.getByLabelText("narration") as HTMLInputElement).value).toBe("Freight for Palamu");
    expect(mounts).toBe(1);
  });

  it("an editor that would not survive a same-company switch is asked about; cancelling changes nothing", async () => {
    const u = userEvent.setup();
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    renderShell(true, false);
    const stored = { s: { ...sessionStorage }, l: { ...localStorage } };
    await u.type(screen.getByLabelText("narration"), "Keep me");
    await openSelector(u);
    await u.click(within(panel()).getByRole("button", { name: /Sri Durga Fertilizer Agency/ }));
    await u.click(within(panel()).getByRole("button", { name: /Ranchi \(OVRN\)/ }));
    expect(confirm).toHaveBeenCalled();
    expect(working().branchId).toBeNull();
    expect({ ...sessionStorage }).toEqual(stored.s);
    expect({ ...localStorage }).toEqual(stored.l);
    expect((screen.getByLabelText("narration") as HTMLInputElement).value).toBe("Keep me");
    confirm.mockReturnValue(true);
    await u.click(within(panel()).getByRole("button", { name: /Ranchi \(OVRN\)/ }));
    expect(working().branchId).toBe("b-rn");
  });

  it("switching company with unsaved work asks first; cancelling changes nothing", async () => {
    const u = userEvent.setup();
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    renderShell(true);
    await openSelector(u);
    await u.click(within(panel()).getByRole("button", { name: /Sri Durga Cement Traders/ }));
    await u.click(within(panel()).getByRole("button", { name: /Palamu \(OVP2\)/ }));
    const use = within(panel()).queryByRole("button", { name: /use this context/i });
    if (use) await u.click(use);
    expect(confirm).toHaveBeenCalled();
    expect(h.push).not.toHaveBeenCalled();
    expect(working().branchId).toBeNull();
  });

  it("refreshed permissions that remove the working branch clear it, keep the editor, and ask for a choice", async () => {
    const w = world({ wide: false });
    h.me = me([w.sdfa]);
    h.perms = perms(w.sdfa);
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.fret.typeId });
    const s = renderShell();
    expect(working().branchId).toBe("b-pl");
    // Palamu is no longer reachable through a stated grant; only Palamu Cement is.
    const sdfa = { ...w.sdfa, branches: w.sdfa.branches.map((b) => ({ ...b, scoped: b.id === "b-pc" })) };
    h.me = me([sdfa]);
    h.perms = perms(sdfa);
    act(() => s.again());
    expect(working()).toEqual({ branchId: null, pending: "branch" }); // not moved to b-pc
    expect(screen.getByText(/no longer available to you/)).toBeTruthy();
    expect(mounts).toBe(1);
  });

  it("another user signing in does not inherit the previous user's context", () => {
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: T.mfms.typeId });
    const s = renderShell();
    expect(working().branchId).toBe("b-pl");
    const w = world();
    h.me = me([w.sdfa, w.sdct], "u2");
    act(() => s.again());
    expect(working().branchId).toBeNull();
  });
});

describe("stored context", () => {
  it("is kept per user and company; a deep link to another company ignores it", () => {
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: null });
    expect(loadContext("u1", "c-sdct")).toBeNull();
    expect(loadContext("u2", "c-sdfa")).toBeNull();
    expect(loadContext("u1", "c-sdfa")?.branchId).toBe("b-pl");
  });

  it("a value stored under one company but naming another is ignored", () => {
    sessionStorage.setItem("spj-opctx:u1:c-sdfa", JSON.stringify({ companyId: "c-sdct", branchId: "b-p2" }));
    expect(loadContext("u1", "c-sdfa")).toBeNull();
  });

  it("each tab keeps its own choice; another tab only seeds a new one", () => {
    saveContext("u1", { view: "company", companyId: "c-sdfa", branchId: "b-pl", typeId: null }); // tab A
    sessionStorage.clear(); // tab B opens: only the shared seed exists
    expect(loadContext("u1", "c-sdfa")?.branchId).toBe("b-pl");
    sessionStorage.setItem("spj-opctx:u1:c-sdfa", JSON.stringify({ view: "company", companyId: "c-sdfa", branchId: "b-rn", typeId: null }));
    localStorage.setItem("spj-opctx:u1:c-sdfa", JSON.stringify({ view: "company", companyId: "c-sdfa", branchId: "b-pc", typeId: null })); // tab A again
    expect(loadContext("u1", "c-sdfa")?.branchId).toBe("b-rn"); // tab B keeps its own
  });
});

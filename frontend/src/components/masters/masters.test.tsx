/**
 * MASTER-02: the Master Dashboard and the Units of measure screen. Buttons follow the rights the
 * server returns (changing a unit needs the right given at the group); a unit is renamed, made
 * inactive or active again, never deleted, and its code cannot change. Synthetic data only; the API
 * is a test double that records each request.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import type { MasterRights, UnitOfMeasure } from "@/lib/masters";
import type { Action } from "@/lib/types";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));

const { MasterDashboardView, rightsLabel } = await import("./dashboard");
const { UnitsView } = await import("./units");

const unit = (code: string, name: string, active = true, items = 0): UnitOfMeasure => ({
  id: `u-${code}`, code, name, sortOrder: 1, active, items, updatedAt: null,
});
const VIEW: MasterRights = { view: true, create: false, edit: false };
const EDIT: MasterRights = { view: true, create: true, edit: true };

let server: ReturnType<typeof installServer>;

function show(ui: ReactNode, rights: Action[] = ["VIEW"], modules = ["admin", "inventory"]) {
  const { sdfa } = world();
  const m = me([sdfa]);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Harness
        m={m}
        companyId={sdfa.id}
        initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules, permissions: { "master.uom": rights } }) }}
      >
        {ui}
      </Harness>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  server = installServer();
});

describe("Master Dashboard", () => {
  it("shows the group, how many companies share it and the units card with counts and rights", async () => {
    server.on("GET", /\/masters\/$/, {
      group: { id: "g1", name: "Synthetic Group", companies: 3 },
      masters: [{ key: "uom", title: "Units of measure", path: "masters/units", active: 24, inactive: 1, can: VIEW }],
    });
    show(<MasterDashboardView />);
    expect(await screen.findByText("Group: Synthetic Group")).toBeTruthy();
    expect(screen.getByText(/3 companies use these lists/)).toBeTruthy();
    const card = document.querySelector("[data-master='uom']") as HTMLElement;
    expect(within(card).getByText("24 active")).toBeTruthy();
    expect(within(card).getByText("1 inactive")).toBeTruthy();
    expect(within(card).getByText("View only")).toBeTruthy();
    expect(within(card).getByRole("link", { name: /Open Units of measure/ }).getAttribute("href")).toBe("/c/c-sdfa/masters/units");
    expect(server.mutations()).toHaveLength(0);
  });

  it("is closed without the right to view units, and asks the server nothing", () => {
    show(<MasterDashboardView />, []);
    expect(screen.getByText("You cannot open Master Dashboard")).toBeTruthy();
    expect(server.calls).toHaveLength(0);
  });

  it("names the rights in plain words", () => {
    expect(rightsLabel(VIEW)).toBe("View only");
    expect(rightsLabel(EDIT)).toBe("You may add and change entries");
    expect(rightsLabel({ view: true, create: false, edit: true })).toBe("You may change entries");
  });
});

describe("Units of measure", () => {
  const list = (can: MasterRights, units = [unit("NOS", "Numbers", true, 4), unit("KGS", "Kilograms")]) => ({ units, can });

  it("view only: lists the units with no Add, Rename or status buttons", async () => {
    server.on("GET", /\/masters\/units\?/, list(VIEW));
    show(<UnitsView />);
    expect(await screen.findByText("Numbers")).toBeTruthy();
    expect(screen.getByTestId("unit-rights").textContent).toMatch(/needs the right given at the group/);
    expect(screen.queryByRole("button", { name: /Add unit/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Rename/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /inactive/ })).toBeNull();
    // History is open to anyone who may view the list.
    expect(screen.getByRole("button", { name: "History of NOS" })).toBeTruthy();
    const row = document.querySelector("[data-unit='NOS']") as HTMLElement;
    expect(within(row).getByText("4")).toBeTruthy();
  });

  it("asks the server for the chosen status and search", async () => {
    server.on("GET", /\/masters\/units\?/, list(VIEW));
    show(<UnitsView />);
    await screen.findByText("Numbers");
    expect(server.calls.at(-1)!.path).toBe("/c/c-sdfa/masters/units?status=active&q=");
    await userEvent.click(screen.getByRole("radio", { name: "Inactive" }));
    await waitFor(() => expect(server.calls.at(-1)!.path).toBe("/c/c-sdfa/masters/units?status=inactive&q="));
    await userEvent.type(screen.getByLabelText("Search units"), "kg");
    await waitFor(() => expect(server.calls.at(-1)!.path).toBe("/c/c-sdfa/masters/units?status=inactive&q=kg"));
  });

  it("adds a unit with an upper-case code, and shows the server's field message", async () => {
    server.on("GET", /\/masters\/units\?/, list(EDIT));
    server.on("POST", /\/masters\/units$/, { error: { code: "validation", message: "Check the form.", fields: { code: "The group already has the unit BOX." } } }, 422);
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: /Add unit/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "box1");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Boxes");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    expect(await within(dialog).findByText("The group already has the unit BOX.")).toBeTruthy();
    expect(server.mutations()).toEqual([expect.objectContaining({ method: "POST", path: "/c/c-sdfa/masters/units", body: { code: "BOX", name: "Boxes" } })]);
  });

  it("renames without changing the code", async () => {
    server.on("GET", /\/masters\/units\?/, list(EDIT));
    server.on("PUT", /\/masters\/units\/u-KGS$/, { id: "u-KGS" });
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: "Rename KGS" }));
    const dialog = screen.getByRole("dialog");
    expect((within(dialog).getByLabelText("Code") as HTMLInputElement).disabled).toBe(true);
    const name = within(dialog).getByLabelText("Name");
    await userEvent.clear(name);
    await userEvent.type(name, "Kilogram");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save name" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0]).toMatchObject({ method: "PUT", path: "/c/c-sdfa/masters/units/u-KGS", body: { name: "Kilogram" } });
  });

  it("makes a unit inactive only after asking, and says items keep it; nothing is deleted", async () => {
    server.on("GET", /\/masters\/units\?/, list(EDIT));
    server.on("PUT", /\/masters\/units\/u-NOS$/, { id: "u-NOS" });
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: "Make NOS inactive" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/Items that already use it keep it/)).toBeTruthy();
    expect(server.mutations()).toHaveLength(0);
    await userEvent.click(within(dialog).getByRole("button", { name: "Make inactive" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0]).toMatchObject({ method: "PUT", body: { name: "Numbers", isActive: false } });
    expect(server.calls.some((c) => c.method === "DELETE")).toBe(false);
  });

  it("shows a unit's history from every company of the group", async () => {
    server.on("GET", /\/masters\/units\?/, list(VIEW, [unit("BAG", "Bags", false)]));
    server.on("GET", /\/masters\/units\/u-BAG\/history$/, {
      history: [
        { at: "2026-12-16T10:00:00Z", action: "master.uom_deactivated", details: { code: "BAG" }, userName: "Synthetic Editor", company: "A2" },
        { at: "2026-12-15T10:00:00Z", action: "master.uom_updated", details: { code: "BAG", name: { from: "Bag", to: "Bags" } }, userName: "Synthetic Editor", company: "A1" },
      ],
    });
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: "History of BAG" }));
    const dialog = screen.getByRole("dialog");
    expect(await within(dialog).findByText("Made inactive")).toBeTruthy();
    expect(within(dialog).getByText("Bag → Bags")).toBeTruthy();
    expect(within(dialog).getByText(/from A2/)).toBeTruthy();
  });
});

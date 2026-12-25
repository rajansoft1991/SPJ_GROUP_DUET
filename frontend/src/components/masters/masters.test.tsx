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
import { GroupMastersContext } from "./scope";
import { installServer } from "@/test/server";
import type { MasterRights, UnitOfMeasure } from "@/lib/masters";
import { resolveListDates } from "@/lib/list-dates";
import type { Action } from "@/lib/types";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));

const { MasterDashboardView, rightsLabel } = await import("./dashboard");
const { UnitsView } = await import("./units");

const unit = (code: string, name: string, active = true, items = 0): UnitOfMeasure => ({
  id: `u-${code}`, code, name, sortOrder: 1, active, items, updatedAt: null, version: 3,
  dimension: null, baseFactor: null, decimals: null, standard: false, groupItems: items, packs: 0, locked: false,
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

  it("opens with no company chosen and links inside the group", async () => {
    server.on("GET", /\/g\/g1\/masters\/$/, {
      group: { id: "g1", name: "Synthetic Group", companies: 3 },
      masters: [{ key: "uom", title: "Units of measure", path: "masters/units", active: 24, inactive: 1, can: VIEW }],
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <GroupMastersContext.Provider value={{ groupId: "g1", name: "Synthetic Group", permissions: { "master.uom": ["VIEW"] } }}>
          <MasterDashboardView />
        </GroupMastersContext.Provider>
      </QueryClientProvider>,
    );
    expect(await screen.findByText("Group: Synthetic Group")).toBeTruthy();
    const card = document.querySelector("[data-master='uom']") as HTMLElement;
    expect(within(card).getByRole("link", { name: /Open Units of measure/ }).getAttribute("href")).toBe("/g/g1/masters/units");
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
    const dates = resolveListDates({});
    const dated = (status: string, q: string) => `/c/c-sdfa/masters/units?status=${status}&q=${q}&from=${dates.from}&to=${dates.to}`;
    expect(server.calls.at(-1)!.path).toBe(dated("active", ""));
    await userEvent.click(screen.getByRole("radio", { name: "Inactive" }));
    await waitFor(() => expect(server.calls.at(-1)!.path).toBe(dated("inactive", "")));
    await userEvent.type(screen.getByLabelText("Search units"), "kg");
    await waitFor(() => expect(server.calls.at(-1)!.path).toBe(dated("inactive", "kg")));
  });

  it("adds a unit with an upper-case code, and shows the server's field message", async () => {
    server.on("GET", /\/masters\/units\?/, list(EDIT));
    server.on("POST", /\/masters\/units$/, { error: { code: "validation", message: "Check the form.", fields: { code: "The group already has the unit BOX." } } }, 422);
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: /Add unit/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "box");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Boxes");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    expect(await within(dialog).findByText("The group already has the unit BOX.")).toBeTruthy();
    expect(server.mutations()).toEqual([expect.objectContaining({ method: "POST", path: "/c/c-sdfa/masters/units", body: { code: "BOX", name: "Boxes" } })]);
  });

  it("D4: a lost reply that already saved the unit is not shown as a conflict on retry", async () => {
    server.on("GET", /\/masters\/units\?/, list(EDIT));
    server.on("POST", /\/masters\/units$/, { error: { code: "validation", message: "Check the form.", fields: { code: "The group already has the unit BOX." } } }, 422);
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: /Add unit/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "box");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Boxes");
    server.replace("GET", /\/masters\/units\?/, list(EDIT, [unit("NOS", "Numbers", true, 4), unit("KGS", "Kilograms"), unit("BOX", "Boxes")]));
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(server.mutations()).toHaveLength(1);
  });

  it("keeps the typed unit after a failed save, and can save again", async () => {
    server.on("GET", /\/masters\/units\?/, list(EDIT));
    server.on("POST", /\/masters\/units$/, { error: { code: "internal", message: "Try again." } }, 500);
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: /Add unit/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "box");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Boxes");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    expect(await within(dialog).findByText("Try again.")).toBeTruthy();
    expect((within(dialog).getByLabelText("Code") as HTMLInputElement).value).toBe("BOX");
    expect((within(dialog).getByLabelText("Name") as HTMLInputElement).disabled).toBe(false);
    server.replace("POST", /\/masters\/units$/, { id: "u-BOX" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(2));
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
    expect(server.mutations()[0]).toMatchObject({ method: "PUT", path: "/c/c-sdfa/masters/units/u-KGS", body: { name: "Kilogram", version: 3 } });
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
    expect(server.mutations()[0]).toMatchObject({ method: "PUT", body: { isActive: false, version: 3 } });
    // Only the status is sent, so a name someone else saved meanwhile is kept.
    expect(Object.keys(server.mutations()[0].body as object).sort()).toEqual(["isActive", "version"]);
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

  // PR 35 round 1: codes are refused, never cut or changed into another valid code.
  async function openAdd() {
    server.on("GET", /\/masters\/units\?/, list(EDIT));
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: /Add unit/ }));
    return screen.getByRole("dialog");
  }

  it("refuses KG25 with a visible message, keeps what was typed and sends nothing", async () => {
    const dialog = await openAdd();
    const code = within(dialog).getByLabelText("Code") as HTMLInputElement;
    await userEvent.type(code, "KG25");
    expect(code.value).toBe("KG25");
    expect(within(dialog).getByText(/Use only the letters A to Z/)).toBeTruthy();
    expect(code.getAttribute("aria-invalid")).toBe("true");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Bag of 25 kg");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    expect(server.mutations()).toHaveLength(0);
    expect(code.value).toBe("KG25");
  });

  it("refuses punctuation and spaces inside a code", async () => {
    const dialog = await openAdd();
    const code = within(dialog).getByLabelText("Code") as HTMLInputElement;
    for (const bad of ["K.G", "KG-S", "K G", "KG/"]) {
      await userEvent.clear(code);
      await userEvent.type(code, bad);
      expect(code.value).toBe(bad);
      expect(within(dialog).getByText(/Use only the letters A to Z/)).toBeTruthy();
    }
    await userEvent.type(within(dialog).getByLabelText("Name"), "Anything");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    expect(server.mutations()).toHaveLength(0);
  });

  it("does not cut a pasted code that is too long into another code", async () => {
    const dialog = await openAdd();
    const code = within(dialog).getByLabelText("Code") as HTMLInputElement;
    await userEvent.click(code);
    await userEvent.paste("KILOGRAMS");
    expect(code.value).toBe("KILOGRAMS");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Kilograms");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    expect(within(dialog).getByText("Use 2 to 8 letters; this has 9.")).toBeTruthy();
    expect(server.mutations()).toHaveLength(0);
    // Too short and empty are refused the same way.
    await userEvent.clear(code);
    await userEvent.type(code, "K");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    expect(within(dialog).getByText("Use 2 to 8 letters; this has 1.")).toBeTruthy();
    await userEvent.clear(code);
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    expect(within(dialog).getByText("Enter 2 to 8 capital letters, such as KGS.")).toBeTruthy();
    expect(code.getAttribute("aria-describedby")).toBe("uom-code-error");
    expect(document.getElementById("uom-code-error")?.textContent).toBe("Enter 2 to 8 capital letters, such as KGS.");
    expect(server.mutations()).toHaveLength(0);
  });

  it("associates a refused unit code with the field and keeps keyboard focus on the form", async () => {
    const dialog = await openAdd();
    const code = within(dialog).getByLabelText("Code") as HTMLInputElement;
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    expect(within(dialog).getByRole("alert").textContent).toBe("Enter 2 to 8 capital letters, such as KGS.");
    expect(code.getAttribute("aria-invalid")).toBe("true");
    expect(code.getAttribute("aria-describedby")).toBe("uom-code-error");
    code.focus();
    expect(document.activeElement).toBe(code);
    await userEvent.tab();
    expect(document.activeElement).toBe(within(dialog).getByLabelText("Name"));
  });

  it("puts a valid lower-case code in capitals and adds it", async () => {
    server.on("POST", /\/masters\/units$/, { id: "u-KGS" }, 201);
    const dialog = await openAdd();
    await userEvent.type(within(dialog).getByLabelText("Code"), " kgs ");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Kilograms");
    expect(within(dialog).queryByText(/Use only the letters/)).toBeNull();
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0]).toMatchObject({ method: "POST", body: { code: "KGS", name: "Kilograms" } });
  });

  // PR 35 round 1: a change made from an older view is refused by the server, shown, and can be made again on purpose.
  const now = { id: "u-KGS", code: "KGS", name: "Kilo grams", active: false, version: 5 };
  const stale = { error: { code: "changed_meanwhile", message: "Someone else changed this unit after you opened it.", details: now } };

  it("keeps the typed name when someone else changed the unit first, and saves it again only on purpose", async () => {
    server.on("GET", /\/masters\/units\?/, list(EDIT));
    server.on("PUT", /\/masters\/units\/u-KGS$/, stale, 409);
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: "Rename KGS" }));
    const dialog = screen.getByRole("dialog");
    const name = within(dialog).getByLabelText("Name") as HTMLInputElement;
    await userEvent.clear(name);
    await userEvent.type(name, "Kilogram");
    const lists = () => server.calls.filter((c) => c.method === "GET" && c.path.includes("/masters/units?")).length;
    const before = lists();
    await userEvent.click(within(dialog).getByRole("button", { name: "Save name" }));
    expect(await within(dialog).findByText(/It is now named Kilo grams and is inactive/)).toBeTruthy();
    expect(name.value).toBe("Kilogram");
    // The list behind the dialog is read again, so it shows the unit as it is now.
    await waitFor(() => expect(lists()).toBeGreaterThan(before));
    expect(server.mutations()).toHaveLength(1);
    server.replace("PUT", /\/masters\/units\/u-KGS$/, { ...now, name: "Kilogram", version: 6 });
    expect(server.mutations()[0].body).toEqual({ name: "Kilogram", version: 3 });
    await userEvent.click(within(dialog).getByRole("button", { name: "Save my name anyway" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(2));
    expect(server.mutations()[1].body).toEqual({ name: "Kilogram", version: 5 });
  });

  it("shows the unit as it is now when a status change was made from an older view, and retries on purpose", async () => {
    server.on("GET", /\/masters\/units\?/, list(EDIT));
    server.on("PUT", /\/masters\/units\/u-NOS$/, { error: { ...stale.error, details: { ...now, id: "u-NOS", code: "NOS", name: "Pieces", active: true } } }, 409);
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: "Make NOS inactive" }));
    const dialog = screen.getByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Make inactive" }));
    expect(await within(dialog).findByText(/It is now named Pieces and is active/)).toBeTruthy();
    server.replace("PUT", /\/masters\/units\/u-NOS$/, { id: "u-NOS", code: "NOS", name: "Pieces", active: false, version: 6 });
    await userEvent.click(within(dialog).getByRole("button", { name: "Make inactive anyway" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(2));
    expect(server.mutations().map((m) => m.body)).toEqual([{ isActive: false, version: 3 }, { isActive: false, version: 5 }]);
  });

  it("names every change of an entry that renamed a unit and changed its status", async () => {
    server.on("GET", /\/masters\/units\?/, list(VIEW, [unit("BAG", "Large bags", false)]));
    server.on("GET", /\/masters\/units\/u-BAG\/history$/, {
      history: [
        {
          at: "2026-12-16T11:00:00Z",
          action: "master.uom_deactivated",
          details: { code: "BAG", version: 4, name: { from: "Bags", to: "Large bags" }, active: { from: true, to: false } },
          userName: "Synthetic Editor",
          company: "A2",
        },
      ],
    });
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: "History of BAG" }));
    const dialog = screen.getByRole("dialog");
    expect(await within(dialog).findByText("and renamed Bags → Large bags")).toBeTruthy();
    expect(within(dialog).getByText(/Made inactive/)).toBeTruthy();
  });
});

describe("Units form while a save is still on its way (#35, B02 correction round 1)", () => {
  // The server's answer is held back until the test releases it, so the form is seen while the save
  // is pending: Enter pressed again and the name edited meanwhile. One save only should reach the
  // server, and nothing typed while it is pending should be lost unseen.
  //
  // One pending save only: a second Enter is ignored, and the name stays fixed until the save finishes.
  function held() {
    let release: (v: unknown) => void = () => {};
    const answer = new Promise((r) => (release = r));
    return { answer, release };
  }
  const list = { units: [unit("NOS", "Numbers", true, 4), unit("KGS", "Kilograms")], can: EDIT };

  it("D4: sends one rename for repeated Enter while the first is pending, and keeps the name fixed meanwhile", async () => {
    const h = held();
    server.on("GET", /\/masters\/units\?/, list);
    server.on("PUT", /\/masters\/units\/u-KGS$/, () => h.answer.then(() => ({ id: "u-KGS" })));
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: "Rename KGS" }));
    const dialog = screen.getByRole("dialog");
    const name = within(dialog).getByLabelText("Name") as HTMLInputElement;
    await userEvent.clear(name);
    await userEvent.type(name, "Kilogram{Enter}");
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    await userEvent.type(name, "{Enter}{Enter}");
    await userEvent.type(name, "s");
    const editedWhilePending = name.value;
    h.release(null);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(server.mutations()).toHaveLength(1);
    expect(server.mutations()[0]).toMatchObject({ body: { name: "Kilogram", version: 3 } });
    // The name field takes no typing while the rename is pending, so what was saved is what was shown.
    expect(editedWhilePending).toBe("Kilogram");
  });

  it("D4: sends one new unit for repeated Enter while the first is pending", async () => {
    const h = held();
    server.on("GET", /\/masters\/units\?/, list);
    server.on("POST", /\/masters\/units$/, () => h.answer.then(() => ({ id: "u-BOX" })));
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: /Add unit/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "box");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Boxes{Enter}");
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    await userEvent.type(within(dialog).getByLabelText("Name"), "{Enter}{Enter}");
    expect((within(dialog).getByLabelText("Code") as HTMLInputElement).disabled).toBe(true);
    expect((within(dialog).getByLabelText("Name") as HTMLInputElement).disabled).toBe(true);
    h.release(null);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(server.mutations()).toEqual([expect.objectContaining({ method: "POST", body: { code: "BOX", name: "Boxes" } })]);
  });

  it("sends one new unit when Enter and the button are used together", async () => {
    const h = held();
    server.on("GET", /\/masters\/units\?/, list);
    server.on("POST", /\/masters\/units$/, () => h.answer.then(() => ({ id: "u-BOX" })));
    show(<UnitsView />);
    await userEvent.click(await screen.findByRole("button", { name: /Add unit/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "box");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Boxes");
    await userEvent.type(within(dialog).getByLabelText("Name"), "{Enter}");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add unit" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    h.release(null);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(server.mutations()).toHaveLength(1);
  });
});

describe("unit change words", () => {
  it("lists the name and the status of combined, new and older entries", async () => {
    const { unitChanges } = await import("@/lib/masters");
    expect(unitChanges("master.uom_deactivated", { code: "BAG", name: { from: "Bags", to: "Large bags" }, active: { from: true, to: false } })).toEqual([
      "renamed from Bags to Large bags",
      "made inactive",
    ]);
    expect(unitChanges("master.uom_reactivated", { code: "BAG" })).toEqual(["made active again"]);
    expect(unitChanges("master.uom_updated", { code: "BAG", name: { from: "Bag", to: "Bags" } })).toEqual(["renamed from Bag to Bags"]);
    expect(unitChanges("master.uom_created", { code: "BAG", name: "Bags" })).toEqual(["added as Bags"]);
  });

  it("audit log names both changes of a combined entry, and the status of an older one", async () => {
    const { auditEntryText } = await import("@/components/admin/audit");
    const entry = (action: string, details: Record<string, unknown>) => ({ action, details }) as unknown as Parameters<typeof auditEntryText>[0];
    expect(auditEntryText(entry("master.uom_deactivated", { code: "BAG", name: { from: "Bags", to: "Large bags" }, active: { from: true, to: false } }))).toBe(
      "Unit BAG: renamed from Bags to Large bags and made inactive for the whole group",
    );
    expect(auditEntryText(entry("master.uom_reactivated", { code: "BAG" }))).toBe("Unit BAG: made active again for the whole group");
    expect(auditEntryText(entry("master.uom_updated", { code: "BAG", name: { from: "Bag", to: "Bags" } }))).toBe("Unit BAG: renamed from Bag to Bags for the whole group");
  });
});

describe("Units of measure, UM-02 dimension", () => {
  const kgs = { ...unit("KGS", "Kilograms"), dimension: "mass" as const, baseFactor: "1", standard: true };
  const bag = unit("BAG", "Bags");
  const used = { ...unit("PKT", "Packets"), dimension: "count" as const, baseFactor: "4", groupItems: 2, packs: 1, locked: true };

  it("shows what each unit measures, standard or unknown, and its decimals; no Measure button without the edit right", async () => {
    server.on("GET", /\/masters\/units\?/, { units: [kgs, bag, used], can: VIEW });
    show(<UnitsView />);
    expect((await screen.findByTestId("measure-KGS")).textContent).toBe("Mass · 1 KGS = 1 kg (standard)Up to 3 decimals");
    expect(screen.getByTestId("measure-BAG").textContent).toBe("UnknownUp to 3 decimals");
    expect(screen.getByTestId("measure-PKT").textContent).toBe("Count · 1 PKT = 4 NOSUp to 3 decimals · locked, in use");
    expect(screen.queryByRole("button", { name: /Measure of/ })).toBeNull();
  });

  it("sets an unknown unit's dimension and factor with the version, refusing an inexact factor first", async () => {
    server.on("GET", /\/masters\/units\?/, { units: [bag], can: { view: true, create: true, edit: true } });
    server.on("PUT", /\/masters\/units\/u-BAG$/, { ...bag, dimension: "mass", baseFactor: "50", version: 4 });
    show(<UnitsView />, ["VIEW", "CREATE", "EDIT"]);
    await userEvent.click(await screen.findByRole("button", { name: "Measure of BAG" }));
    const dialog = screen.getByRole("dialog");
    await userEvent.selectOptions(within(dialog).getByLabelText("Dimension"), "mass");
    await userEvent.type(within(dialog).getByLabelText("1 BAG equals how many kg"), "1e2");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    expect(within(dialog).getByText(/above 0 with up to 12 decimals/)).toBeTruthy();
    expect(server.mutations()).toHaveLength(0);
    const factor = within(dialog).getByLabelText("1 BAG equals how many kg");
    await userEvent.clear(factor);
    await userEvent.type(factor, "50");
    await userEvent.selectOptions(within(dialog).getByLabelText("Decimals"), "0");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ dimension: "mass", baseFactor: "50", decimals: 0, version: 3 });
  });

  it("keeps a used unit's dimension and factor locked and sends only the decimals", async () => {
    server.on("GET", /\/masters\/units\?/, { units: [used], can: { view: true, create: true, edit: true } });
    server.on("PUT", /\/masters\/units\/u-PKT$/, { ...used, decimals: 0, version: 4 });
    show(<UnitsView />, ["VIEW", "CREATE", "EDIT"]);
    await userEvent.click(await screen.findByRole("button", { name: "Measure of PKT" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/2 items and 1 packing sizes in the group use PKT/)).toBeTruthy();
    expect((within(dialog).getByLabelText("Dimension") as HTMLSelectElement).disabled).toBe(true);
    expect((within(dialog).getByLabelText("1 PKT equals how many NOS") as HTMLInputElement).disabled).toBe(true);
    await userEvent.selectOptions(within(dialog).getByLabelText("Decimals"), "0");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ decimals: 0, version: 3 });
  });
});

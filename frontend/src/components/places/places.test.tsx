/**
 * Duet D2.5: godowns and cost centres. Buttons follow the server's rights; a new godown sends its
 * branch, code and type; a cost centre offers only top-level centres as its category. Synthetic data.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import type { Action } from "@/lib/types";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
const { GodownsView, CostCentresView } = await import("./places");

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
});

function show(view: "godowns" | "centres", permissions: Record<string, Action[]>) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["inventory", "finance"], permissions }) }}>
        {view === "godowns" ? <GodownsView /> : <CostCentresView />}
      </Harness>
    </QueryClientProvider>,
  );
  return sdfa;
}

const godown = { id: "g1", branchId: "b1", branch: "Main", code: "GD1", name: "Main godown", storageType: "shed", capacity: null, active: true, bins: 2, version: 1,
  createdBy: "Synthetic admin", createdAt: "2026-12-26T10:00:00Z", updatedBy: null, updatedAt: null };

describe("Godowns and cost centres", () => {
  it("view only lists godowns with bins and no Add or Edit", async () => {
    server.on("GET", /\/places\/godowns/, { godowns: [godown], can: { create: false, edit: false } });
    show("godowns", { "inventory.godown": ["VIEW"] });
    const row = (await screen.findByText("Main godown")).closest("[data-godown]") as HTMLElement;
    expect(within(row).getByText("GD1")).toBeTruthy();
    expect(within(row).getByText("Shed")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Add godown" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Edit GD1" })).toBeNull();
  });

  it("adds a godown with its branch, code and type", async () => {
    server.on("GET", /\/places\/godowns/, { godowns: [], can: { create: true, edit: true } });
    server.on("POST", /\/places\/godowns$/, godown, 201);
    const co = show("godowns", { "inventory.godown": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: "Add godown" }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "gd1");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Main godown");
    await userEvent.selectOptions(within(dialog).getByLabelText("Storage type"), "shed");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toMatchObject({ branchId: co.branches[0].id, code: "GD1", name: "Main godown", storageType: "shed" });
  });

  it("offers only active top-level cost centres as a category", async () => {
    server.on("GET", /\/places\/cost-centres/, { can: { create: true, edit: true }, centres: [
      { id: "c1", parentId: null, parent: null, code: "OPS", name: "Operations", active: true, version: 1, createdBy: null, createdAt: "2026-12-26T10:00:00Z", updatedBy: null, updatedAt: null },
      { id: "c2", parentId: "c1", parent: "OPS", code: "FLEET", name: "Fleet", active: true, version: 1, createdBy: null, createdAt: "2026-12-26T10:00:00Z", updatedBy: null, updatedAt: null },
    ] });
    show("centres", { "finance.cost_centre": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: "Add cost centre" }));
    const select = within(screen.getByRole("dialog")).getByLabelText("Cost category");
    expect(within(select).getAllByRole("option").map((o) => o.textContent)).toEqual(["None (top level)", "OPS · Operations"]);
  });
});

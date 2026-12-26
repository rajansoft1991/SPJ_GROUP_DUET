/**
 * Duet D2.6: group ledgers. The company part shows open or closed with the group default, and a
 * change sends the chosen branches and a reason. Synthetic data only.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
const { LedgersView } = await import("./ledgers");

const ledger = { id: "l1", code: "FUELFRT", name: "Fuel freight", groupCode: "direct_expenses", kind: "optional", active: true, version: 1,
  createdBy: "Synthetic admin", createdAt: "2026-12-26T10:00:00Z", updatedBy: null, updatedAt: null };

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
});

describe("Group ledgers", () => {
  it("opens an optional ledger for one branch with a reason", async () => {
    const { sdfa } = world();
    server.on("GET", /\/masters\/ledgers$/, { ledgers: [ledger], can: { view: true, create: false, edit: false } });
    server.on("GET", /\/masters\/ledgers\/scope$/, { canEdit: true, ledgers: [{ ledger, enabled: false, default: true, branchMode: "all", branchIds: [], reason: null, updatedBy: null, updatedAt: null, account: null }] });
    server.on("PUT", /\/masters\/ledgers\/l1\/scope$/, { ledger, enabled: true, branchMode: "selected", branchIds: [sdfa.branches[0].id], reason: "Pump branch", account: "FUELFRT" });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
          extra={{ perms: perms(sdfa, { modules: ["admin"], permissions: { "master.ledger": ["VIEW"], "admin.company": ["VIEW", "EDIT"] } }) }}>
          <LedgersView />
        </Harness>
      </QueryClientProvider>,
    );
    const row = (await screen.findByText("Closed")).closest("[data-scope]") as HTMLElement;
    expect(within(row).getByText("(group default)")).toBeTruthy();
    await userEvent.click(within(row).getByRole("button", { name: "Narrow FUELFRT" }));
    const dialog = screen.getByRole("dialog");
    await userEvent.click(within(dialog).getByLabelText(/Open for new entries/));
    await userEvent.selectOptions(within(dialog).getByLabelText("Branches"), "selected");
    await userEvent.click(within(dialog).getByLabelText(sdfa.branches[0].name));
    await userEvent.type(within(dialog).getByLabelText("Reason"), "Pump branch");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ enabled: true, branchMode: "selected", branchIds: [sdfa.branches[0].id], reason: "Pump branch" });
  });
});

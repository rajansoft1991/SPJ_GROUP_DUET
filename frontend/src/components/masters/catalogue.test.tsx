/**
 * UM-01: the product reference masters screens. Buttons follow the rights the server returns; an
 * entry's code cannot change after it is added; entries are made inactive or active again, never
 * deleted; a change from an older version shows the entry as it is now. Synthetic data only; the
 * API is a test double that records each request.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import { CATALOGUES, catalogue, entryCodeProblem, packQuantityProblem, type CatalogueEntry, type MasterRights } from "@/lib/masters";
import { MENU } from "@/lib/menu";
import type { Action } from "@/lib/types";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));

const { MasterDashboardView } = await import("./dashboard");
const { CatalogueView } = await import("./catalogue");

const VIEW: MasterRights = { view: true, create: false, edit: false };
const EDIT: MasterRights = { view: true, create: true, edit: true };

const entry = (code: string, name: string, extra: Partial<CatalogueEntry> = {}): CatalogueEntry => ({
  id: `e-${code}`, code, name, active: true, version: 2, createdAt: "2026-12-23T10:00:00Z", updatedAt: null, ...extra,
});

let server: ReturnType<typeof installServer>;

function show(ui: ReactNode, permissions: Record<string, Action[]>) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Harness
        m={me([sdfa])}
        companyId={sdfa.id}
        initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["admin"], permissions }) }}
      >
        {ui}
      </Harness>
    </QueryClientProvider>,
  );
}

const list = (can: MasterRights, entries: CatalogueEntry[], total = entries.length, page = 1) => ({ entries, total, page, pageSize: 25, can });

beforeEach(() => {
  server = installServer();
});

describe("Master Dashboard with UM-01 masters", () => {
  it("opens with only a product master right, without the Unit of Measure right", async () => {
    server.on("GET", /\/masters\/$/, {
      group: { id: "g1", name: "Synthetic Group", companies: 2 },
      masters: [{ key: "product-groups", title: "Product groups", path: "masters/product-groups", active: 3, inactive: 0, can: VIEW }],
    });
    show(<MasterDashboardView />, { "master.product_group": ["VIEW"] });
    const card = (await screen.findByText("Product groups")).closest("[data-master]") as HTMLElement;
    expect(card.getAttribute("data-master")).toBe("product-groups");
    expect(within(card).getByRole("link", { name: /Open Product groups/ }).getAttribute("href")).toBe("/c/c-sdfa/masters/product-groups");
    expect(document.querySelector("[data-master='uom']")).toBeNull();
  });

  it("lists each UM-01 master in the menu on its own right", () => {
    const items = MENU.flatMap((g) => g.items);
    for (const c of CATALOGUES) {
      const item = items.find((i) => i.path === `masters/${c.key}`);
      expect(item?.resource).toBe(c.resource);
    }
  });
});

describe("Product groups", () => {
  const spec = catalogue("product-groups");
  const perm = { "master.product_group": ["VIEW", "CREATE", "EDIT"] as Action[] };

  it("view only: no Add, Edit or status buttons; history stays open", async () => {
    server.on("GET", /\/masters\/product-groups\?/, list(VIEW, [entry("CEM", "Cement सीमेंट")]));
    show(<CatalogueView catalogueKey={spec.key} />, { "master.product_group": ["VIEW"] });
    expect(await screen.findByText("Cement सीमेंट")).toBeTruthy();
    expect(screen.getByTestId("catalogue-rights").textContent).toMatch(/needs the right given at the group/);
    expect(screen.queryByRole("button", { name: /Add product group/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Edit CEM" })).toBeNull();
    expect(screen.queryByRole("button", { name: /inactive/ })).toBeNull();
    expect(screen.getByRole("button", { name: "History of CEM" })).toBeTruthy();
  });

  it("is closed without its own right, even with the Unit of Measure right", () => {
    show(<CatalogueView catalogueKey={spec.key} />, { "master.uom": ["VIEW"] });
    expect(screen.getByText("You cannot open Product groups")).toBeTruthy();
    expect(server.calls).toHaveLength(0);
  });

  it("asks for status, search and pages", async () => {
    server.on("GET", /\/masters\/product-groups\?/, list(VIEW, [entry("CEM", "Cement")], 30));
    show(<CatalogueView catalogueKey={spec.key} />, { "master.product_group": ["VIEW"] });
    await screen.findByText("Cement");
    expect(server.calls.at(-1)!.path).toBe("/c/c-sdfa/masters/product-groups?status=active&q=&page=1&pageSize=25");
    expect(screen.getByTestId("catalogue-count").textContent).toBe("30 entries · page 1 of 2");
    await userEvent.click(screen.getByRole("button", { name: "Next page" }));
    await waitFor(() => expect(server.calls.at(-1)!.path).toBe("/c/c-sdfa/masters/product-groups?status=active&q=&page=2&pageSize=25"));
    await userEvent.click(screen.getByRole("radio", { name: "Inactive" }));
    await waitFor(() => expect(server.calls.at(-1)!.path).toBe("/c/c-sdfa/masters/product-groups?status=inactive&q=&page=1&pageSize=25"));
  });

  it("adds with an upper-case code and shows the server's duplicate message", async () => {
    server.on("GET", /\/masters\/product-groups\?/, list(EDIT, []));
    server.on("POST", /\/masters\/product-groups$/, { error: { code: "validation", message: "Check.", fields: { code: "The group already has a product group with the code CEM." } } }, 422);
    show(<CatalogueView catalogueKey={spec.key} />, perm);
    await userEvent.click(await screen.findByRole("button", { name: /Add product group/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "cem");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Cement");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add product group" }));
    expect(await within(dialog).findByText("The group already has a product group with the code CEM.")).toBeTruthy();
    expect(server.mutations()).toEqual([expect.objectContaining({ method: "POST", path: "/c/c-sdfa/masters/product-groups", body: { code: "CEM", name: "Cement" } })]);
  });

  it("refuses a code with a space before sending anything", async () => {
    server.on("GET", /\/masters\/product-groups\?/, list(EDIT, []));
    show(<CatalogueView catalogueKey={spec.key} />, perm);
    await userEvent.click(await screen.findByRole("button", { name: /Add product group/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Code"), "CE M");
    expect(within(dialog).getByText(/no spaces/)).toBeTruthy();
    await userEvent.type(within(dialog).getByLabelText("Name"), "Cement");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add product group" }));
    expect(server.mutations()).toHaveLength(0);
  });

  it("edits the name with the version, never the code, and shows a change made meanwhile", async () => {
    server.on("GET", /\/masters\/product-groups\?/, list(EDIT, [entry("CEM", "Cement")]));
    server.on("PUT", /\/masters\/product-groups\/e-CEM$/, {
      error: { code: "changed_meanwhile", message: "Someone else changed it.", details: entry("CEM", "Cement and clinker", { version: 3 }) },
    }, 409);
    show(<CatalogueView catalogueKey={spec.key} />, perm);
    await userEvent.click(await screen.findByRole("button", { name: "Edit CEM" }));
    const dialog = screen.getByRole("dialog");
    expect((within(dialog).getByLabelText("Code") as HTMLInputElement).disabled).toBe(true);
    const name = within(dialog).getByLabelText("Name");
    await userEvent.clear(name);
    await userEvent.type(name, "Cements");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    expect(await within(dialog).findByText(/It is now named Cement and clinker/)).toBeTruthy();
    expect(server.mutations()[0]).toMatchObject({ method: "PUT", body: { name: "Cements", version: 2 } });
    expect(Object.keys(server.mutations()[0].body as object)).not.toContain("code");
    server.replace("PUT", /\/masters\/product-groups\/e-CEM$/, entry("CEM", "Cements", { version: 4 }));
    await userEvent.click(within(dialog).getByRole("button", { name: "Save my change anyway" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(2));
    expect(server.mutations()[1]).toMatchObject({ body: { name: "Cements", version: 3 } });
  });

  it("makes an entry inactive only after asking, sending the status alone", async () => {
    server.on("GET", /\/masters\/product-groups\?/, list(EDIT, [entry("CEM", "Cement")]));
    server.on("PUT", /\/masters\/product-groups\/e-CEM$/, entry("CEM", "Cement", { active: false, version: 3 }));
    show(<CatalogueView catalogueKey={spec.key} />, perm);
    await userEvent.click(await screen.findByRole("button", { name: "Make CEM inactive" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/its history stays/)).toBeTruthy();
    expect(server.mutations()).toHaveLength(0);
    await userEvent.click(within(dialog).getByRole("button", { name: "Make inactive" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(Object.keys(server.mutations()[0].body as object).sort()).toEqual(["isActive", "version"]);
    expect(server.calls.some((c) => c.method === "DELETE")).toBe(false);
  });

  it("shows the history in words", async () => {
    server.on("GET", /\/masters\/product-groups\?/, list(VIEW, [entry("CEM", "Cement")]));
    server.on("GET", /\/masters\/product-groups\/e-CEM\/history$/, {
      history: [
        { at: "2026-12-23T11:00:00Z", action: "master.product_group_reactivated", details: { code: "CEM", active: { from: false, to: true } }, userName: "Synthetic Editor", company: "A2" },
        { at: "2026-12-23T10:30:00Z", action: "master.product_group_updated", details: { code: "CEM", name: { from: "Cemnt", to: "Cement" } }, userName: "Synthetic Editor", company: "A1" },
      ],
    });
    show(<CatalogueView catalogueKey={spec.key} />, { "master.product_group": ["VIEW"] });
    await userEvent.click(await screen.findByRole("button", { name: "History of CEM" }));
    const dialog = screen.getByRole("dialog");
    expect(await within(dialog).findByText("made active again")).toBeTruthy();
    expect(within(dialog).getByText("renamed from Cemnt to Cement")).toBeTruthy();
    expect(within(dialog).getByText(/from A2/)).toBeTruthy();
  });
});

describe("UM-01 rules in words", () => {
  it("checks codes without cutting or changing them", () => {
    expect(entryCodeProblem("CEM-50", true)).toBeNull();
    expect(entryCodeProblem("C", true)).toMatch(/2 to 20/);
    expect(entryCodeProblem("-CEM", false)).toMatch(/Start with/);
    expect(entryCodeProblem("CE M", false)).toMatch(/no spaces/);
  });

  it("accepts only exact positive pack quantities", () => {
    expect(packQuantityProblem("50")).toBeNull();
    expect(packQuantityProblem("0.5")).toBeNull();
    expect(packQuantityProblem("0")).not.toBeNull();
    expect(packQuantityProblem("1.2345")).not.toBeNull();
    expect(packQuantityProblem("-1")).not.toBeNull();
  });
});

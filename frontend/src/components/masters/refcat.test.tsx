/**
 * Duet D2.2: a reference catalogue screen. Columns follow the catalogue's rules from the server;
 * buttons follow the rights; a look-alike name is shown and saved only on "Save anyway"; the code is
 * sent in upper case; updated-by stays empty until a real edit. Synthetic data only.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import type { RefCatalogue, RefEntry, RefRights } from "@/lib/refcat";
import type { Action } from "@/lib/types";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", async (orig) => ({ ...(await orig<object>()), useParams: () => ({ key: "districts" }) }));

const { RefCatalogueView } = await import("./refcat");

const districts: RefCatalogue = {
  key: "districts", catalogue: "district", resource: "master.geography", section: "Geography", title: "Districts", noun: "district",
  description: "Each district under its state.", parent: "state", parentRequired: true, codeHint: "Up to 30 letters or digits.", refRequired: false,
};
const ALL: RefRights = { view: true, create: true, edit: true, delete: true, download: true };
const VIEW: RefRights = { view: true, create: false, edit: false, delete: false, download: false };
const jh = { id: "s-jh", code: "JH", name: "Jharkhand", active: true };
const entry = (code: string, name: string, extra: Partial<RefEntry> = {}): RefEntry => ({
  id: `e-${code}`, code, name, ref: null, aliases: [], parent: jh, active: true, deleted: false, children: 0, version: 1,
  createdAt: "2026-12-26T10:00:00Z", createdBy: "Synthetic admin", updatedAt: null, updatedBy: null, available: true, ...extra,
});

let server: ReturnType<typeof installServer>;

function show(permissions: Record<string, Action[]>) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["admin"], permissions }) }}>
        <RefCatalogueView catalogueKey="districts" />
      </Harness>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  server = installServer();
  server.on("GET", /\/masters\/ref\/districts\/parents/, { parents: [jh] });
});

describe("reference catalogue screen", () => {
  it("shows the catalogue's columns, with Updated by empty until a real edit, and only the allowed buttons", async () => {
    server.on("GET", /\/masters\/ref\/districts\?/, {
      catalogue: districts, total: 2, page: 1, pageSize: 25, can: VIEW,
      entries: [entry("PLM", "Palamu", { aliases: ["Daltonganj"] }), entry("GRW", "Garhwa", { updatedAt: "2026-12-26T11:00:00Z", updatedBy: "Synthetic editor", version: 2 })],
    });
    show({ "master.geography": ["VIEW"] });
    const plm = (await screen.findByText("Palamu")).closest("tr") as HTMLElement;
    expect(within(plm).getByText("Also: Daltonganj")).toBeTruthy();
    expect(within(plm).getByText("JH · Jharkhand")).toBeTruthy();
    expect(within(plm).getByText("26/12/2026 15:30:00")).toBeTruthy();
    expect(within(plm).queryByText("Synthetic editor")).toBeNull();
    const grw = screen.getByText("Garhwa").closest("tr") as HTMLElement;
    expect(within(grw).getByText("Synthetic editor")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Add district/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /CSV/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Edit PLM/ })).toBeNull();
  });

  it("reports a look-alike name and saves it only on Save anyway, with the code in upper case", async () => {
    server.on("GET", /\/masters\/ref\/districts\?/, { catalogue: districts, total: 1, page: 1, pageSize: 25, can: ALL, entries: [entry("PLM", "Palamu")] });
    server.on("POST", /\/masters\/ref\/districts$/, {
      error: { code: "lookalike", message: "Entries with a similar name are already in this list.", details: { entries: [entry("PLM", "Palamu")] } },
    }, 409);
    const user = userEvent.setup();
    show({ "master.geography": ["VIEW", "CREATE", "EDIT", "DELETE", "DOWNLOAD"] });
    await user.click(await screen.findByRole("button", { name: /Add district/ }));
    await user.type(screen.getByLabelText("Code"), "plm2");
    await user.type(screen.getByLabelText("Name"), "PALAMU");
    await user.selectOptions(screen.getByLabelText("Under"), "s-jh");
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations().length).toBeGreaterThan(0));
    const sent = server.mutations()[0].body as Record<string, unknown>;
    expect(sent.code).toBe("PLM2");
    expect(sent.confirmLookalike).toBe(false);
    expect(sent.parentId).toBe("s-jh");
    expect(await screen.findByText(/Similar entries are already in this list/)).toBeTruthy();
    server.replace("POST", /\/masters\/ref\/districts$/, { id: "e-PLM2", code: "PLM2" }, 201);
    await user.click(screen.getByRole("button", { name: "Save anyway" }));
    await waitFor(() => expect(server.mutations().length).toBe(2));
    expect((server.mutations()[1].body as Record<string, unknown>).confirmLookalike).toBe(true);
  });
});

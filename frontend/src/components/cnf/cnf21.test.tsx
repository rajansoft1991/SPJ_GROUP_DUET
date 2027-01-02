/**
 * CNF-21 and CNF-22 on the fee bill screen, synthetic data only. CNF-21: Retry acts only on the attempt
 * it was drawn for; an attempt another tab put in its place (not yet known to this page) is neither
 * cleared nor sent, whatever its token. CNF-22: the move into sending goes through only while the slot
 * holds what the operator acted on, so simultaneous presses, another tab's attempt and a failed storage
 * write never send twice or overwrite; Post needs APPROVE at the selected branch and a preview read now.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({ useParams: () => ({}), useSearchParams: () => new URLSearchParams(), useRouter: () => ({ push: vi.fn() }) }));
const { CNFBillsView, resetBillAttempts } = await import("./cnf");

const line = (qty: string, amount: string, rate = "10.00") => ({ kind: "receipt", agreementFrom: "2026-12-01", quantity: qty, entries: 1, earlier: 0, rate, amount });
const p1000 = { lines: [line("100.000", "1000.00")], taxable: "1000.00", token: "t-1000", postable: true, zeroSources: [] };

let server: ReturnType<typeof installServer>;
let current: unknown;
let client: QueryClient;
beforeEach(() => {
  localStorage.clear();
  resetBillAttempts?.();
  vi.clearAllMocks();
  server = installServer();
  current = p1000;
  server.on("GET", /\/cnf\/choices/, { principals: [{ id: "pr1", code: "SYNP", name: "Synthetic Principal Ltd", active: true }], godowns: [], products: [], parties: [], transporters: [], agreements: [] });
  server.on("GET", /\/cnf\/bills\/preview/, () => current);
  server.on("GET", /\/cnf\/bills\?/, []);
  server.otherwise([]);
});

function show(user = "u1", rights: Record<string, string[]> | null = null): () => void {
  const { sdfa } = world();
  client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const r = render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa], user)} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["cnf"], permissions: { "cnf.bill": rights ? ["VIEW"] : ["VIEW", "APPROVE"] }, ...(rights ? { branchPermissions: Object.fromEntries(Object.entries(rights).map(([b, a]) => [b, { "cnf.bill": a as ("VIEW" | "APPROVE")[] }])), scopedBranchPermissions: Object.fromEntries(Object.entries(rights).map(([b, a]) => [b, { "cnf.bill": a as ("VIEW" | "APPROVE")[] }])) } : {}) }) }}>
        <CNFBillsView />
      </Harness>
    </QueryClientProvider>,
  );
  return r.unmount;
}
const posts = () => server.calls.filter((c) => c.method === "POST" && /\/cnf\/bills$/.test(c.path));
async function pick() {
  await screen.findByRole("option", { name: "SYNP · Synthetic Principal Ltd" });
  await userEvent.selectOptions(screen.getByLabelText("Principal"), "pr1");
}


const unknown = () => document.querySelector("[data-post-unknown]");
const postBtn = () => screen.queryByRole("button", { name: "Post fee invoice" });

const slot = () => Object.keys(localStorage).find((k) => k.startsWith("cnf.bill-attempt.")) ?? "";
const retryBtn = () => document.querySelector("[data-retry-post]") as HTMLButtonElement | null;


async function notPosted() {
  server.replace("GET", /\/cnf\/bills\/requests\//, { status: "not_posted" });
  server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
  show();
  await pick();
  await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
  await waitFor(() => expect(retryBtn()).not.toBeNull());
}

const replaceUnseen = (k: string, o: Record<string, unknown>) => { const a = JSON.parse(localStorage.getItem(k) ?? "null"); const b = { ...a, key: "bbbbbbbb-0000-4000-8000-00000000000b", state: "not_posted", ...o }; localStorage.setItem(k, JSON.stringify(b)); return b; };

describe("CNF a stale Retry never touches another attempt (CNF-21)", () => {
  it("B with another token put in place by another tab (no event yet): Retry for A clears nothing and sends nothing", async () => {
    await notPosted();
    const k = slot();
    const b = replaceUnseen(k, { token: "t-b" });
    retryBtn()!.click();
    await new Promise((r) => setTimeout(r, 60));
    expect(posts()).toHaveLength(1);
    expect(JSON.parse(localStorage.getItem(k) ?? "null")).toEqual(b);
    expect(document.querySelector("[data-preview-changed]")).toBeNull();
  });

  it("B with the same token and another key: Retry for A does not submit B", async () => {
    await notPosted();
    const k = slot();
    const b = replaceUnseen(k, {});
    retryBtn()!.click();
    await new Promise((r) => setTimeout(r, 60));
    expect(posts()).toHaveLength(1);
    expect(JSON.parse(localStorage.getItem(k) ?? "null")).toEqual(b);
  });

  it("the attempt Retry was drawn for is sent again with its own key and token", async () => {
    await notPosted();
    server.replace("POST", /\/cnf\/bills$/, { invoiceNo: "DIBRSI2627000004", total: "1180.00" });
    const first = posts()[0].body as { requestKey: string; previewToken: string };
    retryBtn()!.click();
    await waitFor(() => expect(posts()).toHaveLength(2));
    expect(posts()[1].body).toMatchObject({ requestKey: first.requestKey, previewToken: first.previewToken });
  });
});

describe("CNF the move into sending (CNF-22)", () => {
  it("two presses at once send one Post", async () => {
    server.on("POST", /\/cnf\/bills$/, () => new Promise(() => {}));
    show();
    await pick();
    const btn = await screen.findByRole("button", { name: "Post fee invoice" });
    btn.click(); btn.click();
    await waitFor(() => expect(posts()).toHaveLength(1));
    await new Promise((r) => setTimeout(r, 40));
    expect(posts()).toHaveLength(1);
  });

  it("another tab's attempt stored before the press (no event yet): the Post is not sent and that attempt is kept", async () => {
    const keys: string[] = [];
    const orig = Storage.prototype.setItem;
    const spy = vi.spyOn(Storage.prototype, "setItem").mockImplementation(function (this: Storage, k: string, v: string) { keys.push(k); return orig.call(this, k, v); });
    server.on("POST", /\/cnf\/bills$/, { error: { code: "bad_request", message: "Synthetic refusal." } }, 422);
    show();
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    spy.mockRestore();
    const k = keys.find((x) => x.startsWith("cnf.bill-attempt.")) ?? "";
    expect(localStorage.getItem(k)).toBeNull();
    const other = { key: "cccccccc-0000-4000-8000-00000000000c", token: "t-1000", state: "not_posted", taxable: "1000.00", actor: "u1" };
    localStorage.setItem(k, JSON.stringify(other)); // another tab, same operator and dates; no event reached this page
    server.replace("POST", /\/cnf\/bills$/, { invoiceNo: "X", total: "1" });
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await new Promise((r) => setTimeout(r, 40));
    expect(posts()).toHaveLength(1);
    expect(JSON.parse(localStorage.getItem(k) ?? "null")).toEqual(other);
  });

  it("where storage refuses writes the first Post is still held once in this page's memory", async () => {
    const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("QuotaExceededError"); });
    try {
      server.on("POST", /\/cnf\/bills$/, () => new Promise(() => {}));
      show();
      await pick();
      const btn = await screen.findByRole("button", { name: "Post fee invoice" });
      btn.click(); btn.click();
      await waitFor(() => expect(posts()).toHaveLength(1));
      await new Promise((r) => setTimeout(r, 40));
      expect(posts()).toHaveLength(1);
    } finally {
      set.mockRestore();
    }
  });

  it("APPROVE only at another branch offers no Post here", async () => {
    show("u1", { otherbranch: ["VIEW", "APPROVE"] });
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    expect(postBtn()).toBeNull();
  });
});

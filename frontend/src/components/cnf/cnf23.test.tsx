/**
 * CNF-23 and CNF-24 on the fee bill screen, synthetic data only. CNF-23: Retry follows the same
 * readiness as Post, at the button and in the handler: the APPROVE right at the branch, a preview of
 * these dates read now, not being read again and without error, postable; a confirmed changed token
 * sets the attempt aside without sending it. CNF-24: one ownership rule for read, reserve, settle and
 * clear: another tab's readable attempt survives this page's storage failure and late answers.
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

describe("CNF Retry follows Post's readiness (CNF-23)", () => {
  it("same key and token while the preview is being read again: Retry is disabled and a press sends nothing", async () => {
    await notPosted();
    server.replace("GET", /\/cnf\/bills\/preview/, () => new Promise(() => {}));
    void client.invalidateQueries();
    await waitFor(() => expect(retryBtn()!.disabled).toBe(true));
    retryBtn()!.click();
    await new Promise((r) => setTimeout(r, 60));
    expect(posts()).toHaveLength(1);
  });

  it("a preview that fails to read again shows no Retry to press and sends nothing", async () => {
    await notPosted();
    server.replace("GET", /\/cnf\/bills\/preview/, { error: { code: "unavailable", message: "Down" } }, 503);
    await client.invalidateQueries();
    await waitFor(() => expect(retryBtn() === null || retryBtn()!.disabled).toBe(true));
    retryBtn()?.click();
    await new Promise((r) => setTimeout(r, 60));
    expect(posts()).toHaveLength(1);
  });

  it("zero-only fees with the same token: nothing is sent", async () => {
    await notPosted();
    current = { ...p1000, postable: false, lines: [line("100.000", "0.00", "0.00")], taxable: "0.00" };
    await client.invalidateQueries();
    await waitFor(() => expect(screen.getByText(/Before GST ₹0.00/)).toBeTruthy());
    retryBtn()?.click();
    await new Promise((r) => setTimeout(r, 60));
    expect(posts()).toHaveLength(1);
  });

  it("late entries confirmed by a preview read now (another token): the attempt is set aside and not sent", async () => {
    await notPosted();
    current = { ...p1000, token: "t-1100", taxable: "1100.00", lines: [line("110.000", "1100.00")] };
    await client.invalidateQueries();
    await waitFor(() => expect(screen.getByText(/Before GST ₹1100.00/)).toBeTruthy());
    retryBtn()!.click();
    await waitFor(() => expect(document.querySelector("[data-preview-changed]")).not.toBeNull());
    expect(posts()).toHaveLength(1);
  });

  it("the same token on a preview read now: Retry sends the same request once", async () => {
    await notPosted();
    server.replace("POST", /\/cnf\/bills$/, { invoiceNo: "DIBRSI2627000009", total: "1180.00" });
    await client.invalidateQueries();
    await waitFor(() => expect(retryBtn()!.disabled).toBe(false));
    retryBtn()!.click();
    await waitFor(() => expect(posts()).toHaveLength(2));
    expect((posts()[1].body as { requestKey: string }).requestKey).toBe((posts()[0].body as { requestKey: string }).requestKey);
  });

  it("with the approve right withdrawn, Retry is not offered and nothing is sent; Check status stays with an unknown Post", async () => {
    server.replace("GET", /\/cnf\/bills\/requests\//, { status: "unknown" });
    server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
    const unmount = show();
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(document.querySelector("[data-check-post]")).not.toBeNull());
    unmount();
    show("u1", { b9: ["VIEW", "APPROVE"] });
    await pick();
    expect(await screen.findByText(/Posting status unknown/)).toBeTruthy();
    expect(document.querySelector("[data-check-post]")).not.toBeNull();
    expect(retryBtn()).toBeNull();
    expect(posts()).toHaveLength(1);
  });
});

describe("CNF another tab's attempt survives a storage failure (CNF-24)", () => {
  it("A's write fails, storage recovers, another tab stores B: A's answer neither removes nor replaces B", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/cnf\/bills$/, () => new Promise((r) => { answer = r; }));
    let slotKey = "";
    const real = Storage.prototype.setItem;
    const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(function (this: Storage, k: string, v: string) {
      if (k.startsWith("cnf.bill-attempt.")) { slotKey = k; throw new Error("QuotaExceededError"); }
      return real.call(this, k, v);
    });
    show();
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    set.mockRestore();
    const b = { key: "bbbbbbbb-0000-4000-8000-00000000000b", token: "t-1000", state: "not_posted", taxable: "1000.00", actor: "u1" };
    localStorage.setItem(slotKey, JSON.stringify(b));
    answer({ invoiceNo: "DIBRSI2627000001", total: "1180.00" });
    await new Promise((r) => setTimeout(r, 80));
    expect(JSON.parse(localStorage.getItem(slotKey) ?? "null")).toEqual(b);
  });

  it("reversed replies: A refused after B was stored by another tab leaves B as it is", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("POST", /\/cnf\/bills$/, () => new Promise((_r, rej) => { answer = rej; }));
    show();
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    const k = slot();
    const b = { key: "bbbbbbbb-0000-4000-8000-00000000000b", token: "t-1000", state: "not_posted", taxable: "1000.00", actor: "u1" };
    localStorage.setItem(k, JSON.stringify(b));
    answer(new TypeError("Failed to fetch"));
    await new Promise((r) => setTimeout(r, 80));
    expect(JSON.parse(localStorage.getItem(k) ?? "null")).toEqual(b);
  });

  it("a remove that fails leaves the slot; Check status settles it from the server and nothing is posted twice", async () => {
    server.on("POST", /\/cnf\/bills$/, { invoiceNo: "DIBRSI2627000001", total: "1180.00" });
    server.replace("GET", /\/cnf\/bills\/requests\//, { status: "posted", bill: { invoiceNo: "DIBRSI2627000001", total: "1180.00" } });
    const rm = vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => { throw new Error("SecurityError"); });
    const unmount = show();
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    rm.mockRestore();
    const k = slot();
    expect(localStorage.getItem(k)).not.toBeNull();
    unmount();
    resetBillAttempts();
    show();
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Check status" }));
    await waitFor(() => expect(localStorage.getItem(k)).toBeNull());
    expect(posts()).toHaveLength(1);
  });
});

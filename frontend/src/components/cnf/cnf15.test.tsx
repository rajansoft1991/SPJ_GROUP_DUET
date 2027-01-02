/**
 * CNF-15 on the fee bill screen, synthetic data only. Storage is the record every tab shares: an
 * attempt another tab cleared does not come back from this page's memory; memory stands in only
 * where storage cannot be written. A finishing request settles only its own attempt (its storage key,
 * request key and token): a late success or failure of A never clears or overwrites B made meanwhile.
 * Check status is shown whatever the preview's state. Nothing is ever posted again by itself.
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

function show(user = "u1"): () => void {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const r = render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa], user)} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["cnf"], permissions: { "cnf.bill": ["VIEW", "APPROVE"] } }) }}>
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


const statusReads = () => server.calls.filter((c) => c.method === "GET" && /\/cnf\/bills\/requests\//.test(c.path));
const unknown = () => document.querySelector("[data-post-unknown]");
const checkBtn = () => document.querySelector("[data-check-post]") as HTMLButtonElement | null;
const postBtn = () => screen.queryByRole("button", { name: "Post fee invoice" });
const reload = (unmount: () => void, user = "u1") => { unmount(); resetBillAttempts?.(); return show(user); };

const storeKey = () => Object.keys(localStorage).find((k) => k.startsWith("cnf.bill-attempt.")) ?? "";
const otherTab = (k: string, v: unknown) => {
  if (v === null) localStorage.removeItem(k); else localStorage.setItem(k, JSON.stringify(v));
  window.dispatchEvent(new StorageEvent("storage", { key: k }));
};

describe("CNF fee bill recovery across tabs (CNF-15)", () => {
  it("an unknown attempt cleared in another tab does not come back from memory", async () => {
    server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
    server.on("GET", /\/cnf\/bills\/requests\//, () => { throw new TypeError("Failed to fetch"); });
    show();
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(unknown()).not.toBeNull());
    const k = storeKey();
    expect(k).not.toBe("");
    otherTab(k, null); // the other tab settled and cleared it
    await waitFor(() => expect(unknown()).toBeNull());
    expect(postBtn()).not.toBeNull();
    expect(posts()).toHaveLength(1);
  });

  it("a late success or failure of A leaves B, made meanwhile, as it is", async () => {
    for (const late of ["success", "failure"] as const) {
      localStorage.clear();
      resetBillAttempts();
      let answer: (v: unknown) => void = () => {};
      let fail: (e: unknown) => void = () => {};
      server.replace("POST", /\/cnf\/bills$/, () => new Promise((res, rej) => { answer = res; fail = rej; }));
      const unmount = show();
      await pick();
      await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
      await waitFor(() => expect(posts().length).toBeGreaterThan(0));
      const k = storeKey();
      const a = JSON.parse(localStorage.getItem(k) ?? "null");
      const b = { ...a, key: "bbbbbbbb-0000-4000-8000-00000000000b", token: "t-b", state: "unknown" };
      otherTab(k, b); // another tab cleared A and made B for the same dates
      if (late === "success") answer({ invoiceNo: "DIBRSI2627000009", total: "1180.00" });
      else fail(new TypeError("Failed to fetch"));
      await new Promise((r) => setTimeout(r, 80));
      expect(JSON.parse(localStorage.getItem(k) ?? "null")?.key).toBe(b.key);
      expect(unknown()).not.toBeNull(); // B is still shown as unknown
      unmount();
    }
  });

  it("Check status is shown though the preview cannot be read", async () => {
    server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
    server.on("GET", /\/cnf\/bills\/requests\//, () => { throw new TypeError("Failed to fetch"); });
    let unmount = show();
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(checkBtn()).not.toBeNull());
    // A reload while the preview cannot be read: the unknown Post and its Check status still show.
    server.replace("GET", /\/cnf\/bills\/preview/, { error: { code: "internal", message: "failed" } }, 500);
    unmount = reload(unmount);
    await pick();
    await waitFor(() => expect(checkBtn()).not.toBeNull());
    server.replace("GET", /\/cnf\/bills\/requests\//, { status: "not_posted" });
    const before = statusReads().length;
    checkBtn()?.click();
    await waitFor(() => expect(checkBtn()).toBeNull());
    expect(statusReads().length).toBe(before + 1);
    // Recorded as not posted; Retry waits for a preview that can be read, and is never sent by itself.
    expect(JSON.parse(localStorage.getItem(storeKey()) ?? "null")?.state).toBe("not_posted");
    await new Promise((r) => setTimeout(r, 50));
    expect(posts()).toHaveLength(1);
    unmount();
  });

  it("where storage cannot be written, this page's memory keeps the attempt", async () => {
    server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
    server.on("GET", /\/cnf\/bills\/requests\//, () => { throw new TypeError("Failed to fetch"); });
    const set = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("QuotaExceededError"); });
    try {
      const unmount = show();
      await pick();
      await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
      await waitFor(() => expect(unknown()).not.toBeNull());
      unmount();
      show(); // a remount, not a reload: memory still holds it
      await pick();
      await waitFor(() => expect(unknown()).not.toBeNull());
      expect(postBtn()).toBeNull();
    } finally {
      set.mockRestore();
    }
  });

  it("another account on the same browser does not see or settle the first account's attempt", async () => {
    server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
    server.on("GET", /\/cnf\/bills\/requests\//, () => { throw new TypeError("Failed to fetch"); });
    let unmount = show("u1");
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(unknown()).not.toBeNull());
    unmount = reload(unmount, "u2");
    await pick();
    await waitFor(() => expect(postBtn()).not.toBeNull());
    expect(unknown()).toBeNull();
    unmount = reload(unmount, "u1");
    await pick();
    await waitFor(() => expect(unknown()).not.toBeNull());
    expect(posts()).toHaveLength(1);
    unmount();
  });

  it("a Post that the server answers as already posted and since cancelled posts nothing more", async () => {
    server.on("POST", /\/cnf\/bills$/, { invoiceNo: "DIBRSI2627000004", total: "1180.00", invoiceStatus: "cancelled" });
    show();
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await screen.findByText(/is now cancelled\. Nothing more was posted\./);
    await new Promise((r) => setTimeout(r, 50));
    expect(posts()).toHaveLength(1);
  });
});

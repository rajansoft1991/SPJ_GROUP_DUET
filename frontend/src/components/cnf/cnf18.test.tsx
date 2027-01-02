/**
 * CNF-18 and CNF-19 on the fee bill screen, synthetic data only. CNF-18: a check starts and settles
 * only the live attempt of this operator (key and token as stored now); an attempt another tab
 * removed stays removed, whatever late answer arrives, in any order; a newer attempt B is left alone.
 * CNF-19: Retry rereads the attempt and sends it only with the preview it was made from; where the
 * entries changed, the old request is not sent, the changes are shown and a new Post is deliberate.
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
const p1200 = { lines: [line("120.000", "1200.00")], taxable: "1200.00", token: "t-1200", postable: true, zeroSources: [] };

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

function show(user = "u1"): () => void {
  const { sdfa } = world();
  client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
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

const slot = () => Object.keys(localStorage).find((k) => k.startsWith("cnf.bill-attempt.")) ?? "";
const otherTab = (k: string, v: unknown) => {
  if (v === null) localStorage.removeItem(k); else localStorage.setItem(k, JSON.stringify(v));
  window.dispatchEvent(new StorageEvent("storage", { key: k }));
};
const retryBtn = () => document.querySelector("[data-retry-post]") as HTMLButtonElement | null;
async function unknownPost() {
  server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
  const unmount = show();
  await pick();
  await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
  await waitFor(() => expect(unknown()).not.toBeNull());
  return unmount;
}

describe("CNF completed attempts stay completed (CNF-18)", () => {
  for (const late of ["not_posted", "unknown"] as const) {
    it(`an attempt another tab settled does not come back from a late ${late} answer`, async () => {
      let answer: (v: unknown) => void = () => {};
      let fail: (e: unknown) => void = () => {};
      server.on("GET", /\/cnf\/bills\/requests\//, () => new Promise((r, j) => { answer = r; fail = j; }));
      await unknownPost();
      await waitFor(() => expect(statusReads().length).toBeGreaterThan(0));
      const k = slot();
      otherTab(k, null); // the other tab found it posted and cleared it
      if (late === "not_posted") answer({ status: "not_posted" }); else fail(new TypeError("Failed to fetch"));
      await new Promise((r) => setTimeout(r, 60));
      expect(localStorage.getItem(k)).toBeNull();
      expect(retryBtn()).toBeNull();
      expect(unknown()).toBeNull();
      expect(posts()).toHaveLength(1);
    });
  }

  it("a late answer for A leaves the newer attempt B as it is", async () => {
    let answer: (v: unknown) => void = () => {};
    server.on("GET", /\/cnf\/bills\/requests\//, () => new Promise((r) => { answer = r; }));
    await unknownPost();
    await waitFor(() => expect(statusReads().length).toBeGreaterThan(0));
    const k = slot();
    const a = JSON.parse(localStorage.getItem(k) ?? "null");
    const b = { ...a, key: "bbbbbbbb-0000-4000-8000-00000000000b", token: "t-b", state: "unknown" };
    otherTab(k, b);
    answer({ status: "not_posted" });
    await new Promise((r) => setTimeout(r, 60));
    expect(JSON.parse(localStorage.getItem(k) ?? "null")).toMatchObject({ key: b.key, state: "unknown" });
    expect(retryBtn()).toBeNull();
  });

  it("replies in reversed order: posted settles it, a later not_posted does not restore it", async () => {
    let first: (v: unknown) => void = () => {};
    let n = 0;
    server.on("GET", /\/cnf\/bills\/requests\//, () => { n += 1; return n === 1 ? new Promise((r) => { first = r; }) : { status: "posted", bill: { invoiceNo: "DIBRSI2627000003", total: "1180.00" } }; });
    const unmount = await unknownPost();
    await waitFor(() => expect(statusReads()).toHaveLength(1));
    const k = slot();
    reload(unmount); // the first check is still on its way from the old page
    await pick();
    (await waitFor(() => { const b = checkBtn(); expect(b).not.toBeNull(); return b!; })).click();
    await screen.findByText(/Invoice DIBRSI2627000003 was posted/);
    first({ status: "not_posted" });
    await new Promise((r) => setTimeout(r, 60));
    expect(localStorage.getItem(k)).toBeNull();
    expect(retryBtn()).toBeNull();
    expect(posts()).toHaveLength(1);
  });
});

describe("CNF Retry bound to its preview (CNF-19)", () => {
  async function notPosted() {
    server.replace("GET", /\/cnf\/bills\/requests\//, { status: "not_posted" });
    server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
    show();
    await pick();
    await userEvent.click(await screen.findByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(retryBtn()).not.toBeNull());
  }

  it("with the entries changed, Retry does not send the old request; the changes are shown and Post is a new step", async () => {
    await notPosted();
    current = p1200;
    server.replace("POST", /\/cnf\/bills$/, { invoiceNo: "DIBRSI2627000004", total: "1416.00" });
    // The screen reads the preview again and shows the changed one; the attempt was made from the old one.
    await client.invalidateQueries();
    await screen.findByText("Before GST ₹1200.00");
    retryBtn()!.click();
    await waitFor(() => expect(document.querySelector("[data-preview-changed]")).not.toBeNull());
    expect(posts()).toHaveLength(1);
    expect(localStorage.getItem(slot())).toBeNull();
    await waitFor(() => expect(postBtn()).not.toBeNull());
  });

  it("a Retry for an attempt another tab replaced sends nothing", async () => {
    await notPosted();
    const k = slot();
    const a = JSON.parse(localStorage.getItem(k) ?? "null");
    localStorage.setItem(k, JSON.stringify({ ...a, key: "bbbbbbbb-0000-4000-8000-00000000000b", token: "t-b", state: "not_posted" })); // no event reached this page yet
    retryBtn()!.click();
    await new Promise((r) => setTimeout(r, 60));
    expect(posts()).toHaveLength(1);
  });
});

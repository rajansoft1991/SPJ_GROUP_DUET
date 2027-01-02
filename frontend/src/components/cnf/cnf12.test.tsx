/**
 * CNF-12 and CNF-13 on the fee bill screen, synthetic data only. CNF-12: a Post or a status check
 * cut off by a hard reload comes back as "Posting status unknown" with a usable Check status; nothing
 * is sent by itself; a second tab sees the attempt; another operator never sees it. CNF-13: a request
 * that posted an invoice since cancelled is reported as such, and the same request with another
 * preview is a conflict.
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
const { toast } = await import("sonner");

const line = (qty: string, amount: string, rate = "10.00") => ({ kind: "receipt", agreementFrom: "2026-12-01", quantity: qty, entries: 1, earlier: 0, rate, amount });
const p1000 = { lines: [line("100.000", "1000.00")], taxable: "1000.00", token: "t-1000", postable: true, zeroSources: [] };
const p1200 = { lines: [line("120.000", "1200.00")], taxable: "1200.00", token: "t-1200", postable: true, zeroSources: [] };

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

describe("CNF fee bill recovery after a reload (CNF-12)", () => {
  it("a hard reload during the Post: status unknown with Check status, nothing sent again, then Retry with the same key", async () => {
    server.on("POST", /\/cnf\/bills$/, () => new Promise(() => {}));
    let unmount = show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    unmount = reload(unmount);
    await pick();
    await waitFor(() => expect(unknown()).not.toBeNull());
    expect(checkBtn()).not.toBeNull();
    expect(postBtn()).toBeNull();
    expect(posts()).toHaveLength(1);
    server.on("GET", /\/cnf\/bills\/requests\//, { status: "not_posted" });
    server.replace("POST", /\/cnf\/bills$/, { invoiceNo: "SYN-INV-1", total: "1180.00", invoiceStatus: "posted" }, 201);
    await userEvent.click(checkBtn()!);
    const retry = await waitFor(() => { const b = document.querySelector("[data-retry-post]") as HTMLButtonElement | null; expect(b).not.toBeNull(); return b!; });
    await userEvent.click(retry);
    await waitFor(() => expect(posts()).toHaveLength(2));
    expect((posts()[1].body as { requestKey: string }).requestKey).toBe((posts()[0].body as { requestKey: string }).requestKey);
    unmount();
  });

  it("a hard reload during the status check: Check status is usable again and reads that request", async () => {
    server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
    server.on("GET", /\/cnf\/bills\/requests\//, () => new Promise(() => {}));
    let unmount = show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(statusReads()).toHaveLength(1));
    unmount = reload(unmount);
    server.replace("GET", /\/cnf\/bills\/requests\//, { status: "posted", bill: { invoiceNo: "SYN-INV-2", total: "1180.00" } });
    await pick();
    await waitFor(() => expect(checkBtn()).not.toBeNull());
    await userEvent.click(checkBtn()!);
    await waitFor(() => expect(document.querySelector("[data-post-confirmed]")?.textContent).toContain("SYN-INV-2"));
    expect(posts()).toHaveLength(1);
    unmount();
  });

  it("another operator on the same browser does not see the attempt; a second tab does", async () => {
    server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
    server.on("GET", /\/cnf\/bills\/requests\//, () => { throw new TypeError("Failed to fetch"); });
    let unmount = show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(checkBtn()).not.toBeNull());
    const stored = Object.keys(localStorage).find((k) => k.startsWith("cnf.bill-attempt."))!;
    unmount = reload(unmount, "u2");
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    expect(unknown()).toBeNull();
    unmount();
    // A second tab of the first operator: the attempt arrives by the browser's storage event.
    const kept = localStorage.getItem(stored)!;
    localStorage.removeItem(stored);
    resetBillAttempts?.();
    unmount = show("u1");
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    expect(unknown()).toBeNull();
    localStorage.setItem(stored, kept);
    window.dispatchEvent(new StorageEvent("storage", { key: stored }));
    await waitFor(() => expect(unknown()).not.toBeNull());
    expect(posts()).toHaveLength(1);
    unmount();
  });
});

describe("CNF request identity and invoice status (CNF-13)", () => {
  it("a request whose invoice was cancelled since is reported as cancelled, and nothing is sent again", async () => {
    server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
    server.on("GET", /\/cnf\/bills\/requests\//, { status: "cancelled", bill: { invoiceNo: "SYN-INV-3", total: "1180.00" } });
    show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(document.querySelector("[data-post-confirmed]")?.textContent).toContain("is now cancelled"));
    expect(posts()).toHaveLength(1);
  });

  it("the same request with another preview is refused as a conflict and the attempt is dropped", async () => {
    server.on("POST", /\/cnf\/bills$/, { error: { code: "request_conflict", message: "This request already posted a bill from another preview. Reload the preview; nothing more was posted." } }, 409);
    show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(vi.mocked(toast.error).mock.calls.some((c) => String(c[0]).includes("another preview"))).toBe(true));
    expect(unknown()).toBeNull();
  });
});

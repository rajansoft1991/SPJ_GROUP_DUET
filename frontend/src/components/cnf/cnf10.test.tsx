/**
 * CNF-10 on the fee bill screen, synthetic data only. A Post with no answer leaves its status
 * unknown: Post is held, and only the server's answer for that very request settles it. Posted shows
 * the invoice number and amount; not posted offers Retry, which sends the same request. A new preview,
 * an empty preview or a bill of the same amount in the list never settles it. Each branch, principal
 * and dates keeps its own attempt (A, B, A), across a remount and a reload.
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

function show(): () => void {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const r = render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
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
const postBtn = () => screen.queryByRole("button", { name: "Post fee invoice" });

describe("CNF fee bill status after an unanswered Post (CNF-10)", () => {
  it("holds Post until the server answers for that request, whatever the preview and list show, then shows the invoice", async () => {
    let status: "fail" | "posted" = "fail";
    server.on("POST", /\/cnf\/bills$/, () => { current = { ...p1000, lines: [], taxable: "0.00", token: "t-empty", postable: false }; throw new TypeError("Failed to fetch"); });
    server.on("GET", /\/cnf\/bills\/requests\//, () => { if (status === "fail") throw new TypeError("Failed to fetch"); return { status: "posted", bill: { invoiceNo: "SYN/CF/0001", total: "1180.00" } }; });
    server.replace("GET", /\/cnf\/bills\?/, [{ id: "b1", invoiceNo: "OTHER/0009", principal: "Synthetic Principal Ltd", periodFrom: "2026-12-01", periodTo: "2026-12-31", taxable: "1000.00", total: "1180.00" }]);
    show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(postBtn()!);
    await waitFor(() => expect(unknown()?.textContent).toContain("₹1000.00 before GST got no answer"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Check status" })).toBeTruthy());
    // An empty preview and a bill of the same amount in the list settle nothing.
    expect(postBtn()).toBeNull();
    expect(screen.queryByText(/was posted/)).toBeNull();
    const key = (posts()[0].body as { requestKey: string }).requestKey;
    expect(key).toMatch(/^[0-9a-f-]{36}$/);
    status = "posted";
    await userEvent.click(screen.getByRole("button", { name: "Check status" }));
    await waitFor(() => expect(document.querySelector("[data-post-confirmed]")?.textContent).toBe("Invoice SYN/CF/0001 was posted, ₹1180.00. Nothing more to do."));
    expect(statusReads().every((c) => c.path.includes(key))).toBe(true);
    expect(unknown()).toBeNull();
    expect(posts()).toHaveLength(1);
  });

  it("offers Retry only when the server has no invoice from that request, and Retry sends the same request", async () => {
    let n = 0;
    server.on("POST", /\/cnf\/bills$/, () => { n += 1; if (n === 1) throw new TypeError("Failed to fetch"); return { id: "b1", invoiceNo: "SYN/CF/0002", total: "1180.00" }; });
    server.on("GET", /\/cnf\/bills\/requests\//, { status: "not_posted" });
    show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(postBtn()!);
    const retry = await screen.findByRole("button", { name: "Retry post" });
    expect(postBtn()).toBeNull();
    await userEvent.click(retry);
    await waitFor(() => expect(vi.mocked(toast.success)).toHaveBeenCalledWith("Invoice SYN/CF/0002 posted, ₹1180.00."));
    const [a, b] = posts().map((c) => c.body as { requestKey: string; previewToken: string });
    expect(b.requestKey).toBe(a.requestKey);
    expect(b.previewToken).toBe(a.previewToken);
    await waitFor(() => expect(postBtn()).not.toBeNull());
  });

  it("keeps each attempt to its own dates (A, B, A), across a remount and a reload", async () => {
    server.on("POST", /\/cnf\/bills$/, () => { throw new TypeError("Failed to fetch"); });
    server.on("GET", /\/cnf\/bills\/requests\//, () => { throw new TypeError("Failed to fetch"); });
    let unmount = show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(postBtn()!);
    await waitFor(() => expect(unknown()).not.toBeNull());
    const to = screen.getByLabelText("To") as HTMLInputElement;
    const a = to.value;
    const b = new Date(new Date(`${a}T00:00:00Z`).getTime() - 86400000).toISOString().slice(0, 10);
    await userEvent.clear(to);
    await userEvent.type(to, b);
    await waitFor(() => expect(unknown()).toBeNull());
    await waitFor(() => expect(postBtn()).not.toBeNull());
    await userEvent.clear(to);
    await userEvent.type(to, a);
    await waitFor(() => expect(unknown()).not.toBeNull());
    // A remount, then a reload (this page's memory gone, the browser's storage kept).
    unmount();
    unmount = show();
    await pick();
    await waitFor(() => expect(unknown()).not.toBeNull());
    unmount();
    resetBillAttempts?.();
    show();
    await pick();
    await waitFor(() => expect(unknown()).not.toBeNull());
    expect(postBtn()).toBeNull();
    expect(posts()).toHaveLength(1);
  });
});

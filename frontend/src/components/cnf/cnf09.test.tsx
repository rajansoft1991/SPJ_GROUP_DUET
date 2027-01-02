/**
 * CNF-09 on the fee bill screen, synthetic data only. A refused post names what changed entry by entry,
 * even when the total is the same (an LC renamed; an entry swapped for another of equal quantity).
 * Its answer belongs to the parameters it was sent with: a principal changed meanwhile shows no
 * stale message. The branch, principal and dates are locked while a post is on its way. After a
 * refused or unanswered post, Post waits for a preview read after it; a failed refresh keeps it
 * disabled. A lost answer is not retried by itself, and the retry the user makes posts at most once.
 */
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));
vi.mock("next/navigation", () => ({ useParams: () => ({}), useSearchParams: () => new URLSearchParams(), useRouter: () => ({ push: vi.fn() }) }));
const { CNFBillsView } = await import("./cnf");

const line = (qty: string, amount: string, rate = "10.00") => ({ kind: "receipt", agreementFrom: "2026-12-01", quantity: qty, entries: 1, earlier: 0, rate, amount });
const p1000 = { lines: [line("100.000", "1000.00")], taxable: "1000.00", token: "t-1000", postable: true, zeroSources: [] };
const p1200 = { lines: [line("120.000", "1200.00")], taxable: "1200.00", token: "t-1200", postable: true, zeroSources: [] };

let server: ReturnType<typeof installServer>;
let current: unknown;
beforeEach(() => {
  server = installServer();
  current = p1000;
  server.on("GET", /\/cnf\/choices/, { principals: [{ id: "pr1", code: "SYNP", name: "Synthetic Principal Ltd", active: true }], godowns: [], products: [], parties: [], transporters: [], agreements: [] });
  server.on("GET", /\/cnf\/bills\/preview/, () => current);
  server.on("GET", /\/cnf\/bills\?/, []);
  server.otherwise([]);
});

function show() {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["cnf"], permissions: { "cnf.bill": ["VIEW", "APPROVE"] } }) }}>
        <CNFBillsView />
      </Harness>
    </QueryClientProvider>,
  );
}
const posts = () => server.calls.filter((c) => c.method === "POST" && /\/cnf\/bills$/.test(c.path));
async function pick() {
  await screen.findByRole("option", { name: "SYNP · Synthetic Principal Ltd" });
  await userEvent.selectOptions(screen.getByLabelText("Principal"), "pr1");
}


const src = (id: string, no: string, qty: string, extra: object = {}) => ({ kind: id.startsWith("l") ? "dispatch" : "receipt", id, no, date: "2026-12-20", quantity: qty, rate: "10.00",
  agreement: "ag1", agreementFrom: "2026-12-01", item: "fee", ...extra });
const withSources = (p: typeof p1000, sources: object[], token = p.token) => ({ ...p, token, sources });

describe("CNF fee bill answers and controls (CNF-09)", () => {
  it("names an LC renamed and an entry swapped at an equal total", async () => {
    const was = withSources(p1000, [src("r1", "CH-1", "60.000"), src("l1", "LC-A", "40.000")]);
    const now = withSources(p1000, [src("r2", "CH-2", "60.000"), src("l1", "LC-A2", "40.000")], "t-new");
    current = was;
    server.on("POST", /\/cnf\/bills$/, { error: { code: "preview_changed", message: "changed", details: now } }, 409);
    show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    current = now;
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    const msg = await waitFor(() => { const t = document.querySelector("[data-preview-changed]")?.textContent ?? ""; expect(t).not.toBe(""); return t; });
    expect(msg).toContain("Lifting certificate LC-A was renamed LC-A2");
    expect(msg).toContain("Receipt CH-2 (60.000 MT) was added");
    expect(msg).toContain("Receipt CH-1 (60.000 MT) was cancelled or billed");
  });

  it("locks the controls while posting, and shows no answer of another principal's post", async () => {
    let answer: (v: unknown) => void = () => {};
    server.replace("GET", /\/cnf\/choices/, { principals: [{ id: "pr1", code: "SYNP", name: "Synthetic Principal Ltd", active: true }, { id: "pr2", code: "SYNQ", name: "Second principal", active: true }],
      godowns: [], products: [], parties: [], transporters: [], agreements: [] });
    server.on("POST", /\/cnf\/bills$/, () => new Promise((r) => { answer = r; }), 409);
    show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    expect((screen.getByLabelText("Principal") as HTMLSelectElement).matches(":disabled")).toBe(true);
    expect((screen.getByLabelText("From") as HTMLInputElement).matches(":disabled")).toBe(true);
    // The post is refused only after the user has moved to the other principal.
    act(() => answer({ error: { code: "preview_changed", message: "changed", details: p1200 } }));
    await waitFor(() => expect((screen.getByLabelText("Principal") as HTMLSelectElement).matches(":disabled")).toBe(false));
    await userEvent.selectOptions(screen.getByLabelText("Principal"), "pr2");
    await waitFor(() => expect(server.calls.some((c) => c.path.includes("principalId=pr2"))).toBe(true));
    await screen.findByText("Before GST ₹1000.00");
    expect(document.querySelector("[data-preview-changed]")).toBeNull();
  });

  it("keeps Post disabled when the refresh after a refused post fails", async () => {
    let fail = false;
    server.replace("GET", /\/cnf\/bills\/preview/, () => { if (fail) throw new TypeError("Failed to fetch"); return current; });
    server.on("POST", /\/cnf\/bills$/, () => { fail = true; return { error: { code: "preview_changed", message: "changed", details: p1200 } }; }, 409);
    show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(document.querySelector("[data-preview-stale]")?.textContent).toContain("could not be read again"));
    const btn = screen.getByRole("button", { name: "Post fee invoice" }) as HTMLButtonElement;
    expect(btn.disabled).toBe(true);
    fireEvent.click(btn);
    expect(posts()).toHaveLength(1);
  });

  it("does not retry a lost answer by itself; the user's retry posts at most once", async () => {
    let n = 0;
    server.on("POST", /\/cnf\/bills$/, () => {
      n += 1;
      if (n === 1) { current = { ...p1000, lines: [], taxable: "0.00", token: "t-empty", postable: false }; throw new TypeError("Failed to fetch"); }
      return { error: { code: "preview_changed", message: "changed", details: current } };
    }, 409);
    show();
    await pick();
    await screen.findByText("Before GST ₹1000.00");
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(document.querySelector("[data-preview-changed]")?.textContent).toContain("may or may not have made an invoice"));
    // The first post went through (the entries are billed): the fresh preview offers nothing to post.
    await waitFor(() => expect(screen.getByText("Before GST ₹0.00")).toBeTruthy());
    expect(screen.queryByRole("button", { name: "Post fee invoice" })).toBeNull();
    expect(posts()).toHaveLength(1);
  });
});

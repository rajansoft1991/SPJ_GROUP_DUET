/**
 * CNF-05 and CNF-07 on the fee bill screen, synthetic data only. The post names the preview it was
 * made from; when the server answers that the bill changed (100 MT reviewed at ₹1,000, 120 MT now at
 * ₹1,200), nothing is posted, the fresh preview is shown with the reason, and a second click posts
 * from it. A zero-fee-only preview offers no Post and says why; a mixed one lists the no-charge
 * sources the bill would link.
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

describe("CNF fee bill posts what was reviewed (CNF-05)", () => {
  it("refuses a stale preview, shows the fresh one and posts from it on a second click", async () => {
    server.on("POST", /\/cnf\/bills$/, { error: { code: "preview_changed", message: "The bill changed since you reviewed it.", details: p1200 } }, 409);
    show();
    await pick();
    expect(await screen.findByText("Before GST ₹1000.00")).toBeTruthy();
    current = p1200; // another operator adds 20 MT
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(posts()).toHaveLength(1));
    expect(posts()[0].body).toMatchObject({ principalId: "pr1", previewToken: "t-1000" });
    expect(await screen.findByText("Before GST ₹1200.00")).toBeTruthy();
    expect(document.querySelector("[data-preview-changed]")?.textContent).toContain("the total before GST is ₹1200.00 (was ₹1000.00)");
    server.replace("POST", /\/cnf\/bills$/, { invoiceNo: "INV-1", total: "1416.00" });
    await userEvent.click(screen.getByRole("button", { name: "Post fee invoice" }));
    await waitFor(() => expect(posts()).toHaveLength(2));
    expect(posts()[1].body).toMatchObject({ previewToken: "t-1200" });
  });
});

describe("CNF zero-fee transparency (CNF-07)", () => {
  it("offers no Post for a zero-fee-only preview and says why", async () => {
    current = { lines: [{ ...line("20.000", "0.00", "0.00"), kind: "dispatch" }], taxable: "0.00", token: "t-0", postable: false,
      zeroSources: [{ kind: "dispatch", id: "l1", no: "LC-A", date: "2026-12-31", quantity: "20" }] };
    show();
    await pick();
    expect(await screen.findByText("Nothing to invoice")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Post fee invoice" })).toBeNull();
  });

  it("lists the no-charge sources a mixed bill would link and lock", async () => {
    current = { lines: [line("5.000", "60.00", "12.00"), { ...line("10.000", "0.00", "0.00"), kind: "dispatch" }], taxable: "60.00", token: "t-60", postable: true,
      zeroSources: [{ kind: "dispatch", id: "l2", no: "LC-B", date: "2027-01-01", quantity: "10" }] };
    show();
    await pick();
    expect(await screen.findByText("No-charge entries this bill also takes")).toBeTruthy();
    expect(document.querySelector("[data-zero-sources]")?.textContent).toContain("Lifting certificate LC-B, 01/01/2027, 10 MT");
    expect(screen.getByRole("button", { name: "Post fee invoice" })).toBeTruthy();
  });
});

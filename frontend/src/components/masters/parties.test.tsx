/**
 * PARTY-01: the Parties screen. Buttons follow the server's rights; a new party sends PAN and GST
 * registrations with their effective dates; a master approver approves only parties someone else
 * sent. Synthetic PANs and GSTINs only.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import { balanceWords, gstinCheck, gstinHint, partyChanges, type MasterRights, type Party } from "@/lib/masters";
import type { Action } from "@/lib/types";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
const downloadFile = vi.fn(async () => {});
vi.mock("@/lib/documents", () => ({ downloadFile }));
vi.mock("next/link", () => ({ default: ({ href, children, ...p }: { href: string; children: ReactNode }) => <a href={href} {...p}>{children}</a> }));

const { PartiesView } = await import("./parties");

const VIEW: MasterRights = { view: true, create: false, edit: false };
const EDIT: MasterRights = { view: true, create: true, edit: true };

const party = (extra: Partial<Party> = {}): Party => ({
  id: "p1", code: "PTY00001", legalName: "Shiva Steel Private Limited", tradeName: null, pan: "AABCS1234F",
  gstins: [{ id: "g1", gstin: "20AABCS1234F1Z5", stateCode: "20", validFrom: "2019-04-01", cancelledFrom: null, active: true }],
  active: true, version: 1, approval: "approved", submittedBy: null, submittedByYou: false, approvedBy: "Synthetic approver",
  approvedAt: "2026-12-24T10:00:00Z", rejectionReason: null, createdAt: "2026-12-24T10:00:00Z", updatedAt: null, ...extra,
});
const list = (can: MasterRights, parties: Party[], canApprove = false) => ({ parties, total: parties.length, page: 1, pageSize: 25, can, canApprove });

let server: ReturnType<typeof installServer>;

function show(permissions: Record<string, Action[]>) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["admin"], permissions }) }}>
        <PartiesView />
      </Harness>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  server = installServer();
});

describe("Parties", () => {
  it("view only: lists the party with PAN and registrations, and no Add or Edit", async () => {
    server.on("GET", /\/masters\/parties\?/, list(VIEW, [party(), party({ id: "p2", code: "PTY00002", legalName: "Ram Kirana", pan: null, gstins: [] })]));
    show({ "master.party": ["VIEW"] });
    const row = (await screen.findByText("Shiva Steel Private Limited")).closest("[data-party]") as HTMLElement;
    expect(within(row).getByText("AABCS1234F")).toBeTruthy();
    expect(within(row).getByText(/from 2019-04-01/)).toBeTruthy();
    const ram = screen.getByText("Ram Kirana").closest("[data-party]") as HTMLElement;
    expect(within(ram).getByText("Unregistered")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Add party/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Edit/ })).toBeNull();
  });

  it("adds a party, offering the PAN carried by its GSTIN", async () => {
    server.on("GET", /\/masters\/parties\?/, list(EDIT, []));
    server.on("POST", /\/masters\/parties$/, { id: "p9", code: "PTY00009" }, 201);
    show({ "master.party": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: /Add party/ }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Legal name"), "Ram Traders");
    await userEvent.click(within(dialog).getByRole("button", { name: /Add GSTIN/ }));
    await userEvent.type(within(dialog).getByLabelText("GSTIN 1"), "20aapfr5678k1zn");
    await userEvent.click(within(dialog).getByRole("button", { name: "Use PAN AAPFR5678K from the GSTIN" }));
    await userEvent.type(within(dialog).getByLabelText("Effective from"), "2021-07-01");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add party" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({
      code: "", legalName: "Ram Traders", tradeName: "", pan: "AAPFR5678K", gstins: [{ gstin: "20AAPFR5678K1ZN", validFrom: "2021-07-01" }],
    });
    expect(server.mutations()[0].key).toMatch(/^[0-9a-f-]{36}$/i);
  });

  it("a master approver approves a party someone else sent, never their own", async () => {
    server.on("GET", /\/masters\/parties\?/, list(VIEW, [
      party({ approval: "pending", submittedBy: "Synthetic maker", approvedBy: null, approvedAt: null }),
      party({ id: "p2", code: "PTY00002", legalName: "Ram Traders", approval: "pending", submittedBy: "Me", submittedByYou: true }),
    ], true));
    server.on("POST", /\/masters\/parties\/p1\/approve$/, party());
    show({ "master.party": ["VIEW", "APPROVE"] });
    const own = (await screen.findByText("Ram Traders")).closest("[data-party]") as HTMLElement;
    expect(within(own).queryByRole("button", { name: /Approve/ })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Approve PTY00001" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ version: 1, reason: "" });
  });

  it("links a customer only through its GSTIN, after a person confirms; PAN-only needs a master approver", async () => {
    server.on("GET", /\/masters\/parties\?/, list(VIEW, [party()]));
    server.on("GET", /\/masters\/parties\/account-review/, {
      total: 3, canLink: true, canConfirmPAN: false,
      accounts: [
        { id: "c1", code: "C1", name: "Shiva Steel Jharkhand", gstin: "20AABCS1234F1Z5", candidate: { id: "p1", code: "PTY00001", name: "Shiva Steel Private Limited", match: "gstin" } },
        { id: "c2", code: "C2", name: "Shiva Steel Bihar", gstin: "10AABCS1234F1Z6", candidate: { id: "p1", code: "PTY00001", name: "Shiva Steel Private Limited", match: "pan" } },
        { id: "c3", code: "C3", name: "Ram Traders", gstin: "20AAPFR5678K1ZN", candidate: null },
      ],
    });
    server.on("POST", /\/masters\/parties\/p1\/accounts$/, { accountId: "c1", partyId: "p1", role: "customer", match: "gstin" });
    show({ "master.party": ["VIEW"], "sales.customer": ["VIEW", "EDIT"] });
    await userEvent.click(await screen.findByRole("radio", { name: "Link this company's customers" }));
    const c1 = (await screen.findByText("Shiva Steel Jharkhand")).closest("[data-account]") as HTMLElement;
    const c2 = screen.getByText("Shiva Steel Bihar").closest("[data-account]") as HTMLElement;
    const c3 = screen.getByText("Ram Traders").closest("[data-account]") as HTMLElement;
    expect(within(c2).getByText(/Only the PAN matches/)).toBeTruthy();
    expect(within(c2).queryByRole("button", { name: "Link" })).toBeNull();
    expect(within(c3).getByText("No approved party with this PAN")).toBeTruthy();
    expect(within(c3).queryByRole("button", { name: "Link" })).toBeNull();
    expect(server.mutations()).toHaveLength(0);
    await userEvent.click(within(c1).getByRole("button", { name: "Link" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Link" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ role: "customer", accountId: "c1" });
  });

  it("shows a party's customer and supplier accounts across the group", async () => {
    server.on("GET", /\/masters\/parties\?/, list(VIEW, [party()]));
    server.on("GET", /\/masters\/parties\/p1\/accounts$/, {
      customer: true, supplier: true,
      accounts: [
        { companyId: "a1", companyCode: "SDFA", companyName: "SDFA", role: "customer", id: "c1", code: "C1", name: "Shiva Steel Jharkhand", gstin: "20AABCS1234F1Z5", active: true },
        { companyId: "a2", companyCode: "PLM", companyName: "PLM", role: "supplier", id: "s1", code: "S1", name: "Shiva Steel", gstin: "20AABCS1234F1Z5", active: true },
      ],
    });
    server.on("GET", /\/masters\/parties\/p1\/balances$/, {
      hiddenCompanies: 1,
      balances: [{ companyId: "a1", companyCode: "SDFA", companyName: "SDFA", role: "customer", id: "c1", code: "C1", name: "Shiva Steel Jharkhand", balance: "1000.00" }],
    });
    show({ "master.party": ["VIEW"] });
    await userEvent.click(await screen.findByRole("button", { name: "Accounts of PTY00001" }));
    const dialog = await screen.findByRole("dialog");
    expect(await within(dialog).findByText(/Customer and Supplier in the group/)).toBeTruthy();
    expect(within(dialog).getByText(/Shiva Steel Jharkhand/)).toBeTruthy();
    expect(within(dialog).getByText("Supplier")).toBeTruthy();
    const c1 = within(dialog).getByText(/Shiva Steel Jharkhand/).closest("[data-account]") as HTMLElement;
    expect(await within(c1).findByText("₹1,000.00 receivable")).toBeTruthy();
    const s1 = dialog.querySelector('[data-account="S1"]') as HTMLElement;
    expect(within(s1).getByText("Not shown")).toBeTruthy();
    expect(within(dialog).getByText(/1 company is not shown/)).toBeTruthy();
  });

  it("shows one ledger across the group, each line led by its company code, never netted", async () => {
    server.on("GET", /\/masters\/parties\?/, list(VIEW, [party()]));
    server.on("GET", /\/masters\/parties\/p1\/ledger/, {
      from: "2026-04-01", to: "2026-12-24", truncated: false, hiddenCompanies: 0,
      accounts: [
        { companyCode: "SDFA", companyName: "SDFA", role: "customer", code: "C1", name: "Shiva Steel", opening: "0.00", debit: "1000.00", credit: "0.00", closing: "1000.00" },
        { companyCode: "PLM", companyName: "PLM", role: "supplier", code: "S1", name: "Shiva Steel", opening: "0.00", debit: "0.00", credit: "400.00", closing: "-400.00" },
      ],
      lines: [
        { date: "2026-06-01", companyCode: "SDFA", role: "customer", account: "C1", number: "SDFASI2627000001", source: "sales.invoice", narration: "Invoice", debit: "1000.00", credit: "0.00", balance: "1000.00" },
        { date: "2026-06-02", companyCode: "PLM", role: "supplier", account: "S1", number: "", source: "purchase.bill", type: "Purchase bill", narration: "Bill", debit: "0.00", credit: "400.00", balance: "-400.00" },
        { date: "2026-06-03", companyCode: "SDFA", role: "customer", account: "C1", number: "SDFARF2627000001", source: "refund", type: "Refund", narration: "Advance back", debit: "0.00", credit: "0.00", balance: "1000.00" },
      ],
      companyTotals: [
        { companyCode: "SDFA", companyName: "SDFA", role: "customer", accounts: 1, opening: "0.00", debit: "1000.00", credit: "0.00", closing: "1000.00" },
        { companyCode: "PLM", companyName: "PLM", role: "supplier", accounts: 1, opening: "0.00", debit: "0.00", credit: "400.00", closing: "-400.00" },
      ],
      groupTotals: [
        { role: "customer", accounts: 1, opening: "0.00", debit: "1000.00", credit: "0.00", closing: "1000.00" },
        { role: "supplier", accounts: 1, opening: "0.00", debit: "0.00", credit: "400.00", closing: "-400.00" },
      ],
    });
    show({ "master.party": ["VIEW"] });
    await userEvent.click(await screen.findByRole("button", { name: "Ledger of PTY00001" }));
    const dialog = await screen.findByRole("dialog");
    const sdfa = (await within(dialog).findAllByText("SDFA")).map((e) => e.closest("[data-ledger-line]")).find(Boolean) as HTMLElement;
    expect(within(sdfa).getByText("SDFASI2627000001")).toBeTruthy();
    const plm = dialog.querySelector('[data-ledger-line="PLM"]') as HTMLElement;
    expect(within(plm).getByText("-400.00")).toBeTruthy();
    expect(within(dialog).getAllByText("₹1,000.00 receivable").length).toBeGreaterThan(0);
    expect(within(dialog).getAllByText("₹400.00 payable").length).toBeGreaterThan(0);
    // DUET-FIX 05: each side's group total stands apart, and each line names its kind.
    const totals = within(dialog).getByRole("table", { name: "Totals" });
    expect(within(totals.querySelector('[data-ledger-total="all/customer"]') as HTMLElement).getByText("₹1,000.00 receivable")).toBeTruthy();
    expect(within(totals.querySelector('[data-ledger-total="all/supplier"]') as HTMLElement).getByText("₹400.00 payable")).toBeTruthy();
    expect(within(dialog).getByText("Refund")).toBeTruthy();
    expect(within(dialog).getByText("Purchase bill")).toBeTruthy();
    expect(within(dialog).getByText(/nothing is set off across companies/)).toBeTruthy();
    await userEvent.type(within(dialog).getByLabelText("From"), "2026-04-01");
    await userEvent.click(within(dialog).getByRole("button", { name: /Download CSV/ }));
    await waitFor(() => expect(downloadFile).toHaveBeenCalled());
    expect((downloadFile.mock.calls[0] as unknown[])[0]).toMatch(/\/masters\/parties\/p1\/ledger\/export\?from=2026-04-01$/);
  });

  it("makes this company's customer from a party's registration", async () => {
    server.on("GET", /\/masters\/parties\?/, list(VIEW, [party()]));
    server.on("GET", /\/masters\/parties\/p1\/accounts$/, { customer: false, supplier: false, accounts: [] });
    server.on("GET", /\/masters\/parties\/p1\/balances$/, { hiddenCompanies: 0, balances: [] });
    server.on("POST", /\/masters\/parties\/p1\/accounts\/new$/, { id: "c9", code: "C0009", role: "customer", partyId: "p1" }, 201);
    show({ "master.party": ["VIEW"], "sales.customer": ["VIEW", "CREATE"] });
    await userEvent.click(await screen.findByRole("button", { name: "Accounts of PTY00001" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.clear(within(dialog).getByLabelText("Credit days"));
    await userEvent.type(within(dialog).getByLabelText("Credit days"), "45");
    await userEvent.click(within(dialog).getByRole("button", { name: "Make customer" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    expect(server.mutations()[0].body).toEqual({ role: "customer", gstinId: "g1", creditDays: 45 });
  });

  it("offers no account making without the right to add accounts", async () => {
    server.on("GET", /\/masters\/parties\?/, list(VIEW, [party()]));
    server.on("GET", /\/masters\/parties\/p1\/accounts$/, { customer: false, supplier: false, accounts: [] });
    server.on("GET", /\/masters\/parties\/p1\/balances$/, { hiddenCompanies: 0, balances: [] });
    show({ "master.party": ["VIEW"], "sales.customer": ["VIEW"] });
    await userEvent.click(await screen.findByRole("button", { name: "Accounts of PTY00001" }));
    const dialog = await screen.findByRole("dialog");
    await within(dialog).findByText(/No company has linked/);
    expect(within(dialog).queryByRole("button", { name: /Make/ })).toBeNull();
  });

  it("words party balances without netting", () => {
    expect(balanceWords("customer", "1000.00")).toBe("₹1,000.00 receivable");
    expect(balanceWords("supplier", "-400.00")).toBe("₹400.00 payable");
    expect(balanceWords("supplier", "50.00")).toBe("₹50.00 advance to the supplier");
    expect(balanceWords("customer", "0.00")).toBe("Nothing due");
  });

  it("checks a GSTIN's last character the same way as the server, and words history", () => {
    expect(gstinCheck("27AAPFU0939F1Z")).toBe("V");
    expect(gstinHint("20AABCS1234F1Z5")).toBeNull();
    expect(gstinHint("20AABCS1234F1Z4")).toMatch(/last character/);
    expect(partyChanges("master.party_gstin_changed", { gstin: "20AABCS1234F1Z5", cancelledFrom: "2024-03-31" })).toEqual([
      "20AABCS1234F1Z5", "cancelled from 2024-03-31",
    ]);
  });

  it("D2.3 details: contact form hides Mobile 2 to 4 and email and sends them only when shown", async () => {
    server.on("GET", /\/masters\/parties\?/, list(EDIT, [party()]));
    server.on("GET", /\/parties\/p1\/details$/, {
      identity: { website: null, tan: null, panCheck: "not_checked", panCheckSource: null, panCheckDate: null },
      addresses: [], attachments: [], can: { edit: true, download: true },
      contacts: [{ id: "c1", purpose: "main", name: "Ramesh Kumar", designation: "Owner", mobile1: "9876543210", mobile2: "9123456780", mobile3: null, mobile4: null,
        whatsapp: "9988776655", landline: null, countryCode: "91", email: "ramesh@example.com", version: 1 }],
    });
    server.on("PUT", /\/parties\/p1\/contacts\/c1$/, { id: "c1" });
    show({ "master.party": ["VIEW", "CREATE", "EDIT"] });
    await userEvent.click(await screen.findByRole("button", { name: "Details of PTY00001" }));
    await userEvent.click(await screen.findByRole("radio", { name: "Contacts" }).catch(() => screen.getByRole("button", { name: "Contacts" })));
    expect(await screen.findByText(/WhatsApp 9988776655/)).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Edit" }));
    expect(screen.queryByLabelText("Mobile 2")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(server.mutations()).toHaveLength(1));
    const body = server.mutations()[0].body as Record<string, unknown>;
    expect(body.mobile1).toBe("9876543210");
    expect("mobile2" in body).toBe(false);
    expect("email" in body).toBe(false);
  });
});

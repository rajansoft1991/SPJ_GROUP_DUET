/** T21 party alias review, T40 dated tax references and T50 party snapshots. Synthetic data only. */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Harness, me, perms, world } from "@/test/world";
import { installServer } from "@/test/server";
import { defaultGST, hsnRule, slabsOn, tdsRule, type TaxRule } from "@/lib/tax-rules";
import { PartySnapshot } from "@/components/documents/party-snapshot";
import { TaxHint } from "@/components/documents/tax-hint";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const { PartyAliasReview } = await import("./party-aliases");
const { TaxRulesPanel } = await import("./tax-rules");

let server: ReturnType<typeof installServer>;
beforeEach(() => {
  server = installServer();
});

function show(node: ReactNode) {
  const { sdfa } = world();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <Harness m={me([sdfa])} companyId={sdfa.id} initial={{ view: "company", companyId: sdfa.id, branchId: null, typeId: null }}
        extra={{ perms: perms(sdfa, { modules: ["admin"], permissions: { "master.party": ["VIEW", "EDIT", "APPROVE"], "master.tax_reference": ["VIEW", "CREATE", "EDIT"] } }) }}>
        {node}
      </Harness>
    </QueryClientProvider>,
  );
}

const alias = (id: string, name: string, extra: object = {}) => ({
  id, partyId: "p1", partyCode: "P0001", partyName: "Synthetic Party", alias: name, scope: "company", note: null, status: "pending",
  proposedBy: "Synthetic steward", proposedByYou: false, decidedBy: null, rejectionReason: null, version: 3, ...extra,
});
const party = { id: "p1", code: "P0001", legalName: "Synthetic Party" };

describe("party alias review", () => {
  it("proposes, approves and rejects within the rights given", async () => {
    server.on("GET", /\/masters\/parties\/aliases\?/, {
      aliases: [alias("a1", "Synth Co"), alias("a2", "Own Name", { proposedByYou: true }), alias("a3", "Group Name", { scope: "group" })],
      can: { proposeGroup: false, proposeCompany: true, decideGroup: false, decideCompany: true },
    });
    server.on("POST", /\/aliases$/, { alias: "New Name" }, 201);
    server.on("POST", /\/aliases\/a1\/(approve|reject)$/, {});
    const user = userEvent.setup();
    show(<PartyAliasReview party={party} />);
    await screen.findByText("Synth Co");
    expect(screen.queryByRole("button", { name: "Approve alias Own Name" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Approve alias Group Name" })).toBeNull();

    await user.click(screen.getByRole("button", { name: /Propose alias/ }));
    let dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText("Alias"), "New Name");
    await user.click(within(dialog).getByRole("button", { name: "Propose" }));
    await waitFor(() => expect(server.mutations()[0]?.body).toEqual({ alias: "New Name", scope: "company", note: "" }));

    await user.click(screen.getByRole("button", { name: "Approve alias Synth Co" }));
    dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(server.mutations()[1]?.path).toMatch(/parties\/p1\/aliases\/a1\/approve$/));

    await user.click(screen.getByRole("button", { name: "Reject alias Synth Co" }));
    dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText("Reason"), "Wrong party");
    await user.click(within(dialog).getByRole("button", { name: "Reject" }));
    await waitFor(() => expect(server.mutations()[2]?.body).toEqual({ version: 3, reason: "Wrong party" }));
  });
});

const rule = (kind: TaxRule["kind"], code: string, rate: string, from: string, to: string | null = null): TaxRule => ({
  id: `${kind}-${code}-${from}`, kind, code, rate, effectiveFrom: from, effectiveTo: to, source: "Synthetic fixture",
});

describe("dated tax references", () => {
  const rules = [
    rule("gst_hsn", "8418", "5.00", "2026-04-01", "2026-06-30"),
    rule("gst_hsn", "8418", "12.00", "2026-07-01"),
    rule("gst_rate", "18.00", "18.00", "2026-05-01", "2026-05-31"),
    rule("tds_section", "194C", "3.50", "2026-04-01"),
  ];

  it("resolves on the document's date and refuses ambiguity", () => {
    expect(defaultGST(rules, "8418", "2026-03-31", "18.00")).toBe("18.00");
    expect(defaultGST(rules, "8418", "2026-06-30", "18.00")).toBe("5.00");
    expect(defaultGST(rules, "8418", "2026-07-01", "18.00")).toBe("12.00");
    expect(slabsOn(["5.00", "18.00"], rules, "2026-06-01", "5.00")).toEqual(["5.00"]);
    expect(slabsOn(["5.00", "18.00"], rules, "2026-06-01", "18.00")).toEqual(["5.00", "18.00"]);
    expect(tdsRule(rules, "194C", "2026-06-01").rule?.rate).toBe("3.50");
    expect(hsnRule([...rules, rule("gst_hsn", "8418", "5.00", "2026-07-02")], "8418", "2026-07-03").problem).toMatch(/More than one/);
  });

  it("offers the dated rate on a line", async () => {
    const onUse = vi.fn();
    render(<TaxHint rules={rules} hsn="8418" date="2026-07-01" rate="18.00" onUse={onUse} />);
    await userEvent.setup().click(screen.getByRole("button", { name: "Use dated 12%" }));
    expect(onUse).toHaveBeenCalledWith("12.00");
  });

  it("adds a TDS reference and hides changes from readers", async () => {
    const body = { rules: [], gstRates: ["5.00"], tdsSections: ["194C"], can: { create: true, edit: true } };
    server.on("GET", /\/masters\/tax-rules\?kind=tds_section/, body);
    server.on("GET", /\/masters\/tax-rules\?kind=gst_hsn/, { ...body, can: { create: false, edit: false } });
    server.on("POST", /\/masters\/tax-rules$/, { code: "194C" }, 201);
    const user = userEvent.setup();
    const first = show(<TaxRulesPanel catalogue="tds-sections" />);
    await user.click(await screen.findByRole("button", { name: /Add dated reference/ }));
    const dialog = await screen.findByRole("dialog");
    await user.selectOptions(within(dialog).getByLabelText("TDS section"), "194C");
    await user.type(within(dialog).getByLabelText("Rate %"), "3.5");
    await user.type(within(dialog).getByLabelText("First day"), "2026-04-01");
    await user.type(within(dialog).getByLabelText("Approved source"), "Synthetic fixture");
    await user.click(within(dialog).getByRole("button", { name: "Add" }));
    await waitFor(() => expect(server.mutations()[0]?.body).toMatchObject({ kind: "tds_section", code: "194C", rate: "3.5", effectiveFrom: "2026-04-01", effectiveTo: null }));
    first.unmount();
    show(<TaxRulesPanel catalogue="hsn-sac" />);
    await screen.findByText("No dated references");
    expect(screen.queryByRole("button", { name: /Add dated reference/ })).toBeNull();
  });
});

describe("party snapshots", () => {
  it("shows saved details and marks legacy and withheld evidence", () => {
    const { rerender } = render(<PartySnapshot party={{ email: "saved@example.invalid", partySnapshot: { status: "captured",
      addresses: [{ id: "a", purpose: "billing", line1: "Saved lane", pin: "400001" }],
      contacts: [{ id: "c", purpose: "main", name: "Saved Contact", countryCode: "91", mobile: "9876500001" }] } }} />);
    expect(screen.getByText("saved@example.invalid")).toBeTruthy();
    expect(screen.getByText(/Saved lane, 400001/)).toBeTruthy();
    expect(screen.getByText("Contact: Saved Contact, +91 9876500001")).toBeTruthy();
    rerender(<PartySnapshot party={{ partySnapshot: { status: "legacy" } }} />);
    expect(screen.getByText(/Saved before party contacts were kept/)).toBeTruthy();
    rerender(<PartySnapshot party={{ partySnapshot: { status: "withheld" } }} />);
    expect(screen.getByText(/only to people who may view parties/)).toBeTruthy();
  });
});

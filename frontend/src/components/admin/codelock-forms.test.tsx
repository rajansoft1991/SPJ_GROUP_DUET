/**
 * CR1-2 (CODE-LOCK-01) at every form that makes an identity code: Company, its new Head office,
 * Location (group branch), Branch, Business category, Sub-category and Type of business.
 *
 * - The field keeps exactly what was typed or pasted. Permitted ASCII is checked on that raw value
 *   before any upper casing, so aß1 is refused and never becomes ASS1; leading zeros stay.
 * - A wrong code shows its field message on blur and on submit (button or Enter), and nothing is sent.
 * - A server refusal shows at the code field only while the field still holds the value that was
 *   sent: once corrected, the old message goes, and Enter sends the corrected code.
 *
 * Synthetic data only; the API is a test double that records each request.
 */
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { GroupSetup } from "@/lib/admin";
import { CompanyContext, type CompanyContextValue } from "@/components/shell/context";
import { CODE_DUPLICATE, CODE_FOUR, CODE_NODE } from "@/lib/codes";

const h = vi.hoisted(() => ({ call: vi.fn(), refresh: vi.fn(), api: vi.fn() }));
vi.mock("@/lib/admin", async (orig) => ({ ...(await orig<typeof import("@/lib/admin")>()), useAdminCall: () => ({ call: h.call, refresh: h.refresh }) }));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), api: h.api }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }));

const { CompanyDialog, GroupBranchDialog } = await import("./group");
const { NodeForm } = await import("./group-nodes");
const { BranchDialog } = await import("./organisation");
const { ApiError } = await import("@/lib/api");

const setup: GroupSetup = {
  group: { id: "g-1", code: "GRP1", name: "Synthetic group" },
  categories: [
    {
      id: "cat-1",
      code: "TRADING",
      name: "Synthetic trading",
      sortOrder: 0,
      modules: [],
      subCategories: [{ id: "sub-1", code: "RETAIL", name: "Synthetic retail", sortOrder: 0, modules: {}, types: [] }],
    },
  ],
  companies: [],
  locations: [],
  modules: [],
  canEdit: true,
  current: "c-1",
} as unknown as GroupSetup;

function shell(ui: React.ReactNode) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { mutations: { retry: false }, queries: { retry: false } } })}>
      <CompanyContext.Provider value={{ companyId: "c-1" } as CompanyContextValue}>{ui}</CompanyContext.Provider>
    </QueryClientProvider>,
  );
  return screen.getByRole("dialog");
}

type Form = {
  name: string;
  /** Renders the form and fills its other required fields; returns the code field. */
  open: () => Promise<{ dialog: HTMLElement; code: HTMLInputElement }>;
  message: string;
  good: string;
  other: string;
  /** Where the code is in the request body that the form sends. */
  sent: (body: Record<string, unknown>) => unknown;
  field: string;
};

const forms: Form[] = [
  {
    name: "Company",
    open: async () => {
      const dialog = shell(<CompanyDialog d={setup} onClose={vi.fn()} />);
      await userEvent.type(within(dialog).getByLabelText("Short name"), "Synthetic");
      await userEvent.type(within(dialog).getByLabelText("Legal name"), "Synthetic Private Limited");
      return { dialog, code: within(dialog).getByLabelText("Code") as HTMLInputElement };
    },
    message: CODE_FOUR,
    good: "0012",
    other: "0013",
    sent: (b) => b.code,
    field: "code",
  },
  {
    name: "Head office of a new company",
    open: async () => {
      const dialog = shell(<CompanyDialog d={setup} onClose={vi.fn()} />);
      await userEvent.type(within(dialog).getByLabelText("Code"), "CO01");
      await userEvent.type(within(dialog).getByLabelText("Short name"), "Synthetic");
      await userEvent.type(within(dialog).getByLabelText("Legal name"), "Synthetic Private Limited");
      await userEvent.selectOptions(within(dialog).getByLabelText("Head office"), "new");
      return { dialog, code: within(dialog).getByLabelText("Head office code") as HTMLInputElement };
    },
    message: CODE_FOUR,
    good: "0001",
    other: "0002",
    sent: (b) => (b.headOffice as { code: string }).code,
    field: "headOffice.code",
  },
  {
    name: "Location",
    open: async () => {
      const dialog = shell(<GroupBranchDialog d={setup} location={null} onClose={vi.fn()} />);
      await userEvent.type(within(dialog).getByLabelText("Name"), "Synthetic location");
      return { dialog, code: within(dialog).getByLabelText("Code") as HTMLInputElement };
    },
    message: CODE_FOUR,
    good: "0007",
    other: "0008",
    sent: (b) => b.code,
    field: "code",
  },
  {
    name: "Branch",
    open: async () => {
      const dialog = shell(<BranchDialog branch={null} types={[]} onClose={vi.fn()} />);
      await userEvent.type(within(dialog).getByLabelText("Name"), "Synthetic branch");
      return { dialog, code: within(dialog).getByLabelText("Code") as HTMLInputElement };
    },
    message: CODE_FOUR,
    good: "0042",
    other: "0043",
    sent: (b) => b.code,
    field: "code",
  },
  {
    name: "Business category",
    open: async () => {
      const dialog = shell(<NodeForm d={setup} edit={{ level: "category" }} onClose={vi.fn()} />);
      await userEvent.type(within(dialog).getByLabelText("Name"), "Synthetic category");
      return { dialog, code: within(dialog).getByLabelText("Code") as HTMLInputElement };
    },
    message: CODE_NODE,
    good: "Fuel_01",
    other: "Fuel_02",
    sent: (b) => b.code,
    field: "code",
  },
  {
    name: "Type of business",
    open: async () => {
      const dialog = shell(<NodeForm d={setup} edit={{ level: "type" }} onClose={vi.fn()} />);
      await userEvent.selectOptions(within(dialog).getByLabelText("Sub-category"), "sub-1");
      await userEvent.type(within(dialog).getByLabelText("Name"), "Synthetic type");
      return { dialog, code: within(dialog).getByLabelText("Code") as HTMLInputElement };
    },
    message: CODE_NODE,
    good: "Pump_01",
    other: "Pump_02",
    sent: (b) => b.code,
    field: "code",
  },
];

/**
 * Submits the way Enter in the code field does. The dialogs' buttons sit outside the form (form=…),
 * which jsdom does not treat as the default button, so the implicit submission is made directly.
 */
async function enter(code: HTMLInputElement) {
  await userEvent.click(code);
  await act(async () => code.form!.requestSubmit());
}

/** The request that made the record (the first call; a node's module call comes after it). */
const created = () => h.call.mock.calls[0][2] as Record<string, unknown>;

beforeEach(() => {
  h.call.mockReset();
  h.refresh.mockReset();
  h.api.mockReset();
  h.api.mockResolvedValue({ available: true });
});

describe.each(forms)("$name code", (f) => {
  // ß upper-cases to SS in JavaScript and Go, so these would pass if checked after upper casing.
  const bad = f.message === CODE_NODE ? "Straße1" : "aß1";

  it("keeps a non-ASCII value as typed, refuses it on blur and on Enter, and sends nothing", async () => {
    const { dialog, code } = await f.open();
    await userEvent.clear(code);
    await userEvent.type(code, bad);
    expect(code.value).toBe(bad); // never replaced
    await userEvent.tab();
    expect(within(dialog).getByText(f.message, { selector: "[role=alert]" })).toBeTruthy();
    await enter(code);
    expect(h.call).not.toHaveBeenCalled();
    // A value that cannot be a code is never asked about, in any form.
    const asked = h.api.mock.calls.map((c) => String(c[0]));
    for (const v of [bad, bad.toUpperCase()]) expect(asked.some((a) => a.includes(`code=${encodeURIComponent(v)}`))).toBe(false);
  });

  it("refuses a pasted value of the wrong length on submit, without cutting it", async () => {
    const { dialog, code } = await f.open();
    await userEvent.clear(code);
    await userEvent.click(code);
    await userEvent.paste(f.message === CODE_NODE ? "Abcd" : "ABCDE");
    await enter(code);
    expect(code.value).toBe(f.message === CODE_NODE ? "Abcd" : "ABCDE");
    expect(within(dialog).getByText(f.message, { selector: "[role=alert]" })).toBeTruthy();
    expect(h.call).not.toHaveBeenCalled();
  });

  it("drops a stale server refusal once the code is corrected, and Enter sends the new code with its leading zeros", async () => {
    h.call.mockRejectedValueOnce(new ApiError(422, "validation", "Check the highlighted fields.", { [f.field]: CODE_DUPLICATE }));
    h.call.mockResolvedValue({ id: "new-1" });
    const { dialog, code } = await f.open();
    await userEvent.clear(code);
    await userEvent.type(code, f.good);
    await enter(code);
    await waitFor(() => expect(within(dialog).getByText(CODE_DUPLICATE, { selector: "[role=alert]" })).toBeTruthy());
    expect(f.sent(created())).toBe(f.good);
    await userEvent.clear(code);
    await userEvent.type(code, f.other);
    expect(within(dialog).queryByText(CODE_DUPLICATE)).toBeNull(); // the old refusal was for the old value
    await enter(code);
    await waitFor(() => expect(h.call.mock.calls.length).toBeGreaterThanOrEqual(2));
    expect(f.sent(h.call.mock.calls[1][2] as Record<string, unknown>)).toBe(f.other);
  });
});

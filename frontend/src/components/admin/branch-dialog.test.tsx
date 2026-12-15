/**
 * ORG-01 correction round 1, item 1: the head office actions inside the real branch editor.
 * Cancel, X and Escape on Make head office or Convert to branch close only that dialog and keep
 * every field of the editor. With unsaved edits (name, ticked business), the actions wait until
 * the edits are saved or discarded; nothing is saved or discarded silently, and no stray request
 * is sent. Synthetic data only; the admin call is a test double that records each request.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { BranchRow, BranchType } from "@/lib/admin";
import { ApiError } from "@/lib/api";

const h = vi.hoisted(() => ({ call: vi.fn(), refresh: vi.fn() }));
vi.mock("@/lib/admin", async (orig) => ({ ...(await orig<typeof import("@/lib/admin")>()), useAdminCall: () => ({ call: h.call, refresh: h.refresh }) }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }));

const { BranchDialog } = await import("./organisation");

const types: BranchType[] = [
  { id: "t-fert", name: "Fertilizer Wholesale" },
  { id: "t-ret", name: "Fertilizer Retail" },
];
const row = (over: Partial<BranchRow>): BranchRow => ({
  id: "b-pat",
  code: "PAT",
  name: "Patna branch",
  kind: "branch",
  address: { line1: "Station Road", line2: "", city: "Patna", state: "Bihar", postalCode: "800001" },
  gstin: "",
  isActive: true,
  users: 0,
  sharedWith: [],
  types: [],
  ...over,
});

function open(branch: BranchRow, opts: { enforced?: boolean } = {}) {
  const onClose = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { mutations: { retry: false } } })}>
      <BranchDialog branch={branch} types={types} canDesignate businessRuleEnforced={opts.enforced} onClose={onClose} />
    </QueryClientProvider>,
  );
  const editor = screen.getByRole("dialog", { name: `Edit ${branch.name}` });
  return { onClose, editor };
}

async function editNameAndTick(editor: HTMLElement) {
  const name = within(editor).getByLabelText("Name");
  await userEvent.clear(name);
  await userEvent.type(name, "Patna main branch");
  await userEvent.click(within(editor).getByLabelText("Fertilizer Wholesale"));
}

function expectEdits(editor: HTMLElement) {
  expect((within(editor).getByLabelText("Name") as HTMLInputElement).value).toBe("Patna main branch");
  expect(within(editor).getByLabelText("Fertilizer Wholesale").getAttribute("data-state")).toBe("checked");
}

const nested = (name: RegExp) => screen.getByRole("dialog", { name });

beforeEach(() => {
  h.call.mockReset();
  h.refresh.mockReset();
});

describe.each([
  { action: "Make head office", branch: row({}), dialog: /Make Patna branch the head office/, confirm: "Make head office", kind: "head_office" },
  {
    action: "Convert to branch",
    branch: row({ kind: "head_office", name: "Patna branch" }),
    dialog: /Convert Patna branch into a branch/,
    confirm: "Convert to branch",
    kind: "branch",
  },
])("$action inside the branch editor", ({ action, branch, dialog, confirm, kind }) => {
  it("Cancel, X and Escape close only the nested dialog; nothing is sent", async () => {
    const { onClose, editor } = open(branch);
    for (const dismiss of ["Cancel", "Close", "Escape"]) {
      await userEvent.click(within(editor).getByRole("button", { name: action }));
      const d = nested(dialog);
      if (dismiss === "Escape") await userEvent.keyboard("{Escape}");
      else await userEvent.click(within(d).getByRole("button", { name: dismiss }));
      await waitFor(() => expect(screen.queryByRole("dialog", { name: dialog })).toBeNull());
      expect(screen.getByRole("dialog", { name: `Edit ${branch.name}` })).toBeTruthy();
    }
    expect(onClose).not.toHaveBeenCalled();
    expect(h.call).not.toHaveBeenCalled();
  });

  it("waits while there are unsaved edits, and never saves or drops them by itself", async () => {
    const { onClose, editor } = open(branch);
    await editNameAndTick(editor);
    const button = within(editor).getByRole("button", { name: action });
    expect(button).toHaveProperty("disabled", true);
    expect(within(editor).getByRole("status").textContent).toContain("Save or discard them before changing the head office");
    await userEvent.click(button);
    expect(screen.queryByRole("dialog", { name: dialog })).toBeNull();
    expectEdits(editor);
    expect(h.call).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("Discard changes restores the saved values and sends nothing", async () => {
    const { editor } = open(branch);
    await editNameAndTick(editor);
    await userEvent.click(within(editor).getByRole("button", { name: "Discard changes" }));
    expect((within(editor).getByLabelText("Name") as HTMLInputElement).value).toBe("Patna branch");
    expect(within(editor).getByLabelText("Fertilizer Wholesale").getAttribute("data-state")).toBe("unchecked");
    expect(within(editor).getByRole("button", { name: action })).toHaveProperty("disabled", false);
    expect(h.call).not.toHaveBeenCalled();
  });

  it("Save changes keeps the editor open with the saved business; a cancelled action keeps everything; confirming changes only the classification", async () => {
    h.call.mockResolvedValue({});
    const { onClose, editor } = open(branch);
    await editNameAndTick(editor);
    await userEvent.click(within(editor).getByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(h.call).toHaveBeenCalledTimes(1));
    expect(h.call.mock.calls[0][0]).toBe("branches/b-pat");
    expect(h.call.mock.calls[0][1]).toBe("PUT");
    expect(h.call.mock.calls[0][2]).toMatchObject({ name: "Patna main branch", typeIds: ["t-fert"], kind: branch.kind, confirmHeadOfficeRemoval: [] });
    expect(onClose).not.toHaveBeenCalled();
    expectEdits(editor);
    await waitFor(() => expect(within(editor).getByRole("button", { name: action })).toHaveProperty("disabled", false));
    // Round 2: the saved name is used from now on, in the heading and in the action's dialog.
    const after = new RegExp(dialog.source.replace("Patna branch", "Patna main branch"));
    expect(screen.getByRole("dialog", { name: "Edit Patna main branch" })).toBe(editor);

    await userEvent.click(within(editor).getByRole("button", { name: action }));
    await userEvent.click(within(nested(after)).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: after })).toBeNull());
    expectEdits(editor);
    expect(h.call).toHaveBeenCalledTimes(1);

    await userEvent.click(within(editor).getByRole("button", { name: action }));
    await userEvent.click(within(nested(after)).getByRole("button", { name: confirm }));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(h.call).toHaveBeenCalledTimes(2);
    expect(h.call.mock.calls[1][0]).toBe("branches/b-pat/classification");
    expect(h.call.mock.calls[1][2]).toMatchObject({ kind });
  });

  it("a failed action keeps the editor and lets the user retry", async () => {
    h.call.mockRejectedValueOnce(new ApiError(500, "internal", "Something went wrong.")).mockResolvedValueOnce({});
    const { onClose, editor } = open(branch);
    await userEvent.click(within(editor).getByRole("button", { name: action }));
    await userEvent.click(within(nested(dialog)).getByRole("button", { name: confirm }));
    await within(nested(dialog)).findByText("Something went wrong.");
    expect(onClose).not.toHaveBeenCalled();
    await userEvent.click(within(nested(dialog)).getByRole("button", { name: confirm }));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(h.call).toHaveBeenCalledTimes(2);
  });
});

describe("Make head office replacement inside the branch editor", () => {
  it("shows current and proposed, and confirming sends the replacement once, then closes the editor", async () => {
    h.call
      .mockRejectedValueOnce(
        new ApiError(409, "head_office_exists", "x", {
          currentId: "b-rnc",
          currentCode: "RNC",
          currentName: "Ranchi office",
          proposedId: "b-pat",
          proposedCode: "PAT",
          proposedName: "Patna branch",
        }),
      )
      .mockResolvedValueOnce({});
    const { onClose, editor } = open(row({}));
    await userEvent.click(within(editor).getByRole("button", { name: "Make head office" }));
    await userEvent.click(within(nested(/Make Patna branch the head office/)).getByRole("button", { name: "Make head office" }));
    const d = await screen.findByRole("dialog", { name: "Replace the head office?" });
    expect(within(d).getByText("Ranchi office (RNC)")).toBeTruthy();
    await userEvent.click(within(d).getByRole("button", { name: "Replace head office" }));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(h.call).toHaveBeenLastCalledWith("branches/b-pat/classification", "PUT", { kind: "head_office", replaceHeadOfficeId: "b-rnc", reason: "" });
  });
});

describe("business help text", () => {
  it("says entries need a ticked business when the rule is on, and that a head office is not needed", () => {
    const { editor } = open(row({}), { enforced: true });
    expect(within(editor).getByText(/The business rule is on/)).toBeTruthy();
    expect(within(editor).getByText(/A head office is not needed for this/)).toBeTruthy();
    expect(within(editor).queryByText(/label only/)).toBeNull();
  });
  it("says the ticks do not limit entries yet when the rule is off", () => {
    const { editor } = open(row({}));
    expect(within(editor).getByText(/The business rule is off, so these ticks do not limit entries yet/)).toBeTruthy();
  });
});

describe("closing the head office in the branch editor", () => {
  it("names the exact branch, sends back only that confirmation, and shows a revised list instead of saving a stale one", async () => {
    const pat = { companyId: "c-1", branchId: "b-pat", change: "close", company: "SPJ Trading", code: "PAT", name: "Patna branch" };
    h.call
      .mockRejectedValueOnce(new ApiError(409, "head_office_confirm", "Confirm", undefined, { removals: [pat], stale: false }))
      .mockRejectedValueOnce(new ApiError(409, "head_office_confirm", "Changed", undefined, { removals: [], stale: true }))
      .mockResolvedValueOnce({});
    const { onClose, editor } = open(row({ kind: "head_office" }));
    await userEvent.click(within(editor).getByLabelText("Open"));
    await userEvent.click(within(editor).getByRole("button", { name: "Save" }));
    const ask = await screen.findByRole("dialog", { name: "Remove the head office designation?" });
    expect(within(ask).getByText(/Patna branch \(PAT\) is the head office of SPJ Trading\. Closing it removes the designation\./)).toBeTruthy();
    await userEvent.click(within(ask).getByRole("button", { name: "Remove designation" }));
    await waitFor(() => expect(h.call).toHaveBeenCalledTimes(2));
    expect(h.call.mock.calls[0][2]).toMatchObject({ isActive: false, confirmHeadOfficeRemoval: [] });
    expect(h.call.mock.calls[1][2]).toMatchObject({ isActive: false, confirmHeadOfficeRemoval: [{ companyId: "c-1", branchId: "b-pat", change: "close" }] });
    // Another administrator changed the head office meanwhile: the editor stays open and says so.
    const changed = await screen.findByRole("dialog", { name: "The head offices changed" });
    expect(onClose).not.toHaveBeenCalled();
    await userEvent.click(within(changed).getByRole("button", { name: "Save again" }));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(h.call.mock.calls[2][2]).toMatchObject({ isActive: false, confirmHeadOfficeRemoval: [] });
  });
});

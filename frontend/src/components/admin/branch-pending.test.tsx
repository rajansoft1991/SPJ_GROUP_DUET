/**
 * ORG-01 correction round 2: a save that is still on its way never stands for edits made after it.
 * Each test holds the admin response in a promise that stays unresolved until the test releases it,
 * as a slow server would. The real BranchDialog is rendered; the admin call is a test double that
 * records every request. Synthetic data only (Palamu, Fertilizer).
 */
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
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
  { id: "t-fert", name: "Fertilizer" },
  { id: "t-cem", name: "Cement" },
];
const palamu = (over: Partial<BranchRow> = {}): BranchRow => ({
  id: "b-pal",
  code: "PLM",
  name: "Palamu",
  kind: "branch",
  address: { line1: "Main Road", line2: "", city: "Daltonganj", state: "Jharkhand", postalCode: "822101" },
  gstin: "",
  isActive: true,
  users: 0,
  sharedWith: [],
  types: [],
  ...over,
});

/** A response that arrives only when the test says so. */
function held<T = unknown>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function open(branch: BranchRow) {
  const onClose = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { mutations: { retry: false } } })}>
      <BranchDialog branch={branch} types={types} canDesignate businessRuleEnforced onClose={onClose} />
    </QueryClientProvider>,
  );
  return { onClose, editor: screen.getByRole("dialog", { name: `Edit ${branch.name}` }) };
}

const nameBox = (editor: HTMLElement) => within(editor).getByLabelText("Name") as HTMLInputElement;
const fert = (editor: HTMLElement) => within(editor).getByLabelText("Fertilizer");
async function rename(editor: HTMLElement, to: string) {
  await userEvent.clear(nameBox(editor));
  await userEvent.type(nameBox(editor), to);
}
const puts = () => h.call.mock.calls.filter((c) => c[1] === "PUT" && !String(c[0]).endsWith("/classification"));
const classifications = () => h.call.mock.calls.filter((c) => String(c[0]).endsWith("/classification"));

beforeEach(() => {
  h.call.mockReset();
  h.refresh.mockReset();
});

const actions = [
  { action: "Make head office", branch: palamu(), title: (n: string) => `Make ${n} the head office?`, confirm: "Make head office", kind: "head_office" },
  { action: "Convert to branch", branch: palamu({ kind: "head_office" }), title: (n: string) => `Convert ${n} into a branch?`, confirm: "Convert to branch", kind: "branch" },
];

describe.each(actions)("$action: inline Save changes while the response is held", ({ action, branch, title, confirm, kind }) => {
  it("sends exactly what was typed, keeps the form locked until the answer, and marks only that as saved", async () => {
    const first = held();
    h.call.mockReturnValueOnce(first.promise);
    const { onClose, editor } = open(branch);
    await rename(editor, "Palamu 1");
    await userEvent.click(within(editor).getByRole("button", { name: "Save changes" }));

    // The captured request is the form as it was when Save was pressed.
    expect(puts()).toHaveLength(1);
    expect(puts()[0][0]).toBe("branches/b-pal");
    expect(puts()[0][2]).toMatchObject({ name: "Palamu 1", typeIds: [], kind: branch.kind, confirmHeadOfficeRemoval: [] });

    // While it is held: Rajan's steps (rename to Palamu 2, tick Fertilizer) cannot slip in, and no
    // second write or classification can start, from a button or from the keyboard.
    await userEvent.type(nameBox(editor), " 2");
    await userEvent.click(fert(editor));
    expect(nameBox(editor).value).toBe("Palamu 1");
    expect(nameBox(editor).matches(":disabled")).toBe(true);
    expect(fert(editor).getAttribute("data-state")).toBe("unchecked");
    expect(within(editor).getByRole("button", { name: action })).toHaveProperty("disabled", true);
    await userEvent.click(within(editor).getByRole("button", { name: action }));
    expect(screen.queryByRole("dialog", { name: title("Palamu") })).toBeNull();
    fireEvent.submit(document.getElementById("branch-form")!);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(h.call).toHaveBeenCalledTimes(1);

    first.resolve({});
    await waitFor(() => expect(within(editor).getByRole("button", { name: action })).toHaveProperty("disabled", false));
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog", { name: "Edit Palamu 1" })).toBe(editor);
    expect(nameBox(editor).matches(":disabled")).toBe(false);

    // Now new edits are unsaved again, and the action waits for them.
    await rename(editor, "Palamu 2");
    await userEvent.click(fert(editor));
    expect(within(editor).getByRole("button", { name: action })).toHaveProperty("disabled", true);
    const second = held();
    h.call.mockReturnValueOnce(second.promise);
    await userEvent.click(within(editor).getByRole("button", { name: "Save changes" }));
    expect(puts()[1][2]).toMatchObject({ name: "Palamu 2", typeIds: ["t-fert"] });
    second.resolve({});
    await waitFor(() => expect(within(editor).getByRole("button", { name: action })).toHaveProperty("disabled", false));

    // The action's dialog names the branch as last saved, and sends only the classification.
    h.call.mockResolvedValueOnce({});
    await userEvent.click(within(editor).getByRole("button", { name: action }));
    const d = screen.getByRole("dialog", { name: title("Palamu 2") });
    await userEvent.click(within(d).getByRole("button", { name: confirm }));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(puts()).toHaveLength(2);
    expect(classifications()).toHaveLength(1);
    expect(classifications()[0][0]).toBe("branches/b-pal/classification");
    expect(classifications()[0][2]).toMatchObject({ kind });
    expect(h.call).toHaveBeenCalledTimes(3);
  });

  it("a held save that fails keeps every edit unsaved, then a retry sends the edits as they are now", async () => {
    const first = held();
    h.call.mockReturnValueOnce(first.promise);
    const { onClose, editor } = open(branch);
    await rename(editor, "Palamu 1");
    await userEvent.click(within(editor).getByRole("button", { name: "Save changes" }));
    expect(nameBox(editor).matches(":disabled")).toBe(true);
    first.reject(new ApiError(500, "internal", "The server could not save the location."));

    await waitFor(() => expect(nameBox(editor).matches(":disabled")).toBe(false));
    expect(screen.getByText("The server could not save the location.")).toBeTruthy();
    expect(nameBox(editor).value).toBe("Palamu 1");
    expect(within(editor).getByRole("button", { name: action })).toHaveProperty("disabled", true);
    expect(screen.getByRole("dialog", { name: "Edit Palamu" })).toBe(editor);

    await rename(editor, "Palamu 2");
    await userEvent.click(fert(editor));
    const retry = held();
    h.call.mockReturnValueOnce(retry.promise);
    await userEvent.click(within(editor).getByRole("button", { name: "Save changes" }));
    expect(puts()[1][2]).toMatchObject({ name: "Palamu 2", typeIds: ["t-fert"] });
    retry.resolve({});
    await waitFor(() => expect(within(editor).getByRole("button", { name: action })).toHaveProperty("disabled", false));
    expect(screen.getByRole("dialog", { name: "Edit Palamu 2" })).toBe(editor);
    expect(fert(editor).getAttribute("data-state")).toBe("checked");
    expect(h.call).toHaveBeenCalledTimes(2);
    expect(classifications()).toHaveLength(0);
    expect(onClose).not.toHaveBeenCalled();
  });
});

describe.each(actions)("$action: Rajan's reproduction steps", ({ action, branch, title, confirm }) => {
  it("whatever the editor shows when the action unlocks is exactly what the server accepted; nothing shown is lost on confirm", async () => {
    const first = held();
    h.call.mockReturnValueOnce(first.promise);
    const { onClose, editor } = open(branch);
    await rename(editor, "Palamu 1");
    await userEvent.click(within(editor).getByRole("button", { name: "Save changes" }));
    expect(puts()[0][2]).toMatchObject({ name: "Palamu 1", typeIds: [] });
    // While waiting: rename to Palamu 2 and tick Fertilizer (as reported in Chrome).
    await userEvent.type(nameBox(editor), "{Backspace}2");
    await userEvent.click(fert(editor));
    first.resolve({});
    await waitFor(() => expect(h.refresh).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 50));

    const shown = { name: nameBox(editor).value, typeIds: fert(editor).getAttribute("data-state") === "checked" ? ["t-fert"] : [] };
    const accepted = { name: puts().at(-1)![2].name, typeIds: puts().at(-1)![2].typeIds };
    if (!(within(editor).getByRole("button", { name: action }) as HTMLButtonElement).disabled) {
      // The action is open only when nothing shown is unsaved.
      expect(shown).toEqual(accepted);
      h.call.mockResolvedValueOnce({});
      await userEvent.click(within(editor).getByRole("button", { name: action }));
      await userEvent.click(within(screen.getByRole("dialog", { name: title(accepted.name) })).getByRole("button", { name: confirm }));
      await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    }
    expect(classifications().length + puts().length).toBe(h.call.mock.calls.length);
  });
});

describe("ordinary Save while the response is held", () => {
  it("sends the typed values once, ignores keyboard and button resubmits, and closes only after the answer", async () => {
    const first = held();
    h.call.mockReturnValueOnce(first.promise);
    const { onClose, editor } = open(palamu());
    await rename(editor, "Palamu 1");
    await userEvent.click(fert(editor));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(puts()[0][2]).toMatchObject({ name: "Palamu 1", typeIds: ["t-fert"], isActive: true });

    await userEvent.type(nameBox(editor), " 2");
    fireEvent.submit(document.getElementById("branch-form")!);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(nameBox(editor).value).toBe("Palamu 1");
    expect(h.call).toHaveBeenCalledTimes(1);
    expect(onClose).not.toHaveBeenCalled();

    first.resolve({});
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(h.call).toHaveBeenCalledTimes(1);
  });

  it("a held ordinary save that fails keeps the editor open with the edits, and a retry sends them once", async () => {
    const first = held();
    h.call.mockReturnValueOnce(first.promise);
    const { onClose, editor } = open(palamu());
    await rename(editor, "Palamu 1");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    first.reject(new ApiError(500, "internal", "The server could not save the location."));
    await waitFor(() => expect(nameBox(editor).matches(":disabled")).toBe(false));
    expect(onClose).not.toHaveBeenCalled();
    expect(nameBox(editor).value).toBe("Palamu 1");

    h.call.mockResolvedValueOnce({});
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(puts().map((c) => c[2].name)).toEqual(["Palamu 1", "Palamu 1"]);
  });
});

describe("details used by the editor after a save in place", () => {
  it("closing an ordinary branch in place takes Make head office away, as the server would refuse it", async () => {
    const first = held();
    h.call.mockReturnValueOnce(first.promise);
    const { editor } = open(palamu());
    await userEvent.click(within(editor).getByRole("switch", { name: "Open" }));
    await userEvent.click(within(editor).getByRole("button", { name: "Save changes" }));
    expect(puts()[0][2]).toMatchObject({ name: "Palamu", isActive: false, confirmHeadOfficeRemoval: [] });
    expect(within(editor).getByRole("button", { name: "Make head office" })).toHaveProperty("disabled", true);
    first.resolve({});
    await waitFor(() => expect(within(editor).queryByRole("button", { name: "Make head office" })).toBeNull());
    expect(within(editor).getByText("Open this location first to make it the head office.")).toBeTruthy();
    expect(h.call).toHaveBeenCalledTimes(1);
  });

  it("closing the head office in place, once confirmed, shows it as a closed ordinary branch and keeps the editor", async () => {
    h.call.mockRejectedValueOnce(
      new ApiError(409, "head_office_confirm", "Confirm.", undefined, {
        removals: [{ companyId: "c-1", branchId: "b-pal", change: "close", company: "SDFA", code: "PLM", name: "Palamu" }],
        stale: false,
      }),
    );
    const { onClose, editor } = open(palamu({ kind: "head_office" }));
    await rename(editor, "Palamu HQ");
    await userEvent.click(within(editor).getByRole("switch", { name: "Open" }));
    await userEvent.click(within(editor).getByRole("button", { name: "Save changes" }));
    const ask = await screen.findByRole("dialog", { name: "Remove the head office designation?" });
    const confirmed = held();
    h.call.mockReturnValueOnce(confirmed.promise);
    await userEvent.click(within(ask).getByRole("button", { name: "Remove designation" }));
    expect(puts()).toHaveLength(2);
    expect(puts()[1][2]).toMatchObject({ name: "Palamu HQ", kind: "head_office", isActive: false, confirmHeadOfficeRemoval: [{ companyId: "c-1", branchId: "b-pal", change: "close" }] });
    confirmed.resolve({});
    await waitFor(() => expect(screen.getByRole("dialog", { name: "Edit Palamu HQ" })).toBe(editor));
    expect(within(editor).queryByRole("button", { name: "Convert to branch" })).toBeNull();
    expect(within(editor).queryByRole("button", { name: "Make head office" })).toBeNull();
    expect(within(editor).getByText("Open this location first to make it the head office.")).toBeTruthy();
    expect((within(editor).getByLabelText("Kind") as HTMLSelectElement).value).toBe("branch");
    expect(onClose).not.toHaveBeenCalled();
    expect(h.call).toHaveBeenCalledTimes(2);
  });
});

/**
 * CODE-LOCK-01 at the code fields: on Edit the code is read only and says it is locked, and the
 * edit sends the stored code back unchanged; on Add a wrong code shows its field message on blur,
 * a taken code shows the duplicate message, and only the answer for the code now in the field is
 * used (a slow answer for an earlier value never shows). The server still decides on Add.
 * Synthetic data only; the API is a test double that records each request.
 */
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { BranchRow } from "@/lib/admin";
import { CompanyContext, type CompanyContextValue } from "@/components/shell/context";
import { CODE_DUPLICATE, CODE_FOUR, CODE_LOCKED } from "@/lib/codes";

const h = vi.hoisted(() => ({ call: vi.fn(), refresh: vi.fn(), api: vi.fn() }));
vi.mock("@/lib/admin", async (orig) => ({ ...(await orig<typeof import("@/lib/admin")>()), useAdminCall: () => ({ call: h.call, refresh: h.refresh }) }));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), api: h.api }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }));

const { BranchDialog } = await import("./organisation");

const row: BranchRow = {
  id: "b-pat",
  code: "pat",
  name: "Patna branch",
  kind: "branch",
  address: { line1: "Station Road", line2: "", city: "Patna", state: "Bihar", postalCode: "800001" },
  gstin: "",
  isActive: true,
  users: 0,
  sharedWith: [],
  types: [],
};

function open(branch: BranchRow | null) {
  const onClose = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { mutations: { retry: false }, queries: { retry: false } } })}>
      <CompanyContext.Provider value={{ companyId: "c-1" } as CompanyContextValue}>
        <BranchDialog branch={branch} types={[]} onClose={onClose} />
      </CompanyContext.Provider>
    </QueryClientProvider>,
  );
  return { onClose, dialog: screen.getByRole("dialog") };
}

beforeEach(() => {
  h.call.mockReset();
  h.refresh.mockReset();
  h.api.mockReset();
});

describe("Edit: the code is locked", () => {
  it("is read only, says it is locked, and the save sends the stored code unchanged", async () => {
    h.call.mockResolvedValue(undefined);
    const { dialog } = open(row);
    const code = within(dialog).getByLabelText("Code") as HTMLInputElement;
    expect(code.readOnly).toBe(true);
    expect(within(dialog).getByText(CODE_LOCKED)).toBeTruthy();
    await userEvent.type(code, "X");
    expect(code.value).toBe("pat");
    const name = within(dialog).getByLabelText("Name");
    await userEvent.clear(name);
    await userEvent.type(name, "Patna main");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(h.call).toHaveBeenCalledTimes(1));
    expect(h.call.mock.calls[0][2].code).toBe("pat");
    expect(h.api).not.toHaveBeenCalled(); // no availability check for a locked code
  });

  it("shows the server's locked message at the code field and keeps the form open", async () => {
    const { ApiError } = await import("@/lib/api");
    h.call.mockRejectedValue(new ApiError(422, "validation", "Check the highlighted fields.", { code: CODE_LOCKED }));
    const { dialog, onClose } = open(row);
    await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(within(dialog).getByRole("alert").textContent).toBe(CODE_LOCKED));
    expect(onClose).not.toHaveBeenCalled();
  });
});

describe("Add: the code is checked as it is typed", () => {
  it("shows the format message on blur, for typed and pasted values, without asking the server", async () => {
    const { dialog } = open(null);
    const code = within(dialog).getByLabelText("Code") as HTMLInputElement;
    expect(within(dialog).getByText(CODE_FOUR)).toBeTruthy(); // the hint
    await userEvent.type(code, "ab1");
    await userEvent.tab();
    expect(within(dialog).getByRole("alert").textContent).toBe(CODE_FOUR);
    await userEvent.clear(code);
    await userEvent.click(code);
    await userEvent.paste("ABCDEFGH");
    expect(code.value).toBe("ABCDEFGH"); // never cut
    await userEvent.tab();
    expect(within(dialog).getByRole("alert").textContent).toBe(CODE_FOUR);
    expect(h.api).not.toHaveBeenCalled();
  });

  it("shows the duplicate message for a taken code and ignores a slow answer for an earlier value", async () => {
    let releaseOld: (v: unknown) => void = () => {};
    h.api.mockImplementation((path: string) => {
      if (path.includes("code=AB12")) return new Promise((r) => (releaseOld = r));
      if (path.includes("code=CD34")) return Promise.resolve({ available: false, code: "CD34", message: CODE_DUPLICATE });
      return Promise.resolve({ available: true });
    });
    const { dialog } = open(null);
    const code = within(dialog).getByLabelText("Code") as HTMLInputElement;
    await userEvent.type(code, "ab12");
    await userEvent.tab(); // asks for AB12 at once; its answer is held
    await waitFor(() => expect(h.api).toHaveBeenCalledWith(expect.stringContaining("/c/c-1/admin/branches/code-available?code=AB12"), expect.anything()));
    await userEvent.clear(code);
    await userEvent.type(code, "cd34");
    await userEvent.tab();
    await waitFor(() => expect(within(dialog).getByRole("alert").textContent).toBe(CODE_DUPLICATE));
    await act(async () => releaseOld({ available: true, code: "AB12" }));
    expect(within(dialog).getByRole("alert").textContent).toBe(CODE_DUPLICATE);
    expect(code.value).toBe("cd34"); // kept as typed; shown upper case, checked and saved as CD34
  });
});

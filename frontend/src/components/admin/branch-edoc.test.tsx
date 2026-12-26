/**
 * DUET-FIX 13: a new branch code starting with 0 is still allowed, and the dialog says that the
 * GST portal will not take its numbers. The code rule is unchanged. Synthetic data only.
 */
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ call: vi.fn(), refresh: vi.fn() }));
vi.mock("@/lib/admin", async (orig) => ({
  ...(await orig<typeof import("@/lib/admin")>()),
  useAdminCall: () => ({ call: h.call, refresh: h.refresh }),
}));
vi.mock("@/lib/api", async (orig) => ({
  ...(await orig<typeof import("@/lib/api")>()),
  api: vi.fn().mockResolvedValue({ available: true }),
}));
vi.mock("sonner", () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
}));

const { BranchDialog, EDOC_ZERO_NOTE } = await import("./organisation");

describe("branch code starting with 0", () => {
  it("warns about e-documents and blocks nothing", async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BranchDialog branch={null} types={[]} canDesignate onClose={vi.fn()} />
      </QueryClientProvider>,
    );
    const dialog = screen.getByRole("dialog");
    const code = within(dialog).getByLabelText(/Code/);
    await userEvent.type(code, "PAT1");
    expect(within(dialog).queryByText(EDOC_ZERO_NOTE)).toBeNull();
    await userEvent.clear(code);
    await userEvent.type(code, "0PAT");
    expect(within(dialog).getByText(EDOC_ZERO_NOTE)).toBeTruthy();
    expect((code as HTMLInputElement).getAttribute("aria-invalid")).not.toBe(
      "true",
    );
  });
});

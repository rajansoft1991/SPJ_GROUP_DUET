/**
 * ORG-01: the head office dialogs. Converting asks with the owner's exact sentence and sends only
 * kind "branch"; making a head office while another is open shows both and resends with the
 * confirmed replacement; closing or unmapping a head office asks before the save is repeated.
 * Synthetic data only; the admin call is a test double that records each request.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/api";

const h = vi.hoisted(() => ({ call: vi.fn(), refresh: vi.fn() }));
vi.mock("@/lib/admin", () => ({ useAdminCall: () => ({ call: h.call, refresh: h.refresh }), useAdmin: vi.fn() }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const { CONVERT_TO_BRANCH, ConvertToBranchDialog, HEAD_OFFICE_OPTIONAL, HeadRemovalConfirm, MakeHeadOfficeDialog, needsHeadConfirm } = await import(
  "./head-office"
);

const branch = { id: "b-2", code: "PAT", name: "Patna branch" };
const wrap = (ui: ReactNode) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { mutations: { retry: false } } })}>{ui}</QueryClientProvider>);

beforeEach(() => {
  h.call.mockReset();
  h.refresh.mockReset();
});

describe("head office texts", () => {
  it("uses the owner's exact sentences", () => {
    expect(HEAD_OFFICE_OPTIONAL).toBe("Head Office is optional. You can operate through branches and assign a Head Office whenever required.");
    expect(CONVERT_TO_BRANCH).toBe(
      "Are you sure you want to convert this Head Office into a Branch? The company will continue without a Head Office. All existing records will be preserved.",
    );
  });
});

describe("ConvertToBranchDialog", () => {
  it("asks with the exact sentence and converts only that branch", async () => {
    h.call.mockResolvedValue({});
    const onClose = vi.fn();
    wrap(<ConvertToBranchDialog branch={branch} base="branches" onClose={onClose} />);
    expect(screen.getByText(CONVERT_TO_BRANCH)).toBeTruthy();
    expect(screen.getByText("No other branch becomes the head office.")).toBeTruthy();
    await userEvent.type(screen.getByLabelText(/Reason/), "Not a real head office");
    await userEvent.click(screen.getByRole("button", { name: "Convert to branch" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(h.call).toHaveBeenCalledTimes(1);
    expect(h.call).toHaveBeenCalledWith("branches/b-2/classification", "PUT", { kind: "branch", reason: "Not a real head office" });
  });

  it("sends nothing when cancelled", async () => {
    const onClose = vi.fn();
    wrap(<ConvertToBranchDialog branch={branch} base="branches" onClose={onClose} />);
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onClose).toHaveBeenCalled();
    expect(h.call).not.toHaveBeenCalled();
  });
});

describe("MakeHeadOfficeDialog", () => {
  it("makes a head office when the company has none", async () => {
    h.call.mockResolvedValue({});
    const onClose = vi.fn();
    wrap(<MakeHeadOfficeDialog branch={branch} base="branches" onClose={onClose} />);
    await userEvent.click(screen.getByRole("button", { name: "Make head office" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(h.call).toHaveBeenCalledWith("branches/b-2/classification", "PUT", { kind: "head_office", replaceHeadOfficeId: null, reason: "" });
  });

  it("shows the current and proposed head office, then moves it only after confirming", async () => {
    h.call
      .mockRejectedValueOnce(
        new ApiError(409, "head_office_exists", "Ranchi office (RNC) is the head office now.", {
          currentId: "b-1",
          currentCode: "RNC",
          currentName: "Ranchi office",
          proposedId: "b-2",
          proposedCode: "PAT",
          proposedName: "Patna branch",
        }),
      )
      .mockResolvedValueOnce({});
    const onClose = vi.fn();
    wrap(<MakeHeadOfficeDialog branch={branch} base="branches" onClose={onClose} />);
    await userEvent.click(screen.getByRole("button", { name: "Make head office" }));
    await screen.findByText("Head office now");
    expect(screen.getByText("Ranchi office (RNC)")).toBeTruthy();
    expect(screen.getByText("Patna branch (PAT)")).toBeTruthy();
    expect(onClose).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Replace head office" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(h.call).toHaveBeenCalledTimes(2);
    expect(h.call).toHaveBeenLastCalledWith("branches/b-2/classification", "PUT", { kind: "head_office", replaceHeadOfficeId: "b-1", reason: "" });
  });
});

describe("HeadRemovalConfirm", () => {
  const confirm = new ApiError(409, "head_office_confirm", "Confirm", { headOffices: "Ranchi office (RNC) is the head office" });

  it("appears only for the server's confirmation request", () => {
    expect(needsHeadConfirm(confirm)).toBe(true);
    expect(needsHeadConfirm(new ApiError(409, "conflict", "x"))).toBe(false);
    expect(needsHeadConfirm(new Error("x"))).toBe(false);
    const { container } = wrap(<HeadRemovalConfirm error={new ApiError(422, "validation", "x")} onConfirm={vi.fn()} onCancel={vi.fn()} />);
    expect(container.textContent).toBe("");
  });

  it("names the head office and repeats the save only on confirm", async () => {
    const onConfirm = vi.fn();
    wrap(<HeadRemovalConfirm error={confirm} onConfirm={onConfirm} onCancel={vi.fn()} />);
    expect(screen.getByText("Ranchi office (RNC) is the head office.")).toBeTruthy();
    expect(screen.getByText(/no other branch becomes one, and all records are kept/)).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Remove designation" }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });
});

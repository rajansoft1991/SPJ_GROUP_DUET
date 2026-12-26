/**
 * DUET-FIX 10: the G7 locations to review are listed read-only: each case with its location and
 * company, a split with each company's own copy, and no button that changes anything.
 * Synthetic data only; useAdmin is a test double.
 */
import { render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ data: undefined as unknown }));
vi.mock("@/lib/admin", () => ({
  useAdmin: () => ({ data: h.data, isError: false, isLoading: false }),
}));

const { G7LocationReview } = await import("./g7-review");

describe("G7LocationReview", () => {
  it("lists each case read-only, with a split's separate company copies", () => {
    h.data = {
      convertedAt: "2026-12-25T07:00:00Z",
      entries: [
        {
          kind: "shared_split",
          detail: "split into two copies",
          locationId: "l1",
          code: "RNC1",
          name: "Ranchi",
          company: "",
          retired: true,
          deleted: false,
          copies: [
            {
              locationId: "a",
              company: "Company A",
              code: "RNC1",
              name: "Ranchi",
            },
            {
              locationId: "b",
              company: "Company B",
              code: "RNC1",
              name: "Ranchi",
            },
          ],
        },
        {
          kind: "drift",
          detail: "branch DRF1 (Dhanbad Depot) of Company A differs",
          locationId: "l2",
          code: "DRF1",
          name: "Dhanbad",
          company: "Company A",
          retired: false,
          deleted: false,
          copies: [],
        },
        {
          kind: "unlinked",
          detail: "no branch uses this location",
          locationId: "l3",
          code: "SPR1",
          name: "Spare yard",
          company: "",
          retired: false,
          deleted: false,
          copies: [],
        },
      ],
    };
    render(<G7LocationReview />);
    const table = screen.getByRole("table", { name: "Locations to review" });
    expect(within(table).getByText("Split between companies")).toBeTruthy();
    expect(within(table).getByText("Company A: RNC1 Ranchi")).toBeTruthy();
    expect(within(table).getByText("Company B: RNC1 Ranchi")).toBeTruthy();
    expect(within(table).getByText("Kept as history")).toBeTruthy();
    expect(
      within(table).getByText("Branch differs from its location"),
    ).toBeTruthy();
    expect(within(table).getByText("Unassigned")).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("says when nothing needs review", () => {
    h.data = { convertedAt: "2026-12-25T07:00:00Z", entries: [] };
    render(<G7LocationReview />);
    expect(screen.getByText("Nothing to review")).toBeTruthy();
  });
});

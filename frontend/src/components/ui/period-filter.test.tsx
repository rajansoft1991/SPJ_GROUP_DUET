/**
 * COMMON-05 period filter on voucher lists: shows the default range, writes only the preset's
 * name to the address, keeps future quarters closed and resets between financial year and quarter.
 */
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { resolvePeriod } from "@/lib/period";
import { PeriodFilter } from "./period-filter";

describe("PeriodFilter", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-22T06:00:00Z"));
  });
  afterEach(() => vi.useRealTimers());

  it("shows the current quarter to today and writes a preset by name", async () => {
    const setParams = vi.fn();
    render(<PeriodFilter period={resolvePeriod({}, 4)} fyStart={4} setParams={setParams} />);
    expect(screen.getByTestId("period-range").textContent).toBe("01-10-2026 to 22-12-2026");
    await userEvent.selectOptions(screen.getByLabelText("Period"), "all");
    expect(setParams).toHaveBeenLastCalledWith({ period: "all", fy: "", from: "", to: "" });
    await userEvent.click(screen.getByRole("button", { name: "Reset dates to the current financial year" }));
    expect(setParams).toHaveBeenLastCalledWith({ period: "fy", fy: "", from: "", to: "" });
  });

  it("keeps a quarter that has not started closed, and offers the year for quarters", () => {
    render(<PeriodFilter period={resolvePeriod({ period: "q1" }, 4)} fyStart={4} setParams={vi.fn()} />);
    const q4 = screen.getByRole("option", { name: "4th Quarter" }) as HTMLOptionElement;
    expect(q4.disabled).toBe(true);
    expect((screen.getByLabelText("Financial year") as HTMLSelectElement).value).toBe("2026");
    expect(screen.getByRole("option", { name: "Current Financial Year 2026-27" })).toBeTruthy();
  });

  it("shows custom dates that cannot go past today", () => {
    render(<PeriodFilter period={resolvePeriod({ period: "custom", from: "2026-12-01", to: "2026-12-20" }, 4)} fyStart={4} setParams={vi.fn()} />);
    expect((screen.getByLabelText("to") as HTMLInputElement).max).toBe("2026-12-22");
  });
});

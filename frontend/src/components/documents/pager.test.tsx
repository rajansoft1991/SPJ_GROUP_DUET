/** Duet D2.6: the View List row sizes on the shared pager. */
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ALL_ROWS, Pager, ROW_SIZES } from "./shared";

describe("Pager row sizes", () => {
  it("offers 5 to 500, All and Custom, and All is apart from 500", async () => {
    const onPageSize = vi.fn();
    render(<Pager page={1} pageSize={25} total={1200} onPage={() => {}} onPageSize={onPageSize} />);
    const rows = screen.getByLabelText("Rows") as HTMLSelectElement;
    expect([...rows.options].map((o) => o.textContent)).toEqual([...ROW_SIZES.map(String), "All", "Custom"]);
    await userEvent.selectOptions(rows, "all");
    expect(onPageSize).toHaveBeenLastCalledWith("all");
    await userEvent.selectOptions(rows, "custom");
    const box = screen.getByLabelText("Custom rows");
    await userEvent.clear(box);
    await userEvent.type(box, "900");
    box.blur();
    expect(onPageSize).toHaveBeenLastCalledWith(500);
    expect(screen.getByText("1–25 of 1200")).toBeTruthy();
  });

  it("shows All as chosen when the server answers every row, and says when rows are left out", () => {
    render(<Pager page={1} pageSize={ALL_ROWS} total={12000} onPage={() => {}} onPageSize={() => {}} />);
    expect((screen.getByLabelText("Rows") as HTMLSelectElement).value).toBe("all");
    expect(screen.getByText(/All shows the first 10,000 rows/)).toBeTruthy();
  });

  it("shows no size choice where the list does not offer one", () => {
    render(<Pager page={1} pageSize={25} total={30} onPage={() => {}} />);
    expect(screen.queryByLabelText("Rows")).toBeNull();
  });
});

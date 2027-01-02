import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { Select } from "./controls";

describe("Select search", () => {
  it("finds a code with digits and a name with letters", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(
      <Select aria-label="Place of supply" defaultValue="" onChange={onChange}>
        <option value="">—</option>
        <option value="27">27 · Maharashtra</option>
        <option value="29">29 · Karnataka</option>
      </Select>,
    );

    await user.click(screen.getByLabelText("Place of supply"));
    const search = await screen.findByLabelText("Search");
    const list = screen.getByRole("listbox");

    await user.type(search, "27");
    expect(within(list).getByRole("option", { name: "27 · Maharashtra" })).toBeTruthy();
    expect(within(list).queryByRole("option", { name: "29 · Karnataka" })).toBeNull();

    await user.clear(search);
    await user.type(search, "maha");
    expect(within(list).getByRole("option", { name: "27 · Maharashtra" })).toBeTruthy();
    expect(within(list).queryByRole("option", { name: "29 · Karnataka" })).toBeNull();

    await user.click(within(list).getByRole("option", { name: "27 · Maharashtra" }));
    expect(onChange).toHaveBeenCalled();
    expect((screen.getByLabelText("Place of supply") as HTMLSelectElement).value).toBe("27");
  });
});

/**
 * DUET-FIX 14: turning a billing switch off asks for a reason and sends nothing without one.
 * Synthetic data only.
 */
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { BillingOffDialog } from "./billing-switch";

describe("BillingOffDialog", () => {
  it("needs a reason before billing is turned off", async () => {
    const onConfirm = vi.fn();
    render(
      <BillingOffDialog
        open
        title="Turn billing off at Patna?"
        effect="No bill can be made at this branch."
        onCancel={vi.fn()}
        onConfirm={onConfirm}
      />,
    );
    const button = screen.getByRole("button", { name: "Turn billing off" });
    expect((button as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(/Approved bills stay as they are/)).toBeTruthy();
    await userEvent.type(screen.getByLabelText("Reason"), "  Stock count  ");
    await userEvent.click(button);
    expect(onConfirm).toHaveBeenCalledWith("Stock count");
  });
});

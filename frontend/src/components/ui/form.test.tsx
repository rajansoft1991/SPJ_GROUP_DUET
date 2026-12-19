import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { PasswordInput } from "./form";

it("supports keyboard reveal and conceal without losing input or submitting the form", async () => {
  const user = userEvent.setup();
  const submit = vi.fn((event: React.FormEvent) => event.preventDefault());
  render(
    <form onSubmit={submit}>
      <label htmlFor="secret">Password</label>
      <PasswordInput id="secret" />
      <button type="submit">Continue</button>
    </form>,
  );

  const input = screen.getByLabelText("Password") as HTMLInputElement;
  const toggle = screen.getByRole("button", { name: "Show password" });
  await user.tab();
  expect(document.activeElement).toBe(input);
  await user.keyboard("synthetic");
  await user.tab();
  expect(document.activeElement).toBe(toggle);
  await user.keyboard("{Enter}");
  expect(input.type).toBe("text");
  expect(screen.getByRole("button", { name: "Hide password" })).toBe(toggle);
  expect(document.activeElement).toBe(toggle);
  await user.keyboard(" ");
  expect(input.type).toBe("password");
  expect(input.value).toBe("synthetic");
  expect(submit).not.toHaveBeenCalled();
  await user.tab();
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Continue" }));
  await user.tab({ shift: true });
  expect(document.activeElement).toBe(toggle);
});

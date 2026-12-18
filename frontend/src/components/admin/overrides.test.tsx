import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { expect, it, vi } from "vitest";
import type { UserDetail } from "@/lib/admin";
import { OverridesCard } from "./user-detail";

const call = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));
vi.mock("@/lib/admin", async (original) => ({
  ...(await original<typeof import("@/lib/admin")>()),
  useAdmin: () => ({ data: { modules: [{ code: "sales", name: "Sales", enabled: true, resources: [
    { code: "sales.invoice", name: "Invoices", supported: ["READ", "PRINT"] }
  ] }] } }),
  useAdminCall: () => ({ call, refresh: vi.fn() }),
}));

function show(denyOnly: boolean) {
  const d = { denyOnly, user: { id: "user" }, overrides: [
    { resource: "sales.invoice", resourceName: "Invoices", action: "PRINT", effect: "allow", reason: "original", expiresOn: null },
  ] } as UserDetail;
  render(<QueryClientProvider client={new QueryClient()}><OverridesCard editable d={d} /></QueryClientProvider>);
}

it("sends only editable denies and keeps legacy allows read-only", async () => {
  show(true);
  expect(screen.getByText("Inactive legacy Allow")).toBeTruthy();
  expect(screen.queryByLabelText("Remove this exception")).toBeNull();
  fireEvent.click(screen.getByText("Add exception"));
  fireEvent.change(screen.getByLabelText("Screen"), { target: { value: "sales.invoice" } });
  fireEvent.change(screen.getByLabelText("Action"), { target: { value: "READ" } });
  expect((screen.getByLabelText("Effect") as HTMLSelectElement).value).toBe("deny");
  expect(screen.queryByRole("option", {name:"Allow"})).toBeNull();
  fireEvent.change(screen.getByLabelText("Reason"), { target: { value: "restricted" } });
  fireEvent.click(screen.getByText("Save exceptions"));
  await waitFor(() => expect(call).toHaveBeenCalledWith("users/user/overrides", "PUT", {
    overrides: [{ resource: "sales.invoice", action: "READ", effect: "deny", reason: "restricted", expiresOn: undefined }],
  }));
});

it("retains the editable Allow in compatibility mode", () => {
  show(false);
  expect((screen.getByLabelText("Effect") as HTMLSelectElement).value).toBe("allow");
});

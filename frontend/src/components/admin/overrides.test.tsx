import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { expect, it, vi } from "vitest";
import { ApprovalLimits } from "./roles";
import type { RoleRow, UserDetail } from "@/lib/admin";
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

it.each([true, false])("only sends denies and protects legacy Allows with denyOnly=%s", async (denyOnly) => {
  show(denyOnly);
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

it("lets a limited editor set a ceiling before granting approval", async () => {
  call.mockClear();
  render(<QueryClientProvider client={new QueryClient()}><ApprovalLimits role={{ id: "limited", canEdit: true, name: "Test" } as RoleRow} limits={[
    { resource:"sales.invoice", label:"invoices", canApprove:false, canSet:true, editorMax:"1000.00", maxAmount:null },
    { resource:"finance.payment", label:"payments", canApprove:true, canSet:false, editorMax:null, maxAmount:"700.00" }
  ]}/></QueryClientProvider>);
  expect(screen.getByText(/Your maximum is .*1000.00/)).toBeTruthy();
  expect((screen.getByLabelText("Approval limit for payments") as HTMLInputElement).disabled).toBe(true);
  fireEvent.change(screen.getByLabelText("Approval limit for invoices"),{target:{value:"900"}});
  fireEvent.click(screen.getByText("Save limits"));
  await waitFor(()=>expect(call).toHaveBeenCalledWith("roles/limited/limits","PUT",{limits:{"sales.invoice":"900","finance.payment":"700"}}));
});

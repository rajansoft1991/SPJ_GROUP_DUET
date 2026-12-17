/**
 * CR1-2 (CODE-LOCK-01) UI side of the Edit rule for Account, Employee, Leave type and BOM:
 * on Edit the code field cannot be changed, shows the lock hint, and Save sends the stored code
 * exactly as stored (any length, any case), which the API accepts as unchanged.
 * The API side (omitted or same accepted; null, blank or another code refused) is in
 * backend/cmd/api/codelock_db_test.go "masters keep their code on Edit".
 *
 * Synthetic data only; each module's API call is a test double that records the request.
 */
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { CompanyContext, type CompanyContextValue } from "@/components/shell/context";
import { CODE_LOCKED } from "@/lib/codes";
import type { Account } from "@/lib/finance";
import type { Employee, LeaveType } from "@/lib/hr";
import type { BomResponse } from "@/lib/manufacturing";

const h = vi.hoisted(() => ({ call: vi.fn(), refresh: vi.fn() }));
vi.mock("@/lib/finance", async (orig) => ({ ...(await orig<typeof import("@/lib/finance")>()), useFinanceCall: () => ({ call: h.call, refresh: h.refresh }) }));
vi.mock("@/lib/hr", async (orig) => ({ ...(await orig<typeof import("@/lib/hr")>()), usePeopleCall: () => ({ call: h.call, refresh: h.refresh }) }));
vi.mock("@/lib/manufacturing", async (orig) => ({ ...(await orig<typeof import("@/lib/manufacturing")>()), useMfgCall: () => ({ call: h.call, refresh: h.refresh }) }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }));

const { AccountDialog } = await import("@/components/finance/accounts");
const { EmployeeDialog } = await import("@/components/hr/employees");
const { LeaveTypeDialog } = await import("@/components/hr/leave");
const { BomDialog } = await import("@/components/manufacturing/boms");

function shell(ui: React.ReactNode) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { mutations: { retry: false }, queries: { retry: false } } })}>
      <CompanyContext.Provider value={{ companyId: "c-1", branchId: "b-1" } as CompanyContextValue}>{ui}</CompanyContext.Provider>
    </QueryClientProvider>,
  );
  return screen.getByRole("dialog");
}

const account = { id: "a-1", code: "old-7", name: "Synthetic legacy account", group: "INDIRECT_EXPENSES", description: "", active: true } as unknown as Account;
const employee = {
  id: "e-1", code: "E-0042", name: "Synthetic Person", branchId: "b-1", branch: "Synthetic branch", designation: "", department: "",
  phone: "", email: "", joiningDate: "2026-01-01", leavingDate: null, birthDate: null, age: null, active: true,
  pan: "", uan: "", esiNo: "", bankName: "", bankAccount: "", ifsc: "", salary: null,
} as Employee;
const leaveType: LeaveType = { id: "lt-1", code: "CL", name: "Synthetic casual leave", annualQuota: "12", paid: true, isActive: true };
const bom = {
  bom: { id: "bom-1", code: "FRAME-01", name: "Synthetic frame", item: { id: "i-1", code: "CLFG1", name: "Synthetic good" }, outputQty: "1", overhead: "0", notes: "", isActive: true, components: 0, orders: 0, createdBy: "", createdAt: "", updatedBy: null, updatedAt: null },
  lines: [],
  can: { create: true, edit: true, delete: false },
} as unknown as BomResponse;

type Case = { name: string; stored: string; open: () => HTMLElement; path: string };
const cases: Case[] = [
  { name: "Account", stored: "old-7", path: "accounts/a-1", open: () => shell(<AccountDialog account={account} groups={[{ code: "INDIRECT_EXPENSES", name: "Indirect expenses", nature: "expense" } as never]} onClose={vi.fn()} />) },
  { name: "Employee", stored: "E-0042", path: "employees/e-1", open: () => shell(<EmployeeDialog employee={employee} branches={[{ id: "b-1", code: "EB01", name: "Synthetic branch" } as never]} departments={[]} seeSalary={false} editSalary={false} onClose={vi.fn()} />) },
  { name: "Leave type", stored: "CL", path: "leave/types/lt-1", open: () => shell(<LeaveTypeDialog type={leaveType} onClose={vi.fn()} />) },
  { name: "Bill of materials", stored: "FRAME-01", path: "boms/bom-1", open: () => shell(<BomDialog data={bom} onClose={vi.fn()} />) },
];

beforeEach(() => {
  h.call.mockReset().mockResolvedValue({});
  h.refresh.mockReset();
});

describe.each(cases)("$name Edit keeps its code", (c) => {
  it("shows the code locked, ignores typing, and saves the stored code unchanged", async () => {
    const dialog = c.open();
    const code = within(dialog).getByLabelText("Code") as HTMLInputElement;
    expect(code.value).toBe(c.stored);
    expect(code.readOnly || code.disabled).toBe(true);
    expect(within(dialog).getByText(CODE_LOCKED)).toBeTruthy();

    await userEvent.type(code, "X9");
    expect(code.value).toBe(c.stored);

    code.form!.requestSubmit();
    await waitFor(() => expect(h.call).toHaveBeenCalled());
    const [path, method, body] = h.call.mock.calls[0] as [string, string, Record<string, unknown>];
    expect(path).toContain(c.path);
    expect(method).toBe("PUT");
    expect(body.code).toBe(c.stored);
  });
});

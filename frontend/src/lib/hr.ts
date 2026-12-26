"use client";

import { useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { api } from "./api";
import { useModuleQuery } from "./documents";
import { useCompany } from "@/components/shell/context";

export * from "./documents";

// HR (employees, attendance, leave) and payroll (runs, payslips, settings). Amounts are rupee
// strings with two decimals, days are strings with one decimal, as the server sends them.

export type BranchRef = { id: string; code: string; name: string };

// ---------- Employees ----------

export type Salary = {
  basic: string;
  hra: string;
  special: string;
  gross: string;
  pf: boolean;
  esi: boolean;
  pt: boolean;
  /** fixed monthly TDS, used when taxRegime is "fixed" */
  tds: string;
  taxRegime: TaxRegime;
  /** yearly deductions declared under the old regime: 80C, 80D, HRA exemption */
  oldRegimeDeductions: string;
  /** salary and TDS from a previous employer in the financial year of joining */
  prevEmployerSalary: string;
  prevEmployerTds: string;
};

export type Employee = {
  id: string;
  code: string;
  name: string;
  branchId: string;
  branch: string;
  designation: string;
  department: string;
  phone: string;
  email: string;
  joiningDate: string;
  leavingDate: string | null;
  birthDate: string | null;
  /** Whole years today, when the date of birth is known. */
  age: number | null;
  active: boolean;
  pan: string;
  uan: string;
  esiNo: string;
  bankName: string;
  bankAccount: string;
  ifsc: string;
  /** Null for users who may not see pay. */
  salary: Salary | null;
};

export type EmployeesResponse = {
  employees: Employee[];
  total: number;
  page: number;
  pageSize: number;
  departments: string[];
  branches: BranchRef[];
  createBranches: BranchRef[];
  editBranches: BranchRef[];
  can: {
    create: boolean;
    edit: boolean;
    download: boolean;
    seeSalary: boolean;
    editSalary: boolean;
  };
};

// ---------- Attendance ----------

export type AttendanceStatus =
  | "present"
  | "absent"
  | "half_day"
  | "leave"
  | "unpaid_leave"
  | "holiday"
  | "weekly_off";
export type StatusOption = { value: AttendanceStatus; label: string };

export const ATT_SHORT: Record<AttendanceStatus, string> = {
  present: "P",
  absent: "A",
  half_day: "½",
  leave: "L",
  unpaid_leave: "LOP",
  holiday: "H",
  weekly_off: "WO",
};

export type DayRow = {
  employeeId: string;
  code: string;
  name: string;
  designation: string;
  branchId: string;
  branch: string;
  /** Null: not marked, which counts as present. */
  status: AttendanceStatus | null;
  byLeave: boolean;
  locked: boolean;
  canMark: boolean;
};

export type DayResponse = {
  date: string;
  rows: DayRow[];
  statuses: StatusOption[];
  branches: BranchRef[];
  can: { mark: boolean };
};

export type MonthRow = {
  employeeId: string;
  code: string;
  name: string;
  branch: string;
  /** Per day: a status, "" not marked, "-" not employed then. */
  days: string[];
  counts: Record<string, number>;
  paidDays: string;
};

export type MonthResponse = {
  month: string;
  daysInMonth: number;
  rows: MonthRow[];
  statuses: StatusOption[];
  branches: BranchRef[];
};

// ---------- Leave ----------

export type LeaveType = {
  id: string;
  code: string;
  name: string;
  annualQuota: string;
  paid: boolean;
  isActive: boolean;
};

export type LeaveStatus = "pending" | "approved" | "rejected" | "cancelled";

export const LEAVE_STATUS_LABEL: Record<LeaveStatus, string> = {
  pending: "Pending",
  approved: "Approved",
  rejected: "Rejected",
  cancelled: "Cancelled",
};

export type LeaveRequest = {
  id: string;
  employeeId: string;
  employee: string;
  employeeCode: string;
  branchId: string;
  branch: string;
  typeCode: string;
  type: string;
  paid: boolean;
  fromDate: string;
  toDate: string;
  halfDay: boolean;
  days: string;
  reason: string;
  status: LeaveStatus;
  decisionNote: string;
  createdBy: string;
  createdAt: string;
  decidedBy: string | null;
  decidedAt: string | null;
  canDecide: boolean;
  canCancel: boolean;
};

export type LeaveResponse = {
  requests: LeaveRequest[];
  types: LeaveType[];
  year: number;
  branches: BranchRef[];
  can: { create: boolean; approve: boolean; edit: boolean };
};

export type Balance = {
  quota: string;
  taken: string;
  pending: string;
  left: string | null;
};
export type BalancesResponse = {
  year: number;
  types: LeaveType[];
  employees: {
    employeeId: string;
    code: string;
    name: string;
    branch: string;
    types: Record<string, Balance>;
  }[];
};

// ---------- Payroll ----------

export type Slab = { upTo: string | null; amount: string; february: string };

export type PTBasis = "monthly" | "yearly";
export type PTSchedule = "" | "monthly" | "once";

/** Professional tax of one state, by GST state code. Monthly slabs go by the month's earned gross;
 * yearly slabs by the yearly salary, taken in monthly parts or all in one month. */
export type PTRule = {
  state: string;
  stateName?: string;
  basis: PTBasis;
  schedule: PTSchedule;
  month: number;
  slabs: Slab[];
};

export type TaxRegime = "new" | "old" | "fixed";

export const TAX_REGIME_LABEL: Record<TaxRegime, string> = {
  new: "New regime",
  old: "Old regime",
  fixed: "Fixed monthly amount",
};

export type PayrollSettings = {
  pfEmployeePct: string;
  pfEmployerPct: string;
  pfWageCeiling: string;
  esiEmployeePct: string;
  esiEmployerPct: string;
  esiWageLimit: string;
  ptRules: PTRule[];
};

export type SettingsResponse = {
  settings: PayrollSettings;
  defaults: PayrollSettings;
  updatedAt: string | null;
  can: { edit: boolean };
};

export type RunStatus = "draft" | "approved" | "cancelled";

export type RunCan = {
  edit: boolean;
  delete: boolean;
  approve: boolean;
  cancel: boolean;
  download: boolean;
};

export type Run = {
  id: string;
  number: string | null;
  branchId: string;
  branch: string;
  /** "2026-11" */
  month: string;
  payDate: string;
  notes: string;
  status: RunStatus;
  employees: number;
  gross: string;
  deductions: string;
  net: string;
  employerCost: string;
  version: number;
  createdBy: string;
  createdAt: string;
  approvedBy: string | null;
  approvedAt: string | null;
  cancelledAt: string | null;
  cancelReason: string | null;
  entryId: string | null;
};

export type RunsResponse = {
  runs: (Run & { can: RunCan })[];
  branches: BranchRef[];
  createBranches: BranchRef[];
  can: { create: boolean; settings: boolean };
};

export type Payslip = {
  employeeId: string;
  employee: Record<string, string>;
  daysInMonth: number;
  employedDays: string;
  lopDays: string;
  paidDays: string;
  basic: string;
  hra: string;
  special: string;
  otherEarnings: string;
  gross: string;
  pfEmployee: string;
  esiEmployee: string;
  pt: string;
  tds: string;
  otherDeductions: string;
  totalDeductions: string;
  net: string;
  pfEmployer: string;
  esiEmployer: string;
  printCount: number;
  /** GST state code whose professional tax rule applied */
  ptState: string;
  ptStateName: string;
  /** How TDS was worked out under a regime; ptMissing when the state had no PT rule. */
  taxCalc: TaxCalc | null;
};

export type TaxCalc = {
  ptMissing?: boolean;
  regime?: "new" | "old";
  fy?: string;
  salary?: string;
  standardDeduction?: string;
  deductions?: string;
  taxable?: string;
  tax?: string;
  rebate?: string;
  surcharge?: string;
  cess?: string;
  annual?: string;
  paid?: string;
  monthsLeft?: number;
  monthly?: string;
};

export type RunResponse = {
  run: Run;
  payslips: Payslip[];
  can: RunCan;
  settings: PayrollSettings;
};

export type PayslipRow = {
  runId: string;
  runNumber: string | null;
  runStatus: RunStatus;
  month: string;
  branch: string;
  employeeId: string;
  code: string;
  name: string;
  paidDays: string;
  gross: string;
  totalDeductions: string;
  net: string;
};

export type PayslipsResponse = {
  payslips: PayslipRow[];
  branches: BranchRef[];
};

export type PayslipResponse = {
  run: Run;
  payslip: Payslip;
  company: { name: string; address: string; gstin: string };
  can: { print: boolean };
};

export const RUN_STATUS_LABEL: Record<RunStatus, string> = {
  draft: "Draft",
  approved: "Approved",
  cancelled: "Cancelled",
};

/** "2026-11" → "November 2026". */
export function monthLabel(month: string) {
  const [y, m] = month.split("-").map(Number);
  if (!y || !m) return month;
  return new Intl.DateTimeFormat("en-IN", {
    month: "long",
    year: "numeric",
  }).format(new Date(y, m - 1, 1));
}

/** The month before today, as "2026-11": the month usually paid. */
export function lastMonth() {
  const [y, m] = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" })
    .format(new Date())
    .split("-")
    .map(Number);
  const d = new Date(Date.UTC(y, m - 2, 1));
  return `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, "0")}`;
}

/** "13.0" → "13", "12.5" stays. */
export function formatDays(s: string | null | undefined) {
  if (s === null || s === undefined || s === "") return "—";
  return s.endsWith(".0") ? s.slice(0, -2) : s;
}

// ---------- Data hooks ----------

export function useHr<T>(
  path: string,
  opts: { enabled?: boolean; keepPrevious?: boolean } = {},
) {
  return useModuleQuery<T>("hr", path, opts);
}

export function usePayroll<T>(
  path: string,
  opts: { enabled?: boolean; keepPrevious?: boolean } = {},
) {
  return useModuleQuery<T>("payroll", path, opts);
}

/**
 * Calls an HR or payroll endpoint and, on success, refreshes both modules' queries: leave marks
 * attendance, and an approved payroll locks it.
 */
export function usePeopleCall(module: "hr" | "payroll") {
  const { companyId, branchId } = useCompany();
  const qc = useQueryClient();
  const call = useCallback(
    <T>(path: string, method: "POST" | "PUT" | "DELETE", body?: unknown) =>
      api<T>(`/c/${companyId}/${module}/${path}`, { method, body, branchId }),
    [companyId, branchId, module],
  );
  const refresh = useCallback(
    () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: ["hr", companyId] }),
        qc.invalidateQueries({ queryKey: ["payroll", companyId] }),
        qc.invalidateQueries({ queryKey: ["finance", companyId] }),
      ]),
    [qc, companyId],
  );
  return { call, refresh };
}

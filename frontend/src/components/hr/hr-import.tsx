"use client";

import { ImportButton, type ImportSpec } from "@/components/documents/import-dialog";
import { can } from "@/lib/permissions";
import { formatAmount } from "@/lib/hr";
import { useCompany } from "@/components/shell/context";
import { formatDate } from "./shared";

type ImportedEmployee = { row: number; code: string; name: string; branch: string; designation: string; joiningDate: string; gross: string; id?: string };

const employees: ImportSpec<ImportedEmployee> = {
  module: "hr",
  path: "employees/import",
  listKey: "employees",
  title: "Import employees",
  description:
    "One row per employee, checked as the employee form checks it. A code another employee already has is refused. A retry of the same import does not add the rows twice.",
  hint: "Name the branch by its code or name. A blank code gets the next EMP code. Dates as DD-MM-YYYY. Leave the pay columns blank to set pay later.",
  noun: ["employee", "employees"],
  savedAs: "Nothing is saved yet. Import them to add them.",
  done: (n) => `${n} employee${n === 1 ? "" : "s"} added.`,
  columns: [
    { title: "Row", cell: (e) => e.row },
    { title: "Code", cell: (e) => e.code },
    { title: "Name", cell: (e) => e.name },
    { title: "Branch", cell: (e) => e.branch },
    { title: "Designation", cell: (e) => e.designation || "—" },
    { title: "Joined", cell: (e) => (e.joiningDate ? formatDate(e.joiningDate) : "—") },
    { title: "Monthly gross", right: true, cell: (e) => (e.gross ? `₹${formatAmount(e.gross)}` : "Not set") },
  ],
};

type ImportedAttendance = {
  row: number;
  code: string;
  name: string;
  days: number;
  changed: number;
  from: string;
  to: string;
  byStatus: Record<string, number>;
};

const n = (a: ImportedAttendance, k: string) => a.byStatus[k] ?? 0;

const attendance: ImportSpec<ImportedAttendance> = {
  module: "hr",
  path: "attendance/import",
  listKey: "employees",
  title: "Import attendance",
  description:
    "One row per employee and day, such as a biometric machine's export. Each row is checked as marking it on screen is checked; days on approved leave or in a month whose payroll is approved cannot change.",
  hint: "Columns: Employee code, Date (DD-MM-YYYY) and Status: P, A, HD, L (paid leave), UL (unpaid), H (holiday) or WO (weekly off). A blank status clears the mark.",
  noun: ["employee's attendance", "employees' attendance"],
  savedAs: "Nothing is saved yet. Import it to mark these days.",
  done: (k) => `Attendance saved for ${k} employee${k === 1 ? "" : "s"}.`,
  columns: [
    { title: "Code", cell: (a) => a.code },
    { title: "Name", cell: (a) => a.name },
    { title: "Days", cell: (a) => `${formatDate(a.from)}${a.to !== a.from ? ` to ${formatDate(a.to)}` : ""}` },
    { title: "Present", right: true, cell: (a) => n(a, "present") },
    { title: "Absent", right: true, cell: (a) => n(a, "absent") },
    { title: "Half day", right: true, cell: (a) => n(a, "half_day") },
    { title: "Leave", right: true, cell: (a) => n(a, "leave") + n(a, "unpaid_leave") },
    { title: "Changes", right: true, cell: (a) => a.changed },
  ],
};

/** Imports employees from a CSV file, for those allowed to. */
export function EmployeeImportButton() {
  const { perms } = useCompany();
  return can(perms, "hr.employee", "IMPORT") ? <ImportButton spec={employees} /> : null;
}

/** Imports a month's attendance from a CSV file, for those allowed to. */
export function AttendanceImportButton() {
  const { perms } = useCompany();
  return can(perms, "hr.attendance", "IMPORT") ? <ImportButton spec={attendance} /> : null;
}

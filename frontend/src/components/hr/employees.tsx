"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Download, Pencil, Plus, Search, Users } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import {
  downloadFile,
  formatAmount,
  parseFixed,
  formatFixed,
  useHr,
  usePeopleCall,
  TAX_REGIME_LABEL,
  type BranchRef,
  type Employee,
  type EmployeesResponse,
  type TaxRegime,
} from "@/lib/hr";
import { EmployeeImportButton } from "./hr-import";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Checkbox, EmptyState, FormDialog, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { CODE_LOCKED } from "@/lib/codes";
import { useCompany } from "@/components/shell/context";
import { BranchFilter, fieldErrors, formatDate, formError, HrPage, Loaded, Pager, Segmented, today, useDebounced } from "./shared";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { ListDateFilter } from "@/components/documents/list-dates";
import { resolveListDates } from "@/lib/list-dates";

type StatusFilter = "active" | "left" | "all";

export function EmployeesView() {
  const { companyId, branchId } = useCompany();
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<StatusFilter>("active");
  const [branch, setBranch] = useState("");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState("50");
  const [range, setRange] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const q = useDebounced(search.trim());
  const dates = resolveListDates({ range, from, to });
  const params = new URLSearchParams({ q, status, branch, page: String(page), pageSize, from: dates.from, to: dates.to });
  const list = useHr<EmployeesResponse>(`employees?${params}`, { keepPrevious: true });
  const [editing, setEditing] = useState<Employee | "new" | null>(null);

  const exportCsv = useMutation({
    mutationFn: () => {
      const p = new URLSearchParams(params);
      p.delete("page");
      return downloadFile(`/c/${companyId}/hr/employees/export?${p}`, branchId);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const reset = <T,>(set: (v: T) => void) => (v: T) => {
    set(v);
    setPage(1);
  };
  const seeSalary = list.data?.can.seeSalary ?? false;

  return (
    <HrPage
      resource="hr.employee"
      title="Employees"
      description="Everyone on the payroll, with their branch, statutory numbers, bank details and monthly pay."
      actions={
        <>
          <EmployeeImportButton />
          {list.data?.can.download && (
            <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
              <Download />
              Export
            </Button>
          )}
          {list.data?.can.create && (
            <Button onClick={() => setEditing("new")}>
              <Plus />
              Add employee
            </Button>
          )}
        </>
      }
    >
      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search employees"
              placeholder="Search by name, code, designation, department or phone…"
              className="h-9 pl-9"
              value={search}
              onChange={(e) => reset(setSearch)(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <BranchFilter branches={list.data?.branches} value={branch} onChange={reset(setBranch)} />
            <Segmented
              label="Status"
              value={status}
              onChange={reset(setStatus)}
              options={[
                { value: "active", label: "Working" },
                { value: "left", label: "Left" },
                { value: "all", label: "All" },
              ]}
            />
            <ListDateFilter
              range={range}
              from={from}
              to={to}
              onChange={(next) => {
                setRange(next.range);
                setFrom(next.from);
                setTo(next.to);
                setPage(1);
              }}
            />
          </div>
        </div>
        <Loaded query={list} rows={8}>
          {(data) =>
            data.employees.length === 0 ? (
              <EmptyState icon={<Users />} title={q || status !== "active" ? "No employee matches these filters" : "No employees here yet"}>
                {!q && status === "active" && data.can.create && "Add your staff to mark attendance, approve leave and run payroll."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      <TH>Employee</TH>
                      <TH>Branch</TH>
                      <TH>Joined</TH>
                      {seeSalary && <TH className="text-right">Monthly gross</TH>}
                      {seeSalary && <TH>Under</TH>}
                      <TH>Status</TH>
                      <TH className="w-12">
                        <span className="sr-only">Edit</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {data.employees.map((e) => (
                      <TR key={e.id} className={cn(!e.active && "text-muted-foreground")}>
                        <TD>
                          <div className="font-medium">{e.name}</div>
                          <div className="text-[0.75rem] text-muted-foreground">
                            <code>{e.code}</code>
                            {e.designation && ` · ${e.designation}`}
                            {e.department && ` · ${e.department}`}
                          </div>
                        </TD>
                        <TD>{e.branch}</TD>
                        <TD className="whitespace-nowrap">{formatDate(e.joiningDate)}</TD>
                        {seeSalary && <TD className="text-right tabular-nums">{e.salary ? formatAmount(e.salary.gross) : "—"}</TD>}
                        {seeSalary && (
                          <TD className="text-[0.8125rem] text-muted-foreground">
                            {e.salary ? [e.salary.pf && "PF", e.salary.esi && "ESI", e.salary.pt && "PT"].filter(Boolean).join(", ") || "None" : "—"}
                          </TD>
                        )}
                        <TD>
                          {e.active ? (
                            <Badge tone="success">Working</Badge>
                          ) : (
                            <Badge tone="outline">Left {e.leavingDate ? formatDate(e.leavingDate) : ""}</Badge>
                          )}
                        </TD>
                        <TD>
                          {data.editBranches.some((b) => b.id === e.branchId) && (
                            <Button variant="ghost" size="icon-sm" aria-label={`Edit ${e.name}`} onClick={() => setEditing(e)}>
                              <Pencil className="text-muted-foreground" />
                            </Button>
                          )}
                        </TD>
                      </TR>
                    ))}
                  </tbody>
                </Table>
                <Pager page={data.page} pageSize={data.pageSize} total={data.total} onPage={setPage} onPageSize={(n) => { setPageSize(String(n)); setPage(1); }} />
              </div>
            )
          }
        </Loaded>
      </Card>
      {editing && list.data && (
        <EmployeeDialog
          employee={editing === "new" ? null : editing}
          branches={editing === "new" ? list.data.createBranches : list.data.editBranches}
          departments={list.data.departments}
          designations={list.data.designations ?? []}
          seeSalary={list.data.can.seeSalary}
          editSalary={list.data.can.editSalary}
          onClose={() => setEditing(null)}
        />
      )}
    </HrPage>
  );
}

const SALARY_FIELDS = [
  "salary.basic",
  "salary.hra",
  "salary.special",
  "salary.tds",
  "salary.taxRegime",
  "salary.oldRegimeDeductions",
  "salary.prevEmployerSalary",
  "salary.prevEmployerTds",
];

export function EmployeeDialog({
  employee,
  branches,
  departments,
  designations = [],
  seeSalary,
  editSalary,
  onClose,
}: {
  employee: Employee | null;
  branches: BranchRef[];
  departments: string[];
  designations?: string[];
  seeSalary: boolean;
  editSalary: boolean;
  onClose: () => void;
}) {
  const { branchId } = useCompany();
  const { call, refresh } = usePeopleCall("hr");
  const identity = useRequestIdentity();
  const e = employee;
  const startBranch = e?.branchId ?? (branches.some((b) => b.id === branchId) ? branchId! : branches.length === 1 ? branches[0].id : "");
  const [f, setF] = useState({
    code: e?.code ?? "",
    name: e?.name ?? "",
    branchId: startBranch,
    designation: e?.designation ?? "",
    department: e?.department ?? "",
    phone: e?.phone ?? "",
    email: e?.email ?? "",
    joiningDate: e?.joiningDate ?? today(),
    leavingDate: e?.leavingDate ?? "",
    birthDate: e?.birthDate ?? "",
    pan: e?.pan ?? "",
    uan: e?.uan ?? "",
    esiNo: e?.esiNo ?? "",
    bankName: e?.bankName ?? "",
    bankAccount: e?.bankAccount ?? "",
    ifsc: e?.ifsc ?? "",
  });
  const s = e?.salary;
  const [pay, setPay] = useState({
    basic: s?.basic ?? "",
    hra: s?.hra ?? "",
    special: s?.special ?? "",
    tds: s?.tds ?? "",
    taxRegime: (s?.taxRegime ?? "new") as TaxRegime,
    oldRegimeDeductions: s?.oldRegimeDeductions ?? "",
    prevEmployerSalary: s?.prevEmployerSalary ?? "",
    prevEmployerTds: s?.prevEmployerTds ?? "",
    pf: s?.pf ?? true,
    esi: s?.esi ?? true,
    pt: s?.pt ?? true,
  });
  const set = (k: keyof typeof f) => (v: string) => setF((x) => ({ ...x, [k]: v }));
  const gross = ["basic", "hra", "special"].reduce((a, k) => a + (parseFixed(pay[k as "basic"] || "0", 2) ?? BigInt(0)), BigInt(0));

  const save = useMutation({
    mutationFn: () => {
      const body = {
        ...f,
        salary: editSalary
          ? {
              basic: pay.basic || "0",
              hra: pay.hra || "0",
              special: pay.special || "0",
              tds: pay.taxRegime === "fixed" ? pay.tds || "0" : "0",
              taxRegime: pay.taxRegime,
              oldRegimeDeductions: pay.taxRegime === "old" ? pay.oldRegimeDeductions || "0" : "0",
              prevEmployerSalary: pay.prevEmployerSalary || "0",
              prevEmployerTds: pay.prevEmployerTds || "0",
              pf: pay.pf,
              esi: pay.esi,
              pt: pay.pt,
            }
          : undefined,
      };
      if (!e) assertRequestIdentity(true, identity.key);
      return e
        ? call<{ id: string }>(`employees/${e.id}`, "PUT", body).then(() => ({ code: e.code }))
        : call<{ id: string; code: string }>("employees", "POST", body, { "Idempotency-Key": identity.key });
    },
    onSuccess: ({ code }) => {
      toast.success(e ? `${f.name} saved.` : `${f.name} added as ${code}.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  type MoneyKey = "tds" | "oldRegimeDeductions" | "prevEmployerSalary" | "prevEmployerTds";
  const moneyField = (k: MoneyKey, label: string, hint?: string) => (
    <Field label={label} htmlFor={`emp-pay-${k}`} error={errors[`salary.${k}`]} hint={hint}>
      <Input
        id={`emp-pay-${k}`}
        inputMode="decimal"
        className="text-right tabular-nums"
        placeholder="0.00"
        disabled={!editSalary}
        value={pay[k]}
        aria-invalid={!!errors[`salary.${k}`]}
        onChange={(ev) => setPay((p) => ({ ...p, [k]: ev.target.value }))}
      />
    </Field>
  );
  const general = formError(save.error, [...Object.keys(f), ...SALARY_FIELDS]);
  const input = (k: keyof typeof f, props: React.ComponentProps<"input"> = {}) => (
    <Input id={`emp-${k}`} value={f[k]} aria-invalid={!!errors[k]} onChange={(ev) => set(k)(ev.target.value)} {...props} />
  );

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={e ? `Edit ${e.name}` : "Add an employee"}
      className="max-w-2xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="emp-form" type="submit" loading={save.isPending} disabled={!f.branchId}>
            {e ? "Save" : "Add employee"}
          </Button>
        </>
      }
    >
      <form
        id="emp-form"
        className="space-y-5"
        onSubmit={(ev) => {
          ev.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <div className="grid gap-4 sm:grid-cols-[9rem_minmax(0,1fr)]">
          <Field label="Code" htmlFor="emp-code" error={errors.code} hint={e ? CODE_LOCKED : "Blank for the next number"}>
            {input("code", { className: "font-mono uppercase", maxLength: 20, disabled: !!e, placeholder: "EMP0001" })}
          </Field>
          <Field label="Name" htmlFor="emp-name" error={errors.name}>
            {input("name", { required: true, maxLength: 120, autoFocus: true })}
          </Field>
        </div>
        <div className="grid gap-4 sm:grid-cols-3">
          <Field label="Branch" htmlFor="emp-branchId" error={errors.branchId}>
            <Select id="emp-branchId" value={f.branchId} aria-invalid={!!errors.branchId} onChange={(ev) => set("branchId")(ev.target.value)}>
              {!branches.some((b) => b.id === f.branchId) && <option value={f.branchId}>{e?.branch ?? "Choose a branch"}</option>}
              {branches.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Designation" htmlFor="emp-designation" error={errors.designation}>
            {input("designation", { maxLength: 80, list: "emp-designations", placeholder: "Accountant" })}
            <datalist id="emp-designations">
              {designations.map((d) => (
                <option key={d} value={d} />
              ))}
            </datalist>
          </Field>
          <Field label="Department" htmlFor="emp-department" error={errors.department}>
            {input("department", { maxLength: 80, list: "emp-departments", placeholder: "Accounts" })}
            <datalist id="emp-departments">
              {departments.map((d) => (
                <option key={d} value={d} />
              ))}
            </datalist>
          </Field>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Phone" htmlFor="emp-phone" error={errors.phone}>
            {input("phone", { inputMode: "tel", maxLength: 15 })}
          </Field>
          <Field label="Email" htmlFor="emp-email" error={errors.email}>
            {input("email", { type: "email", maxLength: 120 })}
          </Field>
        </div>
        <div className="grid gap-4 sm:grid-cols-3">
          <Field
            label="Date of birth"
            htmlFor="emp-birthDate"
            error={errors.birthDate}
            hint={e?.age != null && e.birthDate === f.birthDate ? `${e.age} years old. PF pension stops at 58.` : "PF pension stops at 58."}
          >
            {input("birthDate", { type: "date", max: today() })}
          </Field>
          <Field label="Joining date" htmlFor="emp-joiningDate" error={errors.joiningDate}>
            {input("joiningDate", { type: "date", required: true })}
          </Field>
          <Field label="Leaving date" htmlFor="emp-leavingDate" error={errors.leavingDate} hint="Blank while they work here.">
            {input("leavingDate", { type: "date" })}
          </Field>
        </div>

        <fieldset className="space-y-4 rounded-lg border p-4">
          <legend className="px-1 text-sm font-medium">Statutory numbers</legend>
          <div className="grid gap-4 sm:grid-cols-3">
            <Field label="PAN" htmlFor="emp-pan" error={errors.pan}>
              {input("pan", { className: "font-mono uppercase", maxLength: 10, placeholder: "ABCDE1234F" })}
            </Field>
            <Field label="UAN (PF)" htmlFor="emp-uan" error={errors.uan}>
              {input("uan", { className: "font-mono", inputMode: "numeric", maxLength: 12 })}
            </Field>
            <Field label="ESI number" htmlFor="emp-esiNo" error={errors.esiNo}>
              {input("esiNo", { className: "font-mono", inputMode: "numeric", maxLength: 17 })}
            </Field>
          </div>
        </fieldset>

        <fieldset className="space-y-4 rounded-lg border p-4">
          <legend className="px-1 text-sm font-medium">Bank account for salary</legend>
          <div className="grid gap-4 sm:grid-cols-3">
            <Field label="Bank" htmlFor="emp-bankName" error={errors.bankName}>
              {input("bankName", { maxLength: 80, placeholder: "State Bank of India" })}
            </Field>
            <Field label="Account number" htmlFor="emp-bankAccount" error={errors.bankAccount}>
              {input("bankAccount", { className: "font-mono", inputMode: "numeric", maxLength: 18 })}
            </Field>
            <Field label="IFSC" htmlFor="emp-ifsc" error={errors.ifsc}>
              {input("ifsc", { className: "font-mono uppercase", maxLength: 11, placeholder: "SBIN0001234" })}
            </Field>
          </div>
        </fieldset>

        {seeSalary && (
          <fieldset className="space-y-4 rounded-lg border p-4">
            <legend className="px-1 text-sm font-medium">Monthly pay</legend>
            {!editSalary && <p className="text-[0.8125rem] text-muted-foreground">Only someone who can edit payroll can change pay.</p>}
            <div className="grid gap-4 sm:grid-cols-3">
              {(
                [
                  ["basic", "Basic"],
                  ["hra", "HRA"],
                  ["special", "Special allowance"],
                ] as const
              ).map(([k, label]) => (
                <Field key={k} label={label} htmlFor={`emp-pay-${k}`} error={errors[`salary.${k}`]}>
                  <Input
                    id={`emp-pay-${k}`}
                    inputMode="decimal"
                    className="text-right tabular-nums"
                    placeholder="0.00"
                    disabled={!editSalary}
                    value={pay[k]}
                    aria-invalid={!!errors[`salary.${k}`]}
                    onChange={(ev) => setPay((p) => ({ ...p, [k]: ev.target.value }))}
                  />
                </Field>
              ))}
            </div>
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div className="flex flex-wrap gap-5">
                {(
                  [
                    ["pf", "Provident fund"],
                    ["esi", "ESI"],
                    ["pt", "Professional tax"],
                  ] as const
                ).map(([k, label]) => (
                  <label key={k} className="flex items-center gap-2 text-sm">
                    <Checkbox checked={pay[k]} disabled={!editSalary} onCheckedChange={(v) => setPay((p) => ({ ...p, [k]: v === true }))} />
                    {label}
                  </label>
                ))}
              </div>
              <p className="text-sm">
                Gross <span className="font-semibold tabular-nums">{formatAmount(formatFixed(gross, 2))}</span> a month
              </p>
            </div>
            <div className="grid gap-4 border-t pt-4 sm:grid-cols-3">
              <Field label="Income tax (TDS)" htmlFor="emp-pay-regime" error={errors["salary.taxRegime"]}>
                <Select
                  id="emp-pay-regime"
                  disabled={!editSalary}
                  value={pay.taxRegime}
                  onChange={(ev) => setPay((p) => ({ ...p, taxRegime: ev.target.value as TaxRegime }))}
                >
                  {(Object.keys(TAX_REGIME_LABEL) as TaxRegime[]).map((r) => (
                    <option key={r} value={r}>
                      {TAX_REGIME_LABEL[r]}
                    </option>
                  ))}
                </Select>
              </Field>
              {pay.taxRegime === "fixed" && moneyField("tds", "TDS each month", "Deducted as typed.")}
              {pay.taxRegime === "old" &&
                moneyField("oldRegimeDeductions", "Deductions for the year", "80C, 80D, HRA exemption and others, from the declaration.")}
              {pay.taxRegime !== "fixed" && (
                <p className="text-[0.8125rem] text-muted-foreground sm:col-span-1">
                  Each payroll run works out the year&apos;s tax on the slabs and cuts what is left in equal parts over the months left.
                </p>
              )}
            </div>
            {pay.taxRegime !== "fixed" && (
              <div className="grid gap-4 sm:grid-cols-3">
                {moneyField("prevEmployerSalary", "Previous employer's salary", "This financial year, before joining.")}
                {moneyField("prevEmployerTds", "TDS by previous employer", "This financial year, before joining.")}
              </div>
            )}
          </fieldset>
        )}
      </form>
    </FormDialog>
  );
}

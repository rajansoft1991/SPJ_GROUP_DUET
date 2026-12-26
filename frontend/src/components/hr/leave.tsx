"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { CalendarDays, Check, Pencil, Plus, Search, X } from "lucide-react";
import { toast } from "sonner";
import {
  formatDays,
  LEAVE_STATUS_LABEL,
  useHr,
  usePeopleCall,
  type BalancesResponse,
  type EmployeesResponse,
  type LeaveRequest,
  type LeaveResponse,
  type LeaveStatus,
  type LeaveType,
} from "@/lib/hr";
import { cn } from "@/lib/utils";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { Button } from "@/components/ui/button";
import { Checkbox, EmptyState, FormDialog, Select, Switch, Table, TD, TH, THead, TR, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { CODE_LOCKED } from "@/lib/codes";
import { useCompany } from "@/components/shell/context";
import { loadFiscalYear, workingFiscalYear, workingYearBounds } from "@/lib/fiscal-year";
import { BranchFilter, fieldErrors, formatDate, formError, HrPage, Loaded, Segmented, today, useDebounced } from "./shared";

type Tab = "requests" | "balances" | "types";
type StatusFilter = "" | LeaveStatus;

const STATUS_TONE: Record<LeaveStatus, "warning" | "success" | "danger" | "outline"> = {
  pending: "warning",
  approved: "success",
  rejected: "danger",
  cancelled: "outline",
};

export function LeaveView() {
  const [tab, setTab] = useState<Tab>("requests");
  const [year, setYear] = useState(() => Number(new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date()).slice(0, 4)));
  const [branch, setBranch] = useState("");
  const [status, setStatus] = useState<StatusFilter>("pending");
  const [search, setSearch] = useState("");
  const q = useDebounced(search.trim());
  const list = useHr<LeaveResponse>(`leave?${new URLSearchParams({ status, year: String(year), branch, q })}`, { keepPrevious: true });
  const [adding, setAdding] = useState(false);
  const [deciding, setDeciding] = useState<{ req: LeaveRequest; action: "approve" | "reject" | "cancel" } | null>(null);

  return (
    <HrPage
      resource="hr.leave"
      title="Leave"
      description="Leave requests, approvals and what each employee has left this year. Approved leave marks attendance by itself."
      actions={
        list.data?.can.create && (
          <Button onClick={() => setAdding(true)}>
            <Plus />
            Add leave request
          </Button>
        )
      }
    >
      <div className="mb-4 flex flex-wrap items-center gap-2">
        <Segmented
          label="Section"
          value={tab}
          onChange={setTab}
          options={[
            { value: "requests", label: "Requests" },
            { value: "balances", label: "Balances" },
            ...(list.data?.can.edit ? [{ value: "types" as const, label: "Leave types" }] : []),
          ]}
        />
        {tab !== "types" && (
          <Select aria-label="Year" className="h-9 w-auto" value={year} onChange={(e) => setYear(Number(e.target.value))}>
            {[0, 1, 2].map((d) => {
              const y = Number(new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date()).slice(0, 4)) + 1 - d;
              return (
                <option key={y} value={y}>
                  {y}
                </option>
              );
            })}
          </Select>
        )}
        {tab !== "types" && <BranchFilter branches={list.data?.branches} value={branch} onChange={setBranch} />}
      </div>

      {tab === "requests" && (
        <Card className="overflow-hidden">
          <div className="flex flex-col gap-3 border-b p-4 lg:flex-row lg:items-center">
            <div className="relative flex-1">
              <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                type="search"
                aria-label="Search by employee"
                placeholder="Search by employee name or code…"
                className="h-9 pl-9"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>
            <Segmented
              label="Status"
              value={status}
              onChange={setStatus}
              options={[
                { value: "pending", label: "Pending" },
                { value: "approved", label: "Approved" },
                { value: "rejected", label: "Rejected" },
                { value: "cancelled", label: "Cancelled" },
                { value: "", label: "All" },
              ]}
            />
          </div>
          <Loaded query={list} rows={6}>
            {(data) =>
              data.requests.length === 0 ? (
                <EmptyState icon={<CalendarDays />} title={status === "pending" ? "No leave waits for a decision" : "No leave request matches"} />
              ) : (
                <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                  <Table>
                    <THead>
                      <tr>
                        <TH>Employee</TH>
                        <TH>Leave</TH>
                        <TH>Dates</TH>
                        <TH className="text-right">Days</TH>
                        <TH>Status</TH>
                        <TH className="w-px">
                          <span className="sr-only">Actions</span>
                        </TH>
                      </tr>
                    </THead>
                    <tbody>
                      {data.requests.map((r) => (
                        <TR key={r.id}>
                          <TD>
                            <div className="font-medium">{r.employee}</div>
                            <div className="text-[0.75rem] text-muted-foreground">
                              <code>{r.employeeCode}</code> · {r.branch}
                            </div>
                          </TD>
                          <TD>
                            <div>{r.type}</div>
                            <div className="text-[0.75rem] text-muted-foreground">{r.paid ? "Paid" : "Unpaid (loss of pay)"}</div>
                          </TD>
                          <TD className="whitespace-nowrap">
                            {formatDate(r.fromDate)}
                            {r.toDate !== r.fromDate && <> to {formatDate(r.toDate)}</>}
                            {r.reason && <div className="max-w-64 truncate text-[0.75rem] text-muted-foreground" title={r.reason}>{r.reason}</div>}
                          </TD>
                          <TD className="text-right tabular-nums">
                            {formatDays(r.days)}
                            {r.halfDay && <div className="text-[0.75rem] text-muted-foreground">half day</div>}
                          </TD>
                          <TD>
                            <Badge tone={STATUS_TONE[r.status]}>{LEAVE_STATUS_LABEL[r.status]}</Badge>
                            {r.decidedBy && (
                              <div className="mt-1 text-[0.75rem] text-muted-foreground" title={r.decisionNote || undefined}>
                                by {r.decidedBy}
                              </div>
                            )}
                          </TD>
                          <TD>
                            <div className="flex justify-end gap-1">
                              {r.canDecide && (
                                <>
                                  <Button size="sm" variant="outline" onClick={() => setDeciding({ req: r, action: "approve" })}>
                                    <Check />
                                    Approve
                                  </Button>
                                  <Button size="sm" variant="ghost" onClick={() => setDeciding({ req: r, action: "reject" })}>
                                    <X />
                                    Reject
                                  </Button>
                                </>
                              )}
                              {r.canCancel && !r.canDecide && (
                                <Button size="sm" variant="ghost" onClick={() => setDeciding({ req: r, action: "cancel" })}>
                                  Cancel leave
                                </Button>
                              )}
                            </div>
                          </TD>
                        </TR>
                      ))}
                    </tbody>
                  </Table>
                </div>
              )
            }
          </Loaded>
        </Card>
      )}

      {tab === "balances" && <Balances year={year} branch={branch} />}
      {tab === "types" && list.data && <LeaveTypes types={list.data.types} />}

      {adding && list.data && <LeaveDialog types={list.data.types.filter((t) => t.isActive)} onClose={() => setAdding(false)} />}
      {deciding && <DecideDialog req={deciding.req} action={deciding.action} onClose={() => setDeciding(null)} />}
    </HrPage>
  );
}

function Balances({ year, branch }: { year: number; branch: string }) {
  const data = useHr<BalancesResponse>(`leave/balances?${new URLSearchParams({ year: String(year), branch })}`, { keepPrevious: true });
  return (
    <Card className="overflow-hidden">
      <Loaded query={data} rows={6}>
        {(b) =>
          b.employees.length === 0 ? (
            <EmptyState icon={<CalendarDays />} title={`Nobody worked here in ${b.year}`} />
          ) : (
            <div className="overflow-x-auto">
              <Table>
                <THead>
                  <tr>
                    <TH>Employee</TH>
                    {b.types.map((t) => (
                      <TH key={t.id} className="text-right">
                        {t.name}
                        <span className="block text-[0.6875rem] font-normal normal-case">
                          {Number(t.annualQuota) ? `${formatDays(t.annualQuota)} a year` : "no limit"}
                        </span>
                      </TH>
                    ))}
                  </tr>
                </THead>
                <tbody>
                  {b.employees.map((e) => (
                    <TR key={e.employeeId}>
                      <TD>
                        <div className="font-medium">{e.name}</div>
                        <div className="text-[0.75rem] text-muted-foreground">
                          <code>{e.code}</code> · {e.branch}
                        </div>
                      </TD>
                      {b.types.map((t) => {
                        const x = e.types[t.id];
                        if (!x) return <TD key={t.id} />;
                        return (
                          <TD key={t.id} className="text-right tabular-nums">
                            <div className="font-medium">{x.left === null ? `${formatDays(x.taken)} taken` : `${formatDays(x.left)} left`}</div>
                            <div className="text-[0.75rem] text-muted-foreground">
                              {x.left !== null && `${formatDays(x.taken)} taken`}
                              {Number(x.pending) > 0 && ` · ${formatDays(x.pending)} pending`}
                            </div>
                          </TD>
                        );
                      })}
                    </TR>
                  ))}
                </tbody>
              </Table>
            </div>
          )
        }
      </Loaded>
    </Card>
  );
}

function LeaveDialog({ types, onClose }: { types: LeaveType[]; onClose: () => void }) {
  const { company, companyId } = useCompany();
  const fy = workingFiscalYear() ?? loadFiscalYear(companyId);
  const yearDates = (fy && workingYearBounds(fy, company.fiscalYearStart)) || { min: "", max: "" };
  const { call, refresh } = usePeopleCall("hr");
  const [search, setSearch] = useState("");
  const q = useDebounced(search.trim());
  const people = useHr<EmployeesResponse>(`employees?${new URLSearchParams({ q, status: "active" })}`, { keepPrevious: true });
  const [employeeId, setEmployeeId] = useState("");
  const [typeId, setTypeId] = useState(types[0]?.id ?? "");
  const [fromDate, setFrom] = useState(() => {
    const now = today();
    if (yearDates.min && now < yearDates.min) return yearDates.min;
    if (yearDates.max && now > yearDates.max) return yearDates.max;
    return now;
  });
  const [toDate, setTo] = useState(() => {
    const now = today();
    if (yearDates.min && now < yearDates.min) return yearDates.min;
    if (yearDates.max && now > yearDates.max) return yearDates.max;
    return now;
  });
  const [halfDay, setHalfDay] = useState(false);
  const [reason, setReason] = useState("");
  const identity = useRequestIdentity();
  const save = useMutation({
    mutationFn: () => {
      assertRequestIdentity(true, identity.key);
      return call<{ id: string; days: string }>("leave", "POST", { employeeId, typeId, fromDate, toDate: halfDay ? fromDate : toDate, halfDay, reason }, { "Idempotency-Key": identity.key });
    },
    onSuccess: ({ days }) => {
      toast.success(`Leave request for ${formatDays(days)} ${days === "1.0" ? "day" : "days"} added.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["employeeId", "typeId", "fromDate", "toDate", "reason"]);
  const options = people.data?.employees ?? [];

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title="Add a leave request"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="leave-form" type="submit" loading={save.isPending} disabled={!employeeId}>
            Add request
          </Button>
        </>
      }
    >
      <form
        id="leave-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <Field label="Employee" htmlFor="lv-emp" error={errors.employeeId}>
          <Input type="search" aria-label="Find employee" placeholder="Type a name or code to find…" value={search} onChange={(e) => setSearch(e.target.value)} />
          <Select id="lv-emp" value={employeeId} aria-invalid={!!errors.employeeId} onChange={(e) => setEmployeeId(e.target.value)}>
            <option value="">{options.length ? "Choose the employee" : "No working employee matches"}</option>
            {options.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name} ({p.code}) · {p.branch}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Type of leave" htmlFor="lv-type" error={errors.typeId}>
          <Select id="lv-type" value={typeId} aria-invalid={!!errors.typeId} onChange={(e) => setTypeId(e.target.value)}>
            {types.map((t) => (
              <option key={t.id} value={t.id}>
                {t.name} {t.paid ? "" : "(unpaid)"}
              </option>
            ))}
          </Select>
        </Field>
        <label className="flex items-center gap-2 text-sm">
          <Checkbox checked={halfDay} onCheckedChange={(v) => setHalfDay(v === true)} />
          Half day
        </label>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={halfDay ? "Date" : "From"} htmlFor="lv-from" error={errors.fromDate}>
            <Input
              id="lv-from"
              type="date"
              required
              min={yearDates.min || undefined}
              max={yearDates.max || undefined}
              value={fromDate}
              aria-invalid={!!errors.fromDate}
              onChange={(e) => {
                setFrom(e.target.value);
                if (toDate < e.target.value) setTo(e.target.value);
              }}
            />
          </Field>
          {!halfDay && (
            <Field label="To" htmlFor="lv-to" error={errors.toDate} hint="Holidays and weekly offs marked in attendance are not counted.">
              <Input id="lv-to" type="date" required min={yearDates.min && fromDate < yearDates.min ? yearDates.min : fromDate} max={yearDates.max || undefined} value={toDate} aria-invalid={!!errors.toDate} onChange={(e) => setTo(e.target.value)} />
            </Field>
          )}
        </div>
        <Field label="Reason" htmlFor="lv-reason" error={errors.reason}>
          <Textarea id="lv-reason" rows={2} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      </form>
    </FormDialog>
  );
}

const DECIDE_TEXT = {
  approve: { title: "Approve leave", button: "Approve", done: "Leave approved. Attendance is marked." },
  reject: { title: "Reject leave", button: "Reject", done: "Leave rejected." },
  cancel: { title: "Cancel leave", button: "Cancel leave", done: "Leave cancelled. Its attendance marks are removed." },
} as const;

function DecideDialog({ req, action, onClose }: { req: LeaveRequest; action: "approve" | "reject" | "cancel"; onClose: () => void }) {
  const { call, refresh } = usePeopleCall("hr");
  const [note, setNote] = useState("");
  const t = DECIDE_TEXT[action];
  const save = useMutation({
    mutationFn: () => call(`leave/${req.id}/${action}`, "POST", { note }),
    onSuccess: () => {
      toast.success(t.done);
      refresh();
      onClose();
    },
  });
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={t.title}
      className="max-w-md"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Back
          </Button>
          <Button variant={action === "approve" ? "primary" : "destructive"} loading={save.isPending} onClick={() => save.mutate()}>
            {t.button}
          </Button>
        </>
      }
    >
      <div className="space-y-4 text-sm">
        {save.error && <Alert tone="error">{formError(save.error, [])}</Alert>}
        <p>
          {req.employee}: {req.type}, {formatDate(req.fromDate)}
          {req.toDate !== req.fromDate && <> to {formatDate(req.toDate)}</>} ({formatDays(req.days)} {req.days === "1.0" ? "day" : "days"}).
        </p>
        <Field label="Note" htmlFor="lv-note" hint="Optional. The employee's record keeps it.">
          <Textarea id="lv-note" rows={2} maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} />
        </Field>
      </div>
    </FormDialog>
  );
}

function LeaveTypes({ types }: { types: LeaveType[] }) {
  const [editing, setEditing] = useState<LeaveType | "new" | null>(null);
  return (
    <Card className="overflow-hidden">
      <div className="flex items-center justify-between gap-3 border-b p-4">
        <p className="text-[0.8125rem] text-muted-foreground">Unpaid leave counts as loss of pay in payroll. A quota of 0 means no limit.</p>
        <Button size="sm" onClick={() => setEditing("new")}>
          <Plus />
          Add type
        </Button>
      </div>
      <Table>
        <THead>
          <tr>
            <TH>Type</TH>
            <TH className="text-right">Days a year</TH>
            <TH>Pay</TH>
            <TH>Status</TH>
            <TH className="w-12">
              <span className="sr-only">Edit</span>
            </TH>
          </tr>
        </THead>
        <tbody>
          {types.map((t) => (
            <TR key={t.id} className={cn(!t.isActive && "text-muted-foreground")}>
              <TD>
                <div className="font-medium">{t.name}</div>
                <code className="text-[0.75rem] text-muted-foreground">{t.code}</code>
              </TD>
              <TD className="text-right tabular-nums">{Number(t.annualQuota) ? formatDays(t.annualQuota) : "No limit"}</TD>
              <TD>{t.paid ? "Paid" : "Unpaid"}</TD>
              <TD>
                <Badge tone={t.isActive ? "success" : "outline"}>{t.isActive ? "Active" : "Inactive"}</Badge>
              </TD>
              <TD>
                <Button variant="ghost" size="icon-sm" aria-label={`Edit ${t.name}`} onClick={() => setEditing(t)}>
                  <Pencil className="text-muted-foreground" />
                </Button>
              </TD>
            </TR>
          ))}
        </tbody>
      </Table>
      {editing && <LeaveTypeDialog type={editing === "new" ? null : editing} onClose={() => setEditing(null)} />}
    </Card>
  );
}

export function LeaveTypeDialog({ type, onClose }: { type: LeaveType | null; onClose: () => void }) {
  const { call, refresh } = usePeopleCall("hr");
  const identity = useRequestIdentity();
  const [code, setCode] = useState(type?.code ?? "");
  const [name, setName] = useState(type?.name ?? "");
  const [quota, setQuota] = useState(type ? formatDays(type.annualQuota) : "0");
  const [paid, setPaid] = useState(type?.paid ?? true);
  const [isActive, setActive] = useState(type?.isActive ?? true);
  const save = useMutation({
    mutationFn: () => {
      const body = { code, name, annualQuota: quota || "0", paid, isActive };
      if (!type) assertRequestIdentity(true, identity.key);
      return type ? call(`leave/types/${type.id}`, "PUT", body) : call("leave/types", "POST", body, { "Idempotency-Key": identity.key });
    },
    onSuccess: () => {
      toast.success(`${name} saved.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["code", "name", "annualQuota"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={type ? `Edit ${type.name}` : "Add a leave type"}
      className="max-w-md"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="lt-form" type="submit" loading={save.isPending}>
            Save
          </Button>
        </>
      }
    >
      <form
        id="lt-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <div className="grid gap-4 sm:grid-cols-[7rem_minmax(0,1fr)]">
          <Field label="Code" htmlFor="lt-code" error={errors.code} hint={type ? CODE_LOCKED : undefined}>
            <Input
              id="lt-code"
              className="font-mono uppercase"
              maxLength={10}
              required
              readOnly={!!type}
              aria-readonly={!!type}
              value={code}
              onChange={(e) => !type && setCode(e.target.value.toUpperCase())}
            />
          </Field>
          <Field label="Name" htmlFor="lt-name" error={errors.name}>
            <Input id="lt-name" maxLength={60} required value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
        </div>
        <Field label="Days a year" htmlFor="lt-quota" error={errors.annualQuota} hint="Whole or half days. 0 for no limit.">
          <Input id="lt-quota" inputMode="decimal" className="text-right tabular-nums" value={quota} onChange={(e) => setQuota(e.target.value)} />
        </Field>
        <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
          <div>
            <label htmlFor="lt-paid" className="text-sm font-medium">
              Paid leave
            </label>
            <p className="text-[0.8125rem] text-muted-foreground">Off: the days are cut from pay as loss of pay.</p>
          </div>
          <Switch id="lt-paid" checked={paid} onCheckedChange={setPaid} />
        </div>
        {type && (
          <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
            <label htmlFor="lt-active" className="text-sm font-medium">
              Active
            </label>
            <Switch id="lt-active" checked={isActive} onCheckedChange={setActive} />
          </div>
        )}
      </form>
    </FormDialog>
  );
}

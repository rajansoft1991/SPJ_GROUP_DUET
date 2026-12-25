"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Banknote, Plus, Settings } from "lucide-react";
import { toast } from "sonner";
import {
  formatAmount,
  lastMonth,
  monthLabel,
  RUN_STATUS_LABEL,
  usePayroll,
  usePeopleCall,
  type BranchRef,
  type RunsResponse,
  type RunStatus,
} from "@/lib/hr";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { EmptyState, FormDialog, Select, Table, TD, TH, THead, TR, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { BranchFilter, fieldErrors, formError, Loaded, PayrollPage, Segmented, today, useDefaultBranch } from "@/components/hr/shared";
import { formYearDates } from "@/lib/fiscal-year";

export const RUN_TONE: Record<RunStatus, "warning" | "success" | "outline"> = { draft: "warning", approved: "success", cancelled: "outline" };

export function RunsView() {
  const { href } = useCompany();
  const [status, setStatus] = useState<"" | RunStatus>("");
  const [year, setYear] = useState(() => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date()).slice(0, 4));
  const [branch, setBranch] = useState("");
  const list = usePayroll<RunsResponse>(`runs?${new URLSearchParams({ status, year, branch })}`, { keepPrevious: true });
  const [creating, setCreating] = useState(false);

  return (
    <PayrollPage
      resource="payroll.run"
      title="Payroll runs"
      description="One run a month for each branch. A draft works out every payslip from pay and attendance; approving it posts salaries to the books."
      actions={
        <>
          {list.data?.can.settings && (
            <Link href={href("payroll/settings")} className={buttonClass("outline")}>
              <Settings />
              PF, ESI and PT rules
            </Link>
          )}
          {list.data?.can.create && (
            <Button onClick={() => setCreating(true)}>
              <Plus />
              New payroll run
            </Button>
          )}
        </>
      }
    >
      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center gap-2 border-b p-4">
          <Select aria-label="Year" className="h-9 w-auto" value={year} onChange={(e) => setYear(e.target.value)}>
            <option value="">All years</option>
            {[0, 1, 2, 3].map((d) => {
              const y = String(Number(new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date()).slice(0, 4)) - d);
              return (
                <option key={y} value={y}>
                  {y}
                </option>
              );
            })}
          </Select>
          <BranchFilter branches={list.data?.branches} value={branch} onChange={setBranch} />
          <Segmented
            label="Status"
            value={status}
            onChange={setStatus}
            options={[
              { value: "", label: "All" },
              { value: "draft", label: "Draft" },
              { value: "approved", label: "Approved" },
              { value: "cancelled", label: "Cancelled" },
            ]}
          />
        </div>
        <Loaded query={list} rows={6}>
          {(data) =>
            data.runs.length === 0 ? (
              <EmptyState icon={<Banknote />} title="No payroll runs here yet">
                {data.can.create && "Start a run for last month once attendance is marked."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      <TH>Month</TH>
                      <TH>Branch</TH>
                      <TH className="text-right">Employees</TH>
                      <TH className="text-right">Gross</TH>
                      <TH className="text-right">Net pay</TH>
                      <TH className="text-right">Cost to company</TH>
                      <TH>Status</TH>
                    </tr>
                  </THead>
                  <tbody>
                    {data.runs.map((r) => (
                      <TR key={r.id}>
                        <TD>
                          <Link href={href(`payroll/runs/${r.id}`)} className="font-medium text-primary hover:underline">
                            {monthLabel(r.month)}
                          </Link>
                          <div className="text-[0.75rem] text-muted-foreground">{r.number ?? "Not numbered yet"}</div>
                        </TD>
                        <TD>{r.branch}</TD>
                        <TD className="text-right tabular-nums">{r.employees}</TD>
                        <TD className="text-right tabular-nums">{formatAmount(r.gross)}</TD>
                        <TD className="text-right font-medium tabular-nums">{formatAmount(r.net)}</TD>
                        <TD className="text-right tabular-nums">{formatAmount(r.employerCost)}</TD>
                        <TD>
                          <Badge tone={RUN_TONE[r.status]}>{RUN_STATUS_LABEL[r.status]}</Badge>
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
      {creating && list.data && <NewRunDialog branches={list.data.createBranches} onClose={() => setCreating(false)} />}
    </PayrollPage>
  );
}

function monthEnd(month: string) {
  const [y, m] = month.split("-").map(Number);
  const d = new Date(y, m, 0);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function NewRunDialog({ branches, onClose }: { branches: BranchRef[]; onClose: () => void }) {
  const router = useRouter();
  const { href, company, companyId } = useCompany();
  const { call, refresh } = usePeopleCall("payroll");
  const yearDates = formYearDates(companyId, today(), company.fiscalYearStart);
  const [branchId, setBranchId] = useState(useDefaultBranch(branches));
  const [month, setMonth] = useState(lastMonth());
  const [payDate, setPayDate] = useState(() => {
    const end = monthEnd(lastMonth());
    if (end < yearDates.min) return yearDates.min;
    if (end > yearDates.max) return yearDates.max;
    return end;
  });
  const [notes, setNotes] = useState("");
  const save = useMutation({
    mutationFn: () => call<{ id: string; employees: number }>("runs", "POST", { branchId, month, payDate, notes }),
    onSuccess: ({ id, employees }) => {
      toast.success(`Draft payroll made with ${employees} ${employees === 1 ? "payslip" : "payslips"}.`);
      refresh();
      router.push(href(`payroll/runs/${id}`));
    },
  });
  const errors = fieldErrors(save.error);
  const general = formError(save.error, ["branchId", "month", "payDate", "notes"]);
  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title="New payroll run"
      description="Payslips are worked out from each employee's pay and the month's attendance. You can still adjust them before approving."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button form="run-form" type="submit" loading={save.isPending} disabled={!branchId}>
            Make draft
          </Button>
        </>
      }
    >
      <form
        id="run-form"
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <Field label="Branch" htmlFor="run-branch" error={errors.branchId}>
          <Select id="run-branch" value={branchId} onChange={(e) => setBranchId(e.target.value)}>
            {!branchId && <option value="">Choose a branch</option>}
            {branches.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </Select>
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Month" htmlFor="run-month" error={errors.month}>
            <Input
              id="run-month"
              type="month"
              required
              value={month}
              onChange={(e) => {
                setMonth(e.target.value);
                if (e.target.value) setPayDate(monthEnd(e.target.value));
              }}
            />
          </Field>
          <Field label="Pay date" htmlFor="run-pay" error={errors.payDate} hint="Salaries are booked on this date.">
            <Input id="run-pay" type="date" required min={yearDates.min} max={yearDates.max} value={payDate} onChange={(e) => setPayDate(e.target.value)} />
          </Field>
        </div>
        <Field label="Notes" htmlFor="run-notes" error={errors.notes}>
          <Textarea id="run-notes" rows={2} maxLength={500} value={notes} onChange={(e) => setNotes(e.target.value)} />
        </Field>
        {month && <p className="text-[0.8125rem] text-muted-foreground">Paying {monthLabel(month)}.</p>}
      </form>
    </FormDialog>
  );
}

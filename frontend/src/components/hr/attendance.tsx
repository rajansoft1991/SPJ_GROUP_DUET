"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { CalendarCheck, ChevronLeft, ChevronRight, Lock, Save } from "lucide-react";
import { toast } from "sonner";
import {
  ATT_SHORT,
  formatDays,
  monthLabel,
  useHr,
  usePeopleCall,
  type AttendanceStatus,
  type DayResponse,
  type MonthResponse,
} from "@/lib/hr";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { AttendanceImportButton } from "./hr-import";
import { useCompany } from "@/components/shell/context";
import { formYearDates } from "@/lib/fiscal-year";
import { BranchFilter, formatDate, formError, HrPage, Loaded, Segmented, today } from "./shared";

type View = "day" | "month";

const TONE: Record<AttendanceStatus, string> = {
  present: "text-success",
  absent: "bg-destructive/10 text-destructive",
  half_day: "bg-warning/15",
  leave: "bg-primary/10 text-primary",
  unpaid_leave: "bg-destructive/10 text-destructive",
  holiday: "bg-muted text-muted-foreground",
  weekly_off: "bg-muted text-muted-foreground",
};

function shiftDate(date: string, days: number) {
  const d = new Date(`${date}T00:00:00`);
  d.setDate(d.getDate() + days);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function shiftMonth(month: string, n: number) {
  const [y, m] = month.split("-").map(Number);
  const d = new Date(y, m - 1 + n, 1);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}`;
}

export function AttendanceView() {
  const [view, setView] = useState<View>("day");
  const [branch, setBranch] = useState("");
  return (
    <HrPage
      resource="hr.attendance"
      title="Attendance"
      description="Mark each day for your staff. A day left unmarked counts as present. Approved leave marks itself, and a month locks once its payroll is approved."
      actions={
        <>
          <AttendanceImportButton />
          <Segmented
          label="View"
          value={view}
          onChange={setView}
          options={[
            { value: "day", label: "Day" },
            { value: "month", label: "Month" },
          ]}
          />
        </>
      }
    >
      {view === "day" ? <DayView branch={branch} setBranch={setBranch} /> : <MonthView branch={branch} setBranch={setBranch} />}
    </HrPage>
  );
}

function DayView({ branch, setBranch }: { branch: string; setBranch: (v: string) => void }) {
  const { company, companyId } = useCompany();
  const yearDates = formYearDates(companyId, today(), company.fiscalYearStart);
  const [date, setDate] = useState(() => {
    const now = today();
    if (now < yearDates.min) return yearDates.min;
    if (now > yearDates.max) return yearDates.max;
    return now;
  });
  const day = useHr<DayResponse>(`attendance?${new URLSearchParams({ date, branch })}`, { keepPrevious: true });
  // Changes not saved yet, by employee: a status, or "" to clear the mark.
  const [edits, setEdits] = useState<Record<string, string>>({});
  const [editsFor, setEditsFor] = useState(date + branch);
  if (editsFor !== date + branch) {
    setEditsFor(date + branch);
    setEdits({});
  }
  const { call, refresh } = usePeopleCall("hr");
  const save = useMutation({
    mutationFn: () =>
      call<{ changed: number }>("attendance", "PUT", {
        date,
        marks: Object.entries(edits).map(([employeeId, status]) => ({ employeeId, status })),
      }),
    onSuccess: ({ changed }) => {
      toast.success(changed === 1 ? "1 mark saved." : `${changed} marks saved.`);
      setEdits({});
      refresh();
    },
  });
  const pending = Object.keys(edits).length;

  return (
    <Card className="overflow-hidden">
      <div className="flex flex-col gap-3 border-b p-4 lg:flex-row lg:items-center">
        <div className="flex items-center gap-1">
          <Button variant="outline" size="icon" aria-label="Day before" disabled={date <= yearDates.min} onClick={() => setDate(shiftDate(date, -1))}>
            <ChevronLeft />
          </Button>
          <Input type="date" aria-label="Date" className="h-9 w-44" value={date} min={yearDates.min} max={yearDates.max < today() ? yearDates.max : today()} onChange={(e) => e.target.value && setDate(e.target.value)} />
          <Button variant="outline" size="icon" aria-label="Next day" disabled={date >= today() || date >= yearDates.max} onClick={() => setDate(shiftDate(date, 1))}>
            <ChevronRight />
          </Button>
        </div>
        <BranchFilter branches={day.data?.branches} value={branch} onChange={setBranch} />
        <div className="flex flex-1 flex-wrap items-center justify-end gap-2">
          {day.data?.can.mark && (
            <>
              <Button
                variant="outline"
                size="sm"
                className="h-9"
                onClick={() => {
                  const next: Record<string, string> = { ...edits };
                  for (const r of day.data!.rows) if (r.canMark && !r.locked && !r.byLeave && r.status === null && !(r.employeeId in next)) next[r.employeeId] = "present";
                  setEdits(next);
                }}
              >
                Mark unmarked as present
              </Button>
              <Button className="h-9" disabled={pending === 0} loading={save.isPending} onClick={() => save.mutate()}>
                <Save />
                Save{pending > 0 && ` ${pending}`}
              </Button>
            </>
          )}
        </div>
      </div>
      {save.error && (
        <div className="border-b p-4">
          <Alert tone="error">{formError(save.error, [])}</Alert>
        </div>
      )}
      <Loaded query={day} rows={8}>
        {(data) =>
          data.rows.length === 0 ? (
            <EmptyState icon={<CalendarCheck />} title="Nobody works here on this day">
              Employees show here from their joining date until they leave.
            </EmptyState>
          ) : (
            <div className={cn(day.isPlaceholderData && "opacity-60 transition-opacity")}>
              <Table>
                <THead>
                  <tr>
                    <TH>Employee</TH>
                    <TH>Branch</TH>
                    <TH className="w-56">{formatDate(data.date)}</TH>
                  </tr>
                </THead>
                <tbody>
                  {data.rows.map((r) => {
                    const value = r.employeeId in edits ? edits[r.employeeId] : (r.status ?? "");
                    const fixed = !r.canMark || r.locked || r.byLeave;
                    return (
                      <TR key={r.employeeId} className={cn(r.employeeId in edits && "bg-primary/4")}>
                        <TD>
                          <div className="font-medium">{r.name}</div>
                          <div className="text-[0.75rem] text-muted-foreground">
                            <code>{r.code}</code>
                            {r.designation && ` · ${r.designation}`}
                          </div>
                        </TD>
                        <TD>{r.branch}</TD>
                        <TD>
                          <div className="flex items-center gap-2">
                            <Select
                              aria-label={`Attendance of ${r.name}`}
                              className="h-8"
                              value={value}
                              disabled={fixed}
                              onChange={(e) => {
                                const v = e.target.value;
                                setEdits((x) => {
                                  const n = { ...x };
                                  if (v === (r.status ?? "")) delete n[r.employeeId];
                                  else n[r.employeeId] = v;
                                  return n;
                                });
                              }}
                            >
                              <option value="">Not marked (present)</option>
                              {data.statuses.map((s) => (
                                <option key={s.value} value={s.value}>
                                  {s.label}
                                </option>
                              ))}
                            </Select>
                            {r.locked && <Lock className="size-4 shrink-0 text-muted-foreground" aria-label="Payroll approved" />}
                          </div>
                          {r.byLeave && <p className="mt-1 text-[0.75rem] text-muted-foreground">From approved leave</p>}
                        </TD>
                      </TR>
                    );
                  })}
                </tbody>
              </Table>
            </div>
          )
        }
      </Loaded>
    </Card>
  );
}

function MonthView({ branch, setBranch }: { branch: string; setBranch: (v: string) => void }) {
  const [month, setMonth] = useState(today().slice(0, 7));
  const data = useHr<MonthResponse>(`attendance/month?${new URLSearchParams({ month, branch })}`, { keepPrevious: true });
  return (
    <Card className="overflow-hidden">
      <div className="flex flex-col gap-3 border-b p-4 lg:flex-row lg:items-center">
        <div className="flex items-center gap-1">
          <Button variant="outline" size="icon" aria-label="Month before" onClick={() => setMonth(shiftMonth(month, -1))}>
            <ChevronLeft />
          </Button>
          <Input type="month" aria-label="Month" className="h-9 w-44" value={month} onChange={(e) => e.target.value && setMonth(e.target.value)} />
          <Button variant="outline" size="icon" aria-label="Next month" onClick={() => setMonth(shiftMonth(month, 1))}>
            <ChevronRight />
          </Button>
        </div>
        <BranchFilter branches={data.data?.branches} value={branch} onChange={setBranch} />
        <div className="flex flex-1 flex-wrap justify-end gap-2 text-[0.75rem] text-muted-foreground">
          {(Object.keys(ATT_SHORT) as AttendanceStatus[]).map((s) => (
            <span key={s} className="flex items-center gap-1">
              <span className={cn("rounded px-1 font-semibold", TONE[s])}>{ATT_SHORT[s]}</span>
              {data.data?.statuses.find((x) => x.value === s)?.label}
            </span>
          ))}
        </div>
      </div>
      <Loaded query={data} rows={8}>
        {(m) =>
          m.rows.length === 0 ? (
            <EmptyState icon={<CalendarCheck />} title={`Nobody works here in ${monthLabel(m.month)}`} />
          ) : (
            <div className={cn("overflow-x-auto", data.isPlaceholderData && "opacity-60 transition-opacity")}>
              <table className="w-full border-collapse text-[0.75rem]">
                <thead>
                  <tr className="border-b bg-muted/40 text-muted-foreground">
                    <th className="sticky left-0 z-10 min-w-48 bg-muted px-3 py-2 text-left font-medium">Employee</th>
                    {Array.from({ length: m.daysInMonth }, (_, i) => {
                      const dow = new Date(`${m.month}-${String(i + 1).padStart(2, "0")}T00:00:00`).getDay();
                      return (
                        <th key={i} className={cn("w-8 px-0.5 py-2 text-center font-medium tabular-nums", dow === 0 && "text-destructive")}>
                          {i + 1}
                        </th>
                      );
                    })}
                    <th className="px-3 py-2 text-right font-medium">Paid days</th>
                  </tr>
                </thead>
                <tbody>
                  {m.rows.map((r) => (
                    <tr key={r.employeeId} className="border-b last:border-0">
                      <td className="sticky left-0 z-10 bg-card px-3 py-2">
                        <div className="text-[0.8125rem] font-medium">{r.name}</div>
                        <div className="text-muted-foreground">
                          <code>{r.code}</code> · {r.branch}
                        </div>
                      </td>
                      {r.days.map((d, i) => (
                        <td key={i} className="px-0.5 py-1 text-center">
                          {d === "-" ? (
                            <span className="text-muted-foreground/40">·</span>
                          ) : d === "" ? (
                            <span className="text-muted-foreground/60">–</span>
                          ) : (
                            <span className={cn("inline-block min-w-6 rounded px-0.5 font-semibold", TONE[d as AttendanceStatus])} title={d}>
                              {ATT_SHORT[d as AttendanceStatus] ?? d}
                            </span>
                          )}
                        </td>
                      ))}
                      <td className="px-3 py-2 text-right">
                        <span className="text-[0.8125rem] font-semibold tabular-nums">{formatDays(r.paidDays)}</span>
                        {(r.counts.absent ?? 0) + (r.counts.unpaid_leave ?? 0) > 0 && (
                          <div>
                            <Badge tone="danger">
                              {(r.counts.absent ?? 0) + (r.counts.unpaid_leave ?? 0)} unpaid
                            </Badge>
                          </div>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )
        }
      </Loaded>
    </Card>
  );
}

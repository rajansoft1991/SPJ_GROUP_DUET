"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowLeft, Check, Download, FileText, RefreshCw, Trash2, Undo2 } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import {
  downloadFile,
  formatAmount,
  formatDays,
  formatFixed,
  monthLabel,
  parseFixed,
  RUN_STATUS_LABEL,
  usePayroll,
  usePeopleCall,
  type Payslip,
  type RunResponse,
} from "@/lib/hr";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, EmptyState, Table, TD, TH, THead, TR, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { formatDate, formError, Loaded, PayrollPage, today } from "@/components/hr/shared";
import { formYearDates } from "@/lib/fiscal-year";
import { RUN_TONE } from "./runs";

type Adj = { otherEarnings: string; otherDeductions: string };

export function RunDetailView({ runId }: { runId: string }) {
  const { href, companyId, branchId, perms, company } = useCompany();
  const yearDates = formYearDates(companyId, today(), company.fiscalYearStart);
  const router = useRouter();
  const data = usePayroll<RunResponse>(`runs/${runId}`);
  const { call, refresh } = usePeopleCall("payroll");
  const [adj, setAdj] = useState<Record<string, Adj>>({});
  const [payDate, setPayDate] = useState<string | null>(null);
  const [notes, setNotes] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<"approve" | "delete" | "cancel" | null>(null);
  const [reason, setReason] = useState("");
  const ask = (c: "approve" | "delete" | "cancel") => {
    act.reset();
    setConfirm(c);
  };
  const dirty = Object.keys(adj).length > 0 || payDate !== null || notes !== null;
  const run = data.data?.run;

  const save = useMutation({
    mutationFn: () => {
      const d = data.data!;
      return call<{ employees: number }>(`runs/${runId}`, "PUT", {
        version: d.run.version,
        payDate: payDate ?? d.run.payDate,
        notes: notes ?? d.run.notes,
        adjustments: d.payslips.map((p) => ({
          employeeId: p.employeeId,
          otherEarnings: adj[p.employeeId] ? adj[p.employeeId].otherEarnings || "0" : p.otherEarnings,
          otherDeductions: adj[p.employeeId] ? adj[p.employeeId].otherDeductions || "0" : p.otherDeductions,
        })),
      });
    },
    onSuccess: ({ employees }) => {
      toast.success(`Payroll worked out again for ${employees} ${employees === 1 ? "employee" : "employees"}.`);
      setAdj({});
      setPayDate(null);
      setNotes(null);
      refresh();
    },
  });
  const act = useMutation({
    mutationFn: (what: "approve" | "delete" | "cancel") => {
      const v = data.data!.run.version;
      if (what === "approve") return call<{ number: string }>(`runs/${runId}/approve`, "POST", { version: v });
      if (what === "cancel") return call(`runs/${runId}/cancel`, "POST", { version: v, reason });
      return call(`runs/${runId}`, "DELETE");
    },
    onSuccess: (res, what) => {
      setConfirm(null);
      if (what === "delete") {
        toast.success("Draft payroll deleted.");
        refresh();
        router.push(href("payroll/runs"));
        return;
      }
      toast.success(
        what === "approve" ? `Payroll approved as ${(res as { number: string }).number}. Salaries are posted to the books.` : "Payroll cancelled. Its journal entry is reversed.",
      );
      refresh();
    },
  });
  const exportCsv = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/payroll/runs/${runId}/export`, branchId),
    onError: (e) => toast.error(errorMessage(e)),
  });
  const statutory = useMutation({
    mutationFn: (kind: "ecr" | "esi") => downloadFile(`/c/${companyId}/payroll/runs/${runId}/${kind}`, branchId),
    onError: (e) => toast.error(errorMessage(e), { duration: 10000 }),
  });

  const title = run ? `Payroll ${monthLabel(run.month)}` : "Payroll run";
  return (
    <PayrollPage
      resource="payroll.run"
      title={title}
      crumbs={[{ label: "Payroll runs", href: href("payroll/runs") }, { label: run ? `${run.branch}, ${monthLabel(run.month)}` : "Run" }]}
      description={run && <>{run.branch} · {run.number ?? "Draft, numbered on approval"}</>}
      actions={
        data.data && (
          <>
            <Link href={href("payroll/runs")} className={buttonClass("ghost")}>
              <ArrowLeft />
              All runs
            </Link>
            {data.data.can.download && (
              <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
                <Download />
                Bank sheet
              </Button>
            )}
            {data.data.can.download && data.data.run.status === "approved" && (
              <>
                <Button
                  variant="outline"
                  loading={statutory.isPending && statutory.variables === "ecr"}
                  onClick={() => statutory.mutate("ecr")}
                  title="The ECR text file to upload on the EPFO employer portal"
                >
                  <Download />
                  PF ECR file
                </Button>
                <Button
                  variant="outline"
                  loading={statutory.isPending && statutory.variables === "esi"}
                  onClick={() => statutory.mutate("esi")}
                  title="The monthly contribution sheet for the ESIC portal"
                >
                  <Download />
                  ESI sheet
                </Button>
              </>
            )}
            {data.data.can.delete && (
              <Button variant="outline" onClick={() => ask("delete")}>
                <Trash2 />
                Delete
              </Button>
            )}
            {data.data.can.edit && (
              <Button variant="outline" loading={save.isPending} onClick={() => save.mutate()}>
                <RefreshCw />
                {dirty ? "Save and recalculate" : "Recalculate"}
              </Button>
            )}
            {data.data.can.approve && (
              <Button disabled={dirty} onClick={() => ask("approve")} title={dirty ? "Save your changes first" : undefined}>
                <Check />
                Approve
              </Button>
            )}
            {data.data.can.cancel && (
              <Button variant="destructive" onClick={() => ask("cancel")}>
                <Undo2 />
                Cancel payroll
              </Button>
            )}
          </>
        )
      }
    >
      <Loaded query={data} rows={10}>
        {(d) => {
          const r = d.run;
          const editable = d.can.edit;
          const slips = d.payslips;
          return (
            <div className="space-y-4">
              {save.error && <Alert tone="error">{formError(save.error, [])}</Alert>}
              {act.error && !confirm && <Alert tone="error">{formError(act.error, [])}</Alert>}
              {r.status === "cancelled" && (
                <Alert tone="error" title="This payroll run is cancelled">
                  {r.cancelReason}
                  {r.cancelledAt && ` · ${formatDate(r.cancelledAt)}`}. Its journal entry was reversed, and the month&apos;s attendance can be changed again.
                </Alert>
              )}
              {r.status === "approved" && (
                <Alert tone="success" title="Approved and posted">
                  Approved by {r.approvedBy} on {formatDate(r.approvedAt)}. Salaries payable, PF, ESI, PT and TDS are in the books; pay the net salaries from
                  Finance. The month&apos;s attendance at {r.branch} is locked.
                  {r.entryId && can(perms, "finance.journal", "VIEW", null) && (
                    <>
                      {" "}
                      <Link href={href(`finance/journals/${r.entryId}`)} className="font-medium text-primary hover:underline">
                        Open the journal entry
                      </Link>
                    </>
                  )}
                </Alert>
              )}

              <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
                <Stat label="Gross pay" value={formatAmount(r.gross)} />
                <Stat label="Deductions" value={formatAmount(r.deductions)} />
                <Stat label="Net pay to employees" value={formatAmount(r.net)} strong />
                <Stat label="Cost to company" value={formatAmount(r.employerCost)} hint="Gross plus employer PF and ESI" />
              </div>

              <Card className="p-4">
                <div className="grid gap-4 sm:grid-cols-[12rem_minmax(0,1fr)_auto]">
                  <Field label="Pay date" htmlFor="run-paydate">
                    <Input id="run-paydate" type="date" disabled={!editable} min={yearDates.min} max={yearDates.max} value={payDate ?? r.payDate} onChange={(e) => setPayDate(e.target.value)} />
                  </Field>
                  <Field label="Notes" htmlFor="run-notes">
                    <Input id="run-notes" maxLength={500} disabled={!editable} value={notes ?? r.notes} onChange={(e) => setNotes(e.target.value)} />
                  </Field>
                  <div className="self-end pb-2 text-sm">
                    <Badge tone={RUN_TONE[r.status]}>{RUN_STATUS_LABEL[r.status]}</Badge>
                  </div>
                </div>
              </Card>

              <Card className="overflow-hidden">
                {slips.length === 0 ? (
                  <EmptyState icon={<FileText />} title="No payslips">
                    No employee of {r.branch} worked in {monthLabel(r.month)}.
                  </EmptyState>
                ) : (
                  <div className="overflow-x-auto">
                    <Table>
                      <THead>
                        <tr>
                          <TH>Employee</TH>
                          <TH className="text-right">Paid days</TH>
                          <TH className="text-right">Earned</TH>
                          <TH className="text-right">Other earnings</TH>
                          <TH className="text-right">Gross</TH>
                          <TH className="text-right">PF</TH>
                          <TH className="text-right">ESI</TH>
                          <TH className="text-right">PT</TH>
                          <TH className="text-right">TDS</TH>
                          <TH className="text-right">Other deductions</TH>
                          <TH className="text-right">Shortage recovery</TH>
                          <TH className="text-right">Net pay</TH>
                          <TH className="w-px">
                            <span className="sr-only">Payslip</span>
                          </TH>
                        </tr>
                      </THead>
                      <tbody>
                        {slips.map((p) => (
                          <SlipRow
                            key={p.employeeId}
                            p={p}
                            editable={editable}
                            adj={adj[p.employeeId]}
                            onAdj={(a) => setAdj((x) => ({ ...x, [p.employeeId]: a }))}
                            slipHref={r.status !== "cancelled" ? href(`payroll/payslips/${r.id}/${p.employeeId}`) : null}
                          />
                        ))}
                      </tbody>
                    </Table>
                  </div>
                )}
                {editable && slips.length > 0 && (
                  <p className="border-t px-4 py-3 text-[0.8125rem] text-muted-foreground">
                    Other earnings are taxable extras such as overtime or a bonus. Other deductions recover salary advances. Change them, then save and
                    recalculate before approving.
                  </p>
                )}
              </Card>
              {slips.some((p) => p.taxCalc?.ptMissing) && (
                <Alert tone="error">
                  No professional tax was cut for {slips.filter((p) => p.taxCalc?.ptMissing).length} employee(s), because the payroll rules have no professional tax
                  rule for {slips.find((p) => p.taxCalc?.ptMissing)?.ptStateName || "this branch's state (set the branch address)"}. Add the state under Payroll rules,
                  then save and recalculate.
                </Alert>
              )}
              <p className="text-[0.8125rem] text-muted-foreground">
                Worked out with PF {d.settings.pfEmployeePct}% of basic up to {formatAmount(d.settings.pfWageCeiling)}, ESI {d.settings.esiEmployeePct}% for gross up
                to {formatAmount(d.settings.esiWageLimit)}, professional tax by the rule of{" "}
                {slips.find((p) => p.ptStateName)?.ptStateName || "the branch's state"}, and TDS by each employee&apos;s tax regime.
              </p>
            </div>
          );
        }}
      </Loaded>

      <ConfirmDialog
        open={confirm === "approve"}
        onOpenChange={(o) => !o && setConfirm(null)}
        title="Approve this payroll?"
        confirmLabel="Approve and post"
        loading={act.isPending}
        onConfirm={() => act.mutate("approve")}
      >
        {act.error && <Alert tone="error">{formError(act.error, [])}</Alert>}
        <p>
          The run gets its number and a journal entry on {run && formatDate(payDate ?? run.payDate)}: salaries and employer contributions as expenses, and net pay, PF,
          ESI, PT and TDS as amounts owed. Attendance for the month is locked.
        </p>
      </ConfirmDialog>
      <ConfirmDialog
        open={confirm === "delete"}
        onOpenChange={(o) => !o && setConfirm(null)}
        title="Delete this draft?"
        confirmLabel="Delete draft"
        destructive
        loading={act.isPending}
        onConfirm={() => act.mutate("delete")}
      >
        {act.error && <Alert tone="error">{formError(act.error, [])}</Alert>}
        <p>The draft and its payslips are removed. You can make a new run for the month afterwards.</p>
        <p className="mt-2">It moves to the Recycle Bin under Administration, where it can be restored.</p>
      </ConfirmDialog>
      <ConfirmDialog
        open={confirm === "cancel"}
        onOpenChange={(o) => !o && setConfirm(null)}
        title="Cancel this payroll?"
        confirmLabel="Cancel payroll"
        destructive
        loading={act.isPending}
        onConfirm={() => act.mutate("cancel")}
      >
        {act.error && <Alert tone="error">{formError(act.error, [])}</Alert>}
        <p>Its journal entry is reversed and the month&apos;s attendance unlocks. Salaries already paid out stay in Finance and need sorting there.</p>
        <Field label="Reason" htmlFor="run-reason">
          <Textarea id="run-reason" rows={2} maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      </ConfirmDialog>
    </PayrollPage>
  );
}

function Stat({ label, value, hint, strong }: { label: string; value: string; hint?: string; strong?: boolean }) {
  return (
    <Card className="p-4">
      <p className="text-[0.8125rem] text-muted-foreground">{label}</p>
      <p className={cn("mt-1 text-xl tabular-nums", strong ? "font-bold" : "font-semibold")}>₹{value}</p>
      {hint && <p className="mt-0.5 text-[0.75rem] text-muted-foreground">{hint}</p>}
    </Card>
  );
}

function SlipRow({
  p,
  editable,
  adj,
  onAdj,
  slipHref,
}: {
  p: Payslip;
  editable: boolean;
  adj: Adj | undefined;
  onAdj: (a: Adj) => void;
  slipHref: string | null;
}) {
  const earned = (parseFixed(p.basic, 2) ?? BigInt(0)) + (parseFixed(p.hra, 2) ?? BigInt(0)) + (parseFixed(p.special, 2) ?? BigInt(0));
  const cur = adj ?? { otherEarnings: p.otherEarnings, otherDeductions: p.otherDeductions };
  const amountInput = (k: keyof Adj, label: string) => (
    <Input
      aria-label={`${label} for ${p.employee.name}`}
      inputMode="decimal"
      className={cn("h-8 w-28 text-right tabular-nums", adj && adj[k] !== p[k] && "border-primary")}
      value={cur[k]}
      onChange={(e) => onAdj({ ...cur, [k]: e.target.value })}
    />
  );
  return (
    <TR>
      <TD>
        <div className="font-medium">{p.employee.name}</div>
        <div className="text-[0.75rem] text-muted-foreground">
          <code>{p.employee.code}</code>
          {p.employee.designation && ` · ${p.employee.designation}`}
        </div>
      </TD>
      <TD className="text-right tabular-nums">
        {formatDays(p.paidDays)}
        <span className="text-muted-foreground">/{p.daysInMonth}</span>
        {Number(p.lopDays) > 0 && <div className="text-[0.75rem] text-destructive">{formatDays(p.lopDays)} unpaid</div>}
      </TD>
      <TD className="text-right tabular-nums">{formatAmount(formatFixed(earned, 2))}</TD>
      <TD className="text-right tabular-nums">{editable ? amountInput("otherEarnings", "Other earnings") : formatAmount(p.otherEarnings)}</TD>
      <TD className="text-right tabular-nums">{formatAmount(p.gross)}</TD>
      <TD className="text-right tabular-nums">{formatAmount(p.pfEmployee)}</TD>
      <TD className="text-right tabular-nums">{formatAmount(p.esiEmployee)}</TD>
      <TD className="text-right tabular-nums">{formatAmount(p.pt)}</TD>
      <TD className="text-right tabular-nums">{formatAmount(p.tds)}</TD>
      <TD className="text-right tabular-nums">{editable ? amountInput("otherDeductions", "Other deductions") : formatAmount(p.otherDeductions)}</TD>
      <TD className="text-right tabular-nums">{formatAmount(p.recoveryDeduction)}</TD>
      <TD className="text-right font-semibold tabular-nums">{formatAmount(p.net)}</TD>
      <TD>
        {slipHref && (
          <Link href={slipHref} className={buttonClass("ghost", "sm")}>
            Payslip
          </Link>
        )}
      </TD>
    </TR>
  );
}

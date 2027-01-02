"use client";

import Link from "next/link";
import { useState, useSyncExternalStore } from "react";
import { createPortal, flushSync } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { ArrowLeft, Printer } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { amountInWords, formatAmount, formatDays, monthLabel, usePayroll, usePeopleCall, type PayslipResponse } from "@/lib/hr";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, PayrollPage } from "@/components/hr/shared";

const subscribe = () => () => {};

/** One employee's payslip for a month, as it prints. The Print button counts a copy, then opens the print dialog. */
export function PayslipView({ runId, employeeId }: { runId: string; employeeId: string }) {
  const { href } = useCompany();
  const doc = usePayroll<PayslipResponse>(`payslips/${runId}/${employeeId}`);
  const { call, refresh } = usePeopleCall("payroll");
  const [, setPrinted] = useState(0);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);
  const print = useMutation({
    mutationFn: () => call<{ printCount: number }>(`payslips/${runId}/${employeeId}/print`, "POST"),
    onSuccess: ({ printCount }) => {
      flushSync(() => setPrinted(printCount));
      window.print();
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const d = doc.data;

  return (
    <PayrollPage resource="payroll.payslip" title={d ? `Payslip ${d.payslip.employee.name}, ${monthLabel(d.run.month)}` : "Payslip"} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap gap-1">
          <Link href={href("payroll/payslips")} className={buttonClass("ghost", "sm")}>
            <ArrowLeft />
            All payslips
          </Link>
          {d && (
            <Link href={href(`payroll/runs/${runId}`)} className={buttonClass("ghost", "sm")}>
              Payroll run
            </Link>
          )}
        </div>
        {d?.can.print && (
          <Button onClick={() => print.mutate()} loading={print.isPending}>
            <Printer />
            Print
          </Button>
        )}
      </div>
      <Loaded query={doc} rows={10}>
        {(p) => (
          <>
            {p.run.status !== "approved" && (
              <Alert className="mx-auto mb-4 max-w-[210mm]" title={p.run.status === "draft" ? "The payroll is still a draft" : "The payroll is cancelled"}>
                The payslip prints marked as such. Figures may change until the payroll is approved.
              </Alert>
            )}
            <div className="mx-auto max-w-[210mm] overflow-x-auto rounded-sm shadow-lg ring-1 ring-black/5">
              <PaperPayslip d={p} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <PaperPayslip d={p} />
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </PayrollPage>
  );
}

function PaperPayslip({ d }: { d: PayslipResponse }) {
  const s = d.payslip;
  const e = s.employee;
  const approved = d.run.status === "approved";
  const earnings: [string, string][] = [
    ["Basic", s.basic],
    ["House rent allowance", s.hra],
    ["Special allowance", s.special],
    ["Other earnings", s.otherEarnings],
  ];
  const deductions: [string, string][] = [
    ["Provident fund", s.pfEmployee],
    ["ESI", s.esiEmployee],
    [s.ptStateName ? `Professional tax (${s.ptStateName})` : "Professional tax", s.pt],
    ["Income tax (TDS)", s.tds],
    ["Other deductions", s.otherDeductions],
    ["Shortage recovery", s.recoveryDeduction],
  ];
  const rows = Math.max(earnings.length, deductions.length);
  const td = "border border-neutral-300 px-2 py-1";
  const info: [string, string | undefined][] = [
    ["Employee code", e.code],
    ["Designation", e.designation],
    ["Department", e.department],
    ["Date of joining", e.joiningDate ? formatDate(e.joiningDate) : ""],
    ["PAN", e.pan],
    ["UAN", e.uan],
    ["ESI number", e.esiNo],
    ["Bank", [e.bankName, e.bankAccount && `A/c ${e.bankAccount}`, e.ifsc].filter(Boolean).join(", ")],
  ];

  return (
    <article className="relative min-w-[190mm] bg-white p-[10mm] font-sans text-[9.5pt] leading-snug text-neutral-900">
      {!approved && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden" aria-hidden>
          <span className="-rotate-30 text-[64pt] font-bold uppercase tracking-widest text-neutral-200">{d.run.status === "draft" ? "Draft" : "Cancelled"}</span>
        </div>
      )}
      <div className="relative">
        <header className="border-b-2 border-neutral-800 pb-3 text-center">
          <h1 className="text-[15pt] font-bold leading-tight">{d.company.name}</h1>
          {d.company.address && <p className="mt-0.5 text-neutral-700">{d.company.address}</p>}
          <p className="mt-2 text-[12pt] font-semibold uppercase tracking-wide">Payslip for {monthLabel(d.run.month)}</p>
        </header>

        <section className="grid grid-cols-2 gap-x-8 border-b border-neutral-300 py-3">
          <div>
            <p className="text-[11pt] font-semibold">{e.name}</p>
            <dl className="mt-1 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-0.5">
              {info.slice(0, 4).map(([k, v]) => (
                <Row key={k} k={k} v={v} />
              ))}
            </dl>
          </div>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] content-start gap-x-3 gap-y-0.5">
            {info.slice(4).map(([k, v]) => (
              <Row key={k} k={k} v={v} />
            ))}
            <Row k="Payroll" v={d.run.number ?? "Draft"} />
          </dl>
        </section>

        <section className="grid grid-cols-4 border-b border-neutral-300 py-2 text-center">
          <Days label="Days in month" v={String(s.daysInMonth)} />
          <Days label="Days employed" v={formatDays(s.employedDays)} />
          <Days label="Loss of pay days" v={formatDays(s.lopDays)} />
          <Days label="Paid days" v={formatDays(s.paidDays)} />
        </section>

        <table className="mt-3 w-full border-collapse">
          <thead>
            <tr className="bg-neutral-100">
              <th className={`${td} text-left`}>Earnings</th>
              <th className={`${td} w-[25%] text-right`}>Amount (₹)</th>
              <th className={`${td} text-left`}>Deductions</th>
              <th className={`${td} w-[25%] text-right`}>Amount (₹)</th>
            </tr>
          </thead>
          <tbody>
            {Array.from({ length: rows }, (_, i) => (
              <tr key={i}>
                <td className={td}>{earnings[i]?.[0]}</td>
                <td className={`${td} text-right tabular-nums`}>{earnings[i] && formatAmount(earnings[i][1])}</td>
                <td className={td}>{deductions[i]?.[0]}</td>
                <td className={`${td} text-right tabular-nums`}>{deductions[i] && formatAmount(deductions[i][1])}</td>
              </tr>
            ))}
            <tr className="font-semibold">
              <td className={td}>Gross earnings</td>
              <td className={`${td} text-right tabular-nums`}>{formatAmount(s.gross)}</td>
              <td className={td}>Total deductions</td>
              <td className={`${td} text-right tabular-nums`}>{formatAmount(s.totalDeductions)}</td>
            </tr>
          </tbody>
        </table>

        <div className="mt-3 flex items-baseline justify-between border border-neutral-800 px-3 py-2">
          <span className="text-[11pt] font-semibold">Net pay</span>
          <span className="text-[13pt] font-bold tabular-nums">₹{formatAmount(s.net)}</span>
        </div>
        <p className="mt-1 text-[8.5pt] italic">{amountInWords(s.net)}</p>

        {s.taxCalc?.regime && <TaxEstimate c={s.taxCalc} td={td} />}

        <p className="mt-4 text-[8pt] text-neutral-600">
          Employer contributions, not part of net pay: provident fund ₹{formatAmount(s.pfEmployer)}, ESI ₹{formatAmount(s.esiEmployer)}. Paid on{" "}
          {formatDate(d.run.payDate)}.
        </p>
        <p className="mt-6 text-center text-[8pt] text-neutral-500">This is a computer-generated payslip and needs no signature.</p>
      </div>
    </article>
  );
}

function TaxEstimate({ c, td }: { c: NonNullable<PayslipResponse["payslip"]["taxCalc"]>; td: string }) {
  const lines: [string, string | undefined][] = [
    ["Salary for the year (paid, this month and months left)", c.salary],
    ["Standard deduction", c.standardDeduction],
    ...(c.regime === "old" ? ([["Deductions declared and professional tax", c.deductions]] as [string, string | undefined][]) : []),
    ["Taxable income", c.taxable],
    ["Tax on the slabs", c.tax],
    ["Rebate (section 87A)", c.rebate],
    ["Surcharge", c.surcharge],
    ["Health and education cess", c.cess],
    ["Tax for the year", c.annual],
    ["TDS already deducted this year", c.paid],
  ];
  return (
    <table className="mt-3 w-full border-collapse text-[8.5pt]">
      <thead>
        <tr className="bg-neutral-100">
          <th className={`${td} text-left`}>
            Income tax estimate, {c.regime === "old" ? "old" : "new"} regime, financial year {c.fy}
          </th>
          <th className={`${td} w-[25%] text-right`}>Amount (₹)</th>
        </tr>
      </thead>
      <tbody>
        {lines
          .filter(([k, v]) => v !== undefined && !(Number(v) === 0 && (k.startsWith("Rebate") || k === "Surcharge")))
          .map(([k, v]) => (
            <tr key={k}>
              <td className={td}>{k}</td>
              <td className={`${td} text-right tabular-nums`}>{formatAmount(v ?? "0")}</td>
            </tr>
          ))}
        <tr className="font-semibold">
          <td className={td}>
            TDS this month: what is left, over this month and {c.monthsLeft ?? 0} more
          </td>
          <td className={`${td} text-right tabular-nums`}>{formatAmount(c.monthly ?? "0")}</td>
        </tr>
      </tbody>
    </table>
  );
}

function Row({ k, v }: { k: string; v: string | undefined }) {
  return (
    <>
      <dt className="text-neutral-500">{k}</dt>
      <dd>{v || "—"}</dd>
    </>
  );
}

function Days({ label, v }: { label: string; v: string }) {
  return (
    <div>
      <p className="text-[8pt] uppercase tracking-wide text-neutral-500">{label}</p>
      <p className="font-semibold tabular-nums">{v}</p>
    </div>
  );
}

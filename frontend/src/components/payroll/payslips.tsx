"use client";

import Link from "next/link";
import { useState } from "react";
import { FileText, Search } from "lucide-react";
import { formatAmount, formatDays, lastMonth, monthLabel, usePayroll, type PayslipsResponse } from "@/lib/hr";
import { cn } from "@/lib/utils";
import { buttonClass } from "@/components/ui/button";
import { EmptyState, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { BranchFilter, Loaded, PayrollPage, useDebounced } from "@/components/hr/shared";

export function PayslipsView() {
  const { href } = useCompany();
  const [month, setMonth] = useState(lastMonth());
  const [branch, setBranch] = useState("");
  const [search, setSearch] = useState("");
  const q = useDebounced(search.trim());
  const list = usePayroll<PayslipsResponse>(`payslips?${new URLSearchParams({ month, branch, q })}`, { keepPrevious: true });

  return (
    <PayrollPage resource="payroll.payslip" title="Payslips" description="Every employee's payslip from draft and approved payroll runs, ready to view and print.">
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
          <Input type="month" aria-label="Month" className="h-9 w-44" value={month} onChange={(e) => setMonth(e.target.value)} />
          <BranchFilter branches={list.data?.branches} value={branch} onChange={setBranch} />
        </div>
        <Loaded query={list} rows={6}>
          {(data) =>
            data.payslips.length === 0 ? (
              <EmptyState icon={<FileText />} title={month ? `No payslips for ${monthLabel(month)}` : "No payslips yet"}>
                Payslips appear here once a payroll run is made for the month.
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      <TH>Employee</TH>
                      <TH>Month</TH>
                      <TH className="text-right">Paid days</TH>
                      <TH className="text-right">Gross</TH>
                      <TH className="text-right">Deductions</TH>
                      <TH className="text-right">Net pay</TH>
                      <TH className="w-px">
                        <span className="sr-only">Open</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {data.payslips.map((p) => (
                      <TR key={`${p.runId}-${p.employeeId}`}>
                        <TD>
                          <div className="font-medium">{p.name}</div>
                          <div className="text-[0.75rem] text-muted-foreground">
                            <code>{p.code}</code> · {p.branch}
                          </div>
                        </TD>
                        <TD>
                          {monthLabel(p.month)}
                          {p.runStatus === "draft" && (
                            <div>
                              <Badge tone="warning">Draft</Badge>
                            </div>
                          )}
                        </TD>
                        <TD className="text-right tabular-nums">{formatDays(p.paidDays)}</TD>
                        <TD className="text-right tabular-nums">{formatAmount(p.gross)}</TD>
                        <TD className="text-right tabular-nums">{formatAmount(p.totalDeductions)}</TD>
                        <TD className="text-right font-semibold tabular-nums">{formatAmount(p.net)}</TD>
                        <TD>
                          <Link href={href(`payroll/payslips/${p.runId}/${p.employeeId}`)} className={buttonClass("ghost", "sm")}>
                            View
                          </Link>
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
    </PayrollPage>
  );
}

"use client";

import { formatAmount } from "@/lib/documents";
import { useReport } from "@/lib/reports";
import { Card } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, ReportFilters, ReportsPage, useReportParams } from "./shared";

/*
 * Duet D3, Advanced Reporting: the month-by-month MIS. Sales and purchase taxable value, less
 * notes, and the trading spread between them. Each side follows its own report right, so a column
 * the user may not see says so instead of showing a figure.
 */

export type MisResponse = {
  from: string;
  to: string;
  sales: boolean;
  purchase: boolean;
  months: { month: string; label: string; salesTaxable: string | null; salesDocs: number | null; purchaseTaxable: string | null; purchaseDocs: number | null; spread: string | null }[];
  topCustomers?: { code: string; name: string; taxable: string }[];
  topItems?: { code: string; name: string; taxable: string }[];
};

const NO_RIGHT = "Not in your rights";

export function MisReportView() {
  const { branchId, company } = useCompany();
  const { get, set } = useReportParams();
  const query = new URLSearchParams();
  if (get("from")) query.set("from", get("from"));
  if (get("to")) query.set("to", get("to"));
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const res = useReport<MisResponse>(`mis${query.size ? `?${query}` : ""}`);
  const d = res.data;
  return (
    <ReportsPage resource="reports.sales" title="MIS by month" description="Sales and purchases by month, less notes, and the spread between them." crumbs={[{ label: "MIS by month" }]}>
      <ReportFilters period values={{ from: d?.from, to: d?.to }} get={get} set={set} branches={company.branches} canPrint exportPath="" />
      <Loaded query={res} rows={6}>
        {(m) => (
          <div className="space-y-6">
            <Card className="overflow-x-auto">
              <div className="border-b px-5 py-4">
                <h2 className="text-base font-semibold">From {formatDate(m.from)} to {formatDate(m.to)}</h2>
                <p className="text-[0.8125rem] text-muted-foreground">Spread is sales less purchases at taxable value. It is not gross profit: stock on hand is not valued here.</p>
              </div>
              <table className="w-full text-sm">
                <thead>
                  <tr className="text-left text-muted-foreground">
                    <th className="px-5 py-2">Month</th><th className="px-3 py-2 text-right">Sales</th><th className="px-3 py-2 text-right">Invoices</th>
                    <th className="px-3 py-2 text-right">Purchases</th><th className="px-3 py-2 text-right">Bills</th><th className="px-5 py-2 text-right">Spread</th>
                  </tr>
                </thead>
                <tbody>
                  {m.months.map((r) => (
                    <tr key={r.month} data-month={r.month} className="border-t">
                      <td className="px-5 py-2">{r.label}</td>
                      <td className="px-3 py-2 text-right tabular-nums">{r.salesTaxable === null ? NO_RIGHT : formatAmount(r.salesTaxable)}</td>
                      <td className="px-3 py-2 text-right tabular-nums">{r.salesDocs ?? ""}</td>
                      <td className="px-3 py-2 text-right tabular-nums">{r.purchaseTaxable === null ? NO_RIGHT : formatAmount(r.purchaseTaxable)}</td>
                      <td className="px-3 py-2 text-right tabular-nums">{r.purchaseDocs ?? ""}</td>
                      <td className="px-5 py-2 text-right tabular-nums font-medium">{r.spread === null ? "" : formatAmount(r.spread)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </Card>
            {m.sales && (
              <div className="grid gap-4 sm:grid-cols-2">
                <Top title="Top customers" rows={m.topCustomers ?? []} />
                <Top title="Top items" rows={m.topItems ?? []} />
              </div>
            )}
          </div>
        )}
      </Loaded>
    </ReportsPage>
  );
}

function Top({ title, rows }: { title: string; rows: { code: string; name: string; taxable: string }[] }) {
  return (
    <Card className="p-4">
      <h2 className="mb-2 text-base font-semibold">{title}</h2>
      {rows.length === 0 ? <p className="text-sm text-muted-foreground">No sales in these dates.</p> : rows.map((r) => (
        <div key={r.code + r.name} className="flex justify-between text-sm"><span>{r.name}</span><span className="tabular-nums">₹{formatAmount(r.taxable)}</span></div>
      ))}
    </Card>
  );
}

"use client";

import Link from "next/link";
import { formatAmount } from "@/lib/documents";
import { formatQty } from "@/lib/inventory";
import { useReport, type Summary, type SummaryKind, type SummaryResponse } from "@/lib/reports";
import { cn } from "@/lib/utils";
import { Card } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import {
  Empty,
  formatDate,
  Loaded,
  numCls,
  PrintCopy,
  ReportFilters,
  ReportsPage,
  Segmented,
  tableCls,
  thCls,
  useBranchName,
  useReportParams,
} from "./shared";

const COPY: Record<SummaryKind, { title: string; resource: string; description: string; party: string; docs: string; docPath: string; noun: string }> = {
  sales: {
    title: "Sales reports",
    resource: "reports.sales",
    description: "Approved sales invoices less approved credit notes, added up by customer, item, branch, type of business or month. A note counts on its own date. Drafts and cancelled documents are left out.",
    party: "customer",
    docs: "Invoices",
    docPath: "sales/invoices",
    noun: "sales",
  },
  purchase: {
    title: "Purchase reports",
    resource: "reports.purchase",
    description: "Approved purchase bills less approved debit notes, added up by supplier, item, branch, type of business or month. A note counts on its own date. Drafts and cancelled documents are left out.",
    party: "supplier",
    docs: "Bills",
    docPath: "purchase/bills",
    noun: "purchases",
  },
};

const GROUP_LABELS: Record<string, string> = {
  customer: "Customer",
  supplier: "Supplier",
  item: "Item",
  branch: "Branch",
  type: "Type of business",
  month: "Month",
};

/** Sales or purchases over a period, broken down one way. */
export function SummaryReportView({ kind }: { kind: SummaryKind }) {
  const { branchId } = useCompany();
  const { get, set } = useReportParams();
  const copy = COPY[kind];
  const groupBy = get("groupBy") || copy.party;
  const query = new URLSearchParams({ groupBy });
  if (get("from")) query.set("from", get("from"));
  if (get("to")) query.set("to", get("to"));
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const res = useReport<SummaryResponse>(`${kind}?${query}`);
  const d = res.data;
  const branchName = useBranchName(get, d?.branches);
  const groupings = d?.report.groupings ?? [copy.party, "item", "branch", "type", "month"];

  return (
    <ReportsPage resource={copy.resource} title={copy.title} description={copy.description} crumbs={[{ label: copy.title }]}>
      <Segmented<string>
        label="Break down by"
        className="mb-4"
        value={groupBy}
        onChange={(v) => set({ groupBy: v === copy.party ? "" : v })}
        options={groupings.map((g) => ({ value: g, label: GROUP_LABELS[g] ?? g }))}
      />
      <ReportFilters
        period
        values={{ from: d?.report.from, to: d?.report.to }}
        get={get}
        set={set}
        branches={d?.branches ?? []}
        canPrint={d?.can.print}
        canDownload={d?.can.download}
        exportPath={`reports/${kind}/export?${query}`}
      />
      <Loaded query={res} rows={10}>
        {(data) => {
          const r = data.report;
          const title = `${kind === "sales" ? "Sales" : "Purchases"} by ${(GROUP_LABELS[r.groupBy] ?? r.groupBy).toLowerCase()}`;
          const subtitle = `From ${formatDate(r.from)} to ${formatDate(r.to)} · ${branchName}`;
          return (
            <>
              <div className="mb-6 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
                <Figure label={copy.docs} value={String(r.documents)} />
                <Figure label={r.noteLabel} value={`₹${formatAmount(r.notesTotal)}`} note={`${r.notes} ${r.notes === 1 ? "note" : "notes"}, taken off`} />
                <Figure label="Net taxable value" value={`₹${formatAmount(r.taxable)}`} />
                <Figure label={kind === "sales" ? "Net sales, with GST" : "Net purchases, with GST"} value={`₹${formatAmount(r.total)}`} />
              </div>
              <Card className={cn("overflow-hidden", res.isPlaceholderData && "opacity-60 transition-opacity")}>
                <div className="border-b px-5 py-4">
                  <h2 className="text-base font-semibold">{title}</h2>
                  <p className="text-[0.8125rem] text-muted-foreground">{subtitle}</p>
                </div>
                <SummaryTable r={r} kind={kind} data={data} />
              </Card>
              {r.groupBy === "item" && (
                <p className="mt-3 text-[0.8125rem] text-muted-foreground">
                  Item rows add up the lines of each {kind === "sales" ? "invoice" : "bill"}, less the lines of the notes (a note for a price difference takes off value, not quantity); the total below them is of the documents, so it includes their rupee round-off.
                </p>
              )}
              <PrintCopy title={title} subtitle={subtitle}>
                <SummaryTable r={r} kind={kind} data={data} print />
              </PrintCopy>
            </>
          );
        }}
      </Loaded>
    </ReportsPage>
  );
}

function Figure({ label, value, note }: { label: string; value: string; note?: string }) {
  return (
    <Card className="p-4">
      <p className="text-[0.8125rem] text-muted-foreground">{label}</p>
      <p className="mt-1 text-xl font-semibold tabular-nums">{value}</p>
      {note && <p className="text-[0.75rem] text-muted-foreground">{note}</p>}
    </Card>
  );
}

function SummaryTable({ r, kind, data, print = false }: { r: Summary; kind: SummaryKind; data: SummaryResponse; print?: boolean }) {
  const { href } = useCompany();
  const copy = COPY[kind];
  const byItem = r.groupBy === "item";
  if (r.rows.length === 0) return <Empty>No approved {copy.noun} in this period.</Empty>;

  // A customer or supplier row opens their approved documents for the same dates.
  const docsLink = (row: Summary["rows"][number]) => {
    if (print || !data.can.documents || r.groupBy !== copy.party) return undefined;
    const p = new URLSearchParams({ status: "posted", q: row.name, from: r.from, to: r.to });
    if (data.branch) p.set("branch", data.branch);
    return href(`${copy.docPath}?${p}`);
  };

  return (
    <div className="overflow-x-auto">
      <table className={tableCls(print)}>
        <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className={cn(thCls, "pl-5")}>{GROUP_LABELS[r.groupBy] ?? r.groupBy}</th>
            {byItem && <th className={cn(thCls, "text-right")}>Quantity</th>}
            <th className={cn(thCls, "text-right")}>{copy.docs}</th>
            <th className={cn(thCls, "text-right")}>Notes</th>
            <th className={cn(thCls, "text-right")}>Taxable value</th>
            <th className={cn(thCls, "text-right")}>GST</th>
            <th className={cn(thCls, "pr-5 text-right")}>Total</th>
          </tr>
        </thead>
        <tbody>
          {r.rows.map((row) => {
            const to = docsLink(row);
            return (
              <tr key={row.key || "none"} className="border-t">
                <td className="py-2 pl-5 pr-3">
                  {row.code && r.groupBy !== "month" && <span className="mr-2 font-mono text-[0.75rem] text-muted-foreground">{row.code}</span>}
                  {to ? (
                    <Link href={to} className="hover:underline">
                      {row.name}
                    </Link>
                  ) : (
                    <span className={cn(!row.key && "italic text-muted-foreground")}>{row.name}</span>
                  )}
                </td>
                {byItem && (
                  <td className={numCls}>
                    {formatQty(row.quantity)} {row.unit && <span className="text-[0.75rem] text-muted-foreground">{row.unit}</span>}
                  </td>
                )}
                <td className={numCls}>{row.documents}</td>
                <td className={cn(numCls, !row.notes && "text-muted-foreground")}>{row.notes || "—"}</td>
                <td className={numCls}>{formatAmount(row.taxable)}</td>
                <td className={numCls}>{formatAmount(row.tax)}</td>
                <td className={cn(numCls, "pr-5 font-medium")}>{formatAmount(row.total)}</td>
              </tr>
            );
          })}
        </tbody>
        <tfoot>
          <tr className="border-t-2 border-foreground/30 font-semibold">
            <td className="py-2.5 pl-5 pr-3">Total</td>
            {byItem && <td />}
            <td className={numCls}>{r.documents}</td>
            <td className={numCls}>{r.notes}</td>
            <td className={numCls}>{formatAmount(r.taxable)}</td>
            <td className={numCls}>{formatAmount(r.tax)}</td>
            <td className={cn(numCls, "pr-5")}>{formatAmount(r.total)}</td>
          </tr>
        </tfoot>
      </table>
    </div>
  );
}

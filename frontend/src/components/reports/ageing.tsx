"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Download, Printer, RotateCcw, X } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { fieldErrors } from "@/components/admin/shared";
import { downloadFile, formatAmount } from "@/lib/documents";
import { useReport, type DueReport, type DueResponse, type DueSide } from "@/lib/reports";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/controls";
import { Alert, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { Empty, formatDate, Loaded, numCls, PrintCopy, ReportScope, ReportsPage, tableCls, thCls, useBranchName, useReportParams } from "./shared";

/** The default buckets' last days (COMMON-05, Rajan's decision 4): 1-15 … 91-180, then 181+. */
export const DEFAULT_BUCKETS = "15,30,45,60,90,180";

const COPY: Record<DueSide, { title: string; resource: string; description: string; party: string; advance: string }> = {
  receivable: {
    title: "Receivable ageing",
    resource: "reports.sales",
    description:
      "What customers owe on approved invoices, by days overdue counted from each invoice's due date. Money received but not set against an invoice is shown apart as an advance. Customers and suppliers are never netted.",
    party: "Customer",
    advance: "Received, not set against an invoice",
  },
  payable: {
    title: "Payable ageing",
    resource: "reports.purchase",
    description:
      "What is owed to suppliers on approved bills, by days overdue counted from each bill's due date. Money paid but not set against a bill is shown apart as an advance. Suppliers and customers are never netted.",
    party: "Supplier",
    advance: "Paid, not set against a bill",
  },
};

/**
 * Receivable or payable ageing as on a chosen date, today by default. Buckets set here last only while the page is open: they
 * are kept in the page, not the address or any setting, so the next visit shows the default again.
 */
export function DueReportView({ side }: { side: DueSide }) {
  const { companyId, branchId } = useCompany();
  const { get, set } = useReportParams();
  const copy = COPY[side];
  const [bucketText, setBucketText] = useState(DEFAULT_BUCKETS);
  const [buckets, setBuckets] = useState(DEFAULT_BUCKETS);
  const [party, setParty] = useState<string | null>(null);
  const [asOf, setAsOf] = useState("");
  const query = new URLSearchParams();
  if (buckets !== DEFAULT_BUCKETS) query.set("buckets", buckets);
  if (asOf) query.set("asOf", asOf);
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const detail = new URLSearchParams(query);
  if (party) detail.set("party", party);
  const res = useReport<DueResponse>(`${side}-ageing?${detail}`);
  const errors = fieldErrors(res.error);
  const d = res.data;
  const branchName = useBranchName(get, d?.branches);
  const exportCsv = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/reports/${side}-ageing/export?${query}`, branchId),
    onError: (e) => toast.error(errorMessage(e)),
  });
  const branches = d?.branches ?? [];

  return (
    <ReportsPage resource={copy.resource} title={copy.title} description={copy.description} crumbs={[{ label: copy.title }]}>
      <Card className="mb-6 flex flex-wrap items-center gap-2 p-4 print:hidden">
        <ReportScope get={get} branches={branches} />
        <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground" htmlFor="due-as-of">
          As on
        </label>
        <Input
          id="due-as-of"
          type="date"
          className="h-9 w-40"
          value={asOf}
          max={d?.today}
          aria-invalid={!!errors.asOf}
          onChange={(e) => setAsOf(e.target.value)}
        />
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            setBuckets(bucketText.replace(/\s+/g, ""));
          }}
        >
          <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground" htmlFor="due-buckets">
            Buckets, last day of each
          </label>
          <Input
            id="due-buckets"
            className="h-9 w-56 font-mono"
            value={bucketText}
            aria-invalid={!!errors.buckets}
            onChange={(e) => setBucketText(e.target.value)}
          />
          <Button type="submit" variant="outline" size="sm">
            Apply
          </Button>
          {buckets !== DEFAULT_BUCKETS && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => {
                setBucketText(DEFAULT_BUCKETS);
                setBuckets(DEFAULT_BUCKETS);
              }}
            >
              <RotateCcw />
              Default buckets
            </Button>
          )}
        </form>
        {!branchId && branches.length > 1 && (
          <Select aria-label="Branch" className="w-44 [&_select]:h-9" value={get("branch")} onChange={(e) => set({ branch: e.target.value })}>
            <option value="">All branches</option>
            {branches.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </Select>
        )}
        {get("branch") && (
          <Button variant="ghost" size="sm" onClick={() => set({ branch: "" })}>
            <X />
            Clear
          </Button>
        )}
        <div className="ml-auto flex gap-2">
          {d?.can.print && (
            <Button variant="outline" onClick={() => window.print()}>
              <Printer />
              Print
            </Button>
          )}
          {d?.can.download && (
            <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
              <Download />
              Export
            </Button>
          )}
        </div>
        <p className="basis-full text-xs text-muted-foreground">
          Days overdue are counted from the due date. Buckets you set here last only while this page is open; the next visit shows the
          default (1-15, 16-30, 31-45, 46-60, 61-90, 91-180 and 181+ days).
        </p>
      </Card>
      {errors.buckets && <Alert tone="error">{errors.buckets}</Alert>}
      <Loaded query={res} rows={10}>
        {(data) => {
          const r = data.report;
          const subtitle = `As on ${formatDate(r.asOf)} · ${branchName}${r.defaultBuckets ? "" : " · buckets set for this view"}`;
          return (
            <>
              <Card className={cn("overflow-hidden", res.isPlaceholderData && "opacity-60 transition-opacity")}>
                <div className="border-b px-5 py-4">
                  <h2 className="text-base font-semibold">{copy.title}</h2>
                  <p className="text-[0.8125rem] text-muted-foreground">{subtitle}</p>
                </div>
                <DueTable r={r} side={side} party={party} onParty={setParty} />
              </Card>
              {party && r.bills && <BillsTable r={r} side={side} party={party} onClose={() => setParty(null)} />}
              <PrintCopy title={copy.title} subtitle={subtitle}>
                <DueTable r={r} side={side} print />
              </PrintCopy>
            </>
          );
        }}
      </Loaded>
    </ReportsPage>
  );
}

function DueTable({
  r,
  side,
  party,
  onParty,
  print = false,
}: {
  r: DueReport;
  side: DueSide;
  party?: string | null;
  onParty?: (id: string | null) => void;
  print?: boolean;
}) {
  const copy = COPY[side];
  if (r.rows.length === 0) return <Empty>Nothing is open as on this date.</Empty>;
  const money = (v: string) => (Number(v) === 0 ? <span className="text-muted-foreground">—</span> : formatAmount(v));
  return (
    <div className="overflow-x-auto">
      <table className={tableCls(print)}>
        <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className={cn(thCls, "pl-5")}>{copy.party}</th>
            <th className={cn(thCls, "text-right")}>Bills</th>
            <th className={cn(thCls, "text-right")}>Not due</th>
            {r.buckets.map((b) => (
              <th key={b.label} className={cn(thCls, "text-right")}>
                {b.label}
              </th>
            ))}
            <th className={cn(thCls, "text-right")}>Total due</th>
            <th className={cn(thCls, "pr-5 text-right")} title={copy.advance}>
              Advance
            </th>
          </tr>
        </thead>
        <tbody>
          {r.rows.map((row) => (
            <tr key={row.partyId} className={cn("border-t", party === row.partyId && "bg-muted/40")}>
              <td className="py-2 pl-5 pr-3">
                {row.code && <span className="mr-2 font-mono text-[0.75rem] text-muted-foreground">{row.code}</span>}
                {onParty && row.bills > 0 ? (
                  <button type="button" className="text-left hover:underline" onClick={() => onParty(party === row.partyId ? null : row.partyId)}>
                    {row.name}
                  </button>
                ) : (
                  row.name
                )}
              </td>
              <td className={numCls}>{row.bills}</td>
              <td className={numCls}>{money(row.notDue)}</td>
              {row.amounts.map((a, i) => (
                <td key={i} className={numCls}>
                  {money(a)}
                </td>
              ))}
              <td className={cn(numCls, "font-medium")}>{money(row.total)}</td>
              <td className={cn(numCls, "pr-5")}>{money(row.advance)}</td>
            </tr>
          ))}
        </tbody>
        <tfoot>
          <tr className="border-t-2 border-foreground/30 font-semibold">
            <td className="py-2.5 pl-5 pr-3">Total</td>
            <td className={numCls}>{r.totals.bills}</td>
            <td className={numCls}>{formatAmount(r.totals.notDue)}</td>
            {r.totals.amounts.map((a, i) => (
              <td key={i} className={numCls}>
                {formatAmount(a)}
              </td>
            ))}
            <td className={numCls}>{formatAmount(r.totals.total)}</td>
            <td className={cn(numCls, "pr-5")}>{formatAmount(r.totals.advance)}</td>
          </tr>
        </tfoot>
      </table>
    </div>
  );
}

function BillsTable({ r, side, party, onClose }: { r: DueReport; side: DueSide; party: string; onClose: () => void }) {
  const row = r.rows.find((x) => x.partyId === party);
  const bills = r.bills ?? [];
  return (
    <Card className="mt-6 overflow-hidden print:hidden">
      <div className="flex items-center justify-between border-b px-5 py-4">
        <div>
          <h2 className="text-base font-semibold">Open {side === "receivable" ? "invoices" : "bills"} of {row?.name ?? "this party"}</h2>
          <p className="text-[0.8125rem] text-muted-foreground">Oldest due date first.</p>
        </div>
        <Button variant="ghost" size="sm" onClick={onClose}>
          <X />
          Close
        </Button>
      </div>
      <div className="overflow-x-auto">
        <table className={tableCls(false)}>
          <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
            <tr>
              <th className={cn(thCls, "pl-5")}>Number</th>
              <th className={thCls}>Date</th>
              <th className={thCls}>Due</th>
              <th className={cn(thCls, "text-right")}>Amount</th>
              <th className={cn(thCls, "text-right")}>Paid or credited</th>
              <th className={cn(thCls, "text-right")}>Balance</th>
              <th className={cn(thCls, "text-right")}>Days overdue</th>
              <th className={cn(thCls, "pr-5")}>Bucket</th>
            </tr>
          </thead>
          <tbody>
            {bills.map((b) => (
              <tr key={b.id} className="border-t">
                <td className="py-2 pl-5 pr-3 font-mono text-[0.8125rem]">{b.number}</td>
                <td className="px-3 py-2">{formatDate(b.date)}</td>
                <td className="px-3 py-2">{formatDate(b.dueDate)}</td>
                <td className={numCls}>{formatAmount(b.amount)}</td>
                <td className={numCls}>{formatAmount(b.settled)}</td>
                <td className={cn(numCls, "font-medium")}>{formatAmount(b.balance)}</td>
                <td className={numCls}>{b.days > 0 ? b.days : "—"}</td>
                <td className="py-2 pl-3 pr-5">{b.bucket < 0 ? "Not due" : r.buckets[b.bucket]?.label}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {r.billsLimit && bills.length >= r.billsLimit && (
        <p className="border-t px-5 py-3 text-[0.8125rem] text-muted-foreground">Only the first {r.billsLimit} bills are shown.</p>
      )}
    </Card>
  );
}

"use client";

// DAYBOOK-01 (COMMON-05): every voucher posted on a day or over a period, of every type, day by day
// with each day's debit and credit. Documents that post nothing (quotations, sales and purchase
// orders) show in their own section, only behind the switch (Rajan's decision 2, 22 Dec 2026).

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useMutation } from "@tanstack/react-query";
import { BookOpen, Download, Undo2 } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile, formatAmount, useFinance, type DayBookOrder, type DayBookResponse } from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Card } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { FinancePage, formatDate, Loaded } from "./shared";
import { PeriodFilter } from "@/components/ui/period-filter";
import { indiaToday, resolvePeriod, type ResolvedPeriod } from "@/lib/period";

const ORDER_PATH: Record<DayBookOrder["kind"], string> = {
  quotation: "sales/quotations",
  sales_order: "sales/orders",
  purchase_order: "purchase/orders",
};

export function DayBookView() {
  const { companyId, branchId, href, company } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (key: string) => params.get(key) ?? "";

  const setParams = (next: Record<string, string>) => {
    const p = new URLSearchParams(params);
    for (const [key, v] of Object.entries(next)) {
      if (v) p.set(key, v);
      else p.delete(key);
    }
    router.replace(`${pathname}${p.size ? `?${p}` : ""}`, { scroll: false });
  };

  // The Day Book opens on today; the presets of the voucher lists (LIST-01) choose a longer period.
  const today = indiaToday();
  const chosen = !!(get("period") || get("from") || get("to"));
  const period: ResolvedPeriod = chosen
    ? resolvePeriod({ period: get("period"), fy: get("fy"), from: get("from"), to: get("to") }, company.fiscalYearStart, today)
    : { preset: "custom", from: today, to: today };
  const query = new URLSearchParams();
  if (period.from) query.set("from", period.from);
  if (period.to) query.set("to", period.to);
  for (const k of ["hideCancelled", "nonAccounting"]) if (get(k)) query.set(k, get(k));
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const book = useFinance<DayBookResponse>(`day-book?${query}`, { keepPrevious: true, enabled: !period.problem });

  const exportCsv = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/finance/day-book/export?${query}`, branchId),
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <FinancePage
      resource="finance.journal"
      title="Day Book"
      description="Every voucher posted to the books on a day or over a period, of every type, with each day's debit and credit."
      actions={
        book.data?.can.download && (
          <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
            <Download />
            Export
          </Button>
        )
      }
    >
      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center gap-3 border-b p-4">
          <PeriodFilter period={period} fyStart={company.fiscalYearStart} setParams={setParams} exclude={["all"]} />
          {!branchId && (book.data?.branches.length ?? 0) > 1 && (
            <Select aria-label="Branch" className="w-44 [&_select]:h-9" value={get("branch")} onChange={(e) => setParams({ branch: e.target.value })}>
              <option value="">All branches</option>
              {book.data?.branches.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </Select>
          )}
          <label className="flex items-center gap-2 text-[0.8125rem]">
            <input type="checkbox" checked={get("hideCancelled") === "1"} onChange={(e) => setParams({ hideCancelled: e.target.checked ? "1" : "" })} />
            Hide cancelled vouchers and their reversals
          </label>
          <label className="flex items-center gap-2 text-[0.8125rem]">
            <input type="checkbox" checked={get("nonAccounting") === "1"} onChange={(e) => setParams({ nonAccounting: e.target.checked ? "1" : "" })} />
            Show documents that post nothing
          </label>
          {chosen && (
            <Button variant="ghost" size="sm" onClick={() => setParams({ period: "", fy: "", from: "", to: "" })}>
              Today
            </Button>
          )}
        </div>
        <Loaded query={book} rows={8}>
          {({ report }) => (
            <div className={cn(book.isPlaceholderData && "opacity-60 transition-opacity")}>
              {report.limited && (
                <Alert tone="info" title="Only the first vouchers are shown" className="m-4">
                  <p>The period has more than {report.limit} vouchers. Choose a shorter period to see them all.</p>
                </Alert>
              )}
              {report.days.length === 0 ? (
                <EmptyState icon={<BookOpen />} title="No voucher was posted in this period" />
              ) : (
                <Table>
                  <THead>
                    <tr>
                      <TH>Number</TH>
                      <TH>Party</TH>
                      <TH>Narration</TH>
                      <TH>Branch</TH>
                      <TH className="text-right">Debit</TH>
                      <TH className="text-right">Credit</TH>
                    </tr>
                  </THead>
                  {report.days.map((day) => (
                    <tbody key={day.date} aria-label={`Vouchers of ${formatDate(day.date)}`}>
                      <tr className="bg-muted/40">
                        <TD colSpan={6} className="font-medium">
                          {formatDate(day.date)}
                        </TD>
                      </tr>
                      {day.entries.map((e) => (
                        <TR key={e.id} className={cn((e.status === "cancelled" || e.reversal) && "text-muted-foreground")}>
                          <TD className="whitespace-nowrap">
                            <Link href={href(`finance/journals/${e.id}`)} className="font-medium hover:underline">
                              {e.number}
                            </Link>
                            <div className="flex items-center gap-1 text-[0.75rem] text-muted-foreground">
                              {e.reversal && <Undo2 className="size-3" />}
                              {e.reversal ? `Reversal of a ${e.type.toLowerCase()}` : e.type}
                              {e.status === "cancelled" && " · Cancelled"}
                            </div>
                          </TD>
                          <TD className="text-[0.8125rem]">{e.party}</TD>
                          <TD className="max-w-md text-[0.8125rem]">
                            <span className="line-clamp-2">{e.narration}</span>
                          </TD>
                          <TD className="text-[0.8125rem]">{e.branch.name}</TD>
                          <TD className="text-right tabular-nums">{formatAmount(e.debit)}</TD>
                          <TD className="text-right tabular-nums">{formatAmount(e.credit)}</TD>
                        </TR>
                      ))}
                      <tr className="border-b">
                        <TD colSpan={4} className="text-right text-[0.8125rem] text-muted-foreground">
                          Day total
                        </TD>
                        <TD className="text-right font-medium tabular-nums">{formatAmount(day.debit)}</TD>
                        <TD className="text-right font-medium tabular-nums">{formatAmount(day.credit)}</TD>
                      </tr>
                    </tbody>
                  ))}
                  <tfoot>
                    <tr>
                      <TD colSpan={4} className="text-right font-medium">
                        Total of {report.entries} {report.entries === 1 ? "voucher" : "vouchers"}
                      </TD>
                      <TD className="text-right font-semibold tabular-nums">{formatAmount(report.debit)}</TD>
                      <TD className="text-right font-semibold tabular-nums">{formatAmount(report.credit)}</TD>
                    </tr>
                  </tfoot>
                </Table>
              )}
              {report.nonAccounting && (
                <section aria-label="Documents that post nothing" className="border-t p-4">
                  <h2 className="mb-1 font-medium">Documents that post nothing</h2>
                  <p className="mb-3 text-[0.8125rem] text-muted-foreground">
                    Approved quotations and orders of the period. They write nothing to the books, so they are not in the totals above.
                  </p>
                  {report.ordersLimited && (
                    <Alert tone="info" title="Only the first documents are shown" className="mb-3">
                      <p>The period has more than {report.ordersLimit} quotations and orders. Choose a shorter period to see them all.</p>
                    </Alert>
                  )}
                  {(report.orderKinds ?? []).length === 0 ? (
                    <p className="text-[0.8125rem] text-muted-foreground">You may not view quotations or orders.</p>
                  ) : (report.orders ?? []).length === 0 ? (
                    <p className="text-[0.8125rem] text-muted-foreground">None in this period.</p>
                  ) : (
                    <Table>
                      <THead>
                        <tr>
                          <TH>Date</TH>
                          <TH>Number</TH>
                          <TH>Type</TH>
                          <TH>Party</TH>
                          <TH>Branch</TH>
                          <TH className="text-right">Total</TH>
                        </tr>
                      </THead>
                      <tbody>
                        {report.orders?.map((o) => (
                          <TR key={o.id}>
                            <TD className="whitespace-nowrap tabular-nums">{formatDate(o.date)}</TD>
                            <TD>
                              <Link href={href(`${ORDER_PATH[o.kind]}/${o.id}`)} className="font-medium hover:underline">
                                {o.number}
                              </Link>
                            </TD>
                            <TD className="text-[0.8125rem]">{o.type}</TD>
                            <TD className="text-[0.8125rem]">{o.party}</TD>
                            <TD className="text-[0.8125rem]">{o.branch.name}</TD>
                            <TD className="text-right tabular-nums">{formatAmount(o.total)}</TD>
                          </TR>
                        ))}
                      </tbody>
                    </Table>
                  )}
                </section>
              )}
            </div>
          )}
        </Loaded>
      </Card>
    </FinancePage>
  );
}

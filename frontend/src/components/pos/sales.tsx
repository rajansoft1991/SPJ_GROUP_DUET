"use client";

import { QtyCell, QtyHead } from "@/components/documents/list-columns";
import Link from "next/link";
import { useState } from "react";
import { CreditCard, Search, ShoppingCart } from "lucide-react";
import {
  formatAmount,
  SALE_STATUS_LABEL,
  SALE_TONE,
  usePOS,
  type SalesResponse,
  type SaleStatus,
} from "@/lib/pos";
import { cn, formatDateTime } from "@/lib/utils";
import { buttonClass } from "@/components/ui/button";
import { EmptyState, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { PeriodFilter, usePeriod } from "@/components/ui/period-filter";
import { Badge } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import {
  BranchFilter,
  Loaded,
  Pager,
  payments,
  POSPage,
  Segmented,
  useDebounced,
} from "./shared";
import { SessionsLink } from "./sessions";

export function SalesView() {
  const { href, company } = useCompany();
  const [status, setStatus] = useState<"" | SaleStatus>("");
  const [branch, setBranch] = useState("");
  const [search, setSearch] = useState("");
  const [periodParams, setPeriodParams] = useState<Record<string, string>>({});
  const [page, setPage] = useState(1);
  const period = usePeriod(
    (k) => periodParams[k] ?? "",
    company.fiscalYearStart,
  );
  const { from, to } = period;
  const q = useDebounced(search.trim(), 250);
  const list = usePOS<SalesResponse>(
    `sales?${new URLSearchParams({ status, branch, q, from, to, page: String(page) })}`,
    { keepPrevious: true },
  );
  const counts = list.data?.counts ?? {};
  const reset = () => setPage(1);
  const setParams = (next: Record<string, string>) => (
    setPeriodParams((p) => ({ ...p, ...next })),
    reset()
  );

  return (
    <POSPage
      resource="pos.sale"
      title="POS sales"
      description="Bills made at the store counters. Prices at the counter include GST; each bill takes the goods out of stock and is posted to the books when it is saved."
      actions={
        <>
          <SessionsLink />
          {list.data?.can.create && (
            <Link href={href("pos/sales/new")} className={buttonClass()}>
              <ShoppingCart />
              Bill at the counter
            </Link>
          )}
        </>
      }
    >
      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center gap-2 border-b p-4">
          <div className="relative min-w-56 flex-1">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              aria-label="Search"
              className="h-9 pl-8"
              placeholder="Search by bill number, customer or mobile"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                reset();
              }}
            />
          </div>
          <PeriodFilter
            period={period}
            fyStart={company.fiscalYearStart}
            setParams={setParams}
          />
          <BranchFilter
            branches={list.data?.branches}
            value={branch}
            onChange={(v) => (setBranch(v), reset())}
          />
          <Segmented
            label="Status"
            value={status}
            onChange={(v) => (setStatus(v), reset())}
            options={[
              {
                value: "",
                label: `All ${(counts.posted ?? 0) + (counts.cancelled ?? 0)}`,
              },
              { value: "posted", label: `Paid ${counts.posted ?? 0}` },
              {
                value: "cancelled",
                label: `Cancelled ${counts.cancelled ?? 0}`,
              },
            ]}
          />
        </div>
        <Loaded query={list} rows={6}>
          {(data) =>
            data.sales.length === 0 ? (
              <EmptyState
                icon={<CreditCard />}
                title="No counter sales here yet"
              >
                {data.can.create &&
                  "Open a cash session and start billing at the counter."}
              </EmptyState>
            ) : (
              <div
                className={cn(
                  list.isPlaceholderData && "opacity-60 transition-opacity",
                )}
              >
                <Table>
                  <THead>
                    <tr>
                      <TH>Bill</TH>
                      <TH>Time</TH>
                      <TH>Customer</TH>
                      <TH>Store</TH>
                      <TH>Paid by</TH>
                      <TH className="text-right">Total</TH>
                      <TH>Status</TH>
                      <QtyHead />
                    </tr>
                  </THead>
                  <tbody>
                    {data.sales.map((x) => (
                      <TR key={x.id}>
                        <TD>
                          <Link
                            href={href(`pos/sales/${x.id}`)}
                            className="font-medium text-primary hover:underline"
                          >
                            {x.number}
                          </Link>
                          <div className="text-[0.75rem] text-muted-foreground">
                            {x.items} item{x.items === 1 ? "" : "s"} ·{" "}
                            {x.sessionNo}
                          </div>
                        </TD>
                        <TD className="whitespace-nowrap">
                          {formatDateTime(x.createdAt)}
                        </TD>
                        <TD>
                          {x.customerName || (
                            <span className="text-muted-foreground">
                              Walk-in
                            </span>
                          )}
                          {x.customerPhone && (
                            <div className="text-[0.75rem] text-muted-foreground">
                              {x.customerPhone}
                            </div>
                          )}
                        </TD>
                        <TD>{x.branch}</TD>
                        <TD className="text-[0.8125rem]">
                          {payments(x, formatAmount)}
                        </TD>
                        <TD
                          className={cn(
                            "text-right tabular-nums",
                            x.status === "cancelled" &&
                              "text-muted-foreground line-through",
                          )}
                        >
                          {formatAmount(x.total)}
                        </TD>
                        <TD>
                          <Badge tone={SALE_TONE[x.status]}>
                            {SALE_STATUS_LABEL[x.status]}
                          </Badge>
                        </TD>
                        <QtyCell quantity={x.quantity} />
                      </TR>
                    ))}
                  </tbody>
                  <tfoot>
                    <tr className="border-t bg-muted/30">
                      <td
                        colSpan={5}
                        className="px-4 py-2 text-right text-sm text-muted-foreground"
                      >
                        Paid bills matching the filters
                      </td>
                      <td className="px-4 py-2 text-right text-sm font-semibold tabular-nums">
                        ₹{formatAmount(data.amount)}
                      </td>
                      <td />
                    </tr>
                  </tfoot>
                </Table>
                <Pager
                  page={data.page}
                  pageSize={data.pageSize}
                  total={data.total}
                  onPage={setPage}
                />
              </div>
            )
          }
        </Loaded>
      </Card>
    </POSPage>
  );
}

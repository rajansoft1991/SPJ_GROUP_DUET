"use client";

import { ChangedCell, ChangedHead } from "@/components/documents/list-columns";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Download,
  HandCoins,
  Plus,
  Search,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import {
  downloadFile,
  KIND_LABEL,
  rupees,
  useFinance,
  type DocumentStatus,
  type PaymentKind,
  type PaymentsResponse,
} from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import {
  EmptyState,
  Select,
  Table,
  TD,
  TH,
  THead,
  TR,
} from "@/components/ui/controls";
import { Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import {
  FinancePage,
  formatDate,
  Loaded,
  Pager,
  Segmented,
  StatusBadge,
} from "./shared";
import { PeriodFilter, usePeriod } from "@/components/ui/period-filter";

type Tab = "" | DocumentStatus;
const SORTABLE = {
  number: "Number",
  date: "Date",
  party: "Party",
  amount: "Amount",
} as const;

export function PaymentsView() {
  const { companyId, company, branchId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (key: string) => params.get(key) ?? "";
  const status = get("status") as Tab;
  const kind = get("kind") as "" | PaymentKind;
  const sort = get("sort") || "-date";
  const page = Number(get("page")) || 1;
  const [search, setSearch] = useState(get("q"));
  const timer = useRef<number | undefined>(undefined);

  const setParams = (next: Record<string, string>, keepPage = false) => {
    const p = new URLSearchParams(params);
    for (const [key, v] of Object.entries(next)) {
      if (v) p.set(key, v);
      else p.delete(key);
    }
    if (!keepPage) p.delete("page");
    router.replace(`${pathname}${p.size ? `?${p}` : ""}`, { scroll: false });
  };
  const onSearch = (v: string) => {
    setSearch(v);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setParams({ q: v.trim() }), 300);
  };

  const period = usePeriod(get, company.fiscalYearStart);
  const query = new URLSearchParams({
    status,
    kind,
    q: get("q"),
    from: period.from,
    to: period.to,
    sort,
    page: String(page),
  });
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useFinance<PaymentsResponse>(`payments?${query}`, {
    keepPrevious: true,
  });

  const exportCsv = useMutation({
    mutationFn: () => {
      const p = new URLSearchParams(query);
      p.delete("page");
      p.delete("sort");
      return downloadFile(
        `/c/${companyId}/finance/payments/export?${p}`,
        branchId,
      );
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  const filtered = !!(
    get("q") ||
    period.from ||
    period.to ||
    get("branch") ||
    kind
  );
  const counts = list.data?.counts;
  const totals = list.data?.totals;

  return (
    <FinancePage
      resource="finance.payment"
      title="Payments and receipts"
      description="Money received from customers and paid to suppliers, through cash or a bank account, and the invoices and bills it settles."
      actions={
        <>
          {list.data?.can.download && (
            <Button
              variant="outline"
              loading={exportCsv.isPending}
              onClick={() => exportCsv.mutate()}
            >
              <Download />
              Export
            </Button>
          )}
          {list.data?.can.create && (
            <>
              <Link
                href={href("finance/payments/new?kind=payment")}
                className={buttonClass("outline")}
              >
                <Plus />
                Pay a supplier
              </Link>
              <Link
                href={href("finance/payments/new?kind=receipt")}
                className={buttonClass("primary")}
              >
                <Plus />
                Record a receipt
              </Link>
            </>
          )}
        </>
      }
    >
      <div className="mb-4 flex flex-wrap items-end justify-between gap-3">
        <Segmented<Tab>
          label="Status"
          value={status}
          onChange={(v) => setParams({ status: v })}
          options={[
            { value: "", label: "All", count: counts?.all },
            { value: "draft", label: "Drafts", count: counts?.draft },
            { value: "posted", label: "Approved", count: counts?.posted },
            {
              value: "cancelled",
              label: "Cancelled",
              count: counts?.cancelled,
            },
          ]}
        />
        {totals && (
          <dl className="flex gap-6 text-sm">
            <div>
              <dt className="text-[0.75rem] text-muted-foreground">Received</dt>
              <dd className="font-semibold tabular-nums text-success">
                {rupees(totals.receipts)}
              </dd>
            </div>
            <div>
              <dt className="text-[0.75rem] text-muted-foreground">Paid</dt>
              <dd className="font-semibold tabular-nums">
                {rupees(totals.payments)}
              </dd>
            </div>
          </dl>
        )}
      </div>
      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search payments and receipts"
              placeholder="Search by number, party, cheque or UTR…"
              className="h-9 pl-9"
              value={search}
              onChange={(e) => onSearch(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Select
              aria-label="Type"
              className="w-52 [&_select]:h-9"
              value={kind}
              onChange={(e) => setParams({ kind: e.target.value })}
            >
              <option value="">Receipts and payments</option>
              <option value="receipt">Receipts only</option>
              <option value="payment">Payments only</option>
            </Select>
            <PeriodFilter
              period={period}
              fyStart={company.fiscalYearStart}
              setParams={setParams}
            />
            {!branchId && (list.data?.branches.length ?? 0) > 1 && (
              <Select
                aria-label="Branch"
                className="w-44 [&_select]:h-9"
                value={get("branch")}
                onChange={(e) => setParams({ branch: e.target.value })}
              >
                <option value="">All branches</option>
                {list.data?.branches.map((b) => (
                  <option key={b.id} value={b.id}>
                    {b.name}
                  </option>
                ))}
              </Select>
            )}
            {filtered && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  window.clearTimeout(timer.current);
                  setSearch("");
                  setParams({ q: "", from: "", to: "", branch: "", kind: "" });
                }}
              >
                <X />
                Clear
              </Button>
            )}
          </div>
        </div>
        <Loaded query={list} rows={8}>
          {(data) =>
            data.items.length === 0 ? (
              <EmptyState
                icon={<HandCoins />}
                title={
                  filtered || status
                    ? "Nothing matches these filters"
                    : "No payments or receipts yet"
                }
              >
                {!filtered &&
                  !status &&
                  "Record money received against sales invoices, or paid against purchase bills."}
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
                      <SortTH
                        field="number"
                        sort={sort}
                        onSort={(s) => setParams({ sort: s })}
                      />
                      <SortTH
                        field="date"
                        sort={sort}
                        onSort={(s) => setParams({ sort: s })}
                      />
                      <SortTH
                        field="party"
                        sort={sort}
                        onSort={(s) => setParams({ sort: s })}
                      />
                      <TH>Through</TH>
                      <SortTH
                        field="amount"
                        sort={sort}
                        onSort={(s) => setParams({ sort: s })}
                        className="text-right"
                      />
                      <TH className="text-right">On account</TH>
                      <TH>Status</TH>
                      <ChangedHead />
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((p) => {
                      const link = href(`finance/payments/${p.id}`);
                      const advance = /[1-9]/.test(p.unallocated);
                      return (
                        <TR
                          key={p.id}
                          className={cn(
                            "cursor-pointer hover:bg-hover/60",
                            p.status === "cancelled" && "text-muted-foreground",
                          )}
                          onClick={(e) => {
                            if (!(e.target as HTMLElement).closest("a"))
                              router.push(link);
                          }}
                        >
                          <TD className="whitespace-nowrap">
                            <Link
                              href={link}
                              className="font-medium hover:underline"
                            >
                              {p.number ?? (
                                <span className="text-muted-foreground">
                                  Draft
                                </span>
                              )}
                            </Link>
                            <div className="text-[0.75rem] text-muted-foreground">
                              <Badge
                                tone={
                                  p.kind === "receipt" ? "success" : "outline"
                                }
                              >
                                {KIND_LABEL[p.kind]}
                              </Badge>{" "}
                              {p.branch.code}
                            </div>
                          </TD>
                          <TD className="whitespace-nowrap tabular-nums">
                            {formatDate(p.date)}
                          </TD>
                          <TD className="max-w-xs">
                            <span className="line-clamp-1 font-medium">
                              {p.party.name}
                            </span>
                            <div className="text-[0.75rem] text-muted-foreground">
                              {p.kind === "receipt" ? "Customer" : "Supplier"}
                            </div>
                          </TD>
                          <TD className="text-[0.8125rem]">
                            {p.account.replace(/^\S+ /, "")}
                            <div className="text-[0.75rem] text-muted-foreground">
                              {p.modeLabel}
                              {p.instrumentNo && ` · ${p.instrumentNo}`}
                            </div>
                          </TD>
                          <TD
                            className={cn(
                              "whitespace-nowrap text-right font-medium tabular-nums",
                              p.kind === "receipt" &&
                                p.status === "posted" &&
                                "text-success",
                            )}
                          >
                            {rupees(p.amount)}
                          </TD>
                          <TD className="whitespace-nowrap text-right text-[0.8125rem] tabular-nums">
                            {advance ? (
                              rupees(p.unallocated)
                            ) : (
                              <span className="text-muted-foreground">—</span>
                            )}
                          </TD>
                          <TD>
                            <StatusBadge status={p.status} />
                          </TD>
                          <ChangedCell by={p.updatedBy} at={p.updatedAt} />
                        </TR>
                      );
                    })}
                  </tbody>
                </Table>
                <Pager
                  page={data.page}
                  pageSize={data.pageSize}
                  total={data.total}
                  onPage={(p) => setParams({ page: String(p) }, true)}
                />
              </div>
            )
          }
        </Loaded>
      </Card>
      <p className="mt-3 text-[0.8125rem] text-muted-foreground">
        On account is the part not allocated to any invoice or bill: an advance
        from the customer, or to the supplier. It can be allocated later from
        the receipt or payment. Totals above count approved entries that match
        the filters.
      </p>
    </FinancePage>
  );
}

function SortTH({
  field,
  sort,
  onSort,
  className,
}: {
  field: keyof typeof SORTABLE;
  sort: string;
  onSort: (s: string) => void;
  className?: string;
}) {
  const active = sort.replace("-", "") === field;
  const desc = sort.startsWith("-");
  const Icon = !active ? ArrowUpDown : desc ? ArrowDown : ArrowUp;
  return (
    <TH
      className={className}
      aria-sort={active ? (desc ? "descending" : "ascending") : "none"}
    >
      <button
        type="button"
        className={cn(
          "inline-flex items-center gap-1 uppercase hover:text-foreground",
          active && "text-foreground",
        )}
        onClick={() => onSort(active && !desc ? `-${field}` : field)}
      >
        {SORTABLE[field]}
        <Icon className={cn("size-3", !active && "opacity-50")} />
      </button>
    </TH>
  );
}

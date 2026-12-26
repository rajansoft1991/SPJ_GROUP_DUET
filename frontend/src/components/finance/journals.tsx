"use client";

import { ChangedCell, ChangedHead } from "@/components/documents/list-columns";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowLeftRight,
  ArrowRight,
  ArrowUp,
  ArrowUpDown,
  BookOpen,
  Download,
  Plus,
  Search,
  Undo2,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import {
  downloadFile,
  rupees,
  SOURCE_LABEL,
  useFinance,
  type DocumentStatus,
  type JournalsResponse,
} from "@/lib/finance";
import { cn } from "@/lib/utils";
import { JournalImportButton } from "./journal-import";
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
import { Card } from "@/components/ui/display";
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
const SORTABLE = { number: "Number", date: "Date", amount: "Amount" } as const;

export function JournalsView() {
  const { companyId, company, branchId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (key: string) => params.get(key) ?? "";
  const status = get("status") as Tab;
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
    q: get("q"),
    source: get("source"),
    from: period.from,
    to: period.to,
    sort,
    page: String(page),
  });
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useFinance<JournalsResponse>(`journals?${query}`, {
    keepPrevious: true,
  });

  const exportCsv = useMutation({
    mutationFn: () => {
      const p = new URLSearchParams(query);
      p.delete("page");
      p.delete("sort");
      return downloadFile(
        `/c/${companyId}/finance/journals/export?${p}`,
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
    get("source")
  );
  const counts = list.data?.counts;

  return (
    <FinancePage
      resource="finance.journal"
      title="Journal entries"
      description="Every posting to the ledger: journal vouchers made here, and the entries that approved invoices, bills and stock documents write on their own."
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
          {list.data?.can.import && <JournalImportButton />}
          {list.data?.can.create && (
            <Link
              href={href("finance/journals/new?type=contra")}
              className={buttonClass("outline")}
            >
              <ArrowLeftRight />
              New contra
            </Link>
          )}
          {list.data?.can.create && (
            <Link
              href={href("finance/journals/new?type=refund")}
              className={buttonClass("outline")}
            >
              <Undo2 />
              New refund
            </Link>
          )}
          {list.data?.can.create && (
            <Link
              href={href("finance/journals/new")}
              className={buttonClass("primary")}
            >
              <Plus />
              New journal
            </Link>
          )}
        </>
      }
    >
      <Segmented<Tab>
        label="Status"
        className="mb-4"
        value={status}
        onChange={(v) => setParams({ status: v })}
        options={[
          { value: "", label: "All", count: counts?.all },
          { value: "draft", label: "Drafts", count: counts?.draft },
          { value: "posted", label: "Approved", count: counts?.posted },
          { value: "cancelled", label: "Cancelled", count: counts?.cancelled },
        ]}
      />
      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search journal entries"
              placeholder="Search by number, narration or reference…"
              className="h-9 pl-9"
              value={search}
              onChange={(e) => onSearch(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Select
              aria-label="Type"
              className="w-48 [&_select]:h-9"
              value={get("source")}
              onChange={(e) => setParams({ source: e.target.value })}
            >
              <option value="">Every type</option>
              {list.data?.sources.map((s) => (
                <option key={s.value} value={s.value}>
                  {s.label}
                </option>
              ))}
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
                  setParams({
                    q: "",
                    from: "",
                    to: "",
                    branch: "",
                    source: "",
                  });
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
                icon={<BookOpen />}
                title={
                  filtered || status
                    ? "No entry matches these filters"
                    : "No journal entries yet"
                }
              >
                {!filtered &&
                  !status &&
                  "Entries appear when invoices, bills and stock documents are approved, or when you make a journal voucher."}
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
                      <TH>Narration</TH>
                      <TH>Branch</TH>
                      <SortTH
                        field="amount"
                        sort={sort}
                        onSort={(s) => setParams({ sort: s })}
                        className="text-right"
                      />
                      <TH>Status</TH>
                      <ChangedHead />
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((j) => {
                      const link = href(`finance/journals/${j.id}`);
                      return (
                        <TR
                          key={j.id}
                          className={cn(
                            "cursor-pointer hover:bg-hover/60",
                            (j.status === "cancelled" || j.reversal) &&
                              "text-muted-foreground",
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
                              {j.number ?? (
                                <span className="text-muted-foreground">
                                  Draft
                                </span>
                              )}
                            </Link>
                            <div className="flex items-center gap-1 text-[0.75rem] text-muted-foreground">
                              {j.reversal && <Undo2 className="size-3" />}
                              {j.reversal
                                ? `Reversal of a ${SOURCE_LABEL[j.source].toLowerCase()}`
                                : SOURCE_LABEL[j.source]}
                            </div>
                          </TD>
                          <TD className="whitespace-nowrap tabular-nums">
                            {formatDate(j.date)}
                          </TD>
                          <TD className="max-w-md text-[0.8125rem]">
                            <span className="line-clamp-2">{j.narration}</span>
                            {j.reference && (
                              <div className="text-[0.75rem] text-muted-foreground">
                                Ref. {j.reference}
                              </div>
                            )}
                          </TD>
                          <TD className="text-[0.8125rem]">
                            {j.toBranch ? (
                              <span className="inline-flex flex-wrap items-center gap-1.5">
                                {j.branch.name}
                                <ArrowRight className="size-3.5 text-muted-foreground" />
                                {j.toBranch.name}
                              </span>
                            ) : (
                              j.branch.name
                            )}
                            <div className="text-[0.75rem] text-muted-foreground">
                              by {j.createdBy}
                            </div>
                          </TD>
                          <TD className="whitespace-nowrap text-right font-medium tabular-nums">
                            {rupees(j.total)}
                          </TD>
                          <TD>
                            {j.reversal ? (
                              <span className="text-[0.8125rem]">Reversal</span>
                            ) : (
                              <StatusBadge status={j.status} />
                            )}
                          </TD>
                          <ChangedCell by={j.updatedBy} at={j.updatedAt} />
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
        Amount is the total of an entry&apos;s debits, which equals its credits.
        An invoice&apos;s entry includes the cost of the goods sold, so it can
        be more than the invoice. Cancelling a document leaves its entry marked
        cancelled and adds a reversal dated the same day.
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

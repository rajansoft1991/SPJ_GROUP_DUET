"use client";

import {
  ChangedCell,
  ChangedHead,
  QtyCell,
  QtyHead,
} from "@/components/documents/list-columns";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import {
  ArrowDown,
  ArrowRight,
  ArrowUp,
  ArrowUpDown,
  ArrowLeftRight,
  Plus,
  Search,
  SlidersHorizontal,
  X,
} from "lucide-react";
import {
  DOC_KIND,
  rupees,
  useInventory,
  type DocumentStatus,
  type StockDocKind,
  type StockDocsResponse,
} from "@/lib/inventory";
import { cn } from "@/lib/utils";
import { buttonClass, Button } from "@/components/ui/button";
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
  formatDate,
  InventoryPage,
  Loaded,
  Pager,
  Segmented,
  StatusBadge,
} from "./shared";
import { PeriodFilter, usePeriod } from "@/components/ui/period-filter";

type Tab = "" | DocumentStatus | "in_transit";
const SORTABLE = { number: "Number", date: "Date", value: "Value" } as const;

const DESCRIPTION: Record<StockDocKind, string> = {
  adjustment:
    "Corrections to a branch's stock: opening stock, count differences, damage, expiry or loss. A draft changes nothing until it is approved.",
  transfer:
    "Goods sent from one branch to another in the same state, with a delivery challan. Approval moves the stock out of one branch and into the other.",
};

export function StockDocsView({ kind }: { kind: StockDocKind }) {
  const k = DOC_KIND[kind];
  const { company, branchId, href } = useCompany();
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
    from: period.from,
    to: period.to,
    reason: get("reason"),
    sort,
    page: String(page),
  });
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useInventory<StockDocsResponse>(`${kind}s?${query}`, {
    keepPrevious: true,
  });

  const filtered = !!(
    get("q") ||
    period.from ||
    period.to ||
    get("branch") ||
    get("reason")
  );
  const counts = list.data?.counts;
  const Icon = kind === "transfer" ? ArrowLeftRight : SlidersHorizontal;

  return (
    <InventoryPage
      resource={k.resource}
      title={k.title}
      description={DESCRIPTION[kind]}
      actions={
        list.data?.can.create && (
          <Link href={href(`${k.path}/new`)} className={buttonClass("primary")}>
            <Plus />
            New {k.noun}
          </Link>
        )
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
          ...(kind === "transfer"
            ? [
                {
                  value: "in_transit" as Tab,
                  label: "In transit",
                  count: counts?.in_transit,
                },
              ]
            : []),
        ]}
      />
      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label={`Search ${k.title.toLowerCase()}`}
              placeholder="Search by number, item, reference or notes…"
              className="h-9 pl-9"
              value={search}
              onChange={(e) => onSearch(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {kind === "adjustment" && (
              <Select
                aria-label="Reason"
                className="w-48 [&_select]:h-9"
                value={get("reason")}
                onChange={(e) => setParams({ reason: e.target.value })}
              >
                <option value="">Every reason</option>
                {list.data?.reasons.map((r) => (
                  <option key={r.value} value={r.value}>
                    {r.label}
                  </option>
                ))}
              </Select>
            )}
            <PeriodFilter
              period={period}
              fyStart={company.fiscalYearStart}
              setParams={setParams}
            />
            {!branchId && company.branches.length > 1 && (
              <Select
                aria-label="Branch"
                className="w-44 [&_select]:h-9"
                value={get("branch")}
                onChange={(e) => setParams({ branch: e.target.value })}
              >
                <option value="">All branches</option>
                {company.branches.map((b) => (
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
                    reason: "",
                  });
                }}
              >
                <X />
                Clear
              </Button>
            )}
          </div>
        </div>
        <Loaded query={list} rows={6}>
          {(data) =>
            data.items.length === 0 ? (
              <EmptyState
                icon={<Icon />}
                title={
                  filtered || status
                    ? `No ${k.noun} matches these filters`
                    : `No ${k.title.toLowerCase()} yet`
                }
              >
                {!filtered && !status && data.can.create && k.empty}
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
                      <TH>{kind === "transfer" ? "From → to" : "Branch"}</TH>
                      {kind === "adjustment" && <TH>Reason</TH>}
                      <TH className="text-right">Lines</TH>
                      {data.can.cost !== false && (
                        <SortTH
                          field="value"
                          sort={sort}
                          onSort={(s) => setParams({ sort: s })}
                          className="text-right"
                        />
                      )}
                      <TH>Status</TH>
                      <QtyHead />
                      <ChangedHead />
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((d) => {
                      const link = href(`${k.path}/${d.id}`);
                      return (
                        <TR
                          key={d.id}
                          className={cn(
                            "cursor-pointer hover:bg-hover/60",
                            d.status === "cancelled" && "text-muted-foreground",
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
                              {d.number ?? (
                                <span className="text-muted-foreground">
                                  Draft
                                </span>
                              )}
                            </Link>
                            {d.reference && (
                              <div className="text-[0.75rem] text-muted-foreground">
                                {d.reference}
                              </div>
                            )}
                          </TD>
                          <TD className="whitespace-nowrap tabular-nums">
                            {formatDate(d.date)}
                          </TD>
                          <TD className="text-[0.8125rem]">
                            {d.toBranch ? (
                              <span className="inline-flex flex-wrap items-center gap-1.5">
                                {d.branch.name}
                                <ArrowRight className="size-3.5 text-muted-foreground" />
                                {d.toBranch.name}
                              </span>
                            ) : (
                              d.branch.name
                            )}
                            <div className="text-[0.75rem] text-muted-foreground">
                              by {d.createdBy}
                            </div>
                          </TD>
                          {kind === "adjustment" && (
                            <TD className="text-[0.8125rem]">
                              {d.reasonLabel}
                            </TD>
                          )}
                          <TD className="text-right tabular-nums">{d.lines}</TD>
                          {data.can.cost !== false && (
                            <TD
                              className={cn(
                                "text-right font-medium tabular-nums",
                                d.value.startsWith("-") && "text-destructive",
                              )}
                            >
                              {rupees(d.value)}
                            </TD>
                          )}
                          <TD>
                            <span className="inline-flex flex-wrap gap-1.5">
                              <StatusBadge status={d.status} />
                              {d.inTransit && (
                                <Badge tone="warning">In transit</Badge>
                              )}
                            </span>
                          </TD>
                          <QtyCell quantity={d.quantity} />
                          <ChangedCell by={d.updatedBy} at={d.updatedAt} />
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
        {kind === "adjustment"
          ? "Value is at the rate on each line, usually the purchase price: removals count as negative."
          : "Value is at purchase price, as the delivery challan shows. A branch at either end of a transfer sees it."}
      </p>
    </InventoryPage>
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

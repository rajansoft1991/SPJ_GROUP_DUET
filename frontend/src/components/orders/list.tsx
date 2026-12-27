"use client";

import { ChangedCell, ChangedHead, QtyCell, QtyHead } from "@/components/documents/list-columns";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, ArrowUpDown, ClipboardList, Download, Plus, Printer, Search, X } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile, formatAmount, ORDER_KINDS, orderHref, useOrders, type OrderKindKey, type OrdersResponse, type OrderTab } from "@/lib/orders";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, OrderPage, Pager, Segmented, StatusBadge } from "./shared";
import { PeriodFilter, usePeriod } from "@/components/ui/period-filter";
import { RegisterCards, RegisterLayoutSwitch, useRegisterLayout } from "@/components/documents/register-view";

export function OrdersView({ kind: key }: { kind: OrderKindKey }) {
  const k = ORDER_KINDS[key];
  const { companyId, company, branchId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (p: string) => params.get(p) ?? "";
  const status = get("status") as OrderTab;
  const sort = get("sort") || "-date";
  const page = Number(get("page")) || 1;
  const [search, setSearch] = useState(get("q"));
  const timer = useRef<number | undefined>(undefined);

  const setParams = (next: Record<string, string>, keepPage = false) => {
    const p = new URLSearchParams(params);
    for (const [name, v] of Object.entries(next)) {
      if (v) p.set(name, v);
      else p.delete(name);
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
  const query = new URLSearchParams({ status, q: get("q"), from: period.from, to: period.to, sort, page: String(page) });
  // Duet D2.6: the row size the person chose (5 to 500, All pages at 500).
  if (get("pageSize")) query.set("pageSize", get("pageSize"));
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useOrders<OrdersResponse>(k, `?${query}`, { keepPrevious: true });
  const layout = useRegisterLayout();

  // Duet D2.6: CSV or XLSX of the same filters; both are checked and audited on the server.
  const exportCsv = useMutation({
    mutationFn: (format: "csv" | "xlsx") => {
      const p = new URLSearchParams(query);
      if (format === "xlsx") p.set("format", "xlsx");
      p.delete("page");
      p.delete("sort");
      return downloadFile(`/c/${companyId}/${k.module}/${k.path}/export?${p}`, branchId);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  const filtered = !!(get("q") || period.from || period.to || get("branch"));
  const counts = list.data?.counts;
  const sortTH = (field: keyof typeof SORTABLE, className?: string) => (
    <SortTH field={field} label={field === "party" ? k.party : SORTABLE[field]} sort={sort} onSort={(s) => setParams({ sort: s })} className={className} />
  );

  return (
    <OrderPage
      kind={k}
      title={k.title}
      description={k.description}
      actions={
        <>
          {list.data?.can.download && (
            <>
              <Button variant="outline" loading={exportCsv.isPending && exportCsv.variables === "csv"} onClick={() => exportCsv.mutate("csv")}>
                <Download />
                CSV
              </Button>
              <Button variant="outline" loading={exportCsv.isPending && exportCsv.variables === "xlsx"} onClick={() => exportCsv.mutate("xlsx")}>
                <Download />
                XLSX
              </Button>
            </>
          )}
          <Button variant="outline" className="print:hidden" onClick={() => window.print()}>
            <Printer />
            Print
          </Button>
          {list.data?.can.create && (
            <Link href={href(orderHref(k, "new"))} className={buttonClass("primary")}>
              <Plus />
              New {k.noun}
            </Link>
          )}
        </>
      }
    >
      <div className="mb-4 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <Segmented<OrderTab>
          label="Status"
          value={status}
          onChange={(v) => setParams({ status: v })}
          options={[
            { value: "", label: "All", count: counts?.all },
            { value: "draft", label: "Drafts", count: counts?.draft },
            { value: "open", label: "Open", count: counts?.open },
            { value: "converted", label: "Done", count: counts?.converted },
            { value: "cancelled", label: "Cancelled", count: counts?.cancelled },
          ]}
        />
        {list.data && (status === "" || status === "open") && (
          <p className="text-sm text-muted-foreground">
            Open value{filtered ? " (filtered)" : ""}:{" "}
            <span className="font-semibold tabular-nums text-foreground">₹{formatAmount(list.data.openValue)}</span>
          </p>
        )}
      </div>

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:flex-wrap xl:items-center">
          <div className="relative min-w-64 flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label={`Search ${k.title.toLowerCase()}`}
              placeholder={`Search by number, ${k.party.toLowerCase()}, GSTIN or reference…`}
              className="h-9 pl-9"
              value={search}
              onChange={(e) => onSearch(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <RegisterLayoutSwitch />
            <PeriodFilter period={period} fyStart={company.fiscalYearStart} setParams={setParams} />
            {!branchId && company.branches.length > 1 && (
              <Select aria-label="Branch" className="w-44 [&_select]:h-9" value={get("branch")} onChange={(e) => setParams({ branch: e.target.value })}>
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
                  setParams({ q: "", from: "", to: "", branch: "" });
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
              <EmptyState icon={<ClipboardList />} title={filtered || status ? `No ${k.noun} matches these filters` : `No ${k.title.toLowerCase()} yet`}>
                {!filtered && !status && data.can.create && `Make your first one with New ${k.noun}.`}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                {layout === "card" ? (
                  <RegisterCards
                    items={data.items.map((o) => ({
                      id: o.id,
                      href: href(orderHref(k, o.id)),
                      title: o.number ?? "Draft",
                      subtitle: o.party,
                      meta: formatDate(o.orderDate),
                      amount: `₹${formatAmount(o.total)}`,
                      status: <StatusBadge status={o.status} />,
                    }))}
                  />
                ) : (
                <Table>
                  <THead>
                    <tr>
                      {sortTH("number")}
                      {sortTH("date")}
                      {sortTH("party")}
                      <TH>Branch</TH>
                      <TH className="text-right">Taxable</TH>
                      <TH className="text-right">GST</TH>
                      {sortTH("total", "text-right")}
                      <TH>Status</TH>
                      <QtyHead />
                      <ChangedHead />
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((o) => {
                      const link = href(orderHref(k, o.id));
                      return (
                        <TR
                          key={o.id}
                          className={cn("cursor-pointer hover:bg-hover/60", o.status === "cancelled" && "text-muted-foreground")}
                          onClick={(e) => {
                            if (!(e.target as HTMLElement).closest("a")) router.push(link);
                          }}
                        >
                          <TD className="whitespace-nowrap">
                            <Link href={link} className="font-medium hover:underline">
                              {o.number ?? <span className="text-muted-foreground">Draft</span>}
                            </Link>
                          </TD>
                          <TD className="whitespace-nowrap tabular-nums">
                            <div>{formatDate(o.orderDate)}</div>
                            <div className="text-[0.75rem] text-muted-foreground">
                              {k.untilShort} {formatDate(o.untilDate)}
                            </div>
                          </TD>
                          <TD>
                            <div className="font-medium">{o.party}</div>
                            {o.gstin && <code className="text-[0.75rem] text-muted-foreground">{o.gstin}</code>}
                          </TD>
                          <TD className="text-[0.8125rem]">{o.branch.name}</TD>
                          <TD className="text-right tabular-nums">{formatAmount(o.subtotal)}</TD>
                          <TD className="text-right tabular-nums">{formatAmount(o.tax)}</TD>
                          <TD className="text-right font-medium tabular-nums">₹{formatAmount(o.total)}</TD>
                          <TD>
                            <span className="flex flex-wrap gap-1">
                              <StatusBadge status={o.status} />
                              {o.converted && <Badge tone="success">{k.next.noun} made</Badge>}
                            </span>
                          </TD>
                          <QtyCell quantity={o.quantity} />
                          <ChangedCell by={o.updatedBy} at={o.updatedAt} />
                        </TR>
                      );
                    })}
                  </tbody>
                </Table>
                )}
                <Pager page={data.page} pageSize={data.pageSize} total={data.total} onPage={(p) => setParams({ page: String(p) }, true)} onPageSize={(n) => setParams({ pageSize: String(n) })} />
              </div>
            )
          }
        </Loaded>
      </Card>
    </OrderPage>
  );
}

const SORTABLE = { number: "Number", date: "Date", party: "Party", total: "Total" } as const;

function SortTH({
  field,
  label,
  sort,
  onSort,
  className,
}: {
  field: keyof typeof SORTABLE;
  label: string;
  sort: string;
  onSort: (s: string) => void;
  className?: string;
}) {
  const active = sort.replace("-", "") === field;
  const desc = sort.startsWith("-");
  const Icon = !active ? ArrowUpDown : desc ? ArrowDown : ArrowUp;
  return (
    <TH className={className} aria-sort={active ? (desc ? "descending" : "ascending") : "none"}>
      <button
        type="button"
        className={cn("inline-flex items-center gap-1 uppercase hover:text-foreground", active && "text-foreground")}
        onClick={() => onSort(active && !desc ? `-${field}` : field)}
      >
        {label}
        <Icon className={cn("size-3", !active && "opacity-50")} />
      </button>
    </TH>
  );
}

"use client";

import { ChangedCell, ChangedHead, QtyCell, QtyHead } from "@/components/documents/list-columns";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, ArrowUpDown, Download, PackageCheck, Plus, Printer, Search, X } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile } from "@/lib/documents";
import { formatAmount, receiptHref, useReceipts, type ReceiptsResponse, type ReceiptTab } from "@/lib/receipts";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { BillingBadge, formatDate, Loaded, Pager, ReceiptPage, Segmented, StatusBadge } from "./shared";
import { PeriodFilter, usePeriod } from "@/components/ui/period-filter";
import { RegisterCards, RegisterLayoutSwitch, useRegisterLayout } from "@/components/documents/register-view";

export function ReceiptsView() {
  const { company, companyId, branchId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (p: string) => params.get(p) ?? "";
  const status = get("status") as ReceiptTab;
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
  const query = new URLSearchParams({ status, q: get("q"), from: period.from, to: period.to, order: get("order"), sort, page: String(page) });
  if (get("pageSize")) query.set("pageSize", get("pageSize"));
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useReceipts<ReceiptsResponse>(`?${query}`, { keepPrevious: true });
  const layout = useRegisterLayout();
  const exportCsv = useMutation({
    mutationFn: (format: "csv" | "xlsx") => {
      const p = new URLSearchParams(query);
      if (format === "xlsx") p.set("format", "xlsx");
      p.delete("page");
      p.delete("sort");
      return downloadFile(`/c/${companyId}/purchase/receipts/export?${p}`, branchId);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  const filtered = !!(get("q") || period.from || period.to || get("branch") || get("order"));
  const counts = list.data?.counts;
  const sortTH = (field: keyof typeof SORTABLE, className?: string) => (
    <SortTH field={field} sort={sort} onSort={(s) => setParams({ sort: s })} className={className} />
  );

  return (
    <ReceiptPage
      title="Goods receipts"
      description="Goods that came in against approved purchase orders. Each receipt puts the goods into stock; the supplier's bill is made from it."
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
            <Link href={href(receiptHref("new"))} className={buttonClass("primary")}>
              <Plus />
              New goods receipt
            </Link>
          )}
        </>
      }
    >
      <div className="mb-4 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <Segmented<ReceiptTab>
          label="Status"
          value={status}
          onChange={(v) => setParams({ status: v })}
          options={[
            { value: "", label: "All", count: counts?.all },
            { value: "draft", label: "Drafts", count: counts?.draft },
            { value: "posted", label: "Approved", count: counts?.posted },
            { value: "unbilled", label: "Not fully billed", count: counts?.unbilled },
            { value: "cancelled", label: "Cancelled", count: counts?.cancelled },
          ]}
        />
        {list.data && status !== "draft" && status !== "cancelled" && (
          <p className="text-sm text-muted-foreground">
            Received, not fully billed{filtered ? " (filtered)" : ""}:{" "}
            <span className="font-semibold tabular-nums text-foreground">₹{formatAmount(list.data.unbilledValue)}</span>
          </p>
        )}
      </div>

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:flex-wrap xl:items-center">
          <div className="relative min-w-64 flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search goods receipts"
              placeholder="Search by number, order number, supplier or challan…"
              className="h-9 pl-9"
              value={search}
              onChange={(e) => onSearch(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {get("order") && <Badge tone="primary">One order only</Badge>}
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
                  setParams({ q: "", from: "", to: "", branch: "", order: "" });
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
              <EmptyState icon={<PackageCheck />} title={filtered || status ? "No goods receipt matches these filters" : "No goods receipts yet"}>
                {!filtered && !status && data.can.create && "Make one when goods arrive against an approved purchase order."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                {layout === "card" ? (
                  <RegisterCards
                    items={data.items.map((g) => ({
                      id: g.id,
                      href: href(receiptHref(g.id)),
                      title: g.number ?? "Draft",
                      subtitle: g.supplier,
                      meta: formatDate(g.receiptDate),
                      amount: `₹${formatAmount(g.totalValue)}`,
                      status: <StatusBadge status={g.status} />,
                    }))}
                  />
                ) : (
                <Table>
                  <THead>
                    <tr>
                      {sortTH("number")}
                      {sortTH("date")}
                      {sortTH("supplier")}
                      <TH>Order</TH>
                      <TH>Challan</TH>
                      {sortTH("value", "text-right")}
                      <TH>Billing</TH>
                      <TH>Status</TH>
                      <QtyHead />
                      <ChangedHead />
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((g) => {
                      const link = href(receiptHref(g.id));
                      return (
                        <TR
                          key={g.id}
                          className={cn("cursor-pointer hover:bg-hover/60", g.status === "cancelled" && "text-muted-foreground")}
                          onClick={(e) => {
                            if (!(e.target as HTMLElement).closest("a")) router.push(link);
                          }}
                        >
                          <TD className="whitespace-nowrap">
                            <Link href={link} className="font-medium hover:underline">
                              {g.number ?? <span className="text-muted-foreground">Draft</span>}
                            </Link>
                          </TD>
                          <TD className="whitespace-nowrap tabular-nums">{formatDate(g.receiptDate)}</TD>
                          <TD className="font-medium">{g.supplier}</TD>
                          <TD className="whitespace-nowrap text-[0.8125rem]">
                            <div>{g.order.number}</div>
                            <div className="text-[0.75rem] text-muted-foreground">{g.branch.name}</div>
                          </TD>
                          <TD className="text-[0.8125rem]">{g.challanNo || <span className="text-muted-foreground">—</span>}</TD>
                          <TD className="text-right font-medium tabular-nums">₹{formatAmount(g.totalValue)}</TD>
                          <TD>{g.status === "posted" ? <BillingBadge billing={g.billing} /> : <span className="text-muted-foreground">—</span>}</TD>
                          <TD>
                            <StatusBadge status={g.status} />
                          </TD>
                          <QtyCell quantity={g.quantity} />
                          <ChangedCell by={g.updatedBy} at={g.updatedAt} />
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
    </ReceiptPage>
  );
}

const SORTABLE = { number: "Number", date: "Date", supplier: "Supplier", value: "Value" } as const;

function SortTH({ field, sort, onSort, className }: { field: keyof typeof SORTABLE; sort: string; onSort: (s: string) => void; className?: string }) {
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
        {SORTABLE[field]}
        <Icon className={cn("size-3", !active && "opacity-50")} />
      </button>
    </TH>
  );
}

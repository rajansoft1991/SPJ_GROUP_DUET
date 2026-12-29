"use client";

import { ChangedCell, ChangedHead, QtyCell, QtyHead } from "@/components/documents/list-columns";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, ArrowUpDown, Download, Plus, Printer, ReceiptText, Search, X } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile, formatAmount, usePurchase, type BillsResponse, type BillStatus } from "@/lib/purchase";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PaymentStatusBadge } from "@/components/documents/payments-card";
import { formatDate, Loaded, Pager, PurchasePage, Segmented, StatusBadge } from "./shared";
import { RegisterCards, RegisterLayoutSwitch, useRegisterLayout } from "@/components/documents/register-view";
import { ImportButton } from "./bill-import";
import { PeriodFilter, usePeriod } from "@/components/ui/period-filter";
import { BILL_FIELDS, fieldsOn, labelOf } from "@/lib/fields";

type Tab = "" | BillStatus;
const SORTABLE = {
  number: labelOf(BILL_FIELDS, "number"),
  date: labelOf(BILL_FIELDS, "date"),
  supplier: labelOf(BILL_FIELDS, "supplier"),
  due: labelOf(BILL_FIELDS, "due"),
  total: labelOf(BILL_FIELDS, "total"),
} as const;

export function BillsView() {
  const { companyId, company, branchId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const status = get("status") as Tab;
  const sort = get("sort") || "-date";
  const page = Number(get("page")) || 1;
  const overdue = get("overdue") === "1";
  const [search, setSearch] = useState(get("q"));
  const timer = useRef<number | undefined>(undefined);

  /** Filters live in the address, so going back from a bill returns to the same list. */
  const setParams = (next: Record<string, string>, keepPage = false) => {
    const p = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (v) p.set(k, v);
      else p.delete(k);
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
  if (get("pageSize")) query.set("pageSize", get("pageSize"));
  if (overdue) query.set("overdue", "1");
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = usePurchase<BillsResponse>(`bills?${query}`, { keepPrevious: true });
  const layout = useRegisterLayout();

  const exportCsv = useMutation({
    mutationFn: (format: "csv" | "xlsx") => {
      const p = new URLSearchParams(query);
      if (format === "xlsx") p.set("format", "xlsx");
      p.delete("page");
      p.delete("sort");
      return downloadFile(`/c/${companyId}/purchase/bills/export?${p}`, branchId);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  const filtered = !!(get("q") || period.from || period.to || get("branch") || overdue);
  const counts = list.data?.counts;
  const today = list.data?.today ?? "";

  return (
    <PurchasePage
      resource="purchase.bill"
      title="Purchase bills"
      description="Invoices from suppliers. A draft gets our bill number when it is approved; an approved bill can only be cancelled."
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
          {list.data?.can.import && <ImportButton />}
          {list.data?.can.create && (
            <Link href={href("purchase/bills/new")} className={buttonClass("primary")}>
              <Plus />
              New bill
            </Link>
          )}
        </>
      }
    >
      <div className="mb-4 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <Segmented<Tab>
          label="Status"
          value={status}
          onChange={(v) => setParams({ status: v })}
          options={[
            { value: "", label: "All", count: counts?.all },
            { value: "draft", label: "Drafts", count: counts?.draft },
            { value: "posted", label: "Approved", count: counts?.posted },
            { value: "cancelled", label: "Cancelled", count: counts?.cancelled },
          ]}
        />
        {list.data && status !== "draft" && status !== "cancelled" && (
          <p className="text-sm text-muted-foreground">
            {overdue ? (
              <>
                Overdue and still owed: <span className="font-semibold tabular-nums text-foreground">₹{formatAmount(list.data.outstanding)}</span>
              </>
            ) : (
              <>
                Approved value{filtered ? " (filtered)" : ""}:{" "}
                <span className="font-semibold tabular-nums text-foreground">₹{formatAmount(list.data.postedValue)}</span>
                {" · "}still owed: <span className="font-semibold tabular-nums text-foreground">₹{formatAmount(list.data.outstanding)}</span>
              </>
            )}
          </p>
        )}
      </div>

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:flex-wrap xl:items-center">
          <div className="relative min-w-64 flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search bills"
              placeholder="Search by bill no., supplier, their invoice no., GSTIN or reference…"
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
            <Button
              variant={overdue ? "primary" : "outline"}
              size="sm"
              className="h-9"
              aria-pressed={overdue}
              onClick={() => setParams({ overdue: overdue ? "" : "1" })}
            >
              Overdue
            </Button>
            {filtered && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  window.clearTimeout(timer.current);
                  setSearch("");
                  setParams({ q: "", from: "", to: "", branch: "", overdue: "" });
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
              <EmptyState icon={<ReceiptText />} title={filtered || status ? "No bill matches these filters" : "No bills yet"}>
                {!filtered && !status && data.can.create && "Book your first supplier invoice with New bill."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                {layout === "card" ? (
                  <RegisterCards
                    items={data.items.map((b) => ({
                      id: b.id,
                      href: href(`purchase/bills/${b.id}`),
                      title: b.number ?? "Draft",
                      subtitle: b.supplier,
                      meta: `Inv. ${b.supplierInvoiceNo} · ${formatDate(b.billDate)}`,
                      amount: `₹${formatAmount(b.total)}`,
                      status: <StatusBadge status={b.status} />,
                    }))}
                  />
                ) : (
                <Table>
                  <THead>
                    <tr>
                      {fieldsOn(BILL_FIELDS, "list").map((f) =>
                        f.key === "number" || f.key === "date" || f.key === "supplier" || f.key === "total" || f.key === "due" ? (
                          <SortTH
                            key={f.key}
                            field={f.key}
                            sort={sort}
                            onSort={(s) => setParams({ sort: s })}
                            className={f.key === "total" ? "text-right" : undefined}
                          />
                        ) : (
                          <TH key={f.key} data-field={f.key} className={f.key === "taxable" || f.key === "gst" ? "text-right" : undefined}>
                            {f.label}
                          </TH>
                        ),
                      )}
                      <QtyHead />
                      <ChangedHead />
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((b) => {
                      const link = href(`purchase/bills/${b.id}`);
                      const late = b.status === "posted" && b.paymentStatus !== "paid" && !!today && b.dueDate < today;
                      return (
                        <TR
                          key={b.id}
                          className={cn("cursor-pointer hover:bg-hover/60", b.status === "cancelled" && "text-muted-foreground")}
                          onClick={(e) => {
                            if (!(e.target as HTMLElement).closest("a")) router.push(link);
                          }}
                        >
                          {fieldsOn(BILL_FIELDS, "list").map((f) => {
                            if (f.key === "number") {
                              return (
                                <TD key={f.key} className="whitespace-nowrap">
                                  <Link href={link} className="font-medium hover:underline">
                                    {b.number ?? <span className="text-muted-foreground">Draft</span>}
                                  </Link>
                                </TD>
                              );
                            }
                            if (f.key === "date") return <TD key={f.key} className="whitespace-nowrap tabular-nums">{formatDate(b.billDate)}</TD>;
                            if (f.key === "supplier") {
                              return (
                                <TD key={f.key}>
                                  <div className="font-medium">{b.supplier}</div>
                                  <div className="text-[0.75rem] text-muted-foreground">
                                    Inv. <span className="font-mono">{b.supplierInvoiceNo}</span> of {formatDate(b.supplierInvoiceDate)}
                                  </div>
                                </TD>
                              );
                            }
                            if (f.key === "branchList") return <TD key={f.key} className="text-[0.8125rem]">{b.branch.name}</TD>;
                            if (f.key === "taxable") return <TD key={f.key} className="text-right tabular-nums">{formatAmount(b.subtotal)}</TD>;
                            if (f.key === "gst") {
                              return (
                                <TD key={f.key} className="text-right tabular-nums">
                                  {formatAmount(b.tax)}
                                  {b.reverseCharge && <div className="text-[0.6875rem] font-medium text-muted-foreground">Reverse charge</div>}
                                </TD>
                              );
                            }
                            if (f.key === "total") {
                              return (
                                <TD key={f.key} className="text-right font-medium tabular-nums">
                                  ₹{formatAmount(b.total)}
                                  {b.paymentStatus === "partly_paid" && (
                                    <div className="text-[0.75rem] font-normal text-muted-foreground">₹{formatAmount(b.balance)} owed</div>
                                  )}
                                </TD>
                              );
                            }
                            if (f.key === "due") {
                              return (
                                <TD key={f.key} className={cn("whitespace-nowrap tabular-nums", late && "font-medium text-destructive")}>
                                  {formatDate(b.dueDate)}
                                  {late && <div className="text-[0.6875rem]">Overdue</div>}
                                </TD>
                              );
                            }
                            if (f.key === "status") {
                              return (
                                <TD key={f.key}>
                                  <span className="flex flex-wrap gap-1">
                                    <StatusBadge status={b.status} />
                                    <PaymentStatusBadge status={b.paymentStatus} />
                                  </span>
                                </TD>
                              );
                            }
                            return <TD key={f.key}>—</TD>;
                          })}
                          <QtyCell quantity={b.quantity} />
                          <ChangedCell by={b.updatedBy} at={b.updatedAt} />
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
      {overdue && (
        <p className="mt-3 text-[0.8125rem] text-muted-foreground">
          Overdue shows approved bills past their due date with money still owed on them. Bills settled in full by payments drop off the list.
        </p>
      )}
    </PurchasePage>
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

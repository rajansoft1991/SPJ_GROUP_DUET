"use client";

import { ChangedCell, ChangedHead, QtyCell, QtyHead } from "@/components/documents/list-columns";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, ArrowUpDown, Download, Plus, Printer, Receipt, Search, X } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile, formatAmount, useSales, type InvoicesResponse, type InvoiceStatus } from "@/lib/sales";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { PeriodFilter, usePeriod } from "@/components/ui/period-filter";
import { useCompany } from "@/components/shell/context";
import { PaymentStatusBadge } from "@/components/documents/payments-card";
import { ImportButton } from "./invoice-import";
import { formatDate, Loaded, Pager, SalesPage, Segmented, StatusBadge } from "./shared";
import { RegisterCards, RegisterLayoutSwitch, useRegisterLayout } from "@/components/documents/register-view";
import { INVOICE_FIELDS, fieldsOn, labelOf } from "@/lib/fields";

type Tab = "" | InvoiceStatus;
const SORTABLE = {
  number: labelOf(INVOICE_FIELDS, "number"),
  date: labelOf(INVOICE_FIELDS, "date"),
  customer: labelOf(INVOICE_FIELDS, "customer"),
  total: labelOf(INVOICE_FIELDS, "total"),
} as const;

export function InvoicesView() {
  const { companyId, company, branchId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const status = get("status") as Tab;
  const sort = get("sort") || "-date";
  const page = Number(get("page")) || 1;
  const [search, setSearch] = useState(get("q"));
  const timer = useRef<number | undefined>(undefined);

  /** Filters live in the address, so going back from an invoice returns to the same list. */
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
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useSales<InvoicesResponse>(`invoices?${query}`, { keepPrevious: true });
  const layout = useRegisterLayout();

  const exportCsv = useMutation({
    mutationFn: (format: "csv" | "xlsx") => {
      const p = new URLSearchParams(query);
      if (format === "xlsx") p.set("format", "xlsx");
      p.delete("page");
      p.delete("sort");
      return downloadFile(`/c/${companyId}/sales/invoices/export?${p}`, branchId);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  const filtered = !!(get("q") || period.from || period.to || get("branch"));
  const counts = list.data?.counts;

  return (
    <SalesPage
      resource="sales.invoice"
      title="Sales invoices"
      description="Tax invoices to customers. A draft gets its number when it is approved; an approved invoice can only be cancelled."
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
            <Link href={href("sales/invoices/new")} className={buttonClass("primary")}>
              <Plus />
              New invoice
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
            Approved value{filtered ? " (filtered)" : ""}:{" "}
            <span className="font-semibold tabular-nums text-foreground">₹{formatAmount(list.data.postedValue)}</span>
            {" · "}still owed: <span className="font-semibold tabular-nums text-foreground">₹{formatAmount(list.data.outstanding)}</span>
          </p>
        )}
      </div>

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:flex-wrap xl:items-center">
          <div className="relative min-w-64 flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search invoices"
              placeholder="Search by number, customer, GSTIN or reference…"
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
              <EmptyState icon={<Receipt />} title={filtered || status ? "No invoice matches these filters" : "No invoices yet"}>
                {!filtered && !status && data.can.create && "Raise your first invoice with New invoice."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                {layout === "card" ? (
                  <RegisterCards
                    items={data.items.map((i) => ({
                      id: i.id,
                      href: href(`sales/invoices/${i.id}`),
                      title: i.number ?? "Draft",
                      subtitle: i.customer,
                      meta: formatDate(i.invoiceDate),
                      amount: `₹${formatAmount(i.total)}`,
                      status: <StatusBadge status={i.status} />,
                    }))}
                  />
                ) : (
                <Table>
                  <THead>
                    <tr>
                      {fieldsOn(INVOICE_FIELDS, "list").map((f) =>
                        f.key === "number" || f.key === "date" || f.key === "customer" || f.key === "total" ? (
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
                    {data.items.map((i) => {
                      const link = href(`sales/invoices/${i.id}`);
                      return (
                        <TR
                          key={i.id}
                          className={cn("cursor-pointer hover:bg-hover/60", i.status === "cancelled" && "text-muted-foreground")}
                          onClick={(e) => {
                            if (!(e.target as HTMLElement).closest("a")) router.push(link);
                          }}
                        >
                          {fieldsOn(INVOICE_FIELDS, "list").map((f) => {
                            if (f.key === "number") {
                              return (
                                <TD key={f.key} className="whitespace-nowrap">
                                  <Link href={link} className="font-medium hover:underline">
                                    {i.number ?? <span className="text-muted-foreground">Draft</span>}
                                  </Link>
                                </TD>
                              );
                            }
                            if (f.key === "date") {
                              return (
                                <TD key={f.key} className="whitespace-nowrap tabular-nums">
                                  <div>{formatDate(i.invoiceDate)}</div>
                                  <div className="text-[0.75rem] text-muted-foreground">Due {formatDate(i.dueDate)}</div>
                                </TD>
                              );
                            }
                            if (f.key === "customer") {
                              return (
                                <TD key={f.key}>
                                  <div className="font-medium">{i.customer}</div>
                                  {i.gstin && <code className="text-[0.75rem] text-muted-foreground">{i.gstin}</code>}
                                </TD>
                              );
                            }
                            if (f.key === "branchList") return <TD key={f.key} className="text-[0.8125rem]">{i.branch.name}</TD>;
                            if (f.key === "taxable") return <TD key={f.key} className="text-right tabular-nums">{formatAmount(i.subtotal)}</TD>;
                            if (f.key === "gst") return <TD key={f.key} className="text-right tabular-nums">{formatAmount(i.tax)}</TD>;
                            if (f.key === "total") {
                              return (
                                <TD key={f.key} className="text-right font-medium tabular-nums">
                                  ₹{formatAmount(i.total)}
                                  {i.paymentStatus === "partly_paid" && (
                                    <div className="text-[0.75rem] font-normal text-muted-foreground">₹{formatAmount(i.balance)} owed</div>
                                  )}
                                </TD>
                              );
                            }
                            if (f.key === "status") {
                              return (
                                <TD key={f.key}>
                                  <span className="flex flex-wrap gap-1">
                                    <StatusBadge status={i.status} />
                                    <PaymentStatusBadge status={i.paymentStatus} />
                                  </span>
                                </TD>
                              );
                            }
                            return <TD key={f.key}>—</TD>;
                          })}
                          <QtyCell quantity={i.quantity} />
                          <ChangedCell by={i.updatedBy} at={i.updatedAt} />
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
    </SalesPage>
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

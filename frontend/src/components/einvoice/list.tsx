"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import { FileCheck2, Search, X } from "lucide-react";
import { KIND_LABEL, kindOf, MODE_LABEL, type EInvoiceListStatus, type EInvoiceRow, type EInvoicesResponse } from "@/lib/einvoice";
import { formatAmount, useSales } from "@/lib/sales";
import { cn, formatDateTime } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, Pager, SalesPage, Segmented } from "@/components/sales/shared";

const STATUS: Record<EInvoiceRow["status"], { label: string; tone: "neutral" | "success" | "danger" | "warning" }> = {
  pending: { label: "Not reported", tone: "warning" },
  generated: { label: "IRN issued", tone: "success" },
  failed: { label: "Refused", tone: "danger" },
  cancelled: { label: "Cancelled", tone: "neutral" },
};

/** Every B2B and export invoice and credit note e-invoicing covers, with where each stands on the portal. */
export function EInvoicesView() {
  const { company, branchId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const status = get("status") as EInvoiceListStatus;
  const page = Number(get("page")) || 1;
  const [search, setSearch] = useState(get("q"));
  const timer = useRef<number | undefined>(undefined);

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

  const query = new URLSearchParams({ status, q: get("q"), page: String(page) });
  if (get("pageSize")) query.set("pageSize", get("pageSize"));
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useSales<EInvoicesResponse>(`einvoices?${query}`, { keepPrevious: true });
  const counts = list.data?.counts;
  const settings = list.data?.settings;
  const filtered = !!(get("q") || get("branch"));

  return (
    <SalesPage
      resource="sales.invoice"
      root="E-Documents"
      title="E-invoices"
      description="B2B and export invoices and credit notes that need an IRN from the GST portal, and the IRN each one got."
    >
      {settings && !settings.enabled && (
        <Alert className="mb-4" title="E-invoicing is off for this company">
          A company admin can switch it on under Admin, Company settings, E-invoicing. Until then nothing here is reported.
        </Alert>
      )}
      {settings?.enabled && settings.mode === "sandbox" && (
        <Alert className="mb-4" title="Sandbox mode">
          IRNs made here are for testing and are not valid on the GST portal. Covers documents dated from {formatDate(settings.appliesFrom)}.
        </Alert>
      )}

      <div className="mb-4">
        <Segmented<EInvoiceListStatus>
          label="Status"
          value={status}
          onChange={(v) => setParams({ status: v })}
          options={[
            { value: "", label: "All", count: counts?.[""] },
            { value: "pending", label: "Not reported", count: counts?.pending },
            { value: "generated", label: "IRN issued", count: counts?.generated },
            { value: "failed", label: "Refused", count: counts?.failed },
            { value: "cancelled", label: "Cancelled", count: counts?.cancelled },
          ]}
        />
      </div>

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 lg:flex-row lg:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search e-invoices"
              placeholder="Search by number, customer, GSTIN or IRN…"
              className="h-9 pl-9"
              value={search}
              onChange={(e) => onSearch(e.target.value)}
            />
          </div>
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
                setParams({ q: "", branch: "" });
              }}
            >
              <X />
              Clear
            </Button>
          )}
        </div>
        <Loaded query={list} rows={8}>
          {(data) =>
            data.items.length === 0 ? (
              <EmptyState icon={<FileCheck2 />} title={filtered || status ? "Nothing matches these filters" : "No documents need an e-invoice yet"}>
                {!filtered && !status && "Approved invoices and credit notes to customers with a GSTIN show up here."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      <TH>Document</TH>
                      <TH>Date</TH>
                      <TH>Customer</TH>
                      <TH>Branch</TH>
                      <TH className="text-right">Total</TH>
                      <TH>E-invoice</TH>
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((i) => {
                      const link = href(
                        i.docType === "sales.invoice"
                          ? `sales/invoices/${i.docId}`
                          : i.docType === "pos.sale"
                            ? `pos/sales/${i.docId}`
                            : `sales/credit-notes/${i.docId}`,
                      );
                      const st = STATUS[i.status];
                      return (
                        <TR
                          key={`${kindOf(i.docType)}-${i.docId}`}
                          className="cursor-pointer hover:bg-hover/60"
                          onClick={(e) => {
                            if (!(e.target as HTMLElement).closest("a")) router.push(link);
                          }}
                        >
                          <TD className="whitespace-nowrap">
                            <Link href={link} className="font-medium hover:underline">
                              {i.number}
                            </Link>
                            <div className="text-[0.75rem] text-muted-foreground">{KIND_LABEL[kindOf(i.docType)]}</div>
                          </TD>
                          <TD className="whitespace-nowrap tabular-nums">{formatDate(i.date)}</TD>
                          <TD>
                            <div className="font-medium">{i.customer}</div>
                            <code className="text-[0.75rem] text-muted-foreground">{i.gstin || "Export"}</code>
                          </TD>
                          <TD className="text-[0.8125rem]">{i.branch}</TD>
                          <TD className="text-right font-medium tabular-nums">₹{formatAmount(i.total)}</TD>
                          <TD>
                            <span className="flex flex-wrap gap-1">
                              <Badge tone={st.tone}>{st.label}</Badge>
                              {i.mode === "sandbox" && <Badge tone="warning">{MODE_LABEL.sandbox}</Badge>}
                            </span>
                            {i.ackNo && (
                              <div className="mt-1 text-[0.75rem] text-muted-foreground">
                                Ack {i.ackNo} · {formatDateTime(i.ackAt)}
                              </div>
                            )}
                            {i.status === "failed" && i.error && <div className="mt-1 max-w-xs text-[0.75rem] text-destructive">{i.error}</div>}
                          </TD>
                        </TR>
                      );
                    })}
                  </tbody>
                </Table>
                <Pager page={data.page} pageSize={data.pageSize} total={data.total} onPage={(p) => setParams({ page: String(p) }, true)} onPageSize={(n) => setParams({ pageSize: String(n) })} />
              </div>
            )
          }
        </Loaded>
      </Card>
    </SalesPage>
  );
}

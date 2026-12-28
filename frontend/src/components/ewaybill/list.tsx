"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import { Search, Truck, X } from "lucide-react";
import { EWB_MODE_LABEL, ewbExpired, ewbKindOf, type EWayBillListStatus, type EWayBillRow, type EWayBillsResponse } from "@/lib/ewaybill";
import { formatAmount, useSales } from "@/lib/sales";
import { cn, formatDateTime } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Alert, Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, Pager, SalesPage, Segmented } from "@/components/sales/shared";

const STATUS: Record<EWayBillRow["status"], { label: string; tone: "neutral" | "success" | "danger" | "warning" }> = {
  pending: { label: "Not made", tone: "warning" },
  generated: { label: "Made", tone: "success" },
  failed: { label: "Refused", tone: "danger" },
  cancelled: { label: "Cancelled", tone: "neutral" },
};

type KindFilter = "" | "invoice" | "transfer";

/** Every approved invoice and stock transfer whose goods need an e-way bill, and every e-way bill made. */
export function EWayBillsView() {
  const { company, branchId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const status = get("status") as EWayBillListStatus;
  const kind = get("kind") as KindFilter;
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

  const query = new URLSearchParams({ status, kind, q: get("q"), page: String(page) });
  if (get("pageSize")) query.set("pageSize", get("pageSize"));
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useSales<EWayBillsResponse>(`ewaybills?${query}`, { keepPrevious: true });
  const counts = list.data?.counts;
  const settings = list.data?.settings;
  const filtered = !!(get("q") || get("branch"));

  return (
    <SalesPage
      resource="sales.invoice"
      root="E-Documents"
      title="E-way bills"
      description="Invoices and stock transfers whose goods need an e-way bill before they move, and the e-way bill each one got."
    >
      {settings && !settings.enabled && (
        <Alert className="mb-4" title="E-way bills are off for this company">
          A company admin can switch them on under Admin, Company settings, E-way bills.
        </Alert>
      )}
      {settings?.enabled && settings.mode === "sandbox" && (
        <Alert className="mb-4" title="Sandbox mode">
          E-way bills made here are for testing and are not valid for moving goods. Needed above ₹{formatAmount(settings.threshold)}.
        </Alert>
      )}

      <div className="mb-4 flex flex-wrap gap-3">
        <Segmented<EWayBillListStatus>
          label="Status"
          value={status}
          onChange={(v) => setParams({ status: v })}
          options={[
            { value: "", label: "All", count: counts?.[""] },
            { value: "pending", label: "Not made", count: counts?.pending },
            { value: "generated", label: "Made", count: counts?.generated },
            { value: "failed", label: "Refused", count: counts?.failed },
            { value: "cancelled", label: "Cancelled", count: counts?.cancelled },
          ]}
        />
        <Segmented<KindFilter>
          label="Document"
          value={kind}
          onChange={(v) => setParams({ kind: v })}
          options={[
            { value: "", label: "All" },
            { value: "invoice", label: "Invoices" },
            { value: "transfer", label: "Transfers" },
          ]}
        />
      </div>

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 lg:flex-row lg:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search e-way bills"
              placeholder="Search by number, party, e-way bill or vehicle…"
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
              <EmptyState icon={<Truck />} title={filtered || status || kind ? "Nothing matches these filters" : "No documents need an e-way bill yet"}>
                {!filtered && !status && !kind && "Approved invoices and transfers with goods above the limit show up here."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      <TH>Document</TH>
                      <TH>Date</TH>
                      <TH>To</TH>
                      <TH>Branch</TH>
                      <TH className="text-right">Goods value</TH>
                      <TH>E-way bill</TH>
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((i) => {
                      const link = href(i.docType === "sales.invoice" ? `sales/invoices/${i.docId}` : `inventory/transfers/${i.docId}`);
                      const st = STATUS[i.status];
                      return (
                        <TR
                          key={`${ewbKindOf(i.docType)}-${i.docId}`}
                          className="cursor-pointer hover:bg-hover/60"
                          onClick={(e) => {
                            if (!(e.target as HTMLElement).closest("a")) router.push(link);
                          }}
                        >
                          <TD className="whitespace-nowrap">
                            <Link href={link} className="font-medium hover:underline">
                              {i.number}
                            </Link>
                            <div className="text-[0.75rem] text-muted-foreground">{i.docType === "sales.invoice" ? "Invoice" : "Stock transfer"}</div>
                          </TD>
                          <TD className="whitespace-nowrap tabular-nums">{formatDate(i.date)}</TD>
                          <TD className="font-medium">{i.party}</TD>
                          <TD className="text-[0.8125rem]">{i.branch}</TD>
                          <TD className="text-right font-medium tabular-nums">₹{formatAmount(i.value)}
                            {!i.required && <div className="text-[0.75rem] font-normal text-muted-foreground">within limit</div>}
                          </TD>
                          <TD>
                            <span className="flex flex-wrap gap-1">
                              <Badge tone={st.tone}>{st.label}</Badge>
                              {i.status === "generated" && ewbExpired(i.validUpto) && <Badge tone="danger">Expired</Badge>}
                              {i.status === "generated" && !i.validUpto && <Badge tone="warning">Vehicle pending</Badge>}
                              {i.mode === "sandbox" && <Badge tone="warning">{EWB_MODE_LABEL.sandbox}</Badge>}
                            </span>
                            {i.ewbNo && (
                              <div className="mt-1 text-[0.75rem] text-muted-foreground">
                                <span className="font-mono">{i.ewbNo}</span>
                                {i.vehicleNo && <> · {i.vehicleNo}</>}
                                {i.validUpto && <> · till {formatDateTime(i.validUpto)}</>}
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

"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowDownLeft, ArrowUpRight, BookOpen, Download, PackageSearch, Search, Warehouse, X } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import {
  downloadFile,
  formatAmount,
  formatQty,
  isNegative,
  useInventory,
  type CostLayersResponse,
  type DocType,
  type LedgerItemOption,
  type LedgerResponse,
  type StockFilter,
  type StockResponse,
} from "@/lib/inventory";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { today } from "@/components/admin/shared";
import { useCompany } from "@/components/shell/context";
import { docPath, docResource, formatDate, InventoryPage, Loaded, Lookup, Pager, Segmented, useSeesCost } from "./shared";

type View = "stock" | "moves";

/** Filters live in the address, so going back from a document returns to the same view. */
function useParamsState() {
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const set = (next: Record<string, string>, keepPage = false) => {
    const p = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (v) p.set(k, v);
      else p.delete(k);
    }
    if (!keepPage) p.delete("page");
    router.replace(`${pathname}${p.size ? `?${p}` : ""}`, { scroll: false });
  };
  return { get, set };
}

export function StockView() {
  const { get, set } = useParamsState();
  const view: View = get("view") === "moves" ? "moves" : "stock";
  return (
    <InventoryPage
      resource="inventory.stock_ledger"
      title="Stock ledger"
      description="Stock on hand at each branch, and every movement behind it. Approved invoices, bills, adjustments and transfers write here."
    >
      <Segmented<View>
        label="View"
        className="mb-4"
        value={view}
        onChange={(v) => set({ view: v === "stock" ? "" : v, item: "", type: "", from: "", to: "", q: "", filter: "", asOf: "" })}
        options={[
          { value: "stock", label: "Stock on hand" },
          { value: "moves", label: "Movements" },
        ]}
      />
      {view === "stock" ? <StockOnHand /> : <Movements />}
    </InventoryPage>
  );
}

function BranchFilter({ value, onChange, branches }: { value: string; onChange: (v: string) => void; branches: { id: string; name: string }[] }) {
  const { branchId } = useCompany();
  if (branchId || branches.length < 2) return null;
  return (
    <Select aria-label="Branch" className="w-44 [&_select]:h-9" value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="">All branches</option>
      {branches.map((b) => (
        <option key={b.id} value={b.id}>
          {b.name}
        </option>
      ))}
    </Select>
  );
}

function StockOnHand() {
  const { companyId, branchId, company } = useCompany();
  const cost = useSeesCost();
  const { get, set } = useParamsState();
  const filter = get("filter") as StockFilter;
  const [search, setSearch] = useState(get("q"));
  const timer = useRef<number | undefined>(undefined);
  const query = new URLSearchParams({ q: get("q"), asOf: get("asOf"), filter, page: get("page") || "1" });
  if (get("pageSize")) query.set("pageSize", get("pageSize"));
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useInventory<StockResponse>(`stock?${query}`, { keepPrevious: true });
  // The branch filter lists the branches of the unfiltered view, so a choice can be undone.
  const allBranches = useInventory<StockResponse>("stock?page=1", { enabled: !branchId });

  const exportCsv = useMutation({
    mutationFn: () => {
      const p = new URLSearchParams(query);
      p.delete("page");
      return downloadFile(`/c/${companyId}/inventory/stock/export?${p}`, branchId);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const filtered = !!(get("q") || get("asOf") || get("branch"));
  const counts = list.data?.counts;
  const workingBranch = branchId ? company.branches.find((b) => b.id === branchId)?.name : null;

  return (
    <>
      <div className="mb-4 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <Segmented<StockFilter>
          label="Show"
          value={filter}
          onChange={(v) => set({ filter: v })}
          options={[
            { value: "", label: "All goods", count: counts?.[""] },
            { value: "instock", label: "In stock", count: counts?.instock },
            { value: "low", label: "Low", count: counts?.low },
            { value: "negative", label: "Below zero", count: counts?.negative },
          ]}
        />
        {list.data && cost && (
          <p className="text-sm text-muted-foreground">
            Value at average cost{workingBranch ? ` at ${workingBranch}` : ""}
            {get("asOf") ? ` on ${formatDate(get("asOf"))}` : ""}:{" "}
            <span className="font-semibold tabular-nums text-foreground">₹{formatAmount(list.data.value)}</span>
          </p>
        )}
      </div>
      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label="Search items"
              placeholder="Search by item name, code or HSN…"
              className="h-9 pl-9"
              value={search}
              onChange={(e) => {
                const v = e.target.value;
                setSearch(v);
                window.clearTimeout(timer.current);
                timer.current = window.setTimeout(() => set({ q: v.trim() }), 300);
              }}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
              As of
              <Input type="date" className="h-9 w-[9.5rem]" value={get("asOf")} max={today()} onChange={(e) => set({ asOf: e.target.value })} />
            </label>
            <BranchFilter value={get("branch")} onChange={(v) => set({ branch: v })} branches={allBranches.data?.branches ?? []} />
            {filtered && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  window.clearTimeout(timer.current);
                  setSearch("");
                  set({ q: "", asOf: "", branch: "" });
                }}
              >
                <X />
                Clear
              </Button>
            )}
            {list.data?.can.download && (
              <Button variant="outline" size="sm" className="h-9" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
                <Download />
                Export
              </Button>
            )}
          </div>
        </div>
        <Loaded query={list} rows={8}>
          {(data) =>
            data.items.length === 0 ? (
              <EmptyState icon={<Warehouse />} title={filtered || filter ? "No goods match these filters" : "No goods yet"}>
                {!filtered && !filter && "Add goods under Items, then record opening stock with a stock adjustment."}
              </EmptyState>
            ) : (
              <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
                <Table>
                  <THead>
                    <tr>
                      <TH>Item</TH>
                      {data.branches.length > 1 &&
                        data.branches.map((b) => (
                          <TH key={b.id} className="text-right" title={b.name}>
                            {b.code}
                          </TH>
                        ))}
                      <TH className="text-right">{data.branches.length > 1 ? "Total" : "On hand"}</TH>
                      {cost && <TH className="text-right">Avg cost</TH>}
                      {cost && <TH className="text-right">Value</TH>}
                      <TH>
                        <span className="sr-only">Flags</span>
                      </TH>
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((s) => (
                      <TR
                        key={s.id}
                        className="cursor-pointer hover:bg-hover/60"
                        onClick={() => set({ view: "moves", item: s.id, q: "", filter: "", asOf: "" })}
                      >
                        <TD>
                          <div className="font-medium">{s.name}</div>
                          <div className="text-[0.75rem] text-muted-foreground">
                            <code>{s.code}</code> · per {s.unit}
                            {Number(s.reorderLevel) > 0 && ` · reorder at ${formatQty(s.reorderLevel)}`}
                          </div>
                        </TD>
                        {data.branches.length > 1 &&
                          data.branches.map((b) => {
                            const q = s.byBranch[b.id];
                            const low = s.lowAt.includes(b.id);
                            return (
                              <TD
                                key={b.id}
                                title={low ? `At or below the reorder level at ${b.name}` : undefined}
                                className={cn(
                                  "text-right tabular-nums",
                                  !q && "text-muted-foreground",
                                  low && "font-medium text-warning",
                                  isNegative(q) && "font-medium text-destructive",
                                )}
                              >
                                {q ? formatQty(q) : "—"}
                              </TD>
                            );
                          })}
                        <TD className={cn("text-right font-medium tabular-nums", isNegative(s.total) && "text-destructive")}>
                          {formatQty(s.total)} <span className="font-normal text-muted-foreground">{s.unit}</span>
                          {s.inTransit && (
                            <div className="text-xs font-normal text-muted-foreground" title="Sent by approved transfers, not received yet">
                              +{formatQty(s.inTransit)} in transit
                            </div>
                          )}
                        </TD>
                        {cost && <TD className="text-right tabular-nums text-muted-foreground">{s.averageCost ? formatAmount(s.averageCost) : "—"}</TD>}
                        {cost && <TD className="text-right tabular-nums">{formatAmount(s.value)}</TD>}
                        <TD>
                          {s.negative ? <Badge tone="danger">Below zero</Badge> : s.low ? <Badge tone="warning">Low</Badge> : null}
                        </TD>
                      </TR>
                    ))}
                  </tbody>
                </Table>
                <Pager page={data.page} pageSize={data.pageSize} total={data.total} onPage={(p) => set({ page: String(p) }, true)} onPageSize={(n) => set({ pageSize: String(n) })} />
              </div>
            )
          }
        </Loaded>
      </Card>
      <p className="mt-3 text-[0.8125rem] text-muted-foreground">
        Stock is valued at {list.data?.costingMethod === "fifo" ? "FIFO cost: what the oldest receipts still in stock cost" : "weighted average cost"}. Low means at or below the reorder level at one of the branches shown: the branch&apos;s own level if
        the item sets one, otherwise the item&apos;s level wherever the branch has held the item. Sales invoices
        can take stock below zero; count it and approve a stock adjustment to correct it.
      </p>
    </>
  );
}

function Movements() {
  const { companyId, branchId, perms, href } = useCompany();
  const cost = useSeesCost();
  const { get, set } = useParamsState();
  const item = get("item");
  const query = new URLSearchParams({ item, type: get("type"), from: get("from"), to: get("to"), page: get("page") || "1" });
  if (get("pageSize")) query.set("pageSize", get("pageSize"));
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useInventory<LedgerResponse>(`ledger?${query}`, { keepPrevious: true });
  const allBranches = useInventory<LedgerResponse>("ledger?page=1", { enabled: !branchId });

  const exportCsv = useMutation({
    mutationFn: () => {
      const p = new URLSearchParams(query);
      p.delete("page");
      return downloadFile(`/c/${companyId}/inventory/ledger/export?${p}`, branchId);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const filtered = !!(item || get("type") || get("from") || get("to") || get("branch"));
  const summary = list.data?.summary;
  const unit = summary?.item.unit ?? "";

  return (
    <Card className="overflow-hidden">
      <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:items-center">
        <div className="flex-1">
          {item && summary ? (
            <div className="flex h-9 items-center justify-between gap-2 rounded-lg border bg-muted/30 px-3">
              <span className="truncate text-sm">
                <span className="font-medium">{summary.item.name}</span> <code className="text-[0.75rem] text-muted-foreground">{summary.item.code}</code>
              </span>
              <Button variant="ghost" size="icon-sm" aria-label="Show every item" onClick={() => set({ item: "" })}>
                <X />
              </Button>
            </div>
          ) : (
            <Lookup<LedgerItemOption>
              module="inventory"
              id="ledger-item"
              ariaLabel="Item"
              className="h-9"
              placeholder="Choose an item to see its balance…"
              path={(q) => `stock/items?q=${encodeURIComponent(q)}`}
              onPick={(it) => set({ item: it.id })}
              render={(it) => (
                <>
                  <div className="font-medium">{it.name}</div>
                  <div className="text-[0.75rem] text-muted-foreground">
                    {it.code} · per {it.unit}
                    {!it.isActive && " · inactive"}
                  </div>
                </>
              )}
              empty={
                <span className="flex items-center gap-2">
                  <PackageSearch className="size-4" />
                  No goods match.
                </span>
              }
            />
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Select aria-label="Document type" className="w-44 [&_select]:h-9" value={get("type")} onChange={(e) => set({ type: e.target.value })}>
            <option value="">Every document</option>
            {Object.entries(list.data?.docTypes ?? {}).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </Select>
          <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
            From
            <Input type="date" className="h-9 w-[9.5rem]" value={get("from")} max={get("to") || today()} onChange={(e) => set({ from: e.target.value })} />
          </label>
          <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
            to
            <Input type="date" className="h-9 w-[9.5rem]" value={get("to")} min={get("from") || undefined} max={today()} onChange={(e) => set({ to: e.target.value })} />
          </label>
          <BranchFilter value={get("branch")} onChange={(v) => set({ branch: v })} branches={allBranches.data?.branches ?? []} />
          {filtered && (
            <Button variant="ghost" size="sm" onClick={() => set({ item: "", type: "", from: "", to: "", branch: "" })}>
              <X />
              Clear
            </Button>
          )}
          {list.data?.can.download && (
            <Button variant="outline" size="sm" className="h-9" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
              <Download />
              Export
            </Button>
          )}
        </div>
      </div>

      {summary && (
        <div className="grid grid-cols-2 gap-px border-b bg-border sm:grid-cols-4">
          <Figure label={get("from") ? `Opening on ${formatDate(get("from"))}` : "Opening"} value={summary.opening} unit={unit} />
          <Figure label="In" value={summary.in} unit={unit} icon={<ArrowDownLeft className="size-4 text-success" />} />
          <Figure label="Out" value={summary.out} unit={unit} icon={<ArrowUpRight className="size-4 text-destructive" />} />
          <Figure label={get("to") ? `Closing on ${formatDate(get("to"))}` : "Closing"} value={summary.closing} unit={unit} strong
            note={cost ? `₹${formatAmount(summary.closingValue)} at cost` : undefined}
          />
        </div>
      )}
      {item && summary && cost && <CostLayers item={item} branch={branchId ? "" : get("branch")} unit={unit} />}

      <Loaded query={list} rows={8}>
        {(data) =>
          data.items.length === 0 ? (
            <EmptyState icon={<BookOpen />} title={filtered ? "No movement matches these filters" : "No stock movements yet"}>
              {!filtered && "Approving a purchase bill, sales invoice, stock adjustment or transfer records its movements here."}
            </EmptyState>
          ) : (
            <div className={cn(list.isPlaceholderData && "opacity-60 transition-opacity")}>
              <Table>
                <THead>
                  <tr>
                    <TH>Date</TH>
                    <TH>Document</TH>
                    {!data.summary && <TH>Item</TH>}
                    <TH>Branch</TH>
                    <TH>Details</TH>
                    <TH className="text-right">In</TH>
                    <TH className="text-right">Out</TH>
                    {cost && <TH className="text-right">Cost</TH>}
                    {cost && <TH className="text-right">Value</TH>}
                    {data.summary && <TH className="text-right">Balance</TH>}
                  </tr>
                </THead>
                <tbody>
                  {data.items.map((m) => {
                    const out = m.qty.startsWith("-");
                    const qty = out ? m.qty.slice(1) : m.qty;
                    const valueOnly = Number(m.qty) === 0;
                    const open = can(perms, docResource[m.docType], "VIEW", branchId);
                    return (
                      <TR key={m.id} className={cn(m.reversal && "text-muted-foreground")}>
                        <TD className="whitespace-nowrap tabular-nums">{formatDate(m.date)}</TD>
                        <TD className="whitespace-nowrap">
                          {open ? (
                            <Link href={href(docPath[m.docType](m.docId))} className="font-medium hover:underline">
                              {m.docNo}
                            </Link>
                          ) : (
                            <span className="font-medium">{m.docNo}</span>
                          )}
                          <div className="text-[0.75rem] text-muted-foreground">
                            {data.docTypes[m.docType as DocType]}
                            {m.reversal && " · cancelled"}
                          </div>
                        </TD>
                        {!data.summary && (
                          <TD>
                            <button type="button" className="text-left hover:underline" onClick={() => set({ item: m.item.id })}>
                              {m.item.name}
                            </button>
                            <div className="text-[0.75rem] text-muted-foreground">
                              <code>{m.item.code}</code>
                            </div>
                          </TD>
                        )}
                        <TD className="text-[0.8125rem]">{m.branch.name}</TD>
                        <TD className="text-[0.8125rem]">{m.reversal ? `Reversal: ${m.narration}` : m.narration}</TD>
                        <TD className="text-right tabular-nums text-success">{out || valueOnly ? "" : formatQty(qty)}</TD>
                        <TD className="text-right tabular-nums text-destructive">{out ? formatQty(qty) : ""}</TD>
                        {cost && <TD className="text-right tabular-nums text-muted-foreground">{Number(m.rate) ? formatAmount(m.rate) : "—"}</TD>}
                        {cost && <TD className={cn("text-right tabular-nums", isNegative(m.value) && "text-destructive")}>{formatAmount(m.value)}</TD>}
                        {data.summary && (
                          <TD className={cn("text-right font-medium tabular-nums", isNegative(m.balance) && "text-destructive")}>{formatQty(m.balance)}</TD>
                        )}
                      </TR>
                    );
                  })}
                </tbody>
              </Table>
              <Pager page={data.page} pageSize={data.pageSize} total={data.total} onPage={(p) => set({ page: String(p) }, true)} onPageSize={(n) => set({ pageSize: String(n) })} />
            </div>
          )
        }
      </Loaded>
      {!summary && list.data && list.data.items.length > 0 && (
        <p className="border-t px-4 py-2.5 text-[0.8125rem] text-muted-foreground">Latest first. Choose an item to see its running balance.</p>
      )}
    </Card>
  );
}

/** Under FIFO, the receipts still in stock for one item, oldest first: the next goods out take the first one's cost. */
function CostLayers({ item, branch, unit }: { item: string; branch: string; unit: string }) {
  const query = new URLSearchParams({ item });
  if (branch) query.set("branch", branch);
  const layers = useInventory<CostLayersResponse>(`stock/layers?${query}`);
  const data = layers.data;
  if (!data || data.costingMethod !== "fifo") return null;
  return (
    <div className="border-b px-4 py-3">
      <p className="text-[0.8125rem] font-medium">Cost batches now in stock (FIFO)</p>
      {data.layers.length === 0 ? (
        <p className="mt-1 text-[0.8125rem] text-muted-foreground">Nothing in stock, so no batches.</p>
      ) : (
        <>
          <ul className="mt-2 flex flex-wrap gap-2">
            {data.layers.map((l, i) => (
              <li key={`${l.branchId}-${l.seq}`} className="rounded-lg border bg-muted/30 px-3 py-1.5 text-[0.8125rem] tabular-nums">
                {i === 0 || data.layers[i - 1].branchId !== l.branchId ? <Badge tone="outline" className="mr-2">{l.branch}</Badge> : null}
                {formatQty(l.qty)} {unit} @ ₹{formatAmount(l.rate)}
                <span className="text-muted-foreground"> · since {formatDate(l.received)}</span>
              </li>
            ))}
          </ul>
          <p className="mt-2 text-[0.75rem] text-muted-foreground">At each location the first batch leaves first.</p>
        </>
      )}
    </div>
  );
}

function Figure({
  label,
  value,
  unit,
  icon,
  strong,
  note,
}: {
  label: string;
  value: string;
  unit: string;
  icon?: React.ReactNode;
  strong?: boolean;
  note?: string;
}) {
  return (
    <div className="bg-card px-4 py-3">
      <p className="flex items-center gap-1.5 text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">
        {icon}
        {label}
      </p>
      <p className={cn("mt-1 tabular-nums", strong ? "text-lg font-semibold" : "text-base font-medium", isNegative(value) && "text-destructive")}>
        {formatQty(value)} <span className="text-[0.8125rem] font-normal text-muted-foreground">{unit}</span>
      </p>
      {note && <p className="text-[0.75rem] tabular-nums text-muted-foreground">{note}</p>}
    </div>
  );
}

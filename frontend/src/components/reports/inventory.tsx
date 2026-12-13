"use client";

import Link from "next/link";
import { formatAmount } from "@/lib/documents";
import { formatQty } from "@/lib/inventory";
import { useReport, type AgeingReport, type InventoryResponse, type InventoryView, type MovementReport } from "@/lib/reports";
import { cn } from "@/lib/utils";
import { Card } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import {
  Empty,
  formatDate,
  Loaded,
  numCls,
  PrintCopy,
  ReportFilters,
  ReportsPage,
  Segmented,
  tableCls,
  thCls,
  useBranchName,
  useReportParams,
} from "./shared";

const TITLES: Record<InventoryView, string> = { movement: "Stock movement", ageing: "Stock ageing" };

/** Stock movement over a period, and the age of the stock on hand. */
export function InventoryReportView() {
  const { branchId } = useCompany();
  const { get, set } = useReportParams();
  const view: InventoryView = get("view") === "ageing" ? "ageing" : "movement";
  const query = new URLSearchParams({ view });
  if (view === "ageing") {
    if (get("asOf")) query.set("asOf", get("asOf"));
  } else {
    if (get("from")) query.set("from", get("from"));
    if (get("to")) query.set("to", get("to"));
  }
  if (!branchId && get("branch")) query.set("branch", get("branch"));

  return (
    <ReportsPage
      resource="reports.inventory"
      title="Inventory reports"
      description="Goods only, read from the stock ledger and valued at weighted average cost, as the stock screens and the accounts are."
      crumbs={[{ label: "Inventory reports" }]}
    >
      <Segmented<InventoryView>
        label="Report"
        className="mb-4"
        value={view}
        onChange={(v) => set({ view: v === "movement" ? "" : v })}
        options={[
          { value: "movement", label: "Stock movement" },
          { value: "ageing", label: "Stock ageing" },
        ]}
      />
      {view === "movement" ? <Movement query={query} /> : <Ageing query={query} />}
    </ReportsPage>
  );
}

function Movement({ query }: { query: URLSearchParams }) {
  const { get, set } = useReportParams();
  const res = useReport<InventoryResponse<MovementReport>>(`inventory?${query}`);
  const d = res.data;
  const branchName = useBranchName(get, d?.branches);
  return (
    <>
      <ReportFilters
        period
        values={{ from: d?.view === "movement" ? d.report.from : undefined, to: d?.view === "movement" ? d.report.to : undefined }}
        get={get}
        set={set}
        branches={d?.branches ?? []}
        canPrint={d?.can.print}
        canDownload={d?.can.download}
        exportPath={`reports/inventory/export?${query}`}
      />
      <Loaded query={res} rows={10}>
        {(data) => {
          if (data.view !== "movement") return null;
          const r = data.report;
          const subtitle = `From ${formatDate(r.from)} to ${formatDate(r.to)} · ${branchName}`;
          return (
            <>
              <Card className={cn("overflow-hidden", res.isPlaceholderData && "opacity-60 transition-opacity")}>
                <div className="flex flex-wrap items-baseline justify-between gap-2 border-b px-5 py-4">
                  <div>
                    <h2 className="text-base font-semibold">{TITLES.movement}</h2>
                    <p className="text-[0.8125rem] text-muted-foreground">{subtitle}</p>
                  </div>
                  {r.value !== "" && <p className="text-sm font-semibold tabular-nums">Closing value ₹{formatAmount(r.value)}</p>}
                </div>
                <MovementTable r={r} ledger={data.can.ledger} branch={data.branch} />
              </Card>
              <p className="mt-3 text-[0.8125rem] text-muted-foreground">
                Over all branches, a transfer counts once as in and once as out. A cancelled document and its reversal are left out of in and out; the balances already net them.
              </p>
              <PrintCopy title={TITLES.movement} subtitle={subtitle}>
                <MovementTable r={r} print />
              </PrintCopy>
            </>
          );
        }}
      </Loaded>
    </>
  );
}

function ItemName({ code, name, to }: { code: string; name: string; to?: string }) {
  return (
    <>
      <span className="mr-2 font-mono text-[0.75rem] text-muted-foreground">{code}</span>
      {to ? (
        <Link href={to} className="hover:underline">
          {name}
        </Link>
      ) : (
        name
      )}
    </>
  );
}

function Qty({ value, unit }: { value: string; unit?: string }) {
  const neg = value.startsWith("-") && /[1-9]/.test(value);
  return (
    <span className={cn(neg && "text-destructive", !/[1-9]/.test(value) && "text-muted-foreground")}>
      {formatQty(value)}
      {unit && <span className="ml-1 text-[0.75rem] text-muted-foreground">{unit}</span>}
    </span>
  );
}

function MovementTable({ r, ledger, branch, print = false }: { r: MovementReport; ledger?: boolean; branch?: string | null; print?: boolean }) {
  const { href } = useCompany();
  if (r.rows.length === 0) return <Empty>No stock movements up to this date.</Empty>;
  const cost = r.value !== ""; // left out for someone without the right to see costs
  const link = (itemId: string) => {
    if (print || !ledger) return undefined;
    const p = new URLSearchParams({ view: "moves", item: itemId, from: r.from, to: r.to });
    if (branch) p.set("branch", branch);
    return href(`inventory/ledger?${p}`);
  };
  return (
    <div className="overflow-x-auto">
      <table className={tableCls(print)}>
        <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className={cn(thCls, "pl-5")}>Item</th>
            <th className={cn(thCls, "text-right")}>Opening</th>
            <th className={cn(thCls, "text-right")}>In</th>
            <th className={cn(thCls, "text-right")}>Out</th>
            <th className={cn(thCls, "text-right")}>Closing</th>
            {cost && <th className={cn(thCls, "text-right")}>Avg cost</th>}
            {cost && <th className={cn(thCls, "pr-5 text-right")}>Closing value</th>}
          </tr>
        </thead>
        <tbody>
          {r.rows.map((row) => (
            <tr key={row.itemId} className="border-t">
              <td className="py-2 pl-5 pr-3">
                <ItemName code={row.code} name={row.name} to={link(row.itemId)} />
              </td>
              <td className={numCls}>
                <Qty value={row.opening} />
              </td>
              <td className={numCls}>
                <Qty value={row.inward} />
              </td>
              <td className={numCls}>
                <Qty value={row.outward} />
              </td>
              <td className={cn(numCls, "font-medium")}>
                <Qty value={row.closing} unit={row.unit} />
              </td>
              {cost && <td className={numCls}>{formatAmount(row.price)}</td>}
              {cost && <td className={cn(numCls, "pr-5 font-medium")}>{formatAmount(row.value)}</td>}
            </tr>
          ))}
        </tbody>
        {cost && (
          <tfoot>
            <tr className="border-t-2 border-foreground/30 font-semibold">
              <td className="py-2.5 pl-5 pr-3" colSpan={6}>
                Total
              </td>
              <td className={cn(numCls, "pr-5")}>{formatAmount(r.value)}</td>
            </tr>
          </tfoot>
        )}
      </table>
    </div>
  );
}

function Ageing({ query }: { query: URLSearchParams }) {
  const { get, set } = useReportParams();
  const res = useReport<InventoryResponse<AgeingReport>>(`inventory?${query}`);
  const d = res.data;
  const branchName = useBranchName(get, d?.branches);
  return (
    <>
      <ReportFilters
        period={false}
        values={{ asOf: d?.view === "ageing" ? d.report.asOf : undefined }}
        get={get}
        set={set}
        branches={d?.branches ?? []}
        canPrint={d?.can.print}
        canDownload={d?.can.download}
        exportPath={`reports/inventory/export?${query}`}
      />
      <Loaded query={res} rows={10}>
        {(data) => {
          if (data.view !== "ageing") return null;
          const r = data.report;
          const subtitle = `As of ${formatDate(r.asOf)} · ${branchName}`;
          return (
            <>
              <Card className={cn("overflow-hidden", res.isPlaceholderData && "opacity-60 transition-opacity")}>
                <div className="flex flex-wrap items-baseline justify-between gap-2 border-b px-5 py-4">
                  <div>
                    <h2 className="text-base font-semibold">{TITLES.ageing}</h2>
                    <p className="text-[0.8125rem] text-muted-foreground">{subtitle}</p>
                  </div>
                  {r.value !== "" && <p className="text-sm font-semibold tabular-nums">Stock value ₹{formatAmount(r.value)}</p>}
                </div>
                <AgeingTable r={r} />
              </Card>
              <p className="mt-3 text-[0.8125rem] text-muted-foreground">
                First in, first out: the stock on hand at each branch is matched to its latest receipts (bills, opening stock, counts and transfers in), and aged from their dates. Values are at the average cost of the stock on hand.
              </p>
              <PrintCopy title={TITLES.ageing} subtitle={subtitle}>
                <AgeingTable r={r} print />
              </PrintCopy>
            </>
          );
        }}
      </Loaded>
    </>
  );
}

function AgeingTable({ r, print = false }: { r: AgeingReport; print?: boolean }) {
  if (r.rows.length === 0) return <Empty>No stock on hand on this date.</Empty>;
  const cost = r.value !== ""; // left out for someone without the right to see costs
  return (
    <div className="overflow-x-auto">
      <table className={tableCls(print)}>
        <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className={cn(thCls, "pl-5")}>Item</th>
            <th className={cn(thCls, "text-right")}>On hand</th>
            {r.labels.map((l) => (
              <th key={l} className={cn(thCls, "text-right")}>
                {l}
              </th>
            ))}
            {cost && <th className={cn(thCls, "pr-5 text-right")}>Value</th>}
          </tr>
        </thead>
        <tbody>
          {r.rows.map((row) => (
            <tr key={row.itemId} className="border-t align-top">
              <td className="py-2 pl-5 pr-3">
                <ItemName code={row.code} name={row.name} />
              </td>
              <td className={numCls}>
                <Qty value={row.quantity} unit={row.unit} />
              </td>
              {row.bands.map((b, i) => (
                <td key={i} className={numCls}>
                  {/[1-9]/.test(b.quantity) ? (
                    <>
                      {cost && <div>{formatAmount(b.value)}</div>}
                      <div className={cn(cost && "text-[0.75rem] text-muted-foreground")}>{formatQty(b.quantity)}</div>
                    </>
                  ) : (
                    <span className="text-muted-foreground">—</span>
                  )}
                </td>
              ))}
              {cost && <td className={cn(numCls, "pr-5 font-medium")}>{formatAmount(row.value)}</td>}
            </tr>
          ))}
        </tbody>
        {cost && (
          <tfoot>
            <tr className="border-t-2 border-foreground/30 font-semibold">
              <td className="py-2.5 pl-5 pr-3" colSpan={2}>
                Total
              </td>
              {r.bands.map((v, i) => (
                <td key={i} className={numCls}>
                  {formatAmount(v)}
                </td>
              ))}
              <td className={cn(numCls, "pr-5")}>{formatAmount(r.value)}</td>
            </tr>
          </tfoot>
        )}
      </table>
    </div>
  );
}

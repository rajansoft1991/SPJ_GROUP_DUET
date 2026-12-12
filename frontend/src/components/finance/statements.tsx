"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { CheckCircle2, Download, Printer, TriangleAlert, X } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import {
  amountOrBlank,
  downloadFile,
  formatAmount,
  formatFixed,
  useStatement,
  type BalanceSheet,
  type ProfitLoss,
  type StatementGroup,
  type StatementResponse,
  type TrialBalance,
} from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/controls";
import { Alert, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, ReportsPage, Segmented } from "./shared";

type View = "trial-balance" | "profit-loss" | "balance-sheet";
const TITLES: Record<View, string> = { "trial-balance": "Trial balance", "profit-loss": "Profit and loss", "balance-sheet": "Balance sheet" };
const subscribe = () => () => {};

/** Trial balance, profit and loss, and balance sheet, read straight from the ledger. */
export function StatementsView() {
  const { companyId, branchId } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const view = (["trial-balance", "profit-loss", "balance-sheet"].includes(get("view")) ? get("view") : "trial-balance") as View;
  const setParams = (next: Record<string, string>) => {
    const p = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (v) p.set(k, v);
      else p.delete(k);
    }
    router.replace(`${pathname}${p.size ? `?${p}` : ""}`, { scroll: false });
  };
  const period = view === "profit-loss";
  const query = new URLSearchParams();
  if (period) {
    if (get("from")) query.set("from", get("from"));
    if (get("to")) query.set("to", get("to"));
  } else if (get("asOf")) query.set("asOf", get("asOf"));
  if (!branchId && get("branch")) query.set("branch", get("branch"));

  return (
    <ReportsPage
      resource="reports.finance"
      title="Financial statements"
      description="Read straight from the ledger: every approved invoice, bill, stock document and journal voucher, as of the dates you choose."
      crumbs={[{ label: "Financial statements" }]}
    >
      <Segmented<View>
        label="Statement"
        className="mb-4"
        value={view}
        onChange={(v) => setParams({ view: v === "trial-balance" ? "" : v })}
        options={[
          { value: "trial-balance", label: "Trial balance" },
          { value: "profit-loss", label: "Profit and loss" },
          { value: "balance-sheet", label: "Balance sheet" },
        ]}
      />
      {view === "trial-balance" && <Statement<TrialBalance> view={view} query={query} get={get} setParams={setParams} companyId={companyId} branchId={branchId} />}
      {view === "profit-loss" && <Statement<ProfitLoss> view={view} query={query} get={get} setParams={setParams} companyId={companyId} branchId={branchId} />}
      {view === "balance-sheet" && <Statement<BalanceSheet> view={view} query={query} get={get} setParams={setParams} companyId={companyId} branchId={branchId} />}
    </ReportsPage>
  );
}

type Any = TrialBalance | ProfitLoss | BalanceSheet;

function Statement<T extends Any>({
  view,
  query,
  get,
  setParams,
  companyId,
  branchId,
}: {
  view: View;
  query: URLSearchParams;
  get: (k: string) => string;
  setParams: (next: Record<string, string>) => void;
  companyId: string;
  branchId: string | null;
}) {
  const { company } = useCompany();
  const res = useStatement<T>(`${view}?${query}`);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);
  const exportCsv = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/reports/finance/${view}/export?${query}`, branchId),
    onError: (e) => toast.error(errorMessage(e)),
  });
  const period = view === "profit-loss";
  const data = res.data;
  const s = data?.statement as Any | undefined;
  const branchName = branchId
    ? company.branches.find((b) => b.id === branchId)?.name
    : get("branch")
      ? data?.branches.find((b) => b.id === get("branch"))?.name
      : "All branches";
  const subtitle = s ? ("from" in s ? `From ${formatDate(s.from)} to ${formatDate(s.to)}` : `As of ${formatDate(s.asOf)}`) : "";

  return (
    <>
      <Card className="mb-6 flex flex-wrap items-center gap-2 p-4">
        {period ? (
          <>
            <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
              From
              <Input type="date" className="h-9 w-[9.5rem]" value={get("from") || (s && "from" in s ? s.from : "")} onChange={(e) => setParams({ from: e.target.value })} />
            </label>
            <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
              to
              <Input type="date" className="h-9 w-[9.5rem]" value={get("to") || (s && "to" in s ? s.to : "")} onChange={(e) => setParams({ to: e.target.value })} />
            </label>
          </>
        ) : (
          <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
            As of
            <Input type="date" className="h-9 w-[9.5rem]" value={get("asOf") || (s && "asOf" in s ? s.asOf : "")} onChange={(e) => setParams({ asOf: e.target.value })} />
          </label>
        )}
        {!branchId && (data?.branches.length ?? 0) > 1 && (
          <Select aria-label="Branch" className="w-44 [&_select]:h-9" value={get("branch")} onChange={(e) => setParams({ branch: e.target.value })}>
            <option value="">All branches</option>
            {data?.branches.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </Select>
        )}
        {(get("from") || get("to") || get("asOf") || get("branch")) && (
          <Button variant="ghost" size="sm" onClick={() => setParams({ from: "", to: "", asOf: "", branch: "" })}>
            <X />
            Clear
          </Button>
        )}
        <div className="ml-auto flex gap-2">
          {data?.can.print && (
            <Button variant="outline" onClick={() => window.print()}>
              <Printer />
              Print
            </Button>
          )}
          {data?.can.download && (
            <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
              <Download />
              Export
            </Button>
          )}
        </div>
      </Card>
      <Loaded query={res} rows={10}>
        {(d) => (
          <>
            <Card className={cn("overflow-hidden", res.isPlaceholderData && "opacity-60 transition-opacity")}>
              <div className="flex flex-wrap items-baseline justify-between gap-2 border-b px-5 py-4">
                <div>
                  <h2 className="text-base font-semibold">{TITLES[view]}</h2>
                  <p className="text-[0.8125rem] text-muted-foreground">
                    {subtitle} · {branchName}
                  </p>
                </div>
                <Check d={d} view={view} />
              </div>
              <Body d={d} view={view} link />
            </Card>
            <Notes view={view} />
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <article className="bg-white p-[10mm] font-sans text-[9.5pt] text-neutral-900">
                    <h1 className="text-[14pt] font-bold">{company.name}</h1>
                    <p className="mb-3 text-neutral-700">
                      {TITLES[view]} · {subtitle} · {branchName}
                    </p>
                    <Body d={d} view={view} />
                    <p className="mt-4 text-[8pt] text-neutral-500">Computer-generated from the ledger.</p>
                  </article>
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </>
  );
}

function Check({ d, view }: { d: StatementResponse<Any>; view: View }) {
  const s = d.statement;
  if (view === "profit-loss") {
    const p = s as ProfitLoss;
    const loss = p.netProfit.startsWith("-");
    return (
      <p className={cn("text-sm font-semibold tabular-nums", loss ? "text-destructive" : "text-success")}>
        {loss ? "Net loss" : "Net profit"} ₹{formatAmount(p.netProfit.replace("-", ""))}
      </p>
    );
  }
  const balanced = (s as TrialBalance | BalanceSheet).balanced;
  return balanced ? (
    <p className="inline-flex items-center gap-1.5 text-[0.8125rem] font-medium text-success">
      <CheckCircle2 className="size-4" />
      {view === "trial-balance" ? "Debits equal credits" : "Assets equal capital and liabilities"}
    </p>
  ) : (
    <p className="inline-flex items-center gap-1.5 text-[0.8125rem] font-medium text-destructive">
      <TriangleAlert className="size-4" />
      Does not balance
    </p>
  );
}

function Body({ d, view, link }: { d: StatementResponse<Any>; view: View; link?: boolean }) {
  const { href } = useCompany();
  const s = d.statement;
  const ledger = (id: string) => {
    if (!link || !d.can.ledger) return undefined;
    const p = new URLSearchParams();
    if ("from" in s) {
      p.set("from", s.from);
      p.set("to", s.to);
    } else p.set("to", s.asOf);
    if (d.branch) p.set("branch", d.branch);
    return href(`finance/accounts/${id}?${p}`);
  };
  if (view === "trial-balance") return <TrialBalanceTable tb={s as TrialBalance} ledger={ledger} print={!link} />;
  if (view === "profit-loss") return <ProfitLossTable p={s as ProfitLoss} ledger={ledger} print={!link} />;
  return <BalanceSheetTable b={s as BalanceSheet} ledger={ledger} print={!link} />;
}

type LedgerLink = (id: string) => string | undefined;

function AccountName({ id, code, name, ledger }: { id: string; code: string; name: string; ledger: LedgerLink }) {
  const to = ledger(id);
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

const tableCls = (print: boolean) => cn("w-full text-sm", print ? "border-collapse text-[9pt]" : "min-w-[36rem]");

function TrialBalanceTable({ tb, ledger, print }: { tb: TrialBalance; ledger: LedgerLink; print: boolean }) {
  if (tb.groups.length === 0) return <Empty />;
  return (
    <div className="overflow-x-auto">
      <table className={tableCls(print)}>
        <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className="px-5 py-2.5 font-medium">Account</th>
            <th className="w-40 px-2 py-2.5 text-right font-medium">Debit</th>
            <th className="w-40 px-5 py-2.5 text-right font-medium">Credit</th>
          </tr>
        </thead>
        {tb.groups.map((g) => (
          <tbody key={g.code}>
            <tr className="border-t bg-muted/20">
              <th className="px-5 py-2 text-left text-[0.8125rem] font-semibold">{g.name}</th>
              <td className="px-2 py-2 text-right text-[0.8125rem] font-semibold tabular-nums">{amountOrBlank(g.debit)}</td>
              <td className="px-5 py-2 text-right text-[0.8125rem] font-semibold tabular-nums">{amountOrBlank(g.credit)}</td>
            </tr>
            {g.accounts.map((a) => (
              <tr key={a.id} className="border-t border-dashed">
                <td className="py-2 pl-9 pr-2">
                  <AccountName id={a.id} code={a.code} name={a.name} ledger={ledger} />
                </td>
                <td className="px-2 py-2 text-right tabular-nums">{amountOrBlank(a.debit)}</td>
                <td className="px-5 py-2 text-right tabular-nums">{amountOrBlank(a.credit)}</td>
              </tr>
            ))}
          </tbody>
        ))}
        <tfoot>
          <tr className="border-t-2 border-foreground/30 font-semibold">
            <td className="px-5 py-3">Total</td>
            <td className="px-2 py-3 text-right tabular-nums">₹{formatAmount(tb.debit)}</td>
            <td className="px-5 py-3 text-right tabular-nums">₹{formatAmount(tb.credit)}</td>
          </tr>
        </tfoot>
      </table>
    </div>
  );
}

/** Rows of groups and their accounts, one amount column, in the section's own direction. */
function Section({ title, groups, ledger, total, sign }: { title: string; groups: StatementGroup[]; ledger: LedgerLink; total?: string; sign?: "add" | "less" }) {
  if (groups.length === 0) return null;
  return (
    <tbody>
      <tr className="border-t bg-muted/20">
        <th colSpan={2} className="px-5 py-2 text-left text-[0.8125rem] font-semibold">
          {sign === "less" ? "Less: " : sign === "add" ? "Add: " : ""}
          {title}
        </th>
      </tr>
      {groups.map((g) => (
        <GroupRows key={g.code} g={g} ledger={ledger} single={groups.length === 1 && g.name === title} />
      ))}
      {total !== undefined && (groups.length > 1 || groups[0].accounts.length > 1) && (
        <tr className="border-t">
          <td className="px-5 py-2 text-[0.8125rem] font-medium">Total {title.toLowerCase()}</td>
          <td className="px-5 py-2 text-right font-medium tabular-nums">{formatAmount(total)}</td>
        </tr>
      )}
    </tbody>
  );
}

function GroupRows({ g, ledger, single }: { g: StatementGroup; ledger: LedgerLink; single: boolean }) {
  return (
    <>
      {!single && (
        <tr className="border-t border-dashed">
          <td className="py-2 pl-9 pr-2 text-[0.8125rem] font-medium text-muted-foreground">{g.name}</td>
          <td className="px-5 py-2 text-right text-[0.8125rem] font-medium tabular-nums text-muted-foreground">{formatAmount(g.total)}</td>
        </tr>
      )}
      {g.accounts.map((a) => (
        <tr key={a.id} className="border-t border-dashed">
          <td className={cn("py-2 pr-2", single ? "pl-9" : "pl-14")}>
            <AccountName id={a.id} code={a.code} name={a.name} ledger={ledger} />
          </td>
          <td className={cn("px-5 py-2 text-right tabular-nums", a.amount?.startsWith("-") && "text-destructive")}>{formatAmount(a.amount)}</td>
        </tr>
      ))}
    </>
  );
}

function ResultRow({ label, value, big }: { label: string; value: string; big?: boolean }) {
  const neg = value.startsWith("-");
  return (
    <tbody>
      <tr className={cn("border-t-2 border-foreground/20", big && "bg-muted/30")}>
        <td className={cn("px-5 py-3 font-semibold", big && "text-base")}>{neg ? label.replace("profit", "loss") : label}</td>
        <td className={cn("px-5 py-3 text-right font-semibold tabular-nums", big && "text-base", neg && "text-destructive")}>
          ₹{formatAmount(value.replace("-", ""))}
        </td>
      </tr>
    </tbody>
  );
}

function ProfitLossTable({ p, ledger, print }: { p: ProfitLoss; ledger: LedgerLink; print: boolean }) {
  const sum = (gs: StatementGroup[]) => gs.reduce((t, g) => t + BigInt((g.total ?? "0").replace(".", "")), BigInt(0));
  const text = (v: bigint) => formatFixed(v, 2);
  if (!p.revenue.length && !p.costOfSales.length && !p.otherIncome.length && !p.expenses.length) return <Empty />;
  return (
    <div className="overflow-x-auto">
      <table className={tableCls(print)}>
        <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className="px-5 py-2.5 font-medium">Particulars</th>
            <th className="w-44 px-5 py-2.5 text-right font-medium">Amount (₹)</th>
          </tr>
        </thead>
        <Section title="Revenue from operations" groups={p.revenue} ledger={ledger} total={text(sum(p.revenue))} />
        <Section title="Cost of sales" groups={p.costOfSales} ledger={ledger} total={text(sum(p.costOfSales))} sign="less" />
        <ResultRow label="Gross profit" value={p.grossProfit} />
        <Section title="Other income" groups={p.otherIncome} ledger={ledger} total={text(sum(p.otherIncome))} sign="add" />
        <Section title="Operating expenses" groups={p.expenses} ledger={ledger} total={text(sum(p.expenses))} sign="less" />
        <ResultRow label="Net profit" value={p.netProfit} big />
      </table>
    </div>
  );
}

function BalanceSheetTable({ b, ledger, print }: { b: BalanceSheet; ledger: LedgerLink; print: boolean }) {
  if (!b.assets.length && !b.equity.length && !b.liabilities.length) return <Empty />;
  const profitNeg = b.profitToDate.startsWith("-");
  return (
    <div className="overflow-x-auto">
      <table className={tableCls(print)}>
        <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className="px-5 py-2.5 font-medium">Particulars</th>
            <th className="w-44 px-5 py-2.5 text-right font-medium">Amount (₹)</th>
          </tr>
        </thead>
        <tbody>
          <tr className="bg-muted/40">
            <th colSpan={2} className="px-5 py-2 text-left text-[0.75rem] font-semibold uppercase tracking-wide">
              Assets
            </th>
          </tr>
        </tbody>
        {b.assets.map((g) => (
          <tbody key={g.code}>
            <GroupRows g={g} ledger={ledger} single={false} />
          </tbody>
        ))}
        <ResultRow label="Total assets" value={b.totalAssets} />
        <tbody>
          <tr className="bg-muted/40">
            <th colSpan={2} className="px-5 py-2 text-left text-[0.75rem] font-semibold uppercase tracking-wide">
              Capital and liabilities
            </th>
          </tr>
        </tbody>
        {b.equity.map((g) => (
          <tbody key={g.code}>
            <GroupRows g={g} ledger={ledger} single={false} />
          </tbody>
        ))}
        <tbody>
          <tr className="border-t border-dashed">
            <td className="py-2 pl-9 pr-2 text-[0.8125rem] font-medium text-muted-foreground">Profit and loss to date</td>
            <td className={cn("px-5 py-2 text-right text-[0.8125rem] font-medium tabular-nums", profitNeg ? "text-destructive" : "text-muted-foreground")}>
              {formatAmount(b.profitToDate)}
            </td>
          </tr>
          <tr className="border-t">
            <td className="px-5 py-2 text-[0.8125rem] font-medium">Total capital and reserves</td>
            <td className="px-5 py-2 text-right font-medium tabular-nums">{formatAmount(b.totalEquity)}</td>
          </tr>
        </tbody>
        {b.liabilities.map((g) => (
          <tbody key={g.code}>
            <GroupRows g={g} ledger={ledger} single={false} />
          </tbody>
        ))}
        <ResultRow label="Total capital and liabilities" value={b.totalEquityAndLiabilities} />
      </table>
    </div>
  );
}

function Empty() {
  return <p className="px-5 py-10 text-center text-sm text-muted-foreground">Nothing is posted for this period yet.</p>;
}

function Notes({ view }: { view: View }) {
  const text: Record<View, string> = {
    "trial-balance":
      "Each account's balance on the date, on its debit or credit side. Approved invoices, bills, stock documents and journal vouchers count; drafts do not. A cancelled document counts together with its reversal, so it adds nothing.",
    "profit-loss":
      "Cost of sales is what the goods sold cost: each item's purchase price on the day its invoice was approved. Stock differences and losses from stock adjustments are added to it. Income and expenses count from approved documents and journal vouchers in the period.",
    "balance-sheet":
      "The books are not closed at year end yet, so the profit or loss of every period so far is shown as one line under capital. Stock in hand is at purchase price.",
  };
  return (
    <Alert className="mt-4" title="How this is worked out">
      {text[view]}
    </Alert>
  );
}

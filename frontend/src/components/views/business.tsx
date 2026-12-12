"use client";

import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { AlertTriangle, ArrowDownLeft, ArrowUpRight, ClipboardCheck, IndianRupee, Landmark, PackageX } from "lucide-react";
import { api } from "@/lib/api";
import { formatAmount, parseFixed, trimZeros } from "@/lib/documents";
import { cn } from "@/lib/utils";
import { Badge, Card, CardBody, CardHeader, Skeleton } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate } from "@/components/admin/shared";

type Due = {
  outstanding: string;
  overdue: string;
  overdueCount: number;
  dueThisWeek: string;
  top: { id: string; name: string; overdue: string; oldestDue: string; documents: number }[];
};

type Dashboard = {
  asOf: string;
  sales?: { today: string; thisMonth: string; lastMonth: string; invoices: number; months: { label: string; value: string }[] };
  receivables?: Due;
  payables?: Due;
  cash?: { total: string; accounts: { id: string; code: string; name: string; balance: string }[] };
  stock?: { count: number; below: { id: string; code: string; name: string; unit: string; branch: string; onHand: string; reorder: string }[] };
  waiting: { key: string; label: string; path: string; count: number }[];
};

const big = (v: string) => parseFixed(v, 2) ?? BigInt(0);

/** Sales, dues, cash, stock alerts and drafts to approve, for the branches the user can see. */
export function BusinessFigures() {
  const { companyId, branchId, company, href } = useCompany();
  const q = useQuery({
    queryKey: ["dashboard", companyId, branchId],
    queryFn: ({ signal }) => api<Dashboard>(`/c/${companyId}/dashboard`, { signal, branchId }),
  });
  if (q.isPending)
    return (
      <div className="mb-6 grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        {[0, 1, 2, 3].map((i) => (
          <Skeleton key={i} className="h-28" />
        ))}
      </div>
    );
  if (q.isError || !q.data) return null;
  const d = q.data;
  const where = branchId ? company.branches.find((b) => b.id === branchId)?.name : null;
  const tiles = [
    d.sales && {
      label: "Sales this month",
      value: d.sales.thisMonth,
      icon: IndianRupee,
      href: "reports/sales",
      note: `Before GST, after credit notes · last month ₹${formatAmount(d.sales.lastMonth)}`,
    },
    d.receivables && {
      label: "Customers owe you",
      value: d.receivables.outstanding,
      icon: ArrowDownLeft,
      href: "sales/invoices",
      note: big(d.receivables.overdue) > BigInt(0) ? `₹${formatAmount(d.receivables.overdue)} overdue` : "Nothing overdue",
      warn: big(d.receivables.overdue) > BigInt(0),
    },
    d.payables && {
      label: "You owe suppliers",
      value: d.payables.outstanding,
      icon: ArrowUpRight,
      href: "purchase/bills",
      note:
        big(d.payables.overdue) > BigInt(0)
          ? `₹${formatAmount(d.payables.overdue)} overdue`
          : `₹${formatAmount(d.payables.dueThisWeek)} due in the next 7 days`,
      warn: big(d.payables.overdue) > BigInt(0),
    },
    d.cash && {
      label: "Cash and bank",
      value: d.cash.total,
      icon: Landmark,
      href: "finance/accounts",
      note: d.cash.accounts.map((a) => `${a.name} ₹${formatAmount(a.balance)}`).join(" · ") || "No cash or bank account",
    },
  ].filter((t) => !!t);

  if (tiles.length === 0 && !d.stock && d.waiting.length === 0) return null;
  const max = d.sales ? d.sales.months.reduce((m, x) => (big(x.value) > m ? big(x.value) : m), BigInt(1)) : BigInt(1);

  return (
    <section className="mb-6 space-y-6" aria-label="Business figures">
      <p className="text-[0.8125rem] text-muted-foreground">
        As of {formatDate(d.asOf)}, from approved documents{where ? ` at ${where}` : " in the branches you can see"}.
      </p>
      {tiles.length > 0 && (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          {tiles.map(({ label, value, icon: Icon, href: to, note, warn }) => (
            <Link key={label} href={href(to)} className="group">
              <Card className="h-full p-5 transition-colors group-hover:border-primary/40">
                <div className="flex items-start justify-between">
                  <p className="text-[0.8125rem] font-medium text-muted-foreground">{label}</p>
                  <span className="flex size-9 items-center justify-center rounded-lg bg-primary/10 text-primary">
                    <Icon className="size-[1.125rem]" />
                  </span>
                </div>
                <p className="mt-2 text-2xl font-semibold tracking-tight tabular-nums">₹{formatAmount(value)}</p>
                <p className={cn("mt-1 line-clamp-2 text-[0.75rem] text-muted-foreground", warn && "font-medium text-warning")}>{note}</p>
              </Card>
            </Link>
          ))}
        </div>
      )}

      <div className="grid gap-6 xl:grid-cols-3">
        {d.sales && (
          <Card>
            <CardHeader title="Sales by month" description={`Before GST, after credit notes. Today ₹${formatAmount(d.sales.today)}.`} />
            <CardBody>
              <div className="flex h-40 items-end gap-2" role="img" aria-label="Sales for the last six months">
                {d.sales.months.map((m) => {
                  const pct = Number((big(m.value) * BigInt(1000)) / max) / 10;
                  return (
                    <div key={m.label} className="flex h-full flex-1 flex-col items-center justify-end gap-1">
                      <span className="text-[0.6875rem] tabular-nums text-muted-foreground">{big(m.value) > BigInt(0) ? short(m.value) : ""}</span>
                      <div className="w-full rounded-t bg-primary/80" style={{ height: `${Math.max(pct, big(m.value) > BigInt(0) ? 2 : 0)}%` }} title={`₹${formatAmount(m.value)}`} />
                      <span className="text-[0.6875rem] text-muted-foreground">{m.label.slice(0, 3)}</span>
                    </div>
                  );
                })}
              </div>
            </CardBody>
          </Card>
        )}

        {d.receivables && (
          <Card>
            <CardHeader title="Overdue customers" description={d.receivables.overdueCount ? `${d.receivables.overdueCount} invoices past their due date` : undefined} />
            <CardBody>
              {d.receivables.top.length === 0 ? (
                <p className="text-sm text-muted-foreground">No invoice is past its due date.</p>
              ) : (
                <ul className="space-y-2 text-sm">
                  {d.receivables.top.map((p) => (
                    <li key={p.id} className="flex items-start justify-between gap-3">
                      <span className="min-w-0">
                        <span className="block truncate font-medium">{p.name}</span>
                        <span className="text-[0.75rem] text-muted-foreground">
                          {p.documents} {p.documents === 1 ? "invoice" : "invoices"} · due since {formatDate(p.oldestDue)}
                        </span>
                      </span>
                      <span className="tabular-nums">₹{formatAmount(p.overdue)}</span>
                    </li>
                  ))}
                </ul>
              )}
            </CardBody>
          </Card>
        )}

        {d.stock && (
          <Card>
            <CardHeader
              title="Stock to reorder"
              description={d.stock.count ? `${d.stock.count} ${d.stock.count === 1 ? "item" : "items"} at or below the reorder level at a branch` : undefined}
              action={d.stock.count > 0 ? <Badge tone="warning">{d.stock.count}</Badge> : undefined}
            />
            <CardBody>
              {d.stock.below.length === 0 ? (
                <p className="flex items-center gap-2 text-sm text-muted-foreground">
                  <PackageX className="size-4" />
                  Every item with a reorder level is above it.
                </p>
              ) : (
                <ul className="space-y-2 text-sm">
                  {d.stock.below.map((i) => (
                    <li key={`${i.id}-${i.branch}`} className="flex items-start justify-between gap-3">
                      <span className="min-w-0">
                        <span className="block truncate font-medium">{i.name}</span>
                        <span className="text-[0.75rem] text-muted-foreground">
                          {i.code} · {i.branch} · reorder at {trimZeros(i.reorder)} {i.unit}
                        </span>
                      </span>
                      <span className={cn("whitespace-nowrap tabular-nums", big(i.onHand) <= BigInt(0) && "font-medium text-destructive")}>
                        {trimZeros(i.onHand)} {i.unit}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </CardBody>
          </Card>
        )}

        {d.payables && d.payables.top.length > 0 && (
          <Card>
            <CardHeader title="Overdue to suppliers" description={`${d.payables.overdueCount} bills past their due date`} />
            <CardBody>
              <ul className="space-y-2 text-sm">
                {d.payables.top.map((p) => (
                  <li key={p.id} className="flex items-start justify-between gap-3">
                    <span className="min-w-0">
                      <span className="block truncate font-medium">{p.name}</span>
                      <span className="text-[0.75rem] text-muted-foreground">due since {formatDate(p.oldestDue)}</span>
                    </span>
                    <span className="tabular-nums">₹{formatAmount(p.overdue)}</span>
                  </li>
                ))}
              </ul>
            </CardBody>
          </Card>
        )}

        {d.waiting.length > 0 && (
          <Card>
            <CardHeader title="Waiting for your approval" description="Drafts you are allowed to approve." />
            <CardBody>
              <ul className="space-y-1.5 text-sm">
                {d.waiting.map((w) => (
                  <li key={w.key}>
                    <Link href={`${href(w.path)}?status=draft`} className="flex items-center justify-between gap-3 rounded px-1 py-0.5 hover:text-primary">
                      <span className="flex items-center gap-2">
                        <ClipboardCheck className="size-4 text-muted-foreground" />
                        {w.label}
                      </span>
                      <Badge tone="primary">{w.count}</Badge>
                    </Link>
                  </li>
                ))}
              </ul>
            </CardBody>
          </Card>
        )}

      </div>
      {d.sales && d.sales.months.every((m) => big(m.value) === BigInt(0)) && (
        <p className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
          <AlertTriangle className="size-4" />
          No approved sales in the last six months{where ? ` at ${where}` : ""}.
        </p>
      )}
    </section>
  );
}

/** ₹1.2L, ₹45K: a short label over a bar. */
function short(v: string) {
  const n = Number(v);
  if (n >= 1e7) return `${(n / 1e7).toFixed(1)}Cr`;
  if (n >= 1e5) return `${(n / 1e5).toFixed(1)}L`;
  if (n >= 1e3) return `${(n / 1e3).toFixed(0)}K`;
  return n.toFixed(0);
}

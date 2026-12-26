"use client";

import { useMemo, useState } from "react";
import { api } from "@/lib/api";
import { formatAmount, formatFixed, parseFixed } from "@/lib/documents";
import { branchLabel, typeLabel } from "@/lib/operational-context";
import type { DueResponse, SummaryResponse } from "@/lib/reports";
import type { Company } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Alert, Card } from "@/components/ui/display";
import { Input, Label } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { Empty, numCls, ReportsPage, tableCls, thCls } from "./shared";

/*
 * View 10 Consolidated (docs/OPERATIONAL_VIEWS.md): several companies, branches and lines of
 * business at once, for reports only. It reads each company's own reports through that company's
 * own scoped API, so a company, branch or report the user may not open answers with its own refusal
 * and is shown as not included; nothing here widens rights, and nothing here enters or approves.
 */

type Figures = { sales: bigint; purchase: bigint; receivable: bigint; payable: bigint };
const Z = BigInt(0);
const NEG = BigInt(-1);
const ONE = BigInt(1);
type Line = { company: Company; branchIds: string[]; figures: Figures | null; problems: string[] };

const ZERO: Figures = { sales: Z, purchase: Z, receivable: Z, payable: Z };
const money = (s: string | undefined) => (parseFixed((s ?? "0").replace(/^-/, ""), 2) ?? Z) * ((s ?? "").startsWith("-") ? NEG : ONE);

/** Today and the start of the financial year it falls in, as YYYY-MM-DD in Indian time. */
function defaults(fyStart: number) {
  const now = new Date(Date.now() + 330 * 60_000);
  const y = now.getUTCFullYear();
  const m = now.getUTCMonth() + 1;
  const startYear = m >= fyStart ? y : y - 1;
  const iso = (d: Date) => d.toISOString().slice(0, 10);
  return { from: `${startYear}-${String(fyStart).padStart(2, "0")}-01`, to: iso(now) };
}

/** A spreadsheet cell that never runs as a formula (=, +, -, @ at the start). */
export function inertCell(v: string) {
  const s = /^[=+\-@\t\r]/.test(v) ? `'${v}` : v;
  return /[",\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
}

export function ConsolidatedReportView() {
  const { me, company } = useCompany();
  const d = defaults(company.fiscalYearStart || 4);
  const [picked, setPicked] = useState<Record<string, boolean>>({ [company.id]: true });
  const [branches, setBranches] = useState<Record<string, string[]>>({});
  const [types, setTypes] = useState<string[]>([]);
  const [from, setFrom] = useState(d.from);
  const [to, setTo] = useState(d.to);
  const [lines, setLines] = useState<Line[] | null>(null);
  const [busy, setBusy] = useState(false);

  const chosen = me.companies.filter((c) => picked[c.id]);
  const allTypes = useMemo(() => {
    const seen = new Map<string, Company["types"][number]>();
    for (const c of chosen) for (const t of c.types) seen.set(t.typeId, t);
    return [...seen.values()].sort((a, b) => typeLabel(a).localeCompare(typeLabel(b)));
  }, [chosen]);

  const badDates = !from || !to || from > to || to > d.to;

  const run = async () => {
    setBusy(true);
    const out: Line[] = [];
    for (const c of chosen) {
      const ids = branches[c.id] ?? [];
      const scopes: (string | undefined)[] = ids.length ? ids : [undefined];
      const f: Figures = { ...ZERO };
      const problems: string[] = [];
      for (const b of scopes) {
        const opt = { branchId: b };
        const q = `from=${from}&to=${to}&groupBy=type`;
        const [s, p, r, y] = await Promise.allSettled([
          api<SummaryResponse>(`/c/${c.id}/reports/sales?${q}`, opt),
          api<SummaryResponse>(`/c/${c.id}/reports/purchase?${q}`, opt),
          api<DueResponse>(`/c/${c.id}/reports/receivable-ageing?asOf=${to}`, opt),
          api<DueResponse>(`/c/${c.id}/reports/payable-ageing?asOf=${to}`, opt),
        ]);
        const sum = (res: PromiseSettledResult<SummaryResponse>, name: string) => {
          if (res.status !== "fulfilled") return problems.push(`${name} not included: you cannot open it here`), Z;
          const rows = res.value.report.rows.filter((row) => !types.length || types.includes(row.key));
          return types.length ? rows.reduce((a, row) => a + money(row.total), Z) : money(res.value.report.total);
        };
        f.sales += sum(s, "Sales");
        f.purchase += sum(p, "Purchases");
        // Ageing is not split by line of business; with a type filter it is left out rather than overstated.
        if (types.length) {
          if (!problems.includes("Receivable and payable are not split by line of business")) problems.push("Receivable and payable are not split by line of business");
        } else {
          if (r.status === "fulfilled") f.receivable += money(r.value.report.totals.total);
          else problems.push("Receivable not included: you cannot open it here");
          if (y.status === "fulfilled") f.payable += money(y.value.report.totals.total);
          else problems.push("Payable not included: you cannot open it here");
        }
      }
      out.push({ company: c, branchIds: ids, figures: f, problems: [...new Set(problems)] });
    }
    setLines(out);
    setBusy(false);
  };

  const total = (k: keyof Figures) => (lines ?? []).reduce((a, l) => a + (l.figures?.[k] ?? Z), Z);
  const show = (v: bigint) => formatAmount(formatFixed(v, 2));

  const csv = () => {
    const head = ["Company", "Branches", "Lines of business", "Sales", "Purchases", "Receivable", "Payable", "Notes"];
    const rows = (lines ?? []).map((l) => [
      `${l.company.name} (${l.company.code})`,
      l.branchIds.length ? l.branchIds.map((id) => l.company.branches.find((b) => b.id === id)?.code ?? id).join(" ") : "All you may see",
      types.length ? types.length + " chosen" : "All",
      formatFixed(l.figures!.sales, 2), formatFixed(l.figures!.purchase, 2), formatFixed(l.figures!.receivable, 2), formatFixed(l.figures!.payable, 2),
      l.problems.join("; "),
    ]);
    const body = [head, ...rows].map((r) => r.map(inertCell).join(",")).join("\r\n");
    const url = URL.createObjectURL(new Blob([body], { type: "text/csv;charset=utf-8" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `consolidated-${from}-to-${to}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <ReportsPage
      resource="reports.sales"
      title="Consolidated report"
      description="View 10: sales, purchases, receivable and payable of several companies, branches and lines of business at once. Reports only: no entries are made from here. Each company is read with your own rights there."
    >
      <Card className="mb-4 space-y-4 p-4" data-testid="consolidated-filters">
        <div>
          <Label>Companies</Label>
          <div className="mt-1 grid gap-1 sm:grid-cols-2">
            {me.companies.map((c) => (
              <label key={c.id} className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={!!picked[c.id]} onChange={(e) => setPicked({ ...picked, [c.id]: e.target.checked })} data-testid={`cons-company-${c.code}`} />
                {c.name} ({c.code})
              </label>
            ))}
          </div>
        </div>
        {chosen.map((c) => (
          <div key={c.id}>
            <Label>Branches of {c.name}</Label>
            <p className="text-xs text-muted-foreground">None ticked: every branch you may see in this company.</p>
            <div className="mt-1 grid gap-1 sm:grid-cols-2">
              {c.branches.map((b) => (
                <label key={b.id} className="flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={(branches[c.id] ?? []).includes(b.id)}
                    onChange={(e) =>
                      setBranches({ ...branches, [c.id]: e.target.checked ? [...(branches[c.id] ?? []), b.id] : (branches[c.id] ?? []).filter((x) => x !== b.id) })
                    }
                  />
                  {branchLabel(b, c)}
                </label>
              ))}
            </div>
          </div>
        ))}
        {allTypes.length > 0 && (
          <div>
            <Label>Lines of business</Label>
            <p className="text-xs text-muted-foreground">None ticked: every line of business.</p>
            <div className="mt-1 grid gap-1 sm:grid-cols-2">
              {allTypes.map((t) => (
                <label key={t.typeId} className="flex items-center gap-2 text-sm">
                  <input type="checkbox" checked={types.includes(t.typeId)} onChange={(e) => setTypes(e.target.checked ? [...types, t.typeId] : types.filter((x) => x !== t.typeId))} />
                  {typeLabel(t)}
                </label>
              ))}
            </div>
          </div>
        )}
        <div className="grid gap-3 sm:grid-cols-2">
          <div>
            <Label htmlFor="cons-from">From</Label>
            <Input id="cons-from" type="date" value={from} max={d.to} onChange={(e) => setFrom(e.target.value)} />
          </div>
          <div>
            <Label htmlFor="cons-to">To</Label>
            <Input id="cons-to" type="date" value={to} max={d.to} onChange={(e) => setTo(e.target.value)} />
          </div>
        </div>
        {badDates && <Alert tone="error">Choose a start on or before the end, and an end no later than today.</Alert>}
        <div className="flex flex-wrap gap-2">
          <Button onClick={run} disabled={!chosen.length || badDates} loading={busy} data-testid="cons-run">
            Show report
          </Button>
          {lines && lines.length > 0 && (
            <Button variant="outline" onClick={csv}>
              Download CSV
            </Button>
          )}
        </div>
      </Card>
      {lines && (
        <Card className="overflow-x-auto">
          {!lines.length ? (
            <Empty>Choose at least one company.</Empty>
          ) : (
            <table className={tableCls(false)} data-testid="consolidated-table">
              <thead>
                <tr className="border-b text-left text-xs text-muted-foreground">
                  <th className={thCls}>Company and scope</th>
                  <th className={thCls + " text-right"}>Sales</th>
                  <th className={thCls + " text-right"}>Purchases</th>
                  <th className={thCls + " text-right"}>Receivable</th>
                  <th className={thCls + " text-right"}>Payable</th>
                </tr>
              </thead>
              <tbody>
                {lines.map((l) => (
                  <tr key={l.company.id} className="border-b align-top">
                    <td className="px-3 py-2">
                      <span className="font-medium">
                        {l.company.name} ({l.company.code})
                      </span>
                      <span className="block text-xs text-muted-foreground">
                        {l.branchIds.length ? l.branchIds.map((id) => l.company.branches.find((b) => b.id === id)?.name).join(", ") : "Every branch you may see"}
                        {" · "}
                        {types.length ? allTypes.filter((t) => types.includes(t.typeId)).map((t) => t.type).join(", ") : "every line of business"}
                      </span>
                      {l.problems.map((p) => (
                        <span key={p} className="block text-xs text-warning">
                          {p}
                        </span>
                      ))}
                    </td>
                    <td className={numCls}>{show(l.figures!.sales)}</td>
                    <td className={numCls}>{show(l.figures!.purchase)}</td>
                    <td className={numCls}>{types.length ? "—" : show(l.figures!.receivable)}</td>
                    <td className={numCls}>{types.length ? "—" : show(l.figures!.payable)}</td>
                  </tr>
                ))}
                <tr className="font-semibold">
                  <td className="px-3 py-2">Total of {lines.length} {lines.length === 1 ? "company" : "companies"}</td>
                  <td className={numCls} data-testid="cons-total-sales">{show(total("sales"))}</td>
                  <td className={numCls}>{show(total("purchase"))}</td>
                  <td className={numCls}>{types.length ? "—" : show(total("receivable"))}</td>
                  <td className={numCls}>{types.length ? "—" : show(total("payable"))}</td>
                </tr>
              </tbody>
            </table>
          )}
        </Card>
      )}
    </ReportsPage>
  );
}

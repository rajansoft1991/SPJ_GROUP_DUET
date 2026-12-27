"use client";

import { useState } from "react";
import { api, errorMessage } from "@/lib/api";
import { downloadFile, formatAmount } from "@/lib/documents";
import { branchLabel, typeLabel } from "@/lib/operational-context";
import type { Company } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Alert, Card } from "@/components/ui/display";
import { Input, Label } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { Empty, formatDate, numCls, ReportsPage, tableCls, thCls } from "./shared";

/*
 * View 10 Consolidated (docs/OPERATIONAL_VIEWS.md): several companies of the group, branches and
 * lines of business at once, for reports only. The server reads each company with the user's own
 * rights there (GET /g/{group}/reports/consolidated). A figure the user may not open, or receivable
 * and payable under a line-of-business filter, comes back "not included" and is never shown or
 * added as zero. Receivable and payable are as on the end date (historical ageing). The CSV is made
 * on the server from the same filter snapshot the screen shows, needs Download and is audited.
 */

type Side = { included: boolean; amount: string | null; reason?: string };
type Line = { companyId: string; code: string; name: string; branchIds: string[]; sales: Side; purchase: Side; receivable: Side; payable: Side };
type Total = { amount: string; missing: number };
type Snapshot = { from: string; to: string; typeIds: string[]; companies: { id: string; branchIds: string[] }[]; key: string };
type Result = { snapshot: Snapshot; lines: Line[]; totals: Record<"sales" | "purchase" | "receivable" | "payable", Total> };
const SIDES = ["sales", "purchase", "receivable", "payable"] as const;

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

/** The query of a snapshot: the screen and the CSV send exactly the same one. */
export function snapshotQuery(s: Omit<Snapshot, "key">) {
  const p = new URLSearchParams({ from: s.from, to: s.to });
  if (s.typeIds.length) p.set("types", s.typeIds.join(","));
  for (const c of s.companies) p.append("c", `${c.id}:${c.branchIds.join(",")}`);
  return p.toString();
}

export function ConsolidatedReportView() {
  const { me, company } = useCompany();
  const d = defaults(company.fiscalYearStart || 4);
  const [picked, setPicked] = useState<Record<string, boolean>>({ [company.id]: true });
  const [branches, setBranches] = useState<Record<string, string[]>>({});
  const [types, setTypes] = useState<string[]>([]);
  const [from, setFrom] = useState(d.from);
  const [to, setTo] = useState(d.to);
  const [result, setResult] = useState<Result | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  // Companies of the working company group only: the report reads one group at a time.
  const groupCompanies = me.companies.filter((c) => c.groupId === company.groupId);
  const chosen = groupCompanies.filter((c) => picked[c.id]);
  const seenTypes = new Map<string, Company["types"][number]>();
  for (const c of chosen) for (const t of c.types) seenTypes.set(t.typeId, t);
  const allTypes = [...seenTypes.values()].sort((a, b) => typeLabel(a).localeCompare(typeLabel(b)));

  const badDates = !from || !to || from > to || to > d.to;

  const run = async () => {
    setBusy(true);
    setProblem(null);
    const snap = { from, to, typeIds: [...types].sort(), companies: chosen.map((c) => ({ id: c.id, branchIds: [...(branches[c.id] ?? [])].sort() })) };
    try {
      setResult(await api<Result>(`/g/${company.groupId}/reports/consolidated?${snapshotQuery(snap)}`));
    } catch (e) {
      setResult(null);
      setProblem(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const shown = (sd: Side) => (sd.included && sd.amount !== null ? formatAmount(sd.amount) : "Not included");
  const totalText = (t: Total) => formatAmount(t.amount) + (t.missing ? ` (${t.missing} not included)` : "");

  // The CSV is made on the server from the snapshot of the report on screen, never from the form.
  const [exporting, setExporting] = useState(false);
  const exportCsv = async (r: Result) => {
    setExporting(true);
    try {
      await downloadFile(`/g/${company.groupId}/reports/consolidated/export?${snapshotQuery(r.snapshot)}&key=${r.snapshot.key}`, null);
    } catch (e) {
      setProblem(errorMessage(e));
    } finally {
      setExporting(false);
    }
  };
  const lines = result?.lines;
  const snapTypes = result?.snapshot.typeIds ?? [];
  const nameOf = (id: string) => groupCompanies.find((c) => c.id === id);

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
            {groupCompanies.map((c) => (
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
        {problem && <Alert tone="error">{problem}</Alert>}
        {result && <p className="text-xs text-muted-foreground" data-testid="cons-snapshot">Shown for {formatDate(result.snapshot.from)} to {formatDate(result.snapshot.to)}; the CSV uses these same filters.</p>}
        <div className="flex flex-wrap gap-2">
          <Button onClick={run} disabled={!chosen.length || badDates} loading={busy} data-testid="cons-run">
            Show report
          </Button>
          {result && result.lines.length > 0 && (
            <Button variant="outline" loading={exporting} onClick={() => exportCsv(result)}>
              Download CSV
            </Button>
          )}
        </div>
      </Card>
      {result && lines && (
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
                {lines.map((l) => {
                  const c = nameOf(l.companyId);
                  const notes = [...new Set(SIDES.map((k) => l[k]).filter((sd) => !sd.included).map((sd) => sd.reason ?? "Not included"))];
                  return (
                    <tr key={l.companyId} className="border-b align-top">
                      <td className="px-3 py-2">
                        <span className="font-medium">
                          {l.name} ({l.code})
                        </span>
                        <span className="block text-xs text-muted-foreground">
                          {l.branchIds.length ? l.branchIds.map((id) => c?.branches.find((b) => b.id === id)?.name ?? id).join(", ") : "Every branch you may see"}
                          {" · "}
                          {snapTypes.length ? allTypes.filter((t) => snapTypes.includes(t.typeId)).map((t) => t.type).join(", ") : "every line of business"}
                        </span>
                        {notes.map((p) => (
                          <span key={p} className="block text-xs text-warning">
                            {p}
                          </span>
                        ))}
                      </td>
                      {SIDES.map((k) => (
                        <td key={k} className={numCls} data-included={l[k].included}>
                          {shown(l[k])}
                        </td>
                      ))}
                    </tr>
                  );
                })}
                <tr className="font-semibold">
                  <td className="px-3 py-2">Total of included figures, {lines.length} {lines.length === 1 ? "company" : "companies"}</td>
                  {SIDES.map((k) => (
                    <td key={k} className={numCls} data-testid={`cons-total-${k}`}>
                      {totalText(result!.totals[k])}
                    </td>
                  ))}
                </tr>
              </tbody>
            </table>
          )}
        </Card>
      )}
    </ReportsPage>
  );
}

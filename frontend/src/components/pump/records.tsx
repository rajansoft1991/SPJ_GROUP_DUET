"use client";

import { useState } from "react";
import { ChevronDown } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Card } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";

/** DD/MM/YYYY from an API date (YYYY-MM-DD). */
export const dmy = (d?: string | null) => (d ? d.slice(0, 10).split("-").reverse().join("/") : "");

/** DD/MM/YYYY HH:MM in India time from an instant; empty when there is none. */
export function istTime(v?: string | null): string {
  if (!v) return "";
  const p = new Intl.DateTimeFormat("en-GB", { timeZone: "Asia/Kolkata", day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" }).formatToParts(new Date(v));
  const g = (t: string) => p.find((x) => x.type === t)?.value ?? "";
  return `${g("day")}/${g("month")}/${g("year")} ${g("hour")}:${g("minute")}:${g("second")}`;
}

/** HH:MM:SS in India time from an instant. */
export const istClock = (v?: string | null) => istTime(v).split(" ")[1] ?? "";

/** A CSV file of the rows as shown (export of a register). */
export function csvDownload(name: string, rows: (string | number)[][]) {
  const q = (v: string | number) => { const s = String(v ?? ""); return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s; };
  const blob = new Blob(["\ufeff" + rows.map((r) => r.map(q).join(",")).join("\r\n")], { type: "text/csv;charset=utf-8" });
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = `${name}.csv`;
  a.click();
  URL.revokeObjectURL(a.href);
}

export type RecordCol<T> = { label: string; cell: (r: T) => React.ReactNode; text?: (r: T) => string; sort?: (r: T) => string; numeric?: boolean };

/**
 * A register as the Petroleum screens show it: Sr. No., an Action column, sortable columns, search,
 * Show 10/25/50/100/All/Custom (1 to 500), Export (CSV of what is shown), Reset and pages.
 */
export function RecordsTable<T>({ name, rows, cols, action, rowKey, empty, loading }: {
  name: string; rows: T[]; cols: RecordCol<T>[]; action?: (r: T) => React.ReactNode; rowKey: (r: T) => string; empty: string; loading?: boolean;
}) {
  const [search, setSearch] = useState("");
  const [size, setSize] = useState("10");
  const [custom, setCustom] = useState("20");
  const [per, setPer] = useState(10);
  const [page, setPage] = useState(0);
  const [sort, setSort] = useState<{ col: number; asc: boolean }>({ col: -1, asc: true });
  const text = (r: T, c: RecordCol<T>) => (c.text ? c.text(r) : String(c.cell(r) ?? ""));
  const shown = rows.filter((r) => !search || cols.map((c) => text(r, c)).join(" ").toLowerCase().includes(search.toLowerCase()));
  if (sort.col >= 0) {
    const c = cols[sort.col];
    const k = (r: T) => (c.sort ? c.sort(r) : text(r, c));
    shown.sort((a, b) => (sort.asc ? 1 : -1) * k(a).localeCompare(k(b), undefined, { numeric: true }));
  }
  const n = per || shown.length || 1;
  const pages = Math.max(1, Math.ceil(shown.length / n));
  const from = shown.length ? page * n + 1 : 0, to = Math.min(shown.length, page * n + n);
  const MAX = 500;
  const id = name.replace(/\W+/g, "-");
  return (
    <Card className="space-y-3 p-3" data-records={name}>
      <div className="flex flex-wrap items-end gap-2">
        <Field label="Show" htmlFor={`${id}-show`}>
          <Select id={`${id}-show`} value={size} onChange={(e) => { setSize(e.target.value); if (e.target.value !== "custom") { setPer(Number(e.target.value)); setPage(0); } }}>
            {["10", "25", "50", "100"].map((x) => <option key={x} value={x}>{x}</option>)}<option value="0">All Records</option><option value="custom">Custom No.</option>
          </Select>
        </Field>
        {size === "custom" && (<>
          <Field label={`No. (1 to ${MAX})`} htmlFor={`${id}-custom`}><Input id={`${id}-custom`} inputMode="numeric" className="w-24" value={custom} onChange={(e) => setCustom(e.target.value)} /></Field>
          <Button size="sm" onClick={() => { const x = Math.min(MAX, Math.max(1, Math.floor(Number(custom) || 1))); setCustom(String(x)); setPer(x); setPage(0); }}>Apply</Button>
        </>)}
        <Button size="sm" variant="outline" onClick={() => csvDownload(id, [["Sr. No.", ...cols.map((c) => c.label)], ...shown.map((r, i) => [i + 1, ...cols.map((c) => text(r, c))])])}>Export</Button>
        <Button size="sm" variant="secondary" onClick={() => { setSearch(""); setPage(0); setSort({ col: -1, asc: true }); setSize("10"); setPer(10); }}>Reset</Button>
        <Input aria-label={`Search ${name}`} placeholder="Search…" className="ml-auto w-56" value={search} onChange={(e) => { setSearch(e.target.value); setPage(0); }} />
      </div>
      <div className="max-h-[70vh] overflow-auto rounded-md border">
        <Table>
          <THead><tr><TH className="whitespace-nowrap">Sr. No.</TH>{action && <TH className="sticky left-0 z-10 bg-card">Action</TH>}{cols.map((c, i) => (
            <TH key={c.label} className="whitespace-nowrap" aria-sort={sort.col === i ? (sort.asc ? "ascending" : "descending") : "none"}>
              <button type="button" className="inline-flex items-center gap-1" onClick={() => setSort({ col: i, asc: sort.col === i ? !sort.asc : true })}>{c.label}{sort.col === i && <ChevronDown className={`size-3 ${sort.asc ? "" : "rotate-180"}`} />}</button>
            </TH>))}</tr></THead>
          <tbody>
            {loading ? <TR><TD colSpan={cols.length + 2} className="text-muted-foreground">Loading…</TD></TR> : shown.length === 0 ? <TR><TD colSpan={cols.length + 2} className="text-muted-foreground">{empty}</TD></TR>
              : shown.slice(page * n, page * n + n).map((r, i) => (
                <TR key={rowKey(r)} data-row={rowKey(r)}>
                  <TD className="tabular-nums">{page * n + i + 1}</TD>
                  {action && <TD className="sticky left-0 z-10 bg-card whitespace-nowrap">{action(r)}</TD>}
                  {cols.map((c) => <TD key={c.label} className={`whitespace-nowrap ${c.numeric ? "text-right tabular-nums" : ""}`}>{c.cell(r)}</TD>)}
                </TR>
              ))}
          </tbody>
        </Table>
      </div>
      <div className="flex items-center justify-end gap-2 text-sm">
        <span className="text-muted-foreground" data-row-count>Showing {from} to {to} of {shown.length}</span>
        <Button size="sm" variant="outline" disabled={page === 0} onClick={() => setPage(page - 1)}>Previous</Button>
        <span>Page {page + 1} of {pages}</span>
        <Button size="sm" variant="outline" disabled={page + 1 >= pages} onClick={() => setPage(page + 1)}>Next</Button>
      </div>
    </Card>
  );
}

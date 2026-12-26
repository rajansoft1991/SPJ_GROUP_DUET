"use client";

import {
  ChangedCell,
  ChangedHead,
  QtyCell,
  QtyHead,
} from "@/components/documents/list-columns";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Download,
  FileMinus,
  Plus,
  Search,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import {
  downloadFile,
  formatAmount,
  NOTE_KINDS,
  noteHref,
  useNotes,
  type DocumentStatus,
  type NoteKindKey,
  type NotesResponse,
} from "@/lib/notes";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import {
  EmptyState,
  Select,
  Table,
  TD,
  TH,
  THead,
  TR,
} from "@/components/ui/controls";
import { Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import {
  formatDate,
  Loaded,
  NotePage,
  Pager,
  Segmented,
  StatusBadge,
} from "./shared";
import { PeriodFilter, usePeriod } from "@/components/ui/period-filter";

type Tab = "" | DocumentStatus;

export function NotesView({ kind: key }: { kind: NoteKindKey }) {
  const k = NOTE_KINDS[key];
  const { companyId, company, branchId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (p: string) => params.get(p) ?? "";
  const status = get("status") as Tab;
  const sort = get("sort") || "-date";
  const page = Number(get("page")) || 1;
  const [search, setSearch] = useState(get("q"));
  const timer = useRef<number | undefined>(undefined);

  const setParams = (next: Record<string, string>, keepPage = false) => {
    const p = new URLSearchParams(params);
    for (const [name, v] of Object.entries(next)) {
      if (v) p.set(name, v);
      else p.delete(name);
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
  const query = new URLSearchParams({
    status,
    q: get("q"),
    from: period.from,
    to: period.to,
    document: get("document"),
    sort,
    page: String(page),
  });
  if (!branchId && get("branch")) query.set("branch", get("branch"));
  const list = useNotes<NotesResponse>(k, `?${query}`, { keepPrevious: true });

  const exportCsv = useMutation({
    mutationFn: () => {
      const p = new URLSearchParams(query);
      p.delete("page");
      p.delete("sort");
      return downloadFile(
        `/c/${companyId}/${k.module}/${k.path}/export?${p}`,
        branchId,
      );
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  const filtered = !!(
    get("q") ||
    period.from ||
    period.to ||
    get("branch") ||
    get("document")
  );
  const counts = list.data?.counts;
  const sortTH = (field: keyof typeof SORTABLE, className?: string) => (
    <SortTH
      field={field}
      label={field === "party" ? k.party : SORTABLE[field]}
      sort={sort}
      onSort={(s) => setParams({ sort: s })}
      className={className}
    />
  );

  return (
    <NotePage
      kind={k}
      title={k.title}
      description={k.description}
      actions={
        <>
          {list.data?.can.download && (
            <Button
              variant="outline"
              loading={exportCsv.isPending}
              onClick={() => exportCsv.mutate()}
            >
              <Download />
              Export
            </Button>
          )}
          {list.data?.can.create && (
            <Link
              href={href(noteHref(k, "new"))}
              className={buttonClass("primary")}
            >
              <Plus />
              New {k.noun}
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
            {
              value: "cancelled",
              label: "Cancelled",
              count: counts?.cancelled,
            },
          ]}
        />
        {list.data && (status === "" || status === "posted") && (
          <p className="text-sm text-muted-foreground">
            Approved value{filtered ? " (filtered)" : ""}:{" "}
            <span className="font-semibold tabular-nums text-foreground">
              ₹{formatAmount(list.data.postedValue)}
            </span>
          </p>
        )}
      </div>

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-3 border-b p-4 xl:flex-row xl:items-center">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              aria-label={`Search ${k.title.toLowerCase()}`}
              placeholder={`Search by number, ${k.doc.noun} number, ${k.party.toLowerCase()} or GSTIN…`}
              className="h-9 pl-9"
              value={search}
              onChange={(e) => onSearch(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {get("document") && (
              <Badge tone="primary">One {k.doc.noun} only</Badge>
            )}
            <PeriodFilter
              period={period}
              fyStart={company.fiscalYearStart}
              setParams={setParams}
            />
            {!branchId && company.branches.length > 1 && (
              <Select
                aria-label="Branch"
                className="w-44 [&_select]:h-9"
                value={get("branch")}
                onChange={(e) => setParams({ branch: e.target.value })}
              >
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
                  setParams({
                    q: "",
                    from: "",
                    to: "",
                    branch: "",
                    document: "",
                  });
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
              <EmptyState
                icon={<FileMinus />}
                title={
                  filtered || status
                    ? `No ${k.noun} matches these filters`
                    : `No ${k.title.toLowerCase()} yet`
                }
              >
                {!filtered &&
                  !status &&
                  data.can.create &&
                  `Make one from an approved ${k.doc.noun}, or with New ${k.noun}.`}
              </EmptyState>
            ) : (
              <div
                className={cn(
                  list.isPlaceholderData && "opacity-60 transition-opacity",
                )}
              >
                <Table>
                  <THead>
                    <tr>
                      {sortTH("number")}
                      {sortTH("date")}
                      {sortTH("party")}
                      <TH>Against</TH>
                      <TH>Reason</TH>
                      <TH className="text-right">GST</TH>
                      {sortTH("total", "text-right")}
                      <TH>Status</TH>
                      <QtyHead />
                      <ChangedHead />
                    </tr>
                  </THead>
                  <tbody>
                    {data.items.map((n) => {
                      const link = href(noteHref(k, n.id));
                      return (
                        <TR
                          key={n.id}
                          className={cn(
                            "cursor-pointer hover:bg-hover/60",
                            n.status === "cancelled" && "text-muted-foreground",
                          )}
                          onClick={(e) => {
                            if (!(e.target as HTMLElement).closest("a"))
                              router.push(link);
                          }}
                        >
                          <TD className="whitespace-nowrap">
                            <Link
                              href={link}
                              className="font-medium hover:underline"
                            >
                              {n.number ?? (
                                <span className="text-muted-foreground">
                                  Draft
                                </span>
                              )}
                            </Link>
                          </TD>
                          <TD className="whitespace-nowrap tabular-nums">
                            {formatDate(n.noteDate)}
                          </TD>
                          <TD>
                            <div className="font-medium">{n.party}</div>
                            {n.gstin && (
                              <code className="text-[0.75rem] text-muted-foreground">
                                {n.gstin}
                              </code>
                            )}
                          </TD>
                          <TD className="whitespace-nowrap text-[0.8125rem]">
                            <div>{n.document.number}</div>
                            <div className="text-[0.75rem] text-muted-foreground">
                              {n.branch.name}
                            </div>
                          </TD>
                          <TD className="text-[0.8125rem]">
                            {data.reasons[n.reason] ?? n.reason}
                          </TD>
                          <TD className="text-right tabular-nums">
                            {formatAmount(n.tax)}
                          </TD>
                          <TD className="text-right font-medium tabular-nums">
                            ₹{formatAmount(n.total)}
                          </TD>
                          <TD>
                            <StatusBadge status={n.status} />
                          </TD>
                          <QtyCell quantity={n.quantity} />
                          <ChangedCell by={n.updatedBy} at={n.updatedAt} />
                        </TR>
                      );
                    })}
                  </tbody>
                </Table>
                <Pager
                  page={data.page}
                  pageSize={data.pageSize}
                  total={data.total}
                  onPage={(p) => setParams({ page: String(p) }, true)}
                />
              </div>
            )
          }
        </Loaded>
      </Card>
    </NotePage>
  );
}

const SORTABLE = {
  number: "Number",
  date: "Date",
  party: "Party",
  total: "Total",
} as const;

function SortTH({
  field,
  label,
  sort,
  onSort,
  className,
}: {
  field: keyof typeof SORTABLE;
  label: string;
  sort: string;
  onSort: (s: string) => void;
  className?: string;
}) {
  const active = sort.replace("-", "") === field;
  const desc = sort.startsWith("-");
  const Icon = !active ? ArrowUpDown : desc ? ArrowDown : ArrowUp;
  return (
    <TH
      className={className}
      aria-sort={active ? (desc ? "descending" : "ascending") : "none"}
    >
      <button
        type="button"
        className={cn(
          "inline-flex items-center gap-1 uppercase hover:text-foreground",
          active && "text-foreground",
        )}
        onClick={() => onSort(active && !desc ? `-${field}` : field)}
      >
        {label}
        <Icon className={cn("size-3", !active && "opacity-50")} />
      </button>
    </TH>
  );
}

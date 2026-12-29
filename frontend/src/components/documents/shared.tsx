"use client";

import Link from "next/link";
import { useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ChevronLeft, ChevronRight, Lock, UserRound } from "lucide-react";
import { STATUS_LABEL, useModuleQuery, type DocumentModule, type DocumentStatus } from "@/lib/documents";
import { can, moduleEnabled } from "@/lib/permissions";
import { useDocumentTitle } from "@/lib/use-document-title";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Badge, Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader, type Crumb } from "@/components/shell/page-header";

// Pieces every document module (sales, purchase) draws its pages with.

export const MODULE_LABEL: Record<DocumentModule, string> = { sales: "Sales", purchase: "Purchase", inventory: "Inventory", finance: "Finance", reports: "Reports", hr: "HR", payroll: "Payroll", manufacturing: "Manufacturing", pos: "Point of sale" };

/**
 * Keeps an open form on screen once it has been shown, even when the flag that let it open turns
 * false later (a document's edit flag after a refetch, a right after the permission list was
 * refreshed): replacing an open form with a notice would lose what was typed. The form then
 * blocks saving itself, with the reason, and the server checks again on save.
 */
export function KeepOpen({ open, closed, children }: { open: boolean; closed: React.ReactNode; children: React.ReactNode }) {
  const [was, setWas] = useState(open);
  if (open && !was) setWas(true);
  return <>{open || was ? children : closed}</>;
}

/** Frame of every page of a document module: needs the module and View on the resource, here or at some branch. */
export function ModulePage({
  module,
  resource,
  title,
  description,
  crumbs,
  actions,
  children,
  bare,
  entry,
  root,
}: {
  module: DocumentModule;
  resource: string;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
  /** No page header: the page draws its own. */
  bare?: boolean;
  /**
   * An entry form (new or draft). It keeps its own branch whatever the top bar says, so it needs
   * View at some branch, not at the working one: changing the working branch must never replace
   * an open entry with this notice and lose what was typed.
   */
  entry?: boolean;
  /** Breadcrumb root when the page is listed outside its module menu. */
  root?: string;
}) {
  const { company, perms, href, branchId: working } = useCompany();
  const branchId = entry ? null : working;
  useDocumentTitle(`${title} · ${company.name} · SPJ GROUP ERP`);
  const on = moduleEnabled(perms, module);
  if (!on || !can(perms, resource, "VIEW", branchId)) {
    const branch = branchId ? company.branches.find((b) => b.id === branchId)?.name : null;
    return (
      <Card className="mx-auto mt-10 max-w-lg">
        <div className="flex flex-col items-center gap-3 px-6 py-12 text-center text-sm text-muted-foreground">
          <span className="flex size-12 items-center justify-center rounded-full bg-muted">
            <Lock className="size-6" />
          </span>
          <h1 className="text-lg font-semibold text-foreground">You cannot open {title}</h1>
          <p>
            {!on
              ? `The ${MODULE_LABEL[module]} module is not switched on for ${company.name}.`
              : branch
                ? `None of your roles covers ${title.toLowerCase()} at ${branch}. Choose another branch in the top bar.`
                : `None of your roles in ${company.name} includes ${title.toLowerCase()}.`}
          </p>
          <Link href={href("dashboard")} className={buttonClass("primary")}>
            Go to dashboard
          </Link>
        </div>
      </Card>
    );
  }
  return (
    <>
      {!bare && (
        <PageHeader
          title={title}
          description={description}
          crumbs={[{ label: root ?? MODULE_LABEL[module] }, ...(crumbs ?? [{ label: title }])]}
          actions={actions}
        />
      )}
      {perms.ownOnly?.includes(resource) && (
        <p className="flex items-center gap-1.5 text-[0.8125rem] text-muted-foreground">
          <UserRound className="size-3.5" />
          Your role shows only the documents you created here.
        </p>
      )}
      {children}
    </>
  );
}

const statusTone = { draft: "warning", posted: "success", cancelled: "outline" } as const;

export function StatusBadge({ status }: { status: DocumentStatus }) {
  return (
    <Badge tone={statusTone[status]} className={status === "cancelled" ? "text-muted-foreground line-through" : undefined}>
      {STATUS_LABEL[status]}
    </Badge>
  );
}

/** The value after it has stopped changing for a moment, for search boxes. */
export function useDebounced<T>(value: T, ms = 300) {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = window.setTimeout(() => setV(value), ms);
    return () => window.clearTimeout(t);
  }, [value, ms]);
  return v;
}

/** Duet D2.6 (T-standards): the row sizes a View List offers. All is apart from them. */
export const ROW_SIZES = [5, 10, 15, 20, 25, 50, 100, 500] as const;
/** What the server answers as the page size of All: every row, up to this many, on one page. */
export const ALL_ROWS = 10000;

export function Pager({
  page,
  pageSize,
  total,
  onPage,
  onPageSize,
}: {
  page: number;
  pageSize: number;
  total: number;
  onPage: (p: number) => void;
  /** When set, the pager offers the row sizes, All and a custom size. */
  onPageSize?: (size: number | "all") => void;
}) {
  const pages = Math.max(1, Math.ceil(total / pageSize));
  const all = pageSize === ALL_ROWS;
  const [custom, setCustom] = useState(!all && !ROW_SIZES.includes(pageSize as (typeof ROW_SIZES)[number]));
  if (total === 0) return null;
  const from = (page - 1) * pageSize + 1;
  const to = Math.min(total, page * pageSize);
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-t px-4 py-2.5 text-[0.8125rem] text-muted-foreground">
      <span className="tabular-nums">
        {from}–{to} of {total}
        {all && total > ALL_ROWS && <span className="ml-2 text-warning">All shows the first {ALL_ROWS.toLocaleString("en-IN")} rows; narrow the filter to see the rest.</span>}
      </span>
      {onPageSize && (
        <span className="flex items-center gap-2">
          <label htmlFor="pager-rows">Rows</label>
          <select
            id="pager-rows"
            className="h-8 rounded-md border bg-background px-2"
            value={custom ? "custom" : all ? "all" : String(pageSize)}
            onChange={(e) => {
              const v = e.target.value;
              if (v === "custom") return setCustom(true);
              setCustom(false);
              onPageSize(v === "all" ? "all" : Number(v));
            }}
          >
            {ROW_SIZES.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
            <option value="all">All</option>
            <option value="custom">Custom</option>
          </select>
          {custom && (
            <input
              aria-label="Custom rows"
              type="number"
              min={1}
              max={500}
              defaultValue={pageSize}
              className="h-8 w-20 rounded-md border bg-background px-2"
              onBlur={(e) => {
                const n = Math.min(500, Math.max(1, Math.floor(Number(e.target.value) || 25)));
                onPageSize(n);
              }}
            />
          )}
        </span>
      )}
      {pages > 1 && (
        <div className="flex items-center gap-1">
          <Button variant="ghost" size="icon-sm" aria-label="Previous page" disabled={page <= 1} onClick={() => onPage(page - 1)}>
            <ChevronLeft />
          </Button>
          <span className="px-1 tabular-nums">
            Page {page} of {pages}
          </span>
          <Button variant="ghost" size="icon-sm" aria-label="Next page" disabled={page >= pages} onClick={() => onPage(page + 1)}>
            <ChevronRight />
          </Button>
        </div>
      )}
    </div>
  );
}

/**
 * A text box that suggests matches from the module's API as you type: arrow keys move, Enter picks,
 * Escape closes. Without onValueChange it keeps its own text (a search box); with it, the text
 * is the parent's (a description that can also be typed freely).
 */
export function Lookup<T extends { id: string }>({
  module,
  anyBranch,
  id,
  path,
  render,
  onPick,
  value: controlled,
  onValueChange,
  placeholder,
  invalid,
  footer,
  empty,
  className,
  ariaLabel,
  autoFocus,
  disabled,
  itemState,
}: {
  module: DocumentModule;
  /** Not tied to the working branch (an entry form that passes its own branch in the path). */
  anyBranch?: boolean;
  id: string;
  path: (q: string) => string;
  render: (item: T) => React.ReactNode;
  onPick: (item: T) => void;
  value?: string;
  onValueChange?: (v: string) => void;
  placeholder?: string;
  invalid?: boolean;
  footer?: (close: () => void) => React.ReactNode;
  empty?: React.ReactNode;
  className?: string;
  ariaLabel?: string;
  autoFocus?: boolean;
  /** Read only, as on a line that bills a delivery challan line. */
  disabled?: boolean;
  /** Hide a match, or show it disabled so it cannot be picked. */
  itemState?: (item: T, query: string) => "show" | "hide" | "disable";
}) {
  const [own, setOwn] = useState("");
  const value = controlled ?? own;
  const setValue = onValueChange ?? setOwn;
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const q = useDebounced(value.trim(), 200);
  const res = useModuleQuery<{ items: T[] }>(module, path(q), { enabled: open, keepPrevious: true, anyBranch });
  const query = value.trim();
  const items = (res.data?.items ?? []).filter((item) => itemState?.(item, query) !== "hide");
  const blocked = (item: T) => itemState?.(item, query) === "disable";
  const listId = useId();
  const box = useRef<HTMLDivElement>(null);
  const [menu, setMenu] = useState<{ top: number; left: number; width: number; up: boolean } | null>(null);
  const close = () => setOpen(false);
  const pick = (item: T) => {
    if (blocked(item)) return;
    onPick(item);
    if (!onValueChange) setOwn("");
    close();
  };
  useLayoutEffect(() => {
    if (!open) {
      setMenu(null);
      return;
    }
    const place = () => {
      const r = box.current?.getBoundingClientRect();
      if (!r) return;
      const width = Math.max(r.width, 288);
      const left = Math.max(8, Math.min(r.left, window.innerWidth - width - 8));
      const below = window.innerHeight - r.bottom;
      const up = below < 220 && r.top > below;
      setMenu({ top: up ? r.top - 4 : r.bottom + 4, left, width, up });
    };
    place();
    window.addEventListener("scroll", place, true);
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("scroll", place, true);
      window.removeEventListener("resize", place);
    };
  }, [open, items.length]);

  return (
    <div ref={box} className="relative">
      <Input
        disabled={disabled}
        id={id}
        role="combobox"
        aria-label={ariaLabel}
        aria-expanded={open}
        aria-controls={listId}
        aria-autocomplete="list"
        aria-activedescendant={open && items[active] ? `${listId}-${active}` : undefined}
        aria-invalid={invalid}
        autoComplete="off"
        autoFocus={autoFocus}
        className={className}
        placeholder={placeholder}
        value={value}
        onChange={(e) => {
          setValue(e.target.value);
          setActive(0);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onBlur={close}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setOpen(true);
            setActive((a) => Math.min(a + 1, Math.max(items.length - 1, 0)));
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setActive((a) => Math.max(a - 1, 0));
          } else if (e.key === "Enter" && open && items[active]) {
            e.preventDefault();
            pick(items[active]);
          } else if (e.key === "Escape" && open) {
            e.stopPropagation();
            close();
          }
        }}
      />
      {open && menu && createPortal(
        <div
          className="fixed z-50 overflow-hidden rounded-lg border bg-popover shadow-lg"
          style={{ top: menu.top, left: menu.left, width: menu.width, transform: menu.up ? "translateY(-100%)" : undefined }}
        >
          <ul id={listId} role="listbox" className="scrollbar-thin max-h-72 overflow-y-auto py-1">
            {items.map((item, i) => {
              const off = blocked(item);
              return (
              <li
                key={item.id}
                id={`${listId}-${i}`}
                role="option"
                aria-selected={i === active}
                aria-disabled={off}
                className={cn("px-3 py-2 text-sm", off ? "cursor-not-allowed opacity-50" : "cursor-pointer", !off && i === active && "bg-hover")}
                onMouseDown={(e) => e.preventDefault()}
                onMouseEnter={() => setActive(i)}
                onClick={() => pick(item)}
              >
                {render(item)}
              </li>
              );
            })}
            {items.length === 0 && (
              <li className="px-3 py-2 text-[0.8125rem] text-muted-foreground">{res.isFetching ? "Searching…" : (empty ?? "No matches.")}</li>
            )}
          </ul>
          {footer?.(close)}
        </div>,
        document.body,
      )}
    </div>
  );
}

/** Adds days to a yyyy-mm-dd date. */
export function addDays(date: string, days: number) {
  const [y, m, d] = date.split("-").map(Number);
  if (!y || !m || !d) return date;
  return new Date(Date.UTC(y, m - 1, d + days)).toISOString().slice(0, 10);
}

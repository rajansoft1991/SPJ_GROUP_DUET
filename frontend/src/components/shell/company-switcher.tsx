"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { Building2, Check, ChevronsUpDown, LayoutGrid, Search } from "lucide-react";
import { useMemo, useState } from "react";
import { rememberCompany } from "@/lib/session";
import type { Company } from "@/lib/types";
import { cn } from "@/lib/utils";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/overlay";
import { useCompany } from "./context";

type TypeNode = { key: string; label: string; companies: { company: Company; others: string[] }[] };
type CategoryNode = { key: string; label: string; types: TypeNode[] };
type GroupNode = { key: string; label: string; categories: CategoryNode[] };

/**
 * Builds Group → Category → Sub-category · Type → Company. A company with several types
 * appears under each of them, with a note naming its other types.
 */
export function buildTree(companies: Company[]): GroupNode[] {
  const groups = new Map<string, GroupNode>();
  for (const c of companies) {
    let g = groups.get(c.groupId);
    if (!g) groups.set(c.groupId, (g = { key: c.groupId, label: c.group, categories: [] }));
    for (const t of c.types) {
      let cat = g.categories.find((x) => x.key === t.categoryId);
      if (!cat) g.categories.push((cat = { key: t.categoryId, label: t.category, types: [] }));
      let ty = cat.types.find((x) => x.key === t.typeId);
      if (!ty) cat.types.push((ty = { key: t.typeId, label: `${t.subCategory} · ${t.type}`, companies: [] }));
      ty.companies.push({ company: c, others: c.types.filter((o) => o.typeId !== t.typeId).map((o) => o.type) });
    }
  }
  return [...groups.values()];
}

export function primaryType(c: Company) {
  return c.types.find((t) => t.primary) ?? c.types[0];
}

export function CompanySwitcher() {
  const { company, me } = useCompany();
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");

  const tree = useMemo(() => buildTree(me.companies), [me.companies]);
  const q = query.trim().toLowerCase();
  const matches = useMemo(
    () =>
      q
        ? me.companies.filter((c) =>
            [c.name, c.legalName, c.code, ...c.types.flatMap((t) => [t.type, t.subCategory, t.category])]
              .join(" ")
              .toLowerCase()
              .includes(q),
          )
        : [],
    [q, me.companies],
  );

  const choose = (c: Company) => {
    setOpen(false);
    setQuery("");
    if (c.id === company.id) return;
    rememberCompany(c.id);
    router.push(`/c/${c.id}/dashboard`);
  };

  const pt = primaryType(company);
  const single = me.companies.length <= 1;

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild disabled={single}>
        <button
          type="button"
          className="flex h-10 min-w-0 max-w-[15rem] items-center gap-2.5 rounded-lg px-2 text-left transition-colors hover:bg-hover disabled:hover:bg-transparent data-[state=open]:bg-hover sm:max-w-[19rem]"
          aria-label="Switch company"
        >
          <span className="flex size-7 shrink-0 items-center justify-center rounded-md bg-primary/10 text-primary">
            <Building2 className="size-4" />
          </span>
          <span className="min-w-0 leading-tight">
            <span className="block truncate text-sm font-semibold">{company.name}</span>
            <span className="hidden truncate text-[0.71875rem] text-muted-foreground sm:block">
              {pt ? `${pt.type}${company.types.length > 1 ? ` +${company.types.length - 1}` : ""}` : company.group}
            </span>
          </span>
          {!single && <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" />}
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-[22rem] overflow-hidden">
        <div className="flex items-center gap-2 border-b px-3">
          <Search className="size-4 text-muted-foreground" />
          <input
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search companies or types of business…"
            className="h-11 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
          />
        </div>

        <div className="scrollbar-thin max-h-[min(26rem,60vh)] overflow-y-auto p-1.5">
          {q ? (
            matches.length ? (
              matches.map((c) => <CompanyRow key={c.id} c={c} current={c.id === company.id} onSelect={choose} showTypes />)
            ) : (
              <p className="px-3 py-8 text-center text-sm text-muted-foreground">No company matches “{query}”.</p>
            )
          ) : (
            tree.map((g) => (
              <div key={g.key}>
                {tree.length > 1 && (
                  <p className="px-2 pb-1 pt-2 text-xs font-semibold text-foreground">{g.label}</p>
                )}
                {g.categories.map((cat) => (
                  <div key={cat.key} className="pb-1">
                    <p className="px-2 pb-0.5 pt-2 text-[0.6875rem] font-semibold uppercase tracking-wider text-muted-foreground">
                      {cat.label}
                    </p>
                    {cat.types.map((t) => (
                      <div key={t.key}>
                        <p className="px-2 pb-0.5 pt-1 text-[0.75rem] text-muted-foreground">{t.label}</p>
                        {t.companies.map(({ company: c, others }) => (
                          <CompanyRow
                            key={c.id}
                            c={c}
                            current={c.id === company.id}
                            onSelect={choose}
                            note={others.length ? `Also ${others.join(", ")}` : undefined}
                          />
                        ))}
                      </div>
                    ))}
                  </div>
                ))}
              </div>
            ))
          )}
        </div>

        <div className="border-t p-1.5">
          <Link
            href="/select-company"
            onClick={() => setOpen(false)}
            className="flex items-center gap-2 rounded-md px-2 py-2 text-sm text-muted-foreground hover:bg-hover hover:text-foreground"
          >
            <LayoutGrid className="size-4" />
            All companies
            <span className="ml-auto text-xs">{me.companies.length}</span>
          </Link>
        </div>
      </PopoverContent>
    </Popover>
  );
}

function CompanyRow({
  c,
  current,
  onSelect,
  note,
  showTypes,
}: {
  c: Company;
  current: boolean;
  onSelect: (c: Company) => void;
  note?: string;
  showTypes?: boolean;
}) {
  return (
    <button
      type="button"
      onClick={() => onSelect(c)}
      className={cn(
        "flex w-full items-center gap-3 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-hover",
        current && "bg-primary/8",
      )}
    >
      <span
        className={cn(
          "flex size-7 shrink-0 items-center justify-center rounded-md border text-[0.6875rem] font-semibold",
          current ? "border-primary/30 bg-primary/10 text-primary" : "bg-card text-muted-foreground",
        )}
      >
        {c.code.slice(0, 4)}
      </span>
      <span className="min-w-0 flex-1">
        <span className={cn("block truncate text-sm", current && "font-medium text-primary")}>{c.name}</span>
        <span className="block truncate text-[0.71875rem] text-muted-foreground">
          {showTypes ? c.types.map((t) => t.type).join(", ") : note ?? c.legalName}
        </span>
      </span>
      {current && <Check className="size-4 shrink-0 text-primary" />}
    </button>
  );
}

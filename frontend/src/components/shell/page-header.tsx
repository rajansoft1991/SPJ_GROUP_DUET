"use client";

import Link from "next/link";
import { ChevronRight } from "lucide-react";
import { cn } from "@/lib/utils";
import { useContext } from "react";
import { CompanyContext } from "./context";
import { GroupMastersContext } from "@/components/masters/scope";

export type Crumb = { label: string; href?: string };

export function Breadcrumbs({ items }: { items: Crumb[] }) {
  const company = useContext(CompanyContext);
  const group = useContext(GroupMastersContext);
  const root: Crumb | null = company
    ? { label: company.company.name, href: company.href("dashboard") }
    : group
      ? { label: group.name, href: `/g/${group.groupId}/masters` }
      : null;
  if (!root) throw new Error("Breadcrumbs must be used inside a company or a group master");
  const all: Crumb[] = [root, ...items];
  return (
    <nav aria-label="Breadcrumb" className="crumb-bar flex min-w-0 items-center gap-1 text-[0.8125rem] text-muted-foreground">
      {all.map((c, i) => (
        <span key={`${c.label}-${i}`} className="flex min-w-0 items-center gap-1">
          {i > 0 && <ChevronRight className="size-3.5 shrink-0 opacity-60" />}
          {c.href && i < all.length - 1 ? (
            <Link href={c.href} className="truncate hover:text-foreground">
              {c.label}
            </Link>
          ) : (
            <span className={cn("truncate", i === all.length - 1 && "text-foreground")}>{c.label}</span>
          )}
        </span>
      ))}
    </nav>
  );
}

export function PageHeader({
  title,
  description,
  crumbs = [],
  actions,
}: {
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
}) {
  return (
    <div className="mb-6 flex flex-col gap-4 md:flex-row md:items-end md:justify-between">
      <div className="min-w-0 space-y-2">
        <Breadcrumbs items={crumbs} />
        <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
        {description && <p className="max-w-3xl text-sm text-muted-foreground">{description}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}

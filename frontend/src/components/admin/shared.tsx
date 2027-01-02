"use client";

import Link from "next/link";
import { Lock, RotateCw } from "lucide-react";
import type { UseQueryResult } from "@tanstack/react-query";
import { ApiError, errorMessage } from "@/lib/api";
import { LEVEL_NAME, type Level } from "@/lib/admin";
import type { Action } from "@/lib/types";
import { useDocumentTitle } from "@/lib/use-document-title";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert, Badge, Card, Skeleton } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { PageHeader, type Crumb } from "@/components/shell/page-header";

export const ACTION_LABEL: Record<Action, string> = {
  VIEW: "View",
  READ: "Read",
  CREATE: "Create",
  EDIT: "Edit",
  DELETE: "Delete",
  DOWNLOAD: "Download",
  PRINT: "Print",
  APPROVE: "Approve",
  IMPORT: "Import",
};

/**
 * Frame of every admin page. Administration needs the permission company-wide,
 * so a grant limited to one branch does not open it.
 */
export function AdminPage({
  resource,
  title,
  description,
  crumbs,
  actions,
  section = "Administration Setting",
  children,
}: {
  resource: string;
  /** The menu the page sits under, for the breadcrumb. */
  section?: string;
  title: string;
  description?: React.ReactNode;
  crumbs?: Crumb[];
  actions?: React.ReactNode;
  children: React.ReactNode;
}) {
  const { company, perms, href } = useCompany();
  useDocumentTitle(`${title} · ${company.name} · SPJ GROUP ERP`);
  const allowed = perms.modules.includes("admin") && !!perms.permissions[resource]?.includes("VIEW");

  if (!allowed) {
    return (
      <Card className="mx-auto mt-10 max-w-lg">
        <div className="flex flex-col items-center gap-3 px-6 py-12 text-center text-sm text-muted-foreground">
          <span className="flex size-12 items-center justify-center rounded-full bg-muted">
            <Lock className="size-6" />
          </span>
          <h1 className="text-lg font-semibold text-foreground">You cannot open {title}</h1>
          <p>Administration needs a role that covers the whole of {company.name}, not just one branch.</p>
          <Link href={href("dashboard")} className={buttonClass("primary")}>
            Go to dashboard
          </Link>
        </div>
      </Card>
    );
  }
  return (
    <>
      <PageHeader
        title={title}
        description={description}
        crumbs={[{ label: section }, ...(crumbs ?? [{ label: title }])]}
        actions={actions}
      />
      {children}
    </>
  );
}

/** Loading and error states for a query; renders children once data is there. */
export function Loaded<T>({
  query,
  rows = 5,
  children,
}: {
  query: UseQueryResult<T>;
  rows?: number;
  children: (data: T) => React.ReactNode;
}) {
  if (query.data !== undefined) return <>{children(query.data)}</>;
  if (query.isError) {
    const notFound = query.error instanceof ApiError && query.error.status === 404;
    return (
      <Alert tone="error" title={notFound ? "Not found" : "This page could not be loaded"}>
        <p>{errorMessage(query.error)}</p>
        {!notFound && (
          <Button variant="outline" size="sm" className="mt-2" onClick={() => query.refetch()}>
            <RotateCw />
            Try again
          </Button>
        )}
      </Alert>
    );
  }
  return (
    <Card className="space-y-3 p-5" aria-busy>
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className={cn("h-9", i === 0 && "w-1/3")} />
      ))}
    </Card>
  );
}

/** Field messages from a 422 answer, keyed like the form's fields. */
export function fieldErrors(err: unknown): Record<string, string> {
  return err instanceof ApiError && err.status === 422 && err.fields ? err.fields : {};
}

/** The message to show beside a form: the general one, unless every problem is on a field. */
export function formError(err: unknown, fieldNames: string[]): string | null {
  if (!err) return null;
  const fields = fieldErrors(err);
  const keys = Object.keys(fields);
  if (keys.length > 0 && keys.every((k) => fieldNames.includes(k))) return null;
  if (keys.length > 0) return Object.values(fields).join(" ");
  return errorMessage(err);
}

export function LevelBadge({ level }: { level: Level }) {
  const tone = level === "branch" ? "outline" : level === "company" ? "primary" : "neutral";
  return <Badge tone={tone}>{LEVEL_NAME[level]}</Badge>;
}

export function Segmented<T extends string>({
  value,
  onChange,
  options,
  label,
  className,
}: {
  value: T;
  onChange: (v: T) => void;
  options: { value: T; label: string; count?: number }[];
  label: string;
  className?: string;
}) {
  return (
    <div role="radiogroup" aria-label={label} className={cn("inline-flex flex-wrap rounded-lg border bg-muted/50 p-0.5", className)}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={value === o.value}
          onClick={() => onChange(o.value)}
          className={cn(
            "flex h-7 items-center gap-1.5 rounded-md px-3 text-[0.8125rem] font-medium text-muted-foreground transition-colors hover:text-foreground",
            value === o.value && "bg-card text-foreground shadow-xs",
          )}
        >
          {o.label}
          {o.count !== undefined && <span className="text-[0.75rem] tabular-nums text-muted-foreground">{o.count}</span>}
        </button>
      ))}
    </div>
  );
}

export function today() {
  return new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
}

export function formatDate(value: string | null | undefined) {
  if (!value) return "—";
  const day = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (day) {
    return new Intl.DateTimeFormat("en-IN", { dateStyle: "medium", timeZone: "UTC" }).format(
      new Date(Date.UTC(Number(day[1]), Number(day[2]) - 1, Number(day[3]))),
    );
  }
  return new Intl.DateTimeFormat("en-IN", { dateStyle: "medium", timeZone: "Asia/Kolkata" }).format(new Date(value));
}

"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { ArrowLeft, Boxes, Building2, Check, ChevronRight, ChevronsUpDown, FolderTree, Layers, MapPin, Network, Search, ShieldAlert, X } from "lucide-react";
import { useEffect, useState } from "react";
import { backTo, EMPTY_DRAFT, resolveDraft, STEPS, typeFirst, type BlockReason, type Choice, type Draft, type Step } from "@/lib/context-steps";
import { api } from "@/lib/api";
import {
  branchLabel,
  OPERATIONAL_VIEWS,
  problemText,
  resolveType,
  saveContext,
  type OperationalContext,
  type OperationalView,
  type ScopeMode,
} from "@/lib/operational-context";
import { rememberCompany } from "@/lib/session";
import { matchesSearch } from "@/lib/search";
import type { Branch, Company, NavCompany, NavigationResponse, TypePath } from "@/lib/types";
import { confirmLeave, confirmSwitch } from "@/lib/unsaved";
import { cn } from "@/lib/utils";
import { Alert } from "@/components/ui/display";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/overlay";
import { BRANCH_ICON } from "./branch-picker";
import { useCompany } from "./context";

/*
 * The operational context selector: one control, nine ways of choosing, one working context.
 *
 * Views 01 to 09 of docs/OPERATIONAL_VIEWS.md all end in the same Company, Branch and Type. Group,
 * category, sub-category, location and module steps only narrow what /me already returned, so no
 * way of choosing widens what a user may read, export or post. View 10 Consolidated is reporting
 * only: it opens the consolidated report and never sets an entry context.
 */

export function ContextSelector({ className, full, navigation }: { className?: string; full?: boolean; navigation?: NavCompany[] }) {
  const { me, company, operational, setOperational, pending, operationalScope, perms, href } = useCompany();
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [view, setView] = useState<OperationalView>(operational.view);
  const [draft, setDraft] = useState<Draft>(EMPTY_DRAFT);
  const [hold, setHold] = useState<Step | null>(null);
  const [query, setQuery] = useState("");
  // Views 08 and 09 need each company's branch locations and enabled modules.
  const [loaded, setLoaded] = useState<NavCompany[] | null>(null);
  useEffect(() => {
    if (!open || navigation || loaded) return;
    let live = true;
    api<NavigationResponse>("/me/navigation")
      .then((r) => live && setLoaded(r.companies ?? []))
      .catch(() => undefined); // views 08 and 09 then offer nothing; the others are unaffected
    return () => {
      live = false;
    };
  }, [open, navigation, loaded]);
  const nav: NavCompany[] = navigation ?? loaded ?? [];

  const branch = company.branches.find((b) => b.id === operational.branchId) ?? null;
  const type = company.types.find((t) => t.typeId === operational.typeId) ?? null;
  const res = resolveType(company, operational.branchId, operational.typeId);

  // One resolved draft drives the trail, the step shown, choosing, going back and completing.
  const resolved = resolveDraft(view, draft, me.companies, hold, nav);
  const d = resolved.draft;
  const dc = me.companies.find((c) => c.id === d.companyId) ?? null;

  const start = (v: OperationalView) => {
    setView(v);
    setQuery("");
    setHold(null);
    setDraft(EMPTY_DRAFT);
  };

  const apply = (ctx: OperationalContext) => {
    if (ctx.companyId === company.id) {
      // The same company: the page stays, and entry forms keep their own branch, type and work.
      // A form that would not survive the change (none today) is asked about first; cancelling
      // changes nothing: context, form, storage and URL stay as they were.
      if (!confirmSwitch()) return;
      setOpen(false);
      setOperational(ctx);
      return;
    }
    // Another company: its pages replace this one's, so ask before unsaved work is lost.
    if (!confirmLeave()) return;
    setOpen(false);
    // Remember the choice for it, then open it. Its shell checks the choice against that
    // company's access and mappings before using it.
    saveContext(me.user.id, ctx);
    rememberCompany(ctx.companyId);
    router.push(`/c/${ctx.companyId}/dashboard`);
  };

  const complete = (x: Draft) => {
    if (!x.companyId) return;
    apply({ view, companyId: x.companyId, branchId: x.branchId, typeId: x.typeId });
  };

  // A pick by the user: when it decides every remaining step, it is applied at once.
  const choose = (c: Choice) => {
    const next = resolveDraft(view, { ...d, ...c.patch }, me.companies, null, nav);
    setQuery("");
    setHold(null);
    if (next.state.kind === "done") complete(next.draft);
    else setDraft(next.draft);
  };

  const goBack = (s: Step) => {
    setQuery("");
    setHold(s);
    setDraft(backTo(view, s, d));
  };

  const isCurrent =
    d.companyId === operational.companyId && d.branchId === operational.branchId && d.typeId === operational.typeId && !pending;

  const summaryBranch = branch
    ? `${branch.name} (${branch.code})`
    : pending === "branch" || !company.allBranches
      ? company.branches.length
        ? "Choose a branch"
        : "No branch yet"
      : company.branches.length
        ? "All branches"
        : "No branch yet";
  const summaryType = type
    ? type.type
    : pending === "type" || res.state === "choose"
      ? "Choose line of business"
      : res.state === "not-ready"
        ? "Not set up"
        : res.state === "review"
          ? "Access review needed"
          : branch || company.allBranches
            ? "Company level"
            : "—";

  const prev = (s: Step) => STEPS[view][STEPS[view].indexOf(s) - 1] ?? null;

  return (
    <Popover
      open={open}
      onOpenChange={(o) => {
        setOpen(o);
        if (o) start(operational.view);
      }}
    >
      <PopoverTrigger asChild>
        <button
          type="button"
          data-testid="context-selector"
          className={cn(
            "flex h-10 min-w-0 items-center gap-2.5 rounded-lg px-2 text-left transition-colors hover:bg-hover data-[state=open]:bg-hover",
            full ? "w-full border" : "max-w-[24rem]",
            className,
          )}
          aria-label="Choose company, branch and line of business"
        >
          <span className="flex size-7 shrink-0 items-center justify-center rounded-md bg-primary/10 text-primary">
            <Building2 className="size-4" />
          </span>
          <span className="min-w-0 flex-1 leading-tight">
            <span className="block truncate text-sm font-semibold">{company.name}</span>
            <span className="block truncate text-[0.71875rem] text-muted-foreground" data-testid="context-summary">
              {summaryBranch} · {summaryType}
            </span>
          </span>
          <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-[min(26rem,calc(100vw-1rem))] overflow-hidden" data-testid="context-panel">
        <div role="tablist" aria-label="How to choose" className="grid grid-cols-3 gap-1 border-b p-1.5" data-testid="context-views">
          {OPERATIONAL_VIEWS.map((v) => (
            <button
              key={v.id}
              type="button"
              role="tab"
              aria-selected={view === v.id}
              data-testid={`view-${v.code}`}
              aria-label={v.label}
              title={`${v.code} ${v.label}: ${v.path}`}
              onClick={() => start(v.id)}
              className={cn(
                "rounded-md px-1.5 py-1 text-center text-xs font-medium transition-colors hover:bg-hover",
                view === v.id ? "bg-primary/10 text-primary" : "text-muted-foreground",
              )}
            >
              {v.short}
            </button>
          ))}
        </div>

        <Trail view={view} draft={d} company={dc} companies={me.companies} nav={nav} onBack={goBack} />

        {resolved.state.kind === "ask" && (
          <div className="flex items-center gap-2 border-b px-3">
            <Search className="size-4 text-muted-foreground" />
            <input
              autoFocus
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              aria-label="Search"
              placeholder={
                resolved.state.step === "company"
                  ? "Search companies…"
                  : resolved.state.step === "branch"
                    ? "Search branches…"
                    : resolved.state.step === "type"
                      ? "Search lines of business…"
                      : `Search ${STEP_NAME[resolved.state.step]}…`
              }
              className="h-10 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
            />
          </div>
        )}

        <div className="scrollbar-thin max-h-[min(24rem,60vh)] overflow-y-auto p-1.5">
          {resolved.state.kind === "ask" && (
            <StepRows
              view={view}
              step={resolved.state.step}
              list={resolved.state.choices}
              query={query}
              current={operational}
              currentCompany={company.id}
              onPick={choose}
              hint={
                resolved.state.step === "type" && !typeFirst(view) && view !== "companyType"
                  ? "This branch runs more than one line of business. Choose the one you are working in."
                  : null
              }
            />
          )}
          {resolved.state.kind === "done" && dc && (
            <Result draft={d} company={dc} current={isCurrent} onUse={() => complete(d)} onClose={() => setOpen(false)} />
          )}
          {resolved.state.kind === "blocked" && (
            <Blocked
              reason={resolved.state.reason}
              mode={operationalScope}
              company={dc}
              canSetUp={perms.superAdmin || perms.groupAdmin}
              setupHref={href("admin/group-branches")}
              onCompanyLevel={dc?.allBranches ? () => complete({ ...d, branchId: null, branchSet: true, typeId: null, typeSet: true }) : null}
              onBranchOnly={
                resolved.state.reason === "not-ready" && dc && d.branchId ? () => complete({ ...d, typeId: null, typeSet: true }) : null
              }
              onBack={(() => {
                const p = prev(resolved.state.step);
                return p ? () => goBack(p) : null;
              })()}
              onCompanyWise={view !== "company" && view !== "branch" ? () => start("company") : null}
            />
          )}
        </div>

        <div className="flex items-center gap-2 border-t px-3 py-2 text-[0.6875rem] text-muted-foreground">
          <span className="flex-1">
            {OPERATIONAL_VIEWS.find((v) => v.id === view)?.path}. Every way gives the same working context.
            {operationalScope === "off" && (
              <span className="block" data-testid="context-mode">
                Compatibility mode: the server does not yet refuse entries outside a branch&apos;s lines of business.
              </span>
            )}
          </span>
          <Link
            href={href("reports/consolidated")}
            data-testid="view-10"
            title="10 Consolidated: several companies, branches or lines of business at once, reports only"
            onClick={(e) => {
              if (!confirmLeave("Opening the consolidated report")) e.preventDefault();
              else setOpen(false);
            }}
            className="shrink-0 font-medium text-primary hover:underline"
          >
            Consolidated
          </Link>
          <Link
            href="/select-company"
            onClick={(e) => {
              if (!confirmLeave("Opening the company list")) e.preventDefault();
              else setOpen(false);
            }}
            className="shrink-0 font-medium text-primary hover:underline"
          >
            All companies
          </Link>
        </div>
      </PopoverContent>
    </Popover>
  );
}

function Trail({
  view,
  draft,
  company,
  companies,
  nav,
  onBack,
}: {
  view: OperationalView;
  draft: Draft;
  company: Company | null;
  companies: Company[];
  nav: NavCompany[];
  onBack: (s: Step) => void;
}) {
  const parts: { step: Step; label: string }[] = [];
  const types = companies.flatMap((c) => c.types);
  for (const s of STEPS[view]) {
    if (s === "group" && draft.groupId) parts.push({ step: s, label: companies.find((c) => c.groupId === draft.groupId)?.group ?? "Group" });
    if (s === "category" && draft.categoryId) parts.push({ step: s, label: types.find((t) => t.categoryId === draft.categoryId)?.category ?? "Category" });
    if (s === "subCategory" && draft.subCategoryId) parts.push({ step: s, label: types.find((t) => t.subCategoryId === draft.subCategoryId)?.subCategory ?? "Sub-category" });
    if (s === "location" && draft.locationId) {
      const p = nav.flatMap((n) => n.branches).find((x) => x.locationId === draft.locationId);
      parts.push({ step: s, label: p ? `${p.location} (${p.locationCode})` : "Location" });
    }
    if (s === "module" && draft.moduleCode) parts.push({ step: s, label: nav.flatMap((n) => n.modules).find((m) => m.code === draft.moduleCode)?.name ?? draft.moduleCode });
    if (s === "company" && company) parts.push({ step: s, label: company.name });
    if (s === "branch" && draft.branchSet && company) {
      const b = company.branches.find((x) => x.id === draft.branchId);
      parts.push({ step: s, label: b ? (view === "branch" ? branchLabel(b, company) : `${b.name} (${b.code})`) : "Company level" });
    }
    if (s === "type" && draft.typeSet && draft.typeId) {
      const t = (company?.types ?? companies.flatMap((c) => c.types)).find((x) => x.typeId === draft.typeId);
      if (t) parts.push({ step: s, label: t.type });
    }
  }
  if (!parts.length) return null;
  return (
    <div className="flex flex-wrap items-center gap-1 border-b px-3 py-2 text-xs" data-testid="context-trail">
      {parts.map((p, i) => (
        <span key={p.step} className="flex items-center gap-1">
          {i > 0 && <ChevronRight className="size-3 text-muted-foreground" />}
          <button type="button" onClick={() => onBack(p.step)} className="rounded px-1 py-0.5 font-medium hover:bg-hover" title="Change">
            {p.label}
          </button>
        </span>
      ))}
    </div>
  );
}

function Row({
  icon,
  title,
  note,
  current,
  disabled,
  badge,
  onClick,
  testId,
}: {
  icon: React.ReactNode;
  title: string;
  note?: string;
  current?: boolean;
  disabled?: boolean;
  badge?: React.ReactNode;
  onClick?: () => void;
  testId?: string;
}) {
  return (
    <button
      type="button"
      disabled={disabled}
      onClick={onClick}
      data-testid={testId}
      className={cn(
        "flex w-full items-center gap-3 rounded-md px-2 py-1.5 text-left transition-colors enabled:hover:bg-hover disabled:cursor-not-allowed disabled:opacity-60",
        current && "bg-primary/8",
      )}
    >
      <span className="flex size-7 shrink-0 items-center justify-center rounded-md border bg-card text-muted-foreground [&_svg]:size-4">{icon}</span>
      <span className="min-w-0 flex-1">
        <span className={cn("block truncate text-sm", current && "font-medium text-primary")}>{title}</span>
        {note && <span className="block text-[0.71875rem] leading-snug text-muted-foreground">{note}</span>}
      </span>
      {badge}
      {current && <Check className="size-4 shrink-0 text-primary" />}
    </button>
  );
}

const STEP_NAME: Record<Step, string> = {
  group: "groups", category: "categories", subCategory: "sub-categories", location: "locations", module: "modules",
  company: "companies", branch: "branches", type: "lines of business",
};

const matches = (q: string, ...texts: string[]) => matchesSearch(q, { code: texts[0] ?? "", name: texts.slice(1).join(" ") || texts[0] || "" });

function StepRows({
  view,
  step,
  list,
  query,
  current,
  currentCompany,
  onPick,
  hint,
}: {
  view: OperationalView;
  step: Step;
  list: Choice[];
  query: string;
  current: OperationalContext;
  currentCompany: string;
  onPick: (c: Choice) => void;
  hint: string | null;
}) {
  const rows = list.filter((c) => {
    if (c.label !== undefined) return matches(query, c.label, c.detail ?? "");
    if (step === "company") return matches(query, c.company!.code, c.company!.name, c.company!.legalName);
    if (step === "branch") return c.branch ? matches(query, c.branch.code, c.branch.name, c.company!.name, c.company!.code) : matches(query, "company level all branches");
    return matches(query, c.type!.type, c.type!.subCategory, c.type!.category);
  });
  return (
    <>
      {hint && <p className="px-2 pb-1 pt-1 text-xs text-muted-foreground">{hint}</p>}
      {!rows.length && <Empty>Nothing matches.</Empty>}
      {rows.map((c) => {
        if (c.label !== undefined) {
          const Icon = step === "location" ? MapPin : step === "module" ? Boxes : step === "group" ? Network : FolderTree;
          return (
            <Row
              key={c.key}
              testId={`${step}-${c.key}`}
              icon={<Icon />}
              title={c.label}
              note={c.enabled ? c.detail : `${c.detail ? c.detail + " · " : ""}${c.problem === "review" ? "access review needed" : "no branch of yours can be used for business entries here"}`}
              disabled={!c.enabled}
              onClick={() => onPick(c)}
            />
          );
        }
        if (step === "company") {
          const co = c.company!;
          return (
            <Row
              key={c.key}
              testId={`company-${co.id}`}
              icon={<Building2 />}
              title={`${co.name} (${co.code})`}
              note={
                c.count === undefined
                  ? co.types.map((t) => t.type).join(", ")
                  : c.count
                    ? `${c.count} branch${c.count === 1 ? "" : "es"} for this line of business`
                    : "No branch of yours carries this line of business here"
              }
              disabled={!c.enabled}
              current={co.id === currentCompany && !typeFirst(view)}
              onClick={() => onPick(c)}
            />
          );
        }
        if (step === "branch") {
          const co = c.company!;
          if (!c.branch) {
            return (
              <Row
                key="all"
                testId="branch-all"
                icon={<Layers />}
                title="Company level · all branches"
                note="Administration, reports and head office common work. No line of business."
                current={current.companyId === co.id && current.branchId === null}
                onClick={() => onPick(c)}
              />
            );
          }
          const b = c.branch;
          const Icon = BRANCH_ICON[b.kind] ?? MapPin;
          const types = co.types.filter((t) => (b.types ?? []).includes(t.typeId)).map((t) => t.type);
          return (
            <Row
              key={c.key}
              testId={`branch-${b.id}`}
              icon={<Icon />}
              title={view === "branch" ? branchLabel(b, co) : `${b.name} (${b.code})`}
              note={c.problem === "review" ? "Access review needed" : c.problem === "not-ready" ? "No line of business set up" : types.join(", ")}
              badge={c.problem === "review" ? <ShieldAlert className="size-4 shrink-0 text-muted-foreground" /> : undefined}
              disabled={!c.enabled}
              current={b.id === current.branchId}
              onClick={() => onPick(c)}
            />
          );
        }
        const t = c.type!;
        return (
          <Row
            key={c.key}
            testId={`type-${t.typeId}`}
            icon={<Layers />}
            title={t.type}
            note={`${t.subCategory} › ${t.category}${c.enabled ? "" : " · no branch of yours carries it"}`}
            disabled={!c.enabled}
            current={t.typeId === current.typeId}
            onClick={() => onPick(c)}
          />
        );
      })}
    </>
  );
}

/** Every step is decided: show the result, and apply it only when the user asks. */
function Result({ draft, company, current, onUse, onClose }: { draft: Draft; company: Company; current: boolean; onUse: () => void; onClose: () => void }) {
  const b = company.branches.find((x) => x.id === draft.branchId) ?? null;
  const t = company.types.find((x) => x.typeId === draft.typeId) ?? null;
  return (
    <div className="space-y-3 p-1.5" data-testid="context-result">
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
        <dt className="text-muted-foreground">Company</dt>
        <dd className="font-medium">{company.name} ({company.code})</dd>
        <dt className="text-muted-foreground">Branch</dt>
        <dd className="font-medium">{b ? `${b.name} (${b.code})` : "Company level · all branches"}</dd>
        <dt className="text-muted-foreground">Line of business</dt>
        <dd className="font-medium">{t ? `${t.type} · ${t.subCategory} › ${t.category}` : "None (company level)"}</dd>
      </dl>
      {!company.branches.length && (
        <Alert tone="info" title={`${company.name} has no branch yet`}>
          Business entries need a branch. Until an administrator adds one, you can work at company level: administration, reports and head
          office work.
        </Alert>
      )}
      {current ? (
        <div className="flex items-center justify-between gap-2">
          <span className="flex items-center gap-1.5 text-sm text-primary">
            <Check className="size-4" /> This is your working context.
          </span>
          <button type="button" onClick={onClose} className="rounded-md border px-3 py-1.5 text-sm hover:bg-hover">
            Close
          </button>
        </div>
      ) : (
        <button type="button" onClick={onUse} className="w-full rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90">
          Use this context
        </button>
      )}
    </div>
  );
}

const BLOCK_TITLE: Record<BlockReason, string> = {
  review: "Access review needed",
  "not-ready": "Not set up for business entries",
  "no-branch": "No branch you can use",
  "no-type": "No line of business you can use",
};

/** A step with nothing to choose: say why and offer what can be done instead. */
function Blocked({
  reason,
  mode,
  company,
  canSetUp,
  setupHref,
  onCompanyLevel,
  onBranchOnly,
  onBack,
  onCompanyWise,
}: {
  reason: BlockReason;
  mode: ScopeMode;
  company: Company | null;
  canSetUp: boolean;
  setupHref: string;
  onCompanyLevel: (() => void) | null;
  onBranchOnly: (() => void) | null;
  onBack: (() => void) | null;
  onCompanyWise: (() => void) | null;
}) {
  const text =
    reason === "review" || reason === "not-ready"
      ? problemText(reason, mode)
      : reason === "no-branch"
        ? `You have no branch${company ? ` in ${company.name}` : ""} where business entries can be made. An administrator can add a branch or give you access to one.`
        : "None of your branches carries a line of business yet, so there is nothing to choose by line of business. You can still choose by company.";
  return (
    <div className="space-y-2 p-1" data-testid="context-blocked">
      <Alert tone="info" title={BLOCK_TITLE[reason]}>
        {text}
      </Alert>
      <div className="flex flex-col gap-1.5">
        {onCompanyLevel && (
          <button type="button" className="w-full rounded-md border px-3 py-2 text-sm hover:bg-hover" onClick={onCompanyLevel}>
            Work at company level (reports and administration)
          </button>
        )}
        {onBranchOnly && (
          <button type="button" className="w-full rounded-md border px-3 py-2 text-sm hover:bg-hover" onClick={onBranchOnly}>
            Use this branch for reports only
          </button>
        )}
        {onCompanyWise && (
          <button type="button" className="w-full rounded-md border px-3 py-2 text-sm hover:bg-hover" onClick={onCompanyWise}>
            Choose by company instead
          </button>
        )}
        {canSetUp && reason !== "review" && (
          <Link href={setupHref} className="w-full rounded-md border px-3 py-2 text-center text-sm hover:bg-hover">
            Set up branches and lines of business
          </Link>
        )}
        {onBack && (
          <button type="button" className="flex items-center justify-center gap-1.5 rounded-md px-3 py-2 text-sm text-muted-foreground hover:bg-hover" onClick={onBack}>
            <ArrowLeft className="size-4" /> Choose another
          </button>
        )}
      </div>
    </div>
  );
}

function Empty({ children }: { children: React.ReactNode }) {
  return <p className="px-3 py-8 text-center text-sm text-muted-foreground">{children}</p>;
}

/** Says, once, when a remembered choice could not be used any more. */
export function ContextNotice() {
  const { contextNotice, dismissContextNotice } = useCompany();
  if (!contextNotice) return null;
  return (
    <div className="mb-4 flex items-start gap-2" data-testid="context-notice">
      <Alert tone="info" className="flex-1">
        {contextNotice}
      </Alert>
      <button type="button" onClick={dismissContextNotice} className="rounded-md p-1.5 text-muted-foreground hover:bg-hover" aria-label="Dismiss">
        <X className="size-4" />
      </button>
    </div>
  );
}

/** The working context as a line, for forms: what new entries will be made in. */
export function useWorkingContext() {
  const { company, operational } = useCompany();
  const branch: Branch | null = company.branches.find((b) => b.id === operational.branchId) ?? null;
  const type: TypePath | null = company.types.find((t) => t.typeId === operational.typeId) ?? null;
  return { branch, type, resolution: resolveType(company, operational.branchId, operational.typeId) };
}


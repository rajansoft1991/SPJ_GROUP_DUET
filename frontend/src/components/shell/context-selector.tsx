"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { Building2, Check, ChevronRight, ChevronsUpDown, Layers, MapPin, Search, ShieldAlert, X } from "lucide-react";
import { useMemo, useState } from "react";
import {
  allBranches,
  allTypes,
  branchLabel,
  branchProblem,
  branchScoped,
  companiesWithType,
  eligibleBranches,
  OPERATIONAL_VIEWS,
  PROBLEM_TEXT,
  resolveType,
  saveContext,
  typeLabel,
  type OperationalContext,
  type OperationalView,
} from "@/lib/operational-context";
import { rememberCompany } from "@/lib/session";
import type { Branch, Company, TypePath } from "@/lib/types";
import { confirmLeave } from "@/lib/unsaved";
import { cn } from "@/lib/utils";
import { Alert } from "@/components/ui/display";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/overlay";
import { BRANCH_ICON } from "./branch-picker";
import { useCompany } from "./context";

/*
 * The operational context selector: one control, three views, one working context.
 *
 * TODO(operational-views): only views 04 Business Type Wise, 05 Company Wise (the default) and
 * 07 Branch Wise are built. The other seven are future views, each needing separate owner approval
 * before any work starts: 01 Group Wise, 02 Business Category Wise, 03 Business Sub-Category Wise,
 * 06 Company Business Wise, 08 Location Wise, 09 Module Wise and 10 Consolidated View. Their flows,
 * dependencies and compatibility checks are in docs/OPERATIONAL_VIEWS.md. Do not add tabs or hidden
 * paths for them here.
 */

type Step = "company" | "branch" | "type";

/** Steps of each view, in order. Every view ends in the same context: company, branch, type. */
const STEPS: Record<OperationalView, Step[]> = {
  company: ["company", "branch", "type"], // 05: Company > authorised Branch > applicable Type
  type: ["type", "company", "branch"], //    04: Type > authorised Company > eligible Branch
  branch: ["branch", "type"], //             07: authorised Company Branch > applicable Type
};

/** A choice in progress. branchId null with branchSet = company level. */
type Draft = { companyId: string | null; branchId: string | null; branchSet: boolean; typeId: string | null };

export function ContextSelector({ className, full }: { className?: string; full?: boolean }) {
  const { me, company, operational, setOperational } = useCompany();
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [view, setView] = useState<OperationalView>(operational.view);
  const [draft, setDraft] = useState<Draft>({ companyId: null, branchId: null, branchSet: false, typeId: null });
  const [query, setQuery] = useState("");

  const branch = company.branches.find((b) => b.id === operational.branchId) ?? null;
  const type = company.types.find((t) => t.typeId === operational.typeId) ?? null;
  const res = resolveType(company, operational.branchId, operational.typeId);

  const start = (v: OperationalView) => {
    setView(v);
    setQuery("");
    setDraft({ companyId: null, branchId: null, branchSet: false, typeId: null });
  };

  const apply = (ctx: OperationalContext) => {
    const same =
      ctx.companyId === operational.companyId && ctx.branchId === operational.branchId && ctx.typeId === operational.typeId;
    if (!same && !confirmLeave()) return;
    setOpen(false);
    if (ctx.companyId === company.id) {
      setOperational(ctx);
      return;
    }
    // Another company: remember the choice for it, then open it. Its shell checks the choice
    // against that company's access and mappings before using it.
    saveContext(me.user.id, ctx);
    rememberCompany(ctx.companyId);
    router.push(`/c/${ctx.companyId}/dashboard`);
  };

  const steps = STEPS[view];
  const companyOf = (id: string | null) => me.companies.find((c) => c.id === id) ?? null;
  const dc = companyOf(draft.companyId);

  // The next step that still needs the user, skipping a step only when it has one valid choice.
  const next = useMemo(() => nextStep(view, draft, me.companies), [view, draft, me.companies]);

  // Finish when every step is decided.
  const finish = (d: Draft) => {
    const c = companyOf(d.companyId);
    if (!c) return;
    apply({ view, companyId: c.id, branchId: d.branchId, typeId: d.typeId });
  };

  const choose = (patch: Partial<Draft>) => {
    const d = { ...draft, ...patch };
    setQuery("");
    const n = nextStep(view, d, me.companies);
    if (n.kind === "done") finish(n.draft);
    else setDraft(n.draft);
  };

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
              {branch ? `${branch.name} (${branch.code})` : company.branches.length ? "All branches" : "No branch yet"}
              {" · "}
              {type
                ? type.type
                : res.state === "choose"
                  ? "Choose line of business"
                  : res.state === "not-ready"
                    ? "Not set up"
                    : res.state === "review"
                      ? "Access review needed"
                      : "Company level"}
            </span>
          </span>
          <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-[min(26rem,calc(100vw-1rem))] overflow-hidden" data-testid="context-panel">
        <div role="tablist" aria-label="How to choose" className="flex gap-1 border-b p-1.5">
          {OPERATIONAL_VIEWS.map((v) => (
            <button
              key={v.id}
              type="button"
              role="tab"
              aria-selected={view === v.id}
              data-testid={`view-${v.code}`}
              onClick={() => start(v.id)}
              className={cn(
                "flex-1 rounded-md px-2 py-1.5 text-center text-xs font-medium transition-colors hover:bg-hover",
                view === v.id ? "bg-primary/10 text-primary" : "text-muted-foreground",
              )}
            >
              {v.label}
            </button>
          ))}
        </div>

        <Trail
          view={view}
          draft={draft}
          company={dc}
          types={allTypes(me)}
          onBack={(s) => setDraft(back(steps, s, draft))}
        />

        {next.kind === "ask" && next.step !== "type" && (
          <div className="flex items-center gap-2 border-b px-3">
            <Search className="size-4 text-muted-foreground" />
            <input
              autoFocus
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={next.step === "company" ? "Search companies…" : next.step === "branch" ? "Search branches…" : "Search…"}
              className="h-10 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
            />
          </div>
        )}

        <div className="scrollbar-thin max-h-[min(24rem,60vh)] overflow-y-auto p-1.5">
          {next.kind === "ask" && next.step === "company" && (
            <CompanyStep view={view} draft={draft} query={query} current={company.id} onPick={(id) => choose({ companyId: id })} />
          )}
          {next.kind === "ask" && next.step === "branch" && (
            <BranchStep view={view} draft={draft} query={query} current={operational.branchId} onPick={choose} />
          )}
          {next.kind === "ask" && next.step === "type" && (
            <TypeStep view={view} draft={draft} query={query} setQuery={setQuery} current={operational.typeId} onPick={choose} onFinish={finish} />
          )}
        </div>

        <div className="flex items-center gap-2 border-t px-3 py-2 text-[0.6875rem] text-muted-foreground">
          <span className="flex-1">{OPERATIONAL_VIEWS.find((v) => v.id === view)?.path}. Every way gives the same working context.</span>
          <Link href="/select-company" onClick={(e) => {
              if (!confirmLeave("Opening the company list")) e.preventDefault();
              else setOpen(false);
            }}
            className="shrink-0 font-medium text-primary hover:underline">
            All companies
          </Link>
        </div>
      </PopoverContent>
    </Popover>
  );
}

type Next = { kind: "ask"; step: Step; draft: Draft } | { kind: "done"; draft: Draft };

/** Works out the next step to ask, filling in any step that has a single valid choice. */
function nextStep(view: OperationalView, d0: Draft, companies: Company[]): Next {
  const d = { ...d0 };
  const companyOf = (id: string | null) => companies.find((c) => c.id === id) ?? null;
  for (const step of STEPS[view]) {
    if (step === "company" && !d.companyId) {
      const options =
        view === "type" && d.typeId
          ? companiesWithType({ companies } as never, d.typeId).filter((c) => eligibleBranches(c, d.typeId!).length)
          : companies;
      if (options.length === 1) d.companyId = options[0].id;
      else return { kind: "ask", step, draft: d };
    }
    if (step === "branch" && !d.branchSet) {
      const c = companyOf(d.companyId);
      if (view === "branch" && !c) {
        const usable = companies.flatMap((x) => x.branches.filter((b) => branchScoped(x, b)).map((b) => ({ x, b })));
        if (usable.length === 1) {
          d.companyId = usable[0].x.id;
          d.branchId = usable[0].b.id;
          d.branchSet = true;
          continue;
        }
        return { kind: "ask", step, draft: d };
      }
      if (!c) return { kind: "ask", step: "company", draft: d };
      if (view === "type" && d.typeId) {
        const options = eligibleBranches(c, d.typeId);
        if (options.length === 1) {
          d.branchId = options[0].id;
          d.branchSet = true;
          continue;
        }
        return { kind: "ask", step, draft: d };
      }
      // Company wise: company level (when allowed) and every branch are choices.
      const choices = (c.allBranches ? 1 : 0) + c.branches.filter((b) => branchScoped(c, b)).length;
      if (choices === 1 && !c.allBranches) {
        d.branchId = c.branches.find((b) => branchScoped(c, b))!.id;
        d.branchSet = true;
        continue;
      }
      if (choices === 1 && c.allBranches && !c.branches.length) {
        d.branchId = null;
        d.branchSet = true;
        continue;
      }
      return { kind: "ask", step, draft: d };
    }
    if (step === "type" && !d.typeId) {
      if (view === "type") {
        const types = allTypes({ companies } as never);
        if (types.length === 1) d.typeId = types[0].typeId;
        else return { kind: "ask", step, draft: d };
        continue;
      }
      const c = companyOf(d.companyId);
      if (!c) return { kind: "ask", step: "company", draft: d };
      const r = resolveType(c, d.branchId, null);
      if (r.state === "derived") {
        d.typeId = r.typeId;
        continue;
      }
      if (r.state === "company-level") continue; // no branch: company functions only
      return { kind: "ask", step, draft: d };
    }
  }
  return { kind: "done", draft: d };
}

function back(steps: Step[], to: Step, d: Draft): Draft {
  const i = steps.indexOf(to);
  const out = { ...d };
  for (const s of steps.slice(i)) {
    if (s === "company") out.companyId = null;
    if (s === "branch") {
      out.branchId = null;
      out.branchSet = false;
    }
    if (s === "type") out.typeId = null;
  }
  return out;
}

function Trail({
  view,
  draft,
  company,
  types,
  onBack,
}: {
  view: OperationalView;
  draft: Draft;
  company: Company | null;
  types: TypePath[];
  onBack: (s: Step) => void;
}) {
  const parts: { step: Step; label: string }[] = [];
  for (const s of STEPS[view]) {
    if (s === "company" && company && (view !== "branch")) parts.push({ step: s, label: company.name });
    if (s === "branch" && draft.branchSet) {
      const b = company?.branches.find((x) => x.id === draft.branchId);
      parts.push({ step: s, label: b ? (view === "branch" ? branchLabel(b, company!) : b.name) : "All branches" });
    }
    if (s === "type" && draft.typeId) {
      const t = types.find((x) => x.typeId === draft.typeId);
      if (t) parts.push({ step: s, label: t.type });
    }
  }
  if (!parts.length) return null;
  return (
    <div className="flex flex-wrap items-center gap-1 border-b px-3 py-2 text-xs">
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

const matches = (q: string, ...texts: string[]) => !q || texts.join(" ").toLowerCase().includes(q.trim().toLowerCase());

function CompanyStep({
  view,
  draft,
  query,
  current,
  onPick,
}: {
  view: OperationalView;
  draft: Draft;
  query: string;
  current: string;
  onPick: (id: string) => void;
}) {
  const { me } = useCompany();
  const list = view === "type" && draft.typeId ? companiesWithType(me, draft.typeId) : me.companies;
  const shown = list.filter((c) => matches(query, c.name, c.code, c.legalName));
  if (!shown.length) return <Empty>No company matches.</Empty>;
  return (
    <>
      {shown.map((c) => {
        const eligible = view === "type" && draft.typeId ? eligibleBranches(c, draft.typeId).length : null;
        return (
          <Row
            key={c.id}
            testId={`company-${c.code}`}
            icon={<Building2 />}
            title={`${c.name} (${c.code})`}
            note={
              eligible === null
                ? c.types.map((t) => t.type).join(", ")
                : eligible
                  ? `${eligible} branch${eligible === 1 ? "" : "es"} for this line of business`
                  : "No branch of yours carries this line of business here"
            }
            disabled={eligible === 0}
            current={c.id === current && view !== "type"}
            onClick={() => onPick(c.id)}
          />
        );
      })}
    </>
  );
}

function BranchStep({
  view,
  draft,
  query,
  current,
  onPick,
}: {
  view: OperationalView;
  draft: Draft;
  query: string;
  current: string | null;
  onPick: (patch: Partial<Draft>) => void;
}) {
  const { me } = useCompany();
  if (view === "branch") {
    const rows = allBranches(me).filter(({ company: c, branch: b }) => matches(query, b.name, b.code, c.name, c.code));
    if (!rows.length) return <Empty>No branch matches.</Empty>;
    return (
      <>
        {rows.map(({ company: c, branch: b }) => (
          <BranchRow key={b.id} c={c} b={b} label={branchLabel(b, c)} current={b.id === current} onPick={() => onPick({ companyId: c.id, branchId: b.id, branchSet: true })} />
        ))}
      </>
    );
  }
  const c = me.companies.find((x) => x.id === draft.companyId);
  if (!c) return null;
  if (view === "type" && draft.typeId) {
    const list = eligibleBranches(c, draft.typeId).filter((b) => matches(query, b.name, b.code));
    if (!list.length) return <Empty>No branch of yours carries this line of business in {c.name}.</Empty>;
    return (
      <>
        {list.map((b) => (
          <BranchRow key={b.id} c={c} b={b} label={`${b.name} (${b.code})`} current={b.id === current} onPick={() => onPick({ branchId: b.id, branchSet: true })} />
        ))}
      </>
    );
  }
  const list = c.branches.filter((b) => matches(query, b.name, b.code));
  return (
    <>
      {!c.branches.length && (
        <Alert tone="info" title={`${c.name} has no branch yet`} className="m-1">
          Business entries need a branch. You can still work at company level: administration, reports and head office work.
        </Alert>
      )}
      {c.allBranches && matches(query, "all branches company level") && (
        <Row
          testId="branch-all"
          icon={<Layers />}
          title="Company level · all branches"
          note="Administration, reports and head office common work. No line of business."
          current={current === null}
          onClick={() => onPick({ branchId: null, branchSet: true, typeId: null })}
        />
      )}
      {list.map((b) => (
        <BranchRow key={b.id} c={c} b={b} label={`${b.name} (${b.code})`} current={b.id === current} onPick={() => onPick({ branchId: b.id, branchSet: true })} />
      ))}
    </>
  );
}

function BranchRow({ c, b, label, current, onPick }: { c: Company; b: Branch; label: string; current: boolean; onPick: () => void }) {
  const problem = branchProblem(c, b);
  const Icon = BRANCH_ICON[b.kind] ?? MapPin;
  const types = c.types.filter((t) => (b.types ?? []).includes(t.typeId)).map((t) => t.type);
  return (
    <Row
      testId={`branch-${c.code}-${b.code}`}
      icon={<Icon />}
      title={label}
      note={problem === "review" ? "Access review needed" : problem === "not-ready" ? "No line of business set up" : types.join(", ")}
      badge={problem === "review" ? <ShieldAlert className="size-4 shrink-0 text-muted-foreground" /> : undefined}
      disabled={problem === "review"}
      current={current}
      onClick={onPick}
    />
  );
}

function TypeStep({
  view,
  draft,
  query,
  setQuery,
  current,
  onPick,
  onFinish,
}: {
  view: OperationalView;
  draft: Draft;
  query: string;
  setQuery: (q: string) => void;
  current: string | null;
  onPick: (patch: Partial<Draft>) => void;
  onFinish: (d: Draft) => void;
}) {
  const { me } = useCompany();
  if (view === "type") {
    const list = allTypes(me).filter((t) => matches(query, t.type, t.subCategory, t.category));
    return (
      <>
        <div className="mb-1 flex items-center gap-2 border-b px-1.5 pb-1.5">
          <Search className="size-4 text-muted-foreground" />
          <input
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search lines of business…"
            className="h-8 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
          />
        </div>
        {list.length ? (
          list.map((t) => (
            <Row key={t.typeId} testId={`type-${t.typeId}`} icon={<Layers />} title={t.type} note={`${t.subCategory} › ${t.category}`} current={t.typeId === current} onClick={() => onPick({ typeId: t.typeId })} />
          ))
        ) : (
          <Empty>No line of business matches.</Empty>
        )}
      </>
    );
  }
  const c = me.companies.find((x) => x.id === draft.companyId);
  if (!c) return null;
  const r = resolveType(c, draft.branchId, null);
  if (r.state === "review" || r.state === "not-ready") {
    return (
      <div className="space-y-2 p-1">
        <Alert tone="info" title={r.state === "review" ? "Access review needed" : "Not set up for business entries"}>
          {PROBLEM_TEXT[r.state]}
        </Alert>
        {r.state === "not-ready" && (
          <button type="button" className="w-full rounded-md border px-3 py-2 text-sm hover:bg-hover" onClick={() => onFinish({ ...draft, typeId: null })}>
            Work at this branch without a line of business
          </button>
        )}
      </div>
    );
  }
  if (r.state !== "choose") return null;
  return (
    <>
      <p className="px-2 pb-1 pt-1 text-xs text-muted-foreground">This branch runs more than one line of business. Choose the one you are working in.</p>
      {r.options.map((t) => (
        <Row key={t.typeId} testId={`type-${t.typeId}`} icon={<Layers />} title={t.type} note={typeLabel(t)} current={t.typeId === current} onClick={() => onPick({ typeId: t.typeId })} />
      ))}
    </>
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


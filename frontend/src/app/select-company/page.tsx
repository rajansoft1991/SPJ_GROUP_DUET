"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { Building2, Clock, Database, LogOut, MapPin, Search, ShieldCheck, Star } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { lastCompany, rememberCompany, useMe, useSignOut } from "@/lib/session";
import { matchesSearch } from "@/lib/search";
import { LEVEL_LABEL, type Company } from "@/lib/types";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Avatar, Badge, Card, Skeleton } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { AuthThemeToggle } from "@/components/ui/theme-switch";
import { Logo } from "@/components/shell/logo";

/** Companies grouped by business category; a company with types in two categories appears in both. */
function byCategory(companies: Company[]) {
  const map = new Map<string, { label: string; companies: Company[] }>();
  for (const c of companies) {
    for (const t of c.types) {
      const entry = map.get(t.categoryId) ?? { label: t.category, companies: [] };
      if (!entry.companies.includes(c)) entry.companies.push(c);
      map.set(t.categoryId, entry);
    }
  }
  return [...map.values()];
}

export default function SelectCompanyPage() {
  const me = useMe();
  const router = useRouter();
  const signOut = useSignOut();
  const [query, setQuery] = useState("");
  const [last, setLast] = useState<string | null>(null);

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- localStorage is only readable after mount
    setLast(lastCompany());
  }, []);
  useEffect(() => {
    if (me.data?.user.mustChangePassword) router.replace("/change-password");
    else if (me.data?.user.mfaSetupRequired) router.replace("/setup-two-step");
  }, [me.data, router]);

  const q = query.trim();
  const filtered = useMemo(
    () =>
      (me.data?.companies ?? []).filter((c) =>
        matchesSearch(q, {
          code: c.code,
          name: `${c.name} ${c.legalName}`,
          letters: c.types.flatMap((t) => [t.type, t.subCategory, t.category]).join(" "),
        }),
      ),
    [me.data, q],
  );
  const groups = byCategory(filtered);
  const masterGroups = useMemo(() => {
    const seen = new Map<string, string>();
    for (const c of me.data?.companies ?? []) {
      if (!seen.has(c.groupId)) seen.set(c.groupId, c.group);
    }
    return [...seen.entries()].map(([id, name]) => ({ id, name }));
  }, [me.data]);

  const open = (c: Company) => {
    rememberCompany(c.id);
    router.push(`/c/${c.id}/dashboard`);
  };

  return (
    <div className="min-h-screen">
      <header className="sticky top-0 z-10 border-b bg-topbar backdrop-blur-md">
        <div className="mx-auto flex h-14 max-w-6xl items-center gap-3 px-4 sm:px-6">
          <Logo />
          <div className="flex-1" />
          <AuthThemeToggle />
          {me.data && (
            <div className="flex items-center gap-2">
              <Avatar name={me.data.user.fullName} />
              <span className="hidden text-sm font-medium sm:inline">{me.data.user.fullName}</span>
            </div>
          )}
          <Button variant="ghost" size="sm" aria-label="Sign out" onClick={signOut}>
            <LogOut />
            <span className="hidden sm:inline">Sign out</span>
          </Button>
        </div>
      </header>

      <main className="mx-auto max-w-6xl space-y-8 px-4 py-10 sm:px-6">
        <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <div className="space-y-1.5">
            <h1 className="text-2xl font-semibold tracking-tight">Choose a company</h1>
            <p className="text-sm text-muted-foreground">
              {me.data
                ? `You have access to ${me.data.companies.length} ${me.data.companies.length === 1 ? "company" : "companies"}. You can switch at any time from the top bar.`
                : "Loading your companies…"}
            </p>
          </div>
          <div className="relative w-full sm:w-80">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Search by name or type of business" className="pl-9" />
          </div>
        </div>

        {me.isPending && (
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {Array.from({ length: 6 }).map((_, i) => (
              <Skeleton key={i} className="h-44 rounded-xl" />
            ))}
          </div>
        )}

        {masterGroups.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {masterGroups.map((g) => (
              <Link
                key={g.id}
                href={`/g/${g.id}/masters`}
                className="inline-flex items-center gap-2 rounded-lg border bg-card px-3 py-2 text-sm font-medium hover:border-primary/40"
              >
                <Database className="size-4" />
                Master Dashboard · {g.name}
              </Link>
            ))}
          </div>
        )}

        {me.data && me.data.companies.length === 0 && (
          <Card className="flex flex-col items-center gap-3 px-6 py-14 text-center">
            <span className="flex size-12 items-center justify-center rounded-full bg-muted text-muted-foreground">
              <Building2 className="size-6" />
            </span>
            <h2 className="text-lg font-semibold">No company access yet</h2>
            <p className="max-w-md text-sm text-muted-foreground">
              Your account is active, but no role has been granted to you in any company. Ask your administrator to grant access.
            </p>
          </Card>
        )}

        {me.data && me.data.companies.length > 0 && groups.length === 0 && (
          <p className="py-10 text-center text-sm text-muted-foreground">No company matches “{query}”.</p>
        )}

        {groups.map((g) => (
          <section key={g.label} className="space-y-3">
            <h2 className="text-[0.75rem] font-semibold uppercase tracking-wider text-muted-foreground">{g.label}</h2>
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              {g.companies.map((c) => (
                <CompanyCard key={c.id} c={c} last={c.id === last} onOpen={() => open(c)} />
              ))}
            </div>
          </section>
        ))}
      </main>
    </div>
  );
}

function CompanyCard({ c, last, onOpen }: { c: Company; last: boolean; onOpen: () => void }) {
  return (
    <button
      type="button"
      onClick={onOpen}
      className={cn(
        "group flex flex-col gap-4 rounded-xl border bg-card p-5 text-left shadow-xs transition-all hover:-translate-y-0.5 hover:border-primary/40 hover:shadow-md",
        last && "border-primary/40",
      )}
    >
      <div className="flex items-start gap-3">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-sm font-semibold text-primary">
          {c.code.slice(0, 4)}
        </span>
        <div className="min-w-0 flex-1">
          <p className="truncate font-semibold group-hover:text-primary">{c.name}</p>
          <p className="truncate text-[0.8125rem] text-muted-foreground">{c.legalName}</p>
        </div>
        {last && (
          <Badge tone="primary">
            <Clock />
            Last used
          </Badge>
        )}
      </div>
      <div className="flex flex-wrap gap-1.5">
        {c.types.map((t) => (
          <Badge key={t.typeId} tone={t.primary ? "primary" : "outline"} title={`${t.category} › ${t.subCategory} › ${t.type}`}>
            {t.primary && <Star />}
            {t.type}
          </Badge>
        ))}
      </div>
      <div className="mt-auto space-y-1.5 border-t pt-3 text-[0.8125rem] text-muted-foreground">
        <p className="flex items-center gap-2">
          <MapPin className="size-3.5" />
          {c.allBranches ? `All ${c.branches.length} branches` : `${c.branches.length} of the branches`}
        </p>
        <p className="flex items-center gap-2 truncate">
          <ShieldCheck className="size-3.5 shrink-0" />
          <span className="truncate">
            {c.grants.map((g) => `${g.role} (${LEVEL_LABEL[g.level].toLowerCase()})`).join(", ")}
          </span>
        </p>
      </div>
    </button>
  );
}

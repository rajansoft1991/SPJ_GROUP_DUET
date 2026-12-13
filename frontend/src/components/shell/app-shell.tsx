"use client";

import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { ShieldAlert, TriangleAlert } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, errorMessage } from "@/lib/api";
import { visibleMenu } from "@/lib/menu";
import { usePreferences } from "@/lib/preferences";
import { PreferencesSync, rememberCompany, useMe, usePermissions } from "@/lib/session";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ShellSkeleton } from "./shell-skeleton";
import { Customizer } from "./appearance";
import { CommandPalette } from "./command-palette";
import { CompanyContext, ShellContext, type CompanyContextValue } from "./context";
import { HorizontalMenu } from "./horizontal-menu";
import { MobileNav, Sidebar, SIDEBAR_WIDTH, SIDEBAR_WIDTH_COLLAPSED } from "./sidebar";
import { TopNav } from "./top-nav";

const branchKey = (companyId: string) => `spj-branch:${companyId}`;

function storedBranch(companyId: string): string | null | undefined {
  try {
    const v = localStorage.getItem(branchKey(companyId));
    return v === null ? undefined : v === "all" ? null : v;
  } catch {
    return undefined;
  }
}

/** Everything inside /c/{companyId}: sidebar or horizontal menu, top bar, drawers and dialogs. */
export function AppShell({ children }: { children: React.ReactNode }) {
  const { companyId } = useParams<{ companyId: string }>();
  const router = useRouter();
  const me = useMe();
  const perms = usePermissions(companyId);
  const { prefs } = usePreferences();

  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [customizerOpen, setCustomizerOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [chosenBranch, setChosenBranch] = useState<Record<string, string | null>>({});

  useEffect(() => {
    if (me.data?.user.mustChangePassword) router.replace("/change-password");
    else if (me.data?.user.mfaSetupRequired) router.replace("/setup-two-step");
  }, [me.data, router]);

  useEffect(() => {
    if (perms.data) rememberCompany(companyId);
  }, [perms.data, companyId]);

  const company = perms.data?.company;

  const branchId = useMemo(() => {
    if (!company) return null;
    const wanted = companyId in chosenBranch ? chosenBranch[companyId] : storedBranch(companyId);
    if (wanted && company.branches.some((b) => b.id === wanted)) return wanted;
    if (wanted === null && company.allBranches) return null;
    return company.allBranches ? null : (company.branches[0]?.id ?? null);
  }, [company, companyId, chosenBranch]);

  const setBranchId = useCallback(
    (id: string | null) => {
      setChosenBranch((m) => ({ ...m, [companyId]: id }));
      try {
        localStorage.setItem(branchKey(companyId), id ?? "all");
      } catch {}
    },
    [companyId],
  );

  const ui = useMemo(
    () => ({ mobileNavOpen, setMobileNavOpen, customizerOpen, setCustomizerOpen, paletteOpen, setPaletteOpen }),
    [mobileNavOpen, customizerOpen, paletteOpen],
  );

  const ctx = useMemo<CompanyContextValue | null>(() => {
    if (!me.data || !perms.data) return null;
    return {
      companyId,
      company: perms.data.company,
      perms: perms.data,
      me: me.data,
      menu: visibleMenu(perms.data),
      branchId,
      setBranchId,
      href: (path: string) => `/c/${companyId}/${path}`,
    };
  }, [me.data, perms.data, companyId, branchId, setBranchId]);

  // A pending password change or two-step setup also makes company calls fail with 403; the effect above
  // redirects, so show the skeleton rather than flashing "no access". Waiting for `me`
  // keeps the two cases apart when the permissions call finishes first.
  if (me.data?.user.mustChangePassword || me.data?.user.mfaSetupRequired) {
    return <ShellSkeleton />;
  }
  if (me.data && perms.error instanceof ApiError && perms.error.status === 403) {
    return <NoAccess />;
  }
  const error = me.error ?? perms.error;
  // 401 means the session ended (api() is already sending the user to sign in); a 403 before
  // `me` arrives is decided by the two checks above once it does.
  if (error && !(error instanceof ApiError && (error.status === 401 || (error.status === 403 && !me.data)))) {
    return <LoadError message={errorMessage(error)} onRetry={() => (me.error ? me.refetch() : perms.refetch())} />;
  }

  const vertical = prefs.layout === "vertical";
  const collapsed = prefs.sidebarCollapsed;

  if (!ctx) {
    return (
      <>
        <PreferencesSync me={me.data} />
        <ShellSkeleton />
      </>
    );
  }

  return (
    <ShellContext.Provider value={ui}>
      <CompanyContext.Provider value={ctx}>
        <PreferencesSync me={me.data} />
        <a href="#main" className="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-[70] focus:rounded-md focus:bg-card focus:px-3 focus:py-2 focus:shadow">
          Skip to content
        </a>
        {vertical && <Sidebar />}
        <div
          className={cn(
            "flex min-h-screen flex-col transition-[padding] duration-200 ease-out",
            vertical && (collapsed ? SIDEBAR_WIDTH_COLLAPSED : SIDEBAR_WIDTH),
          )}
        >
          <TopNav />
          {!vertical && <HorizontalMenu />}
          <main id="main" className="flex-1">
            <div className="mx-auto w-full max-w-[1600px] px-4 py-6 sm:px-6 lg:px-8 lg:py-8">{children}</div>
          </main>
          <footer className="border-t">
            <div className="mx-auto flex max-w-[1600px] items-center justify-between gap-4 px-4 py-3 text-xs text-muted-foreground sm:px-6 lg:px-8">
              <span>© {new Date().getFullYear()} SPJ GROUP (Santan Parwati)</span>
              <span>SPJ GROUP ERP 0.1 · Phase 1</span>
            </div>
          </footer>
        </div>
        <MobileNav />
        <Customizer />
        <CommandPalette />
      </CompanyContext.Provider>
    </ShellContext.Provider>
  );
}

function CenteredMessage({ icon, title, children }: { icon: React.ReactNode; title: string; children: React.ReactNode }) {
  return (
    <div className="flex min-h-screen items-center justify-center p-6">
      <div className="max-w-md space-y-4 text-center">
        <span className="mx-auto flex size-12 items-center justify-center rounded-full bg-muted text-muted-foreground">{icon}</span>
        <h1 className="text-xl font-semibold">{title}</h1>
        {children}
      </div>
    </div>
  );
}

function NoAccess() {
  return (
    <CenteredMessage icon={<ShieldAlert className="size-6" />} title="You do not have access to this company">
      <p className="text-sm text-muted-foreground">
        None of your roles covers this company or any of its branches. Ask an administrator for access, or open another company.
      </p>
      <Link href="/select-company" className={buttonClass("primary", "md")}>
        Choose a company
      </Link>
    </CenteredMessage>
  );
}

function LoadError({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <CenteredMessage icon={<TriangleAlert className="size-6" />} title="Could not load this page">
      <p className="text-sm text-muted-foreground">{message}</p>
      <Button onClick={onRetry}>Try again</Button>
    </CenteredMessage>
  );
}

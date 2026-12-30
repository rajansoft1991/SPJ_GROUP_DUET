"use client";

import Link from "next/link";
import { useParams, usePathname, useRouter } from "next/navigation";
import { ShieldAlert, TriangleAlert } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ApiError, errorMessage } from "@/lib/api";
import { areaOfPath, visibleMenu } from "@/lib/menu";
import { DEFAULT_MENU_STYLE, loadMenuStyle, menuFor, saveMenuStyle, type MenuStyle } from "@/lib/navigation";
import { loadContext, revalidate, saveContext, type OperationalContext } from "@/lib/operational-context";
import { usePreferences } from "@/lib/preferences";
import { PreferencesSync, rememberCompany, useMe, usePermissions } from "@/lib/session";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ShellSkeleton } from "./shell-skeleton";
import { Customizer } from "./appearance";
import { CommandPalette } from "./command-palette";
import { CompanyContext, NavContext, ShellContext, type CompanyContextValue, type NavValue } from "./context";
import { ContextNotice } from "./context-selector";
import { HorizontalMenu } from "./horizontal-menu";
import { MobileNav, Sidebar, SIDEBAR_WIDTH, SIDEBAR_WIDTH_COLLAPSED } from "./sidebar";
import { TopNav } from "./top-nav";

/** Everything inside /c/{companyId}: sidebar or horizontal menu, top bar, drawers and dialogs. */
export function AppShell({ children }: { children: React.ReactNode }) {
  const { companyId } = useParams<{ companyId: string }>();
  const pathname = usePathname();
  const router = useRouter();
  const me = useMe();
  const perms = usePermissions(companyId);
  const { prefs } = usePreferences();

  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [customizerOpen, setCustomizerOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [chosen, setChosen] = useState<Record<string, OperationalContext>>({});
  const [dismissed, setDismissed] = useState<Record<string, string>>({});
  // Menu style chosen in this page's life, by user and group (the saved choice seeds it).
  const [styles, setStyles] = useState<Record<string, MenuStyle>>({});
  const qc = useQueryClient();
  const userRef = useRef<string | null>(null);

  useEffect(() => {
    if (me.data?.user.mustChangePassword) router.replace("/change-password");
    else if (me.data?.user.mfaSetupRequired) router.replace("/setup-two-step");
  }, [me.data, router]);

  useEffect(() => {
    if (perms.data) rememberCompany(companyId);
  }, [perms.data, companyId]);

  // Another user signed in on this browser without a page load: drop everything cached for the
  // previous one, so no list, document or context of theirs shows in the new session.
  const userId = me.data?.user.id ?? null;
  useEffect(() => {
    if (!userId) return;
    if (userRef.current && userRef.current !== userId) {
      qc.removeQueries({ predicate: (q) => q.queryKey[0] !== "me" });
      setChosen({});
    }
    userRef.current = userId;
  }, [userId, qc]);

  const company = perms.data?.company;

  // The working context: what was chosen in this tab, else what was remembered, checked against
  // the access and mappings the server reports now.
  const resolved = useMemo(() => {
    if (!company || !userId) return null;
    const saved = chosen[companyId] ?? loadContext(userId, companyId);
    return revalidate(company, saved);
  }, [company, companyId, chosen, userId]);

  const setOperational = useCallback(
    (ctx: OperationalContext) => {
      if (ctx.companyId !== companyId) return;
      setChosen((m) => ({ ...m, [companyId]: ctx }));
      if (userId) saveContext(userId, ctx);
    },
    [companyId, userId],
  );

  const operational = resolved?.ctx;
  const branchId = operational?.branchId ?? null;
  const typeId = operational?.typeId ?? null;

  const setBranchId = useCallback(
    (id: string | null) => {
      if (!operational) return;
      setOperational({ ...operational, branchId: id, typeId: null });
    },
    [operational, setOperational],
  );

  const ui = useMemo(
    () => ({ mobileNavOpen, setMobileNavOpen, customizerOpen, setCustomizerOpen, paletteOpen, setPaletteOpen }),
    [mobileNavOpen, customizerOpen, paletteOpen],
  );

  // A notice stays dismissed only for the same message; a later change of access shows its own.
  const notice = resolved?.notice && dismissed[companyId] !== resolved.notice ? resolved.notice : null;
  const dismissContextNotice = useCallback(
    () => setDismissed((m) => ({ ...m, [companyId]: resolved?.notice ?? "" })),
    [companyId, resolved?.notice],
  );
  const pending = resolved?.pending ?? null;
  const operationalScope = perms.data?.operationalScope === "enforce" ? "enforce" : "off";

  const ctx = useMemo<CompanyContextValue | null>(() => {
    if (!me.data || !perms.data || !operational) return null;
    return {
      companyId,
      company: perms.data.company,
      perms: perms.data,
      me: me.data,
      menu: visibleMenu(perms.data),
      branchId,
      setBranchId,
      typeId,
      operational,
      setOperational,
      pending,
      operationalScope,
      contextNotice: notice,
      dismissContextNotice,
      href: (path: string) => `/c/${companyId}/${path}`,
    };
  }, [me.data, perms.data, companyId, branchId, setBranchId, typeId, operational, setOperational, pending, operationalScope, notice, dismissContextNotice]);

  // The menu style: the user's own last choice for this group, else Modules. Changing it only
  // changes navigation (NavContext): the company context, the address and the page stay as they are.
  const groupId = perms.data?.company.groupId ?? null;
  const styleId = userId && groupId ? `${userId}:${groupId}` : null;
  const savedStyle = styleId ? (styles[styleId] ?? loadMenuStyle(userId!, groupId!)) : null;
  const style = savedStyle ?? DEFAULT_MENU_STYLE;
  const setStyle = useCallback(
    (s: MenuStyle) => {
      if (!userId || !groupId) return;
      setStyles((m) => ({ ...m, [`${userId}:${groupId}`]: s }));
      saveMenuStyle(userId, groupId, s);
    },
    [userId, groupId],
  );
  const area = areaOfPath(pathname.replace(`/c/${companyId}/`, ""));
  const nav = useMemo<NavValue>(
    () => ({ style, chosen: savedStyle !== null, setStyle, menu: menuFor(style, perms.data, operational ? { branchId } : null, area) }),
    [style, savedStyle, setStyle, perms.data, operational, branchId, area],
  );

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
        <NavContext.Provider value={nav}>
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
              {/* Not keyed by the working context: changing branch or line of business must not discard
                  an open form. Lists follow the context through their query keys; forms keep their own
                  branch and type and say so when the working context differs. */}
              <div className="mx-auto w-full max-w-[1600px] px-4 py-6 sm:px-6 lg:px-8 lg:py-8">
                <ContextNotice />
                {/* Keyed by the signed-in user: another user never inherits an open form or its work. */}
                <Fragment key={userId ?? ""}>{children}</Fragment>
              </div>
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
        </NavContext.Provider>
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

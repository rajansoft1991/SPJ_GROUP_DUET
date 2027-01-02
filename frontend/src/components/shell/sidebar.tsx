"use client";

import Link from "next/link";
import { ChevronsLeft, ChevronsRight } from "lucide-react";
import { usePreferences } from "@/lib/preferences";
import { cn } from "@/lib/utils";
import { SheetContent, Sheet, Tooltip } from "@/components/ui/overlay";
import { usePathname } from "next/navigation";
import { areaOfPath, hidesCompanyYearSwitch } from "@/lib/menu";
import { useCompany, useShell } from "./context";
import { ContextSelector } from "./context-selector";
import { Logo } from "./logo";
import { NavTree } from "./nav-tree";
import { filterProposedTree, ADMINISTRATION_SETTING, COMMON_MASTERS, SETUP_MENUS, visibleBusinessMenus, MASTER_DASHBOARD_BUSINESS_MENUS } from "@/lib/proposed-master-menu";
import { AdministrationSettingMenu, AuditMenus, CommonMastersMenu, MasterDashboardBusinessMenus, OpeningVerificationMenu } from "./proposed-master-menu";
import { BusinessContext, MenuStyleSwitch } from "./menu-style";

export const SIDEBAR_WIDTH = "lg:pl-64";
export const SIDEBAR_WIDTH_COLLAPSED = "lg:pl-[4.5rem]";

/** Vertical navigation for desktop. Collapses to an icon rail; the choice is saved in preferences. */
export function Sidebar() {
  const { prefs, update } = usePreferences();
  const { href, companyId, company, perms } = useCompany();
  const pathname = usePathname();
  const collapsed = prefs.sidebarCollapsed;
  const area = areaOfPath(pathname.replace(`/c/${companyId}/`, ""));
  const showSetup = area === "admin";
  const showMasterDashboardMenus = area === "masters";
  const showAdminMenus = showSetup && (!!filterProposedTree(ADMINISTRATION_SETTING, company, perms) || !!filterProposedTree(SETUP_MENUS[0], company, perms));
  const showAuditMenus = showSetup && (!!filterProposedTree(SETUP_MENUS[1], company, perms) || !!filterProposedTree(SETUP_MENUS[2], company, perms) || !!filterProposedTree(SETUP_MENUS[3], company, perms));
  const showCommonMasters = showMasterDashboardMenus && !!filterProposedTree(COMMON_MASTERS, company, perms);
  const showBusinessMenus = showMasterDashboardMenus && visibleBusinessMenus(MASTER_DASHBOARD_BUSINESS_MENUS, company, perms).length > 0;

  return (
    <aside
      className={cn(
        "fixed inset-y-0 left-0 z-30 hidden flex-col border-r border-sidebar-border bg-sidebar transition-[width] duration-200 ease-out lg:flex",
        collapsed ? "w-[4.5rem]" : "w-64",
      )}
      aria-label="Main navigation"
    >
      <div className={cn("flex h-14 shrink-0 items-center border-b border-sidebar-border", collapsed ? "justify-center" : "px-4")}>
        <Link href={href("dashboard")} className="min-w-0 rounded-md" aria-label="SPJ GROUP ERP home">
          <Logo collapsed={collapsed} />
        </Link>
      </div>

      <nav aria-label="Main menu" className={cn("scrollbar-thin flex-1 overflow-y-auto overflow-x-hidden py-4", collapsed ? "px-3" : "px-3")}>
        {!collapsed && <BusinessContext className="mb-4" />}
        <NavTree
          collapsed={collapsed}
          afterHomes={showAdminMenus ? (
            <nav aria-label="Administration Setting" className={cn(collapsed && "flex flex-col items-center")}>
              <AdministrationSettingMenu collapsed={collapsed} />
              <OpeningVerificationMenu collapsed={collapsed} />
            </nav>
          ) : null}
          hideSectionLabels={showSetup}
          compactAfterHomes={showSetup}
          afterSections={showAuditMenus ? (
            <nav aria-label="Audit Section" className={cn(collapsed && "flex flex-col items-center")}>
              <AuditMenus collapsed={collapsed} />
            </nav>
          ) : null}
        />
        {showCommonMasters && (
          <nav aria-label="Common Masters" className={cn("mt-5", collapsed && "flex flex-col items-center")}>
            <CommonMastersMenu collapsed={collapsed} />
          </nav>
        )}
        {showBusinessMenus && (
          <nav aria-label="Business masters" className={cn("mt-1", collapsed && "flex flex-col items-center")}>
            <MasterDashboardBusinessMenus collapsed={collapsed} />
          </nav>
        )}
      </nav>

      <div className="shrink-0 border-t border-sidebar-border p-3">
        <Tooltip content="Expand sidebar" disabled={!collapsed}>
          <button
            type="button"
            onClick={() => update({ sidebarCollapsed: !collapsed })}
            className={cn(
              "flex h-9 w-full items-center gap-3 rounded-md px-2.5 text-sm text-muted-foreground transition-colors hover:bg-hover hover:text-foreground",
              collapsed && "justify-center px-0",
            )}
            aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
          >
            {collapsed ? <ChevronsRight className="size-[1.125rem]" /> : <ChevronsLeft className="size-[1.125rem]" />}
            {!collapsed && <span>Collapse</span>}
          </button>
        </Tooltip>
      </div>
    </aside>
  );
}

/** The same navigation in a drawer, for phones and tablets (any menu layout). */
export function MobileNav() {
  const { mobileNavOpen, setMobileNavOpen } = useShell();
  const { href, companyId, company, perms } = useCompany();
  const pathname = usePathname();
  const path = pathname.replace(`/c/${companyId}/`, "");
  const hideCompanyYear = hidesCompanyYearSwitch(path);
  const area = areaOfPath(path);
  const showSetup = area === "admin";
  const showMasterDashboardMenus = area === "masters";
  const showAdminMenus = showSetup && (!!filterProposedTree(ADMINISTRATION_SETTING, company, perms) || !!filterProposedTree(SETUP_MENUS[0], company, perms));
  const showAuditMenus = showSetup && (!!filterProposedTree(SETUP_MENUS[1], company, perms) || !!filterProposedTree(SETUP_MENUS[2], company, perms) || !!filterProposedTree(SETUP_MENUS[3], company, perms));
  const showCommonMasters = showMasterDashboardMenus && !!filterProposedTree(COMMON_MASTERS, company, perms);
  const showBusinessMenus = showMasterDashboardMenus && visibleBusinessMenus(MASTER_DASHBOARD_BUSINESS_MENUS, company, perms).length > 0;
  return (
    <Sheet open={mobileNavOpen} onOpenChange={setMobileNavOpen}>
      <SheetContent side="left" title="Navigation" hideHeader className="max-w-[18rem] bg-sidebar">
        <div className="flex h-14 shrink-0 items-center border-b border-sidebar-border px-4">
          <Link href={href("dashboard")} onClick={() => setMobileNavOpen(false)}>
            <Logo />
          </Link>
        </div>
        {!hideCompanyYear && (
          <div className="border-b border-sidebar-border p-3 md:hidden">
            <ContextSelector full />
          </div>
        )}
        {/* The menu style is here on every screen size, without going through Settings. */}
        <div className="border-b border-sidebar-border p-3">
          <MenuStyleSwitch full className="flex-wrap" />
        </div>
        <nav aria-label="Main menu" className="scrollbar-thin flex-1 overflow-y-auto px-3 py-4">
          <BusinessContext className="mb-4" />
          <NavTree
            onNavigate={() => setMobileNavOpen(false)}
            afterHomes={showAdminMenus ? (
              <nav aria-label="Administration Setting">
                <AdministrationSettingMenu onNavigate={() => setMobileNavOpen(false)} />
                <OpeningVerificationMenu onNavigate={() => setMobileNavOpen(false)} />
              </nav>
            ) : null}
            hideSectionLabels={showSetup}
            compactAfterHomes={showSetup}
            afterSections={showAuditMenus ? (
              <nav aria-label="Audit Section">
                <AuditMenus onNavigate={() => setMobileNavOpen(false)} />
              </nav>
            ) : null}
          />
        </nav>
        {showCommonMasters && (
          <nav aria-label="Common Masters" className="scrollbar-thin max-h-[35%] shrink-0 overflow-y-auto px-3 pb-1">
            <CommonMastersMenu onNavigate={() => setMobileNavOpen(false)} />
          </nav>
        )}
        {showBusinessMenus && (
          <nav aria-label="Business masters" className="scrollbar-thin max-h-[35%] shrink-0 overflow-y-auto px-3 pb-4">
            <MasterDashboardBusinessMenus onNavigate={() => setMobileNavOpen(false)} />
          </nav>
        )}
      </SheetContent>
    </Sheet>
  );
}

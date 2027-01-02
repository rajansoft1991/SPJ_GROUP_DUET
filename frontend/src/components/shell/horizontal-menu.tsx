"use client";

import Link from "next/link";
import { ChevronDown, Plus } from "lucide-react";
import { ADMIN_HOME, DASHBOARD, ENTRY_HINT, ENTRY_LABEL, MASTER_HOME, OPERATIONS_HOME, areaOfPath, menuHeading } from "@/lib/menu";
import { adminDashboardOpen, masterDashboardOpen, orderedGroups } from "@/lib/navigation";
import { cn } from "@/lib/utils";
import { usePathname } from "next/navigation";
import { DropdownMenu, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/overlay";
import { NavMenuContent } from "./nav-menu-content";
import { useCompany, useNav } from "./context";
import { useActiveItem, useIsActive } from "./nav-tree";
import { AdministrationSettingMenuBar, AuditMenusBar, CommonMastersMenuBar, MasterDashboardBusinessMenusBar, OpeningVerificationMenuBar } from "./proposed-master-menu";
import { BusinessContext } from "./menu-style";

const tab =
  "inline-flex h-9 shrink-0 items-center gap-2 rounded-md px-3 text-sm font-medium text-muted-foreground outline-none transition-colors hover:bg-hover hover:text-foreground data-[state=open]:bg-hover data-[state=open]:text-foreground [&_svg]:size-4";
const tabActive = "text-primary hover:text-primary";

/** Horizontal menu bar under the top bar: one dropdown per module, with a short description per page. */
export function HorizontalMenu() {
  const { href, perms, companyId } = useCompany();
  const { menu } = useNav();
  const pathname = usePathname();
  const area = areaOfPath(pathname.replace(`/c/${companyId}/`, ""));
  const showMasterDashboardMenus = area === "masters";
  const isActive = useIsActive();
  const current = useActiveItem(menu);
  const DashIcon = DASHBOARD.icon;
  const showMasters = !menu.some((g) => g.items.some((i) => i.path === "masters")) && masterDashboardOpen(perms);
  const showAdmin = !menu.some((g) => g.items.some((i) => i.path === "admin")) && adminDashboardOpen(perms);
  const homes = [DASHBOARD, ...(showAdmin ? [ADMIN_HOME] : []), ...(showMasters ? [MASTER_HOME] : []), OPERATIONS_HOME];
  const dashActive = homes.some((h) => isActive(h.path));

  return (
    <nav className="sticky top-14 z-20 hidden border-b bg-card/95 backdrop-blur-md lg:block" aria-label="Main navigation">
      <div className="scrollbar-none mx-auto flex h-12 max-w-[1600px] items-center gap-0.5 overflow-x-auto px-4 lg:px-6">
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger className={cn(tab, dashActive && tabActive, "relative")} data-active-group={dashActive ? "" : undefined}>
            <DashIcon />
            {DASHBOARD.title}
            <ChevronDown className="!size-3.5 opacity-60" />
            {dashActive && <ActiveBar />}
          </DropdownMenuTrigger>
          <NavMenuContent align="start" sideOffset={8} className="w-64 p-1.5">
            {homes.map((item) => {
              const ItemIcon = item.icon;
              const itemActive = isActive(item.path);
              return (
                <DropdownMenuItem key={item.path} asChild>
                  <Link href={href(item.path)} aria-current={itemActive ? "page" : undefined}>
                    <ItemIcon />
                    {item.title}
                  </Link>
                </DropdownMenuItem>
              );
            })}
          </NavMenuContent>
        </DropdownMenu>
        {area === "admin" && (
          <>
            <span className="px-2 text-[0.6875rem] font-semibold uppercase tracking-wider text-muted-foreground/80">Admin Section</span>
            <AdministrationSettingMenuBar />
            <OpeningVerificationMenuBar />
            <span className="px-2 text-[0.6875rem] font-semibold uppercase tracking-wider text-muted-foreground/80">Module Section</span>
          </>
        )}
        <BusinessContext compact className="mx-2 max-w-[18rem] shrink-0" />
        {orderedGroups(menu).map((g) => {
          const Icon = g.icon;
          const active = current?.groupKey === g.key;
          return (
            <DropdownMenu key={g.key} modal={false}>
              <DropdownMenuTrigger className={cn(tab, active && tabActive, "relative")} data-active-group={active ? "" : undefined}>
                <Icon />
                {g.title}
                <ChevronDown className="!size-3.5 opacity-60" />
                {active && <ActiveBar />}
              </DropdownMenuTrigger>
              <NavMenuContent align="start" sideOffset={8} className="w-80 p-1.5">
                {g.note && <p className="px-2.5 pb-1.5 pt-1 text-[0.75rem] leading-snug text-muted-foreground">{g.note}</p>}
                {g.items.map((item, index) => {
                  const ItemIcon = item.icon;
                  const itemActive = active && current?.itemKey === item.key;
                  const heading = menuHeading(g.items, index, g.key);
                  return (
                    <div key={item.key}>
                    {heading && <p className="px-2.5 pb-1 pt-2 text-[0.6875rem] font-medium uppercase tracking-wide text-muted-foreground">{heading}</p>}
                    <DropdownMenuItem asChild className="items-center gap-2 px-2 py-1.5">
                      <div className="group/row flex w-full items-center gap-2">
                        <Link href={href(item.path)} aria-current={itemActive ? "page" : undefined} className="flex min-w-0 flex-1 items-center gap-2.5">
                          <span
                            className={cn(
                              "flex size-7 shrink-0 items-center justify-center rounded-md border bg-card",
                              itemActive && "border-primary/30 bg-primary/10",
                            )}
                          >
                            <ItemIcon className={cn(itemActive && "!text-primary")} />
                          </span>
                          <span className={cn("truncate font-medium", itemActive && "text-primary")}>{item.title}</span>
                        </Link>
                        <span className="flex size-7 shrink-0 items-center justify-center">
                          {item.creates?.[0] && (
                            <Link
                              href={href(item.creates[0].path)}
                              aria-label={item.creates[0].title.startsWith("New ") ? item.creates[0].title : `New ${item.creates[0].title}`}
                              title={`${ENTRY_LABEL[item.creates[0].entry]}. ${ENTRY_HINT[item.creates[0].entry]}`}
                              data-testid={`entry-${item.creates[0].key}`}
                              className="inline-flex size-6 items-center justify-center rounded-md text-muted-foreground hover:bg-hover hover:text-foreground"
                            >
                              <Plus className="size-3.5" />
                            </Link>
                          )}
                        </span>
                      </div>
                    </DropdownMenuItem>
                    </div>
                  );
                })}
              </NavMenuContent>
            </DropdownMenu>
          );
        })}
        {area === "admin" && (
          <>
            <span className="px-2 text-[0.6875rem] font-semibold uppercase tracking-wider text-muted-foreground/80">Audit Section</span>
            <AuditMenusBar />
          </>
        )}
        {showMasterDashboardMenus && <CommonMastersMenuBar />}
        {showMasterDashboardMenus && <MasterDashboardBusinessMenusBar />}
      </div>
    </nav>
  );
}

function ActiveBar() {
  return <span className="absolute inset-x-3 -bottom-[0.4rem] h-0.5 rounded-full bg-primary" aria-hidden />;
}

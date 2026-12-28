"use client";

import Link from "next/link";
import { ChevronDown, List, Plus } from "lucide-react";
import { ADMIN_HOME, DASHBOARD, ENTRY_HINT, ENTRY_LABEL, MASTER_HOME, OPERATIONS_HOME, menuHeading } from "@/lib/menu";
import { adminMenu, masterMenu, orderedGroups } from "@/lib/navigation";
import { cn } from "@/lib/utils";
import { DropdownMenu, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/overlay";
import { NavMenuContent } from "./nav-menu-content";
import { useCompany, useNav } from "./context";
import { useActiveItem, useIsActive } from "./nav-tree";
import { BusinessContext } from "./menu-style";

const tab =
  "inline-flex h-9 shrink-0 items-center gap-2 rounded-md px-3 text-sm font-medium text-muted-foreground outline-none transition-colors hover:bg-hover hover:text-foreground data-[state=open]:bg-hover data-[state=open]:text-foreground [&_svg]:size-4";
const tabActive = "text-primary hover:text-primary";

/** Horizontal menu bar under the top bar: one dropdown per module, with a short description per page. */
export function HorizontalMenu() {
  const { href, perms } = useCompany();
  const { menu } = useNav();
  const isActive = useIsActive();
  const current = useActiveItem(menu);
  const DashIcon = DASHBOARD.icon;
  const showMasters = !menu.some((g) => g.items.some((i) => i.path === "masters")) && masterMenu(perms).length > 0;
  const showAdmin = !menu.some((g) => g.items.some((i) => i.path === "admin")) && adminMenu(perms).length > 0;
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
                  const heading = menuHeading(g.items, index);
                  return (
                    <div key={item.key}>
                    {heading && <p className="px-2.5 pb-1 pt-2 text-[0.6875rem] font-medium uppercase tracking-wide text-muted-foreground">{heading}</p>}
                    <DropdownMenuItem asChild className="items-start gap-2 px-2.5 py-2">
                      <div className="flex w-full items-start gap-2">
                        <Link href={href(item.path)} aria-current={itemActive ? "page" : undefined} className="flex min-w-0 flex-1 items-start gap-3">
                          <span
                            className={cn(
                              "mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-md border bg-card",
                              itemActive && "border-primary/30 bg-primary/10",
                            )}
                          >
                            <ItemIcon className={cn(itemActive && "!text-primary")} />
                          </span>
                          <span className="min-w-0">
                            <span className={cn("block font-medium", itemActive && "text-primary")}>{item.title}</span>
                            <span className="block text-[0.78125rem] leading-snug text-muted-foreground">{item.description}</span>
                          </span>
                          <List className="mt-1 size-3.5 shrink-0 opacity-70" aria-hidden />
                        </Link>
                        {item.creates?.map((c) => (
                          <Link
                            key={c.key}
                            href={href(c.path)}
                            aria-label={c.title.startsWith("New ") ? c.title : `New ${c.title}`}
                            title={`${ENTRY_LABEL[c.entry]}. ${ENTRY_HINT[c.entry]}`}
                            data-testid={`entry-${c.key}`}
                            className="mt-1 inline-flex size-7 shrink-0 items-center justify-center rounded-md hover:bg-hover"
                          >
                            <Plus className="size-3.5" />
                          </Link>
                        ))}
                      </div>
                    </DropdownMenuItem>
                    </div>
                  );
                })}
              </NavMenuContent>
            </DropdownMenu>
          );
        })}
      </div>
    </nav>
  );
}

function ActiveBar() {
  return <span className="absolute inset-x-3 -bottom-[0.4rem] h-0.5 rounded-full bg-primary" aria-hidden />;
}

"use client";

import Link from "next/link";
import { ChevronDown } from "lucide-react";
import { DASHBOARD } from "@/lib/menu";
import { cn } from "@/lib/utils";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/overlay";
import { useCompany, useNav } from "./context";
import { useIsActive } from "./nav-tree";
import { BusinessContext } from "./menu-style";

const tab =
  "inline-flex h-9 shrink-0 items-center gap-2 rounded-md px-3 text-sm font-medium text-muted-foreground outline-none transition-colors hover:bg-hover hover:text-foreground data-[state=open]:bg-hover data-[state=open]:text-foreground [&_svg]:size-4";
const tabActive = "text-primary hover:text-primary";

/** Horizontal menu bar under the top bar: one dropdown per module, with a short description per page. */
export function HorizontalMenu() {
  const { href } = useCompany();
  const { menu } = useNav();
  const isActive = useIsActive();
  const DashIcon = DASHBOARD.icon;
  const dashActive = isActive(DASHBOARD.path);

  return (
    <nav className="sticky top-14 z-20 hidden border-b bg-card/95 backdrop-blur-md lg:block" aria-label="Main navigation">
      <div className="scrollbar-none mx-auto flex h-12 max-w-[1600px] items-center gap-0.5 overflow-x-auto px-4 lg:px-6">
        <Link href={href(DASHBOARD.path)} className={cn(tab, dashActive && tabActive, "relative")} aria-current={dashActive ? "page" : undefined}>
          <DashIcon />
          {DASHBOARD.title}
          {dashActive && <ActiveBar />}
        </Link>
        <BusinessContext compact className="mx-2 max-w-[18rem] shrink-0" />
        {menu.map((g) => {
          const Icon = g.icon;
          const active = g.items.some((i) => isActive(i.path));
          return (
            <DropdownMenu key={g.key} modal={false}>
              <DropdownMenuTrigger className={cn(tab, active && tabActive, "relative")}>
                <Icon />
                {g.title}
                <ChevronDown className="!size-3.5 opacity-60" />
                {active && <ActiveBar />}
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start" sideOffset={8} className="w-80 p-1.5">
                {g.note && <p className="px-2.5 pb-1.5 pt-1 text-[0.75rem] leading-snug text-muted-foreground">{g.note}</p>}
                {g.items.map((item) => {
                  const ItemIcon = item.icon;
                  const itemActive = isActive(item.path);
                  return (
                    <DropdownMenuItem key={item.key} asChild className="items-start gap-3 px-2.5 py-2">
                      <Link href={href(item.path)} aria-current={itemActive ? "page" : undefined}>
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
                      </Link>
                    </DropdownMenuItem>
                  );
                })}
              </DropdownMenuContent>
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

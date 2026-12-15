"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { ChevronRight } from "lucide-react";
import { useEffect, useState } from "react";
import { DASHBOARD, type MenuGroup } from "@/lib/menu";
import { cn } from "@/lib/utils";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Tooltip,
} from "@/components/ui/overlay";
import { useCompany, useNav } from "./context";

const SECTION_OF: Record<string, string> = { reports: "Insights", group: "System", admin: "System" };

/**
 * Splits the menu into labelled sections. Modules menu: Modules, Insights (reports), System
 * (group business and administration). Business menu: each group carries its own section.
 */
function sections(menu: MenuGroup[]) {
  const out: { label: string; groups: MenuGroup[] }[] = [];
  for (const g of menu) {
    const label = g.section ?? SECTION_OF[g.key] ?? "Modules";
    const last = out[out.length - 1];
    if (last?.label === label) last.groups.push(g);
    else out.push({ label, groups: [g] });
  }
  return out;
}

export function useIsActive() {
  const pathname = usePathname();
  const { href } = useCompany();
  return (path: string) => {
    const target = href(path);
    return pathname === target || pathname.startsWith(`${target}/`);
  };
}

const itemBase =
  "group/item flex h-[var(--nav-item-h)] w-full items-center gap-3 rounded-md px-2.5 text-sm text-sidebar-foreground transition-colors hover:bg-hover hover:text-foreground";
const itemActive = "bg-primary/10 font-medium text-primary hover:bg-primary/12 hover:text-primary";

/** Navigation used by the vertical sidebar (expanded or collapsed) and the mobile drawer. */
export function NavTree({ collapsed = false, onNavigate }: { collapsed?: boolean; onNavigate?: () => void }) {
  const { href } = useCompany();
  const { menu } = useNav();
  const isActive = useIsActive();
  const pathname = usePathname();

  const activeGroup = menu.find((g) => g.items.some((i) => isActive(i.path)))?.key;
  const [open, setOpen] = useState<Set<string>>(() => new Set(activeGroup ? [activeGroup] : []));

  // Open the group of the page being shown after any navigation.
  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- follows route changes
    if (activeGroup) setOpen((s) => (s.has(activeGroup) ? s : new Set(s).add(activeGroup)));
  }, [activeGroup, pathname]);

  const toggle = (key: string) =>
    setOpen((s) => {
      const n = new Set(s);
      if (n.has(key)) n.delete(key);
      else n.add(key);
      return n;
    });

  const DashIcon = DASHBOARD.icon;
  const dashActive = isActive(DASHBOARD.path);

  return (
    <div className="space-y-5">
      <div className="space-y-1">
        {!collapsed && <SectionLabel>Main</SectionLabel>}
        <Tooltip content={DASHBOARD.title} disabled={!collapsed}>
          <Link
            href={href(DASHBOARD.path)}
            onClick={onNavigate}
            className={cn(itemBase, dashActive && itemActive, collapsed && "justify-center px-0")}
            aria-current={dashActive ? "page" : undefined}
          >
            <DashIcon className="size-[1.125rem] shrink-0" />
            {!collapsed && <span className="truncate">{DASHBOARD.title}</span>}
          </Link>
        </Tooltip>
      </div>

      {sections(menu).map((section) => (
        <div key={section.label} className="space-y-1">
          {collapsed ? <div className="mx-auto mb-2 h-px w-6 bg-border" /> : <SectionLabel>{section.label}</SectionLabel>}
          {section.groups.map((g) =>
            collapsed ? (
              <CollapsedGroup key={g.key} group={g} onNavigate={onNavigate} />
            ) : (
              <ExpandedGroup key={g.key} group={g} open={open.has(g.key)} onToggle={() => toggle(g.key)} onNavigate={onNavigate} />
            ),
          )}
        </div>
      ))}
    </div>
  );
}

function SectionLabel({ children }: { children: React.ReactNode }) {
  return (
    <p className="px-2.5 pb-1 text-[0.6875rem] font-semibold uppercase tracking-wider text-muted-foreground/80">{children}</p>
  );
}

function ExpandedGroup({
  group,
  open,
  onToggle,
  onNavigate,
}: {
  group: MenuGroup;
  open: boolean;
  onToggle: () => void;
  onNavigate?: () => void;
}) {
  const { href } = useCompany();
  const isActive = useIsActive();
  const hasActive = group.items.some((i) => isActive(i.path));
  const Icon = group.icon;
  return (
    <div>
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        className={cn(itemBase, hasActive && !open && "text-primary")}
      >
        <Icon className={cn("size-[1.125rem] shrink-0", hasActive && "text-primary")} />
        <span className="flex-1 truncate text-left">{group.title}</span>
        <ChevronRight className={cn("size-4 shrink-0 text-muted-foreground transition-transform duration-200", open && "rotate-90")} />
      </button>
      <div
        className={cn(
          "grid transition-[grid-template-rows] duration-200 ease-out",
          open ? "grid-rows-[1fr]" : "grid-rows-[0fr]",
        )}
      >
        <ul className="ml-[1.3rem] overflow-hidden border-l pl-2.5">
          {group.note && (
            <li className="mt-1 px-2.5 text-[0.71875rem] leading-snug text-muted-foreground" data-testid={`note-${group.key}`}>
              {group.note}
            </li>
          )}
          {group.items.map((item) => {
            const active = isActive(item.path);
            return (
              <li key={item.key} className="first:mt-1 last:mb-1">
                <Link
                  href={href(item.path)}
                  onClick={onNavigate}
                  tabIndex={open ? undefined : -1}
                  aria-current={active ? "page" : undefined}
                  className={cn(
                    "relative flex h-[calc(var(--nav-item-h)-0.25rem)] items-center rounded-md px-2.5 text-[0.84375rem] text-muted-foreground transition-colors hover:bg-hover hover:text-foreground",
                    active && "bg-primary/8 font-medium text-primary hover:text-primary",
                  )}
                >
                  {active && <span className="absolute -left-[0.72rem] top-1/2 h-4 w-0.5 -translate-y-1/2 rounded-full bg-primary" />}
                  <span className="truncate">{item.title}</span>
                </Link>
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}

/** Collapsed sidebar: an icon that opens the group's pages as a flyout menu. */
function CollapsedGroup({ group, onNavigate }: { group: MenuGroup; onNavigate?: () => void }) {
  const { href } = useCompany();
  const isActive = useIsActive();
  const hasActive = group.items.some((i) => isActive(i.path));
  const Icon = group.icon;
  return (
    <DropdownMenu modal={false}>
      <Tooltip content={group.title}>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={group.title}
            className={cn(itemBase, "justify-center px-0 data-[state=open]:bg-hover", hasActive && itemActive)}
          >
            <Icon className="size-[1.125rem]" />
          </button>
        </DropdownMenuTrigger>
      </Tooltip>
      <DropdownMenuContent side="right" align="start" sideOffset={14} className="w-60">
        <DropdownMenuLabel className="flex items-center gap-2 text-foreground">
          <Icon className="size-4 text-muted-foreground" />
          {group.title}
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        {group.items.map((item) => {
          const ItemIcon = item.icon;
          const active = isActive(item.path);
          return (
            <DropdownMenuItem key={item.key} asChild className={cn(active && "bg-primary/10 text-primary [&_svg]:text-primary")}>
              <Link href={href(item.path)} onClick={onNavigate}>
                <ItemIcon />
                {item.title}
              </Link>
            </DropdownMenuItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

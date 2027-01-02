"use client";

import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import { ChevronRight, Plus } from "lucide-react";
import { useEffect, useId, useMemo, useState, type ReactNode } from "react";
import { ADMIN_HOME, DASHBOARD, ENTRY_HINT, ENTRY_LABEL, MASTER_HOME, OPERATIONS_HOME, menuHeading, type MenuGroup, type MenuItem } from "@/lib/menu";
import { adminDashboardOpen, masterDashboardOpen, navSections, resolveActive } from "@/lib/navigation";
import { cn } from "@/lib/utils";
import {
  DropdownMenu,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Tooltip,
} from "@/components/ui/overlay";
import { useCompany, useNav } from "./context";
import { NavMenuContent } from "./nav-menu-content";

/** Whether a fixed page (the dashboard) is the one shown. Menu items use useActiveItem instead. */
export function useIsActive() {
  const pathname = usePathname();
  const { href } = useCompany();
  return (path: string) => {
    const target = href(path);
    return pathname === target || pathname.startsWith(`${target}/`);
  };
}

/**
 * The one current item of the menu being shown, and its group: the same shared resolver for the
 * sidebar, the collapsed flyout, the horizontal bar and the mobile drawer, so at most one item is
 * marked current and its group is the active one.
 */
export function useActiveItem(menu: MenuGroup[]) {
  const pathname = usePathname();
  const search = useSearchParams();
  const { href } = useCompany();
  const base = href("");
  const query = search?.toString() ?? "";
  return useMemo(() => {
    const path = pathname.startsWith(base) ? pathname.slice(base.length) : "";
    return resolveActive(menu, path, query);
  }, [menu, pathname, base, query]);
}

/**
 * Where a new entry is made, for a create shortcut: a short visible label, and the full sentence as
 * the link's accessible description (the link's name stays the entry's title).
 */
export function EntryTag({ item, id, className }: { item: MenuItem; id: string; className?: string }) {
  if (!item.entry) return null;
  return (
    <>
      <span aria-hidden className={cn("block truncate text-[0.6875rem] leading-tight text-muted-foreground", className)} data-testid={`entry-${item.key}`} title={ENTRY_HINT[item.entry]}>
        {ENTRY_LABEL[item.entry]}
      </span>
      <span id={id} hidden>
        {ENTRY_LABEL[item.entry]}. {ENTRY_HINT[item.entry]}
      </span>
    </>
  );
}

function CreateIcons({ item, href, onNavigate }: { item: MenuItem; href: (path: string) => string; onNavigate?: () => void }) {
  const c = item.creates?.[0];
  return (
    <span className="flex size-7 shrink-0 items-center justify-center">
      {c && (
        <Link
          href={href(c.path)}
          onClick={onNavigate}
          aria-label={c.title.startsWith("New ") ? c.title : `New ${c.title}`}
          title={`${ENTRY_LABEL[c.entry]}. ${ENTRY_HINT[c.entry]}`}
          data-testid={`entry-${c.key}`}
          className="inline-flex size-6 items-center justify-center rounded-md text-muted-foreground/80 hover:bg-background hover:text-foreground"
        >
          <Plus className="size-3.5" />
        </Link>
      )}
    </span>
  );
}

function MenuRow({
  item,
  active,
  href,
  open,
  onNavigate,
}: {
  item: MenuItem;
  active: boolean;
  href: (path: string) => string;
  open: boolean;
  onNavigate?: () => void;
}) {
  return (
    <div
      className={cn(
        "group/row relative flex h-[calc(var(--nav-item-h)-0.25rem)] items-center rounded-md pr-0.5 text-[0.84375rem] text-muted-foreground hover:bg-hover hover:text-foreground",
        active && "bg-primary/8 font-medium text-primary hover:text-primary",
      )}
    >
      {active && <span className="absolute -left-[0.72rem] top-1/2 h-4 w-0.5 -translate-y-1/2 rounded-full bg-primary" />}
      <Link
        href={href(item.path)}
        onClick={onNavigate}
        tabIndex={open ? undefined : -1}
        aria-current={active ? "page" : undefined}
        className="flex min-w-0 flex-1 items-center px-2.5"
      >
        <span className="truncate">{item.title}</span>
      </Link>
      <CreateIcons item={item} href={href} onNavigate={onNavigate} />
    </div>
  );
}

const itemBase =
  "group/item flex h-[var(--nav-item-h)] w-full items-center gap-3 rounded-md px-2.5 text-sm text-sidebar-foreground transition-colors hover:bg-hover hover:text-foreground";
const itemActive = "bg-primary/10 font-medium text-primary hover:bg-primary/12 hover:text-primary";

/** Navigation used by the vertical sidebar (expanded or collapsed) and the mobile drawer. */
export function NavTree({ collapsed = false, onNavigate, afterHomes, afterSections, sectionLabels, hideSectionLabels = false, compactAfterHomes = false }: { collapsed?: boolean; onNavigate?: () => void; afterHomes?: ReactNode; afterSections?: ReactNode; sectionLabels?: Partial<Record<string, string>>; hideSectionLabels?: boolean; compactAfterHomes?: boolean }) {
  const { href, perms } = useCompany();
  const { menu } = useNav();
  const isActive = useIsActive();
  const pathname = usePathname();
  const active = useActiveItem(menu);
  const activeGroup = active?.groupKey;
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

  const masterInMenu = menu.some((g) => g.items.some((i) => i.path === "masters"));
  const showMasters = !masterInMenu && masterDashboardOpen(perms);
  const adminInMenu = menu.some((g) => g.items.some((i) => i.path === "admin"));
  const showAdmin = !adminInMenu && adminDashboardOpen(perms);
  const homes = [
    DASHBOARD,
    ...(showAdmin ? [ADMIN_HOME] : []),
    ...(showMasters ? [MASTER_HOME] : []),
    OPERATIONS_HOME,
  ];
  const homeActive = homes.find((h) => isActive(h.path))?.path ?? null;
  const [dashOpen, setDashOpen] = useState(true);

  return (
    <div className="space-y-5">
      <div className="space-y-1">
        {!collapsed && <SectionLabel>Main</SectionLabel>}
        {collapsed ? (
          <CollapsedHomes homes={homes} current={homeActive} onNavigate={onNavigate} />
        ) : (
          <ExpandedHomes homes={homes} current={homeActive} open={dashOpen} onToggle={() => setDashOpen((v) => !v)} onNavigate={onNavigate} />
        )}
      </div>

      <div className={compactAfterHomes ? "space-y-1" : "space-y-5"}>
        {afterHomes}

        {navSections(menu).map((section) => (
          <div key={section.id} className="space-y-1" data-section={section.id}>
            {hideSectionLabels ? null : collapsed ? <div className="mx-auto mb-2 h-px w-6 bg-border" /> : <SectionLabel>{sectionLabels?.[section.id] ?? section.label}</SectionLabel>}
            {section.groups.map((g) =>
              collapsed ? (
                <CollapsedGroup key={g.key} group={g} current={active?.groupKey === g.key ? active.itemKey : null} onNavigate={onNavigate} />
              ) : (
                <ExpandedGroup
                  key={g.key}
                  group={g}
                  current={active?.groupKey === g.key ? active.itemKey : null}
                  open={open.has(g.key)}
                  onToggle={() => toggle(g.key)}
                  onNavigate={onNavigate}
                />
              ),
            )}
          </div>
        ))}

        {afterSections}
      </div>
    </div>
  );
}

export function SectionLabel({ children }: { children: React.ReactNode }) {
  return (
    <p className="px-2.5 pb-1 text-[0.6875rem] font-semibold uppercase tracking-wider text-muted-foreground/80">{children}</p>
  );
}

type HomeLink = { title: string; path: string; icon: typeof DASHBOARD.icon };

function ExpandedHomes({
  homes,
  current,
  open,
  onToggle,
  onNavigate,
}: {
  homes: HomeLink[];
  current: string | null;
  open: boolean;
  onToggle: () => void;
  onNavigate?: () => void;
}) {
  const { href } = useCompany();
  const Icon = DASHBOARD.icon;
  const hasActive = current !== null;
  return (
    <div>
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        data-active-group={hasActive ? "" : undefined}
        className={cn(itemBase, hasActive && !open && "text-primary")}
      >
        <Icon className={cn("size-[1.125rem] shrink-0", hasActive && "text-primary")} />
        <span className="flex-1 truncate text-left">{DASHBOARD.title}</span>
        <ChevronRight className={cn("size-4 shrink-0 text-muted-foreground transition-transform duration-200", open && "rotate-90")} />
      </button>
      <div className={cn("grid transition-[grid-template-rows] duration-200 ease-out", open ? "grid-rows-[1fr]" : "grid-rows-[0fr]")}>
        <ul className="ml-[1.3rem] overflow-hidden border-l pl-2.5">
          {homes.map((item) => {
            const active = item.path === current;
            return (
              <li key={item.path} className="first:mt-1 last:mb-1">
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

function CollapsedHomes({ homes, current, onNavigate }: { homes: HomeLink[]; current: string | null; onNavigate?: () => void }) {
  const { href } = useCompany();
  const Icon = DASHBOARD.icon;
  const hasActive = current !== null;
  return (
    <DropdownMenu modal={false}>
      <Tooltip content={DASHBOARD.title}>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={DASHBOARD.title}
            data-active-group={hasActive ? "" : undefined}
            className={cn(itemBase, "justify-center px-0 data-[state=open]:bg-hover", hasActive && itemActive)}
          >
            <Icon className="size-[1.125rem]" />
          </button>
        </DropdownMenuTrigger>
      </Tooltip>
      <NavMenuContent side="right" align="start" sideOffset={14} className="w-60">
        <DropdownMenuLabel className="flex items-center gap-2 text-foreground">
          <Icon className="size-4 text-muted-foreground" />
          {DASHBOARD.title}
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        {homes.map((item) => {
          const ItemIcon = item.icon;
          const active = item.path === current;
          return (
            <DropdownMenuItem key={item.path} asChild className={cn(active && "bg-primary/10 text-primary [&_svg]:text-primary")}>
              <Link href={href(item.path)} onClick={onNavigate} aria-current={active ? "page" : undefined}>
                <ItemIcon />
                <span className="truncate">{item.title}</span>
              </Link>
            </DropdownMenuItem>
          );
        })}
      </NavMenuContent>
    </DropdownMenu>
  );
}

function ExpandedGroup({
  group,
  current,
  open,
  onToggle,
  onNavigate,
}: {
  group: MenuGroup;
  /** Key of the current item when it is in this group. */
  current: string | null;
  open: boolean;
  onToggle: () => void;
  onNavigate?: () => void;
}) {
  const { href } = useCompany();
  const uid = useId();
  const hasActive = current !== null;
  const Icon = group.icon;
  return (
    <div>
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        data-active-group={hasActive ? "" : undefined}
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
          {group.items.map((item, index) => {
            const active = item.key === current;
            const heading = menuHeading(group.items, index, group.key);
            return (
              <li key={item.key} className="first:mt-1 last:mb-1">
                {heading && <div className="px-2.5 pb-0.5 pt-2 text-[0.6875rem] font-medium uppercase tracking-wide text-muted-foreground">{heading}</div>}
                <MenuRow item={item} active={active} href={href} open={open} onNavigate={onNavigate} />
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}

/** Collapsed sidebar: an icon that opens the group's pages as a flyout menu. */
function CollapsedGroup({ group, current, onNavigate }: { group: MenuGroup; current: string | null; onNavigate?: () => void }) {
  const { href } = useCompany();
  const uid = useId();
  const hasActive = current !== null;
  const Icon = group.icon;
  return (
    <DropdownMenu modal={false}>
      <Tooltip content={group.title}>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={group.title}
            data-active-group={hasActive ? "" : undefined}
            className={cn(itemBase, "justify-center px-0 data-[state=open]:bg-hover", hasActive && itemActive)}
          >
            <Icon className="size-[1.125rem]" />
          </button>
        </DropdownMenuTrigger>
      </Tooltip>
      <NavMenuContent side="right" align="start" sideOffset={14} className="w-64">
        <DropdownMenuLabel className="flex items-center gap-2 text-foreground">
          <Icon className="size-4 text-muted-foreground" />
          {group.title}
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        {group.items.map((item, index) => {
          const ItemIcon = item.icon;
          const active = item.key === current;
          const heading = menuHeading(group.items, index, group.key);
          return (
            <div key={item.key}>
            {heading && <DropdownMenuLabel className="text-muted-foreground">{heading}</DropdownMenuLabel>}
            <DropdownMenuItem asChild className={cn("gap-1", active && "bg-primary/10 text-primary [&_svg]:text-primary")}>
              <div className="group/row flex w-full items-center gap-1">
                <Link
                  href={href(item.path)}
                  onClick={onNavigate}
                  aria-current={active ? "page" : undefined}
                  className="flex min-w-0 flex-1 items-center gap-2"
                >
                  <ItemIcon />
                  <span className="truncate">{item.title}</span>
                </Link>
                <CreateIcons item={item} href={href} onNavigate={onNavigate} />
              </div>
            </DropdownMenuItem>
            </div>
          );
        })}
      </NavMenuContent>
    </DropdownMenu>
  );
}

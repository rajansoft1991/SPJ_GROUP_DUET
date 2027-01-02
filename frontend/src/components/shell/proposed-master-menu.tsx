"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  Building2,
  ChevronRight,
  ClipboardCheck,
  Database,
  Droplets,
  FolderTree,
  Landmark,
  Scale,
  Trash2,
  Truck,
  Warehouse,
  type LucideIcon,
} from "lucide-react";
import { useState, type KeyboardEvent } from "react";
import { DESTINATIONS, mayOpen } from "@/lib/menu";
import { ADMINISTRATION_SETTING, COMMON_MASTERS, MASTER_DASHBOARD_BUSINESS_MENUS, SETUP_MENUS, businessGroupVisible, visibleBusinessMenus, type ProposedMenuNode } from "@/lib/proposed-master-menu";
import { cn } from "@/lib/utils";
import { DropdownMenu, DropdownMenuTrigger, Tooltip } from "@/components/ui/overlay";
import { NavMenuContent } from "./nav-menu-content";
import { useCompany } from "./context";

const GROUP_ICON: Record<string, LucideIcon> = {
  Setup: FolderTree,
  "Administration Setting": Building2,
  "Common Masters": Database,
  "Shared Master": Truck,
  "Petroleum Masters": Droplets,
  "Distribution Masters": Landmark,
  "H&T Masters": Scale,
  "Warehousing Masters": Warehouse,
  "Opening & Verification": ClipboardCheck,
  "Master Audit": ClipboardCheck,
  "Pending Approval": ClipboardCheck,
  "Recycle Bin": Trash2,
};

const itemBase =
  "group/item flex min-h-[var(--nav-item-h)] w-full items-center gap-2 rounded-md px-2.5 py-1 text-sm text-sidebar-foreground transition-colors hover:bg-hover hover:text-foreground";

const BY_KEY = new Map(DESTINATIONS.map((x) => [x.key, x]));

function nodeActive(node: ProposedMenuNode, pathname: string, companyId: string): boolean {
  if (node.path) {
    const href = `/c/${companyId}/${node.path}`;
    return pathname === href || pathname.startsWith(`${href}/`);
  }
  return (node.children ?? []).some((child) => nodeActive(child, pathname, companyId));
}

function canShow(node: ProposedMenuNode, perms: ReturnType<typeof useCompany>["perms"], company: ReturnType<typeof useCompany>["company"], displayOnly = true): boolean {
  if (node.key && !businessGroupVisible(node.key, company, perms)) return false;
  if (node.path && node.key) {
    const dest = BY_KEY.get(node.key);
    return !!dest && mayOpen(perms, dest.module, dest);
  }
  if (node.children?.length) return node.children.some((child) => canShow(child, perms, company, displayOnly));
  return displayOnly;
}

function menuNode(title: string) {
  return SETUP_MENUS.find((node) => node.title === title)!;
}

function SetupMenuItem({ title, collapsed = false, onNavigate }: { title: string; collapsed?: boolean; onNavigate?: () => void }) {
  const node = menuNode(title);
  if (node.path && node.key) return <DirectMenuLink node={node} collapsed={collapsed} onNavigate={onNavigate} />;
  return <ReviewMenu node={node} collapsed={collapsed} icon={GROUP_ICON[node.title] ?? FolderTree} onNavigate={onNavigate} />;
}

function SetupMenuBarItem({ title }: { title: string }) {
  const node = menuNode(title);
  if (node.path && node.key) return <DirectMenuBarLink node={node} />;
  return <ReviewMenuBar node={node} icon={GROUP_ICON[node.title] ?? FolderTree} />;
}

/** Opening & Verification, directly below Administration Setting. */
export function OpeningVerificationMenu({ collapsed = false, onNavigate }: { collapsed?: boolean; onNavigate?: () => void }) {
  return <SetupMenuItem title="Opening & Verification" collapsed={collapsed} onNavigate={onNavigate} />;
}

export function OpeningVerificationMenuBar() {
  return <SetupMenuBarItem title="Opening & Verification" />;
}

/** Master Audit and Pending Approval, under the Audit heading. */
export function AuditMenus({ collapsed = false, onNavigate }: { collapsed?: boolean; onNavigate?: () => void }) {
  return (
    <div className={cn("space-y-1", collapsed && "flex flex-col items-center")}>
      <SetupMenuItem title="Master Audit" collapsed={collapsed} onNavigate={onNavigate} />
      <SetupMenuItem title="Pending Approval" collapsed={collapsed} onNavigate={onNavigate} />
      <SetupMenuItem title="Recycle Bin" collapsed={collapsed} onNavigate={onNavigate} />
    </div>
  );
}

export function AuditMenusBar() {
  return (
    <>
      <SetupMenuBarItem title="Master Audit" />
      <SetupMenuBarItem title="Pending Approval" />
      <SetupMenuBarItem title="Recycle Bin" />
    </>
  );
}

function DirectMenuLink({ node, collapsed, onNavigate }: { node: ProposedMenuNode; collapsed: boolean; onNavigate?: () => void }) {
  const { href, perms, companyId } = useCompany();
  const pathname = usePathname();
  if (!node.path || !node.key) return null;
  const dest = BY_KEY.get(node.key);
  if (!dest || !mayOpen(perms, dest.module, dest)) return null;
  const active = pathname === `/c/${companyId}/${node.path}` || pathname.startsWith(`/c/${companyId}/${node.path}/`);
  const Icon = GROUP_ICON[node.title] ?? FolderTree;
  if (collapsed) {
    return (
      <Tooltip content={node.title}>
        <Link href={href(node.path)} onClick={onNavigate} aria-label={node.title} aria-current={active ? "page" : undefined} className={cn(itemBase, "justify-center px-0", active && "bg-hover")}>
          <Icon className="size-[1.125rem]" />
        </Link>
      </Tooltip>
    );
  }
  return (
    <Link
      href={href(node.path)}
      onClick={onNavigate}
      aria-current={active ? "page" : undefined}
      className={cn(itemBase, active && "bg-hover font-medium text-foreground")}
    >
      <Icon className="size-[1.125rem] shrink-0" />
      <span className="flex-1 whitespace-normal break-words text-left leading-snug">{node.title}</span>
    </Link>
  );
}

function DirectMenuBarLink({ node }: { node: ProposedMenuNode }) {
  const { href, perms, companyId } = useCompany();
  const pathname = usePathname();
  if (!node.path || !node.key) return null;
  const dest = BY_KEY.get(node.key);
  if (!dest || !mayOpen(perms, dest.module, dest)) return null;
  const active = pathname === `/c/${companyId}/${node.path}` || pathname.startsWith(`/c/${companyId}/${node.path}/`);
  const Icon = GROUP_ICON[node.title] ?? FolderTree;
  return (
    <Link
      href={href(node.path)}
      aria-current={active ? "page" : undefined}
      className={cn(
        "inline-flex h-9 shrink-0 items-center gap-2 rounded-md px-3 text-sm font-medium text-muted-foreground outline-none transition-colors hover:bg-hover hover:text-foreground [&_svg]:size-4",
        active && "text-primary hover:text-primary",
      )}
    >
      <Icon />
      {node.title}
    </Link>
  );
}

/** Main-menu Administration Setting, moved out of Proposed Master Menu. */
export function AdministrationSettingMenu({ collapsed = false, onNavigate }: { collapsed?: boolean; onNavigate?: () => void }) {
  return <ReviewMenu node={ADMINISTRATION_SETTING} collapsed={collapsed} icon={Building2} onNavigate={onNavigate} />;
}

export function AdministrationSettingMenuBar() {
  return <ReviewMenuBar node={ADMINISTRATION_SETTING} icon={Building2} />;
}

function BusinessMasterMenus({ menus, collapsed = false, onNavigate }: { menus: ProposedMenuNode[]; collapsed?: boolean; onNavigate?: () => void }) {
  const { perms, company } = useCompany();
  const shown = visibleBusinessMenus(menus, company, perms);
  return (
    <div className={cn("space-y-1", collapsed && "flex flex-col items-center")}>
      {shown.map((node) => (
        <ReviewMenu key={node.title} node={node} collapsed={collapsed} icon={GROUP_ICON[node.title] ?? FolderTree} onNavigate={onNavigate} />
      ))}
    </div>
  );
}

function BusinessMasterMenusBar({ menus }: { menus: ProposedMenuNode[] }) {
  const { perms, company } = useCompany();
  return (
    <>
      {visibleBusinessMenus(menus, company, perms).map((node) => (
        <ReviewMenuBar key={node.title} node={node} icon={GROUP_ICON[node.title] ?? FolderTree} />
      ))}
    </>
  );
}

/** Common Masters on Master Dashboard. */
export function CommonMastersMenu({ collapsed = false, onNavigate }: { collapsed?: boolean; onNavigate?: () => void }) {
  return <ReviewMenu node={COMMON_MASTERS} collapsed={collapsed} icon={Database} onNavigate={onNavigate} />;
}

export function CommonMastersMenuBar() {
  return <ReviewMenuBar node={COMMON_MASTERS} icon={Database} />;
}

/** Shared Logistics, Petroleum, Distribution, H&T and Warehousing Masters on Master Dashboard. */
export function MasterDashboardBusinessMenus({ collapsed = false, onNavigate }: { collapsed?: boolean; onNavigate?: () => void }) {
  return <BusinessMasterMenus menus={MASTER_DASHBOARD_BUSINESS_MENUS} collapsed={collapsed} onNavigate={onNavigate} />;
}

export function MasterDashboardBusinessMenusBar() {
  return <BusinessMasterMenusBar menus={MASTER_DASHBOARD_BUSINESS_MENUS} />;
}

function ReviewMenu({ node, collapsed, icon: Icon, onNavigate }: { node: ProposedMenuNode; collapsed: boolean; icon: LucideIcon; onNavigate?: () => void }) {
  const [open, setOpen] = useState(false);
  const { companyId } = useCompany();
  const pathname = usePathname();
  const active = nodeActive(node, pathname, companyId);
  const close = () => {
    setOpen(false);
    onNavigate?.();
  };
  if (collapsed) {
    return (
      <DropdownMenu modal={false} open={open} onOpenChange={setOpen}>
        <Tooltip content={node.title}>
          <DropdownMenuTrigger asChild>
            <button type="button" aria-label={node.title} aria-current={active ? "page" : undefined} className={cn(itemBase, "justify-center px-0 data-[state=open]:bg-hover", active && "bg-hover text-foreground")}>
              <Icon className="size-[1.125rem]" />
            </button>
          </DropdownMenuTrigger>
        </Tooltip>
        <NavMenuContent side="right" align="start" sideOffset={14} className="max-h-[min(36rem,calc(100vh-4rem))] w-80 overflow-y-auto p-2">
          <ProposedTree node={node} depth={0} startOpen onNavigate={close} />
        </NavMenuContent>
      </DropdownMenu>
    );
  }
  return (
    <div className="space-y-1">
      <ProposedTree node={node} depth={0} onNavigate={onNavigate} />
    </div>
  );
}

function ReviewMenuBar({ node, icon: Icon }: { node: ProposedMenuNode; icon: LucideIcon }) {
  const [open, setOpen] = useState(false);
  return (
    <DropdownMenu modal={false} open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger className="inline-flex h-9 shrink-0 items-center gap-2 rounded-md px-3 text-sm font-medium text-muted-foreground outline-none transition-colors hover:bg-hover hover:text-foreground data-[state=open]:bg-hover data-[state=open]:text-foreground [&_svg]:size-4">
        <Icon />
        {node.title}
        <ChevronRight className="!size-3.5 rotate-90 opacity-60" />
      </DropdownMenuTrigger>
      <NavMenuContent align="start" sideOffset={8} className="max-h-[min(36rem,calc(100vh-6rem))] w-96 overflow-y-auto p-2">
        <ProposedTree node={node} depth={0} startOpen onNavigate={() => setOpen(false)} />
      </NavMenuContent>
    </DropdownMenu>
  );
}

function ProposedTree({
  node,
  depth,
  startOpen = false,
  expanded,
  onExpandedChange,
  onNavigate,
}: {
  node: ProposedMenuNode;
  depth: number;
  startOpen?: boolean;
  expanded?: boolean;
  onExpandedChange?: (open: boolean) => void;
  onNavigate?: () => void;
}) {
  const { companyId: activeCompanyId } = useCompany();
  const activePath = usePathname();
  const [localOpen, setLocalOpen] = useState(startOpen || nodeActive(node, activePath, activeCompanyId));
  const [openChild, setOpenChild] = useState<string | null>(null);
  const open = (expanded ?? localOpen) || nodeActive(node, activePath, activeCompanyId);
  const [seenOpen, setSeenOpen] = useState(open);
  if (open !== seenOpen) {
    setSeenOpen(open);
    if (!open) setOpenChild(null);
  }
  const setOpen = (next: boolean) => {
    if (onExpandedChange) onExpandedChange(next);
    else setLocalOpen(next);
    if (!next) setOpenChild(null);
  };
  const moveTreeFocus = (event: KeyboardEvent<HTMLDivElement>) => {
    if (depth !== 0) return;
    if (!["ArrowDown", "ArrowUp", "ArrowRight", "ArrowLeft", "Home", "End"].includes(event.key)) return;
    const items = [...event.currentTarget.querySelectorAll<HTMLElement>("button, a[href]")];
    const index = items.indexOf(document.activeElement as HTMLElement);
    if (index < 0) return;
    event.preventDefault();
    event.stopPropagation();
    const focusAt = (next: number) => items[Math.max(0, Math.min(items.length - 1, next))]?.focus();
    if (event.key === "ArrowDown") focusAt(index + 1);
    if (event.key === "ArrowUp") focusAt(index - 1);
    if (event.key === "Home") focusAt(0);
    if (event.key === "End") focusAt(items.length - 1);
    const current = items[index];
    if (event.key === "ArrowRight") {
      if (current.getAttribute("aria-expanded") === "false") current.click();
      else focusAt(index + 1);
    }
    if (event.key === "ArrowLeft") {
      if (current.getAttribute("aria-expanded") === "true") current.click();
      else {
        for (let i = index - 1; i >= 0; i--) {
          if (items[i].hasAttribute("aria-expanded")) {
            items[i].focus();
            break;
          }
        }
      }
    }
  };
  const Icon = GROUP_ICON[node.title];
  const { href, perms, company, companyId } = useCompany();
  const pathname = usePathname();
  if (node.key && !businessGroupVisible(node.key, company, perms)) return null;
  const preview = perms.groupAdmin || perms.superAdmin;
  const businessTree = node.key === "shared" || node.key === "petroleum" || node.key === "distribution" || node.key === "ht" || node.key === "warehousing" || !!node.key?.startsWith("petroleum.");
  const children = (node.children ?? []).filter((child) => canShow(child, perms, company, preview || businessTree));
  if ((node.children?.length ?? 0) > 0 && children.length === 0) return null;

  if (children.length === 0) {
    if (node.path && node.key) {
      const dest = BY_KEY.get(node.key);
      if (!dest || !mayOpen(perms, dest.module, dest)) return null;
      const active = pathname === `/c/${companyId}/${node.path}` || pathname.startsWith(`/c/${companyId}/${node.path}/`);
      return (
        <Link
          href={href(node.path)}
          onClick={onNavigate}
          aria-current={active ? "page" : undefined}
          className={cn(
            "flex min-h-[calc(var(--nav-item-h)-0.25rem)] items-center rounded-md px-2 py-1 text-[0.84375rem] text-sidebar-foreground hover:bg-hover hover:text-foreground",
            active && "bg-hover font-medium text-foreground",
          )}
          style={{ paddingLeft: `${0.5 + depth * 0.2}rem` }}
        >
          <span className="whitespace-normal break-words leading-snug">{node.title}</span>
        </Link>
      );
    }
    return (
      <div
        className="flex min-h-[calc(var(--nav-item-h)-0.25rem)] items-center rounded-md px-2 py-1 text-[0.84375rem] text-muted-foreground"
        style={{ paddingLeft: `${0.5 + depth * 0.2}rem` }}
      >
        <span className="whitespace-normal break-words leading-snug">{node.title}</span>
      </div>
    );
  }

  return (
    <div onKeyDown={moveTreeFocus}>
      <button
        type="button"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        aria-current={nodeActive(node, pathname, companyId) ? "true" : undefined}
        className={cn(itemBase, depth > 0 && "text-[0.84375rem]", nodeActive(node, pathname, companyId) && "bg-hover font-medium text-foreground")}
        style={{ paddingLeft: `${0.5 + depth * 0.2}rem` }}
      >
        {Icon ? <Icon className="size-[1.125rem] shrink-0" /> : <span className="size-1.5 shrink-0 rounded-full bg-muted-foreground/50" />}
        <span className="flex-1 whitespace-normal break-words text-left leading-snug">{node.title}</span>
        <ChevronRight className={cn("size-4 shrink-0 text-muted-foreground transition-transform duration-200", open && "rotate-90")} />
      </button>
      {open && (
        <div className="ml-2 border-l pl-1">
          {children.map((child) => (
            <ProposedTree
              key={child.title}
              node={child}
              depth={depth + 1}
              expanded={openChild === child.title}
              onExpandedChange={(next) => setOpenChild(next ? child.title : null)}
              onNavigate={onNavigate}
            />
          ))}
        </div>
      )}
    </div>
  );
}

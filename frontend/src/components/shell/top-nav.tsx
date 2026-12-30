"use client";

import Link from "next/link";
import { Menu, PanelLeftClose, PanelLeftOpen, Search } from "lucide-react";
import { usePreferences } from "@/lib/preferences";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Kbd, Separator } from "@/components/ui/display";
import { Tooltip } from "@/components/ui/overlay";
import { usePathname } from "next/navigation";
import { hidesCompanyYearSwitch } from "@/lib/menu";
import { useCompany, useShell } from "./context";
import { ContextSelector } from "./context-selector";
import { YearPicker } from "./year-picker";
import { Logo } from "./logo";
import { CustomizerButton, NotificationsMenu, ThemeMenu, UserMenu } from "./menus";
import { MenuStyleSwitch } from "./menu-style";

export function TopNav() {
  const { prefs, update } = usePreferences();
  const { setMobileNavOpen, setPaletteOpen } = useShell();
  const { href, companyId } = useCompany();
  const pathname = usePathname();
  const hideCompanyYear = hidesCompanyYearSwitch(pathname.replace(`/c/${companyId}/`, ""));
  const vertical = prefs.layout === "vertical";
  const collapsed = prefs.sidebarCollapsed;

  return (
    <header className="sticky top-0 z-30 border-b bg-topbar backdrop-blur-md">
      <div className={cn("flex h-14 items-center gap-1.5 px-3 sm:px-4", !vertical && "mx-auto max-w-[1600px] lg:px-6")}>
        <Button variant="ghost" size="icon-sm" className="lg:hidden" onClick={() => setMobileNavOpen(true)} aria-label="Open menu">
          <Menu />
        </Button>

        {vertical ? (
          <Tooltip content={collapsed ? "Expand sidebar" : "Collapse sidebar"} side="bottom">
            <Button
              variant="ghost"
              size="icon-sm"
              className="hidden lg:inline-flex"
              onClick={() => update({ sidebarCollapsed: !collapsed })}
              aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
            >
              {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
            </Button>
          </Tooltip>
        ) : (
          <Link href={href("dashboard")} className="mr-2 hidden rounded-md lg:flex" aria-label="SPJ GROUP ERP home">
            <Logo />
          </Link>
        )}

        <Separator vertical className="mx-1.5 hidden !h-6 lg:block" />
        {!hideCompanyYear && (
          <>
            <ContextSelector />
            <YearPicker />
          </>
        )}

        <div className="flex-1" />

        {/* Phones have it at the top of the menu drawer. */}
        <MenuStyleSwitch className="mr-1.5 hidden md:flex" />

        <button
          type="button"
          onClick={() => setPaletteOpen(true)}
          className="hidden h-9 w-56 items-center gap-2 rounded-lg border bg-muted/50 px-3 text-sm text-muted-foreground transition-colors hover:bg-hover hover:text-foreground md:flex xl:w-72"
        >
          <Search className="size-4" />
          <span className="flex-1 text-left">Search…</span>
          <Kbd>Ctrl K</Kbd>
        </button>
        <Button variant="ghost" size="icon-sm" className="md:hidden" onClick={() => setPaletteOpen(true)} aria-label="Search">
          <Search />
        </Button>

        <div className="ml-1 flex items-center gap-0.5">
          {/* On phones these two live in the user menu (Appearance), leaving room for the company name. */}
          <div className="hidden sm:contents">
            <ThemeMenu />
          </div>
          <NotificationsMenu />
          <div className="hidden sm:contents">
            <CustomizerButton />
          </div>
          <UserMenu />
        </div>
      </div>
    </header>
  );
}

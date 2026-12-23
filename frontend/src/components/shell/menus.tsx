"use client";

import Link from "next/link";
import { Bell, Building2, Inbox, KeyRound, LogOut, Monitor, Moon, Palette, Sun, UserRound } from "lucide-react";
import { usePreferences, type ThemeMode } from "@/lib/preferences";
import { confirmLeave } from "@/lib/unsaved";
import { useSignOut } from "@/lib/session";
import { Avatar, Badge } from "@/components/ui/display";
import {
  DropdownMenu,
  DropdownMenuCheckItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Tooltip,
} from "@/components/ui/overlay";
import { Button } from "@/components/ui/button";
import { useCompany, useShell } from "./context";

const THEMES: { value: ThemeMode; label: string; icon: typeof Sun }[] = [
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
  { value: "system", label: "System", icon: Monitor },
];

export function ThemeMenu({ align = "end" }: { align?: "start" | "end" }) {
  const { prefs, update, resolvedTheme } = usePreferences();
  return (
    <DropdownMenu modal={false}>
      <Tooltip content="Theme" side="bottom">
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label="Change theme">
            {resolvedTheme === "dark" ? <Moon /> : <Sun />}
          </Button>
        </DropdownMenuTrigger>
      </Tooltip>
      <DropdownMenuContent align={align} className="w-40">
        {THEMES.map((t) => (
          <DropdownMenuCheckItem key={t.value} checked={prefs.theme === t.value} onSelect={() => update({ theme: t.value })}>
            <t.icon />
            {t.label}
          </DropdownMenuCheckItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function NotificationsMenu() {
  return (
    <Popover>
      <Tooltip content="Notifications" side="bottom">
        <PopoverTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label="Notifications">
            <Bell />
          </Button>
        </PopoverTrigger>
      </Tooltip>
      <PopoverContent align="end" className="w-80">
        <div className="flex items-center justify-between border-b px-4 py-3">
          <p className="text-sm font-semibold">Notifications</p>
        </div>
        <div className="flex flex-col items-center gap-2 px-6 py-10 text-center">
          <span className="flex size-10 items-center justify-center rounded-full bg-muted text-muted-foreground">
            <Inbox className="size-5" />
          </span>
          <p className="text-sm font-medium">You are all caught up</p>
          <p className="text-[0.8125rem] text-muted-foreground">Approvals and alerts will appear here.</p>
        </div>
      </PopoverContent>
    </Popover>
  );
}

export function CustomizerButton() {
  const { setCustomizerOpen } = useShell();
  return (
    <Tooltip content="Customize appearance" side="bottom">
      <Button variant="ghost" size="icon-sm" aria-label="Customize appearance" onClick={() => setCustomizerOpen(true)}>
        <Palette />
      </Button>
    </Tooltip>
  );
}

export function UserMenu() {
  const { me, href } = useCompany();
  const { setCustomizerOpen } = useShell();
  const signOut = useSignOut();
  const u = me.user;
  return (
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger aria-label="Account menu" className="ml-1 flex items-center gap-2 rounded-full outline-none ring-offset-2 ring-offset-background focus-visible:ring-2 focus-visible:ring-primary">
        <Avatar name={u.fullName} />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-64">
        <div className="flex items-center gap-3 px-2 py-2.5">
          <Avatar name={u.fullName} className="size-9" />
          <div className="min-w-0">
            <p className="truncate text-sm font-medium">{u.fullName}</p>
            <p className="truncate text-xs text-muted-foreground">{u.email}</p>
          </div>
        </div>
        {u.isSuperAdmin && (
          <div className="px-2 pb-2">
            <Badge tone="primary">Super Admin</Badge>
          </div>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link href={href("account")}>
            <UserRound />
            My account
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <Link href={`${href("account")}?tab=security`}>
            <KeyRound />
            Password and sessions
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setCustomizerOpen(true)}>
          <Palette />
          Appearance
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <Link
            href="/select-company"
            onClick={(event) => {
              if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return;
              if (!confirmLeave("Opening the company list")) event.preventDefault();
            }}
          >
            <Building2 />
            Switch company
          </Link>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuLabel className="sr-only">Session</DropdownMenuLabel>
        <DropdownMenuItem destructive onSelect={signOut}>
          <LogOut />
          Sign out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

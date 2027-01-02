"use client";

import { useRouter } from "next/navigation";
import { Building2, CornerDownLeft, LayoutGrid, Monitor, Moon, PanelLeft, PanelTop, Search, Sun, type LucideIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { DASHBOARD, DESTINATIONS } from "@/lib/menu";
import { adminDashboardOpen, BUSINESS_ICON, masterDashboardOpen, SEARCH_ALIASES, searchEntries } from "@/lib/navigation";
import { usePreferences } from "@/lib/preferences";
import { confirmLeave } from "@/lib/unsaved";
import { rememberCompany } from "@/lib/session";
import { matchesSearch } from "@/lib/search";
import { cn } from "@/lib/utils";
import { Kbd } from "@/components/ui/display";
import { Dialog, DialogContent } from "@/components/ui/overlay";
import { useCompany, useNav, useShell } from "./context";

type Command = { id: string; group: string; title: string; hint?: string; icon: LucideIcon; run: () => void };

/** Ctrl+K / ⌘K: jump to any page the user can open, switch company, or change appearance. */
export function CommandPalette() {
  const { paletteOpen, setPaletteOpen } = useShell();
  const { perms, href, me, company, branchId } = useCompany();
  const { style, setStyle } = useNav();
  const { update, prefs } = usePreferences();
  const router = useRouter();
  const [query, setQuery] = useState("");
  const [index, setIndex] = useState(0);
  const listRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [setPaletteOpen]);

  const commands = useMemo<Command[]>(() => {
    const go = (path: string) => () => router.push(path);
    const list: Command[] = [
      { id: "dash", group: "Pages", title: DASHBOARD.title, icon: DASHBOARD.icon, run: go(href(DASHBOARD.path)) },
      { id: "operations", group: "Pages", title: "Business Dashboard", icon: DASHBOARD.icon, run: go(href("operations")) },
    ];
    const seen = new Set(list.map((c) => c.id));
    // Every page and new-entry form once, whatever menu style is shown (same table as both menus).
    for (const { item, hint } of searchEntries(perms, { branchId })) {
      const id = item.create ? item.key : item.path;
      if (seen.has(id) || seen.has(item.key)) continue;
      seen.add(id);
      seen.add(item.key);
      list.push({ id: item.key, group: item.create ? "New entry" : "Pages", title: item.title, hint, icon: item.icon, run: go(href(item.path)) });
    }
    if (masterDashboardOpen(perms) && !seen.has("masters")) {
      list.splice(1, 0, { id: "masters.dashboard", group: "Pages", title: "Master Dashboard", icon: DASHBOARD.icon, run: go(href("masters")) });
    }
    if (adminDashboardOpen(perms) && !seen.has("admin")) {
      list.splice(1, 0, { id: "admin.dashboard", group: "Pages", title: "Admin Dashboard", icon: DASHBOARD.icon, run: go(href("admin")) });
    }
    for (const c of me.companies) {
      if (c.id === company.id) continue;
      list.push({
        id: `co-${c.id}`,
        group: "Switch company",
        title: c.name,
        hint: c.types.map((t) => t.type).join(", "),
        icon: Building2,
        run: () => {
          if (!confirmLeave("Switching company")) return;
          rememberCompany(c.id);
          router.push(`/c/${c.id}/dashboard`);
        },
      });
    }
    list.push(
      { id: "t-light", group: "Appearance", title: "Light theme", icon: Sun, run: () => update({ theme: "light" }) },
      { id: "t-dark", group: "Appearance", title: "Dark theme", icon: Moon, run: () => update({ theme: "dark" }) },
      { id: "t-system", group: "Appearance", title: "System theme", icon: Monitor, run: () => update({ theme: "system" }) },
      style === "business"
        ? { id: "m-modules", group: "Appearance", title: "Use Modules menu", icon: LayoutGrid, run: () => setStyle("modules") }
        : { id: "m-business", group: "Appearance", title: "Use Business menu", icon: BUSINESS_ICON, run: () => setStyle("business") },
      prefs.layout === "vertical"
        ? { id: "l-h", group: "Appearance", title: "Use horizontal menu", icon: PanelTop, run: () => update({ layout: "horizontal" }) }
        : { id: "l-v", group: "Appearance", title: "Use vertical sidebar", icon: PanelLeft, run: () => update({ layout: "vertical" }) },
    );
    return list;
  }, [perms, branchId, href, me.companies, company.id, router, update, prefs.layout, style, setStyle]);

  const q = query.trim();
  const results = q ? commands.filter((c) => {
    const legacy = DESTINATIONS.find((d) => d.key === c.id)?.title ?? "";
    const aliases = (SEARCH_ALIASES[c.id] ?? []).join(" ");
    return matchesSearch(q, { name: `${c.title} ${legacy} ${aliases} ${c.hint ?? ""} ${c.group}` });
  }) : commands;

  const close = () => {
    setPaletteOpen(false);
    setQuery("");
    setIndex(0);
  };
  const run = (c: Command | undefined) => {
    if (!c) return;
    close();
    c.run();
  };

  useEffect(() => {
    listRef.current?.querySelector(`[data-index="${index}"]`)?.scrollIntoView({ block: "nearest" });
  }, [index]);

  let lastGroup = "";
  return (
    <Dialog open={paletteOpen} onOpenChange={(o) => (o ? setPaletteOpen(true) : close())}>
      <DialogContent title="Search" description="Search pages, companies and settings">
        <div className="flex items-center gap-3 border-b px-4">
          <Search className="size-4 shrink-0 text-muted-foreground" />
          <input
            autoFocus
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setIndex(0);
            }}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown") {
                e.preventDefault();
                setIndex((i) => Math.min(i + 1, results.length - 1));
              } else if (e.key === "ArrowUp") {
                e.preventDefault();
                setIndex((i) => Math.max(i - 1, 0));
              } else if (e.key === "Enter") {
                e.preventDefault();
                run(results[index]);
              }
            }}
            placeholder="Search pages, companies, settings…"
            className="h-13 flex-1 bg-transparent text-[0.9375rem] outline-none placeholder:text-muted-foreground"
          />
          <Kbd>Esc</Kbd>
        </div>
        <div ref={listRef} className="scrollbar-thin max-h-[min(24rem,55vh)] overflow-y-auto p-2">
          {results.length === 0 && <p className="py-10 text-center text-sm text-muted-foreground">No results for “{query}”.</p>}
          {results.map((c, i) => {
            const header = c.group !== lastGroup ? c.group : null;
            lastGroup = c.group;
            const Icon = c.icon;
            return (
              <div key={c.id}>
                {header && <p className="px-2 pb-1 pt-2 text-[0.6875rem] font-semibold uppercase tracking-wider text-muted-foreground">{header}</p>}
                <button
                  type="button"
                  data-index={i}
                  onMouseMove={() => setIndex(i)}
                  onClick={() => run(c)}
                  className={cn("flex w-full items-center gap-3 rounded-md px-2 py-2 text-left text-sm", i === index && "bg-hover")}
                >
                  <Icon className="size-4 shrink-0 text-muted-foreground" />
                  <span className="truncate">{c.title}</span>
                  {c.hint && <span className="truncate text-[0.78125rem] text-muted-foreground">{c.hint}</span>}
                  {i === index && <CornerDownLeft className="ml-auto size-3.5 shrink-0 text-muted-foreground" />}
                </button>
              </div>
            );
          })}
        </div>
        <div className="flex items-center gap-4 border-t px-4 py-2 text-[0.75rem] text-muted-foreground">
          <span className="flex items-center gap-1"><Kbd>↑</Kbd><Kbd>↓</Kbd> to move</span>
          <span className="flex items-center gap-1"><Kbd>Enter</Kbd> to open</span>
        </div>
      </DialogContent>
    </Dialog>
  );
}

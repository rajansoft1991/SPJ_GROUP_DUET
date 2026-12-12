"use client";

import { Check, Monitor, Moon, RotateCcw, Sun } from "lucide-react";
import {
  ACCENTS,
  usePreferences,
  type Density,
  type MenuLayout,
  type Radius,
  type ThemeMode,
} from "@/lib/preferences";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent } from "@/components/ui/overlay";
import { useShell } from "./context";

function Section({ title, hint, children }: { title: string; hint?: string; children: React.ReactNode }) {
  return (
    <section className="space-y-3">
      <div>
        <h4 className="text-sm font-semibold">{title}</h4>
        {hint && <p className="mt-0.5 text-[0.8125rem] text-muted-foreground">{hint}</p>}
      </div>
      {children}
    </section>
  );
}

function OptionCard({
  selected,
  onClick,
  label,
  icon,
  children,
  disabled,
}: {
  selected: boolean;
  onClick: () => void;
  label: string;
  icon?: React.ReactNode;
  children: React.ReactNode;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      aria-pressed={selected}
      className={cn(
        "group relative flex flex-col gap-2 rounded-lg border bg-card p-2 text-left transition-all hover:border-primary/50 disabled:pointer-events-none disabled:opacity-50",
        selected && "border-primary ring-3 ring-primary/15",
      )}
    >
      {children}
      <span className="flex items-center gap-1.5 px-0.5 text-[0.8125rem] font-medium">
        {icon}
        {label}
      </span>
      {selected && (
        <span className="absolute right-1.5 top-1.5 flex size-4 items-center justify-center rounded-full bg-primary text-primary-foreground">
          <Check className="size-3" strokeWidth={3} />
        </span>
      )}
    </button>
  );
}

function Segmented<T extends string>({
  value,
  options,
  onChange,
  disabled,
}: {
  value: T;
  options: { value: T; label: string }[];
  onChange: (v: T) => void;
  disabled?: boolean;
}) {
  return (
    <div
      role="radiogroup"
      className={cn("grid gap-1 rounded-lg bg-muted p-1", disabled && "pointer-events-none opacity-50")}
      style={{ gridTemplateColumns: `repeat(${options.length}, minmax(0, 1fr))` }}
    >
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={value === o.value}
          onClick={() => onChange(o.value)}
          className={cn(
            "h-8 rounded-md text-[0.8125rem] font-medium text-muted-foreground transition-colors hover:text-foreground",
            value === o.value && "bg-card text-foreground shadow-sm",
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

/** Tiny wireframes so the choice is obvious at a glance. */
function ModePreview({ mode }: { mode: ThemeMode }) {
  const pane = (dark: boolean) => (
    <div className={cn("flex h-full flex-1 gap-1 p-1.5", dark ? "bg-[#1b1e26]" : "bg-[#f4f5f8]")}>
      <div className={cn("w-1/4 rounded-sm", dark ? "bg-[#2a2e39]" : "bg-white")} />
      <div className="flex flex-1 flex-col gap-1">
        <div className={cn("h-1.5 rounded-sm", dark ? "bg-[#2a2e39]" : "bg-white")} />
        <div className={cn("flex-1 rounded-sm", dark ? "bg-[#2a2e39]" : "bg-white")} />
      </div>
    </div>
  );
  return (
    <div className="flex h-14 overflow-hidden rounded-md border">
      {mode === "system" ? (
        <>
          {pane(false)}
          {pane(true)}
        </>
      ) : (
        pane(mode === "dark")
      )}
    </div>
  );
}

function LayoutPreview({ layout }: { layout: MenuLayout }) {
  return (
    <div className="flex h-16 overflow-hidden rounded-md border bg-muted/60 p-1.5">
      {layout === "vertical" ? (
        <div className="flex flex-1 gap-1">
          <div className="flex w-1/4 flex-col gap-1 rounded-sm bg-card p-1">
            <div className="h-1 w-3/4 rounded-full bg-primary" />
            <div className="h-1 w-full rounded-full bg-border" />
            <div className="h-1 w-2/3 rounded-full bg-border" />
            <div className="h-1 w-5/6 rounded-full bg-border" />
          </div>
          <div className="flex flex-1 flex-col gap-1">
            <div className="h-2 rounded-sm bg-card" />
            <div className="flex-1 rounded-sm bg-card" />
          </div>
        </div>
      ) : (
        <div className="flex flex-1 flex-col gap-1">
          <div className="h-2 rounded-sm bg-card" />
          <div className="flex h-2 items-center gap-1 rounded-sm bg-card px-1">
            <div className="h-1 w-3 rounded-full bg-primary" />
            <div className="h-1 w-3 rounded-full bg-border" />
            <div className="h-1 w-3 rounded-full bg-border" />
            <div className="h-1 w-3 rounded-full bg-border" />
          </div>
          <div className="flex-1 rounded-sm bg-card" />
        </div>
      )}
    </div>
  );
}

/** All appearance options; used in the customizer drawer and on the account page. */
export function AppearanceSettings() {
  const { prefs, update } = usePreferences();
  const modes: { value: ThemeMode; label: string; icon: React.ReactNode }[] = [
    { value: "light", label: "Light", icon: <Sun className="size-3.5" /> },
    { value: "dark", label: "Dark", icon: <Moon className="size-3.5" /> },
    { value: "system", label: "System", icon: <Monitor className="size-3.5" /> },
  ];

  return (
    <div className="space-y-7">
      <Section title="Theme" hint="System follows your device's light or dark setting.">
        <div className="grid grid-cols-3 gap-2.5">
          {modes.map((m) => (
            <OptionCard key={m.value} selected={prefs.theme === m.value} onClick={() => update({ theme: m.value })} label={m.label} icon={m.icon}>
              <ModePreview mode={m.value} />
            </OptionCard>
          ))}
        </div>
      </Section>

      <Section title="Accent colour" hint="Used for buttons, links and the active menu item.">
        <div className="flex flex-wrap gap-2">
          {ACCENTS.map((a) => (
            <button
              key={a.value}
              type="button"
              onClick={() => update({ accent: a.value })}
              aria-label={a.label}
              aria-pressed={prefs.accent === a.value}
              title={a.label}
              className={cn(
                "flex size-8 items-center justify-center rounded-full ring-offset-2 ring-offset-card transition-transform hover:scale-105",
                prefs.accent === a.value && "ring-2 ring-[var(--swatch)]",
              )}
              style={{ background: a.swatch, ["--swatch" as string]: a.swatch }}
            >
              {prefs.accent === a.value && <Check className="size-4 text-white" strokeWidth={3} />}
            </button>
          ))}
        </div>
      </Section>

      <Section title="Menu layout" hint="Show the menu as a sidebar on the left, or as a menu bar across the top.">
        <div className="grid grid-cols-2 gap-2.5">
          <OptionCard selected={prefs.layout === "vertical"} onClick={() => update({ layout: "vertical" })} label="Vertical sidebar">
            <LayoutPreview layout="vertical" />
          </OptionCard>
          <OptionCard selected={prefs.layout === "horizontal"} onClick={() => update({ layout: "horizontal" })} label="Horizontal menu">
            <LayoutPreview layout="horizontal" />
          </OptionCard>
        </div>
      </Section>

      <Section title="Sidebar" hint={prefs.layout === "horizontal" ? "Applies to the vertical layout." : "Collapsed shows icons only; hover an icon for its pages."}>
        <Segmented
          value={prefs.sidebarCollapsed ? "collapsed" : "expanded"}
          disabled={prefs.layout === "horizontal"}
          onChange={(v) => update({ sidebarCollapsed: v === "collapsed" })}
          options={[
            { value: "expanded", label: "Expanded" },
            { value: "collapsed", label: "Collapsed" },
          ]}
        />
      </Section>

      <Section title="Density" hint="Compact fits more rows and menu items on screen.">
        <Segmented<Density>
          value={prefs.density}
          onChange={(density) => update({ density })}
          options={[
            { value: "comfortable", label: "Comfortable" },
            { value: "compact", label: "Compact" },
          ]}
        />
      </Section>

      <Section title="Corners">
        <Segmented<Radius>
          value={prefs.radius}
          onChange={(radius) => update({ radius })}
          options={[
            { value: "none", label: "Square" },
            { value: "small", label: "Small" },
            { value: "medium", label: "Medium" },
            { value: "large", label: "Large" },
          ]}
        />
      </Section>
    </div>
  );
}

export function Customizer() {
  const { customizerOpen, setCustomizerOpen } = useShell();
  const { reset } = usePreferences();
  return (
    <Sheet open={customizerOpen} onOpenChange={setCustomizerOpen}>
      <SheetContent title="Customize appearance" description="Saved to your account, so it follows you to other devices." className="max-w-[24rem]">
        <div className="scrollbar-thin flex-1 overflow-y-auto px-5 py-5">
          <AppearanceSettings />
        </div>
        <div className="flex items-center justify-between gap-3 border-t px-5 py-3">
          <Button variant="ghost" size="sm" onClick={reset}>
            <RotateCcw />
            Reset to defaults
          </Button>
          <Button size="sm" onClick={() => setCustomizerOpen(false)}>
            Done
          </Button>
        </div>
      </SheetContent>
    </Sheet>
  );
}

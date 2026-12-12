"use client";

import { Monitor, Moon, Sun } from "lucide-react";
import { usePreferences, type ThemeMode } from "@/lib/preferences";
import { cn } from "@/lib/utils";

const options: { value: ThemeMode; icon: typeof Sun; label: string }[] = [
  { value: "light", icon: Sun, label: "Light theme" },
  { value: "dark", icon: Moon, label: "Dark theme" },
  { value: "system", icon: Monitor, label: "System theme" },
];

export function AuthThemeToggle() {
  const { prefs, update, ready } = usePreferences();
  return (
    <div className="flex items-center gap-0.5 rounded-full border bg-card p-0.5 shadow-xs" role="radiogroup" aria-label="Theme">
      {options.map(({ value, icon: Icon, label }) => (
        <button
          key={value}
          type="button"
          role="radio"
          aria-checked={ready && prefs.theme === value}
          aria-label={label}
          title={label}
          onClick={() => update({ theme: value })}
          className={cn(
            "flex size-7 items-center justify-center rounded-full text-muted-foreground transition-colors hover:text-foreground",
            ready && prefs.theme === value && "bg-muted text-foreground",
          )}
        >
          <Icon className="size-3.5" />
        </button>
      ))}
    </div>
  );
}

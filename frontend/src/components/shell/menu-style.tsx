"use client";

import { Building2, MapPin, Tags } from "lucide-react";
import { contextSummary, MENU_STYLES } from "@/lib/navigation";
import { cn } from "@/lib/utils";
import { Tooltip } from "@/components/ui/overlay";
import { usePathname } from "next/navigation";
import { areaOfPath } from "@/lib/menu";
import { useCompany, useNav } from "./context";

/**
 * The Business / Modules switch. Every signed-in user has both, whatever their role; it changes
 * navigation only. The buttons never submit a form and keep the focus where it was (a press does
 * not take the cursor out of a field being typed in).
 */
export function MenuStyleSwitch({ className, full = false }: { className?: string; full?: boolean }) {
  const { style, setStyle } = useNav();
  const { companyId } = useCompany();
  const pathname = usePathname();
  // Master Dashboard and Admin Dashboard have their own menus. The Business / Modules switch belongs to Business Operations.
  const area = areaOfPath(pathname.replace(`/c/${companyId}/`, ""));
  if (area === "masters" || area === "admin") return null;
  return (
    <div className={cn("flex items-center gap-2", className)}>
      {full && <span className="text-[0.75rem] font-medium text-muted-foreground">Menu</span>}
      <div role="radiogroup" aria-label="Menu style" className="inline-flex h-8 shrink-0 items-center rounded-lg border bg-muted/50 p-0.5">
        {MENU_STYLES.map((s) => {
          const on = style === s.id;
          return (
            <Tooltip key={s.id} content={s.hint} side="bottom">
              <button
                type="button"
                role="radio"
                aria-checked={on}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => setStyle(s.id)}
                className={cn(
                  "h-7 rounded-md px-2.5 text-[0.8125rem] font-medium text-muted-foreground outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-primary",
                  on && "bg-card text-foreground shadow-sm",
                )}
              >
                {s.label}
              </button>
            </Tooltip>
          );
        })}
      </div>
      {full && (
        <span className="min-w-0 text-[0.71875rem] leading-snug text-muted-foreground">
          {MENU_STYLES.find((s) => s.id === style)?.hint}
        </span>
      )}
    </div>
  );
}

/**
 * Where the Business menu is working: Category › Sub-Category › Type, Company and Branch, as the
 * operational context holds them. Company-level work is said plainly; nothing is inferred.
 */
export function BusinessContext({ className, compact = false }: { className?: string; compact?: boolean }) {
  const { company, operational } = useCompany();
  const { style } = useNav();
  if (style !== "business") return null;
  const s = contextSummary(company, operational);
  if (compact) {
    return (
      <p className={cn("flex min-w-0 items-center gap-1.5 truncate text-[0.78125rem] text-muted-foreground", className)} data-testid="business-context">
        <span className="truncate">{s.branch}</span>
        <span aria-hidden>·</span>
        <span className="truncate">{s.business}</span>
      </p>
    );
  }
  return (
    <div className={cn("space-y-1 rounded-lg border bg-card/60 px-3 py-2 text-[0.78125rem]", className)} data-testid="business-context">
      <p className="text-[0.6875rem] font-semibold uppercase tracking-wider text-muted-foreground/80">Working in</p>
      <p className="flex items-start gap-1.5"><Tags className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" /><span className={cn(!s.typed && "text-muted-foreground")}>{s.business}</span></p>
      <p className="flex items-start gap-1.5"><Building2 className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" /><span>{s.company}</span></p>
      <p className="flex items-start gap-1.5"><MapPin className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" /><span>{s.branch}</span></p>
    </div>
  );
}

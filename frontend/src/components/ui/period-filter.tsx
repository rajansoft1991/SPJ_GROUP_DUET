"use client";

import { RotateCcw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/controls";
import { Input } from "@/components/ui/form";
import { fyChoices, indiaToday, nextReset, PERIOD_PRESETS, presetLabel, resolvePeriod, type PeriodPreset, type ResolvedPeriod } from "@/lib/period";

/** Reads a list's period from its address. */
export function usePeriod(get: (k: string) => string, fyStart: number): ResolvedPeriod {
  return resolvePeriod({ period: get("period"), fy: get("fy"), from: get("from"), to: get("to") }, fyStart);
}

const formatDay = (s: string) => (s ? s.split("-").reverse().join("-") : "");

/**
 * The period of a voucher View List: a preset (Current Quarter by default), the financial year for
 * quarters 1 to 4, or custom dates, and a reset button that switches between the current financial
 * year and the current quarter. setParams writes the address; dates of a preset are never written.
 */
export function PeriodFilter({
  period,
  fyStart,
  setParams,
  exclude = [],
}: {
  period: ResolvedPeriod;
  fyStart: number;
  setParams: (next: Record<string, string>) => void;
  /** Presets this list does not offer (the Day Book has no All Dates: it reads at most a year). */
  exclude?: PeriodPreset[];
}) {
  const today = indiaToday();
  const choose = (preset: PeriodPreset) => {
    if (preset === "custom") setParams({ period: "custom", fy: "", from: period.from, to: period.to });
    else setParams({ period: preset, fy: "", from: "", to: "" });
  };
  const quarter = /^q[1-4]$/.test(period.preset);
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Select aria-label="Period" className="w-52 [&_select]:h-9" value={period.preset} onChange={(e) => choose(e.target.value as PeriodPreset)}>
        {PERIOD_PRESETS.filter((p) => !exclude.includes(p.value)).map((p) => (
          <option
            key={p.value}
            value={p.value}
            disabled={/^q[1-4]$/.test(p.value) && p.value !== period.preset && !!resolvePeriod({ period: p.value, fy: String(period.fy ?? "") }, fyStart, today).problem}
          >
            {presetLabel(p.value, fyStart, today)}
          </option>
        ))}
      </Select>
      {quarter && (
        <Select aria-label="Financial year" className="w-52 [&_select]:h-9" value={String(period.fy ?? "")} onChange={(e) => setParams({ fy: e.target.value })}>
          {fyChoices(fyStart, today).map((f) => (
            <option key={f.value} value={f.value}>
              {f.label}
            </option>
          ))}
        </Select>
      )}
      {period.preset === "custom" ? (
        <>
          <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
            From
            <Input
              type="date"
              className="h-9 w-[9.5rem]"
              value={period.from}
              max={period.to || today}
              onChange={(e) => setParams({ period: "custom", from: e.target.value })}
            />
          </label>
          <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
            to
            <Input
              type="date"
              className="h-9 w-[9.5rem]"
              value={period.to}
              min={period.from || undefined}
              max={today}
              onChange={(e) => setParams({ period: "custom", to: e.target.value })}
            />
          </label>
        </>
      ) : (
        period.preset !== "all" &&
        !period.problem && (
          <span className="text-[0.8125rem] tabular-nums text-muted-foreground" data-testid="period-range">
            {formatDay(period.from)} to {formatDay(period.to)}
          </span>
        )
      )}
      <Button
        variant="ghost"
        size="sm"
        aria-label={period.preset === "fy" ? "Reset dates to the current quarter" : "Reset dates to the current financial year"}
        onClick={() => choose(nextReset(period.preset))}
      >
        <RotateCcw />
        Reset dates
      </Button>
      {period.problem && (
        <span role="alert" className="text-[0.8125rem] text-destructive">
          {period.problem}
        </span>
      )}
    </div>
  );
}

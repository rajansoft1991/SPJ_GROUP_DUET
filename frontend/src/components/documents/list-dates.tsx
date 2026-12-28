"use client";

import { dateReset, LIST_DATE_LABELS, LIST_DATE_PRESETS, listDateParams, resolveListDates, todayIST, type ListDatePreset } from "@/lib/list-dates";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/controls";
import { Input } from "@/components/ui/form";

export function ListDateFilter({
  range,
  from,
  to,
  onChange,
}: {
  range: string;
  from: string;
  to: string;
  onChange: (next: { range: string; from: string; to: string }) => void;
}) {
  const dates = resolveListDates({ range, from, to });
  return (
    <>
      <Select
        aria-label="Dates"
        className="w-48 [&_select]:h-9"
        value={dates.preset}
        onChange={(e) => {
          const preset = e.target.value as ListDatePreset;
          if (preset === "custom") {
            onChange({ range: "custom", from: dates.from, to: dates.to });
            return;
          }
          onChange(listDateParams({ preset, from: "", to: "" }));
        }}
      >
        {LIST_DATE_PRESETS.map((p) => (
          <option key={p} value={p}>
            {LIST_DATE_LABELS[p]}
          </option>
        ))}
      </Select>
      {dates.preset === "custom" && (
        <>
          <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
            From
            <Input
              type="date"
              className="h-9 w-[9.5rem]"
              value={from}
              max={to || undefined}
              onChange={(e) => onChange({ range: "custom", from: e.target.value, to })}
            />
          </label>
          <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
            to
            <Input
              type="date"
              className="h-9 w-[9.5rem]"
              value={to}
              min={from || undefined}
              max={todayIST()}
              onChange={(e) => onChange({ range: "custom", from, to: e.target.value })}
            />
          </label>
        </>
      )}
      <Button
        variant="ghost"
        size="sm"
        aria-label={dates.preset === "current_year" ? "Reset dates to the current quarter" : "Reset dates to the current financial year"}
        onClick={() => onChange(listDateParams({ preset: dateReset(dates.preset), from: "", to: "" }))}
      >
        Date Reset
      </Button>
    </>
  );
}

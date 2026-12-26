/**
 * Period presets for voucher View Lists (COMMON-05, Rajan's decisions of 22 December 2026).
 *
 * - The default is the current quarter, from the quarter's first day to today.
 * - Quarters and financial years count from the company's financial year start month. The labels
 *   say "Financial Year"; there is never a calendar-year preset.
 * - No preset ends after today: each ends at the earlier of its own end and today. A quarter that
 *   lies wholly in the future cannot be chosen. Custom dates cannot end after today either.
 * - "Today" is the day in India (Asia/Kolkata), whatever the browser's time zone.
 * - The address keeps the preset's name, not its dates, so a preset is worked out again on every
 *   visit. Custom dates stay as they are. A list's dates only choose what the list shows.
 */

export type PeriodPreset =
  | "month"
  | "prevMonth"
  | "quarter"
  | "prevQuarter"
  | "q1"
  | "q2"
  | "q3"
  | "q4"
  | "fy"
  | "prevFy"
  | "custom"
  | "all";

export const DEFAULT_PERIOD: PeriodPreset = "quarter";

export const PERIOD_PRESETS: { value: PeriodPreset; label: string }[] = [
  { value: "month", label: "Current Month" },
  { value: "prevMonth", label: "Previous Month" },
  { value: "quarter", label: "Current Quarter" },
  { value: "prevQuarter", label: "Previous Quarter" },
  { value: "q1", label: "1st Quarter" },
  { value: "q2", label: "2nd Quarter" },
  { value: "q3", label: "3rd Quarter" },
  { value: "q4", label: "4th Quarter" },
  { value: "fy", label: "Current Financial Year" },
  { value: "prevFy", label: "Previous Financial Year" },
  { value: "custom", label: "Custom Date Range" },
  { value: "all", label: "All Dates" },
];

const isPreset = (v: string): v is PeriodPreset =>
  PERIOD_PRESETS.some((p) => p.value === v);

/** A day as year, month (1-12) and day. */
type Day = { y: number; m: number; d: number };

/** Today in India, as a day. */
export function indiaToday(now: Date = new Date()): string {
  return new Intl.DateTimeFormat("en-CA", {
    timeZone: "Asia/Kolkata",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(now);
}

const parse = (s: string): Day => {
  const [y, m, d] = s.split("-").map(Number);
  return { y, m, d };
};
const iso = ({ y, m, d }: Day) =>
  `${y}-${String(m).padStart(2, "0")}-${String(d).padStart(2, "0")}`;
const lastDay = (y: number, m: number) =>
  new Date(Date.UTC(y, m, 0)).getUTCDate();
/** The month m + k of year y, wrapped into a real year and month. */
const addMonths = (y: number, m: number, k: number) => {
  const n = y * 12 + (m - 1) + k;
  return { y: Math.floor(n / 12), m: (n % 12) + 1 };
};
const monthStart = (y: number, m: number): Day => ({ y, m, d: 1 });
const monthEnd = (y: number, m: number): Day => ({ y, m, d: lastDay(y, m) });
const min = (a: string, b: string) => (a < b ? a : b);

/** The year in which the financial year containing day starts, for a year starting in month fyStart. */
export function fyStartYear(day: string, fyStart: number): number {
  const { y, m } = parse(day);
  return m >= fyStart ? y : y - 1;
}

/** "2026-27" for the financial year starting in 2026 (a January year is "2026"). */
export function fyLabel(startYear: number, fyStart: number): string {
  return fyStart === 1
    ? String(startYear)
    : `${startYear}-${String((startYear + 1) % 100).padStart(2, "0")}`;
}

/** The first and last day of quarter n (1-4) of the financial year starting in startYear. */
function quarter(
  startYear: number,
  fyStart: number,
  n: number,
): { from: string; to: string } {
  const a = addMonths(startYear, fyStart, (n - 1) * 3);
  const b = addMonths(startYear, fyStart, n * 3 - 1);
  return { from: iso(monthStart(a.y, a.m)), to: iso(monthEnd(b.y, b.m)) };
}

/** The quarter number (1-4) that day falls in, for a year starting in month fyStart. */
function quarterOf(day: string, fyStart: number): number {
  const { m } = parse(day);
  return Math.floor(((((m - fyStart) % 12) + 12) % 12) / 3) + 1;
}

export type ResolvedPeriod = {
  preset: PeriodPreset;
  /** Dates to send to the list, empty for no limit. */
  from: string;
  to: string;
  /** For quarters 1 to 4: the financial year chosen (its start year). */
  fy?: number;
  /** Set when the choice cannot be shown, for example a quarter wholly in the future. */
  problem?: string;
};

export type PeriodParams = {
  period?: string;
  fy?: string;
  from?: string;
  to?: string;
};

/**
 * Works out the dates of a list's period from its address. A missing or unknown preset is the
 * default (Current Quarter). Old addresses that carry only from and to are read as Custom.
 */
export function resolvePeriod(
  p: PeriodParams,
  fyStart: number,
  today: string = indiaToday(),
): ResolvedPeriod {
  const start = fyStart >= 1 && fyStart <= 12 ? fyStart : 4;
  let preset: PeriodPreset =
    p.period && isPreset(p.period) ? p.period : DEFAULT_PERIOD;
  if (!p.period && (p.from || p.to)) preset = "custom";
  const t = parse(today);
  const cur = fyStartYear(today, start);
  switch (preset) {
    case "month":
      return { preset, from: iso(monthStart(t.y, t.m)), to: today };
    case "prevMonth": {
      const pm = addMonths(t.y, t.m, -1);
      return {
        preset,
        from: iso(monthStart(pm.y, pm.m)),
        to: iso(monthEnd(pm.y, pm.m)),
      };
    }
    case "quarter": {
      const q = quarter(cur, start, quarterOf(today, start));
      return { preset, from: q.from, to: today };
    }
    case "prevQuarter": {
      const n = quarterOf(today, start);
      const q =
        n === 1 ? quarter(cur - 1, start, 4) : quarter(cur, start, n - 1);
      return { preset, ...q };
    }
    case "q1":
    case "q2":
    case "q3":
    case "q4": {
      const fy = Number(p.fy) || cur;
      const year = fy > cur ? cur : fy;
      const q = quarter(year, start, Number(preset[1]));
      if (q.from > today) {
        return {
          preset,
          from: q.from,
          to: q.to,
          fy: year,
          problem:
            "This quarter has not started yet. Choose another quarter or year.",
        };
      }
      return { preset, from: q.from, to: min(q.to, today), fy: year };
    }
    case "fy":
      return { preset, from: iso(monthStart(cur, start)), to: today };
    case "prevFy": {
      const e = addMonths(cur, start, -1);
      return {
        preset,
        from: iso(monthStart(cur - 1, start)),
        to: iso(monthEnd(e.y, e.m)),
      };
    }
    case "custom": {
      const from = p.from ?? "";
      const to = p.to ? min(p.to, today) : "";
      if (from && to && from > to)
        return {
          preset,
          from,
          to,
          problem: "The start date is after the end date.",
        };
      return { preset, from, to };
    }
    case "all":
      return { preset, from: "", to: "" };
  }
}

/** The financial years offered for quarters: every year from the books start through the current year. */
export function fyChoices(
  fyStart: number,
  today: string = indiaToday(),
): { value: number; label: string }[] {
  const cur = fyStartYear(today, fyStart);
  const first = fyStart === 1 ? 2008 : 2007;
  const out: { value: number; label: string }[] = [];
  for (let y = cur; y >= first; y--)
    out.push({ value: y, label: `Financial Year ${fyLabel(y, fyStart)}` });
  return out;
}

/** The label of a preset, with the year for the two financial-year presets. */
export function presetLabel(
  preset: PeriodPreset,
  fyStart: number,
  today: string = indiaToday(),
): string {
  const base = PERIOD_PRESETS.find((x) => x.value === preset)?.label ?? preset;
  const cur = fyStartYear(today, fyStart);
  if (preset === "fy") return `${base} ${fyLabel(cur, fyStart)}`;
  if (preset === "prevFy") return `${base} ${fyLabel(cur - 1, fyStart)}`;
  return base;
}

/** The date reset button: first the current financial year to today, then the current quarter, in turn. */
export function nextReset(current: PeriodPreset): PeriodPreset {
  return current === "fy" ? "quarter" : "fy";
}

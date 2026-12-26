/** Master and Voucher View List dates (F61). India time, group year 1 April–31 March. */

export const LIST_DATE_PRESETS = [
  "current_month",
  "previous_month",
  "current_quarter",
  "previous_quarter",
  "q1",
  "q2",
  "q3",
  "q4",
  "current_year",
  "previous_year",
  "custom",
  "all",
] as const;

export type ListDatePreset = (typeof LIST_DATE_PRESETS)[number];

export const LIST_DATE_LABELS: Record<ListDatePreset, string> = {
  current_month: "Current Month",
  previous_month: "Previous Month",
  current_quarter: "Current Quarter",
  previous_quarter: "Previous Quarter",
  q1: "1st Quarter",
  q2: "2nd Quarter",
  q3: "3rd Quarter",
  q4: "4th Quarter",
  current_year: "Current Financial Year",
  previous_year: "Previous Financial Year",
  custom: "Custom Date Range",
  all: "All Dates",
};

export type ListDates = { preset: ListDatePreset; from: string; to: string };

const IST = "Asia/Kolkata";

export function todayIST(now = new Date()): string {
  return new Intl.DateTimeFormat("en-CA", { timeZone: IST }).format(now);
}

function parts(iso: string): { y: number; m: number; d: number } {
  const [y, m, d] = iso.split("-").map(Number);
  return { y, m, d };
}

function iso(y: number, m: number, d: number): string {
  return `${String(y).padStart(4, "0")}-${String(m).padStart(2, "0")}-${String(d).padStart(2, "0")}`;
}

function lastDay(y: number, m: number): number {
  return new Date(Date.UTC(y, m, 0)).getUTCDate();
}

function fyStartYear(today: string): number {
  const { y, m } = parts(today);
  return m >= 4 ? y : y - 1;
}

function quarterOf(month: number): 1 | 2 | 3 | 4 {
  if (month >= 4 && month <= 6) return 1;
  if (month >= 7 && month <= 9) return 2;
  if (month >= 10) return 3;
  return 4;
}

function quarterRange(fy: number, q: 1 | 2 | 3 | 4): { from: string; to: string } {
  if (q === 1) return { from: iso(fy, 4, 1), to: iso(fy, 6, 30) };
  if (q === 2) return { from: iso(fy, 7, 1), to: iso(fy, 9, 30) };
  if (q === 3) return { from: iso(fy, 10, 1), to: iso(fy, 12, 31) };
  return { from: iso(fy + 1, 1, 1), to: iso(fy + 1, 3, 31) };
}

function monthRange(y: number, m: number): { from: string; to: string } {
  return { from: iso(y, m, 1), to: iso(y, m, lastDay(y, m)) };
}

function clipToToday(to: string, today: string): string {
  return to > today ? today : to;
}

/** Resolve a Master or Voucher list date choice. Missing choice is Current Quarter. */
export function resolveListDates(input: { range?: string; from?: string; to?: string }, now = new Date()): ListDates {
  const today = todayIST(now);
  const { y, m } = parts(today);
  const fy = fyStartYear(today);
  const q = quarterOf(m);
  const raw = (input.range || "").trim() as ListDatePreset | "";
  const preset: ListDatePreset = LIST_DATE_PRESETS.includes(raw as ListDatePreset)
    ? (raw as ListDatePreset)
    : input.from || input.to
      ? "custom"
      : "current_quarter";

  if (preset === "all") return { preset, from: "", to: "" };
  if (preset === "custom") return { preset, from: input.from || "", to: input.to || "" };

  let from = "";
  let to = "";
  switch (preset) {
    case "current_month": {
      const r = monthRange(y, m);
      from = r.from;
      to = clipToToday(r.to, today);
      break;
    }
    case "previous_month": {
      const pm = m === 1 ? 12 : m - 1;
      const py = m === 1 ? y - 1 : y;
      ({ from, to } = monthRange(py, pm));
      break;
    }
    case "current_quarter": {
      const r = quarterRange(fy, q);
      from = r.from;
      to = clipToToday(r.to, today);
      break;
    }
    case "previous_quarter": {
      const pq = (q === 1 ? 4 : q - 1) as 1 | 2 | 3 | 4;
      const pfy = q === 1 ? fy - 1 : fy;
      ({ from, to } = quarterRange(pfy, pq));
      break;
    }
    case "q1":
    case "q2":
    case "q3":
    case "q4": {
      const n = Number(preset[1]) as 1 | 2 | 3 | 4;
      ({ from, to } = quarterRange(fy, n));
      if (n === q) to = clipToToday(to, today);
      break;
    }
    case "current_year":
      from = iso(fy, 4, 1);
      to = today;
      break;
    case "previous_year":
      from = iso(fy - 1, 4, 1);
      to = iso(fy, 3, 31);
      break;
  }
  return { preset, from, to };
}

export function listDateParams(dates: ListDates): { range: string; from: string; to: string } {
  if (dates.preset === "current_quarter") return { range: "", from: "", to: "" };
  if (dates.preset === "all") return { range: "all", from: "", to: "" };
  if (dates.preset === "custom") return { range: "custom", from: dates.from, to: dates.to };
  return { range: dates.preset, from: "", to: "" };
}

/**
 * Duet D2.6 (T-standards): Date Reset on a Universal Master View List. The first reset shows the
 * Current Financial Year through today; the next one returns to the Current Quarter.
 */
export function dateReset(preset: ListDatePreset): ListDatePreset {
  return preset === "current_year" ? "current_quarter" : "current_year";
}

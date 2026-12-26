/** Working financial year for the open company. Sent as X-Fiscal-Year. Remembered in this browser only. */

let working: string | null = null;

export function workingFiscalYear() {
  return working;
}

export function setWorkingFiscalYear(fy: string | null) {
  working = fy;
}

const key = (companyId: string) => `spj-fy:${companyId}`;

export function loadFiscalYear(companyId: string) {
  try {
    return localStorage.getItem(key(companyId));
  } catch {
    return null;
  }
}

export function saveFiscalYear(companyId: string, fy: string) {
  try {
    localStorage.setItem(key(companyId), fy);
  } catch {
    /* private mode */
  }
}

/** First and last day of a working year label such as 2627, or 2026 when the year starts in January. */
export function workingYearBounds(
  fy: string,
  startMonth: number,
): { min: string; max: string } | null {
  if (!/^\d{4}$/.test(fy) || startMonth < 1 || startMonth > 12) return null;
  const startYear =
    startMonth === 1 ? Number(fy) : 2000 + Number(fy.slice(0, 2));
  if (!Number.isInteger(startYear) || startYear < 2008) return null;
  const pad = (n: number) => String(n).padStart(2, "0");
  const min = `${startYear}-${pad(startMonth)}-01`;
  const endMonth = startMonth === 1 ? 12 : startMonth - 1;
  const endYear = startMonth === 1 ? startYear : startYear + 1;
  const last = new Date(Date.UTC(endYear, endMonth, 0)).getUTCDate();
  return { min, max: `${endYear}-${pad(endMonth)}-${pad(last)}` };
}

/** Date limits for the year chosen for this company. */
export function formYearDates(
  companyId: string,
  today: string,
  startMonth: number,
): { min: string; max: string } {
  return entryDateLimits(
    today,
    workingFiscalYear() ?? loadFiscalYear(companyId),
    startMonth,
  );
}

/** Date limits for a voucher: the chosen year, never after today, and never before 2008. */
export function entryDateLimits(
  today: string,
  fy: string | null,
  startMonth: number,
): { min: string; max: string } {
  const books = "2008-01-01";
  const year = fy ? workingYearBounds(fy, startMonth) : null;
  const min = year && year.min > books ? year.min : books;
  const yearMax = year?.max ?? today;
  const max = yearMax < today ? yearMax : today;
  return { min: min > max ? max : min, max };
}

export type YearRow = {
  fiscalYear: string;
  label: string;
  start: string;
  end: string;
  status: "open" | "closed";
  startedAt: string;
};

export type YearsResponse = {
  startMonth: number;
  today: string;
  years: YearRow[];
  canStart: { fiscalYear: string; label: string; start: string; end: string }[];
  can: { start: boolean; close: boolean; reopen: boolean; manage: boolean };
};

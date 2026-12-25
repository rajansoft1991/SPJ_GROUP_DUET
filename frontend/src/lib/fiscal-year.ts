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

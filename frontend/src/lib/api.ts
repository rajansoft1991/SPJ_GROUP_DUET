/**
 * Calls the Go API through the same-origin /api proxy. Credentials travel as httpOnly
 * cookies; an expired access token is refreshed once (shared by parallel requests) and retried.
 */

import { workingFiscalYear } from "./fiscal-year";

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public fields?: Record<string, string>,
    /** Structured facts to show before a decision, such as the head offices a change takes away. */
    public details?: unknown,
  ) {
    super(message);
  }
}

type Options = {
  method?: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
  body?: unknown;
  /** Bytes sent as they are (a file upload), in place of a JSON body. */
  rawBody?: Blob;
  branchId?: string | null;
  signal?: AbortSignal;
  retry?: boolean;
  /** Extra request headers, such as Idempotency-Key. */
  headers?: Record<string, string>;
};

let refreshing: Promise<boolean> | null = null;

export function refreshSession(): Promise<boolean> {
  if (!refreshing) {
    refreshing = fetch("/api/v1/auth/refresh", {
      method: "POST",
      headers: { "X-Requested-With": "XMLHttpRequest" },
      credentials: "same-origin",
    })
      .then((r) => r.ok)
      .catch(() => false)
      .finally(() => {
        window.setTimeout(() => (refreshing = null), 0);
      });
  }
  return refreshing;
}

let endingSession = false;

function sessionEnded() {
  if (endingSession || typeof window === "undefined") return;
  endingSession = true;
  const next = window.location.pathname + window.location.search;
  // A full page load on purpose: it drops every cached query and in-memory state of the ended session.
  // eslint-disable-next-line @next/next/no-location-assign-relative-destination
  window.location.assign(`/login?next=${encodeURIComponent(next)}&reason=expired`);
}

export async function api<T>(path: string, opts: Options = {}): Promise<T> {
  const headers: Record<string, string> = { ...opts.headers, "X-Requested-With": "XMLHttpRequest", Accept: "application/json" };
  if (opts.body !== undefined) headers["Content-Type"] = "application/json";
  else if (opts.rawBody !== undefined) headers["Content-Type"] = opts.rawBody.type || "application/octet-stream";
  if (opts.branchId) headers["X-Branch-ID"] = opts.branchId;
  const fy = workingFiscalYear();
  if (fy && path.startsWith("/c/")) headers["X-Fiscal-Year"] = fy;
  const method = opts.method ?? "GET";
  if (!fy && path.startsWith("/c/") && method !== "GET" && needsWorkingYear(path)) {
    throw new ApiError(409, "choose_fiscal_year", "Choose a financial year before saving.");
  }

  const res = await fetch(`/api/v1${path}`, {
    method: opts.method ?? "GET",
    headers,
    body: opts.body !== undefined ? JSON.stringify(opts.body) : opts.rawBody,
    credentials: "same-origin",
    cache: "no-store",
    signal: opts.signal,
  });

  if (res.status === 401 && opts.retry !== false && !path.startsWith("/auth/")) {
    if (await refreshSession()) return api<T>(path, { ...opts, retry: false });
    sessionEnded();
    throw new ApiError(401, "session_ended", "Your session has ended. Please sign in again.");
  }
  if (res.status === 204) return undefined as T;

  const data = await res.json().catch(() => null);
  if (!res.ok) {
    const e = data?.error ?? {};
    throw new ApiError(res.status, e.code ?? "error", e.message ?? "The request failed. Please try again.", e.fields, e.details);
  }
  return data as T;
}

/** Voucher writes need the year chosen on screen. Masters and settings do not. */
export function needsWorkingYear(path: string) {
  if (/\/(manufacturing\/boms|hr\/leave\/types)(\/|$|\?)/.test(path)) return false;
  return /\/(sales\/invoices|sales\/credit-notes|sales\/quotations|sales\/orders|purchase\/bills|purchase\/debit-notes|purchase\/orders|purchase\/receipts|finance\/journals|finance\/payments|finance\/receipts|finance\/allocations|inventory\/adjustments|inventory\/transfers|payroll\/runs|pos\/|manufacturing\/|hr\/attendance|hr\/leave)/.test(
    path,
  );
}

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) return err.message;
  if (err instanceof TypeError) return "Cannot reach the server. Check your connection and try again.";
  return "Something went wrong. Please try again.";
}

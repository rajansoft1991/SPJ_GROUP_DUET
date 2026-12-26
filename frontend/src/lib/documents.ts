"use client";

import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useCallback } from "react";
import { api, ApiError } from "./api";
import { workingFiscalYear } from "./fiscal-year";
import { useCompany } from "@/components/shell/context";

// What the document modules (sales, purchase) share: GST states, money maths done exactly as the
// server does it, and the data hooks for a module's API.

export type Address = {
  line1: string;
  line2: string;
  city: string;
  postalCode: string;
};

export type DocumentStatus = "draft" | "posted" | "cancelled";

export const STATUS_LABEL: Record<DocumentStatus, string> = {
  draft: "Draft",
  posted: "Approved",
  cancelled: "Cancelled",
};

/** How much of an approved invoice or bill has been settled by receipts or payments; empty for drafts. */
export type PaymentStatus = "" | "unpaid" | "partly_paid" | "paid";

export const PAYMENT_STATUS_LABEL: Record<
  Exclude<PaymentStatus, "">,
  string
> = { unpaid: "Unpaid", partly_paid: "Part paid", paid: "Paid" };

/** An approved receipt or payment, as shown on the invoice or bill it settles. */
export type Settlement = {
  id: string;
  number: string;
  date: string;
  mode: "transfer" | "upi" | "cheque" | "cash" | "card";
  amount: string;
};

export type DocumentModule =
  | "sales"
  | "purchase"
  | "inventory"
  | "finance"
  | "reports"
  | "hr"
  | "payroll"
  | "manufacturing"
  | "pos";

export type State = { code: string; name: string };

/** GST state codes, as on a GSTIN. 96 is for exports. Same list as the server. */
export const STATES: State[] = [
  ["01", "Jammu and Kashmir"],
  ["02", "Himachal Pradesh"],
  ["03", "Punjab"],
  ["04", "Chandigarh"],
  ["05", "Uttarakhand"],
  ["06", "Haryana"],
  ["07", "Delhi"],
  ["08", "Rajasthan"],
  ["09", "Uttar Pradesh"],
  ["10", "Bihar"],
  ["11", "Sikkim"],
  ["12", "Arunachal Pradesh"],
  ["13", "Nagaland"],
  ["14", "Manipur"],
  ["15", "Mizoram"],
  ["16", "Tripura"],
  ["17", "Meghalaya"],
  ["18", "Assam"],
  ["19", "West Bengal"],
  ["20", "Jharkhand"],
  ["21", "Odisha"],
  ["22", "Chhattisgarh"],
  ["23", "Madhya Pradesh"],
  ["24", "Gujarat"],
  ["26", "Dadra and Nagar Haveli and Daman and Diu"],
  ["27", "Maharashtra"],
  ["29", "Karnataka"],
  ["30", "Goa"],
  ["31", "Lakshadweep"],
  ["32", "Kerala"],
  ["33", "Tamil Nadu"],
  ["34", "Puducherry"],
  ["35", "Andaman and Nicobar Islands"],
  ["36", "Telangana"],
  ["37", "Andhra Pradesh"],
  ["38", "Ladakh"],
  ["97", "Other territory"],
  ["96", "Outside India (export)"],
].map(([code, name]) => ({ code, name }));

export const stateName = (code: string) =>
  STATES.find((s) => s.code === code)?.name ?? "";

/** A customer or supplier read from an import file. */
export type ImportedParty = {
  row: number;
  code: string;
  name: string;
  gstin: string;
  state: string;
  creditDays: number;
  id?: string;
};

// ---------- Data hooks ----------

export type QueryOpts = {
  enabled?: boolean;
  keepPrevious?: boolean;
  /**
   * Not tied to the working branch: no X-Branch-ID is sent and the cache key leaves it out, so
   * changing the working branch neither refetches nor unmounts what depends on it. Entry forms
   * use this for their options, the document they edit and its source: an open entry keeps its
   * own branch whatever the top bar says, and the server checks the entry's own branch.
   */
  anyBranch?: boolean;
};

export type CallOpts = {
  /** Sends no working branch: the server checks the branch named in the request itself. */
  anyBranch?: boolean;
};

/** Reads an endpoint of a document module of the current company, in the working branch. */
export function useModuleQuery<T>(
  module: DocumentModule,
  path: string,
  opts: QueryOpts = {},
) {
  const { companyId, branchId: working } = useCompany();
  const branchId = opts.anyBranch ? null : working;
  return useQuery({
    queryKey: [
      module,
      companyId,
      opts.anyBranch ? "any-branch" : branchId,
      path,
    ],
    queryFn: ({ signal }) =>
      api<T>(`/c/${companyId}/${module}/${path}`, { signal, branchId }),
    enabled: opts.enabled ?? true,
    placeholderData: opts.keepPrevious ? keepPreviousData : undefined,
    retry: (n, err) => !(err instanceof ApiError && err.status < 500) && n < 2,
  });
}

/** Calls an endpoint of a document module and, on success, refreshes every query of that module. */
export function useModuleCall(module: DocumentModule, opts: CallOpts = {}) {
  const { companyId, branchId: working } = useCompany();
  const branchId = opts.anyBranch ? null : working;
  const qc = useQueryClient();
  const call = useCallback(
    <T>(
      path: string,
      method: "POST" | "PUT" | "DELETE",
      body?: unknown,
      headers?: Record<string, string>,
    ) =>
      api<T>(`/c/${companyId}/${module}/${path}`, {
        method,
        body,
        branchId,
        headers,
      }),
    [companyId, branchId, module],
  );
  const refresh = useCallback(
    () => qc.invalidateQueries({ queryKey: [module, companyId] }),
    [qc, companyId, module],
  );
  return { call, refresh };
}

// ---------- Money ----------
// Amounts are worked out in whole paise with BigInt, exactly as the server does, so a form shows
// the totals the document will be saved with.

const N = (v: number | string) => BigInt(v);

/** Reads "1,450.5" at a scale (2 for money) into an integer, or null when it is not a valid amount. */
export function parseFixed(s: string, scale: number): bigint | null {
  const t = s.replaceAll(",", "").trim();
  if (t === "" || t === ".") return null;
  const [whole0, frac = "", extra] = t.split(".");
  if (extra !== undefined || frac.length > scale) return null;
  const whole = whole0 === "" ? "0" : whole0;
  if (whole.length > 13 || !/^\d+$/.test(whole) || !/^\d*$/.test(frac))
    return null;
  return N(whole + frac.padEnd(scale, "0"));
}

export function formatFixed(v: bigint, scale: number) {
  const neg = v < N(0);
  const s = (neg ? -v : v).toString().padStart(scale + 1, "0");
  const out = scale ? `${s.slice(0, -scale)}.${s.slice(-scale)}` : s;
  return neg ? `-${out}` : out;
}

export function mulDiv(a: bigint, b: bigint, c: bigint, d: bigint) {
  const n = a * b * c;
  let q = n / d;
  const r = n % d;
  if ((r < N(0) ? -r : r) * N(2) >= (d < N(0) ? -d : d))
    q += n < N(0) ? N(-1) : N(1);
  return q;
}

export type LineAmounts = {
  taxable: bigint;
  cgst: bigint;
  sgst: bigint;
  igst: bigint;
  total: bigint;
};

/** GST began in India on 1 July 2017. Earlier document dates are VAT, or CST to another state. */
export const GST_START = "2017-07-01";

export function usesGST(date: string | null | undefined) {
  return !date || date >= GST_START;
}

/** qty in thousandths, rate in paise, discount and GST rate in hundredths of a percent. */
export function computeLine(
  qty: bigint,
  rate: bigint,
  discount: bigint,
  gst: bigint,
  intra: boolean,
): LineAmounts {
  return computeLineOn(GST_START, qty, rate, discount, gst, intra);
}

/** Same maths as the server: VAT before 1 July 2017, GST from that day. */
export function computeLineOn(
  date: string,
  qty: bigint,
  rate: bigint,
  discount: bigint,
  gst: bigint,
  intra: boolean,
): LineAmounts {
  const taxable = mulDiv(qty, rate, N(10000) - discount, N(1000 * 10000));
  const zero = N(0);
  if (!usesGST(date)) {
    const tax = mulDiv(taxable, gst, N(1), N(10000));
    return intra
      ? { taxable, cgst: tax, sgst: zero, igst: zero, total: taxable + tax }
      : { taxable, cgst: zero, sgst: zero, igst: tax, total: taxable + tax };
  }
  const cgst = intra ? mulDiv(taxable, gst, N(1), N(20000)) : zero;
  const igst = intra ? zero : mulDiv(taxable, gst, N(1), N(10000));
  return {
    taxable,
    cgst,
    sgst: cgst,
    igst,
    total: taxable + cgst + cgst + igst,
  };
}

export function taxLabel(date: string | null | undefined, intra: boolean) {
  if (usesGST(date)) return intra ? "CGST + SGST" : "IGST";
  return intra ? "VAT" : "CST";
}

export function taxRateHeading(date: string | null | undefined) {
  return usesGST(date) ? "GST" : "Tax";
}

export function withTaxHeading(date: string | null | undefined) {
  return usesGST(date) ? "With GST" : "With tax";
}

/**
 * Adds up the lines and rounds the total to the rupee. Under reverse charge the buyer pays the GST
 * to the government, so it is recorded but left out of what is owed to the supplier.
 */
export function computeTotals(lines: LineAmounts[], reverseCharge = false) {
  const sum = (k: keyof LineAmounts) => lines.reduce((a, l) => a + l[k], N(0));
  const subtotal = sum("taxable"),
    cgst = sum("cgst"),
    sgst = sum("sgst"),
    igst = sum("igst");
  const gross = reverseCharge ? subtotal : subtotal + cgst + sgst + igst;
  const total = mulDiv(gross, N(1), N(1), N(100)) * N(100);
  return { subtotal, cgst, sgst, igst, roundOff: total - gross, total };
}

/** "1234567.5" → "12,34,567.50": Indian digit grouping, two decimals. */
export function formatAmount(value: string | bigint | null | undefined) {
  if (value === null || value === undefined || value === "") return "—";
  let s = typeof value === "bigint" ? formatFixed(value, 2) : value;
  const neg = s.startsWith("-");
  if (neg) s = s.slice(1);
  const [whole, frac = ""] = s.split(".");
  const last3 = whole.slice(-3);
  const rest = whole.slice(0, -3).replace(/\B(?=(\d{2})+(?!\d))/g, ",");
  return `${neg ? "-" : ""}${rest ? `${rest},` : ""}${last3}.${frac.padEnd(2, "0").slice(0, 2)}`;
}

/** Trims trailing zeros for display: "2.000" → "2", "18.00" → "18", "7.50" → "7.5". */
export function trimZeros(s: string) {
  return s.includes(".") ? s.replace(/\.?0+$/, "") : s;
}

const ONES = [
  "",
  "One",
  "Two",
  "Three",
  "Four",
  "Five",
  "Six",
  "Seven",
  "Eight",
  "Nine",
  "Ten",
  "Eleven",
  "Twelve",
  "Thirteen",
  "Fourteen",
  "Fifteen",
  "Sixteen",
  "Seventeen",
  "Eighteen",
  "Nineteen",
];
const TENS = [
  "",
  "",
  "Twenty",
  "Thirty",
  "Forty",
  "Fifty",
  "Sixty",
  "Seventy",
  "Eighty",
  "Ninety",
];

function upTo99(n: number) {
  return n < 20
    ? ONES[n]
    : `${TENS[Math.floor(n / 10)]}${n % 10 ? `-${ONES[n % 10]}` : ""}`;
}

function upTo999(n: number) {
  const h = Math.floor(n / 100),
    r = n % 100;
  return [h ? `${ONES[h]} Hundred` : "", r ? upTo99(r) : ""]
    .filter(Boolean)
    .join(" ");
}

function indianWords(n: bigint): string {
  if (n === N(0)) return "Zero";
  const parts: string[] = [];
  const crore = n / N(10000000);
  let rest = Number(n % N(10000000));
  if (crore > N(0)) parts.push(`${indianWords(crore)} Crore`);
  const lakh = Math.floor(rest / 100000);
  rest %= 100000;
  if (lakh) parts.push(`${upTo99(lakh)} Lakh`);
  const thousand = Math.floor(rest / 1000);
  rest %= 1000;
  if (thousand) parts.push(`${upTo99(thousand)} Thousand`);
  if (rest) parts.push(upTo999(rest));
  return parts.join(" ");
}

/** "3776.00" → "Rupees Three Thousand Seven Hundred Seventy-Six only", as printed on Indian invoices. */
export function amountInWords(amount: string) {
  const paise = parseFixed(amount.replace("-", ""), 2) ?? N(0);
  const rupees = paise / N(100),
    p = Number(paise % N(100));
  return `Rupees ${indianWords(rupees)}${p ? ` and ${upTo99(p)} Paise` : ""} only`;
}

/** Saves a file the API returns, such as a CSV export. */
export async function downloadFile(
  path: string,
  branchId: string | null,
  retried = false,
) {
  const headers: Record<string, string> = {
    "X-Requested-With": "XMLHttpRequest",
  };
  if (branchId) headers["X-Branch-ID"] = branchId;
  const fy = workingFiscalYear();
  if (fy) headers["X-Fiscal-Year"] = fy;
  const res = await fetch(`/api/v1${path}`, {
    headers,
    credentials: "same-origin",
    cache: "no-store",
  });
  if (res.status === 401 && !retried) {
    const { refreshSession } = await import("@/lib/api");
    if (await refreshSession()) return downloadFile(path, branchId, true);
  }
  if (!res.ok) {
    const data = await res.json().catch(() => null);
    throw new ApiError(
      res.status,
      data?.error?.code ?? "error",
      data?.error?.message ?? "The download failed. Please try again.",
    );
  }
  const name =
    /filename="([^"]+)"/.exec(
      res.headers.get("Content-Disposition") ?? "",
    )?.[1] ?? "export.csv";
  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** DUET-FIX 11: one unit's total quantity on a document, exact to three decimals. */
export type UnitQty = { unit: string; qty: string };

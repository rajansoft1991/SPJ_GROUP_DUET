/**
 * T40: the group's dated GST and TDS references, resolved on a document's date. The server checks
 * the same rules again when the document is saved.
 */
export type TaxRule = {
  id: string;
  kind: "gst_rate" | "gst_hsn" | "tds_section";
  code: string;
  rate: string;
  threshold?: string;
  effectiveFrom: string;
  effectiveTo: string | null;
  source: string;
  inactive?: boolean;
};

const GST_START = "2017-07-01";
const on = (r: TaxRule, date: string) => r.effectiveFrom <= date && (!r.effectiveTo || r.effectiveTo >= date);

function find(rules: TaxRule[] | undefined, kind: TaxRule["kind"], code: string, date: string): { rule?: TaxRule; problem?: string } {
  const hits = (rules ?? []).filter((r) => r.kind === kind && r.code === code && on(r, date));
  if (hits.length > 1) return { problem: `More than one dated tax reference applies to ${code} on ${date}.` };
  if (hits[0]?.inactive) return { problem: `The dated tax reference for ${code} belongs to an inactive entry.` };
  return { rule: hits[0] };
}

/** Whether a GST slab may be used on a date. */
export function slabInEffect(rules: TaxRule[] | undefined, rate: string, date: string): boolean {
  if (!date || date < GST_START) return true;
  const windows = (rules ?? []).filter((r) => r.kind === "gst_rate" && r.code === rate);
  if (windows.length === 0 || windows.every((r) => r.effectiveFrom > date)) return true;
  return !!find(rules, "gst_rate", rate, date).rule;
}

/** The GST slabs offered on a date, always keeping the one a line already carries. */
export function slabsOn(rates: string[], rules: TaxRule[] | undefined, date: string, current: string): string[] {
  if (!rules?.length) return rates;
  return rates.filter((r) => r === current || slabInEffect(rules, r, date));
}

/** The dated default GST rate of an HSN or SAC code. */
export function hsnRule(rules: TaxRule[] | undefined, hsn: string, date: string): { rule?: TaxRule; problem?: string } {
  if (!rules?.length || !hsn.trim() || !date || date < GST_START) return {};
  const hit = find(rules, "gst_hsn", hsn.trim(), date);
  if (hit.rule && !slabInEffect(rules, hit.rule.rate, date)) return { problem: `The dated rate for HSN/SAC ${hsn} is not in effect on ${date}.` };
  return hit;
}

/** The GST rate a newly picked item starts with. */
export function defaultGST(rules: TaxRule[] | undefined, hsn: string, date: string, own: string): string {
  return hsnRule(rules, hsn, date).rule?.rate ?? own;
}

/** The dated TDS suggestion of a section. */
export function tdsRule(rules: TaxRule[] | undefined, section: string, date: string): { rule?: TaxRule; problem?: string } {
  if (!rules?.length || !section || !date) return {};
  return find(rules, "tds_section", section, date);
}

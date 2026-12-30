"use client";

import { hsnRule, type TaxRule } from "@/lib/tax-rules";

/** The dated HSN/SAC default under a line's GST rate, when the line carries another rate. */
export function TaxHint({ rules, hsn, date, rate, onUse }: { rules?: TaxRule[]; hsn: string; date: string; rate: string; onUse: (rate: string) => void }) {
  const { rule, problem } = hsnRule(rules, hsn, date);
  if (problem) return <p className="mt-1 text-[0.75rem] text-destructive">{problem}</p>;
  if (!rule || rule.rate === rate) return null;
  return (
    <button type="button" className="mt-1 text-left text-[0.75rem] text-primary underline" title={rule.source} onClick={() => onUse(rule.rate)}>
      Use dated {Number(rule.rate)}%
    </button>
  );
}

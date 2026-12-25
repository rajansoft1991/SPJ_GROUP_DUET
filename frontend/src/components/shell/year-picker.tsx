"use client";

import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import { loadFiscalYear, saveFiscalYear, setWorkingFiscalYear, type YearsResponse } from "@/lib/fiscal-year";
import { Select } from "@/components/ui/controls";
import { useCompany } from "./context";

/** Working financial year for lists. Entry dates are not limited to the chosen year. */
export function YearPicker() {
  const { companyId } = useCompany();
  return <YearPickerForCompany key={companyId} companyId={companyId} />;
}

function YearPickerForCompany({ companyId }: { companyId: string }) {
  const years = useQuery({
    queryKey: ["finance-years", companyId],
    queryFn: () => api<YearsResponse>(`/c/${companyId}/finance/years`),
  });
  const [chosen, setChosen] = useState<string | null>(null);
  const rows = years.data?.years;
  const remembered = loadFiscalYear(companyId);
  const open = rows?.find((y) => y.status === "open");
  const fallback = rows?.find((y) => y.fiscalYear === remembered) ?? open ?? rows?.[0];
  const fy = chosen && rows?.some((y) => y.fiscalYear === chosen) ? chosen : (fallback?.fiscalYear ?? "");

  useEffect(() => {
    setWorkingFiscalYear(fy || null);
    if (fy) saveFiscalYear(companyId, fy);
  }, [companyId, fy]);

  if (!rows) return null;
  if (rows.length === 0) {
    return <span className="hidden text-xs text-muted-foreground md:inline">No financial year started</span>;
  }
  return (
    <label className="hidden items-center gap-1.5 text-xs text-muted-foreground md:flex">
      Year
      <Select
        aria-label="Working financial year"
        className="h-8 w-[7.5rem]"
        value={fy}
        onChange={(e) => setChosen(e.target.value)}
      >
        {rows.map((y) => (
          <option key={y.fiscalYear} value={y.fiscalYear}>
            {y.label}
            {y.status === "closed" ? " (closed)" : ""}
          </option>
        ))}
      </Select>
    </label>
  );
}

"use client";

import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import { loadFiscalYear, saveFiscalYear, setWorkingFiscalYear, type YearsResponse } from "@/lib/fiscal-year";
import { Select } from "@/components/ui/controls";
import { useCompany } from "./context";

/** Working financial year. Entry dates must fall in the chosen started year. */
export function YearPicker() {
  const { companyId } = useCompany();
  const years = useQuery({
    queryKey: ["finance-years", companyId],
    queryFn: () => api<YearsResponse>(`/c/${companyId}/finance/years`),
  });
  const [fy, setFy] = useState<string>("");

  useEffect(() => {
    const rows = years.data?.years ?? [];
    if (!years.data) return;
    const remembered = loadFiscalYear(companyId);
    const open = rows.find((y) => y.status === "open");
    const pick = rows.find((y) => y.fiscalYear === remembered) ?? open ?? rows[0];
    const next = pick?.fiscalYear ?? "";
    setFy(next);
    setWorkingFiscalYear(next || null);
    if (next) saveFiscalYear(companyId, next);
  }, [companyId, years.data]);

  const rows = years.data?.years;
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
        onChange={(e) => {
          const next = e.target.value;
          setFy(next);
          setWorkingFiscalYear(next);
          saveFiscalYear(companyId, next);
        }}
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

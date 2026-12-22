"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { Download, Printer, X } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile } from "@/lib/documents";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/controls";
import { Card } from "@/components/ui/display";
import { Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { today } from "@/components/admin/shared";

export { formatDate, Loaded, ReportsPage, Segmented } from "@/components/finance/shared";

/** Filters kept in the address, so Back returns to the same report. */
export function useReportParams() {
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const set = (next: Record<string, string>) => {
    const p = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (v) p.set(k, v);
      else p.delete(k);
    }
    router.replace(`${pathname}${p.size ? `?${p}` : ""}`, { scroll: false });
  };
  return { get, set };
}

type Branch = { id: string; name: string };

/** Dates, branch, Clear, Print and Export above a report. */
export function ReportFilters({
  period,
  values,
  get,
  set,
  branches,
  canPrint,
  canDownload,
  exportPath,
  children,
}: {
  /** true: from and to; false: as of a date. */
  period: boolean;
  /** The dates the report was worked out for, shown when the address has none. */
  values: { from?: string; to?: string; asOf?: string };
  get: (k: string) => string;
  set: (next: Record<string, string>) => void;
  branches: Branch[];
  canPrint?: boolean;
  canDownload?: boolean;
  /** Path of the CSV export, below /c/{companyId}/. */
  exportPath: string;
  children?: React.ReactNode;
}) {
  const { companyId, branchId } = useCompany();
  const exportCsv = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/${exportPath}`, branchId),
    onError: (e) => toast.error(errorMessage(e)),
  });
  const filtered = !!(get("from") || get("to") || get("asOf") || get("branch"));
  return (
    <Card className="mb-6 flex flex-wrap items-center gap-2 p-4 print:hidden">
      <ReportScope get={get} branches={branches} />
      {children}
      {period ? (
        <>
          <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
            From
            <Input type="date" className="h-9 w-[9.5rem]" max={today()} value={get("from") || values.from || ""} onChange={(e) => set({ from: e.target.value })} />
          </label>
          <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
            to
            <Input type="date" className="h-9 w-[9.5rem]" max={today()} value={get("to") || values.to || ""} onChange={(e) => set({ to: e.target.value })} />
          </label>
        </>
      ) : (
        <label className="flex items-center gap-2 text-[0.8125rem] text-muted-foreground">
          As of
          <Input type="date" className="h-9 w-[9.5rem]" max={today()} value={get("asOf") || values.asOf || ""} onChange={(e) => set({ asOf: e.target.value })} />
        </label>
      )}
      {!branchId && branches.length > 1 && (
        <Select aria-label="Branch" className="w-44 [&_select]:h-9" value={get("branch")} onChange={(e) => set({ branch: e.target.value })}>
          <option value="">All branches</option>
          {branches.map((b) => (
            <option key={b.id} value={b.id}>
              {b.name}
            </option>
          ))}
        </Select>
      )}
      {filtered && (
        <Button variant="ghost" size="sm" onClick={() => set({ from: "", to: "", asOf: "", branch: "" })}>
          <X />
          Clear
        </Button>
      )}
      <div className="ml-auto flex gap-2">
        {canPrint && (
          <Button variant="outline" onClick={() => window.print()}>
            <Printer />
            Print
          </Button>
        )}
        {canDownload && (
          <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
            <Download />
            Export
          </Button>
        )}
      </div>
    </Card>
  );
}

/**
 * Says what a report covers, so a report is never read as limited to the working line of
 * business: reports follow the user's rights and the branch chosen, never the branch mapping
 * or the line of business (docs/OPERATIONAL_VIEWS.md, reporting).
 */
export function ReportScope({ get, branches }: { get: (k: string) => string; branches: Branch[] }) {
  const { company, branchId } = useCompany();
  const chosen = branchId ?? get("branch");
  const b = chosen ? (company.branches.find((x) => x.id === chosen) ?? branches.find((x) => x.id === chosen)) : undefined;
  const where = b ? b.name : company.allBranches ? "All branches" : "All the branches you can see";
  return (
    <p data-testid="report-scope" className="basis-full text-xs text-muted-foreground">
      Covers: {where}. Every line of business is included; reports are not limited by the working line of business.
    </p>
  );
}

/** The name of the branch a report covers. */
export function useBranchName(get: (k: string) => string, branches: Branch[] | undefined) {
  const { company, branchId } = useCompany();
  if (branchId) return company.branches.find((b) => b.id === branchId)?.name ?? "";
  if (get("branch")) return branches?.find((b) => b.id === get("branch"))?.name ?? "";
  return "All branches";
}

const subscribe = () => () => {};

/** What window.print() prints: the report on a plain page, with the company's name on top. */
export function PrintCopy({ title, subtitle, children }: { title: string; subtitle: string; children: React.ReactNode }) {
  const { company } = useCompany();
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);
  if (!inBrowser) return null;
  return createPortal(
    <div data-print-root>
      <article className="bg-white p-[10mm] font-sans text-[9.5pt] text-neutral-900">
        <h1 className="text-[14pt] font-bold">{company.name}</h1>
        <p className="mb-3 text-neutral-700">
          {title} · {subtitle}
        </p>
        {children}
        <p className="mt-4 text-[8pt] text-neutral-500">Computer-generated report.</p>
      </article>
    </div>,
    document.body,
  );
}

export const tableCls = (print: boolean) => cn("w-full text-sm", print ? "border-collapse text-[9pt]" : "min-w-[40rem]");
export const thCls = "px-3 py-2.5 font-medium";
export const numCls = "px-3 py-2 text-right tabular-nums whitespace-nowrap";

export function Empty({ children }: { children: React.ReactNode }) {
  return <p className="px-5 py-10 text-center text-sm text-muted-foreground">{children}</p>;
}

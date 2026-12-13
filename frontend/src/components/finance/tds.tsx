"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useMutation } from "@tanstack/react-query";
import { Download, Percent } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile, formatAmount, rupees, useFinance, type TDSResponse } from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { EmptyState, Select, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { FinancePage, formatDate, Loaded } from "./shared";

/** Approved payments with tax deducted at source in a period, by section: what challans and the quarterly return are made from. */
export function TDSView() {
  const { companyId, href } = useCompany();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const setParams = (next: Record<string, string>) => {
    const p = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (v) p.set(k, v);
      else p.delete(k);
    }
    router.replace(`${pathname}${p.size ? `?${p}` : ""}`, { scroll: false });
  };
  const query = new URLSearchParams({ from: get("from"), to: get("to"), section: get("section") });
  const res = useFinance<TDSResponse>(`tds?${query}`, { keepPrevious: true });

  const exportCsv = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/finance/tds/export?from=${res.data?.from}&to=${res.data?.to}&section=${get("section")}`, null),
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <FinancePage
      resource="finance.payment"
      title="TDS register"
      description="Tax deducted at source on approved payments to suppliers. Deposit each month's total by the 7th of the next month, and file the quarterly return from it."
      actions={
        res.data?.can.download && (
          <Button variant="outline" loading={exportCsv.isPending} onClick={() => exportCsv.mutate()}>
            <Download />
            Export CSV
          </Button>
        )
      }
    >
      <Loaded query={res} rows={6}>
        {(d) => (
          <div className={cn("space-y-6", res.isPlaceholderData && "opacity-60 transition-opacity")}>
            <div className="flex flex-wrap items-end gap-3">
              <Field label="From" htmlFor="tds-from">
                <Input id="tds-from" type="date" className="w-44" value={d.from} onChange={(e) => setParams({ from: e.target.value })} />
              </Field>
              <Field label="To" htmlFor="tds-to">
                <Input id="tds-to" type="date" className="w-44" value={d.to} onChange={(e) => setParams({ to: e.target.value })} />
              </Field>
              <Field label="Section" htmlFor="tds-section">
                <Select id="tds-section" className="w-64" value={get("section")} onChange={(e) => setParams({ section: e.target.value })}>
                  <option value="">All sections</option>
                  {d.sections.map((s) => (
                    <option key={s.code} value={s.code}>
                      {s.label}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>

            {d.rows.length === 0 ? (
              <Card>
                <EmptyState icon={<Percent />} title="No tax deducted in this period">
                  Choose the TDS section on a payment to a supplier to keep the tax back.
                </EmptyState>
              </Card>
            ) : (
              <>
                <Card>
                  <CardHeader title={`${rupees(d.total)} deducted`} description="By section, for the challans." />
                  <CardBody className="p-0">
                    <Table>
                      <THead>
                        <TR>
                          <TH>Section</TH>
                          <TH className="text-right">Payments</TH>
                          <TH className="text-right">Worked out on</TH>
                          <TH className="text-right">TDS</TH>
                        </TR>
                      </THead>
                      <tbody>
                        {d.totals.map((t) => (
                          <TR key={t.section}>
                            <TD>
                              {t.label}
                              {t.noPan > 0 && (
                                <Badge tone="warning" className="ml-2">
                                  {t.noPan} without PAN
                                </Badge>
                              )}
                            </TD>
                            <TD className="text-right tabular-nums">{t.payments}</TD>
                            <TD className="text-right tabular-nums">{formatAmount(t.base)}</TD>
                            <TD className="text-right font-medium tabular-nums">{formatAmount(t.tds)}</TD>
                          </TR>
                        ))}
                      </tbody>
                    </Table>
                  </CardBody>
                </Card>
                <Card>
                  <CardBody className="overflow-x-auto p-0">
                    <Table>
                      <THead>
                        <TR>
                          <TH>Payment</TH>
                          <TH>Date</TH>
                          <TH>Supplier</TH>
                          <TH>PAN</TH>
                          <TH>Section</TH>
                          <TH className="text-right">Worked out on</TH>
                          <TH className="text-right">Rate</TH>
                          <TH className="text-right">TDS</TH>
                          <TH className="text-right">Paid</TH>
                        </TR>
                      </THead>
                      <tbody>
                        {d.rows.map((r) => (
                          <TR key={r.paymentId}>
                            <TD className="whitespace-nowrap">
                              <Link className="font-medium hover:underline" href={href(`finance/payments/${r.paymentId}`)}>
                                {r.number}
                              </Link>
                              <div className="text-xs text-muted-foreground">{r.branch}</div>
                            </TD>
                            <TD className="whitespace-nowrap">{formatDate(r.date)}</TD>
                            <TD>{r.supplier}</TD>
                            <TD className="whitespace-nowrap">{r.pan || <Badge tone="warning">No PAN</Badge>}</TD>
                            <TD>{r.label}</TD>
                            <TD className="text-right tabular-nums">{formatAmount(r.base)}</TD>
                            <TD className="text-right tabular-nums">{r.rate}%</TD>
                            <TD className="text-right font-medium tabular-nums">{formatAmount(r.tds)}</TD>
                            <TD className="text-right tabular-nums">{formatAmount(r.paid)}</TD>
                          </TR>
                        ))}
                      </tbody>
                    </Table>
                  </CardBody>
                </Card>
              </>
            )}
          </div>
        )}
      </Loaded>
    </FinancePage>
  );
}

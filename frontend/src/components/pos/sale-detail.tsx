"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Ban, BookOpen, Printer, Undo2 } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import { formatAmount, formatFixed, RETURN_STATUS_LABEL, SALE_STATUS_LABEL, SALE_TONE, stateName, sumMoney, trimZeros, usePOS, usePOSCall, type ReturnsResponse, type SaleResponse } from "@/lib/pos";
import { taxLabel, taxRateHeading, usesGST } from "@/lib/documents";
import { formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { FormDialog, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { fieldErrors, formatDate, Info, Loaded, payments, POSPage } from "./shared";
import { ReturnDialog } from "./return-dialog";
import { EInvoiceCard } from "@/components/einvoice/panel";

export function SaleDetailView({ saleId }: { saleId: string }) {
  const q = usePOS<SaleResponse>(`sales/${saleId}`);
  return (
    <POSPage resource="pos.sale" title={q.data?.sale.number ?? "Counter sale"} bare>
      <Loaded query={q} rows={8}>
        {(d) => <Detail data={d} />}
      </Loaded>
    </POSPage>
  );
}

function Detail({ data }: { data: SaleResponse }) {
  const { sale: s, lines, can: allowed } = data;
  const { href, perms } = useCompany();
  const { call, refresh } = usePOSCall();
  const [cancelling, setCancelling] = useState(false);
  const [reason, setReason] = useState("");
  const [returning, setReturning] = useState(false);
  const router = useRouter();
  const returns = usePOS<ReturnsResponse>(`returns?sale=${s.id}`, { enabled: Number(s.returned) > 0 });
  const inter = s.inter;
  const cancel = useMutation({
    mutationFn: () => call<void>(`sales/${s.id}/cancel`, "POST", { reason }),
    onSuccess: () => {
      toast.success(`Bill ${s.number} cancelled.`);
      setCancelling(false);
      refresh();
    },
  });
  const cancelErrors = fieldErrors(cancel.error);

  return (
    <>
      <PageHeader
        title={s.number}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <Badge tone={SALE_TONE[s.status]}>{SALE_STATUS_LABEL[s.status]}</Badge>
            <span>
              {s.branch} · {formatDateTime(s.createdAt)} · {s.createdBy}
            </span>
          </span>
        }
        crumbs={[{ label: "Point of sale" }, { label: "POS sales", href: href("pos/sales") }, { label: s.number }]}
        actions={
          <>
            {allowed.return && (
              <Button variant="outline" onClick={() => setReturning(true)}>
                <Undo2 />
                Take goods back
              </Button>
            )}
            {allowed.cancel && (
              <Button variant="outline" onClick={() => setCancelling(true)}>
                <Ban />
                Cancel bill
              </Button>
            )}
            {allowed.print && (
              <Link href={href(`pos/sales/${s.id}/print`)} className={buttonClass()}>
                <Printer />
                Print receipt
              </Link>
            )}
          </>
        }
      />
      {s.status === "cancelled" && (
        <Alert tone="error" title={`Cancelled ${s.cancelledAt ? formatDateTime(s.cancelledAt) : ""}${s.cancelledBy ? ` by ${s.cancelledBy}` : ""}`} className="mb-6">
          {s.cancelReason} The goods went back into stock and the accounting entry was reversed.
        </Alert>
      )}
      {s.status === "posted" && !s.sessionOpen && (
        <Alert className="mb-6">Its cash session is closed, so this bill can no longer be cancelled. If the customer brings goods back, choose Take goods back: the refund is paid from a session open now.</Alert>
      )}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <dl className="grid gap-x-6 gap-y-3 border-b p-5 text-sm sm:grid-cols-2 lg:grid-cols-4">
            <Info label="Customer" value={s.customerName || "Walk-in"} />
            <Info label="Mobile" value={s.customerPhone || "—"} />
            {s.customerGstin && <Info label="Buyer's GSTIN" value={s.customerGstin} />}
            <Info label="Place of supply" value={`${stateName(s.placeOfSupply) || s.placeOfSupply}${inter ? ` (${taxLabel(s.date, false)})` : ""}`} />
            <Info label="Date" value={formatDate(s.date)} />
            <Info
              label="Session"
              value={
                <Link href={href(`pos/sessions/${s.sessionId}`)} className="text-primary hover:underline">
                  {s.sessionNo}
                </Link>
              }
            />
              {s.customerSnapshot && (
                <div className="sm:col-span-2 lg:col-span-4">
                  <dt className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Saved party details</dt>
                  <dd className="mt-0.5">
                    {[s.customerSnapshot.address?.line1, s.customerSnapshot.address?.line2, s.customerSnapshot.address?.city, s.customerSnapshot.address?.postalCode].filter(Boolean).join(", ")}
                    <PartySnapshot party={s.customerSnapshot} />
                  </dd>
                </div>
              )}
          </dl>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[44rem] text-sm">
              <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="w-8 px-4 py-2.5 font-medium">#</th>
                  <th className="px-2 py-2.5 font-medium">Item</th>
                  <th className="px-2 py-2.5 text-right font-medium">Qty</th>
                  <th className="px-2 py-2.5 text-right font-medium">Price</th>
                  <th className="px-2 py-2.5 text-right font-medium">Disc</th>
                  <th className="px-2 py-2.5 text-right font-medium">Taxable</th>
                  <th className="px-2 py-2.5 text-right font-medium">{taxRateHeading(s.date)}</th>
                  <th className="px-4 py-2.5 text-right font-medium">Amount</th>
                </tr>
              </thead>
              <tbody>
                {lines.map((l) => (
                  <tr key={l.lineNo} className="border-t align-top">
                    <td className="px-4 py-3 text-muted-foreground tabular-nums">{l.lineNo}</td>
                    <td className="px-2 py-3">
                      {l.name}
                      <div className="text-[0.75rem] text-muted-foreground">
                        <code>{l.code}</code> · HSN {l.hsn || "—"}
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums">
                      {l.qty} <span className="text-muted-foreground">{l.unit}</span>
                    </td>
                    <td className="px-2 py-3 text-right tabular-nums">{formatAmount(l.price)}</td>
                    <td className="px-2 py-3 text-right tabular-nums">{l.discountPct === "0" ? "—" : `${l.discountPct}%`}</td>
                    <td className="px-2 py-3 text-right tabular-nums">{formatAmount(l.taxable)}</td>
                    <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums">
                      {formatAmount(formatFixed(sumMoney([l.cgst, l.sgst, l.igst]), 2))}
                      <div className="text-[0.75rem] text-muted-foreground">{trimZeros(l.gstRate)}%</div>
                    </td>
                    <td className="px-4 py-3 text-right tabular-nums">
                      {formatAmount(l.total)}
                      {Number(l.returned) > 0 && <div className="text-[0.75rem] text-warning">{trimZeros(l.returned)} returned</div>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
        <div className="space-y-6">
          <Card className="h-fit">
            <CardHeader title="Bill total" />
            <CardBody>
              <dl className="space-y-1.5 text-sm">
                <Line label="Taxable value" value={s.subtotal} />
                {inter ? (
                  <Line label={taxLabel(s.date, false)} value={s.igst} />
                ) : usesGST(s.date) ? (
                  <>
                    <Line label="CGST" value={s.cgst} />
                    <Line label="SGST" value={s.sgst} />
                  </>
                ) : (
                  <Line label="VAT" value={s.cgst} />
                )}
                {Number(s.roundOff) !== 0 && <Line label="Round off" value={s.roundOff} />}
                <div className="flex justify-between border-t pt-2 text-base font-semibold">
                  <dt>Total</dt>
                  <dd className="tabular-nums">₹{formatAmount(s.total)}</dd>
                </div>
                {Number(s.returned) > 0 && (
                  <div className="flex justify-between text-muted-foreground">
                    <dt>Paid back on returns</dt>
                    <dd className="tabular-nums">₹{formatAmount(s.returned)}</dd>
                  </div>
                )}
                <div className="pt-2 text-[0.8125rem] text-muted-foreground">
                  <p>Paid by {payments(s, formatAmount)}</p>
                  {Number(s.cash) > 0 && (
                    <p>
                      Cash handed over ₹{formatAmount(s.tendered)}, change ₹{formatAmount(s.change)}
                    </p>
                  )}
                  {s.paymentRef && <p>Reference {s.paymentRef}</p>}
                  <p className="mt-2">{s.printCount === 0 ? "Receipt not printed yet." : `Receipt printed ${s.printCount} time${s.printCount === 1 ? "" : "s"}.`}</p>
                </div>
              </dl>
              {data.entryId && can(perms, "finance.journal", "VIEW", null) && (
                <Link href={href(`finance/journals/${data.entryId}`)} className={buttonClass("outline", "sm", "mt-4")}>
                  <BookOpen />
                  Journal entry
                </Link>
              )}
            </CardBody>
          </Card>
          {s.customerGstin && <EInvoiceCard kind="pos-sale" docId={s.id} />}
          {(returns.data?.returns.length ?? 0) > 0 && (
            <Card className="h-fit">
              <CardHeader title="Goods taken back" />
              <CardBody>
                <ul className="space-y-2 text-sm">
                  {returns.data!.returns.map((x) => (
                    <li key={x.id} className="flex items-center justify-between gap-2">
                      <span>
                        <Link href={href(`pos/returns/${x.id}`)} className="text-primary hover:underline">
                          {x.number}
                        </Link>
                        <span className="block text-[0.75rem] text-muted-foreground">
                          {formatDateTime(x.createdAt)} · {RETURN_STATUS_LABEL[x.status]}
                        </span>
                      </span>
                      <span className={x.status === "cancelled" ? "tabular-nums text-muted-foreground line-through" : "tabular-nums"}>₹{formatAmount(x.total)}</span>
                    </li>
                  ))}
                </ul>
              </CardBody>
            </Card>
          )}
        </div>
      </div>
      {returning && (
        <ReturnDialog
          data={data}
          onClose={() => setReturning(false)}
          onDone={(id) => {
            setReturning(false);
            router.push(href(`pos/returns/${id}`));
          }}
        />
      )}

      <FormDialog
        open={cancelling}
        onOpenChange={(v) => {
          if (!v) {
            setCancelling(false);
            cancel.reset();
          }
        }}
        title={`Cancel ${s.number}?`}
        description="The goods go back into stock at the store and the accounting entry is reversed. The cash, UPI or card amount comes off the session. The bill number stays used."
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setCancelling(false)}>
              Keep it
            </Button>
            <Button variant="destructive" form="pos-cancel" type="submit" loading={cancel.isPending}>
              Cancel bill
            </Button>
          </>
        }
      >
        <form
          id="pos-cancel"
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            cancel.mutate();
          }}
        >
          {cancel.error && !cancelErrors.reason && <Alert tone="error">{errorMessage(cancel.error)}</Alert>}
          <Field label="Reason" htmlFor="pos-cancel-reason" error={cancelErrors.reason} hint="Kept in the audit log.">
            <Textarea id="pos-cancel-reason" autoFocus required minLength={3} maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} />
          </Field>
        </form>
      </FormDialog>
    </>
  );
}

function Line({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex justify-between text-muted-foreground">
      <dt>{label}</dt>
      <dd className="tabular-nums">{formatAmount(value)}</dd>
    </div>
  );
}

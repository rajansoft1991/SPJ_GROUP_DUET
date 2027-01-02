"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import { EInvoicePrintBlock } from "@/components/einvoice/print-block";
import { EWayBillPrintBlock } from "@/components/ewaybill/print-block";
import Link from "next/link";
import { useState, useSyncExternalStore } from "react";
import { createPortal, flushSync } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { ArrowLeft, Printer } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { amountInWords, formatAmount, taxLabel, taxRateHeading, trimZeros, usesGST, useSales, useSalesCall, type PrintResponse } from "@/lib/sales";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, SalesPage } from "./shared";

const subscribe = () => () => {};

/** Print preview of an invoice. The Print button counts an approved copy, then opens the browser's print dialog. */
export function InvoicePrintView({ invoiceId }: { invoiceId: string }) {
  const { href } = useCompany();
  const doc = useSales<PrintResponse>(`invoices/${invoiceId}/print`);
  const { call, refresh } = useSalesCall();
  const [copy, setCopy] = useState<number | null>(null);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);

  const print = useMutation({
    mutationFn: () => call<{ printCount: number }>(`invoices/${invoiceId}/print`, "POST"),
    onSuccess: ({ printCount }) => {
      flushSync(() => setCopy(printCount || null)); // on the page before the dialog takes its picture
      window.print();
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <SalesPage resource="sales.invoice" title={doc.data?.invoice.number ? `Print ${doc.data.invoice.number}` : "Print invoice"} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Link href={href(`sales/invoices/${invoiceId}`)} className={buttonClass("ghost", "sm")}>
          <ArrowLeft />
          Back to the invoice
        </Link>
        {doc.data && (
          <Button onClick={() => print.mutate()} loading={print.isPending}>
            <Printer />
            Print
          </Button>
        )}
      </div>
      <Loaded query={doc} rows={10}>
        {(d) => (
          <>
            {d.invoice.status !== "posted" && (
              <Alert className="mx-auto mb-4 max-w-[210mm]" title={d.invoice.status === "draft" ? "This is a draft" : "This invoice is cancelled"}>
                It prints marked as such{d.invoice.status === "draft" ? ", without a number" : ""}, and the copy is not counted.
              </Alert>
            )}
            <div className="mx-auto max-w-[210mm] overflow-x-auto rounded-sm shadow-lg ring-1 ring-black/5">
              <PaperInvoice d={d} copy={copy ?? (d.invoice.printCount ? d.invoice.printCount + 1 : 1)} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <PaperInvoice d={d} copy={copy ?? d.invoice.printCount} />
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </SalesPage>
  );
}

const addressLines = (a: Record<string, string> | undefined) =>
  [a?.line1, a?.line2, [a?.city, a?.postalCode].filter(Boolean).join(" "), a?.state].filter(Boolean).join(", ");

function PaperInvoice({ d, copy }: { d: PrintResponse; copy: number }) {
  const inv = d.invoice;
  const c = inv.customer;
  const intra = inv.supplyType === "intra";
  const posted = inv.status === "posted";
  const title = inv.status === "draft" ? "Draft — not a tax invoice" : inv.status === "cancelled" ? "Tax invoice — cancelled" : "Tax invoice";
  const th = "border border-neutral-400 px-1.5 py-1 font-semibold";
  const td = "border border-neutral-300 px-1.5 py-1 align-top";

  return (
    <article className="relative min-w-[190mm] bg-white p-[8mm] font-sans text-[9.5pt] leading-snug text-neutral-900">
      {!posted && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden" aria-hidden>
          <span className="-rotate-30 text-[64pt] font-bold uppercase tracking-widest text-neutral-200">
            {inv.status === "draft" ? "Draft" : "Cancelled"}
          </span>
        </div>
      )}
      <div className="relative">
        <header className="flex items-start justify-between gap-6 border-b-2 border-neutral-800 pb-3">
          <div className="min-w-0">
            <h1 className="text-[15pt] font-bold leading-tight">{d.company.legalName}</h1>
            <p className="mt-1 text-neutral-700">{addressLines(d.company.address)}</p>
            {d.company.gstin && (
              <p className="mt-0.5">
                GSTIN <span className="font-mono font-semibold">{d.company.gstin}</span>
              </p>
            )}
          </div>
          <div className="shrink-0 text-right">
            <p className="text-[13pt] font-bold uppercase tracking-wide">{title}</p>
            {posted && copy > 0 && <p className="mt-0.5 text-[8pt] text-neutral-600">{copy === 1 ? "Original" : `Copy ${copy}`}</p>}
          </div>
        </header>
        {d.einvoice && <EInvoicePrintBlock e={d.einvoice} />}
        {d.ewaybill && <EWayBillPrintBlock e={d.ewaybill} />}

        <section className="grid grid-cols-2 border-b border-neutral-300">
          <div className="border-r border-neutral-300 py-2 pr-3">
            <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Bill to</p>
            <p className="mt-0.5 font-semibold">{c.name}</p>
            <p className="text-neutral-700">{addressLines({ ...c.address, state: "" })}</p>
            <p className="text-neutral-700">
              State: {c.state}, code {c.stateCode}
            </p>
            <p>{c.gstin ? <>GSTIN <span className="font-mono font-semibold">{c.gstin}</span></> : "Unregistered"}</p>
            <PartySnapshot party={c} print />
          </div>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] content-start gap-x-3 gap-y-0.5 py-2 pl-3">
            <dt className="text-neutral-500">Invoice no.</dt>
            <dd className="font-semibold">{inv.number ?? "—"}</dd>
            <dt className="text-neutral-500">Invoice date</dt>
            <dd>{formatDate(inv.invoiceDate)}</dd>
            <dt className="text-neutral-500">Due date</dt>
            <dd>{formatDate(inv.dueDate)}</dd>
            <dt className="text-neutral-500">Place of supply</dt>
            <dd>
              {inv.placeOfSupplyName} ({inv.placeOfSupply})
            </dd>
            <dt className="text-neutral-500">Issued from</dt>
            <dd>
              {d.branch.name}
              {addressLines(d.branch.address) && <span className="block text-[8pt] text-neutral-600">{addressLines(d.branch.address)}</span>}
            </dd>
            {inv.reference && (
              <>
                <dt className="text-neutral-500">Reference</dt>
                <dd>{inv.reference}</dd>
              </>
            )}
          </dl>
        </section>

        <table className="mt-3 w-full border-collapse text-[8.5pt]">
          <thead className="bg-neutral-100">
            <tr>
              <th className={cn(th, "w-6")}>#</th>
              <th className={cn(th, "text-left")}>Description</th>
              <th className={th}>HSN/SAC</th>
              <th className={cn(th, "text-right")}>Qty</th>
              <th className={th}>Alt unit</th>
              <th className={cn(th, "text-right")}>Rate</th>
              <th className={cn(th, "text-right")}>Disc %</th>
              <th className={cn(th, "text-right")}>Taxable</th>
              <th className={cn(th, "text-right")}>{taxRateHeading(inv.invoiceDate)} %</th>
              {intra ? (
                usesGST(inv.invoiceDate) ? (
                  <>
                    <th className={cn(th, "text-right")}>CGST</th>
                    <th className={cn(th, "text-right")}>SGST</th>
                  </>
                ) : (
                  <th className={cn(th, "text-right")}>VAT</th>
                )
              ) : (
                <th className={cn(th, "text-right")}>{taxLabel(inv.invoiceDate, false)}</th>
              )}
              <th className={cn(th, "text-right")}>Amount</th>
            </tr>
          </thead>
          <tbody>
            {inv.lines.map((l, i) => (
              <tr key={i} className="break-inside-avoid">
                <td className={cn(td, "text-center")}>{i + 1}</td>
                <td className={td}>{l.description}</td>
                <td className={cn(td, "text-center font-mono")}>{l.hsn}</td>
                <td className={cn(td, "whitespace-nowrap text-right")}>
                  {trimZeros(l.quantity)} {l.unit}
                </td>
                <td className={cn(td, "text-center")}>{l.altUnit || "—"}</td>
                <td className={cn(td, "text-right")}>{formatAmount(l.rate)}</td>
                <td className={cn(td, "text-right")}>{Number(l.discountPct) ? trimZeros(l.discountPct) : "—"}</td>
                <td className={cn(td, "text-right")}>{formatAmount(l.taxable)}</td>
                <td className={cn(td, "text-right")}>{trimZeros(l.gstRate)}</td>
                {intra ? (
                  usesGST(inv.invoiceDate) ? (
                    <>
                      <td className={cn(td, "text-right")}>{formatAmount(l.cgst)}</td>
                      <td className={cn(td, "text-right")}>{formatAmount(l.sgst)}</td>
                    </>
                  ) : (
                    <td className={cn(td, "text-right")}>{formatAmount(l.cgst)}</td>
                  )
                ) : (
                  <td className={cn(td, "text-right")}>{formatAmount(l.igst)}</td>
                )}
                <td className={cn(td, "text-right font-semibold")}>{formatAmount(l.total)}</td>
              </tr>
            ))}
          </tbody>
        </table>

        <section className="mt-3 grid grid-cols-[minmax(0,1fr)_62mm] gap-6 break-inside-avoid">
          <div className="space-y-2">
            <div>
              <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Amount in words</p>
              <p className="font-medium">{amountInWords(inv.total)}</p>
            </div>
            {inv.notes && (
              <div>
                <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Notes</p>
                <p className="whitespace-pre-line text-neutral-700">{inv.notes}</p>
              </div>
            )}
            {inv.status === "cancelled" && inv.cancelReason && (
              <p className="font-semibold">
                Cancelled on {formatDate(inv.cancelledAt)}: {inv.cancelReason}
              </p>
            )}
          </div>
          <table className="w-full border-collapse self-start">
            <tbody>
              <Sum label="Taxable value" value={inv.subtotal} />
              {usesGST(inv.invoiceDate) && intra ? (
                <>
                  <Sum label="CGST" value={inv.cgst} />
                  <Sum label="SGST" value={inv.sgst} />
                </>
              ) : (
                <Sum label={taxLabel(inv.invoiceDate, intra)} value={intra ? inv.cgst : inv.igst} />
              )}
              <Sum label="Round off" value={inv.roundOff} />
              <tr className="border-t-2 border-neutral-800 text-[11pt] font-bold">
                <td className="py-1">Total</td>
                <td className="py-1 text-right">₹{formatAmount(inv.total)}</td>
              </tr>
            </tbody>
          </table>
        </section>

        <footer className="mt-10 flex items-end justify-between gap-6 break-inside-avoid">
          <p className="text-[8pt] text-neutral-500">
            {inv.placeOfSupply === "96" ? "Supply meant for export. " : ""}
            This is a computer-generated invoice.
          </p>
          <div className="text-center">
            <p className="font-semibold">For {d.company.legalName}</p>
            <div className="mt-12 border-t border-neutral-500 px-8 pt-1 text-[8pt] text-neutral-600">Authorised signatory</div>
          </div>
        </footer>
      </div>
    </article>
  );
}

function Sum({ label, value }: { label: string; value: string }) {
  return (
    <tr>
      <td className="py-0.5 text-neutral-600">{label}</td>
      <td className="py-0.5 text-right tabular-nums">{formatAmount(value)}</td>
    </tr>
  );
}

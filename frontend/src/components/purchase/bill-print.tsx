"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useState, useSyncExternalStore } from "react";
import { createPortal, flushSync } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { ArrowLeft, Printer } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { amountInWords, formatAmount, gstTotal, taxLabel, taxRateHeading, trimZeros, usesGST, usePurchase, usePurchaseCall, type BillPrint } from "@/lib/purchase";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, PurchasePage, supplierStateLabel } from "./shared";

const subscribe = () => () => {};

/** Print preview of a purchase voucher. The Print button counts an approved copy, then opens the browser's print dialog. */
export function BillPrintView({ billId }: { billId: string }) {
  const { href } = useCompany();
  const doc = usePurchase<BillPrint>(`bills/${billId}/print`);
  const { call, refresh } = usePurchaseCall();
  const [copy, setCopy] = useState<number | null>(null);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);

  const print = useMutation({
    mutationFn: () => call<{ printCount: number }>(`bills/${billId}/print`, "POST"),
    onSuccess: ({ printCount }) => {
      flushSync(() => setCopy(printCount || null)); // on the page before the dialog takes its picture
      window.print();
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <PurchasePage resource="purchase.bill" title={doc.data?.bill.number ? `Print ${doc.data.bill.number}` : "Print bill"} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Link href={href(`purchase/bills/${billId}`)} className={buttonClass("ghost", "sm")}>
          <ArrowLeft />
          Back to the bill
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
            {d.bill.status !== "posted" && (
              <Alert className="mx-auto mb-4 max-w-[210mm]" title={d.bill.status === "draft" ? "This is a draft" : "This bill is cancelled"}>
                It prints marked as such{d.bill.status === "draft" ? ", without a bill number" : ""}, and the copy is not counted.
              </Alert>
            )}
            <div className="mx-auto max-w-[210mm] overflow-x-auto rounded-sm shadow-lg ring-1 ring-black/5">
              <PaperVoucher d={d} copy={copy ?? (d.bill.printCount ? d.bill.printCount + 1 : 1)} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <PaperVoucher d={d} copy={copy ?? d.bill.printCount} />
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </PurchasePage>
  );
}

const addressLines = (a: Record<string, string> | undefined) =>
  [a?.line1, a?.line2, [a?.city, a?.postalCode].filter(Boolean).join(" "), a?.state].filter(Boolean).join(", ");

function PaperVoucher({ d, copy }: { d: BillPrint; copy: number }) {
  const b = d.bill;
  const s = b.supplier;
  const intra = b.supplyType === "intra";
  const posted = b.status === "posted";
  const gst = gstTotal(b);
  const title = b.status === "draft" ? "Draft purchase voucher" : b.status === "cancelled" ? "Purchase voucher — cancelled" : "Purchase voucher";
  const th = "border border-neutral-400 px-1.5 py-1 font-semibold";
  const td = "border border-neutral-300 px-1.5 py-1 align-top";

  return (
    <article className="relative min-w-[190mm] bg-white p-[8mm] font-sans text-[9.5pt] leading-snug text-neutral-900">
      {!posted && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden" aria-hidden>
          <span className="-rotate-30 text-[64pt] font-bold uppercase tracking-widest text-neutral-200">{b.status === "draft" ? "Draft" : "Cancelled"}</span>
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
            {b.reverseCharge && <p className="mt-0.5 text-[8.5pt] font-semibold">Tax payable on reverse charge</p>}
            {posted && copy > 0 && <p className="mt-0.5 text-[8pt] text-neutral-600">{copy === 1 ? "Original" : `Copy ${copy}`}</p>}
          </div>
        </header>

        <section className="grid grid-cols-2 border-b border-neutral-300">
          <div className="border-r border-neutral-300 py-2 pr-3">
            <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Supplier</p>
            <p className="mt-0.5 font-semibold">{s.name}</p>
            <p className="text-neutral-700">{addressLines({ ...s.address, state: "" })}</p>
            <p className="text-neutral-700">
              State: {supplierStateLabel(s.stateCode, s.state)}, code {s.stateCode}
            </p>
            <p>
              {s.gstin ? (
                <>
                  GSTIN <span className="font-mono font-semibold">{s.gstin}</span>
                </>
              ) : s.stateCode === "96" ? (
                "Foreign supplier"
              ) : (
                "Unregistered"
              )}
            </p>
            <PartySnapshot party={s} print />
          </div>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] content-start gap-x-3 gap-y-0.5 py-2 pl-3">
            <dt className="text-neutral-500">Bill no.</dt>
            <dd className="font-semibold">{b.number ?? "—"}</dd>
            <dt className="text-neutral-500">Bill date</dt>
            <dd>{formatDate(b.billDate)}</dd>
            <dt className="text-neutral-500">Supplier invoice</dt>
            <dd>
              <span className="font-mono font-semibold">{b.supplierInvoiceNo}</span> of {formatDate(b.supplierInvoiceDate)}
            </dd>
            <dt className="text-neutral-500">Due date</dt>
            <dd>{formatDate(b.dueDate)}</dd>
            <dt className="text-neutral-500">Place of supply</dt>
            <dd>
              {b.placeOfSupplyName} ({b.placeOfSupply})
            </dd>
            <dt className="text-neutral-500">Received at</dt>
            <dd>
              {d.branch.name}
              {addressLines(d.branch.address) && <span className="block text-[8pt] text-neutral-600">{addressLines(d.branch.address)}</span>}
            </dd>
            {b.reference && (
              <>
                <dt className="text-neutral-500">Reference</dt>
                <dd>{b.reference}</dd>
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
              <th className={cn(th, "text-right")}>Rate</th>
              <th className={cn(th, "text-right")}>Disc %</th>
              <th className={cn(th, "text-right")}>Taxable</th>
              <th className={cn(th, "text-right")}>{taxRateHeading(b.supplierInvoiceDate)} %</th>
              {intra ? (
                usesGST(b.supplierInvoiceDate) ? (
                  <>
                    <th className={cn(th, "text-right")}>CGST</th>
                    <th className={cn(th, "text-right")}>SGST</th>
                  </>
                ) : (
                  <th className={cn(th, "text-right")}>VAT</th>
                )
              ) : (
                <th className={cn(th, "text-right")}>{taxLabel(b.supplierInvoiceDate, false)}</th>
              )}
              <th className={cn(th, "text-right")}>Amount</th>
            </tr>
          </thead>
          <tbody>
            {b.lines.map((l, i) => (
              <tr key={i} className="break-inside-avoid">
                <td className={cn(td, "text-center")}>{i + 1}</td>
                <td className={td}>{l.description}</td>
                <td className={cn(td, "text-center font-mono")}>{l.hsn}</td>
                <td className={cn(td, "whitespace-nowrap text-right")}>
                  {trimZeros(l.quantity)} {l.unit}
                </td>
                <td className={cn(td, "text-right")}>{formatAmount(l.rate)}</td>
                <td className={cn(td, "text-right")}>{Number(l.discountPct) ? trimZeros(l.discountPct) : "—"}</td>
                <td className={cn(td, "text-right")}>{formatAmount(l.taxable)}</td>
                <td className={cn(td, "text-right")}>{trimZeros(l.gstRate)}</td>
                {intra ? (
                  usesGST(b.supplierInvoiceDate) ? (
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

        <section className="mt-3 grid grid-cols-[minmax(0,1fr)_66mm] gap-6 break-inside-avoid">
          <div className="space-y-2">
            <div>
              <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Payable in words</p>
              <p className="font-medium">{amountInWords(b.total)}</p>
            </div>
            {b.reverseCharge && gst !== "0.00" && (
              <p className="text-neutral-700">
                GST of ₹{formatAmount(gst)} is payable by {d.company.legalName} under reverse charge and is not paid to the supplier.
              </p>
            )}
            {b.notes && (
              <div>
                <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Notes</p>
                <p className="whitespace-pre-line text-neutral-700">{b.notes}</p>
              </div>
            )}
            {b.status === "cancelled" && b.cancelReason && (
              <p className="font-semibold">
                Cancelled on {formatDate(b.cancelledAt)}: {b.cancelReason}
              </p>
            )}
          </div>
          <table className="w-full border-collapse self-start">
            <tbody>
              <Sum label="Taxable value" value={b.subtotal} />
              {usesGST(b.supplierInvoiceDate) && intra ? (
                <>
                  <Sum label="CGST" value={b.cgst} />
                  <Sum label="SGST" value={b.sgst} />
                </>
              ) : (
                <Sum label={taxLabel(b.supplierInvoiceDate, intra)} value={intra ? b.cgst : b.igst} />
              )}
              {b.reverseCharge && gst !== "0.00" && <Sum label="Less GST on reverse charge" value={`-${gst}`} />}
              <Sum label="Round off" value={b.roundOff} />
              <tr className="border-t-2 border-neutral-800 text-[11pt] font-bold">
                <td className="py-1">Payable</td>
                <td className="py-1 text-right">₹{formatAmount(b.total)}</td>
              </tr>
            </tbody>
          </table>
        </section>

        <footer className="mt-12 grid grid-cols-3 gap-8 break-inside-avoid text-center text-[8pt] text-neutral-600">
          {["Prepared by", "Checked by", "Authorised signatory"].map((label) => (
            <div key={label} className="border-t border-neutral-500 pt-1">
              {label}
            </div>
          ))}
        </footer>
        <p className="mt-4 text-[8pt] text-neutral-500">Internal voucher for the supplier invoice above. Computer-generated.</p>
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

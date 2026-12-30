"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { ArrowLeft, Printer } from "lucide-react";
import { amountInWords, formatAmount, ORDER_KINDS, orderHref, parseFixed, taxLabel, taxRateHeading, trimZeros, usesGST, useOrders, type OrderKind, type OrderKindKey, type OrderPrint } from "@/lib/orders";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, OrderPage } from "./shared";

const subscribe = () => () => {};

/** Print preview of a quotation or order; the Print button opens the browser's print dialog. */
export function OrderPrintView({ kind: key, orderId }: { kind: OrderKindKey; orderId: string }) {
  const k = ORDER_KINDS[key];
  const { href } = useCompany();
  const doc = useOrders<OrderPrint>(k, `${orderId}/print`);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);

  return (
    <OrderPage kind={k} title={doc.data?.order.number ? `Print ${doc.data.order.number}` : `Print ${k.noun}`} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Link href={href(orderHref(k, orderId))} className={buttonClass("ghost", "sm")}>
          <ArrowLeft />
          Back to the {k.noun}
        </Link>
        {doc.data && (
          <Button onClick={() => window.print()}>
            <Printer />
            Print
          </Button>
        )}
      </div>
      <Loaded query={doc} rows={10}>
        {(d) => (
          <>
            {d.order.status !== "posted" && (
              <Alert className="mx-auto mb-4 max-w-[210mm]" title={d.order.status === "draft" ? "This is a draft" : `This ${k.noun} is cancelled`}>
                It prints marked as such{d.order.status === "draft" ? ", without a number" : ""}.
              </Alert>
            )}
            <div className="mx-auto max-w-[210mm] overflow-x-auto rounded-sm shadow-lg ring-1 ring-black/5">
              <PaperOrder k={k} d={d} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <PaperOrder k={k} d={d} />
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </OrderPage>
  );
}

const addressLines = (a: Record<string, string> | undefined) =>
  [a?.line1, a?.line2, [a?.city, a?.postalCode].filter(Boolean).join(" "), a?.state].filter(Boolean).join(", ");

function PaperOrder({ k, d }: { k: OrderKind; d: OrderPrint }) {
  const inv = d.order;
  const c = inv.party;
  const intra = inv.supplyType === "intra";
  const posted = inv.status === "posted";
  const title = inv.status === "draft" ? `Draft ${k.noun}` : inv.status === "cancelled" ? `${k.singular} — cancelled` : k.singular;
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
          </div>
        </header>

        <section className="grid grid-cols-2 border-b border-neutral-300">
          <div className="border-r border-neutral-300 py-2 pr-3">
            <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">{k.partyHeading}</p>
            <p className="mt-0.5 font-semibold">{c.name}</p>
            <p className="text-neutral-700">{addressLines({ ...c.address, state: "" })}</p>
            <p className="text-neutral-700">
              State: {c.state}, code {c.stateCode}
            </p>
            <p>{c.gstin ? <>GSTIN <span className="font-mono font-semibold">{c.gstin}</span></> : "Unregistered"}</p>
            <PartySnapshot party={c} print />
          </div>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] content-start gap-x-3 gap-y-0.5 py-2 pl-3">
            <dt className="text-neutral-500">Number</dt>
            <dd className="font-semibold">{inv.number ?? "—"}</dd>
            <dt className="text-neutral-500">Date</dt>
            <dd>{formatDate(inv.orderDate)}</dd>
            <dt className="text-neutral-500">{k.untilLabel}</dt>
            <dd>{formatDate(inv.untilDate)}</dd>
            <dt className="text-neutral-500">Place of supply</dt>
            <dd>
              {inv.placeOfSupplyName} ({inv.placeOfSupply})
            </dd>
            <dt className="text-neutral-500">{k.module === "purchase" ? "Deliver to" : "Issued from"}</dt>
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
              <th className={cn(th, "text-right")}>Rate</th>
              <th className={cn(th, "text-right")}>Disc %</th>
              <th className={cn(th, "text-right")}>Taxable</th>
              <th className={cn(th, "text-right")}>{taxRateHeading(inv.orderDate)} %</th>
              {intra ? (
                usesGST(inv.orderDate) ? (
                  <>
                    <th className={cn(th, "text-right")}>CGST</th>
                    <th className={cn(th, "text-right")}>SGST</th>
                  </>
                ) : (
                  <th className={cn(th, "text-right")}>VAT</th>
                )
              ) : (
                <th className={cn(th, "text-right")}>{taxLabel(inv.orderDate, false)}</th>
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
                <td className={cn(td, "text-right")}>{formatAmount(l.rate)}</td>
                <td className={cn(td, "text-right")}>{Number(l.discountPct) ? trimZeros(l.discountPct) : "—"}</td>
                <td className={cn(td, "text-right")}>{formatAmount(l.taxable)}</td>
                <td className={cn(td, "text-right")}>{trimZeros(l.gstRate)}</td>
                {intra ? (
                  usesGST(inv.orderDate) ? (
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
              {usesGST(inv.orderDate) && intra ? (
                <>
                  <Sum label="CGST" value={inv.cgst} />
                  <Sum label="SGST" value={inv.sgst} />
                </>
              ) : (
                <Sum label={taxLabel(inv.orderDate, intra)} value={intra ? inv.cgst : inv.igst} />
              )}
              {inv.reverseCharge && <Sum label="GST payable by us (reverse charge)" value={(-((parseFixed(inv.cgst, 2) ?? BigInt(0)) + (parseFixed(inv.sgst, 2) ?? BigInt(0)) + (parseFixed(inv.igst, 2) ?? BigInt(0)))).toString()} raw />}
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
            {k.key === "quotation" ? "This is a price offer, not a tax invoice." : "This is an order, not a tax invoice."}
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

function Sum({ label, value, raw }: { label: string; value: string; raw?: boolean }) {
  return (
    <tr>
      <td className="py-0.5 text-neutral-600">{label}</td>
      <td className="py-0.5 text-right tabular-nums">{raw ? formatAmount(BigInt(value)) : formatAmount(value)}</td>
    </tr>
  );
}

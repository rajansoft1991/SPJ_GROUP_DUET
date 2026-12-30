"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { ArrowLeft, Printer } from "lucide-react";
import { formatAmount, receiptHref, trimZeros, useReceipts, type ReceiptPrint } from "@/lib/receipts";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, ReceiptPage } from "./shared";

const subscribe = () => () => {};

/** Print preview of a goods receipt (GRN); the Print button opens the browser's print dialog. */
export function ReceiptPrintView({ receiptId }: { receiptId: string }) {
  const { href } = useCompany();
  const doc = useReceipts<ReceiptPrint>(`${receiptId}/print`);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);

  return (
    <ReceiptPage title={doc.data?.receipt.number ? `Print ${doc.data.receipt.number}` : "Print goods receipt"} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Link href={href(receiptHref(receiptId))} className={buttonClass("ghost", "sm")}>
          <ArrowLeft />
          Back to the goods receipt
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
            {d.receipt.status !== "posted" && (
              <Alert className="mx-auto mb-4 max-w-[210mm]" title={d.receipt.status === "draft" ? "This is a draft" : "This goods receipt is cancelled"}>
                It prints marked as such{d.receipt.status === "draft" ? ", without a number" : ""}.
              </Alert>
            )}
            <div className="mx-auto max-w-[210mm] overflow-x-auto rounded-sm shadow-lg ring-1 ring-black/5">
              <Paper d={d} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <Paper d={d} />
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </ReceiptPage>
  );
}

const addressLines = (a: Record<string, string | undefined> | undefined) =>
  [a?.line1, a?.line2, [a?.city, a?.postalCode].filter(Boolean).join(" "), a?.state].filter(Boolean).join(", ");

function Paper({ d }: { d: ReceiptPrint }) {
  const g = d.receipt;
  const s = g.supplier;
  const posted = g.status === "posted";
  const title = g.status === "draft" ? "Draft goods receipt" : g.status === "cancelled" ? "Goods receipt — cancelled" : "Goods receipt note";
  const th = "border border-neutral-400 px-1.5 py-1 font-semibold";
  const td = "border border-neutral-300 px-1.5 py-1 align-top";

  return (
    <article className="relative min-w-[190mm] bg-white p-[8mm] font-sans text-[9.5pt] leading-snug text-neutral-900">
      {!posted && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden" aria-hidden>
          <span className="-rotate-30 text-[64pt] font-bold uppercase tracking-widest text-neutral-200">{g.status === "draft" ? "Draft" : "Cancelled"}</span>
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
            <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Received from</p>
            <p className="mt-0.5 font-semibold">{s.name}</p>
            <p className="text-neutral-700">{addressLines({ ...s.address, state: s.state ?? "" })}</p>
            <p>{s.gstin ? <>GSTIN <span className="font-mono font-semibold">{s.gstin}</span></> : "Unregistered"}</p>
            <PartySnapshot party={s} print />
          </div>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] content-start gap-x-3 gap-y-0.5 py-2 pl-3">
            <dt className="text-neutral-500">Number</dt>
            <dd className="font-semibold">{g.number ?? "—"}</dd>
            <dt className="text-neutral-500">Date received</dt>
            <dd>{formatDate(g.receiptDate)}</dd>
            <dt className="text-neutral-500">Purchase order</dt>
            <dd>
              {g.order.number} dated {formatDate(g.order.date)}
            </dd>
            {g.challanNo && (
              <>
                <dt className="text-neutral-500">Challan</dt>
                <dd>
                  {g.challanNo}
                  {g.challanDate && ` dated ${formatDate(g.challanDate)}`}
                </dd>
              </>
            )}
            {g.vehicleNo && (
              <>
                <dt className="text-neutral-500">Vehicle</dt>
                <dd>{g.vehicleNo}</dd>
              </>
            )}
            <dt className="text-neutral-500">Received at</dt>
            <dd>
              {d.branch.name}
              {addressLines(d.branch.address) && <span className="block text-[8pt] text-neutral-600">{addressLines(d.branch.address)}</span>}
            </dd>
          </dl>
        </section>

        <table className="mt-3 w-full border-collapse text-[8.5pt]">
          <thead className="bg-neutral-100">
            <tr>
              <th className={cn(th, "w-6")}>#</th>
              <th className={cn(th, "text-left")}>Description</th>
              <th className={th}>HSN</th>
              <th className={cn(th, "text-right")}>Ordered</th>
              <th className={cn(th, "text-right")}>Received</th>
              <th className={cn(th, "text-right")}>Rate</th>
              <th className={cn(th, "text-right")}>Value</th>
            </tr>
          </thead>
          <tbody>
            {g.lines.map((l) => (
              <tr key={l.lineNo} className="break-inside-avoid">
                <td className={cn(td, "text-center")}>{l.lineNo}</td>
                <td className={td}>{l.description}</td>
                <td className={cn(td, "text-center font-mono")}>{l.hsn}</td>
                <td className={cn(td, "whitespace-nowrap text-right")}>{trimZeros(l.ordered)}</td>
                <td className={cn(td, "whitespace-nowrap text-right font-semibold")}>
                  {trimZeros(l.quantity)} {l.unit}
                </td>
                <td className={cn(td, "text-right")}>{formatAmount(l.rate)}</td>
                <td className={cn(td, "text-right")}>{formatAmount(l.value)}</td>
              </tr>
            ))}
            <tr className="font-bold">
              <td className={cn(td, "text-right")} colSpan={6}>
                Value at order rates, before GST
              </td>
              <td className={cn(td, "text-right")}>₹{formatAmount(g.totalValue)}</td>
            </tr>
          </tbody>
        </table>

        {(g.notes || (g.status === "cancelled" && g.cancelReason)) && (
          <section className="mt-3 space-y-2 break-inside-avoid">
            {g.notes && (
              <div>
                <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Notes</p>
                <p className="whitespace-pre-line text-neutral-700">{g.notes}</p>
              </div>
            )}
            {g.status === "cancelled" && g.cancelReason && (
              <p className="font-semibold">
                Cancelled on {formatDate(g.cancelledAt)}: {g.cancelReason}
              </p>
            )}
          </section>
        )}

        <footer className="mt-14 grid grid-cols-3 gap-6 break-inside-avoid text-center text-[8pt] text-neutral-600">
          <div className="border-t border-neutral-500 pt-1">Received by</div>
          <div className="border-t border-neutral-500 pt-1">Checked by</div>
          <div className="border-t border-neutral-500 pt-1">For {d.company.legalName}</div>
        </footer>
      </div>
    </article>
  );
}

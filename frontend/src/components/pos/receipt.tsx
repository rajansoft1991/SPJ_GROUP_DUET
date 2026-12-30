"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useState, useSyncExternalStore } from "react";
import { createPortal, flushSync } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { ArrowLeft, Printer } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { QRCodeSVG } from "qrcode.react";
import { formatAmount, formatFixed, parseFixed, stateName, trimZeros, usePOS, usePOSCall, type SaleResponse } from "@/lib/pos";
import { taxLabel, usesGST } from "@/lib/documents";
import { formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { Loaded, POSPage } from "./shared";

const subscribe = () => () => {};

/** An 80 mm thermal receipt for a counter sale, with a preview and a counted print. */
export function ReceiptView({ saleId }: { saleId: string }) {
  const { href } = useCompany();
  const q = usePOS<SaleResponse>(`sales/${saleId}`);
  const { call, refresh } = usePOSCall();
  const [copy, setCopy] = useState<number | null>(null);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);

  const print = useMutation({
    mutationFn: () => call<{ printCount: number }>(`sales/${saleId}/print`, "POST"),
    onSuccess: ({ printCount }) => {
      flushSync(() => setCopy(printCount || null));
      window.print();
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <POSPage resource="pos.sale" title={q.data ? `Receipt ${q.data.sale.number}` : "Receipt"} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Link href={href(`pos/sales/${saleId}`)} className={buttonClass("ghost", "sm")}>
          <ArrowLeft />
          Back to the bill
        </Link>
        <div className="flex gap-2">
          <Link href={href("pos/sales/new")} className={buttonClass("outline")}>
            New bill
          </Link>
          {q.data?.can.print && (
            <Button onClick={() => print.mutate()} loading={print.isPending}>
              <Printer />
              Print
            </Button>
          )}
        </div>
      </div>
      <Loaded query={q} rows={10}>
        {(d) => (
          <>
            {d.sale.status === "cancelled" && (
              <Alert className="mx-auto mb-4 max-w-sm" title="This bill is cancelled">
                It prints marked as cancelled, and the copy is not counted.
              </Alert>
            )}
            <div className="mx-auto w-fit rounded-sm shadow-lg ring-1 ring-black/5">
              <ReceiptPaper d={d} copy={copy ?? d.sale.printCount + 1} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <style>{"@media print { @page { size: 80mm auto; margin: 2mm; } }"}</style>
                  <ReceiptPaper d={d} copy={copy ?? d.sale.printCount} />
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </POSPage>
  );
}

export function ReceiptPaper({ d, copy }: { d: SaleResponse; copy: number }) {
  const s = d.sale;
  const cancelled = s.status === "cancelled";
  // GST summary by rate, as the receipt shows it.
  const inter = s.inter;
  const byRate = new Map<string, { taxable: bigint; cgst: bigint; sgst: bigint; igst: bigint }>();
  const paise = (s: string) => parseFixed(s, 2) ?? BigInt(0);
  for (const l of d.lines) {
    const r = byRate.get(l.gstRate) ?? { taxable: BigInt(0), cgst: BigInt(0), sgst: BigInt(0), igst: BigInt(0) };
    r.taxable += paise(l.taxable);
    r.cgst += paise(l.cgst);
    r.sgst += paise(l.sgst);
    r.igst += paise(l.igst);
    byRate.set(l.gstRate, r);
  }
  const m = (n: bigint) => formatAmount(formatFixed(n, 2));
  const dash = "my-1.5 border-t border-dashed border-neutral-500";

  return (
    <article className="relative w-[72mm] bg-white p-[3mm] font-mono text-[8pt] leading-tight text-neutral-900">
      <header className="text-center">
        <h1 className="text-[10.5pt] font-bold leading-tight">{d.company.name}</h1>
        <p>{s.branch}</p>
        {d.company.address && <p>{d.company.address}</p>}
        {d.company.gstin && <p>GSTIN {d.company.gstin}</p>}
        <p className="mt-1 font-bold">{cancelled ? "CANCELLED" : "TAX INVOICE"}</p>
        {!cancelled && copy > 1 && <p>Copy {copy}</p>}
      </header>
      <div className={dash} />
      <div className="flex justify-between">
        <span>Bill {s.number}</span>
      </div>
      <div className="flex justify-between">
        <span>{formatDateTime(s.createdAt)}</span>
        <span>{s.createdBy.split(" ")[0]}</span>
      </div>
      {(s.customerName || s.customerPhone) && (
        <p>
          {s.customerName}
          {s.customerName && s.customerPhone ? " · " : ""}
          {s.customerPhone}
        </p>
      )}
      {s.customerGstin && <p>Buyer GSTIN {s.customerGstin}</p>}
      {s.customerSnapshot && <PartySnapshot party={s.customerSnapshot} print />}
      <div className={dash} />
      <table className="w-full">
        <thead>
          <tr>
            <th className="text-left font-semibold">Item</th>
            <th className="text-right font-semibold">Qty</th>
            <th className="text-right font-semibold">Rate</th>
            <th className="text-right font-semibold">Amt</th>
          </tr>
        </thead>
        <tbody>
          {d.lines.map((l) => (
            <tr key={l.lineNo} className="align-top">
              <td className="pr-1">
                {l.name}
                {l.discountPct !== "0" && <span className="block">less {l.discountPct}%</span>}
              </td>
              <td className="whitespace-nowrap text-right">{trimZeros(l.qty)}</td>
              <td className="whitespace-nowrap pl-1 text-right">{formatAmount(l.price)}</td>
              <td className="whitespace-nowrap pl-1 text-right">{formatAmount(l.total)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className={dash} />
      {Number(s.roundOff) !== 0 && (
        <div className="flex justify-between">
          <span>Round off</span>
          <span>{formatAmount(s.roundOff)}</span>
        </div>
      )}
      <div className="flex justify-between text-[10pt] font-bold">
        <span>TOTAL</span>
        <span>₹{formatAmount(s.total)}</span>
      </div>
      {Number(s.cash) > 0 && (
        <>
          <div className="flex justify-between">
            <span>Cash</span>
            <span>{formatAmount(s.tendered)}</span>
          </div>
          {Number(s.change) > 0 && (
            <div className="flex justify-between">
              <span>Change</span>
              <span>{formatAmount(s.change)}</span>
            </div>
          )}
        </>
      )}
      {Number(s.upi) > 0 && (
        <div className="flex justify-between">
          <span>UPI</span>
          <span>{formatAmount(s.upi)}</span>
        </div>
      )}
      {Number(s.card) > 0 && (
        <div className="flex justify-between">
          <span>Card</span>
          <span>{formatAmount(s.card)}</span>
        </div>
      )}
      <div className={dash} />
      <table className="w-full">
        <thead>
          <tr>
            <th className="text-left font-semibold">{usesGST(s.date) ? "GST" : "Tax"}</th>
            <th className="text-right font-semibold">Taxable</th>
            {inter ? (
              <th className="text-right font-semibold">{taxLabel(s.date, false)}</th>
            ) : usesGST(s.date) ? (
              <>
                <th className="text-right font-semibold">CGST</th>
                <th className="text-right font-semibold">SGST</th>
              </>
            ) : (
              <th className="text-right font-semibold">VAT</th>
            )}
          </tr>
        </thead>
        <tbody>
          {[...byRate.entries()].map(([rate, r]) => (
            <tr key={rate}>
              <td>{trimZeros(rate)}%</td>
              <td className="text-right">{m(r.taxable)}</td>
              {inter ? (
                <td className="text-right">{m(r.igst)}</td>
              ) : usesGST(s.date) ? (
                <>
                  <td className="text-right">{m(r.cgst)}</td>
                  <td className="text-right">{m(r.sgst)}</td>
                </>
              ) : (
                <td className="text-right">{m(r.cgst)}</td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
      <p className="mt-1">Prices include tax. Place of supply: {stateName(s.placeOfSupply) || d.company.state || s.branch}.</p>
      {d.einvoice && (
        <>
          <div className={dash} />
          <p className="break-all">IRN {d.einvoice.irn}</p>
          <p>
            Ack {d.einvoice.ackNo} · {formatDateTime(d.einvoice.ackAt)}
          </p>
          {d.einvoice.sandbox && <p className="font-bold">SANDBOX TEST: NOT A VALID IRN</p>}
          <div className="mt-1 flex justify-center">
            <QRCodeSVG value={d.einvoice.signedQr} size={128} level="L" marginSize={0} aria-label="Signed QR code" />
          </div>
        </>
      )}
      <div className={dash} />
      <p className="text-center">Thank you. Please visit again.</p>
    </article>
  );
}

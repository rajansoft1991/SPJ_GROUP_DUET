"use client";

import { QRCodeSVG } from "qrcode.react";
import type { EInvoicePrint } from "@/lib/einvoice";
import { formatDateTime } from "@/lib/utils";

/** The IRN, acknowledgement and signed QR code a reported invoice or credit note must carry. */
export function EInvoicePrintBlock({ e }: { e: EInvoicePrint }) {
  return (
    <section className="flex items-center justify-between gap-4 border-b border-neutral-300 py-2">
      <dl className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-0.5">
        <dt className="text-neutral-500">IRN</dt>
        <dd className="break-all font-mono text-[8pt]">{e.irn}</dd>
        <dt className="text-neutral-500">Ack no.</dt>
        <dd className="font-mono">{e.ackNo}</dd>
        <dt className="text-neutral-500">Ack date</dt>
        <dd>{formatDateTime(e.ackAt)}</dd>
        {e.sandbox && (
          <dd className="col-span-2 mt-1 font-semibold uppercase tracking-wide text-red-700">Sandbox test: not a valid IRN</dd>
        )}
      </dl>
      <QRCodeSVG value={e.signedQr} size={104} level="L" marginSize={0} className="shrink-0" aria-label="Signed QR code" />
    </section>
  );
}

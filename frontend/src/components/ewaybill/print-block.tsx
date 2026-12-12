"use client";

import type { EWayBillPrint } from "@/lib/ewaybill";
import { formatDateTime } from "@/lib/utils";

/** The e-way bill number and validity printed on an invoice or delivery challan that travels with the goods. */
export function EWayBillPrintBlock({ e }: { e: EWayBillPrint }) {
  return (
    <section className="flex flex-wrap items-baseline gap-x-6 gap-y-0.5 border-b border-neutral-300 py-2">
      <p>
        <span className="text-neutral-500">E-way bill no. </span>
        <span className="font-mono font-semibold">{e.ewbNo}</span>
      </p>
      <p>
        <span className="text-neutral-500">Made </span>
        {formatDateTime(e.ewbAt)}
      </p>
      <p>
        <span className="text-neutral-500">Valid until </span>
        {e.validUpto ? formatDateTime(e.validUpto) : "vehicle not given yet"}
      </p>
      {e.vehicleNo && (
        <p>
          <span className="text-neutral-500">Vehicle </span>
          <span className="font-mono">{e.vehicleNo}</span>
        </p>
      )}
      {e.sandbox && <p className="w-full font-semibold uppercase tracking-wide text-red-700">Sandbox test: not a valid e-way bill</p>}
    </section>
  );
}

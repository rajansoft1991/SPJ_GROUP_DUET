"use client";

import Link from "next/link";
import { EWayBillPrintBlock } from "@/components/ewaybill/print-block";
import { useState, useSyncExternalStore } from "react";
import { createPortal, flushSync } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { ArrowLeft, Printer } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { amountInWords, DOC_KIND, formatAmount, formatQty, rupees, useInventory, useInventoryCall, type StockDocKind, type StockDocPrint } from "@/lib/inventory";
import { usesGST } from "@/lib/documents";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate, InventoryPage, Loaded } from "./shared";

const subscribe = () => () => {};

/** Print preview of a stock adjustment voucher or a delivery challan. Print counts an approved copy, then opens the print dialog. */
export function StockDocPrintView({ kind, docId }: { kind: StockDocKind; docId: string }) {
  const k = DOC_KIND[kind];
  const { href } = useCompany();
  const doc = useInventory<StockDocPrint>(`${kind}s/${docId}/print`);
  const { call, refresh } = useInventoryCall();
  const [copy, setCopy] = useState<number | null>(null);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);

  const print = useMutation({
    mutationFn: () => call<{ printCount: number }>(`${kind}s/${docId}/print`, "POST"),
    onSuccess: ({ printCount }) => {
      flushSync(() => setCopy(printCount || null)); // on the page before the dialog takes its picture
      window.print();
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <InventoryPage resource={k.resource} title={doc.data?.doc.number ? `Print ${doc.data.doc.number}` : `Print ${k.noun}`} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Link href={href(`${k.path}/${docId}`)} className={buttonClass("ghost", "sm")}>
          <ArrowLeft />
          Back to the {k.noun}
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
            {d.doc.status !== "posted" && (
              <Alert className="mx-auto mb-4 max-w-[210mm]" title={d.doc.status === "draft" ? "This is a draft" : `This ${k.noun} is cancelled`}>
                It prints marked as such{d.doc.status === "draft" ? ", without a number" : ""}, and the copy is not counted.
              </Alert>
            )}
            <div className="mx-auto max-w-[210mm] overflow-x-auto rounded-sm shadow-lg ring-1 ring-black/5">
              <Paper kind={kind} d={d} copy={copy ?? (d.doc.printCount ? d.doc.printCount + 1 : 1)} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <Paper kind={kind} d={d} copy={copy ?? d.doc.printCount} />
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </InventoryPage>
  );
}

const addressLines = (a: Record<string, string> | undefined) =>
  [a?.line1, a?.line2, [a?.city, a?.postalCode].filter(Boolean).join(" "), a?.state].filter(Boolean).join(", ");

/** A tax invoice for goods is made in three copies: for the recipient, the transporter and the supplier. */
const invoiceCopy = (n: number) => ["", "Original for recipient", "Duplicate for transporter", "Triplicate for supplier"][n] ?? `Copy ${n}`;

/** A delivery challan is made in three copies: for the consignee, the transporter and the consignor. */
const challanCopy = (n: number) => ["", "Original for consignee", "Duplicate for transporter", "Triplicate for consignor"][n] ?? `Copy ${n}`;

function Paper({ kind, d, copy }: { kind: StockDocKind; d: StockDocPrint; copy: number }) {
  const k = DOC_KIND[kind];
  const doc = d.doc;
  const transfer = kind === "transfer";
  /** A transfer to a branch in another state: a tax invoice between the two GST registrations. */
  const inter = transfer && doc.supplyType === "inter";
  const posted = doc.status === "posted";
  const title = `${doc.status === "draft" ? "Draft " : ""}${inter ? "Tax invoice" : k.voucher}${doc.status === "cancelled" ? " — cancelled" : ""}`;
  const th = "border border-neutral-400 px-1.5 py-1 font-semibold";
  const td = "border border-neutral-300 px-1.5 py-1 align-top";
  const value = (inter ? doc.total : doc.value).replace("-", "");
  const cols = inter ? 7 : 5;
  /** The API leaves values out for someone without the right to see costs; the voucher then lists quantities. */
  const cost = doc.value !== "";

  return (
    <article className="relative min-w-[190mm] bg-white p-[8mm] font-sans text-[9.5pt] leading-snug text-neutral-900">
      {!posted && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden" aria-hidden>
          <span className="-rotate-30 text-[64pt] font-bold uppercase tracking-widest text-neutral-200">{doc.status === "draft" ? "Draft" : "Cancelled"}</span>
        </div>
      )}
      <div className="relative">
        <header className="flex items-start justify-between gap-6 border-b-2 border-neutral-800 pb-3">
          <div className="min-w-0">
            <h1 className="text-[15pt] font-bold leading-tight">{d.company.legalName}</h1>
            <p className="mt-1 text-neutral-700">{addressLines(d.company.address)}</p>
            {(inter ? doc.fromGstin : d.company.gstin) && (
              <p className="mt-0.5">
                GSTIN <span className="font-mono font-semibold">{inter ? doc.fromGstin : d.company.gstin}</span>
              </p>
            )}
          </div>
          <div className="shrink-0 text-right">
            <p className="text-[13pt] font-bold uppercase tracking-wide">{title}</p>
            {posted && copy > 0 && (
              <p className="mt-0.5 text-[8pt] text-neutral-600">
                {inter ? invoiceCopy(copy) : transfer ? challanCopy(copy) : copy === 1 ? "Original" : `Copy ${copy}`}
              </p>
            )}
          </div>
        </header>
        {d.ewaybill && <EWayBillPrintBlock e={d.ewaybill} />}

        <section className="grid grid-cols-2 border-b border-neutral-300">
          {transfer ? (
            <div className="grid grid-cols-2 gap-3 border-r border-neutral-300 py-2 pr-3">
              <div>
                <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Consignor (from)</p>
                <p className="mt-0.5 font-semibold">{d.branch.name}</p>
                <p className="text-neutral-700">{addressLines(d.branch.address)}</p>
                {inter && (
                  <p className="mt-0.5">
                    GSTIN <span className="font-mono font-semibold">{doc.fromGstin}</span>
                  </p>
                )}
              </div>
              <div>
                <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Consignee (to)</p>
                <p className="mt-0.5 font-semibold">{d.toBranch?.name}</p>
                <p className="text-neutral-700">{addressLines(d.toBranch?.address)}</p>
                {inter && (
                  <p className="mt-0.5">
                    GSTIN <span className="font-mono font-semibold">{doc.toGstin}</span>
                  </p>
                )}
              </div>
            </div>
          ) : (
            <div className="border-r border-neutral-300 py-2 pr-3">
              <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Location</p>
              <p className="mt-0.5 font-semibold">{d.branch.name}</p>
              <p className="text-neutral-700">{addressLines(d.branch.address)}</p>
            </div>
          )}
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] content-start gap-x-3 gap-y-0.5 py-2 pl-3">
            <dt className="text-neutral-500">{inter ? "Invoice no." : transfer ? "Challan no." : "Voucher no."}</dt>
            <dd className="font-semibold">{doc.number ?? "—"}</dd>
            <dt className="text-neutral-500">Date</dt>
            <dd>{formatDate(doc.date)}</dd>
            {inter ? (
              <>
                <dt className="text-neutral-500">Place of supply</dt>
                <dd>
                  {d.toBranch?.state} ({d.toBranch?.stateCode})
                </dd>
                <dt className="text-neutral-500">Supply</dt>
                <dd>Inter-state stock transfer to own branch</dd>
              </>
            ) : transfer ? (
              <>
                <dt className="text-neutral-500">State</dt>
                <dd>
                  {d.branch.state} ({d.branch.stateCode})
                </dd>
                <dt className="text-neutral-500">Purpose</dt>
                <dd>Transfer between branches; not a sale</dd>
              </>
            ) : (
              <>
                <dt className="text-neutral-500">Reason</dt>
                <dd>{doc.reasonLabel}</dd>
              </>
            )}
            {doc.reference && (
              <>
                <dt className="text-neutral-500">Reference</dt>
                <dd>{doc.reference}</dd>
              </>
            )}
          </dl>
        </section>

        <table className="mt-3 w-full border-collapse text-[8.5pt]">
          <thead className="bg-neutral-100">
            <tr>
              <th className={cn(th, "w-6")}>#</th>
              <th className={cn(th, "text-left")}>Description of goods</th>
              <th className={th}>HSN</th>
              <th className={cn(th, "text-right")}>{transfer ? "Quantity" : "Change"}</th>
              {cost && <th className={cn(th, "text-right")}>Rate</th>}
              {cost && <th className={cn(th, "text-right")}>{inter ? "Taxable value" : "Value"}</th>}
              {inter && <th className={cn(th, "text-right")}>{usesGST(doc.date) ? "IGST" : "CST"} %</th>}
              {inter && <th className={cn(th, "text-right")}>{usesGST(doc.date) ? "IGST" : "CST"}</th>}
            </tr>
          </thead>
          <tbody>
            {doc.lines.map((l, i) => (
              <tr key={l.itemId} className="break-inside-avoid">
                <td className={cn(td, "text-center")}>{i + 1}</td>
                <td className={td}>
                  {l.name}
                  {l.note && <span className="block text-[7.5pt] text-neutral-600">{l.note}</span>}
                </td>
                <td className={cn(td, "text-center font-mono")}>{l.hsn}</td>
                <td className={cn(td, "whitespace-nowrap text-right")}>
                  {!transfer && !l.quantity.startsWith("-") && "+"}
                  {formatQty(l.quantity)} {l.unit}
                </td>
                {cost && <td className={cn(td, "text-right")}>{formatAmount(l.rate)}</td>}
                {cost && <td className={cn(td, "text-right font-semibold")}>{formatAmount(l.value)}</td>}
                {inter && <td className={cn(td, "text-right")}>{l.gstRate ? l.gstRate.replace(/\.?0+$/, "") : "—"}</td>}
                {inter && <td className={cn(td, "text-right")}>{formatAmount(l.igst)}</td>}
              </tr>
            ))}
          </tbody>
          {cost && (
            <tfoot>
              <tr className="font-bold">
                <td className={cn(td, "text-right")} colSpan={5}>
                  {transfer ? "Value of goods" : "Net value"}
                </td>
                <td className={cn(td, "text-right")}>{rupees(doc.value)}</td>
                {inter && <td className={td} />}
                {inter && <td className={cn(td, "text-right")}>{rupees(doc.igst)}</td>}
              </tr>
              {inter && (
                <tr className="font-bold">
                  <td className={cn(td, "text-right")} colSpan={cols - 1}>
                    Invoice total
                  </td>
                  <td className={cn(td, "text-right")}>{rupees(doc.total)}</td>
                </tr>
              )}
            </tfoot>
          )}
        </table>

        <section className="mt-3 space-y-2 break-inside-avoid">
          {cost && (
            <p>
              <span className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Value in words: </span>
              {doc.value.startsWith("-") ? "Less " : ""}
              {amountInWords(value)}
            </p>
          )}
          {inter && (
            <p className="text-neutral-700">
              Goods sent from {d.branch.state} to {d.toBranch?.state} between two GST registrations of {d.company.legalName}. Integrated tax is charged on
              the value at purchase price, and the receiving branch takes it as input tax credit.
            </p>
          )}
          {transfer && !inter && d.branch.state !== d.toBranch?.state && (
            <p className="text-neutral-700">
              Goods moved from {d.branch.state} to {d.toBranch?.state} between two places of business of {d.company.legalName}. No tax is charged: this is
              a stock transfer.{cost && " Values are at purchase price, for transport and insurance."}
            </p>
          )}
          {transfer && !inter && d.branch.state === d.toBranch?.state && (
            <p className="text-neutral-700">
              Goods moved between two places of business of {d.company.legalName} in {d.branch.state}, under the same GSTIN. No GST is charged: this is
              not a supply.{cost && " Values are at purchase price, for transport and insurance."}
            </p>
          )}
          {doc.notes && (
            <div>
              <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Notes</p>
              <p className="whitespace-pre-line text-neutral-700">{doc.notes}</p>
            </div>
          )}
          {doc.status === "cancelled" && doc.cancelReason && (
            <p className="font-semibold">
              Cancelled on {formatDate(doc.cancelledAt)}: {doc.cancelReason}
            </p>
          )}
        </section>

        <footer className="mt-12 grid grid-cols-3 gap-8 break-inside-avoid text-center text-[8pt] text-neutral-600">
          {(transfer ? ["Sent by", "Transporter", "Received by"] : ["Counted by", "Checked by", "Approved by"]).map((label) => (
            <div key={label} className="border-t border-neutral-500 pt-1">
              {label}
            </div>
          ))}
        </footer>
        <p className="mt-4 text-[8pt] text-neutral-500">
          {transfer ? "Delivery challan for goods sent between branches." : "Internal voucher for a change in stock."} Computer-generated.
        </p>
      </div>
    </article>
  );
}

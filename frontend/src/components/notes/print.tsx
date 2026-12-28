"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import { EInvoicePrintBlock } from "@/components/einvoice/print-block";
import Link from "next/link";
import { useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { ArrowLeft, Printer } from "lucide-react";
import { amountInWords, formatAmount, NOTE_KINDS, noteHref, parseFixed, taxLabel, taxRateHeading, trimZeros, usesGST, useNotes, type NoteKind, type NoteKindKey, type NotePrint } from "@/lib/notes";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, NotePage } from "./shared";

const subscribe = () => () => {};

/** Print preview of a credit or debit note; the Print button opens the browser's print dialog. */
export function NotePrintView({ kind: key, noteId }: { kind: NoteKindKey; noteId: string }) {
  const k = NOTE_KINDS[key];
  const { href } = useCompany();
  const doc = useNotes<NotePrint>(k, `${noteId}/print`);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);

  return (
    <NotePage kind={k} title={doc.data?.note.number ? `Print ${doc.data.note.number}` : `Print ${k.noun}`} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Link href={href(noteHref(k, noteId))} className={buttonClass("ghost", "sm")}>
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
            {d.note.status !== "posted" && (
              <Alert className="mx-auto mb-4 max-w-[210mm]" title={d.note.status === "draft" ? "This is a draft" : `This ${k.noun} is cancelled`}>
                It prints marked as such{d.note.status === "draft" ? ", without a number" : ""}.
              </Alert>
            )}
            <div className="mx-auto max-w-[210mm] overflow-x-auto rounded-sm shadow-lg ring-1 ring-black/5">
              <Paper k={k} d={d} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <Paper k={k} d={d} />
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </NotePage>
  );
}

const addressLines = (a: Record<string, string | undefined> | undefined) =>
  [a?.line1, a?.line2, [a?.city, a?.postalCode].filter(Boolean).join(" "), a?.state].filter(Boolean).join(", ");

function Paper({ k, d }: { k: NoteKind; d: NotePrint }) {
  const n = d.note;
  const p = n.party;
  const intra = n.supplyType === "intra";
  const posted = n.status === "posted";
  const title = n.status === "draft" ? `Draft ${k.noun}` : n.status === "cancelled" ? `${k.singular} — cancelled` : k.singular;
  const th = "border border-neutral-400 px-1.5 py-1 font-semibold";
  const td = "border border-neutral-300 px-1.5 py-1 align-top";
  const gst = ["cgst", "sgst", "igst"].reduce((t, f) => t + (parseFixed(n[f as "cgst"], 2) ?? BigInt(0)), BigInt(0));

  return (
    <article className="relative min-w-[190mm] bg-white p-[8mm] font-sans text-[9.5pt] leading-snug text-neutral-900">
      {!posted && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden" aria-hidden>
          <span className="-rotate-30 text-[64pt] font-bold uppercase tracking-widest text-neutral-200">{n.status === "draft" ? "Draft" : "Cancelled"}</span>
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
        {d.einvoice && <EInvoicePrintBlock e={d.einvoice} />}

        <section className="grid grid-cols-2 border-b border-neutral-300">
          <div className="border-r border-neutral-300 py-2 pr-3">
            <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">{k.partyHeading}</p>
            <p className="mt-0.5 font-semibold">{p.name}</p>
            <p className="text-neutral-700">{addressLines({ ...p.address, state: "" })}</p>
            {p.state && (
              <p className="text-neutral-700">
                State: {p.state}, code {p.stateCode}
              </p>
            )}
            <p>{p.gstin ? <>GSTIN <span className="font-mono font-semibold">{p.gstin}</span></> : "Unregistered"}</p>
            <PartySnapshot party={p} print />
          </div>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] content-start gap-x-3 gap-y-0.5 py-2 pl-3">
            <dt className="text-neutral-500">Number</dt>
            <dd className="font-semibold">{n.number ?? "—"}</dd>
            <dt className="text-neutral-500">Date</dt>
            <dd>{formatDate(n.noteDate)}</dd>
            <dt className="text-neutral-500">Against {k.doc.noun}</dt>
            <dd>
              {n.document.number} dated {formatDate(n.document.date)}
            </dd>
            <dt className="text-neutral-500">Reason</dt>
            <dd>{n.reasonLabel}</dd>
            <dt className="text-neutral-500">Place of supply</dt>
            <dd>
              {n.placeOfSupplyName} ({n.placeOfSupply})
            </dd>
            <dt className="text-neutral-500">Branch</dt>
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
              <th className={th}>HSN/SAC</th>
              <th className={cn(th, "text-right")}>Qty</th>
              <th className={cn(th, "text-right")}>Rate</th>
              <th className={cn(th, "text-right")}>Taxable</th>
              <th className={cn(th, "text-right")}>{taxRateHeading(n.document.date)} %</th>
              {intra ? (
                usesGST(n.document.date) ? (
                  <>
                    <th className={cn(th, "text-right")}>CGST</th>
                    <th className={cn(th, "text-right")}>SGST</th>
                  </>
                ) : (
                  <th className={cn(th, "text-right")}>VAT</th>
                )
              ) : (
                <th className={cn(th, "text-right")}>{taxLabel(n.document.date, false)}</th>
              )}
              <th className={cn(th, "text-right")}>Amount</th>
            </tr>
          </thead>
          <tbody>
            {n.lines.map((l, i) => (
              <tr key={i} className="break-inside-avoid">
                <td className={cn(td, "text-center")}>{i + 1}</td>
                <td className={td}>{l.description}</td>
                <td className={cn(td, "text-center font-mono")}>{l.hsn}</td>
                <td className={cn(td, "whitespace-nowrap text-right")}>
                  {trimZeros(l.quantity)} {l.unit}
                </td>
                <td className={cn(td, "text-right")}>{formatAmount(l.rate)}</td>
                <td className={cn(td, "text-right")}>{formatAmount(l.taxable)}</td>
                <td className={cn(td, "text-right")}>{trimZeros(l.gstRate)}</td>
                {intra ? (
                  usesGST(n.document.date) ? (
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
              <p className="font-medium">{amountInWords(n.total)}</p>
            </div>
            {n.notes && (
              <div>
                <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Notes</p>
                <p className="whitespace-pre-line text-neutral-700">{n.notes}</p>
              </div>
            )}
            {n.status === "cancelled" && n.cancelReason && (
              <p className="font-semibold">
                Cancelled on {formatDate(n.cancelledAt)}: {n.cancelReason}
              </p>
            )}
          </div>
          <table className="w-full border-collapse self-start">
            <tbody>
              <Sum label="Taxable value" value={formatAmount(n.subtotal)} />
              {usesGST(n.document.date) && intra ? (
                <>
                  <Sum label="CGST" value={formatAmount(n.cgst)} />
                  <Sum label="SGST" value={formatAmount(n.sgst)} />
                </>
              ) : (
                <Sum label={taxLabel(n.document.date, intra)} value={formatAmount(intra ? n.cgst : n.igst)} />
              )}
              {n.reverseCharge && <Sum label="GST payable by us (reverse charge)" value={formatAmount(-gst)} />}
              <Sum label="Round off" value={formatAmount(n.roundOff)} />
              <tr className="border-t-2 border-neutral-800 text-[11pt] font-bold">
                <td className="py-1">Total</td>
                <td className="py-1 text-right">₹{formatAmount(n.total)}</td>
              </tr>
            </tbody>
          </table>
        </section>

        <footer className="mt-10 flex items-end justify-between gap-6 break-inside-avoid">
          <p className="text-[8pt] text-neutral-500">
            Issued under section 34 of the CGST Act against the {k.doc.noun} named above.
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
      <td className="py-0.5 text-right tabular-nums">{value}</td>
    </tr>
  );
}

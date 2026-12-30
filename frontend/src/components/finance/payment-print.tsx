"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useState, useSyncExternalStore } from "react";
import { createPortal, flushSync } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { ArrowLeft, Printer } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { amountInWords, formatAmount, useFinance, useFinanceCall, type PaymentPrint } from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { FinancePage, formatDate, Loaded } from "./shared";

const subscribe = () => () => {};

export function PaymentPrintRoute() {
  const { paymentId } = useParams<{ paymentId: string }>();
  return <PaymentPrintView key={paymentId} paymentId={paymentId} />;
}

/** Print preview of a receipt or payment voucher. Print counts an approved copy, then opens the print dialog. */
function PaymentPrintView({ paymentId }: { paymentId: string }) {
  const { href } = useCompany();
  const res = useFinance<PaymentPrint>(`payments/${paymentId}/print`);
  const { call, refresh } = useFinanceCall();
  const [copy, setCopy] = useState<number | null>(null);
  const inBrowser = useSyncExternalStore(
    subscribe,
    () => true,
    () => false,
  );

  const print = useMutation({
    mutationFn: () => call<{ printCount: number }>(`payments/${paymentId}/print`, "POST"),
    onSuccess: ({ printCount }) => {
      flushSync(() => setCopy(printCount || null));
      window.print();
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  const p = res.data?.payment;
  return (
    <FinancePage resource="finance.payment" title={p?.number ? `Print ${p.number}` : "Print"} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Link href={href(`finance/payments/${paymentId}`)} className={buttonClass("ghost", "sm")}>
          <ArrowLeft />
          Back
        </Link>
        {res.data && (
          <Button onClick={() => print.mutate()} loading={print.isPending}>
            <Printer />
            Print
          </Button>
        )}
      </div>
      <Loaded query={res} rows={10}>
        {(d) => (
          <>
            {d.payment.status !== "posted" && (
              <Alert className="mx-auto mb-4 max-w-[210mm]" title={d.payment.status === "draft" ? "This is a draft" : "This is cancelled"}>
                It prints marked as such{d.payment.status === "draft" ? ", without a number" : ""}, and the copy is not counted.
              </Alert>
            )}
            <div className="mx-auto max-w-[210mm] overflow-x-auto rounded-sm shadow-lg ring-1 ring-black/5">
              <Paper d={d} copy={copy ?? (d.payment.printCount ? d.payment.printCount + 1 : 1)} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <Paper d={d} copy={copy ?? d.payment.printCount} />
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </FinancePage>
  );
}

const addressLines = (a: Record<string, string> | undefined) =>
  [a?.line1, a?.line2, [a?.city, a?.postalCode].filter(Boolean).join(" "), a?.state].filter(Boolean).join(", ");

function Paper({ d, copy }: { d: PaymentPrint; copy: number }) {
  const p = d.payment;
  const posted = p.status === "posted";
  const receipt = p.kind === "receipt";
  const kind = receipt ? "Receipt" : "Payment voucher";
  const title = `${p.status === "draft" ? "Draft " : ""}${kind}${p.status === "cancelled" ? " — cancelled" : ""}`;
  const th = "border border-neutral-400 px-1.5 py-1 font-semibold";
  const td = "border border-neutral-300 px-1.5 py-1 align-top";
  const how =
    p.mode === "cash"
      ? "in cash"
      : `by ${p.modeLabel.replace(/ \(.*\)$/, "").toLowerCase()}${p.instrumentNo ? ` no. ${p.instrumentNo}` : ""}${p.instrumentDate ? ` dated ${formatDate(p.instrumentDate)}` : ""}`;

  return (
    <article className="relative min-w-[190mm] bg-white p-[8mm] font-sans text-[9.5pt] leading-snug text-neutral-900">
      {!posted && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden" aria-hidden>
          <span className="-rotate-30 text-[64pt] font-bold uppercase tracking-widest text-neutral-200">{p.status === "draft" ? "Draft" : "Cancelled"}</span>
        </div>
      )}
      <div className="relative">
        <header className="flex items-start justify-between gap-6 border-b-2 border-neutral-800 pb-3">
          <div className="min-w-0">
            <h1 className="text-[15pt] font-bold leading-tight">{d.company.legalName}</h1>
            <p className="mt-1 text-neutral-700">{addressLines(Object.keys(d.branchAddress ?? {}).length ? d.branchAddress : d.company.address)}</p>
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

        <section className="grid grid-cols-2 border-b border-neutral-300">
          <div className="border-r border-neutral-300 py-2 pr-3">
            <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">{receipt ? "Received from" : "Paid to"}</p>
            <p className="mt-0.5 font-semibold">{p.party.name}</p>
            {addressLines(d.party.address) && <p className="text-neutral-700">{addressLines(d.party.address)}</p>}
            {d.party.gstin && (
              <p className="mt-0.5">
                GSTIN <span className="font-mono">{d.party.gstin}</span>
              </p>
            )}
            {p.partySnapshot && <PartySnapshot party={p.partySnapshot} print />}
          </div>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] content-start gap-x-3 gap-y-0.5 py-2 pl-3">
            <dt className="text-neutral-500">{receipt ? "Receipt no." : "Voucher no."}</dt>
            <dd className="font-semibold">{p.number ?? "—"}</dd>
            <dt className="text-neutral-500">Date</dt>
            <dd>{formatDate(p.date)}</dd>
            <dt className="text-neutral-500">Branch</dt>
            <dd>{p.branch.name}</dd>
            {p.reference && (
              <>
                <dt className="text-neutral-500">Reference</dt>
                <dd>{p.reference}</dd>
              </>
            )}
          </dl>
        </section>

        <section className="space-y-2 border-b border-neutral-300 py-3">
          <p>
            {receipt ? "Received with thanks from" : "Paid to"} <span className="font-semibold">{p.party.name}</span> the sum of{" "}
            <span className="font-semibold">₹{formatAmount(p.tdsSection ? p.netPaid : p.amount)}</span> ({amountInWords(p.tdsSection ? p.netPaid : p.amount)}) {how}
            {receipt ? `, into ${p.account.name}` : `, from ${p.account.name}`}.
          </p>
          {p.tdsSection && (
            <p>
              Tax deducted at source: <span className="font-semibold">₹{formatAmount(p.tdsAmount)}</span> under {p.tdsLabel} at {p.tdsRate}% on ₹
              {formatAmount(p.tdsBase)}
              {p.partyPan ? `, PAN ${p.partyPan}` : ""}. Together they settle ₹{formatAmount(p.amount)}.
            </p>
          )}
          {p.narration && <p className="whitespace-pre-line text-neutral-700">{p.narration}</p>}
        </section>

        {p.allocations.length > 0 && (
          <table className="mt-3 w-full border-collapse text-[8.5pt]">
            <thead className="bg-neutral-100">
              <tr>
                <th className={cn(th, "text-left")}>Against {receipt ? "invoice" : "bill"}</th>
                <th className={cn(th, "w-24")}>Dated</th>
                <th className={cn(th, "w-28 text-right")}>Total</th>
                <th className={cn(th, "w-28 text-right")}>Settled</th>
              </tr>
            </thead>
            <tbody>
              {p.allocations.map((a) => (
                <tr key={a.docId} className="break-inside-avoid">
                  <td className={td}>
                    {a.number}
                    {a.partyRef && <span className="block text-[7.5pt] text-neutral-600">Your invoice {a.partyRef}</span>}
                  </td>
                  <td className={cn(td, "text-center")}>{formatDate(a.date)}</td>
                  <td className={cn(td, "text-right")}>{formatAmount(a.total)}</td>
                  <td className={cn(td, "text-right")}>{formatAmount(a.amount)}</td>
                </tr>
              ))}
            </tbody>
            <tfoot>
              {/[1-9]/.test(p.unallocated) && (
                <tr>
                  <td className={cn(td, "text-right")} colSpan={3}>
                    On account (advance)
                  </td>
                  <td className={cn(td, "text-right")}>{formatAmount(p.unallocated)}</td>
                </tr>
              )}
              <tr className="font-bold">
                <td className={cn(td, "text-right")} colSpan={3}>
                  Total
                </td>
                <td className={cn(td, "text-right")}>{formatAmount(p.amount)}</td>
              </tr>
            </tfoot>
          </table>
        )}

        {p.status === "cancelled" && p.cancelReason && (
          <p className="mt-3 font-semibold">
            Cancelled on {formatDate(p.cancelledAt)}: {p.cancelReason}
          </p>
        )}
        {receipt && p.mode === "cheque" && posted && <p className="mt-3 text-[8pt] text-neutral-600">Subject to realisation of the cheque.</p>}

        <footer className="mt-14 grid grid-cols-2 gap-16 break-inside-avoid text-center text-[8pt] text-neutral-600">
          <div className="border-t border-neutral-500 pt-1">{receipt ? "Customer" : "Receiver's signature"}</div>
          <div className="border-t border-neutral-500 pt-1">For {d.company.legalName} · Authorised signatory</div>
        </footer>
        <p className="mt-4 text-[8pt] text-neutral-500">
          Prepared by {p.createdBy}
          {p.postedBy ? `, approved by ${p.postedBy}` : ""}. Computer-generated.
        </p>
      </div>
    </article>
  );
}

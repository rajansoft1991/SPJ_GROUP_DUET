"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useState, useSyncExternalStore } from "react";
import { createPortal, flushSync } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { ArrowLeft, Printer } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { amountInWords, amountOrBlank, formatAmount, useFinance, useFinanceCall, type JournalPrint } from "@/lib/finance";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { FinancePage, formatDate, Loaded } from "./shared";

const subscribe = () => () => {};

export function JournalPrintRoute() {
  const { entryId } = useParams<{ entryId: string }>();
  return <JournalPrintView key={entryId} entryId={entryId} />;
}

/** Print preview of a journal voucher. Print counts an approved copy, then opens the print dialog. */
function JournalPrintView({ entryId }: { entryId: string }) {
  const { href } = useCompany();
  const res = useFinance<JournalPrint>(`journals/${entryId}/print`);
  const { call, refresh } = useFinanceCall();
  const [copy, setCopy] = useState<number | null>(null);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);

  const print = useMutation({
    mutationFn: () => call<{ printCount: number }>(`journals/${entryId}/print`, "POST"),
    onSuccess: ({ printCount }) => {
      flushSync(() => setCopy(printCount || null));
      window.print();
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <FinancePage resource="finance.journal" title={res.data?.entry.number ? `Print ${res.data.entry.number}` : "Print journal"} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Link href={href(`finance/journals/${entryId}`)} className={buttonClass("ghost", "sm")}>
          <ArrowLeft />
          Back to the entry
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
            {d.entry.status !== "posted" && (
              <Alert className="mx-auto mb-4 max-w-[210mm]" title={d.entry.status === "draft" ? "This is a draft" : "This journal is cancelled"}>
                It prints marked as such{d.entry.status === "draft" ? ", without a number" : ""}, and the copy is not counted.
              </Alert>
            )}
            <div className="mx-auto max-w-[210mm] overflow-x-auto rounded-sm shadow-lg ring-1 ring-black/5">
              <Paper d={d} copy={copy ?? (d.entry.printCount ? d.entry.printCount + 1 : 1)} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <Paper d={d} copy={copy ?? d.entry.printCount} />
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

function Paper({ d, copy }: { d: JournalPrint; copy: number }) {
  const e = d.entry;
  const posted = e.status === "posted";
  const manual = e.source === "manual" && !e.reversalOf;
  const kind = manual ? (e.voucherType === "CT" ? "Contra voucher" : e.voucherType === "RF" ? "Refund voucher" : "Journal voucher") : e.reversalOf ? "Reversing entry" : `Ledger posting · ${e.sourceLabel}`;
  const title = `${e.status === "draft" ? "Draft " : ""}${kind}${e.status === "cancelled" ? " — cancelled" : ""}`;
  const th = "border border-neutral-400 px-1.5 py-1 font-semibold";
  const td = "border border-neutral-300 px-1.5 py-1 align-top";

  return (
    <article className="relative min-w-[190mm] bg-white p-[8mm] font-sans text-[9.5pt] leading-snug text-neutral-900">
      {!posted && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden" aria-hidden>
          <span className="-rotate-30 text-[64pt] font-bold uppercase tracking-widest text-neutral-200">{e.status === "draft" ? "Draft" : "Cancelled"}</span>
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
            {posted && manual && copy > 0 && <p className="mt-0.5 text-[8pt] text-neutral-600">{copy === 1 ? "Original" : `Copy ${copy}`}</p>}
          </div>
        </header>

        <section className="grid grid-cols-2 border-b border-neutral-300">
          <div className="border-r border-neutral-300 py-2 pr-3">
            <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Books of</p>
            <p className="mt-0.5 font-semibold">{e.toBranch ? `${e.branch.name} and ${e.toBranch.name}` : e.branch.name}</p>
            <p className="mt-2 text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Narration</p>
            <p className="whitespace-pre-line">{e.narration}</p>
          </div>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] content-start gap-x-3 gap-y-0.5 py-2 pl-3">
            <dt className="text-neutral-500">Voucher no.</dt>
            <dd className="font-semibold">{e.number ?? "—"}</dd>
            <dt className="text-neutral-500">Date</dt>
            <dd>{formatDate(e.date)}</dd>
            {e.reference && (
              <>
                <dt className="text-neutral-500">Reference</dt>
                <dd>{e.reference}</dd>
              </>
            )}
          </dl>
        </section>

        <table className="mt-3 w-full border-collapse text-[8.5pt]">
          <thead className="bg-neutral-100">
            <tr>
              <th className={cn(th, "w-6")}>#</th>
              <th className={cn(th, "w-14")}>Code</th>
              <th className={cn(th, "text-left")}>Account</th>
              <th className={cn(th, "w-28 text-right")}>Debit</th>
              <th className={cn(th, "w-28 text-right")}>Credit</th>
            </tr>
          </thead>
          <tbody>
            {e.lines.map((l) => (
              <tr key={l.lineNo} className="break-inside-avoid">
                <td className={cn(td, "text-center")}>{l.lineNo}</td>
                <td className={cn(td, "text-center font-mono")}>{l.account.code}</td>
                <td className={cn(td, /[1-9]/.test(l.credit) && "pl-6")}>
                  {/[1-9]/.test(l.credit) ? "To " : ""}
                  {l.account.name}
                  {(l.party || l.narration || e.toBranch) && (
                    <span className="block text-[7.5pt] text-neutral-600">
                      {[l.party?.name, e.toBranch ? l.branch.name : "", l.narration].filter(Boolean).join(" · ")}
                    </span>
                  )}
                </td>
                <td className={cn(td, "text-right")}>{amountOrBlank(l.debit)}</td>
                <td className={cn(td, "text-right")}>{amountOrBlank(l.credit)}</td>
              </tr>
            ))}
          </tbody>
          <tfoot>
            <tr className="font-bold">
              <td className={cn(td, "text-right")} colSpan={3}>
                Total
              </td>
              <td className={cn(td, "text-right")}>{formatAmount(e.debit)}</td>
              <td className={cn(td, "text-right")}>{formatAmount(e.credit)}</td>
            </tr>
          </tfoot>
        </table>

        <section className="mt-3 space-y-2 break-inside-avoid">
          <p>
            <span className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Amount in words: </span>
            {amountInWords(e.total)}
          </p>
          {e.status === "cancelled" && e.cancelReason && (
            <p className="font-semibold">
              Cancelled on {formatDate(e.cancelledAt)}: {e.cancelReason}
            </p>
          )}
        </section>

        <footer className="mt-12 grid grid-cols-3 gap-8 break-inside-avoid text-center text-[8pt] text-neutral-600">
          {["Prepared by", "Checked by", "Approved by"].map((label) => (
            <div key={label} className="border-t border-neutral-500 pt-1">
              {label}
            </div>
          ))}
        </footer>
        <p className="mt-4 text-[8pt] text-neutral-500">
          {manual ? `Prepared by ${e.createdBy}${e.postedBy ? `, approved by ${e.postedBy}` : ""}.` : "Written by the system from the approved document."}{" "}
          Computer-generated.
        </p>
      </div>
    </article>
  );
}

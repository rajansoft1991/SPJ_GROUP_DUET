"use client";

import Link from "next/link";
import { useState, useSyncExternalStore } from "react";
import { createPortal, flushSync } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { ArrowLeft, Printer } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { costOf, formatAmount, parseFixed, parseQty, trimZeros, useMfg, useMfgCall, type OrderResponse } from "@/lib/manufacturing";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Alert } from "@/components/ui/display";
import { useCompany } from "@/components/shell/context";
import { formatDate, Loaded, MfgPage, useSeesCost } from "./shared";

const subscribe = () => () => {};
const N = (n: number) => BigInt(n);

/** Print preview of a production order: the job sheet for the floor, and the costing once completed. */
export function OrderPrintView({ orderId }: { orderId: string }) {
  const { href } = useCompany();
  const q = useMfg<OrderResponse>(`production/${orderId}`);
  const { call, refresh } = useMfgCall();
  const seesCost = useSeesCost();
  const [copy, setCopy] = useState<number | null>(null);
  const inBrowser = useSyncExternalStore(subscribe, () => true, () => false);

  const print = useMutation({
    mutationFn: () => call<{ printCount: number }>(`production/${orderId}/print`, "POST"),
    onSuccess: ({ printCount }) => {
      flushSync(() => setCopy(printCount || null));
      window.print();
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  return (
    <MfgPage resource="manufacturing.production_order" title={q.data?.order.number ? `Print ${q.data.order.number}` : "Print production order"} bare>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Link href={href(`manufacturing/production/${orderId}`)} className={buttonClass("ghost", "sm")}>
          <ArrowLeft />
          Back to the order
        </Link>
        {q.data?.can.print && (
          <Button onClick={() => print.mutate()} loading={print.isPending}>
            <Printer />
            Print
          </Button>
        )}
      </div>
      <Loaded query={q} rows={10}>
        {(d) => (
          <>
            {d.order.status !== "completed" && (
              <Alert className="mx-auto mb-4 max-w-[210mm]" title={d.order.status === "draft" ? "This is a draft" : "This order is cancelled"}>
                It prints marked as such{d.order.status === "draft" ? (seesCost ? ", with estimated costs and no number" : " and no number") : ""}, and the copy is not counted.
              </Alert>
            )}
            <div className="mx-auto max-w-[210mm] overflow-x-auto rounded-sm shadow-lg ring-1 ring-black/5">
              <Paper d={d} copy={copy ?? d.order.printCount + 1} />
            </div>
            {inBrowser &&
              createPortal(
                <div data-print-root>
                  <Paper d={d} copy={copy ?? d.order.printCount} />
                </div>,
                document.body,
              )}
          </>
        )}
      </Loaded>
    </MfgPage>
  );
}

function Paper({ d, copy }: { d: OrderResponse; copy: number }) {
  const o = d.order;
  const seesCost = useSeesCost();
  const done = o.status === "completed";
  const draft = o.status === "draft";
  const th = "border border-neutral-400 px-1.5 py-1 font-semibold";
  const td = "border border-neutral-300 px-1.5 py-1 align-top";
  const lineCost = (l: OrderResponse["lines"][number]) => (draft ? costOf(parseQty(l.qty) ?? N(0), l.item.rate) : (parseFixed(l.value, 2) ?? N(0)));
  const material = d.lines.reduce((s, l) => s + lineCost(l), N(0));
  const overhead = parseFixed(o.overhead, 2) ?? N(0);
  const outputs = d.outputs ?? [];
  const byproducts = outputs.reduce((s, x) => s + (parseFixed(x.value, 2) ?? N(0)), N(0));
  const total = material + overhead - byproducts;

  return (
    <article className="relative min-w-[190mm] bg-white p-[8mm] font-sans text-[9.5pt] leading-snug text-neutral-900">
      {!done && (
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden" aria-hidden>
          <span className="-rotate-30 text-[64pt] font-bold uppercase tracking-widest text-neutral-200">{draft ? "Draft" : "Cancelled"}</span>
        </div>
      )}
      <div className="relative">
        <header className="flex items-start justify-between gap-6 border-b-2 border-neutral-800 pb-3">
          <div className="min-w-0">
            <h1 className="text-[15pt] font-bold leading-tight">{d.company.name}</h1>
            {d.company.address && <p className="mt-1 text-neutral-700">{d.company.address}</p>}
            {d.company.gstin && (
              <p className="mt-0.5">
                GSTIN <span className="font-mono font-semibold">{d.company.gstin}</span>
              </p>
            )}
          </div>
          <div className="shrink-0 text-right">
            <p className="text-[13pt] font-bold uppercase tracking-wide">
              {draft ? "Draft " : ""}Production order{o.status === "cancelled" ? " — cancelled" : ""}
            </p>
            {done && copy > 0 && <p className="mt-0.5 text-[8pt] text-neutral-600">{copy === 1 ? "Original" : `Copy ${copy}`}</p>}
          </div>
        </header>

        <section className="grid grid-cols-2 border-b border-neutral-300">
          <div className="border-r border-neutral-300 py-2 pr-3">
            <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Product</p>
            <p className="mt-0.5 font-semibold">{o.item.name}</p>
            <p className="text-neutral-700">
              {o.item.code} · {trimZeros(o.qty)} {o.item.unit} to make
            </p>
            {o.bomCode && <p className="text-neutral-700">BOM {o.bomCode} · {o.bomName}</p>}
          </div>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] content-start gap-x-3 gap-y-0.5 py-2 pl-3">
            <dt className="text-neutral-500">Order no.</dt>
            <dd className="font-semibold">{o.number ?? "—"}</dd>
            <dt className="text-neutral-500">Date</dt>
            <dd>{formatDate(o.date)}</dd>
            <dt className="text-neutral-500">Location</dt>
            <dd>{o.branch}</dd>
            {o.reference && (
              <>
                <dt className="text-neutral-500">Reference</dt>
                <dd>{o.reference}</dd>
              </>
            )}
          </dl>
        </section>

        <table className="mt-3 w-full border-collapse text-[8.5pt]">
          <thead className="bg-neutral-100">
            <tr>
              <th className={cn(th, "w-6")}>#</th>
              <th className={cn(th, "text-left")}>Component</th>
              <th className={cn(th, "text-right")}>Quantity</th>
              {seesCost && <th className={cn(th, "text-right")}>{draft ? "Estimated cost" : "Cost"}</th>}
              <th className={cn(th, "w-24")}>Issued by</th>
            </tr>
          </thead>
          <tbody>
            {d.lines.map((l, i) => (
              <tr key={l.item.id} className="break-inside-avoid">
                <td className={cn(td, "text-center")}>{i + 1}</td>
                <td className={td}>
                  {l.item.name} <span className="text-neutral-500">({l.item.code})</span>
                  {l.note && <span className="block text-[7.5pt] text-neutral-600">{l.note}</span>}
                </td>
                <td className={cn(td, "whitespace-nowrap text-right")}>
                  {trimZeros(l.qty)} {l.item.unit}
                </td>
                {seesCost && <td className={cn(td, "text-right")}>{formatAmount(lineCost(l))}</td>}
                <td className={td} />
              </tr>
            ))}
          </tbody>
          {seesCost && (
          <tfoot>
            <tr>
              <td className={cn(td, "text-right")} colSpan={3}>
                Materials
              </td>
              <td className={cn(td, "text-right")}>{formatAmount(material)}</td>
              <td className={td} />
            </tr>
            <tr>
              <td className={cn(td, "text-right")} colSpan={3}>
                Overhead
              </td>
              <td className={cn(td, "text-right")}>{formatAmount(overhead)}</td>
              <td className={td} />
            </tr>
            {byproducts > N(0) && (
              <tr>
                <td className={cn(td, "text-right")} colSpan={3}>
                  Less by-products and scrap ({outputs.map((x) => `${x.item.name} ${trimZeros(x.qty)} ${x.item.unit} @ ₹${x.rate}`).join("; ")})
                </td>
                <td className={cn(td, "text-right")}>−{formatAmount(byproducts)}</td>
                <td className={td} />
              </tr>
            )}
            <tr className="font-bold">
              <td className={cn(td, "text-right")} colSpan={3}>
                Cost of {trimZeros(o.qty)} {o.item.unit}
              </td>
              <td className={cn(td, "text-right")}>₹{formatAmount(total)}</td>
              <td className={td} />
            </tr>
          </tfoot>
          )}
        </table>

        <section className="mt-3 space-y-2 break-inside-avoid">
          {o.notes && (
            <div>
              <p className="text-[8pt] font-semibold uppercase tracking-wide text-neutral-500">Notes</p>
              <p className="whitespace-pre-line text-neutral-700">{o.notes}</p>
            </div>
          )}
          {o.status === "cancelled" && o.cancelReason && (
            <p className="font-semibold">
              Cancelled on {formatDate(o.cancelledAt)}: {o.cancelReason}
            </p>
          )}
        </section>

        <footer className="mt-12 grid grid-cols-3 gap-8 break-inside-avoid text-center text-[8pt] text-neutral-600">
          {["Stores", "Production supervisor", "Quality checked"].map((label) => (
            <div key={label} className="border-t border-neutral-500 pt-1">
              {label}
            </div>
          ))}
        </footer>
        <p className="mt-4 text-[8pt] text-neutral-500">Internal production order. Computer-generated.</p>
      </div>
    </article>
  );
}

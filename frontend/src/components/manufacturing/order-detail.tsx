"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Ban, BookOpen, CheckCircle2, Pencil, Printer, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { canOverrideNegative, isShortStock } from "@/lib/negative-stock";
import { can } from "@/lib/permissions";
import {
  costOf,
  formatAmount,
  mulDiv,
  ORDER_STATUS_LABEL,
  ORDER_TONE,
  parseFixed,
  parseQty,
  trimZeros,
  useMfg,
  useMfgCall,
  type OrderResponse,
} from "@/lib/manufacturing";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { fieldErrors, formatDate, Loaded, MfgPage, useSeesCost } from "./shared";
import { OrderDialog } from "./orders";

const N = (n: number) => BigInt(n);

export function OrderDetailView({ orderId }: { orderId: string }) {
  const q = useMfg<OrderResponse>(`production/${orderId}`);
  return (
    <MfgPage resource="manufacturing.production_order" title={q.data?.order.number ?? "Production order"} bare>
      <Loaded query={q} rows={8}>
        {(d) => <Detail data={d} />}
      </Loaded>
    </MfgPage>
  );
}

type Dialog = "complete" | "delete" | "cancel" | "edit" | null;

function Detail({ data }: { data: OrderResponse }) {
  const { order: o, lines, outputs, can: allowed } = data;
  const { href, perms } = useCompany();
  const cost = useSeesCost();
  const router = useRouter();
  const { call, refresh } = useMfgCall();
  const [dialog, setDialog] = useState<Dialog>(null);
  const [reason, setReason] = useState("");
  const [override, setOverride] = useState(false);
  const mayOverride = canOverrideNegative(perms, o.branchId);
  const draft = o.status === "draft";
  const canJournal = can(perms, "finance.journal", "VIEW", null);

  const complete = useMutation({
    mutationFn: () => call<{ number: string }>(`production/${o.id}/complete`, "POST", { version: o.version, overrideNegativeStock: override }),
    onSuccess: ({ number }) => {
      toast.success(`Production order ${number} completed.`);
      setDialog(null);
      setOverride(false);
      refresh();
    },
    onError: (e) => {
      if (isShortStock(e) && mayOverride && !override) {
        setOverride(true);
        return;
      }
      toast.error(errorMessage(e), { duration: 10000 });
      setDialog(null);
      setOverride(false);
    },
  });
  const remove = useMutation({
    mutationFn: () => call<void>(`production/${o.id}`, "DELETE"),
    onSuccess: () => {
      toast.success("Draft deleted.");
      refresh();
      router.push(href("manufacturing/production"));
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const cancel = useMutation({
    mutationFn: () => call<void>(`production/${o.id}/cancel`, "POST", { reason }),
    onSuccess: () => {
      toast.success(`Production order ${o.number} cancelled.`);
      setDialog(null);
      refresh();
    },
  });
  const cancelErrors = fieldErrors(cancel.error);

  // A draft shows today's estimate from component rates; a completed order shows the cost taken from stock.
  const estimate = lines.reduce((s, l) => s + costOf(parseQty(l.qty) ?? N(0), l.item.rate), N(0));
  const overhead = parseFixed(o.overhead, 2) ?? N(0);
  const material = draft ? estimate : (parseFixed(o.materialCost, 2) ?? N(0));
  const byproducts = draft
    ? outputs.reduce((s, x) => s + (parseFixed(x.value, 2) ?? N(0)), N(0))
    : (parseFixed(o.byproductValue, 2) ?? N(0));
  const total = draft ? estimate + overhead - byproducts : (parseFixed(o.totalCost, 2) ?? N(0));
  const made = parseQty(o.qty) ?? N(1);
  const unit = made > N(0) ? mulDiv(total, N(1000), N(1), made) : N(0);
  const shortOf = (l: OrderResponse["lines"][number]) => l.onHand !== null && (parseQty(l.onHand) ?? N(0)) < (parseQty(l.qty) ?? N(0));
  const short = draft && lines.some(shortOf);

  return (
    <>
      <PageHeader
        title={o.number ?? "Draft production order"}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <Badge tone={ORDER_TONE[o.status]}>{ORDER_STATUS_LABEL[o.status]}</Badge>
            <span>
              {trimZeros(o.qty)} {o.item.unit} of {o.item.name} · {o.branch}
            </span>
          </span>
        }
        crumbs={[{ label: "Manufacturing" }, { label: "Production orders", href: href("manufacturing/production") }, { label: o.number ?? "Draft" }]}
        actions={
          <>
            {allowed.delete && (
              <Button variant="ghost" className="text-destructive" onClick={() => setDialog("delete")}>
                <Trash2 />
                Delete
              </Button>
            )}
            {allowed.cancel && (
              <Button variant="outline" onClick={() => setDialog("cancel")}>
                <Ban />
                Cancel order
              </Button>
            )}
            {allowed.print && (
              <Link href={href(`manufacturing/production/${o.id}/print`)} className={buttonClass("outline")}>
                <Printer />
                Print
              </Link>
            )}
            {allowed.edit && (
              <Button variant={allowed.complete ? "outline" : "primary"} onClick={() => setDialog("edit")}>
                <Pencil />
                Edit
              </Button>
            )}
            {allowed.complete && (
              <Button onClick={() => setDialog("complete")}>
                <CheckCircle2 />
                Complete
              </Button>
            )}
          </>
        }
      />

      {o.status === "cancelled" && (
        <Alert tone="error" title={`Cancelled on ${formatDate(o.cancelledAt)}`} className="mb-6">
          {o.cancelReason} The components went back into stock, the finished goods came out, and the accounting entry was reversed.
        </Alert>
      )}
      {draft && !allowed.complete && (
        <Alert className="mb-6" title="Waiting to be completed">
          This draft has not moved any stock yet. Someone who can approve production orders at {o.branch} needs to complete it.
        </Alert>
      )}
      {short && (
        <Alert tone="error" className="mb-6" title={`Not enough stock at ${o.branch}`}>
          Some components are short at today&apos;s stock, so completing the order will be refused. Receive or transfer the stock first, or change the quantities.
        </Alert>
      )}

      <div className="mb-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <Stat label="Quantity made" value={`${trimZeros(o.qty)} ${o.item.unit}`} />
        {cost && <Stat label={draft ? "Materials (estimate)" : "Materials at cost"} value={`₹${formatAmount(material)}`} />}
        {cost && <Stat label="Overhead" value={`₹${formatAmount(overhead)}`} />}
        {cost && <Stat label={draft ? "Total (estimate)" : "Total cost"} value={`₹${formatAmount(total)}`} hint={`₹${formatAmount(unit)} per ${o.item.unit}`} />}
      </div>

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <dl className="grid gap-x-6 gap-y-3 border-b p-5 text-sm sm:grid-cols-2 lg:grid-cols-4">
            <Info label="Product" value={`${o.item.name} (${o.item.code})`} />
            <Info label="Bill of materials" value={o.bomCode ? `${o.bomCode} · ${o.bomName}` : "—"} />
            <Info label="Date" value={formatDate(o.date)} />
            <Info label="Reference" value={o.reference || "—"} />
          </dl>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[36rem] text-sm">
              <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="w-8 px-4 py-2.5 font-medium">#</th>
                  <th className="px-2 py-2.5 font-medium">Component</th>
                  <th className="px-2 py-2.5 text-right font-medium">Quantity used</th>
                  {draft && <th className="px-2 py-2.5 text-right font-medium">In stock now</th>}
                  {cost && <th className="px-4 py-2.5 text-right font-medium">{draft ? "Estimated cost" : "Cost"}</th>}
                </tr>
              </thead>
              <tbody>
                {lines.map((l, i) => (
                  <tr key={l.item.id} className="border-t align-top">
                    <td className="px-4 py-3 text-muted-foreground tabular-nums">{i + 1}</td>
                    <td className="px-2 py-3">
                      {l.item.name}
                      <div className="text-[0.75rem] text-muted-foreground">
                        <code>{l.item.code}</code>
                        {l.note && ` · ${l.note}`}
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums">
                      {trimZeros(l.qty)} <span className="text-muted-foreground">{l.item.unit}</span>
                    </td>
                    {draft && (
                      <td className={cn("whitespace-nowrap px-2 py-3 text-right tabular-nums", shortOf(l) ? "font-medium text-destructive" : "text-muted-foreground")}>
                        {l.onHand === null ? "—" : trimZeros(l.onHand)}
                        {shortOf(l) && <div className="text-[0.75rem]">Short</div>}
                      </td>
                    )}
                    {cost && (
                      <td className="px-4 py-3 text-right tabular-nums">
                        {formatAmount(draft ? costOf(parseQty(l.qty) ?? N(0), l.item.rate) : l.value)}
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
              {cost && (
              <tfoot>
                <tr className="border-t bg-muted/30">
                  <td colSpan={draft ? 4 : 3} className="px-4 py-2 text-right text-muted-foreground">
                    Materials
                  </td>
                  <td className="px-4 py-2 text-right tabular-nums">{formatAmount(material)}</td>
                </tr>
                <tr className="bg-muted/30">
                  <td colSpan={draft ? 4 : 3} className="px-4 py-2 text-right text-muted-foreground">
                    Overhead
                  </td>
                  <td className="px-4 py-2 text-right tabular-nums">{formatAmount(overhead)}</td>
                </tr>
                {byproducts > N(0) && (
                  <tr className="bg-muted/30">
                    <td colSpan={draft ? 4 : 3} className="px-4 py-2 text-right text-muted-foreground">
                      Less by-products and scrap
                    </td>
                    <td className="px-4 py-2 text-right tabular-nums">−{formatAmount(byproducts)}</td>
                  </tr>
                )}
                <tr className="border-t bg-muted/30">
                  <td colSpan={draft ? 4 : 3} className="px-4 py-3 text-right font-semibold">
                    Cost of {trimZeros(o.qty)} {o.item.unit}
                  </td>
                  <td className="px-4 py-3 text-right text-base font-semibold tabular-nums">₹{formatAmount(total)}</td>
                </tr>
              </tfoot>
              )}
            </table>
          </div>
          {outputs.length > 0 && (
            <div className="overflow-x-auto border-t">
              <table className="w-full min-w-[36rem] text-sm">
                <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                  <tr>
                    <th className="w-8 px-4 py-2.5 font-medium">#</th>
                    <th className="px-2 py-2.5 font-medium">By-product or scrap</th>
                    <th className="px-2 py-2.5 text-right font-medium">Quantity</th>
                    {cost && <th className="px-2 py-2.5 text-right font-medium">Rate</th>}
                    {cost && <th className="px-4 py-2.5 text-right font-medium">Value</th>}
                  </tr>
                </thead>
                <tbody>
                  {outputs.map((x, i) => (
                    <tr key={x.item.id} className="border-t align-top">
                      <td className="px-4 py-3 text-muted-foreground tabular-nums">{i + 1}</td>
                      <td className="px-2 py-3">
                        {x.item.name}
                        <div className="text-[0.75rem] text-muted-foreground">
                          <code>{x.item.code}</code>
                          {x.note && ` · ${x.note}`}
                        </div>
                      </td>
                      <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums">
                        {trimZeros(x.qty)} <span className="text-muted-foreground">{x.item.unit}</span>
                      </td>
                      {cost && <td className="px-2 py-3 text-right tabular-nums">{x.rate}</td>}
                      {cost && <td className="px-4 py-3 text-right tabular-nums">{formatAmount(x.value)}</td>}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {o.notes && (
            <div className="border-t p-5 text-sm">
              <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Notes</p>
              <p className="whitespace-pre-line">{o.notes}</p>
            </div>
          )}
        </Card>

        <div className="space-y-6">
          <Card className="h-fit">
            <CardHeader title="History" />
            <CardBody>
              <ol className="relative space-y-4 border-l pl-4 text-sm">
                <Event at={o.createdAt} who={o.createdBy} what="Drafted" />
                {o.completedAt && <Event at={o.completedAt} who={o.completedBy} what={`Completed as ${o.number}`} tone="success" />}
                {o.cancelledAt && <Event at={o.cancelledAt} who={null} what="Cancelled" tone="danger" />}
              </ol>
              {!draft && (
                <p className="mt-4 text-[0.8125rem] text-muted-foreground">
                  {o.printCount === 0 ? "Not printed yet." : `Printed ${o.printCount} time${o.printCount === 1 ? "" : "s"}.`}
                </p>
              )}
            </CardBody>
          </Card>
          {!draft && (
            <Card className="h-fit">
              <CardBody className="space-y-2 text-[0.8125rem] text-muted-foreground">
                <p>
                  {o.status === "completed"
                    ? cost
                      ? `On completion the components left ${o.branch} at their average cost and the finished goods came in at ₹${formatAmount(unit)} each${byproducts > N(0) ? `, after taking off ₹${formatAmount(byproducts)} for the by-products and scrap brought into stock` : ""}. The overhead is credited to Production overheads absorbed.`
                      : `On completion the components left ${o.branch} and the finished goods came in.`
                    : "Cancelling wrote the opposite stock movements and reversed the accounting entry, dated like the original."}
                </p>
                <div className="flex flex-wrap gap-2">
                  {can(perms, "inventory.stock_ledger", "VIEW", null) && (
                    <Link href={href(`inventory/ledger?view=moves&item=${o.item.id}`)} className={buttonClass("outline", "sm")}>
                      <BookOpen />
                      Stock ledger
                    </Link>
                  )}
                  {o.entryId && canJournal && (
                    <Link href={href(`finance/journals/${o.entryId}`)} className={buttonClass("outline", "sm")}>
                      <BookOpen />
                      Journal entry
                    </Link>
                  )}
                </div>
              </CardBody>
            </Card>
          )}
        </div>
      </div>

      {dialog === "edit" && <OrderDialog data={data} onClose={() => setDialog(null)} />}

      <ConfirmDialog
        open={dialog === "complete"}
        onOpenChange={(v) => !v && setDialog(null)}
        title={override ? "Complete below zero?" : "Complete this production order?"}
        confirmLabel={override ? "Override and complete" : "Complete"}
        loading={complete.isPending}
        onConfirm={() => complete.mutate()}
      >
        {override && <p className="mb-2">{complete.error instanceof ApiError ? complete.error.message : "There is not enough stock."} You can complete anyway. The override is recorded.</p>}
        <p>
          The components leave the stock of {o.branch}{cost ? " at their average cost" : ""} and {trimZeros(o.qty)} {o.item.unit} of {o.item.name} come in on {formatDate(o.date)}{cost ? `, at the cost of the components plus ₹${formatAmount(overhead)} overhead` : ""}. The order gets the next production number of {o.branch} and is posted to the books.
        </p>
        <p>After that it cannot be edited, only cancelled.</p>
      </ConfirmDialog>

      <ConfirmDialog
        open={dialog === "delete"}
        onOpenChange={(v) => !v && setDialog(null)}
        title="Delete this draft?"
        confirmLabel="Delete draft"
        destructive
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      >
        <p>The draft is removed. It never moved any stock and never had a number, so nothing else changes.</p>
        <p className="mt-2">It moves to the Recycle Bin under Administration, where it can be restored.</p>
      </ConfirmDialog>

      <FormDialog
        open={dialog === "cancel"}
        onOpenChange={(v) => {
          if (!v) {
            setDialog(null);
            cancel.reset();
          }
        }}
        title={`Cancel ${o.number}?`}
        description={`The components go back into the stock of ${o.branch} and the finished goods come out, so all ${trimZeros(o.qty)} ${o.item.unit} must still be there. The accounting entry is reversed. The number stays used.`}
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Keep it
            </Button>
            <Button variant="destructive" form="po-cancel" type="submit" loading={cancel.isPending}>
              Cancel order
            </Button>
          </>
        }
      >
        <form
          id="po-cancel"
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            cancel.mutate();
          }}
        >
          {cancel.error && !cancelErrors.reason && <Alert tone="error">{errorMessage(cancel.error)}</Alert>}
          <Field label="Reason" htmlFor="po-cancel-reason" error={cancelErrors.reason} hint="Kept in the audit log.">
            <Textarea id="po-cancel-reason" autoFocus required minLength={3} maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} />
          </Field>
        </form>
      </FormDialog>
    </>
  );
}

function Stat({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <Card className="p-4">
      <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">{label}</p>
      <p className="mt-1 text-lg font-semibold tabular-nums">{value}</p>
      {hint && <p className="text-[0.8125rem] text-muted-foreground">{hint}</p>}
    </Card>
  );
}

function Info({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div>
      <dt className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 font-medium">{value}</dd>
    </div>
  );
}

function Event({ at, who, what, tone }: { at: string; who: string | null; what: string; tone?: "success" | "danger" }) {
  return (
    <li>
      <span
        className={cn(
          "absolute -left-[0.3125rem] mt-1.5 size-2.5 rounded-full border-2 border-card bg-muted-foreground",
          tone === "success" && "bg-success",
          tone === "danger" && "bg-destructive",
        )}
      />
      <p className="font-medium">{what}</p>
      <p className="text-[0.8125rem] text-muted-foreground">
        {who ? `${who} · ` : ""}
        {formatDateTime(at)}
      </p>
    </li>
  );
}

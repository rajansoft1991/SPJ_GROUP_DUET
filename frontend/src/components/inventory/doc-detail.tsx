"use client";

import Link from "next/link";
import { EWayBillCard } from "@/components/ewaybill/panel";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowRight, Ban, BookOpen, CheckCircle2, PackageCheck, Pencil, Printer, Trash2, Truck } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { canOverrideNegative, isShortStock } from "@/lib/negative-stock";
import { can } from "@/lib/permissions";
import { DOC_KIND, formatAmount, formatQty, isNegative, rupees, useInventory, useInventoryCall, type StockDoc, type StockDocKind } from "@/lib/inventory";
import { usesGST } from "@/lib/documents";
import { formYearDates } from "@/lib/fiscal-year";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { fieldErrors, formatDate, InventoryPage, Loaded, StatusBadge } from "./shared";

export function StockDocDetailView({ kind, docId }: { kind: StockDocKind; docId: string }) {
  const k = DOC_KIND[kind];
  const doc = useInventory<StockDoc>(`${kind}s/${docId}`);
  return (
    <InventoryPage resource={k.resource} title={doc.data?.number ?? k.title} bare>
      <Loaded query={doc} rows={8}>
        {(d) => <Detail kind={kind} doc={d} />}
      </Loaded>
    </InventoryPage>
  );
}

type Dialog = "approve" | "delete" | "cancel" | "receive" | null;

/** Today on this device, as YYYY-MM-DD. */
const localToday = () => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());

function Detail({ kind, doc: d }: { kind: StockDocKind; doc: StockDoc }) {
  const k = DOC_KIND[kind];
  const transfer = kind === "transfer";
  const Noun = transfer ? "Transfer" : "Adjustment";
  const { href, perms, branchId, company, companyId } = useCompany();
  const yearDates = formYearDates(companyId, localToday(), company.fiscalYearStart);
  const router = useRouter();
  const { call, refresh } = useInventoryCall();
  const [dialog, setDialog] = useState<Dialog>(null);
  const [reason, setReason] = useState("");
  const [override, setOverride] = useState(false);
  const mayOverride = canOverrideNegative(perms, d.branch.id);
  const [received, setReceived] = useState(yearDates.max);
  const [receiptNote, setReceiptNote] = useState("");
  const canLedger = can(perms, "inventory.stock_ledger", "VIEW", branchId);
  const cost = d.can.cost !== false; // without the right to see costs the API leaves rates and values out

  const approve = useMutation({
    mutationFn: () => call<{ number: string }>(`${kind}s/${d.id}/approve`, "POST", override ? { overrideNegativeStock: true } : undefined),
    onSuccess: ({ number }) => {
      toast.success(`${Noun} ${number} approved.`);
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
    mutationFn: () => call<void>(`${kind}s/${d.id}`, "DELETE"),
    onSuccess: () => {
      toast.success("Draft deleted.");
      refresh();
      router.push(href(k.path));
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const cancel = useMutation({
    mutationFn: () => call<void>(`${kind}s/${d.id}/cancel`, "POST", { reason, overrideNegativeStock: override }),
    onSuccess: () => {
      toast.success(`${Noun} ${d.number} cancelled.`);
      setDialog(null);
      setOverride(false);
      refresh();
    },
    onError: (e) => {
      if (isShortStock(e) && mayOverride && !override) setOverride(true);
    },
  });
  const cancelErrors = fieldErrors(cancel.error);
  const receive = useMutation({
    mutationFn: () => call<void>(`${kind}s/${d.id}/receive`, "POST", { date: received, note: receiptNote, version: d.version }),
    onSuccess: () => {
      toast.success(`${Noun} ${d.number} received at ${d.toBranch?.name}.`);
      setDialog(null);
      refresh();
    },
  });
  const receiveErrors = fieldErrors(receive.error);
  const short = d.status === "draft" && d.lines.some((l) => afterOf(kind, l.onHand, l.quantity)?.startsWith("-"));

  return (
    <>
      <PageHeader
        title={d.number ?? `Draft ${k.noun}`}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <StatusBadge status={d.status} />
            {d.inTransit && <Badge tone="warning">In transit</Badge>}
            {d.supplyType === "inter" && <Badge tone="primary">{usesGST(d.date) ? "Tax invoice · IGST" : "Tax invoice · CST"}</Badge>}
            {d.reasonLabel && <Badge tone="neutral">{d.reasonLabel}</Badge>}
            <span className="inline-flex flex-wrap items-center gap-1.5">
              {d.branch.name}
              {d.toBranch && (
                <>
                  <ArrowRight className="size-3.5" />
                  {d.toBranch.name}
                </>
              )}
              {" · "}
              {d.lines.length} line{d.lines.length === 1 ? "" : "s"}
              {cost && ` · ${rupees(d.value)}`}
            </span>
          </span>
        }
        crumbs={[{ label: "Inventory" }, { label: k.title, href: href(k.path) }, { label: d.number ?? "Draft" }]}
        actions={
          <>
            {d.can.delete && (
              <Button variant="ghost" className="text-destructive" onClick={() => setDialog("delete")}>
                <Trash2 />
                Delete
              </Button>
            )}
            {d.can.cancel && (
              <Button variant="outline" onClick={() => setDialog("cancel")}>
                <Ban />
                Cancel {k.noun}
              </Button>
            )}
            {d.can.print && (
              <Link href={href(`${k.path}/${d.id}/print`)} className={buttonClass("outline")}>
                <Printer />
                {transfer ? "Challan" : "Print"}
              </Link>
            )}
            {d.can.edit && (
              <Link href={href(`${k.path}/${d.id}/edit`)} className={buttonClass(d.can.approve ? "outline" : "primary")}>
                <Pencil />
                Edit
              </Link>
            )}
            {d.can.receive && (
              <Button onClick={() => setDialog("receive")}>
                <PackageCheck />
                Receive goods
              </Button>
            )}
            {d.can.approve && (
              <Button onClick={() => setDialog("approve")}>
                <CheckCircle2 />
                Approve
              </Button>
            )}
          </>
        }
      />

      {d.inTransit && (
        <Alert tone="info" title={`In transit to ${d.toBranch?.name}`} className="mb-6">
          The goods left {d.branch.name} on {formatDate(d.date)}. They join the stock of {d.toBranch?.name} when it confirms they arrived.
        </Alert>
      )}
      {d.status === "cancelled" && (
        <Alert tone="error" title={`Cancelled on ${formatDate(d.cancelledAt)} by ${d.cancelledBy ?? "someone"}`} className="mb-6">
          {d.cancelReason} The stock it moved has been put back.
        </Alert>
      )}
      {d.status === "draft" && !d.can.approve && (
        <Alert className="mb-6" title="Waiting for approval">
          This draft has not changed any stock yet. Someone who can approve {k.noun}s at {d.branch.name} needs to approve it.
        </Alert>
      )}
      {short && (
        <Alert tone="error" className="mb-6" title={`Not enough stock at ${d.branch.name}`}>
          At today&apos;s stock, some lines would take {d.branch.name} below zero. Approval is refused unless this branch is allowed to go below zero, or you override with the right. Count the stock, or change the quantities.
        </Alert>
      )}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <dl className="grid gap-x-6 gap-y-3 border-b p-5 text-sm sm:grid-cols-2 lg:grid-cols-4">
            <Info label={transfer ? "From" : "Branch"} value={d.branch.name} />
            {transfer ? <Info label="To" value={d.toBranch?.name ?? "—"} /> : <Info label="Reason" value={d.reasonLabel} />}
            <Info label="Date" value={formatDate(d.date)} />
            <Info label="Reference" value={d.reference || "—"} />
          </dl>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[40rem] text-sm">
              <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="w-8 px-4 py-2.5 font-medium">#</th>
                  <th className="px-2 py-2.5 font-medium">Item</th>
                  <th className="px-2 py-2.5 text-right font-medium">{transfer ? "Qty sent" : "Change"}</th>
                  {d.status === "draft" && <th className="px-2 py-2.5 text-right font-medium">In stock now</th>}
                  {cost && <th className="px-2 py-2.5 text-right font-medium">Rate</th>}
                  {cost && <th className="px-4 py-2.5 text-right font-medium">Value</th>}
                </tr>
              </thead>
              <tbody>
                {d.lines.map((l, i) => {
                  const after = afterOf(kind, l.onHand, l.quantity);
                  const out = l.quantity.startsWith("-");
                  return (
                    <tr key={l.itemId} className="border-t align-top">
                      <td className="px-4 py-3 text-muted-foreground tabular-nums">{i + 1}</td>
                      <td className="px-2 py-3">
                        {canLedger ? (
                          <Link href={href(`inventory/ledger?view=moves&item=${l.itemId}`)} className="hover:underline">
                            {l.name}
                          </Link>
                        ) : (
                          l.name
                        )}
                        <div className="text-[0.75rem] text-muted-foreground">
                          <code>{l.code}</code> · HSN {l.hsn}
                          {l.gstRate && cost && ` · ${usesGST(d.date) ? "IGST" : "CST"} ${l.gstRate.replace(/\.?0+$/, "")}% ₹${formatAmount(l.igst)}`}
                          {l.note && ` · ${l.note}`}
                        </div>
                      </td>
                      <td className={cn("whitespace-nowrap px-2 py-3 text-right font-medium tabular-nums", !transfer && (out ? "text-destructive" : "text-success"))}>
                        {!transfer && !out && "+"}
                        {formatQty(l.quantity)} <span className="font-normal text-muted-foreground">{l.unit}</span>
                      </td>
                      {d.status === "draft" && (
                        <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums text-muted-foreground">
                          {formatQty(l.onHand)}
                          {after && (
                            <div className={cn("text-[0.75rem]", isNegative(after) && "font-medium text-destructive")}>then {formatQty(after)}</div>
                          )}
                        </td>
                      )}
                      {cost && <td className="px-2 py-3 text-right tabular-nums">{formatAmount(l.rate)}</td>}
                      {cost && (
                        <td className={cn("px-4 py-3 text-right font-medium tabular-nums", l.value.startsWith("-") && "text-destructive")}>
                          {formatAmount(l.value)}
                        </td>
                      )}
                    </tr>
                  );
                })}
              </tbody>
              {cost && (
                <tfoot>
                  <tr className="border-t bg-muted/30">
                    <td colSpan={d.status === "draft" ? 5 : 4} className="px-4 py-3 text-right font-semibold">
                      {transfer ? "Value sent, at purchase price" : "Net value"}
                    </td>
                    <td className={cn("px-4 py-3 text-right text-base font-semibold tabular-nums", d.value.startsWith("-") && "text-destructive")}>
                      {rupees(d.value)}
                    </td>
                  </tr>
                  {d.supplyType === "inter" && (
                    <>
                      <tr>
                        <td colSpan={d.status === "draft" ? 5 : 4} className="px-4 py-2 text-right text-muted-foreground">
                          {usesGST(d.date) ? "IGST" : "CST"} ({d.fromGstin} to {d.toGstin})
                        </td>
                        <td className="px-4 py-2 text-right tabular-nums">{rupees(d.igst)}</td>
                      </tr>
                      <tr className="border-t">
                        <td colSpan={d.status === "draft" ? 5 : 4} className="px-4 py-3 text-right font-semibold">
                          Invoice total
                        </td>
                        <td className="px-4 py-3 text-right text-base font-semibold tabular-nums">{rupees(d.total)}</td>
                      </tr>
                    </>
                  )}
                </tfoot>
              )}
            </table>
          </div>
          {d.notes && (
            <div className="border-t p-5 text-sm">
              <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Notes</p>
              <p className="whitespace-pre-line">{d.notes}</p>
            </div>
          )}
        </Card>

        <div className="space-y-6">
          {transfer && d.status !== "draft" && <EWayBillCard kind="transfer" docId={d.id} />}
          <Card className="h-fit">
            <CardHeader title="History" />
            <CardBody>
              <ol className="relative space-y-4 border-l pl-4 text-sm">
                <Event at={d.createdAt} who={d.createdBy} what="Drafted" />
                {d.updatedAt && d.updatedBy && <Event at={d.updatedAt} who={d.updatedBy} what="Last edited" />}
                {d.postedAt && <Event at={d.postedAt} who={d.postedBy} what={`Approved as ${d.number}`} tone="success" />}
                {transfer && d.receivedAt && d.postedAt !== d.receivedAt && (
                  <Event
                    at={d.receivedAt}
                    who={d.receivedBy}
                    what={`Received at ${d.toBranch?.name} on ${formatDate(d.receivedDate)}${d.receiptNote ? `: ${d.receiptNote}` : ""}`}
                    tone="success"
                  />
                )}
                {d.cancelledAt && <Event at={d.cancelledAt} who={d.cancelledBy} what="Cancelled" tone="danger" />}
              </ol>
              {d.status !== "draft" && (
                <p className="mt-4 text-[0.8125rem] text-muted-foreground">
                  {d.printCount === 0 ? "Not printed yet." : `Printed ${d.printCount} time${d.printCount === 1 ? "" : "s"}.`}
                </p>
              )}
            </CardBody>
          </Card>
          {d.status !== "draft" && canLedger && (
            <Card className="h-fit">
              <CardBody className="space-y-2 text-[0.8125rem] text-muted-foreground">
                <p>
                  {d.status === "posted"
                    ? transfer
                      ? d.inTransit
                        ? `On approval the goods left ${d.branch.name}. They are in transit until ${d.toBranch?.name} receives them.`
                        : `The goods left ${d.branch.name} on approval and reached ${d.toBranch?.name} on ${formatDate(d.receivedDate ?? d.date)}.`
                      : `On approval the stock of ${d.branch.name} changed by these lines.`
                    : "Cancelling wrote the opposite movements, dated like the original."}
                </p>
                <Link href={href("inventory/ledger?view=moves")} className={buttonClass("outline", "sm")}>
                  <BookOpen />
                  Stock ledger
                </Link>
              </CardBody>
            </Card>
          )}
        </div>
      </div>

      <ConfirmDialog
        open={dialog === "approve"}
        onOpenChange={(o) => {
          if (!o) {
            setDialog(null);
            setOverride(false);
          }
        }}
        title={override ? `Post this ${k.noun} below zero?` : `Approve this ${k.noun}?`}
        confirmLabel={override ? "Override and approve" : "Approve"}
        loading={approve.isPending}
        onConfirm={() => approve.mutate()}
      >
        {override && <p className="mb-2">{approve.error instanceof ApiError ? approve.error.message : "There is not enough stock."} You can post anyway. The override is recorded.</p>}
        <p>
          It gets the next {k.noun} number of {d.branch.name} for its financial year, and{" "}
          {transfer
            ? `the goods leave ${d.branch.name} on ${formatDate(d.date)}. They reach the stock of ${d.toBranch?.name} when it receives them.`
            : `the stock of ${d.branch.name} changes on ${formatDate(d.date)}.`}
        </p>
        <p>After that it cannot be edited or deleted, only cancelled.</p>
      </ConfirmDialog>

      <ConfirmDialog
        open={dialog === "delete"}
        onOpenChange={(o) => !o && setDialog(null)}
        title="Delete this draft?"
        confirmLabel="Delete draft"
        destructive
        loading={remove.isPending}
        onConfirm={() => remove.mutate()}
      >
        <p>The draft is removed from the list. It never moved any stock and never had a number, so nothing else changes.</p>
        <p className="mt-2">It moves to the Recycle Bin under Administration, where it can be restored.</p>
      </ConfirmDialog>

      <FormDialog
        open={dialog === "receive"}
        onOpenChange={(o) => {
          if (!o) {
            setDialog(null);
            receive.reset();
          }
        }}
        title={`Receive ${d.number} at ${d.toBranch?.name}?`}
        description={`The goods join the stock of ${d.toBranch?.name} on the date they arrived, at what they cost ${d.branch.name}. Check them against the challan first.`}
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Not yet
            </Button>
            <Button form="receive-form" type="submit" loading={receive.isPending}>
              <Truck />
              Receive goods
            </Button>
          </>
        }
      >
        <form
          id="receive-form"
          onSubmit={(e) => {
            e.preventDefault();
            receive.mutate();
          }}
          className="space-y-3"
        >
          {receive.error && !receiveErrors.date && !receiveErrors.note && <Alert tone="error">{errorMessage(receive.error)}</Alert>}
          <Field label="Date the goods arrived" htmlFor="receive-date" error={receiveErrors.date}>
            <Input
              id="receive-date"
              type="date"
              required
              min={d.date > yearDates.min ? d.date : yearDates.min}
              max={yearDates.max}
              value={received}
              aria-invalid={!!receiveErrors.date}
              onChange={(e) => setReceived(e.target.value)}
            />
          </Field>
          <Field label="Note" htmlFor="receive-note" error={receiveErrors.note} hint="Optional, for example what was short or damaged.">
            <Textarea id="receive-note" maxLength={500} value={receiptNote} onChange={(e) => setReceiptNote(e.target.value)} />
          </Field>
        </form>
      </FormDialog>

      <FormDialog
        open={dialog === "cancel"}
        onOpenChange={(o) => {
          if (!o) {
            setDialog(null);
            setOverride(false);
            cancel.reset();
          }
        }}
        title={override ? `Cancel ${d.number} below zero?` : `Cancel ${d.number}?`}
        description={
          transfer
            ? `The goods go back to ${d.branch.name} in the stock ledger${d.inTransit ? "" : `, out of ${d.toBranch?.name}`}. The number stays used and the transfer stays on record, marked cancelled.`
            : `The stock of ${d.branch.name} goes back to what it was before. The number stays used and the adjustment stays on record, marked cancelled.`
        }
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Keep it
            </Button>
            <Button variant="destructive" form="cancel-form" type="submit" loading={cancel.isPending}>
              {override ? "Override and cancel" : `Cancel ${k.noun}`}
            </Button>
          </>
        }
      >
        <form
          id="cancel-form"
          onSubmit={(e) => {
            e.preventDefault();
            cancel.mutate();
          }}
          className="space-y-3"
        >
          {override && <Alert tone="error">{cancel.error instanceof ApiError ? cancel.error.message : "There is not enough stock."} You can cancel anyway. The override is recorded.</Alert>}
          {cancel.error && !cancelErrors.reason && !override && <Alert tone="error">{errorMessage(cancel.error)}</Alert>}
          <Field label="Reason" htmlFor="cancel-reason" error={cancelErrors.reason} hint="Kept in the audit log.">
            <Textarea
              id="cancel-reason"
              autoFocus
              required
              minLength={3}
              maxLength={200}
              value={reason}
              aria-invalid={!!cancelErrors.reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </Field>
        </form>
      </FormDialog>
    </>
  );
}

/** Stock at the branch after a draft line, as decimal text, or null when the stock is unknown. */
function afterOf(kind: StockDocKind, onHand: string | null, quantity: string) {
  if (onHand === null) return null;
  const n = (s: string) => {
    const neg = s.startsWith("-");
    const [w, f = ""] = s.replace("-", "").split(".");
    const v = BigInt(w + f.padEnd(3, "0").slice(0, 3));
    return neg ? -v : v;
  };
  const v = kind === "transfer" ? n(onHand) - n(quantity) : n(onHand) + n(quantity);
  const neg = v < BigInt(0);
  const s = (neg ? -v : v).toString().padStart(4, "0");
  return `${neg ? "-" : ""}${s.slice(0, -3)}.${s.slice(-3)}`;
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
        {who ?? "Someone"} · {formatDateTime(at)}
      </p>
    </li>
  );
}

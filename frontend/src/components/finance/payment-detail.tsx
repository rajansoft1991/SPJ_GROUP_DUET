"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Ban, BookOpen, CheckCircle2, Pencil, Printer, Split, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { formatAmount, KIND_LABEL, parseFixed, rupees, useFinance, useFinanceCall, type OpenDocuments, type Payment } from "@/lib/finance";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader, Skeleton } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { AllocationTable } from "./payment-form";
import { today } from "@/components/admin/shared";
import { formYearDates } from "@/lib/fiscal-year";
import { fieldErrors, FinancePage, formatDate, Loaded, StatusBadge } from "./shared";

export function PaymentDetailRoute() {
  const { paymentId } = useParams<{ paymentId: string }>();
  return <PaymentDetailView key={paymentId} paymentId={paymentId} />;
}

function PaymentDetailView({ paymentId }: { paymentId: string }) {
  const payment = useFinance<Payment>(`payments/${paymentId}`);
  return (
    <FinancePage resource="finance.payment" title={payment.data?.number ?? "Payment or receipt"} bare>
      <Loaded query={payment} rows={8}>
        {(d) => <Detail payment={d} />}
      </Loaded>
    </FinancePage>
  );
}

type Dialog = "approve" | "delete" | "cancel" | "allocate" | null;

function Detail({ payment: d }: { payment: Payment }) {
  const { href, company, companyId } = useCompany();
  const yearDates = formYearDates(companyId, today(), company.fiscalYearStart);
  const router = useRouter();
  const { call, refresh } = useFinanceCall();
  const [dialog, setDialog] = useState<Dialog>(null);
  const [reviewedVersion, setReviewedVersion] = useState<number | null>(null);
  const [reason, setReason] = useState("");
  // The day the cancellation takes effect: its reversal posts then (a bounced cheque on the bounce date).
  const [cancelDate, setCancelDate] = useState(today);
  const [bounced, setBounced] = useState(false);
  const label = KIND_LABEL[d.kind];
  const docNoun = d.kind === "receipt" ? "invoice" : "bill";
  const docPath = (id: string) => href(d.kind === "receipt" ? `sales/invoices/${id}` : `purchase/bills/${id}`);
  const title = d.number ?? `Draft ${label.toLowerCase()}`;
  const onAccount = /[1-9]/.test(d.unallocated);

  const approve = useMutation({
    mutationFn: () => call<{ number: string }>(`payments/${d.id}/approve`, "POST", { version: reviewedVersion }),
    onSuccess: ({ number }) => {
      toast.success(`${label} ${number} approved and posted.`);
      setDialog(null);
      setReviewedVersion(null);
      refresh();
    },
    onError: (e) => {
      toast.error(errorMessage(e), { duration: 10000 });
      setDialog(null);
      setReviewedVersion(null);
      refresh();
    },
  });
  const remove = useMutation({
    mutationFn: () => call<void>(`payments/${d.id}`, "DELETE"),
    onSuccess: () => {
      toast.success("Draft deleted.");
      refresh();
      router.push(href("finance/payments"));
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const cancel = useMutation({
    mutationFn: () => call<void>(`payments/${d.id}/cancel`, "POST", { reason, date: cancelDate, bounced: d.mode === "cheque" && bounced }),
    onSuccess: () => {
      toast.success(`${label} ${d.number} cancelled. Its entry has been reversed and its ${docNoun}s are owed again.`);
      setDialog(null);
      refresh();
    },
  });
  const cancelErrors = fieldErrors(cancel.error);

  return (
    <>
      <PageHeader
        title={title}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <StatusBadge status={d.status} />
            <Badge tone={d.kind === "receipt" ? "success" : "outline"}>{label}</Badge>
            <span>
              {d.party.name} · {d.branch.name} · {formatDate(d.date)} · {rupees(d.amount)}
            </span>
          </span>
        }
        crumbs={[{ label: "Finance" }, { label: "Payments and receipts", href: href("finance/payments") }, { label: d.number ?? "Draft" }]}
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
                Cancel {label.toLowerCase()}
              </Button>
            )}
            {d.can.journal && d.entryId && (
              <Link href={href(`finance/journals/${d.entryId}`)} className={buttonClass("outline")}>
                <BookOpen />
                Ledger entry
              </Link>
            )}
            {d.can.print && (
              <Link href={href(`finance/payments/${d.id}/print`)} className={buttonClass("outline")}>
                <Printer />
                Print
              </Link>
            )}
            {d.can.allocate && (
              <Button variant="outline" onClick={() => setDialog("allocate")}>
                <Split />
                Allocate
              </Button>
            )}
            {d.can.edit && (
              <Link href={href(`finance/payments/${d.id}/edit`)} className={buttonClass(d.can.approve ? "outline" : "primary")}>
                <Pencil />
                Edit
              </Link>
            )}
            {d.can.approve && (
              <Button onClick={() => { setReviewedVersion(d.version); setDialog("approve"); }}>
                <CheckCircle2 />
                Approve
              </Button>
            )}
          </>
        }
      />

      {d.status === "cancelled" && (
        <Alert
          tone="error"
          title={
            d.bounced
              ? `Cheque bounced on ${formatDate(d.cancelDate)}, recorded by ${d.cancelledBy ?? "someone"}`
              : d.cancelDate
                ? `Cancelled with effect from ${formatDate(d.cancelDate)} by ${d.cancelledBy ?? "someone"}`
                : `Cancelled on ${formatDate(d.cancelledAt)} by ${d.cancelledBy ?? "someone"}`
          }
          className="mb-6"
        >
          {d.cancelReason}
          {d.cancelReason && !/[.!?]$/.test(d.cancelReason) ? "." : ""}{" "}
          {d.reversalId && (
            <>
              A{" "}
              {d.can.journal ? (
                <Link href={href(`finance/journals/${d.reversalId}`)} className="font-medium underline">
                  reversing entry
                </Link>
              ) : (
                "reversing entry"
              )}{" "}
              takes it back out of the books, and the {docNoun}s it settled are owed again.
            </>
          )}
        </Alert>
      )}
      {d.status === "draft" && !d.can.approve && (
        <Alert className="mb-6" title="Waiting for approval">
          This draft is not in the books yet. Someone who can approve payments and receipts at {d.branch.name} needs to approve it.
        </Alert>
      )}
      {d.status === "posted" && onAccount && (
        <Alert className="mb-6" title={`${rupees(d.unallocated)} is on account`}>
          It is not allocated to any {docNoun}, so it is an advance {d.kind === "receipt" ? "from" : "to"} {d.party.name}.
          {d.can.allocate && ` Use Allocate to settle a ${docNoun} with it.`}
        </Alert>
      )}
      {d.refunds && d.refunds.some((r) => r.status === "posted") && (
        <Alert className="mb-6" title={`${rupees(d.refunded ?? "0")} paid back by refund`}>
          {d.refunds
            .filter((r) => r.status === "posted")
            .map((r) => `${r.number} of ${formatDate(r.date)}, ${rupees(r.amount)}`)
            .join("; ")}
          . That much is no longer on account.
        </Alert>
      )}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <div className="space-y-6">
          <Card>
            <dl className="grid gap-x-6 gap-y-3 p-5 text-sm sm:grid-cols-2 lg:grid-cols-4">
              <Info label={d.kind === "receipt" ? "Customer" : "Supplier"} value={d.party.name} />
              <Info label="Branch" value={d.branch.name} />
              <Info label="Date" value={formatDate(d.date)} />
              <Info label="Amount" value={rupees(d.amount)} />
              {d.tdsSection && (
                <>
                  <Info label="TDS" value={`${rupees(d.tdsAmount)} · ${d.tdsLabel} at ${d.tdsRate}% on ${rupees(d.tdsBase)}`} />
                  <Info label="Paid to the supplier" value={rupees(d.netPaid)} />
                  <Info label="Supplier's PAN" value={d.partyPan || "Not recorded: 20% applies without a PAN"} />
                </>
              )}
              <Info label={d.kind === "receipt" ? "Received into" : "Paid from"} value={`${d.account.code} ${d.account.name}`} />
              <Info label="Mode" value={d.modeLabel} />
              {d.mode !== "cash" && (
                <Info
                  label={d.mode === "cheque" ? "Cheque" : "UTR or transaction ID"}
                  value={d.instrumentNo ? `${d.instrumentNo}${d.instrumentDate ? ` · ${formatDate(d.instrumentDate)}` : ""}` : "—"}
                />
              )}
              <Info label="Reference" value={d.reference || "—"} />
              {d.partySnapshot && (
                <div className="sm:col-span-2 lg:col-span-4">
                  <dt className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Saved party details</dt>
                  <dd className="mt-0.5">
                    {[d.partySnapshot.address?.line1, d.partySnapshot.address?.line2, d.partySnapshot.address?.city, d.partySnapshot.address?.postalCode].filter(Boolean).join(", ")}
                    <PartySnapshot party={d.partySnapshot} />
                  </dd>
                </div>
              )}
              {d.narration && (
                <div className="sm:col-span-2 lg:col-span-4">
                  <dt className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Narration</dt>
                  <dd className="mt-0.5 whitespace-pre-line">{d.narration}</dd>
                </div>
              )}
            </dl>
          </Card>

          <Card className="overflow-hidden">
            <CardHeader
              title={d.kind === "receipt" ? "Invoices settled" : "Bills settled"}
              description={
                d.status === "draft" ? "Settled when the draft is approved." : d.status === "cancelled" ? "What it settled before it was cancelled." : undefined
              }
            />
            {d.allocations.length === 0 ? (
              <p className="px-5 pb-5 text-sm text-muted-foreground">None: the whole amount is on account.</p>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full min-w-[40rem] text-sm">
                  <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                    <tr>
                      <th className="px-5 py-2.5 font-medium">{d.kind === "receipt" ? "Invoice" : "Bill"}</th>
                      <th className="px-2 py-2.5 font-medium">Due</th>
                      <th className="px-2 py-2.5 text-right font-medium">Total</th>
                      <th className="px-2 py-2.5 text-right font-medium">Still owed</th>
                      <th className="px-5 py-2.5 text-right font-medium">Settled by this</th>
                    </tr>
                  </thead>
                  <tbody>
                    {d.allocations.map((a) => (
                      <tr key={a.docId} className="border-t">
                        <td className="px-5 py-3">
                          <Link href={docPath(a.docId)} className="font-medium hover:underline">
                            {a.number}
                          </Link>
                          <div className="text-[0.75rem] text-muted-foreground">
                            {formatDate(a.date)}
                            {a.partyRef && ` · their no. ${a.partyRef}`}
                            {a.status !== "posted" && ` · ${a.status === "cancelled" ? "cancelled" : "draft"}`}
                          </div>
                        </td>
                        <td className="whitespace-nowrap px-2 py-3 tabular-nums">{formatDate(a.dueDate)}</td>
                        <td className="px-2 py-3 text-right tabular-nums">{formatAmount(a.total)}</td>
                        <td className="px-2 py-3 text-right tabular-nums">{formatAmount(a.outstanding)}</td>
                        <td className="px-5 py-3 text-right font-medium tabular-nums">{formatAmount(a.amount)}</td>
                      </tr>
                    ))}
                  </tbody>
                  <tfoot>
                    <tr className="border-t bg-muted/30">
                      <td colSpan={4} className="px-5 py-2.5 text-right">
                        Allocated
                      </td>
                      <td className="px-5 py-2.5 text-right font-semibold tabular-nums">{rupees(d.allocated)}</td>
                    </tr>
                    <tr className="border-t bg-muted/30">
                      <td colSpan={4} className="px-5 py-2.5 text-right">
                        On account
                      </td>
                      <td className="px-5 py-2.5 text-right font-semibold tabular-nums">{rupees(d.unallocated)}</td>
                    </tr>
                  </tfoot>
                </table>
              </div>
            )}
          </Card>
        </div>

        <Card className="h-fit">
          <CardHeader title="History" />
          <CardBody>
            <ol className="relative space-y-4 border-l pl-4 text-sm">
              <Event at={d.createdAt} who={d.createdBy} what="Drafted" />
              {d.updatedAt && d.updatedBy && <Event at={d.updatedAt} who={d.updatedBy} what="Last changed" />}
              {d.postedAt && <Event at={d.postedAt} who={d.postedBy} what={`Approved as ${d.number}`} tone="success" />}
              {d.cancelledAt && <Event at={d.cancelledAt} who={d.cancelledBy} what="Cancelled" tone="danger" />}
            </ol>
            {d.status !== "draft" && (
              <p className="mt-4 text-[0.8125rem] text-muted-foreground">
                {d.printCount === 0 ? "Not printed yet." : `Printed ${d.printCount} time${d.printCount === 1 ? "" : "s"}.`}
              </p>
            )}
          </CardBody>
        </Card>
      </div>

      <ConfirmDialog
        open={dialog === "approve"}
        onOpenChange={(o) => !o && setDialog(null)}
        title={`Approve this ${label.toLowerCase()}?`}
        confirmLabel="Approve"
        loading={approve.isPending}
        onConfirm={() => approve.mutate()}
      >
        <p>
          It gets the next {d.kind === "receipt" ? "RV" : "PV"} number of {d.branch.name} and is posted to the ledger on {formatDate(d.date)}.
          {d.allocations.length > 0 && ` It settles ${rupees(d.allocated)} on ${d.allocations.length} ${docNoun}${d.allocations.length === 1 ? "" : "s"}.`}
        </p>
        <p>After that it cannot be edited or deleted, only re-allocated or cancelled.</p>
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
        <p>The draft is removed from the list. It was never posted, so the books and the {docNoun}s do not change.</p>
        <p className="mt-2">It moves to the Recycle Bin under Administration, where it can be restored.</p>
      </ConfirmDialog>

      <FormDialog
        open={dialog === "cancel"}
        onOpenChange={(o) => {
          if (!o) {
            setDialog(null);
            cancel.reset();
          }
        }}
        title={`Cancel ${d.number}?`}
        description={`A reversing entry is posted on the date below, so the books before that day do not change, and the ${docNoun}s it settles are owed again. The number stays used and it stays on record, marked cancelled.`}
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Keep it
            </Button>
            <Button variant="destructive" form="cancel-form" type="submit" loading={cancel.isPending}>
              Cancel {label.toLowerCase()}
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
          {cancel.error && !cancelErrors.reason && !cancelErrors.date && !cancelErrors.bounced && <Alert tone="error">{errorMessage(cancel.error)}</Alert>}
          {d.mode === "cheque" && (
            <label className="flex items-start gap-2 text-sm">
              <input type="checkbox" className="mt-1" checked={bounced} onChange={(e) => setBounced(e.target.checked)} />
              <span>The cheque bounced (came back unpaid)</span>
            </label>
          )}
          {cancelErrors.bounced && <Alert tone="error">{cancelErrors.bounced}</Alert>}
          <Field
            label={d.mode === "cheque" && bounced ? "Bounce date" : "Cancel with effect from"}
            htmlFor="cancel-date"
            error={cancelErrors.date}
            hint={`The reversing entry is dated this day: from ${formatDate(d.date)} to today.`}
          >
            <Input
              id="cancel-date"
              type="date"
              required
              min={d.date > yearDates.min ? d.date : yearDates.min}
              max={today() < yearDates.max ? today() : yearDates.max}
              value={cancelDate}
              aria-invalid={!!cancelErrors.date}
              onChange={(e) => setCancelDate(e.target.value)}
            />
          </Field>
          <Field label="Reason" htmlFor="cancel-reason" error={cancelErrors.reason} hint={d.mode === "cheque" ? "For example, the cheque bounced. Kept in the audit log." : "Kept in the audit log."}>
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

      {dialog === "allocate" && <AllocateDialog payment={d} onClose={() => setDialog(null)} />}
    </>
  );
}

/** Changes which invoices or bills an approved receipt or payment settles. */
function AllocateDialog({ payment: d, onClose }: { payment: Payment; onClose: () => void }) {
  const { call, refresh } = useFinanceCall();
  const docs = useFinance<OpenDocuments>(`payments/open-documents?kind=${d.kind}&party=${d.party.id}&branch=${d.branch.id}&payment=${d.id}`);
  const [allocs, setAllocs] = useState<Record<string, string>>(() => Object.fromEntries(d.allocations.map((a) => [a.docId, a.amount])));
  const total = parseFixed(d.amount, 2);
  const save = useMutation({
    mutationFn: () =>
      call(`payments/${d.id}/allocations`, "PUT", {
        version: d.version,
        allocations: Object.entries(allocs)
          .filter(([, v]) => v.trim() !== "")
          .map(([docId, amount]) => ({ docId, amount })),
      }),
    onSuccess: () => {
      toast.success("Allocation saved.");
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(save.error);
  const sent = Object.entries(allocs).filter(([, v]) => v.trim() !== "");
  const docErrors: Record<string, string> = {};
  for (const [k, v] of Object.entries(errors)) {
    const m = /^allocations\.(\d+)\./.exec(k);
    if (m && sent[Number(m[1])]) docErrors[sent[Number(m[1])][0]] = v;
  }
  const general =
    save.error && (!(save.error instanceof ApiError) || save.error.code !== "validation" || errors.allocations)
      ? (errors.allocations ?? errorMessage(save.error))
      : null;

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Allocate ${d.number}`}
      description={`Choose what the ${rupees(d.amount)} settles. The ledger does not change: ${d.party.name}'s balance already includes the whole amount.`}
      className="max-w-3xl"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Close
          </Button>
          <Button loading={save.isPending} disabled={!docs.data} onClick={() => save.mutate()}>
            Save allocation
          </Button>
        </>
      }
    >
      {general && (
        <Alert tone="error" className="mb-3">
          {general}
        </Alert>
      )}
      {docs.isLoading ? (
        <div className="space-y-2">
          <Skeleton className="h-8" />
          <Skeleton className="h-8" />
        </div>
      ) : docs.error ? (
        <Alert tone="error">{errorMessage(docs.error)}</Alert>
      ) : (
        docs.data && (
          <div className={cn("-mx-5")}>
            <AllocationTable kind={d.kind} docs={docs.data} allocs={allocs} errors={docErrors} total={total} today={today()} onChange={setAllocs} />
          </div>
        )
      )}
    </FormDialog>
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
        {who ?? "Someone"} · {formatDateTime(at)}
      </p>
    </li>
  );
}

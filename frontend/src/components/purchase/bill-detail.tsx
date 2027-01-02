"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Ban, CheckCircle2, Pencil, Printer, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { amountInWords, formatAmount, gstTotal, taxLabel, taxRateHeading, trimZeros, usesGST, usePurchase, usePurchaseCall, type Bill } from "@/lib/purchase";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { PaymentsCard, PaymentStatusBadge } from "@/components/documents/payments-card";
import { DocNotesCard } from "@/components/notes/doc-card";
import { fieldErrors, formatDate, Loaded, PurchasePage, StatusBadge, supplierStateLabel } from "./shared";

export function BillDetailView({ billId }: { billId: string }) {
  const bill = usePurchase<Bill>(`bills/${billId}`);
  return (
    <PurchasePage resource="purchase.bill" title={bill.data?.number ?? "Purchase bill"} bare>
      <Loaded query={bill} rows={8}>
        {(b) => <Detail bill={b} />}
      </Loaded>
    </PurchasePage>
  );
}

type Dialog = "approve" | "delete" | "cancel" | null;

function Detail({ bill: b }: { bill: Bill }) {
  const { href } = useCompany();
  const router = useRouter();
  const { call, refresh } = usePurchaseCall();
  const [dialog, setDialog] = useState<Dialog>(null);
  const [reason, setReason] = useState("");

  const approve = useMutation({
    mutationFn: () => call<{ number: string }>(`bills/${b.id}/approve`, "POST"),
    onSuccess: ({ number }) => {
      toast.success(`Bill ${number} approved.`);
      setDialog(null);
      refresh();
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const remove = useMutation({
    mutationFn: () => call<void>(`bills/${b.id}`, "DELETE"),
    onSuccess: () => {
      toast.success("Draft deleted.");
      refresh();
      router.push(href("purchase/bills"));
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const cancel = useMutation({
    mutationFn: () => call<void>(`bills/${b.id}/cancel`, "POST", { reason }),
    onSuccess: () => {
      toast.success(`Bill ${b.number} cancelled.`);
      setDialog(null);
      refresh();
    },
  });
  const cancelErrors = fieldErrors(cancel.error);

  const s = b.supplier;
  const intra = b.supplyType === "intra";
  const gst = gstTotal(b);
  const hasGst = gst !== "0.00";

  return (
    <>
      <PageHeader
        title={b.number ?? "Draft bill"}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <StatusBadge status={b.status} />
            <PaymentStatusBadge status={b.paymentStatus} />
            {b.reverseCharge && <Badge tone="warning">Reverse charge</Badge>}
            <span>
              {s.name} · invoice {b.supplierInvoiceNo} · ₹{formatAmount(b.total)}
            </span>
          </span>
        }
        crumbs={[{ label: "Purchase" }, { label: "Purchase bills", href: href("purchase/bills") }, { label: b.number ?? "Draft" }]}
        actions={
          <>
            {b.can.delete && (
              <Button variant="ghost" className="text-destructive" onClick={() => setDialog("delete")}>
                <Trash2 />
                Delete
              </Button>
            )}
            {b.can.cancel && (
              <Button variant="outline" onClick={() => setDialog("cancel")}>
                <Ban />
                Cancel bill
              </Button>
            )}
            {b.can.print && (
              <Link href={href(`purchase/bills/${b.id}/print`)} className={buttonClass("outline")}>
                <Printer />
                Print
              </Link>
            )}
            {b.can.edit && (
              <Link href={href(`purchase/bills/${b.id}/edit`)} className={buttonClass(b.can.approve ? "outline" : "primary")}>
                <Pencil />
                Edit
              </Link>
            )}
            {b.can.approve && (
              <Button onClick={() => setDialog("approve")}>
                <CheckCircle2 />
                Approve
              </Button>
            )}
          </>
        }
      />

      {b.status === "cancelled" && (
        <Alert tone="error" title={`Cancelled on ${formatDate(b.cancelledAt)} by ${b.cancelledBy ?? "someone"}`} className="mb-6">
          {b.cancelReason}
        </Alert>
      )}
      {b.status === "draft" && !b.can.approve && (
        <Alert className="mb-6" title="Waiting for approval">
          This draft has no bill number yet. Someone who can approve bills at {b.branch.name} needs to approve it.
        </Alert>
      )}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <div className="grid gap-6 border-b p-5 md:grid-cols-2">
            <div className="space-y-1 text-sm">
              <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Supplier</p>
              <p className="font-semibold">{s.name}</p>
              <p className="text-muted-foreground">{[s.address.line1, s.address.line2, s.address.city, s.address.postalCode].filter(Boolean).join(", ")}</p>
              <p className="text-muted-foreground">
                {supplierStateLabel(s.stateCode, s.state)} ({s.stateCode})
              </p>
              <p>
                {s.gstin ? (
                  <>
                    GSTIN <code>{s.gstin}</code>
                  </>
                ) : (
                  <span className="text-muted-foreground">{s.stateCode === "96" ? "Foreign supplier" : "Unregistered supplier"}</span>
                )}
              </p>
              <PartySnapshot party={s} />
            </div>
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-sm">
              <Row label="Supplier invoice" value={<span className="font-mono">{b.supplierInvoiceNo}</span>} />
              <Row label="Invoice date" value={formatDate(b.supplierInvoiceDate)} />
              {b.supplierIrn && <Row label="Supplier IRN" value={<span className="break-all font-mono">{b.supplierIrn}</span>} />}
              {b.supplierIrnDate && <Row label="IRN date" value={formatDate(b.supplierIrnDate)} />}
              {b.supplierEwbNo && <Row label="Supplier e-way bill" value={<span className="font-mono">{b.supplierEwbNo}</span>} />}
              {b.supplierEwbDate && <Row label="E-way bill date" value={formatDate(b.supplierEwbDate)} />}
              <Row label="Bill date" value={formatDate(b.billDate)} />
              <Row label="Due date" value={formatDate(b.dueDate)} />
              <Row label="Place of supply" value={`${b.placeOfSupplyName} (${b.placeOfSupply})`} />
              <Row
                label="Tax"
                value={(s.stateCode === "96" ? "Import · IGST" : taxLabel(b.supplierInvoiceDate, intra)) + (b.reverseCharge ? " · reverse charge" : "")}
              />
              <Row label="Received at" value={b.branch.name} />
              <Row label="Line of business" value={b.businessType.name} />
              {b.receipt && (
                <Row
                  label="Goods receipt"
                  value={
                    <Link href={href(`purchase/receipts/${b.receipt.id}`)} className="text-primary hover:underline">
                      {b.receipt.number ?? "Draft"}
                    </Link>
                  }
                />
              )}
              {b.reference && <Row label="Reference" value={b.reference} />}
            </dl>
          </div>

          <div className="overflow-x-auto">
            <table className="w-full min-w-[44rem] text-sm">
              <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="w-8 px-4 py-2.5 font-medium">#</th>
                  <th className="px-2 py-2.5 font-medium">Description</th>
                  <th className="px-2 py-2.5 text-right font-medium">Qty</th>
                  <th className="px-2 py-2.5 text-right font-medium">Rate</th>
                  <th className="px-2 py-2.5 text-right font-medium">Taxable</th>
                  <th className="px-2 py-2.5 text-right font-medium">{taxRateHeading(b.supplierInvoiceDate)}</th>
                  <th className="px-4 py-2.5 text-right font-medium">Total</th>
                </tr>
              </thead>
              <tbody>
                {b.lines.map((l, i) => (
                  <tr key={i} className="border-t align-top">
                    <td className="px-4 py-3 text-muted-foreground tabular-nums">{i + 1}</td>
                    <td className="px-2 py-3">
                      <div>{l.description}</div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        HSN/SAC {l.hsn}
                        {l.receiptLineNo != null && ` · line ${l.receiptLineNo} of the goods receipt`}
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums">
                      {trimZeros(l.quantity)} {l.unit}
                    </td>
                    <td className="px-2 py-3 text-right tabular-nums">
                      {formatAmount(l.rate)}
                      {Number(l.discountPct) > 0 && <div className="text-[0.75rem] text-muted-foreground">less {trimZeros(l.discountPct)}%</div>}
                    </td>
                    <td className="px-2 py-3 text-right tabular-nums">{formatAmount(l.taxable)}</td>
                    <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums">
                      {formatAmount(gstTotal(l))}
                      <div className="text-[0.75rem] text-muted-foreground">{trimZeros(l.gstRate)}%</div>
                    </td>
                    <td className="px-4 py-3 text-right font-medium tabular-nums">{formatAmount(l.total)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <div className="grid gap-6 border-t p-5 md:grid-cols-[minmax(0,1fr)_18rem]">
            <div className="space-y-3 text-sm">
              {b.notes && (
                <div>
                  <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Notes</p>
                  <p className="whitespace-pre-line">{b.notes}</p>
                </div>
              )}
              <p className="text-[0.8125rem] text-muted-foreground">{amountInWords(b.total)}</p>
              {b.reverseCharge && hasGst && (
                <p className="text-[0.8125rem] text-muted-foreground">
                  ₹{formatAmount(gst)} of GST is payable by you to the government under reverse charge, not to the supplier.
                </p>
              )}
            </div>
            <div className="space-y-1.5 text-sm">
              <Total label="Taxable value" value={b.subtotal} />
              {usesGST(b.supplierInvoiceDate) && intra ? (
                <>
                  <Total label="CGST" value={b.cgst} />
                  <Total label="SGST" value={b.sgst} />
                </>
              ) : (
                <Total label={taxLabel(b.supplierInvoiceDate, intra)} value={intra ? b.cgst : b.igst} />
              )}
              {b.reverseCharge && hasGst && <Total label="Less GST under reverse charge" value={`-${gst}`} muted />}
              <Total label="Round off" value={b.roundOff} muted />
              <div className="flex items-baseline justify-between border-t pt-2">
                <span className="font-semibold">Payable</span>
                <span className="text-lg font-semibold tabular-nums">₹{formatAmount(b.total)}</span>
              </div>
            </div>
          </div>
        </Card>

        <div className="space-y-6">
          {b.status === "posted" && (
            <PaymentsCard
              kind="payment"
              status={b.paymentStatus}
              total={b.total}
              paid={b.amountPaid}
              credited={b.amountCredited}
              balance={b.balance}
              payments={b.payments}
              newHref={
                b.can.pay
                  ? href(
                      `finance/payments/new?${new URLSearchParams({ kind: "payment", branch: b.branch.id, party: b.supplierId, partyName: s.name, doc: b.id, amount: b.balance })}`,
                    )
                  : null
              }
            />
          )}
          {b.status === "posted" && <DocNotesCard kind="debit_note" docId={b.id} canMake={b.can.note} />}
          <Card className="h-fit">
            <CardHeader title="History" />
            <CardBody>
              <ol className="relative space-y-4 border-l pl-4 text-sm">
                <Event at={b.createdAt} who={b.createdBy} what="Booked as a draft" />
                {b.updatedAt && b.updatedBy && <Event at={b.updatedAt} who={b.updatedBy} what="Last edited" />}
                {b.postedAt && <Event at={b.postedAt} who={b.postedBy} what={`Approved as ${b.number}`} tone="success" />}
                {b.cancelledAt && <Event at={b.cancelledAt} who={b.cancelledBy} what="Cancelled" tone="danger" />}
              </ol>
              {b.status !== "draft" && (
                <p className="mt-4 text-[0.8125rem] text-muted-foreground">
                  {b.printCount === 0 ? "Not printed yet." : `Printed ${b.printCount} time${b.printCount === 1 ? "" : "s"}.`}
                </p>
              )}
            </CardBody>
          </Card>
        </div>
      </div>

      <ConfirmDialog
        open={dialog === "approve"}
        onOpenChange={(o) => !o && setDialog(null)}
        title="Approve this bill?"
        confirmLabel="Approve"
        loading={approve.isPending}
        onConfirm={() => approve.mutate()}
      >
        <p>
          It gets the next purchase bill number of {b.branch.name} for its financial year, and ₹{formatAmount(b.total)} is recorded as owed to {s.name}.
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
        <p>
          The draft for invoice {b.supplierInvoiceNo} of {s.name} is removed from the list. It never had a number, so no gap is left in the series, and the
          supplier&apos;s invoice can be booked again.
        </p>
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
        title={`Cancel ${b.number}?`}
        description="The number stays used and the bill stays on record, marked cancelled. The supplier's invoice can then be booked again, for example after a revised invoice."
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Keep it
            </Button>
            <Button variant="destructive" form="cancel-form" type="submit" loading={cancel.isPending}>
              Cancel bill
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
          {cancel.error && !cancelErrors.reason && <Alert tone="error">{errorMessage(cancel.error)}</Alert>}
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

function Row({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="font-medium">{value}</dd>
    </>
  );
}

function Total({ label, value, muted }: { label: string; value: string; muted?: boolean }) {
  return (
    <div className={cn("flex justify-between", muted && "text-muted-foreground")}>
      <span>{label}</span>
      <span className="tabular-nums">{formatAmount(value)}</span>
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

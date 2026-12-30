"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Ban, CheckCircle2, Pencil, Printer, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { canOverrideNegative, isShortStock } from "@/lib/negative-stock";
import { amountInWords, formatAmount, parseFixed, taxLabel, taxRateHeading, trimZeros, usesGST, useSales, useSalesCall, type Invoice } from "@/lib/sales";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Textarea } from "@/components/ui/controls";
import { Alert, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { PaymentsCard, PaymentStatusBadge } from "@/components/documents/payments-card";
import { DocNotesCard } from "@/components/notes/doc-card";
import { EInvoiceCard } from "@/components/einvoice/panel";
import { EWayBillCard } from "@/components/ewaybill/panel";
import { EmailButton, PdfButton } from "./invoice-email";
import { fieldErrors, formatDate, Loaded, SalesPage, StatusBadge } from "./shared";

export function InvoiceDetailView({ invoiceId }: { invoiceId: string }) {
  const invoice = useSales<Invoice>(`invoices/${invoiceId}`);
  return (
    <SalesPage resource="sales.invoice" title={invoice.data?.number ?? "Sales invoice"} bare>
      <Loaded query={invoice} rows={8}>
        {(inv) => <Detail inv={inv} />}
      </Loaded>
    </SalesPage>
  );
}

type Dialog = "approve" | "delete" | "cancel" | null;

function Detail({ inv }: { inv: Invoice }) {
  const { href, perms } = useCompany();
  const router = useRouter();
  const { call, refresh } = useSalesCall();
  const [dialog, setDialog] = useState<Dialog>(null);
  const [reason, setReason] = useState("");
  const [override, setOverride] = useState(false);
  const [overrideReason, setOverrideReason] = useState("");
  const mayOverride = canOverrideNegative(perms, inv.branch.id);

  const approve = useMutation({
    mutationFn: () => call<{ number: string }>(`invoices/${inv.id}/approve`, "POST", override ? { overrideNegativeStock: true, negativeStockReason: overrideReason.trim() } : undefined),
    onSuccess: ({ number }) => {
      toast.success(`Invoice ${number} approved.`);
      setDialog(null);
      setOverride(false);
      setOverrideReason("");
      refresh();
    },
    onError: (e) => {
      if (isShortStock(e) && mayOverride && !override) {
        setOverride(true);
        return;
      }
      toast.error(errorMessage(e));
      setDialog(null);
      setOverride(false);
      setOverrideReason("");
    },
  });
  const remove = useMutation({
    mutationFn: () => call<void>(`invoices/${inv.id}`, "DELETE"),
    onSuccess: () => {
      toast.success("Draft deleted.");
      refresh();
      router.push(href("sales/invoices"));
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const cancel = useMutation({
    mutationFn: () => call<void>(`invoices/${inv.id}/cancel`, "POST", { reason }),
    onSuccess: () => {
      toast.success(`Invoice ${inv.number} cancelled.`);
      setDialog(null);
      refresh();
    },
  });
  const cancelErrors = fieldErrors(cancel.error);

  const c = inv.customer;
  const intra = inv.supplyType === "intra";

  return (
    <>
      <PageHeader
        title={inv.number ?? "Draft invoice"}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <StatusBadge status={inv.status} />
            <PaymentStatusBadge status={inv.paymentStatus} />
            <span>
              {c.name} · ₹{formatAmount(inv.total)}
            </span>
          </span>
        }
        crumbs={[{ label: "Sales" }, { label: "Sales invoices", href: href("sales/invoices") }, { label: inv.number ?? "Draft" }]}
        actions={
          <>
            {inv.can.delete && (
              <Button variant="ghost" className="text-destructive" onClick={() => setDialog("delete")}>
                <Trash2 />
                Delete
              </Button>
            )}
            {inv.can.cancel && (
              <Button variant="outline" onClick={() => setDialog("cancel")}>
                <Ban />
                Cancel invoice
              </Button>
            )}
            {inv.can.print && (
              <Link href={href(`sales/invoices/${inv.id}/print`)} className={buttonClass("outline")}>
                <Printer />
                Print
              </Link>
            )}
            {inv.can.print && <PdfButton inv={inv} />}
            {inv.can.email && <EmailButton inv={inv} />}
            {inv.can.edit && (
              <Link href={href(`sales/invoices/${inv.id}/edit`)} className={buttonClass(inv.can.approve ? "outline" : "primary")}>
                <Pencil />
                Edit
              </Link>
            )}
            {inv.can.approve && (
              <Button onClick={() => setDialog("approve")}>
                <CheckCircle2 />
                Approve
              </Button>
            )}
          </>
        }
      />

      {inv.status === "cancelled" && (
        <Alert tone="error" title={`Cancelled on ${formatDate(inv.cancelledAt)} by ${inv.cancelledBy ?? "someone"}`} className="mb-6">
          {inv.cancelReason}
        </Alert>
      )}
      {inv.status === "draft" && !inv.can.approve && (
        <Alert className="mb-6" title="Waiting for approval">
          This draft has no number yet. Someone who can approve invoices at {inv.branch.name} needs to approve it.
        </Alert>
      )}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <div className="grid gap-6 border-b p-5 md:grid-cols-2">
            <div className="space-y-1 text-sm">
              <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Bill to</p>
              <p className="font-semibold">{c.name}</p>
              <p className="text-muted-foreground">{[c.address.line1, c.address.line2, c.address.city, c.address.postalCode].filter(Boolean).join(", ")}</p>
              <p className="text-muted-foreground">
                {c.state} ({c.stateCode})
              </p>
              <p>
                {c.gstin ? (
                  <>
                    GSTIN <code>{c.gstin}</code>
                  </>
                ) : (
                  <span className="text-muted-foreground">Unregistered buyer</span>
                )}
              </p>
              <PartySnapshot party={c} />
            </div>
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-sm">
              <Row label="Invoice date" value={formatDate(inv.invoiceDate)} />
              <Row label="Due date" value={formatDate(inv.dueDate)} />
              <Row label="Place of supply" value={`${inv.placeOfSupplyName} (${inv.placeOfSupply})`} />
              <Row label="Tax" value={inv.placeOfSupply === "96" ? "Export · IGST" : taxLabel(inv.invoiceDate, intra)} />
              <Row label="Branch" value={inv.branch.name} />
              <Row label="Line of business" value={inv.businessType.name} />
              {inv.reference && <Row label="Reference" value={inv.reference} />}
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
                  <th className="px-2 py-2.5 text-right font-medium">{taxRateHeading(inv.invoiceDate)}</th>
                  <th className="px-4 py-2.5 text-right font-medium">Total</th>
                </tr>
              </thead>
              <tbody>
                {inv.lines.map((l, i) => (
                  <tr key={i} className="border-t align-top">
                    <td className="px-4 py-3 text-muted-foreground tabular-nums">{i + 1}</td>
                    <td className="px-2 py-3">
                      <div>{l.description}</div>
                      <div className="text-[0.75rem] text-muted-foreground">HSN/SAC {l.hsn}</div>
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
                      {formatAmount((parseFixed(l.cgst, 2) ?? BigInt(0)) + (parseFixed(l.sgst, 2) ?? BigInt(0)) + (parseFixed(l.igst, 2) ?? BigInt(0)))}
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
              {inv.notes && (
                <div>
                  <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Notes</p>
                  <p className="whitespace-pre-line">{inv.notes}</p>
                </div>
              )}
              <p className="text-[0.8125rem] text-muted-foreground">{amountInWords(inv.total)}</p>
            </div>
            <div className="space-y-1.5 text-sm">
              <Total label="Taxable value" value={inv.subtotal} />
              {usesGST(inv.invoiceDate) && intra ? (
                <>
                  <Total label="CGST" value={inv.cgst} />
                  <Total label="SGST" value={inv.sgst} />
                </>
              ) : (
                <Total label={taxLabel(inv.invoiceDate, intra)} value={intra ? inv.cgst : inv.igst} />
              )}
              <Total label="Round off" value={inv.roundOff} muted />
              <div className="flex items-baseline justify-between border-t pt-2">
                <span className="font-semibold">Total</span>
                <span className="text-lg font-semibold tabular-nums">₹{formatAmount(inv.total)}</span>
              </div>
            </div>
          </div>
        </Card>

        <div className="space-y-6">
          {inv.status === "posted" && (
            <PaymentsCard
              kind="receipt"
              status={inv.paymentStatus}
              total={inv.total}
              paid={inv.amountPaid}
              credited={inv.amountCredited}
              balance={inv.balance}
              payments={inv.payments}
              newHref={
                inv.can.receive
                  ? href(
                      `finance/payments/new?${new URLSearchParams({ kind: "receipt", branch: inv.branch.id, party: inv.customerId, partyName: c.name, doc: inv.id, amount: inv.balance })}`,
                    )
                  : null
              }
            />
          )}
          {inv.status !== "draft" && <EInvoiceCard kind="invoice" docId={inv.id} />}
          {inv.status !== "draft" && <EWayBillCard kind="invoice" docId={inv.id} />}
          {inv.status === "posted" && <DocNotesCard kind="credit_note" docId={inv.id} canMake={inv.can.note} />}
          <Card className="h-fit">
            <CardHeader title="History" />
            <CardBody>
              <ol className="relative space-y-4 border-l pl-4 text-sm">
                <Event at={inv.createdAt} who={inv.createdBy} what="Created as a draft" />
                {inv.updatedAt && inv.updatedBy && <Event at={inv.updatedAt} who={inv.updatedBy} what="Last edited" />}
                {inv.postedAt && <Event at={inv.postedAt} who={inv.postedBy} what={`Approved as ${inv.number}`} tone="success" />}
                {[...inv.emails].reverse().map((m) => (
                  <Event
                    key={m.sentAt}
                    at={m.sentAt}
                    who={m.sentBy}
                    what={`Emailed to ${[...m.to, ...m.cc].join(", ")}`}
                  />
                ))}
                {inv.cancelledAt && <Event at={inv.cancelledAt} who={inv.cancelledBy} what="Cancelled" tone="danger" />}
              </ol>
              {inv.status !== "draft" && (
                <p className="mt-4 text-[0.8125rem] text-muted-foreground">
                  {inv.printCount === 0 ? "Not printed yet." : `Printed ${inv.printCount} time${inv.printCount === 1 ? "" : "s"}.`}
                </p>
              )}
            </CardBody>
          </Card>
        </div>
      </div>

      <ConfirmDialog
        open={dialog === "approve"}
        onOpenChange={(o) => {
          if (!o) {
            setDialog(null);
            setOverride(false);
            setOverrideReason("");
          }
        }}
        title={override ? "Post this invoice below zero?" : "Approve this invoice?"}
        confirmLabel={override ? "Override and approve" : "Approve"}
        loading={approve.isPending}
        onConfirm={() => {
          if (override && overrideReason.trim() === "") return;
          approve.mutate();
        }}
      >
        {override ? (
          <>
            <p>{approve.error instanceof ApiError ? approve.error.message : "There is not enough stock."} You can post anyway. The override is recorded.</p>
            <label className="mt-3 block text-sm">
              Reason
              <input className="mt-1 w-full rounded border px-2 py-1" value={overrideReason} onChange={(e) => setOverrideReason(e.target.value)} />
            </label>
          </>
        ) : (
          <>
            <p>
              It gets the next number in the series of {inv.branch.name} for its financial year, and ₹{formatAmount(inv.total)} is billed to {c.name}.
            </p>
            <p>After that it cannot be edited or deleted, only cancelled.</p>
          </>
        )}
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
        <p>The draft for {c.name} is removed from the list. It never had a number, so no gap is left in the series.</p>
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
        title={`Cancel ${inv.number}?`}
        description="The number stays used and the invoice stays on record, marked cancelled. Issue a new invoice if the sale still stands."
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Keep it
            </Button>
            <Button variant="destructive" form="cancel-form" type="submit" loading={cancel.isPending}>
              Cancel invoice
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

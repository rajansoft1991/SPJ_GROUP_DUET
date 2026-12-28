"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Ban, CheckCircle2, FilePlus2, Pencil, Printer, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { formatAmount, receiptHref, trimZeros, useReceipts, useReceiptsCall, type Receipt } from "@/lib/receipts";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Textarea } from "@/components/ui/controls";
import { Alert, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { formYearDates } from "@/lib/fiscal-year";
import { todayIST } from "@/lib/list-dates";
import { PageHeader } from "@/components/shell/page-header";
import { addressText, BillingBadge, fieldErrors, formatDate, Loaded, ReceiptPage, StatusBadge } from "./shared";

export function ReceiptDetailView({ receiptId }: { receiptId: string }) {
  const receipt = useReceipts<Receipt>(receiptId);
  return (
    <ReceiptPage title={receipt.data?.number ?? "Goods receipt"} bare>
      <Loaded query={receipt} rows={8}>
        {(g) => <Detail g={g} />}
      </Loaded>
    </ReceiptPage>
  );
}

type Dialog = "approve" | "delete" | "cancel" | "bill" | null;

function Detail({ g }: { g: Receipt }) {
  const { href, companyId, company } = useCompany();
  const router = useRouter();
  const { call, refresh } = useReceiptsCall();
  const [dialog, setDialog] = useState<Dialog>(null);
  const [reason, setReason] = useState("");
  const [invoiceNo, setInvoiceNo] = useState("");
  const [invoiceDate, setInvoiceDate] = useState("");
  const today = todayIST();
  const yearDates = formYearDates(companyId, today, company.fiscalYearStart);
  const [documentDate, setDocumentDate] = useState(today >= yearDates.min && today <= yearDates.max ? today : "");

  const approve = useMutation({
    mutationFn: () => call<{ number: string }>(`${g.id}/approve`, "POST"),
    onSuccess: ({ number }) => {
      toast.success(`Goods receipt ${number} approved.`);
      setDialog(null);
      refresh();
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const remove = useMutation({
    mutationFn: () => call<void>(g.id, "DELETE"),
    onSuccess: () => {
      toast.success("Draft deleted.");
      refresh();
      router.push(href(receiptHref()));
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const cancel = useMutation({
    mutationFn: () => call<void>(`${g.id}/cancel`, "POST", { reason }),
    onSuccess: () => {
      toast.success(`Goods receipt ${g.number} cancelled.`);
      setDialog(null);
      refresh();
    },
  });
  const bill = useMutation({
    mutationFn: () => call<{ id: string }>(`${g.id}/bill`, "POST", { supplierInvoiceNo: invoiceNo, supplierInvoiceDate: invoiceDate, documentDate }),
    onSuccess: ({ id }) => {
      toast.success("Draft bill made. Check the prices on the supplier's invoice, then approve it.");
      refresh();
      router.push(href(`purchase/bills/${id}/edit`));
    },
  });
  const cancelErrors = fieldErrors(cancel.error);
  const billErrors = fieldErrors(bill.error);
  const s = g.supplier;
  const liveBills = g.bills.filter((b) => b.status !== "cancelled");

  return (
    <>
      <PageHeader
        title={g.number ?? "Draft goods receipt"}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <StatusBadge status={g.status} />
            {g.status === "posted" && <BillingBadge billing={g.billing} />}
            <span>
              {s.name} · ₹{formatAmount(g.totalValue)}
            </span>
          </span>
        }
        crumbs={[{ label: "Purchase" }, { label: "Goods receipts", href: href(receiptHref()) }, { label: g.number ?? "Draft" }]}
        actions={
          <>
            {g.can.delete && (
              <Button variant="ghost" className="text-destructive" onClick={() => setDialog("delete")}>
                <Trash2 />
                Delete
              </Button>
            )}
            {g.can.cancel && (
              <Button variant="outline" onClick={() => setDialog("cancel")}>
                <Ban />
                Cancel receipt
              </Button>
            )}
            {g.can.print && (
              <Link href={href(receiptHref(`${g.id}/print`))} className={buttonClass("outline")}>
                <Printer />
                Print
              </Link>
            )}
            {g.can.edit && (
              <Link href={href(receiptHref(`${g.id}/edit`))} className={buttonClass(g.can.approve ? "outline" : "primary")}>
                <Pencil />
                Edit
              </Link>
            )}
            {g.can.approve && (
              <Button onClick={() => setDialog("approve")}>
                <CheckCircle2 />
                Approve
              </Button>
            )}
            {g.can.bill && (
              <Button onClick={() => setDialog("bill")}>
                <FilePlus2 />
                Make bill
              </Button>
            )}
          </>
        }
      />

      {g.status === "cancelled" && (
        <Alert tone="error" title={`Cancelled on ${formatDate(g.cancelledAt)} by ${g.cancelledBy ?? "someone"}`} className="mb-6">
          {g.cancelReason}
        </Alert>
      )}
      {g.status === "draft" && !g.can.approve && (
        <Alert className="mb-6" title="Waiting for approval">
          This draft has no number yet and changes nothing until someone who can approve goods receipts at {g.branch.name} approves it.
        </Alert>
      )}
      {g.status === "posted" && liveBills.length > 0 && !g.can.cancel && (
        <Alert className="mb-6" title="Bills are made from this receipt">
          To cancel the receipt, cancel or delete its bills first.
        </Alert>
      )}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <div className="grid gap-6 border-b p-5 md:grid-cols-2">
            <div className="space-y-1 text-sm">
              <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Received from</p>
              <p className="font-semibold">{s.name}</p>
              {addressText(s.address) && <p className="text-muted-foreground">{addressText(s.address)}</p>}
              <p>
                {s.gstin ? (
                  <>
                    GSTIN <code>{s.gstin}</code>
                  </>
                ) : (
                  <span className="text-muted-foreground">Unregistered</span>
                )}
              </p>
              <PartySnapshot party={s} />
            </div>
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-sm">
              <Row label="Date received" value={formatDate(g.receiptDate)} />
              <Row
                label="Purchase order"
                value={
                  g.can.openOrder ? (
                    <Link href={href(`purchase/orders/${g.order.id}`)} className="text-primary hover:underline">
                      {g.order.number}
                    </Link>
                  ) : (
                    g.order.number
                  )
                }
              />
              <Row label="Order date" value={formatDate(g.order.date)} />
              {g.challanNo && <Row label="Challan" value={`${g.challanNo}${g.challanDate ? ` dated ${formatDate(g.challanDate)}` : ""}`} />}
              {g.vehicleNo && <Row label="Vehicle" value={g.vehicleNo} />}
              <Row label="Branch" value={g.branch.name} />
            </dl>
          </div>

          <div className="overflow-x-auto">
            <table className="w-full min-w-[44rem] text-sm">
              <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="w-8 px-4 py-2.5 font-medium">#</th>
                  <th className="px-2 py-2.5 font-medium">Item</th>
                  <th className="px-2 py-2.5 text-right font-medium">Ordered</th>
                  <th className="px-2 py-2.5 text-right font-medium">Received</th>
                  {g.status === "posted" && <th className="px-2 py-2.5 text-right font-medium">Billed</th>}
                  <th className="px-2 py-2.5 text-right font-medium">Rate</th>
                  <th className="px-4 py-2.5 text-right font-medium">Value</th>
                </tr>
              </thead>
              <tbody>
                {g.lines.map((l) => (
                  <tr key={l.lineNo} className="border-t align-top">
                    <td className="px-4 py-3 text-muted-foreground tabular-nums">{l.lineNo}</td>
                    <td className="px-2 py-3">
                      <div>{l.description}</div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        HSN {l.hsn} · line {l.orderLineNo} of the order
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums text-muted-foreground">{trimZeros(l.ordered)}</td>
                    <td className="whitespace-nowrap px-2 py-3 text-right font-medium tabular-nums">
                      {trimZeros(l.quantity)} {l.unit}
                    </td>
                    {g.status === "posted" && (
                      <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums">
                        {trimZeros(l.billed)}
                        {Number(l.onDrafts) > 0 && <div className="text-[0.75rem] text-muted-foreground">{trimZeros(l.onDrafts)} on drafts</div>}
                        {l.billedRate && l.billedRate !== l.rate && (
                          <div className="text-[0.75rem] text-muted-foreground">billed at {formatAmount(l.billedRate)}</div>
                        )}
                      </td>
                    )}
                    <td className="px-2 py-3 text-right tabular-nums">{formatAmount(l.rate)}</td>
                    <td className="px-4 py-3 text-right font-medium tabular-nums">{formatAmount(l.value)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <div className="grid gap-6 border-t p-5 md:grid-cols-[minmax(0,1fr)_18rem]">
            <div className="space-y-3 text-sm">
              {g.notes && (
                <div>
                  <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Notes</p>
                  <p className="whitespace-pre-line">{g.notes}</p>
                </div>
              )}
            </div>
            <div className="space-y-1.5 text-sm">
              <div className="flex items-baseline justify-between">
                <span className="font-semibold">Value at order rates</span>
                <span className="text-lg font-semibold tabular-nums">₹{formatAmount(g.totalValue)}</span>
              </div>
              <p className="text-[0.75rem] text-muted-foreground">Before GST. GST is booked on the bill.</p>
            </div>
          </div>
        </Card>

        <div className="space-y-6">
          {g.status !== "draft" && (
            <Card className="h-fit">
              <CardHeader title="Bills" />
              <CardBody className="space-y-2 text-sm">
                {g.bills.length === 0 ? (
                  <p className="text-muted-foreground">
                    {g.status === "posted" ? "No bill yet. When the supplier's invoice comes, use Make bill." : "None."}
                  </p>
                ) : (
                  <ul className="space-y-2">
                    {g.bills.map((b) => (
                      <li key={b.id} className={cn("flex items-center justify-between gap-2", b.status === "cancelled" && "text-muted-foreground")}>
                        <span>
                          {g.can.openBill ? (
                            <Link href={href(`purchase/bills/${b.id}`)} className="font-medium text-primary hover:underline">
                              {b.number ?? "Draft bill"}
                            </Link>
                          ) : (
                            <span className="font-medium">{b.number ?? "Draft bill"}</span>
                          )}
                          <span className="block text-[0.75rem] text-muted-foreground">{formatDate(b.date)}</span>
                        </span>
                        <span className="text-right">
                          {b.total && <span className="block tabular-nums">₹{formatAmount(b.total)}</span>}
                          <StatusBadge status={b.status as Receipt["status"]} />
                        </span>
                      </li>
                    ))}
                  </ul>
                )}
              </CardBody>
            </Card>
          )}
          {g.status === "posted" && (
            <Card className="h-fit">
              <CardHeader title="What it changed" />
              <CardBody className="space-y-2 text-sm">
                <p>The goods are in stock at {g.branch.name}, valued at ₹{formatAmount(g.totalValue)}.</p>
                <p className="text-muted-foreground">
                  Until they are billed, the value waits in Goods received, not billed. The bill clears it; a different bill price adjusts the stock value.
                </p>
              </CardBody>
            </Card>
          )}
          <Card className="h-fit">
            <CardHeader title="History" />
            <CardBody>
              <ol className="relative space-y-4 border-l pl-4 text-sm">
                <Event at={g.createdAt} who={g.createdBy} what="Created as a draft" />
                {g.updatedAt && g.updatedBy && <Event at={g.updatedAt} who={g.updatedBy} what="Last edited" />}
                {g.postedAt && <Event at={g.postedAt} who={g.postedBy} what={`Approved as ${g.number}`} tone="success" />}
                {g.cancelledAt && <Event at={g.cancelledAt} who={g.cancelledBy} what="Cancelled" tone="danger" />}
              </ol>
            </CardBody>
          </Card>
        </div>
      </div>

      <ConfirmDialog
        open={dialog === "approve"}
        onOpenChange={(v) => !v && setDialog(null)}
        title="Approve this goods receipt?"
        confirmLabel="Approve"
        loading={approve.isPending}
        onConfirm={() => approve.mutate()}
      >
        <p>It gets the next number in the series of {g.branch.name} for its financial year.</p>
        <p>The goods go into stock at the order rate and the books record them as received, not yet billed. After that it can only be cancelled.</p>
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
        <p>The draft for {s.name} is removed. It never had a number, so no gap is left in the series.</p>
        <p className="mt-2">It moves to the Recycle Bin under Administration, where it can be restored.</p>
      </ConfirmDialog>

      <FormDialog
        open={dialog === "bill"}
        onOpenChange={(v) => {
          if (!v) {
            setDialog(null);
            bill.reset();
          }
        }}
        title="Make the bill from this receipt"
        description="A draft purchase bill is made with what is not billed yet, at the order prices and GST. You can change the prices to match the supplier's invoice before approving it."
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Not now
            </Button>
            <Button form="bill-form" type="submit" loading={bill.isPending}>
              Make draft bill
            </Button>
          </>
        }
      >
        <form
          id="bill-form"
          onSubmit={(e) => {
            e.preventDefault();
            bill.mutate();
          }}
          className="space-y-3"
        >
          {bill.error && !billErrors.supplierInvoiceNo && !billErrors.supplierInvoiceDate && !billErrors.documentDate && <Alert tone="error">{errorMessage(bill.error)}</Alert>}
          <Field label="Bill date" htmlFor="bill-doc-date" error={billErrors.documentDate} hint="Separate from the supplier's invoice date. Must fall in the financial year selected on screen.">
            <Input
              id="bill-doc-date"
              type="date"
              required
              min={yearDates.min}
              max={yearDates.max}
              value={documentDate}
              aria-invalid={!!billErrors.documentDate}
              onChange={(e) => setDocumentDate(e.target.value)}
            />
          </Field>
          <Field label="Supplier's invoice number" htmlFor="bill-inv-no" error={billErrors.supplierInvoiceNo}>
            <Input
              id="bill-inv-no"
              autoFocus
              required
              maxLength={16}
              value={invoiceNo}
              aria-invalid={!!billErrors.supplierInvoiceNo}
              onChange={(e) => setInvoiceNo(e.target.value.toUpperCase())}
            />
          </Field>
          <Field label="Supplier's invoice date" htmlFor="bill-inv-date" error={billErrors.supplierInvoiceDate}>
            <Input
              id="bill-inv-date"
              type="date"
              required
              value={invoiceDate}
              aria-invalid={!!billErrors.supplierInvoiceDate}
              onChange={(e) => setInvoiceDate(e.target.value)}
            />
          </Field>
        </form>
      </FormDialog>

      <FormDialog
        open={dialog === "cancel"}
        onOpenChange={(v) => {
          if (!v) {
            setDialog(null);
            cancel.reset();
          }
        }}
        title={`Cancel ${g.number}?`}
        description="The goods go out of stock again and the books are reversed. The number stays used."
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Keep it
            </Button>
            <Button variant="destructive" form="cancel-form" type="submit" loading={cancel.isPending}>
              Cancel receipt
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

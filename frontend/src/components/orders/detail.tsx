"use client";

import { PartySnapshot } from "@/components/documents/party-snapshot";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowRight, Ban, CheckCircle2, PackageCheck, Pencil, Printer, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import {
  amountInWords,
  formatAmount,
  formatFixed,
  LINK_NOUN,
  linkHref,
  ORDER_KINDS,
  orderHref,
  parseFixed,
  taxLabel,
  taxRateHeading,
  trimZeros,
  usesGST,
  useOrders,
  useOrdersCall,
  type DocLink,
  type Order,
  type OrderKind,
  type OrderKindKey,
} from "@/lib/orders";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { formYearDates } from "@/lib/fiscal-year";
import { todayIST } from "@/lib/list-dates";
import { PageHeader } from "@/components/shell/page-header";
import { fieldErrors, formatDate, formError, Loaded, moduleLabel, OrderPage, StatusBadge } from "./shared";

export function OrderDetailView({ kind: key, orderId }: { kind: OrderKindKey; orderId: string }) {
  const k = ORDER_KINDS[key];
  const order = useOrders<Order>(k, orderId);
  return (
    <OrderPage kind={k} title={order.data?.number ?? k.singular} bare>
      <Loaded query={order} rows={8}>
        {(o) => <Detail k={k} o={o} />}
      </Loaded>
    </OrderPage>
  );
}

type Dialog = "approve" | "delete" | "cancel" | "convert" | null;

function Detail({ k, o }: { k: OrderKind; o: Order }) {
  const { href, companyId, company } = useCompany();
  const router = useRouter();
  const { call, refresh } = useOrdersCall(k);
  const [dialog, setDialog] = useState<Dialog>(null);
  const [reason, setReason] = useState("");
  const [supplierNo, setSupplierNo] = useState("");
  const [supplierDate, setSupplierDate] = useState(o.orderDate);
  const today = todayIST();
  const yearDates = formYearDates(companyId, today, company.fiscalYearStart);
  const [documentDate, setDocumentDate] = useState(today >= yearDates.min && today <= yearDates.max ? today : "");
  const purchase = k.module === "purchase";

  const approve = useMutation({
    mutationFn: () => call<{ number: string }>(`${o.id}/approve`, "POST"),
    onSuccess: ({ number }) => {
      toast.success(`${k.singular} ${number} approved.`);
      setDialog(null);
      refresh();
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const remove = useMutation({
    mutationFn: () => call<void>(o.id, "DELETE"),
    onSuccess: () => {
      toast.success("Draft deleted.");
      refresh();
      router.push(href(orderHref(k)));
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const cancel = useMutation({
    mutationFn: () => call<void>(`${o.id}/cancel`, "POST", { reason }),
    onSuccess: () => {
      toast.success(`${k.singular} ${o.number} cancelled.`);
      setDialog(null);
      refresh();
    },
  });
  const convert = useMutation({
    mutationFn: () =>
      call<DocLink>(
        `${o.id}/convert`,
        "POST",
        purchase
          ? { supplierInvoiceNo: supplierNo, supplierInvoiceDate: supplierDate, documentDate }
          : { documentDate },
      ),
    onSuccess: (doc) => {
      toast.success(`Draft ${k.next.noun} made from ${o.number}. Check it and approve it.`);
      refresh();
      router.push(href(linkHref(doc)));
    },
    onError: (e) => {
      if (!purchase) {
        toast.error(errorMessage(e));
        setDialog(null);
      }
    },
  });
  const cancelErrors = fieldErrors(cancel.error);
  const convertErrors = fieldErrors(convert.error);
  const convertGeneral = formError(convert.error, ["supplierInvoiceNo", "supplierInvoiceDate", "documentDate"]);

  const c = o.party;
  const intra = o.supplyType === "intra";
  const gst = (parseFixed(o.cgst, 2) ?? BigInt(0)) + (parseFixed(o.sgst, 2) ?? BigInt(0)) + (parseFixed(o.igst, 2) ?? BigInt(0));
  const title = o.number ?? `Draft ${k.noun}`;
  const liveReceipts = (o.receipts ?? []).filter((r) => r.status !== "cancelled");

  return (
    <>
      <PageHeader
        title={title}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <StatusBadge status={o.status} />
            {o.convertedTo && (
              <Badge tone="success">{o.convertedTo.type === "goods_receipt" ? "Goods received" : `${LINK_NOUN[o.convertedTo.type]} made`}</Badge>
            )}
            <span>
              {c.name} · ₹{formatAmount(o.total)}
            </span>
          </span>
        }
        crumbs={[{ label: moduleLabel(k) }, { label: k.title, href: href(orderHref(k)) }, { label: o.number ?? "Draft" }]}
        actions={
          <>
            {o.can.delete && (
              <Button variant="ghost" className="text-destructive" onClick={() => setDialog("delete")}>
                <Trash2 />
                Delete
              </Button>
            )}
            {o.can.cancel && (
              <Button variant="outline" onClick={() => setDialog("cancel")}>
                <Ban />
                Cancel {k.noun}
              </Button>
            )}
            {o.can.print && (
              <Link href={href(orderHref(k, `${o.id}/print`))} className={buttonClass("outline")}>
                <Printer />
                Print
              </Link>
            )}
            {o.can.edit && (
              <Link href={href(orderHref(k, `${o.id}/edit`))} className={buttonClass(o.can.approve ? "outline" : "primary")}>
                <Pencil />
                Edit
              </Link>
            )}
            {o.can.approve && (
              <Button onClick={() => setDialog("approve")}>
                <CheckCircle2 />
                Approve
              </Button>
            )}
            {o.can.receive && (
              <Link href={href(`purchase/receipts/new?order=${o.id}`)} className={buttonClass(o.can.convert ? "outline" : "primary")}>
                <PackageCheck />
                Receive goods
              </Link>
            )}
            {o.can.convert && (
              <Button onClick={() => setDialog("convert")}>
                <ArrowRight />
                {k.next.button}
              </Button>
            )}
          </>
        }
      />

      {o.status === "cancelled" && (
        <Alert tone="error" title={`Cancelled on ${formatDate(o.cancelledAt)} by ${o.cancelledBy ?? "someone"}`} className="mb-6">
          {o.cancelReason}
        </Alert>
      )}
      {o.status === "draft" && !o.can.approve && (
        <Alert className="mb-6" title="Waiting for approval">
          This draft has no number yet. Someone who can approve {k.title.toLowerCase()} at {o.branch.name} needs to approve it.
        </Alert>
      )}
      {liveReceipts.length > 0 && (
        <Alert className="mb-6" title={`Goods received on ${liveReceipts.length === 1 ? "1 goods receipt" : `${liveReceipts.length} goods receipts`}`}>
          {liveReceipts.map((r, i) => (
            <span key={r.id}>
              {i > 0 && ", "}
              <Link href={href(linkHref(r))} className="text-primary hover:underline">
                {r.number ?? "draft"}
              </Link>
            </span>
          ))}
          . Make the supplier&apos;s bill from a goods receipt, not from this order.
        </Alert>
      )}
      {o.convertedTo && o.convertedTo.type !== "goods_receipt" && (
        <Alert className="mb-6" title={`Turned into ${LINK_NOUN[o.convertedTo.type]} ${o.convertedTo.number ?? "(draft)"}`}>
          <Link href={href(linkHref(o.convertedTo))} className="text-primary hover:underline">
            Open the {LINK_NOUN[o.convertedTo.type]}
          </Link>
          . To use this {k.noun} again, delete or cancel that document first.
        </Alert>
      )}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <div className="grid gap-6 border-b p-5 md:grid-cols-2">
            <div className="space-y-1 text-sm">
              <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">{k.partyHeading}</p>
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
                  <span className="text-muted-foreground">Unregistered</span>
                )}
              </p>
              <PartySnapshot party={c} />
            </div>
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-sm">
              <Row label="Date" value={formatDate(o.orderDate)} />
              <Row label={k.untilLabel} value={formatDate(o.untilDate)} />
              <Row label="Place of supply" value={`${o.placeOfSupplyName} (${o.placeOfSupply})`} />
              <Row
                label="Tax"
                value={`${o.placeOfSupply === "96" ? "Export · IGST" : taxLabel(o.orderDate, intra)}${o.reverseCharge ? " · reverse charge" : ""}`}
              />
              <Row label={purchase ? "Receiving branch" : "Branch"} value={o.branch.name} />
              <Row label="Line of business" value={o.businessType.name} />
              {o.reference && <Row label="Reference" value={o.reference} />}
              {o.source && (
                <Row
                  label="Made from"
                  value={
                    <Link href={href(linkHref(o.source))} className="text-primary hover:underline">
                      {LINK_NOUN[o.source.type]} {o.source.number}
                    </Link>
                  }
                />
              )}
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
                  <th className="px-2 py-2.5 text-right font-medium">{taxRateHeading(o.orderDate)}</th>
                  <th className="px-4 py-2.5 text-right font-medium">Total</th>
                </tr>
              </thead>
              <tbody>
                {o.lines.map((l, i) => (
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
              {o.notes && (
                <div>
                  <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Notes</p>
                  <p className="whitespace-pre-line">{o.notes}</p>
                </div>
              )}
              <p className="text-[0.8125rem] text-muted-foreground">{amountInWords(o.total)}</p>
            </div>
            <div className="space-y-1.5 text-sm">
              <Total label="Taxable value" value={o.subtotal} />
              {usesGST(o.orderDate) && intra ? (
                <>
                  <Total label="CGST" value={o.cgst} />
                  <Total label="SGST" value={o.sgst} />
                </>
              ) : (
                <Total label={taxLabel(o.orderDate, intra)} value={intra ? o.cgst : o.igst} />
              )}
              {o.reverseCharge && <Total label="Less GST under reverse charge" value={formatFixed(-gst, 2)} muted />}
              <Total label="Round off" value={o.roundOff} muted />
              <div className="flex items-baseline justify-between border-t pt-2">
                <span className="font-semibold">Total</span>
                <span className="text-lg font-semibold tabular-nums">₹{formatAmount(o.total)}</span>
              </div>
            </div>
          </div>
        </Card>

        <Card className="h-fit">
          <CardHeader title="History" />
          <CardBody>
            <ol className="relative space-y-4 border-l pl-4 text-sm">
              <Event at={o.createdAt} who={o.createdBy} what="Created as a draft" />
              {o.updatedAt && o.updatedBy && <Event at={o.updatedAt} who={o.updatedBy} what="Last edited" />}
              {o.postedAt && <Event at={o.postedAt} who={o.postedBy} what={`Approved as ${o.number}`} tone="success" />}
              {o.cancelledAt && <Event at={o.cancelledAt} who={o.cancelledBy} what="Cancelled" tone="danger" />}
            </ol>
          </CardBody>
        </Card>
      </div>

      <ConfirmDialog
        open={dialog === "approve"}
        onOpenChange={(v) => !v && setDialog(null)}
        title={`Approve this ${k.noun}?`}
        confirmLabel="Approve"
        loading={approve.isPending}
        onConfirm={() => approve.mutate()}
      >
        <p>It gets the next number in the series of {o.branch.name} for its financial year.</p>
        <p>After that it cannot be edited or deleted, only cancelled, and it can be turned into a {k.next.noun}.</p>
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
        <p>The draft for {c.name} is removed from the list. It never had a number, so no gap is left in the series.</p>
        <p className="mt-2">It moves to the Recycle Bin under Administration, where it can be restored.</p>
      </ConfirmDialog>

      <FormDialog
        open={dialog === "convert"}
        onOpenChange={(v) => {
          if (!v) {
            setDialog(null);
            convert.reset();
          }
        }}
        title={purchase ? `Make a purchase bill from ${o.number}?` : `${k.next.button} from ${o.number}?`}
        description={
          purchase
            ? "The bill is made as a draft with the same supplier and lines. Enter the bill date and the supplier's invoice details separately."
            : "The next document is made as a draft. Choose its date in the financial year selected on screen."
        }
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Not now
            </Button>
            <Button form="convert-form" type="submit" loading={convert.isPending}>
              {k.next.button}
            </Button>
          </>
        }
      >
        <form
          id="convert-form"
          onSubmit={(e) => {
            e.preventDefault();
            convert.mutate();
          }}
          className="space-y-3"
        >
          {convertGeneral && <Alert tone="error">{convertGeneral}</Alert>}
          <Field label="Document date" htmlFor="conv-doc-date" error={convertErrors.documentDate} hint="Must fall in the financial year selected on screen.">
            <Input
              id="conv-doc-date"
              type="date"
              required
              min={yearDates.min}
              max={yearDates.max}
              value={documentDate}
              aria-invalid={!!convertErrors.documentDate}
              onChange={(e) => setDocumentDate(e.target.value)}
            />
          </Field>
          {purchase && (
            <>
              <Field label="Supplier's invoice number" htmlFor="conv-no" error={convertErrors.supplierInvoiceNo} hint="As printed on their invoice.">
                <Input
                  id="conv-no"
                  autoFocus
                  required
                  maxLength={16}
                  value={supplierNo}
                  aria-invalid={!!convertErrors.supplierInvoiceNo}
                  onChange={(e) => setSupplierNo(e.target.value.toUpperCase())}
                />
              </Field>
              <Field label="Supplier's invoice date" htmlFor="conv-date" error={convertErrors.supplierInvoiceDate}>
                <Input
                  id="conv-date"
                  type="date"
                  required
                  value={supplierDate}
                  aria-invalid={!!convertErrors.supplierInvoiceDate}
                  onChange={(e) => setSupplierDate(e.target.value)}
                />
              </Field>
            </>
          )}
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
        title={`Cancel ${o.number}?`}
        description={`The number stays used and the ${k.noun} stays on record, marked cancelled.`}
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Keep it
            </Button>
            <Button variant="destructive" form="cancel-form" type="submit" loading={cancel.isPending}>
              Cancel {k.noun}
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

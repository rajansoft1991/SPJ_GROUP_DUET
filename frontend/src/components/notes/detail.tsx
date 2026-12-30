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
import {
  amountInWords,
  formatAmount,
  formatFixed,
  NOTE_KINDS,
  noteHref,
  parseFixed,
  taxLabel,
  taxRateHeading,
  trimZeros,
  usesGST,
  useNotes,
  useNotesCall,
  type Note,
  type NoteKind,
  type NoteKindKey,
} from "@/lib/notes";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Textarea } from "@/components/ui/controls";
import { Alert, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field } from "@/components/ui/form";
import { EInvoiceCard } from "@/components/einvoice/panel";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { addressText, fieldErrors, formatDate, Loaded, moduleLabel, NotePage, StatusBadge } from "./shared";

export function NoteDetailView({ kind: key, noteId }: { kind: NoteKindKey; noteId: string }) {
  const k = NOTE_KINDS[key];
  const note = useNotes<Note>(k, noteId);
  return (
    <NotePage kind={k} title={note.data?.number ?? k.singular} bare>
      <Loaded query={note} rows={8}>
        {(n) => <Detail k={k} n={n} />}
      </Loaded>
    </NotePage>
  );
}

type Dialog = "approve" | "delete" | "cancel" | null;

const sum = (...v: string[]) => v.reduce((t, x) => t + (parseFixed(x, 2) ?? BigInt(0)), BigInt(0));

function Detail({ k, n }: { k: NoteKind; n: Note }) {
  const { href, perms } = useCompany();
  const router = useRouter();
  const { call, refresh } = useNotesCall(k);
  const [dialog, setDialog] = useState<Dialog>(null);
  const [reason, setReason] = useState("");
  const [override, setOverride] = useState(false);
  const mayOverride = canOverrideNegative(perms, n.branch.id);

  const approve = useMutation({
    mutationFn: () => call<{ number: string }>(`${n.id}/approve`, "POST", override ? { overrideNegativeStock: true } : undefined),
    onSuccess: ({ number }) => {
      toast.success(`${k.singular} ${number} approved.`);
      setDialog(null);
      setOverride(false);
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
    },
  });
  const remove = useMutation({
    mutationFn: () => call<void>(n.id, "DELETE"),
    onSuccess: () => {
      toast.success("Draft deleted.");
      refresh();
      router.push(href(noteHref(k)));
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const cancel = useMutation({
    mutationFn: () => call<void>(`${n.id}/cancel`, "POST", { reason, overrideNegativeStock: override }),
    onSuccess: () => {
      toast.success(`${k.singular} ${n.number} cancelled.`);
      setDialog(null);
      setOverride(false);
      refresh();
    },
    onError: (e) => {
      if (isShortStock(e) && mayOverride && !override) setOverride(true);
    },
  });
  const cancelErrors = fieldErrors(cancel.error);

  const p = n.party;
  const intra = n.supplyType === "intra";
  const gst = sum(n.cgst, n.sgst, n.igst);
  const isReturn = n.reason === "return";
  const docLabel = `${k.doc.noun} ${n.document.number ?? ""}`;

  return (
    <>
      <PageHeader
        title={n.number ?? `Draft ${k.noun}`}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <StatusBadge status={n.status} />
            <span>
              {p.name} · ₹{formatAmount(n.total)} · {n.reasonLabel}
            </span>
          </span>
        }
        crumbs={[{ label: moduleLabel(k) }, { label: k.title, href: href(noteHref(k)) }, { label: n.number ?? "Draft" }]}
        actions={
          <>
            {n.can.delete && (
              <Button variant="ghost" className="text-destructive" onClick={() => setDialog("delete")}>
                <Trash2 />
                Delete
              </Button>
            )}
            {n.can.cancel && (
              <Button variant="outline" onClick={() => setDialog("cancel")}>
                <Ban />
                Cancel {k.noun}
              </Button>
            )}
            {n.can.print && (
              <Link href={href(noteHref(k, `${n.id}/print`))} className={buttonClass("outline")}>
                <Printer />
                Print
              </Link>
            )}
            {n.can.edit && (
              <Link href={href(noteHref(k, `${n.id}/edit`))} className={buttonClass(n.can.approve ? "outline" : "primary")}>
                <Pencil />
                Edit
              </Link>
            )}
            {n.can.approve && (
              <Button onClick={() => setDialog("approve")}>
                <CheckCircle2 />
                Approve
              </Button>
            )}
          </>
        }
      />

      {n.status === "cancelled" && (
        <Alert tone="error" title={`Cancelled on ${formatDate(n.cancelledAt)} by ${n.cancelledBy ?? "someone"}`} className="mb-6">
          {n.cancelReason}
        </Alert>
      )}
      {n.status === "draft" && !n.can.approve && (
        <Alert className="mb-6" title="Waiting for approval">
          This draft has no number yet and changes nothing until someone who can approve {k.title.toLowerCase()} at {n.branch.name} approves it.
        </Alert>
      )}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <div className="grid gap-6 border-b p-5 md:grid-cols-2">
            <div className="space-y-1 text-sm">
              <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">{k.partyHeading}</p>
              <p className="font-semibold">{p.name}</p>
              {addressText(p.address) && <p className="text-muted-foreground">{addressText(p.address)}</p>}
              {p.state && (
                <p className="text-muted-foreground">
                  {p.state} ({p.stateCode})
                </p>
              )}
              <p>
                {p.gstin ? (
                  <>
                    GSTIN <code>{p.gstin}</code>
                  </>
                ) : (
                  <span className="text-muted-foreground">Unregistered</span>
                )}
              </p>
              <PartySnapshot party={p} />
            </div>
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-sm">
              <Row label="Date" value={formatDate(n.noteDate)} />
              <Row
                label={`Against ${k.doc.noun}`}
                value={
                  n.can.openDocument ? (
                    <Link href={href(k.doc.href(n.document.id))} className="text-primary hover:underline">
                      {n.document.number}
                    </Link>
                  ) : (
                    n.document.number
                  )
                }
              />
              <Row label={`${k.doc.title} date`} value={formatDate(n.document.date)} />
              <Row label="Reason" value={n.reasonLabel} />
              <Row label="Place of supply" value={`${n.placeOfSupplyName} (${n.placeOfSupply})`} />
              <Row label="Tax" value={`${taxLabel(n.document.date, intra)}${n.reverseCharge ? " · reverse charge" : ""}`} />
              <Row label="Branch" value={n.branch.name} />
            </dl>
          </div>

          <div className="overflow-x-auto">
            <table className="w-full min-w-[44rem] text-sm">
              <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="w-8 px-4 py-2.5 font-medium">#</th>
                  <th className="px-2 py-2.5 font-medium">Description</th>
                  <th className="px-2 py-2.5 text-right font-medium">Qty</th>
                  <th className="px-2 py-2.5 text-right font-medium">{isReturn ? "Rate" : "Less per unit"}</th>
                  <th className="px-2 py-2.5 text-right font-medium">Taxable</th>
                  <th className="px-2 py-2.5 text-right font-medium">{taxRateHeading(n.document.date)}</th>
                  <th className="px-4 py-2.5 text-right font-medium">Total</th>
                </tr>
              </thead>
              <tbody>
                {n.lines.map((l, i) => (
                  <tr key={i} className="border-t align-top">
                    <td className="px-4 py-3 text-muted-foreground tabular-nums">{i + 1}</td>
                    <td className="px-2 py-3">
                      <div>{l.description}</div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        HSN/SAC {l.hsn} · line {l.docLineNo} of the {k.doc.noun}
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
                      {formatAmount(sum(l.cgst, l.sgst, l.igst))}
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
              {n.notes && (
                <div>
                  <p className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Notes</p>
                  <p className="whitespace-pre-line">{n.notes}</p>
                </div>
              )}
              <p className="text-[0.8125rem] text-muted-foreground">{amountInWords(n.total)}</p>
            </div>
            <div className="space-y-1.5 text-sm">
              <Total label="Taxable value" value={n.subtotal} />
              {usesGST(n.document.date) && intra ? (
                <>
                  <Total label="CGST" value={n.cgst} />
                  <Total label="SGST" value={n.sgst} />
                </>
              ) : (
                <Total label={taxLabel(n.document.date, intra)} value={intra ? n.cgst : n.igst} />
              )}
              {n.reverseCharge && <Total label="Less GST under reverse charge" value={formatFixed(-gst, 2)} muted />}
              <Total label="Round off" value={n.roundOff} muted />
              <div className="flex items-baseline justify-between border-t pt-2">
                <span className="font-semibold">Total</span>
                <span className="text-lg font-semibold tabular-nums">₹{formatAmount(n.total)}</span>
              </div>
            </div>
          </div>
        </Card>

        <div className="space-y-6">
          {k.key === "credit_note" && n.status !== "draft" && <EInvoiceCard kind="credit-note" docId={n.id} />}
          {n.status === "posted" && (
            <Card className="h-fit">
              <CardHeader title="What it changed" />
              <CardBody className="space-y-2 text-sm">
                <p>
                  {k.module === "sales" ? "The customer owes" : "You owe the supplier"} ₹{formatAmount(n.total)} less on {docLabel}.
                </p>
                {isReturn && (
                  <p className="text-muted-foreground">
                    {k.module === "sales" ? "The returned goods are back in stock" : "The goods sent back are out of stock"} at {n.branch.name}.
                  </p>
                )}
                <p className="text-muted-foreground">It is in the books and in the GST returns for its month.</p>
              </CardBody>
            </Card>
          )}
          <Card className="h-fit">
            <CardHeader title="History" />
            <CardBody>
              <ol className="relative space-y-4 border-l pl-4 text-sm">
                <Event at={n.createdAt} who={n.createdBy} what="Created as a draft" />
                {n.updatedAt && n.updatedBy && <Event at={n.updatedAt} who={n.updatedBy} what="Last edited" />}
                {n.postedAt && <Event at={n.postedAt} who={n.postedBy} what={`Approved as ${n.number}`} tone="success" />}
                {n.cancelledAt && <Event at={n.cancelledAt} who={n.cancelledBy} what="Cancelled" tone="danger" />}
              </ol>
            </CardBody>
          </Card>
        </div>
      </div>

      <ConfirmDialog
        open={dialog === "approve"}
        onOpenChange={(v) => {
          if (!v) {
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
        <p>It gets the next number in the series of {n.branch.name} for its financial year.</p>
        <p>
          It reduces what is owed on {docLabel}
          {isReturn ? ", moves the goods in stock" : ""} and posts to the books. After that it can only be cancelled.
        </p>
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
        <p>The draft for {p.name} is removed. It never had a number, so no gap is left in the series.</p>
        <p className="mt-2">It moves to the Recycle Bin under Administration, where it can be restored.</p>
      </ConfirmDialog>

      <FormDialog
        open={dialog === "cancel"}
        onOpenChange={(v) => {
          if (!v) {
            setDialog(null);
            setOverride(false);
            cancel.reset();
          }
        }}
        title={override ? `Cancel ${n.number} below zero?` : `Cancel ${n.number}?`}
        description={`What it changed is undone: ${docLabel} is owed in full again${isReturn ? " and the stock goes back" : ""}. The number stays used.`}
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

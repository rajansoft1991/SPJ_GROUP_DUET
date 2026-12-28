"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Ban, Download, FileCheck2 } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { CANCEL_REASONS, KIND_LABEL, type EInvoiceKind, type EInvoiceView } from "@/lib/einvoice";
import { useSales, useSalesCall } from "@/lib/sales";
import { formatDateTime } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Select } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";

/**
 * The e-invoice of an approved invoice or credit note: whether it applies, what stops it, and its
 * IRN once reported. Shown only when the company has e-invoicing on and the document falls under it,
 * or when it already has an e-invoice.
 */
export function EInvoiceCard({ kind, docId }: { kind: EInvoiceKind; docId: string }) {
  const view = useSales<EInvoiceView>(`einvoices/${kind}/${docId}`);
  const v = view.data;
  if (!v) return null;
  if (!v.applicable && !v.record) {
    if (!v.reason) return null;
    return (
      <Card className="h-fit">
        <CardHeader title="E-invoice" />
        <CardBody className="text-sm text-muted-foreground">{v.reason}</CardBody>
      </Card>
    );
  }
  return <Panel kind={kind} v={v} />;
}

function Panel({ kind, v }: { kind: EInvoiceKind; v: EInvoiceView }) {
  const { call, refresh } = useSalesCall();
  const [confirm, setConfirm] = useState(false);
  const [cancelOpen, setCancelOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [remark, setRemark] = useState("");
  const rec = v.record;
  const live = rec?.status === "generated" || rec?.status === "cancelled";
  const sandbox = (rec?.mode ?? v.mode) === "sandbox";
  const label = KIND_LABEL[kind].toLowerCase();

  const generate = useMutation({
    mutationFn: () => call<EInvoiceView>(`einvoices/${kind}/${v.docId}/generate`, "POST"),
    onSuccess: () => {
      toast.success(sandbox ? "Sandbox IRN made. It is for testing only." : "E-invoice reported. The IRN is on the print.");
      setConfirm(false);
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setConfirm(false);
    },
    onSettled: () => refresh(),
  });

  const cancel = useMutation({
    mutationFn: () => call<EInvoiceView>(`einvoices/${kind}/${v.docId}/cancel`, "POST", { reason, remark: remark.trim() }),
    onSuccess: () => {
      toast.success(`E-invoice cancelled. You can now cancel the ${label} itself if you need to.`);
      setCancelOpen(false);
      setReason("");
      setRemark("");
      refresh();
    },
    onError: (e) => toast.error(errorMessage(e)),
  });

  const download = () => {
    const blob = new Blob([JSON.stringify(v.payload, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = Object.assign(document.createElement("a"), { href: url, download: `${v.number.replaceAll("/", "-")}-einvoice.json` });
    a.click();
    URL.revokeObjectURL(url);
  };

  const canStillCancel = rec?.status === "generated" && v.cancelBy && new Date(v.cancelBy) > new Date();
  const remarkOk = remark.trim().length >= 3 && remark.trim().length <= 100;

  return (
    <Card className="h-fit">
      <CardHeader
        title="E-invoice"
        action={
          <span className="flex gap-1">
            {sandbox && <Badge tone="warning">Sandbox</Badge>}
            {rec?.status === "generated" && <Badge tone="success">IRN issued</Badge>}
            {rec?.status === "cancelled" && <Badge tone="danger">Cancelled</Badge>}
            {rec?.status === "failed" && <Badge tone="danger">Refused</Badge>}
            {!rec && <Badge>Not reported</Badge>}
          </span>
        }
      />
      <CardBody className="space-y-3 text-sm">
        {sandbox && (
          <p className="text-[0.8125rem] text-muted-foreground">
            Sandbox mode answers here without the GST portal, so this IRN is not valid on a real invoice.
          </p>
        )}

        {live && rec && (
          <dl className="space-y-2">
            <div>
              <dt className="text-[0.75rem] uppercase tracking-wide text-muted-foreground">IRN</dt>
              <dd>
                <code className="break-all text-[0.75rem]">{rec.irn}</code>
              </dd>
            </div>
            <div className="flex gap-6">
              <div>
                <dt className="text-[0.75rem] uppercase tracking-wide text-muted-foreground">Ack no</dt>
                <dd className="tabular-nums">{rec.ackNo}</dd>
              </div>
              <div>
                <dt className="text-[0.75rem] uppercase tracking-wide text-muted-foreground">Ack date</dt>
                <dd>{formatDateTime(rec.ackAt)}</dd>
              </div>
            </div>
            <p className="text-[0.8125rem] text-muted-foreground">Reported by {rec.createdBy}.</p>
          </dl>
        )}

        {rec?.status === "cancelled" && (
          <Alert tone="error" title={`Cancelled ${formatDateTime(rec.cancelledAt)} by ${rec.cancelledBy ?? "someone"}`}>
            {CANCEL_REASONS[rec.cancelReason ?? ""] ?? "Cancelled"}: {rec.cancelRemark}
          </Alert>
        )}
        {rec?.status === "failed" && (
          <Alert tone="error" title="The portal refused it">
            {rec.error}
          </Alert>
        )}

        {!live && v.problems.length > 0 && (
          <Alert tone="error" title="Fix these before reporting">
            <ul className="list-disc space-y-0.5 pl-4">
              {v.problems.map((p, i) => (
                <li key={i}>{p.field ? `${p.field}: ${p.message}` : p.message}</li>
              ))}
            </ul>
          </Alert>
        )}
        {!live && v.problems.length === 0 && v.applicable && (
          <p className="text-muted-foreground">
            This {label} is ready to report. The IRN and QR code then go on the print.
          </p>
        )}
        {rec?.status === "generated" && v.cancelBy && (
          <p className="text-[0.8125rem] text-muted-foreground">
            {canStillCancel
              ? `The portal takes a cancellation until ${formatDateTime(v.cancelBy)}. While the IRN stands, the ${label} itself can't be cancelled.`
              : `The 24-hour window to cancel on the portal closed on ${formatDateTime(v.cancelBy)}. Correct it with a credit or debit note instead.`}
          </p>
        )}

        <div className="flex flex-wrap gap-2 pt-1">
          {v.can.generate && !live && (
            <Button size="sm" disabled={v.problems.length > 0} onClick={() => setConfirm(true)}>
              <FileCheck2 />
              {rec?.status === "failed" ? "Try again" : "Generate IRN"}
            </Button>
          )}
          {v.can.cancel && canStillCancel && (
            <Button size="sm" variant="outline" onClick={() => setCancelOpen(true)}>
              <Ban />
              Cancel e-invoice
            </Button>
          )}
          {!!v.payload && (
            <Button size="sm" variant="ghost" onClick={download}>
              <Download />
              JSON
            </Button>
          )}
        </div>
      </CardBody>

      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={sandbox ? `Make a sandbox IRN for ${v.number}?` : `Report ${v.number} to the GST portal?`}
        confirmLabel={sandbox ? "Make sandbox IRN" : "Report e-invoice"}
        loading={generate.isPending}
        onConfirm={() => generate.mutate()}
      >
        {sandbox
          ? "Sandbox mode is for testing: nothing reaches the GST portal and the IRN is not valid."
          : `Once the portal gives an IRN, the ${label} can only be changed by cancelling the e-invoice within 24 hours, and the portal never takes the same number again.`}
      </ConfirmDialog>

      <FormDialog
        open={cancelOpen}
        onOpenChange={setCancelOpen}
        title={`Cancel the e-invoice of ${v.number}?`}
        description={`The portal never takes ${v.number} again, so a corrected ${label} needs a new number.`}
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setCancelOpen(false)}>
              Keep it
            </Button>
            <Button variant="destructive" loading={cancel.isPending} disabled={!reason || !remarkOk} onClick={() => cancel.mutate()}>
              Cancel e-invoice
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <Field label="Reason" htmlFor="ei-reason">
            <Select id="ei-reason" value={reason} onChange={(e) => setReason(e.target.value)}>
              <option value="">Choose a reason</option>
              {Object.entries(CANCEL_REASONS).map(([code, text]) => (
                <option key={code} value={code}>
                  {text}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Remark" htmlFor="ei-remark" hint="3 to 100 characters, sent to the portal.">
            <Input id="ei-remark" maxLength={100} value={remark} onChange={(e) => setRemark(e.target.value)} />
          </Field>
        </div>
      </FormDialog>
    </Card>
  );
}

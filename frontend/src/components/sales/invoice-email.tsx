"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { FileDown, Mail } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { downloadFile, formatAmount, useSalesCall, type Invoice } from "@/lib/sales";
import { Button } from "@/components/ui/button";
import { FormDialog, Textarea } from "@/components/ui/controls";
import { Alert } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { RequestIdentityAlert } from "@/components/documents/request-identity-alert";
import { useRequestIdentity } from "@/lib/request-identity";
import { fieldErrors, formatDate, formError } from "./shared";

/** Downloads the invoice as a PDF made on the server. */
export function PdfButton({ inv }: { inv: Invoice }) {
  const { companyId, branchId } = useCompany();
  const pdf = useMutation({
    mutationFn: () => downloadFile(`/c/${companyId}/sales/invoices/${inv.id}/pdf`, branchId),
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <Button variant="outline" loading={pdf.isPending} onClick={() => pdf.mutate()}>
      <FileDown />
      PDF
    </Button>
  );
}

/** Sends an approved invoice by email, with the PDF attached. */
export function EmailButton({ inv }: { inv: Invoice }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>
        <Mail />
        Email
      </Button>
      {open && <EmailDialog inv={inv} onClose={() => setOpen(false)} />}
    </>
  );
}

function EmailDialog({ inv, onClose }: { inv: Invoice; onClose: () => void }) {
  const { call, refresh } = useSalesCall();
  // Reuse the attempt if the browser retries or loses the response.
  const identity = useRequestIdentity();
  const [to, setTo] = useState(inv.customer.email ?? "");
  const [cc, setCc] = useState("");
  const [subject, setSubject] = useState("");
  const [message, setMessage] = useState("");
  const send = useMutation({
    mutationFn: () => {
      if (!identity.ready) throw new Error(identity.error);
      return call<{ to: string[] }>(`invoices/${inv.id}/email`, "POST", { to, cc, subject, message, dispatchId: identity.key });
    },
    onSuccess: (r) => {
      toast.success(`Invoice ${inv.number} accepted by the mail server for ${r.to.join(", ")}.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(send.error);
  const general = formError(send.error, ["to", "cc", "subject", "message"]);

  return (
    <FormDialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Email ${inv.number}`}
      description="The invoice goes as a PDF attachment. Replies come back to your own email address."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button loading={send.isPending} disabled={!identity.ready} onClick={() => send.mutate()}>
            <Mail />
            Send
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <RequestIdentityAlert error={identity.error} onRetry={identity.retry} />
        {general && <Alert tone="error">{general}</Alert>}
        <Field label="To" htmlFor="mail-to" error={errors.to} hint="Separate more than one address with commas.">
          <Input id="mail-to" type="text" value={to} onChange={(e) => setTo(e.target.value)} aria-invalid={!!errors.to} />
        </Field>
        <Field label="Cc" htmlFor="mail-cc" error={errors.cc}>
          <Input id="mail-cc" type="text" value={cc} onChange={(e) => setCc(e.target.value)} aria-invalid={!!errors.cc} />
        </Field>
        <Field label="Subject" htmlFor="mail-subject" error={errors.subject}>
          <Input
            id="mail-subject"
            value={subject}
            onChange={(e) => setSubject(e.target.value)}
            placeholder={`Invoice ${inv.number}`}
            aria-invalid={!!errors.subject}
          />
        </Field>
        <Field label="Message" htmlFor="mail-message" error={errors.message} hint="Leave it blank for a short standard note.">
          <Textarea
            id="mail-message"
            rows={5}
            value={message}
            onChange={(e) => setMessage(e.target.value)}
            placeholder={`Dear ${inv.customer.name}, please find attached invoice ${inv.number} dated ${formatDate(inv.invoiceDate)} for ₹${formatAmount(inv.total)}.`}
            aria-invalid={!!errors.message}
          />
        </Field>
      </div>
    </FormDialog>
  );
}

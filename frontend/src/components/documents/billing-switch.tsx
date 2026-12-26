"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { FormDialog } from "@/components/ui/controls";
import { Field, Input } from "@/components/ui/form";

/*
 * DUET-FIX 14: the dialog that turns a billing switch off (Company All Billing, Branch All Billing,
 * Product Stop Billing). Turning off needs a reason; turning on needs none. The server holds new
 * bills and changes to unposted bills; approved bills stay as they are.
 */
export function BillingOffDialog({
  open,
  title,
  effect,
  pending,
  onCancel,
  onConfirm,
}: {
  open: boolean;
  title: string;
  effect: string;
  pending?: boolean;
  onCancel: () => void;
  onConfirm: (reason: string) => void;
}) {
  const [reason, setReason] = useState("");
  return (
    <FormDialog
      open={open}
      onOpenChange={(o) => !o && onCancel()}
      title={title}
      description={`${effect} Approved bills stay as they are.`}
      footer={
        <>
          <Button variant="ghost" onClick={onCancel}>
            Cancel
          </Button>
          <Button
            variant="destructive"
            loading={pending}
            disabled={!reason.trim()}
            onClick={() => onConfirm(reason.trim())}
          >
            Turn billing off
          </Button>
        </>
      }
    >
      <Field label="Reason" htmlFor="billing-off-reason">
        <Input
          id="billing-off-reason"
          value={reason}
          onChange={(e) => setReason(e.target.value)}
        />
      </Field>
    </FormDialog>
  );
}

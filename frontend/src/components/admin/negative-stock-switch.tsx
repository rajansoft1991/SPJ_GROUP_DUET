"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useAdminCall, type BranchRow, type CompanySettings } from "@/lib/admin";
import { errorMessage } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { FormDialog } from "@/components/ui/controls";
import { Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";

/*
 * Duet D2.4: the company's and each branch's Allow Negative Stock switch, off by default. Negative
 * stock can be eligible only where the product, the company and the branch all allow it; the stock
 * check at posting decides. The switches are the stock contract's own endpoints (#122); every change
 * needs a reason and is audited.
 */

function ReasonDialog({ title, effect, pending, onCancel, onConfirm }: { title: string; effect: string; pending: boolean; onCancel: () => void; onConfirm: (reason: string) => void }) {
  const [reason, setReason] = useState("");
  return (
    <FormDialog open onOpenChange={(o) => !o && onCancel()} title={title} description={effect}
      footer={<>
        <Button variant="ghost" onClick={onCancel}>Cancel</Button>
        <Button loading={pending} disabled={!reason.trim()} onClick={() => onConfirm(reason.trim())}>Save</Button>
      </>}>
      <Field label="Reason" htmlFor="neg-reason">
        <Input id="neg-reason" value={reason} maxLength={200} onChange={(e) => setReason(e.target.value)} />
      </Field>
    </FormDialog>
  );
}

export function CompanyNegativeStockCard({ s }: { s: CompanySettings }) {
  const on = !!s.company.allowNegativeStock;
  const [asking, setAsking] = useState(false);
  const { call, refresh } = useAdminCall();
  const save = useMutation({
    mutationFn: (reason: string) => call("company/negative-stock-allowed", "PUT", { enabled: !on, reason }),
    onSuccess: () => { toast.success(on ? "Negative stock is no longer allowed in this company." : "This company now allows negative stock where its branch and product also allow it."); setAsking(false); refresh(true); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <Card>
      <CardHeader title="Negative stock" description="A bill may go below zero only where the product, this company and the branch all allow it. Otherwise only the stock that is there is billed." />
      <CardBody className="flex flex-wrap items-center justify-between gap-3">
        <Badge tone={on ? "warning" : "neutral"}>{on ? "Allowed" : "Not allowed"}</Badge>
        {s.canEdit && <Button variant="outline" onClick={() => setAsking(true)}>{on ? "Stop allowing negative stock" : "Allow negative stock"}</Button>}
      </CardBody>
      {asking && (
        <ReasonDialog title={on ? "Stop allowing negative stock?" : "Allow negative stock in this company?"}
          effect={on ? "No branch of this company will bill more than its stock." : "Branches that also allow it may bill products that allow it beyond their stock."}
          pending={save.isPending} onCancel={() => setAsking(false)} onConfirm={(r) => save.mutate(r)} />
      )}
    </Card>
  );
}

export function BranchNegativeStockButton({ b }: { b: BranchRow }) {
  const on = !!b.allowNegativeStock;
  const [asking, setAsking] = useState(false);
  const { call, refresh } = useAdminCall();
  const save = useMutation({
    mutationFn: (reason: string) => call(`branches/${b.id}/negative-stock-allowed`, "PUT", { enabled: !on, reason }),
    onSuccess: () => { toast.success(on ? `${b.name} no longer allows negative stock.` : `${b.name} now allows negative stock where the company and product allow it.`); setAsking(false); refresh(); },
    onError: (e) => toast.error(errorMessage(e)),
  });
  return (
    <>
      <Button variant="ghost" size="sm" onClick={() => setAsking(true)}>{on ? `Stop negative stock at ${b.name}` : `Allow negative stock at ${b.name}`}</Button>
      {asking && (
        <ReasonDialog title={on ? `Stop allowing negative stock at ${b.name}?` : `Allow negative stock at ${b.name}?`}
          effect="This applies together with the company's and each product's own setting." pending={save.isPending}
          onCancel={() => setAsking(false)} onConfirm={(r) => save.mutate(r)} />
      )}
    </>
  );
}

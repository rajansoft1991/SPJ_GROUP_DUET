"use client";

import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { ArrowRight, Ban, CheckCircle2, ExternalLink, Pencil, Printer, Trash2, Undo2 } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { amountOrBlank, rupees, SOURCE_PATH, useFinance, useFinanceCall, type Journal } from "@/lib/finance";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Select, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { fieldErrors, FinancePage, formatDate, Loaded, StatusBadge } from "./shared";

export function JournalDetailRoute() {
  const { entryId } = useParams<{ entryId: string }>();
  return <JournalDetailView key={entryId} entryId={entryId} />;
}

function JournalDetailView({ entryId }: { entryId: string }) {
  const entry = useFinance<Journal>(`journals/${entryId}`);
  return (
    <FinancePage resource="finance.journal" title={entry.data?.number ?? "Journal entry"} bare>
      <Loaded query={entry} rows={8}>
        {(d) => <Detail entry={d} />}
      </Loaded>
    </FinancePage>
  );
}

type Dialog = "approve" | "delete" | "cancel" | null;

function Detail({ entry: d }: { entry: Journal }) {
  const { href } = useCompany();
  const router = useRouter();
  const { call, refresh } = useFinanceCall();
  const [dialog, setDialog] = useState<Dialog>(null);
  const [reason, setReason] = useState("");
  const manual = d.source === "manual";
  const reversal = !!d.reversalOf;
  const sourcePath = d.sourceId && d.source !== "manual" && d.source !== "contra" && d.source !== "refund" ? href(SOURCE_PATH[d.source](d.sourceId)) : null;
  const title = d.number ? (reversal ? `Reversal of ${d.number}` : d.number) : "Draft journal";

  const approve = useMutation({
    mutationFn: () => call<{ number: string }>(`journals/${d.id}/approve`, "POST"),
    onSuccess: ({ number }) => {
      toast.success(`Journal ${number} approved and posted.`);
      setDialog(null);
      refresh();
    },
    onError: (e) => {
      toast.error(errorMessage(e), { duration: 10000 });
      setDialog(null);
    },
  });
  const remove = useMutation({
    mutationFn: () => call<void>(`journals/${d.id}`, "DELETE"),
    onSuccess: () => {
      toast.success("Draft deleted.");
      refresh();
      router.push(href("finance/journals"));
    },
    onError: (e) => {
      toast.error(errorMessage(e));
      setDialog(null);
    },
  });
  const cancel = useMutation({
    mutationFn: () => call<void>(`journals/${d.id}/cancel`, "POST", { reason }),
    onSuccess: () => {
      toast.success(`Journal ${d.number} cancelled. A reversing entry has been posted.`);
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
            {reversal ? <Badge tone="neutral">Reversal</Badge> : <StatusBadge status={d.status} />}
            <Badge tone={manual ? "primary" : "neutral"}>{d.sourceLabel}</Badge>
            <span className="inline-flex flex-wrap items-center gap-1.5">
              {d.branch.name}
              {d.toBranch && (
                <>
                  <ArrowRight className="size-3.5" />
                  {d.toBranch.name}
                </>
              )}
              {" · "}
              {formatDate(d.date)} · {rupees(d.total)}
            </span>
          </span>
        }
        crumbs={[{ label: "Finance" }, { label: "Journal entries", href: href("finance/journals") }, { label: d.number ?? "Draft" }]}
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
                Cancel journal
              </Button>
            )}
            {sourcePath && d.can.source && (
              <Link href={sourcePath} className={buttonClass("outline")}>
                <ExternalLink />
                Open the {d.sourceLabel.toLowerCase()}
              </Link>
            )}
            {d.can.print && (
              <Link href={href(`finance/journals/${d.id}/print`)} className={buttonClass("outline")}>
                <Printer />
                Print
              </Link>
            )}
            {d.can.edit && (
              <Link href={href(`finance/journals/${d.id}/edit`)} className={buttonClass(d.can.approve ? "outline" : "primary")}>
                <Pencil />
                Edit
              </Link>
            )}
            {d.can.approve && (
              <Button onClick={() => setDialog("approve")}>
                <CheckCircle2 />
                Approve
              </Button>
            )}
          </>
        }
      />

      {d.status === "cancelled" && (
        <Alert tone="error" title={`Cancelled on ${formatDate(d.cancelledAt)} by ${d.cancelledBy ?? "someone"}`} className="mb-6">
          {d.cancelReason}
          {d.cancelReason && !/[.!?]$/.test(d.cancelReason) ? "." : ""}{" "}
          {d.reversedBy && (
            <>
              A{" "}
              <Link href={href(`finance/journals/${d.reversedBy.id}`)} className="font-medium underline">
                reversing entry
              </Link>{" "}
              dated {formatDate(d.date)} takes it back out of the books.
            </>
          )}
        </Alert>
      )}
      {reversal && d.reversalOf && (
        <Alert className="mb-6" title="This entry reverses a cancelled one">
          It swaps the debits and credits of{" "}
          <Link href={href(`finance/journals/${d.reversalOf.id}`)} className="font-medium underline">
            {d.reversalOf.name || "the original"}
          </Link>{" "}
          on the same date, so the two cancel out. It cannot be changed.
        </Alert>
      )}
      {!manual && !reversal && d.status === "posted" && (
        <Alert className="mb-6" title={`Posted by ${d.sourceLabel.toLowerCase()} ${d.number}`}>
          The {d.sourceLabel.toLowerCase()} wrote this entry when it was approved. To change it, cancel the document; that reverses this entry too.
        </Alert>
      )}
      {d.refundOf && (
        <Alert className="mb-6" title="Pays back an advance">
          This refund pays back part of{" "}
          <Link href={href(`finance/payments/${d.refundOf.id}`)} className="font-medium underline">
            {d.refundOf.name || "the advance"}
          </Link>
          . Once approved, that much of it is no longer on account; cancelling the refund gives it back.
        </Alert>
      )}
      {d.status === "draft" && !d.can.approve && (
        <Alert className="mb-6" title="Waiting for approval">
          This draft is not in the books yet. Someone who can approve journal entries at {d.branch.name} needs to approve it.
        </Alert>
      )}
      {d.partial && (
        <Alert className="mb-6" title="You see one branch's side">
          This entry also books lines at a branch your roles do not cover, so its lines here do not add up to the full amount.
        </Alert>
      )}

      {d.companyCommon && d.status === "posted" && !reversal && <CommonAllocation entryId={d.id} date={d.date} bookedBranchId={d.branch.id} />}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <dl className="grid gap-x-6 gap-y-3 border-b p-5 text-sm sm:grid-cols-2 lg:grid-cols-4">
            <Info label="Branch" value={d.toBranch ? `${d.branch.name} → ${d.toBranch.name}` : d.branch.name} />
            <Info label="Date" value={formatDate(d.date)} />
            <Info label="Type" value={d.sourceLabel} />
            <Info label="Reference" value={d.reference || "—"} />
            <div className="sm:col-span-2 lg:col-span-4">
              <dt className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">Narration</dt>
              <dd className="mt-0.5 whitespace-pre-line">{d.narration}</dd>
            </div>
          </dl>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[40rem] text-sm">
              <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="w-8 px-4 py-2.5 font-medium">#</th>
                  <th className="px-2 py-2.5 font-medium">Account</th>
                  <th className="px-2 py-2.5 text-right font-medium">Debit</th>
                  <th className="px-4 py-2.5 text-right font-medium">Credit</th>
                </tr>
              </thead>
              <tbody>
                {d.lines.map((l) => (
                  <tr key={l.lineNo} className="border-t align-top">
                    <td className="px-4 py-3 text-muted-foreground tabular-nums">{l.lineNo}</td>
                    <td className={cn("px-2 py-3", /[1-9]/.test(l.credit) && "pl-8")}>
                      {d.can.ledger ? (
                        <Link href={href(`finance/accounts/${l.account.id}`)} className="font-medium hover:underline">
                          {l.account.name}
                        </Link>
                      ) : (
                        <span className="font-medium">{l.account.name}</span>
                      )}
                      <div className="text-[0.75rem] text-muted-foreground">
                        <code>{l.account.code}</code>
                        {l.party && ` · ${l.party.name}`}
                        {d.toBranch && ` · ${l.branch.name}`}
                        {l.narration && ` · ${l.narration}`}
                      </div>
                    </td>
                    <td className="px-2 py-3 text-right tabular-nums">{amountOrBlank(l.debit)}</td>
                    <td className="px-4 py-3 text-right tabular-nums">{amountOrBlank(l.credit)}</td>
                  </tr>
                ))}
              </tbody>
              <tfoot>
                <tr className="border-t bg-muted/30 font-semibold">
                  <td colSpan={2} className="px-4 py-3 text-right">
                    Total
                  </td>
                  <td className="px-2 py-3 text-right tabular-nums">{rupees(d.debit)}</td>
                  <td className="px-4 py-3 text-right tabular-nums">{rupees(d.credit)}</td>
                </tr>
              </tfoot>
            </table>
          </div>
        </Card>

        <div className="space-y-6">
          <Card className="h-fit">
            <CardHeader title="History" />
            <CardBody>
              <ol className="relative space-y-4 border-l pl-4 text-sm">
                <Event at={d.createdAt} who={d.createdBy} what={manual && !reversal ? "Drafted" : "Posted automatically"} />
                {d.updatedAt && d.updatedBy && <Event at={d.updatedAt} who={d.updatedBy} what="Last edited" />}
                {manual && !reversal && d.postedAt && <Event at={d.postedAt} who={d.postedBy} what={`Approved as ${d.number}`} tone="success" />}
                {d.cancelledAt && <Event at={d.cancelledAt} who={d.cancelledBy} what="Cancelled" tone="danger" />}
              </ol>
              {manual && !reversal && d.status !== "draft" && (
                <p className="mt-4 text-[0.8125rem] text-muted-foreground">
                  {d.printCount === 0 ? "Not printed yet." : `Printed ${d.printCount} time${d.printCount === 1 ? "" : "s"}.`}
                </p>
              )}
            </CardBody>
          </Card>
          {(d.reversedBy || d.reversalOf) && (
            <Card className="h-fit">
              <CardBody className="space-y-2 text-[0.8125rem] text-muted-foreground">
                <p className="flex items-center gap-1.5 font-medium text-foreground">
                  <Undo2 className="size-4" />
                  {d.reversedBy ? "Reversed" : "Reverses"}
                </p>
                <Link href={href(`finance/journals/${(d.reversedBy ?? d.reversalOf)!.id}`)} className={buttonClass("outline", "sm")}>
                  {d.reversedBy ? "Open the reversing entry" : "Open the original entry"}
                </Link>
              </CardBody>
            </Card>
          )}
        </div>
      </div>

      <ConfirmDialog
        open={dialog === "approve"}
        onOpenChange={(o) => !o && setDialog(null)}
        title="Approve this journal?"
        confirmLabel="Approve"
        loading={approve.isPending}
        onConfirm={() => approve.mutate()}
      >
        <p>
          It gets the next JV number of {d.branch.name} for its financial year and is posted to the ledger on {formatDate(d.date)}.
        </p>
        <p>After that it cannot be edited or deleted, only cancelled with a reversing entry.</p>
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
        <p>The draft is removed from the list. It was never posted and never had a number, so the books do not change.</p>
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
        description={`A reversing entry dated ${formatDate(d.date)} is posted, so the accounts go back to what they were. The number stays used and the journal stays on record, marked cancelled.`}
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setDialog(null)}>
              Keep it
            </Button>
            <Button variant="destructive" form="cancel-form" type="submit" loading={cancel.isPending}>
              Cancel journal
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

function Info({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div>
      <dt className="text-[0.75rem] font-medium uppercase tracking-wide text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 font-medium">{value}</dd>
    </div>
  );
}

function CommonAllocation({ entryId, date, bookedBranchId }: { entryId: string; date: string; bookedBranchId: string }) {
  const { company } = useCompany();
  const { call, refresh } = useFinanceCall({ anyBranch: true });
  const alloc = useFinance<{ original: string; allocated: string; residual: string; allocations: { id: string; status: string; allocated: string; residual: string }[] }>(
    `journals/${entryId}/allocations`,
  );
  const branches = (company?.branches ?? []).filter((b) => b.id !== bookedBranchId);
  const [method, setMethod] = useState<"amount" | "percent" | "equal">("amount");
  const [lines, setLines] = useState<{ branchId: string; amount: string; percent: string }[]>([
    { branchId: "", amount: "", percent: "" },
  ]);
  const save = useMutation({
    mutationFn: () =>
      call(`journals/${entryId}/allocations`, "POST", {
        method,
        date,
        lines: lines.map((l) => ({ branchId: l.branchId, amount: l.amount, percent: l.percent })),
      }),
    onSuccess: () => {
      toast.success("Allocation saved. The original expense, payment and bank movement stay one record.");
      refresh();
    },
  });
  const reverse = useMutation({
    mutationFn: (id: string) => call(`allocations/${id}/reverse`, "POST", { reason: "Allocation reversed" }),
    onSuccess: () => {
      toast.success("Allocation reversed. The common balance is restored.");
      refresh();
    },
  });
  return (
    <Card className="mb-6">
      <CardHeader title="Company common expense" description="Allocate attribution to branches. Leftover paise stay in the unallocated common balance." />
      <CardBody className="space-y-3 text-sm">
        {alloc.data && (
          <p>
            Original {alloc.data.original} · allocated {alloc.data.allocated} · still common {alloc.data.residual}
          </p>
        )}
        {alloc.data?.allocations
          .filter((a) => a.status === "posted")
          .map((a) => (
            <div key={a.id} className="flex items-center justify-between gap-3">
              <span>
                Allocated {a.allocated}; residual {a.residual}
              </span>
              <Button type="button" variant="outline" size="sm" loading={reverse.isPending} onClick={() => reverse.mutate(a.id)}>
                Reverse
              </Button>
            </div>
          ))}
        {(!alloc.data || alloc.data.allocations.every((a) => a.status !== "posted")) && (
          <div className="space-y-3">
            <Select value={method} onChange={(e) => setMethod(e.target.value as "amount" | "percent" | "equal")}>
              <option value="amount">Amount</option>
              <option value="percent">Percent</option>
              <option value="equal">Equal</option>
            </Select>
            {lines.map((line, i) => (
              <div key={i} className="grid gap-3 md:grid-cols-3">
                <Select
                  value={line.branchId}
                  onChange={(e) => setLines((cur) => cur.map((row, n) => (n === i ? { ...row, branchId: e.target.value } : row)))}
                >
                  <option value="">Choose a branch</option>
                  {branches.map((b) => (
                    <option key={b.id} value={b.id}>
                      {b.name}
                    </option>
                  ))}
                </Select>
                {method === "amount" && (
                  <input
                    className="rounded-md border px-2 py-1"
                    value={line.amount}
                    onChange={(e) => setLines((cur) => cur.map((row, n) => (n === i ? { ...row, amount: e.target.value } : row)))}
                    placeholder="Amount"
                  />
                )}
                {method === "percent" && (
                  <input
                    className="rounded-md border px-2 py-1"
                    value={line.percent}
                    onChange={(e) => setLines((cur) => cur.map((row, n) => (n === i ? { ...row, percent: e.target.value } : row)))}
                    placeholder="Percent"
                  />
                )}
                {lines.length > 1 && (
                  <Button type="button" variant="outline" onClick={() => setLines((cur) => cur.filter((_, n) => n !== i))}>
                    Remove
                  </Button>
                )}
              </div>
            ))}
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                variant="outline"
                disabled={branches.length <= lines.length}
                onClick={() => setLines((cur) => [...cur, { branchId: "", amount: "", percent: "" }])}
              >
                Add branch
              </Button>
              <Button type="button" loading={save.isPending} onClick={() => save.mutate()}>
                Allocate
              </Button>
            </div>
            {save.error && <p className="text-destructive">{errorMessage(save.error)}</p>}
          </div>
        )}
      </CardBody>
    </Card>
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

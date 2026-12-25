"use client";

import Link from "next/link";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { CalendarCheck, Lock, LockOpen } from "lucide-react";
import { toast } from "sonner";
import { errorMessage } from "@/lib/api";
import { rupees, useFinance, useFinanceCall, type ClosingResponse, type FiscalYearRow } from "@/lib/finance";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { ConfirmDialog, FormDialog, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { fieldErrors, FinancePage, formatDate, Loaded } from "./shared";

export function ClosingView() {
  const res = useFinance<ClosingResponse>("closing");
  return (
    <FinancePage
      resource="finance.period"
      title="Year-end closing"
      description="Closing a financial year moves its profit or loss to Reserves and surplus and locks its books, so nothing dated in it can change."
    >
      <Loaded query={res} rows={6}>
        {(d) => <Closing data={d} />}
      </Loaded>
    </FinancePage>
  );
}

function Closing({ data: d }: { data: ClosingResponse }) {
  const { href } = useCompany();
  const { call, refresh } = useFinanceCall();
  const [confirm, setConfirm] = useState(false);
  const [reopening, setReopening] = useState<FiscalYearRow | null>(null);
  const [reason, setReason] = useState("");
  const next = d.next;
  const profit = next ? (next.profit.startsWith("-") ? "loss" : "profit") : "profit";

  const close = useMutation({
    mutationFn: () => call<{ label: string; profit: string }>("closing", "POST", { fiscalYear: next?.fiscalYear }),
    onSuccess: (r) => {
      toast.success(`FY ${r.label} closed. Its books are locked.`);
      setConfirm(false);
      refresh();
    },
    onError: (e) => {
      toast.error(errorMessage(e), { duration: 10000 });
      setConfirm(false);
    },
  });
  const reopen = useMutation({
    mutationFn: (y: FiscalYearRow) => call<{ label: string }>(`closing/${y.closingId}/reopen`, "POST", { reason }),
    onSuccess: (r) => {
      toast.success(`FY ${r.label} reopened. Its closing entries have been reversed.`);
      setReopening(null);
      setReason("");
      refresh();
    },
  });
  const reopenErrors = fieldErrors(reopen.error);

  return (
    <div className="space-y-6">
      <Alert title={d.lockedThrough ? `The books are locked up to ${formatDate(d.lockedThrough)}` : "No year is closed yet"}>
        {d.lockedThrough
          ? "Invoices, bills, stock documents, journal vouchers and payments dated on or before that day cannot be approved or cancelled until the year is reopened."
          : "No year is closed. A date can be entered only in a financial year this company has started."}
      </Alert>

      {next ? (
        <Card>
          <CardHeader title={`Close FY ${next.label}`} description={`${formatDate(next.start)} to ${formatDate(next.end)}`} />
          <CardBody className="space-y-4 text-sm">
            <div className="grid gap-4 md:grid-cols-[minmax(0,1fr)_18rem]">
              <div className="space-y-2">
                <p>
                  One entry per branch, dated {formatDate(next.end)}, takes every income and expense account&apos;s balance for the year to zero and puts the
                  net in Reserves and surplus. The profit and loss for the year still shows the year&apos;s figures.
                </p>
                {d.branches.length > 0 && (
                  <table className="w-full max-w-md text-[0.8125rem]">
                    <tbody>
                      {d.branches.map((b) => (
                        <tr key={b.branch} className="border-t">
                          <td className="py-1.5">{b.branch}</td>
                          <td className={cn("py-1.5 text-right tabular-nums", b.profit.startsWith("-") && "text-destructive")}>{rupees(b.profit)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </div>
              <div className="rounded-lg border bg-muted/30 p-4">
                <p className="text-[0.75rem] uppercase tracking-wide text-muted-foreground">Net {profit} for the year</p>
                <p className={cn("mt-1 text-2xl font-semibold tabular-nums", profit === "loss" && "text-destructive")}>{rupees(next.profit.replace(/^-/, ""))}</p>
                {d.can.statements && (
                  <Link href={href(`reports/finance?view=profit-loss&from=${next.start}&to=${next.end}`)} className="mt-2 inline-block text-[0.8125rem] text-primary hover:underline">
                    See the profit and loss
                  </Link>
                )}
              </div>
            </div>
            {d.drafts.length > 0 && (
              <Alert tone="error" title="Drafts are dated in this year">
                <p>Approve or delete them first; a closed year cannot take new postings.</p>
                <ul className="mt-1 list-disc pl-5">
                  {d.drafts.map((x) => (
                    <li key={x.kind}>
                      <Link href={href(`${x.path}?${x.filter}`)} className="font-medium underline">
                        {x.label}: {x.count}
                      </Link>
                    </li>
                  ))}
                </ul>
              </Alert>
            )}
            {d.can.close ? (
              <Button disabled={d.drafts.length > 0} onClick={() => setConfirm(true)}>
                <Lock />
                Close FY {next.label}
              </Button>
            ) : (
              <p className="text-[0.8125rem] text-muted-foreground">Someone who can approve year-end closing for the whole company can close it.</p>
            )}
          </CardBody>
        </Card>
      ) : (
        <Card>
          <CardBody className="flex items-center gap-3 text-sm text-muted-foreground">
            <CalendarCheck className="size-5 shrink-0" />
            No year can be closed now. A year can be closed once it has ended, after the year before it.
          </CardBody>
        </Card>
      )}

      <Card className="overflow-hidden">
        <CardHeader title="Financial years" />
        <div className="overflow-x-auto">
          <table className="w-full min-w-[40rem] text-sm">
            <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="px-5 py-2.5 font-medium">Year</th>
                <th className="px-2 py-2.5 font-medium">Dates</th>
                <th className="px-2 py-2.5 text-right font-medium">Entries</th>
                <th className="px-2 py-2.5 font-medium">Status</th>
                <th className="px-2 py-2.5 text-right font-medium">Profit moved</th>
                <th className="px-5 py-2.5" />
              </tr>
            </thead>
            <tbody>
              {d.years.map((y) => (
                <tr key={y.fiscalYear} className="border-t">
                  <td className="whitespace-nowrap px-5 py-3 font-medium">FY {y.label}</td>
                  <td className="whitespace-nowrap px-2 py-3 tabular-nums text-muted-foreground">
                    {formatDate(y.start)} – {formatDate(y.end)}
                  </td>
                  <td className="px-2 py-3 text-right tabular-nums">{y.entries}</td>
                  <td className="px-2 py-3">
                    {y.status === "closed" ? (
                      <span>
                        <Badge tone="neutral">
                          <Lock />
                          Closed
                        </Badge>
                        <span className="block text-[0.75rem] text-muted-foreground">
                          {y.closedBy} · {y.closedAt && formatDateTime(y.closedAt)}
                        </span>
                      </span>
                    ) : y.end < d.today ? (
                      <Badge tone="warning">Ended, open</Badge>
                    ) : (
                      <Badge tone="success">Current</Badge>
                    )}
                  </td>
                  <td className="px-2 py-3 text-right tabular-nums">{y.profit ? rupees(y.profit) : "—"}</td>
                  <td className="px-5 py-3 text-right">
                    {y.status === "closed" && y.fiscalYear === d.latestClosed && d.can.reopen && (
                      <Button variant="ghost" size="sm" onClick={() => setReopening(y)}>
                        <LockOpen />
                        Reopen
                      </Button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>

      {d.history.length > 0 && (
        <Card>
          <CardHeader title="History" />
          <CardBody>
            <ul className="space-y-2 text-[0.8125rem]">
              {d.history.map((h) => (
                <li key={h.id}>
                  <span className="font-medium">FY {h.label}</span> closed by {h.closedBy} on {formatDateTime(h.closedAt)}, {rupees(h.profit)} moved
                  {h.reopenedAt && (
                    <span className="text-muted-foreground">
                      {" "}
                      · reopened by {h.reopenedBy} on {formatDateTime(h.reopenedAt)}: {h.reopenReason}
                    </span>
                  )}
                </li>
              ))}
            </ul>
          </CardBody>
        </Card>
      )}

      {next && (
        <ConfirmDialog
          open={confirm}
          onOpenChange={(o) => !o && setConfirm(false)}
          title={`Close FY ${next.label}?`}
          confirmLabel="Close the year"
          loading={close.isPending}
          onConfirm={() => close.mutate()}
        >
          <p>
            The closing entries move {rupees(next.profit)} to Reserves and surplus, and nothing dated on or before {formatDate(next.end)} can be posted or
            cancelled after that.
          </p>
          <p>It can be reopened later by someone allowed to, which reverses the closing entries.</p>
        </ConfirmDialog>
      )}

      <FormDialog
        open={!!reopening}
        onOpenChange={(o) => {
          if (!o) {
            setReopening(null);
            reopen.reset();
          }
        }}
        title={`Reopen FY ${reopening?.label}?`}
        description="Its closing entries are reversed and its dates are open again until it is closed once more."
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setReopening(null)}>
              Keep it closed
            </Button>
            <Button variant="destructive" form="reopen-form" type="submit" loading={reopen.isPending}>
              Reopen
            </Button>
          </>
        }
      >
        <form
          id="reopen-form"
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (reopening) reopen.mutate(reopening);
          }}
        >
          {reopen.error && !reopenErrors.reason && <Alert tone="error">{errorMessage(reopen.error)}</Alert>}
          <Field label="Reason" htmlFor="reopen-reason" error={reopenErrors.reason} hint="For example, a supplier bill of March arrived late. Kept in the audit log.">
            <Textarea
              id="reopen-reason"
              autoFocus
              required
              minLength={3}
              maxLength={200}
              value={reason}
              aria-invalid={!!reopenErrors.reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </Field>
        </form>
      </FormDialog>
      <p className="text-[0.8125rem] text-muted-foreground">
        Closing needs the right for the whole company. A trial balance or balance sheet dated on or after a year&apos;s last day includes its closing entry;
        the profit and loss of any period leaves closing entries out.{" "}
        <Link href={href("finance/journals?source=finance.closing")} className={buttonClass("link", "sm")}>
          See the closing entries
        </Link>
      </p>
    </div>
  );
}

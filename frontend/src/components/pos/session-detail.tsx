"use client";

import Link from "next/link";
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { BookOpen, Lock, ShoppingCart } from "lucide-react";
import { toast } from "sonner";
import { can } from "@/lib/permissions";
import { formatAmount, parseFixed, SALE_STATUS_LABEL, SALE_TONE, usePOS, usePOSCall, type SessionResponse } from "@/lib/pos";
import { cn, formatDateTime } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { EmptyState, FormDialog, Table, TD, TH, THead, TR, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import { fieldErrors, formatDate, formError, Info, Loaded, payments, POSPage, Stat } from "./shared";

export function SessionDetailView({ sessionId }: { sessionId: string }) {
  const q = usePOS<SessionResponse>(`sessions/${sessionId}`);
  return (
    <POSPage resource="pos.session" title={q.data?.session.number ?? "Cash session"} bare>
      <Loaded query={q} rows={8}>
        {(d) => <Detail data={d} />}
      </Loaded>
    </POSPage>
  );
}

function Detail({ data }: { data: SessionResponse }) {
  const { session: s, sales, can: allowed } = data;
  const { href, perms } = useCompany();
  const [closing, setClosing] = useState(false);
  const open = s.status === "open";
  const diff = s.difference === null ? null : Number(s.difference);

  return (
    <>
      <PageHeader
        title={s.number}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <Badge tone={open ? "warning" : "success"}>{open ? "Open" : "Closed"}</Badge>
            <span>
              {s.openedBy} · {s.branch} · {formatDate(s.date)}
            </span>
          </span>
        }
        crumbs={[{ label: "Point of sale" }, { label: "Cash sessions", href: href("pos/sessions") }, { label: s.number }]}
        actions={
          <>
            {allowed.bill && (
              <Link href={href("pos/sales/new")} className={buttonClass(allowed.close ? "outline" : "primary")}>
                <ShoppingCart />
                Bill at the counter
              </Link>
            )}
            {allowed.close && (
              <Button onClick={() => setClosing(true)}>
                <Lock />
                Close session
              </Button>
            )}
          </>
        }
      />

      {!open && diff !== null && diff !== 0 && (
        <Alert tone={diff < 0 ? "error" : "info"} className="mb-6" title={diff < 0 ? `The drawer was ₹${formatAmount(String(-diff))} short` : `The drawer had ₹${formatAmount(s.difference)} extra`}>
          The difference was booked to Cash short and excess when the session closed.{s.closeNotes ? ` Note: ${s.closeNotes}` : ""}
        </Alert>
      )}

      <div className="mb-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <Stat label="Sales" value={`₹${formatAmount(s.total)}`} hint={`${s.sales} bill${s.sales === 1 ? "" : "s"}${s.cancelled ? `, ${s.cancelled} cancelled` : ""}`} />
        <Stat label="Cash sales" value={`₹${formatAmount(s.cash)}`} hint={`UPI ₹${formatAmount(s.upi)} · Card ₹${formatAmount(s.card)}`} />
        <Stat label="Cash expected in drawer" value={`₹${formatAmount(s.expectedCash)}`} hint={`Opening ₹${formatAmount(s.openingCash)} + cash sales${Number(s.refundCash) > 0 ? ` − cash refunds ₹${formatAmount(s.refundCash)}` : ""}`} />
        <Stat
          label={open ? "Counted cash" : "Counted / difference"}
          value={s.countedCash === null ? "—" : `₹${formatAmount(s.countedCash)}`}
          hint={s.difference === null ? "Counted when the session closes." : `Difference ₹${formatAmount(s.difference)}`}
          tone={diff !== null && diff < 0 ? "danger" : undefined}
        />
      </div>

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <CardHeader title="Bills in this session" />
          {sales.length === 0 ? (
            <EmptyState icon={<ShoppingCart />} title="No bills yet">
              {allowed.bill && "Bills made at the counter in this session show here."}
            </EmptyState>
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH>Bill</TH>
                  <TH>Time</TH>
                  <TH>Customer</TH>
                  <TH>Paid by</TH>
                  <TH className="text-right">Total</TH>
                  <TH>Status</TH>
                </tr>
              </THead>
              <tbody>
                {sales.map((x) => (
                  <TR key={x.id}>
                    <TD>
                      <Link href={href(`pos/sales/${x.id}`)} className="font-medium text-primary hover:underline">
                        {x.number}
                      </Link>
                    </TD>
                    <TD className="whitespace-nowrap">{formatDateTime(x.createdAt)}</TD>
                    <TD>{x.customerName || <span className="text-muted-foreground">Walk-in</span>}</TD>
                    <TD className="text-[0.8125rem]">{payments(x, formatAmount)}</TD>
                    <TD className={cn("text-right tabular-nums", x.status === "cancelled" && "text-muted-foreground line-through")}>{formatAmount(x.total)}</TD>
                    <TD>
                      <Badge tone={SALE_TONE[x.status]}>{SALE_STATUS_LABEL[x.status]}</Badge>
                    </TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          )}
        </Card>
        <Card className="h-fit">
          <CardHeader title="Session" />
          <CardBody className="space-y-4 text-sm">
            <dl className="grid gap-3">
              <Info label="Opened" value={`${s.openedBy} · ${formatDateTime(s.openedAt)}`} />
              <Info label="Opening cash" value={`₹${formatAmount(s.openingCash)}`} />
              {s.closedAt && <Info label="Closed" value={`${s.closedBy ?? ""} · ${formatDateTime(s.closedAt)}`} />}
              {s.closeNotes && <Info label="Notes" value={s.closeNotes} />}
            </dl>
            {s.entryId && can(perms, "finance.journal", "VIEW", null) && (
              <Link href={href(`finance/journals/${s.entryId}`)} className={buttonClass("outline", "sm")}>
                <BookOpen />
                Cash difference entry
              </Link>
            )}
            {s.returns > 0 && (
              <p className="text-[0.8125rem] text-muted-foreground">
                {s.returns} counter return{s.returns === 1 ? "" : "s"} paid back ₹{formatAmount(s.refunds)} from this session, ₹{formatAmount(s.refundCash)} of it in cash.{" "}
                <Link href={href(`pos/returns?session=${s.id}`)} className="text-primary hover:underline">
                  See them
                </Link>
              </p>
            )}
            {open && !allowed.close && <p className="text-[0.8125rem] text-muted-foreground">The cashier closes their own session; a store manager can close any.</p>}
          </CardBody>
        </Card>
      </div>
      {closing && <CloseDialog data={data} onClose={() => setClosing(false)} />}
    </>
  );
}

function CloseDialog({ data, onClose }: { data: SessionResponse; onClose: () => void }) {
  const s = data.session;
  const { call, refresh } = usePOSCall();
  const [counted, setCounted] = useState("");
  const [notes, setNotes] = useState("");
  const close = useMutation({
    mutationFn: () => call<{ difference: string }>(`sessions/${s.id}/close`, "POST", { version: s.version, countedCash: counted, notes }),
    onSuccess: ({ difference }) => {
      toast.success(Number(difference) === 0 ? `Session ${s.number} closed. The drawer matched.` : `Session ${s.number} closed with a difference of ₹${formatAmount(difference)}.`);
      refresh();
      onClose();
    },
  });
  const errors = fieldErrors(close.error);
  const general = formError(close.error, ["countedCash", "notes"]);
  const c = parseFixed(counted, 2), e = parseFixed(s.expectedCash, 2) ?? BigInt(0);
  const diff = c === null ? null : c - e;

  return (
    <FormDialog
      open
      onOpenChange={(v) => !v && onClose()}
      className="max-w-md"
      title={`Close ${s.number}?`}
      description="Count the cash in the drawer and enter it. After closing, no more bills can be made or cancelled in this session."
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Keep open
          </Button>
          <Button form="pos-close" type="submit" loading={close.isPending}>
            Close session
          </Button>
        </>
      }
    >
      <form
        id="pos-close"
        className="space-y-4"
        onSubmit={(ev) => {
          ev.preventDefault();
          close.mutate();
        }}
      >
        {general && <Alert tone="error">{general}</Alert>}
        <dl className="grid grid-cols-2 gap-3 rounded-md bg-muted/50 p-3 text-sm">
          <Info label="Opening cash" value={`₹${formatAmount(s.openingCash)}`} />
          <Info label="Cash sales" value={`₹${formatAmount(s.cash)}`} />
          {Number(s.refundCash) > 0 && <Info label="Cash refunds" value={`₹${formatAmount(s.refundCash)}`} />}
          <Info label="Expected in drawer" value={`₹${formatAmount(s.expectedCash)}`} />
          <Info label="UPI and card" value={`₹${formatAmount(String(Number(s.upi) + Number(s.card)))}`} />
        </dl>
        <Field label="Cash counted" htmlFor="pos-close-cash" error={errors.countedCash}>
          <Input id="pos-close-cash" inputMode="decimal" required autoFocus className="text-right tabular-nums" value={counted} onChange={(ev) => setCounted(ev.target.value)} />
        </Field>
        {diff !== null && (
          <p className={cn("text-sm", diff < BigInt(0) ? "text-destructive" : diff > BigInt(0) ? "text-success" : "text-muted-foreground")}>
            {diff === BigInt(0)
              ? "The drawer matches."
              : diff < BigInt(0)
                ? `Short by ₹${formatAmount(-diff)}. It is booked as a loss to Cash short and excess.`
                : `Over by ₹${formatAmount(diff)}. It is booked as a gain to Cash short and excess.`}
          </p>
        )}
        <Field label="Notes" htmlFor="pos-close-notes" error={errors.notes} hint={diff !== null && diff !== BigInt(0) ? "Say what you know about the difference." : undefined}>
          <Textarea id="pos-close-notes" rows={2} maxLength={500} value={notes} onChange={(ev) => setNotes(ev.target.value)} />
        </Field>
      </form>
    </FormDialog>
  );
}

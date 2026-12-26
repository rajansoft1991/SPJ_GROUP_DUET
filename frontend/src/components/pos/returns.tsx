"use client";

import { QtyCell, QtyHead } from "@/components/documents/list-columns";
import Link from "next/link";
import { useState, useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { useMutation } from "@tanstack/react-query";
import { Ban, BookOpen, Printer, Search, Undo2 } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { canOverrideNegative, isShortStock } from "@/lib/negative-stock";
import { can } from "@/lib/permissions";
import { taxLabel, taxRateHeading, usesGST } from "@/lib/documents";
import {
  formatAmount,
  formatFixed,
  RETURN_STATUS_LABEL,
  stateName,
  sumMoney,
  trimZeros,
  usePOS,
  usePOSCall,
  type ReturnResponse,
  type ReturnsResponse,
  type ReturnStatus,
} from "@/lib/pos";
import { cn, formatDateTime } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import {
  EmptyState,
  FormDialog,
  Table,
  TD,
  TH,
  THead,
  TR,
  Textarea,
} from "@/components/ui/controls";
import {
  Alert,
  Badge,
  Card,
  CardBody,
  CardHeader,
} from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { PeriodFilter, usePeriod } from "@/components/ui/period-filter";
import { buttonClass } from "@/components/ui/button";
import { useCompany } from "@/components/shell/context";
import { PageHeader } from "@/components/shell/page-header";
import {
  BranchFilter,
  fieldErrors,
  formatDate,
  Info,
  Loaded,
  Pager,
  payments,
  POSPage,
  Segmented,
  useDebounced,
} from "./shared";

const TONE: Record<ReturnStatus, "warning" | "outline"> = {
  posted: "warning",
  cancelled: "outline",
};

/** Counter returns: goods of counter sales taken back, with the money paid back. */
export function ReturnsView({
  saleId,
  sessionId,
}: {
  saleId?: string;
  sessionId?: string;
}) {
  const { href, company } = useCompany();
  const [status, setStatus] = useState<"" | ReturnStatus>("");
  const [branch, setBranch] = useState("");
  const [search, setSearch] = useState("");
  // Returns of one sale or session are shown whatever their date; the full list starts at the
  // current quarter (COMMON-05).
  const [periodParams, setPeriodParams] = useState<Record<string, string>>(
    saleId || sessionId ? { period: "all" } : {},
  );
  const [page, setPage] = useState(1);
  const period = usePeriod(
    (k) => periodParams[k] ?? "",
    company.fiscalYearStart,
  );
  const { from, to } = period;
  const setParams = (next: Record<string, string>) => (
    setPeriodParams((p) => ({ ...p, ...next })),
    setPage(1)
  );
  const q = useDebounced(search.trim(), 250);
  const params = new URLSearchParams({
    status,
    branch,
    q,
    from,
    to,
    page: String(page),
    sale: saleId ?? "",
    session: sessionId ?? "",
  });
  const list = usePOS<ReturnsResponse>(`returns?${params}`, {
    keepPrevious: true,
  });
  const counts = list.data?.counts ?? {};
  const reset = () => setPage(1);

  return (
    <POSPage
      resource="pos.sale"
      title="Counter returns"
      description="Goods brought back to the counter. Each return brings the goods back into stock, reverses the GST and the posting for what came back, and pays the money back from a cash session. In GST it is a credit note."
    >
      <Card className="overflow-hidden">
        <div className="flex flex-wrap items-center gap-2 border-b p-4">
          <div className="relative min-w-56 flex-1">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              aria-label="Search"
              className="h-9 pl-8"
              placeholder="Search by return or bill number, customer or mobile"
              value={search}
              onChange={(e) => (setSearch(e.target.value), reset())}
            />
          </div>
          <PeriodFilter
            period={period}
            fyStart={company.fiscalYearStart}
            setParams={setParams}
          />
          <BranchFilter
            branches={list.data?.branches}
            value={branch}
            onChange={(v) => (setBranch(v), reset())}
          />
          <Segmented
            label="Status"
            value={status}
            onChange={(v) => (setStatus(v), reset())}
            options={[
              {
                value: "",
                label: `All ${(counts.posted ?? 0) + (counts.cancelled ?? 0)}`,
              },
              { value: "posted", label: `Paid back ${counts.posted ?? 0}` },
              {
                value: "cancelled",
                label: `Cancelled ${counts.cancelled ?? 0}`,
              },
            ]}
          />
        </div>
        <Loaded query={list} rows={6}>
          {(data) =>
            data.returns.length === 0 ? (
              <EmptyState icon={<Undo2 />} title="No counter returns here">
                To take goods back, open the bill they were sold on and choose
                Take goods back.
              </EmptyState>
            ) : (
              <div
                className={cn(
                  list.isPlaceholderData && "opacity-60 transition-opacity",
                )}
              >
                <Table>
                  <THead>
                    <tr>
                      <TH>Return</TH>
                      <TH>Time</TH>
                      <TH>Bill</TH>
                      <TH>Customer</TH>
                      <TH>Paid back by</TH>
                      <TH className="text-right">Refund</TH>
                      <TH>Status</TH>
                      <QtyHead />
                    </tr>
                  </THead>
                  <tbody>
                    {data.returns.map((x) => (
                      <TR key={x.id}>
                        <TD>
                          <Link
                            href={href(`pos/returns/${x.id}`)}
                            className="font-medium text-primary hover:underline"
                          >
                            {x.number}
                          </Link>
                          <div className="text-[0.75rem] text-muted-foreground">
                            {x.items} item{x.items === 1 ? "" : "s"} ·{" "}
                            {x.branch}
                          </div>
                        </TD>
                        <TD className="whitespace-nowrap">
                          {formatDateTime(x.createdAt)}
                        </TD>
                        <TD>
                          <Link
                            href={href(`pos/sales/${x.saleId}`)}
                            className="text-primary hover:underline"
                          >
                            {x.saleNo}
                          </Link>
                        </TD>
                        <TD>
                          {x.customerName || (
                            <span className="text-muted-foreground">
                              Walk-in
                            </span>
                          )}
                        </TD>
                        <TD className="text-[0.8125rem]">
                          {payments(x, formatAmount)}
                        </TD>
                        <TD
                          className={cn(
                            "text-right tabular-nums",
                            x.status === "cancelled" &&
                              "text-muted-foreground line-through",
                          )}
                        >
                          {formatAmount(x.total)}
                        </TD>
                        <TD>
                          <Badge tone={TONE[x.status]}>
                            {RETURN_STATUS_LABEL[x.status]}
                          </Badge>
                        </TD>
                        <QtyCell quantity={x.quantity} />
                      </TR>
                    ))}
                  </tbody>
                  <tfoot>
                    <tr className="border-t bg-muted/30">
                      <td
                        colSpan={5}
                        className="px-4 py-2 text-right text-sm text-muted-foreground"
                      >
                        Paid back on the returns matching the filters
                      </td>
                      <td className="px-4 py-2 text-right text-sm font-semibold tabular-nums">
                        ₹{formatAmount(data.amount)}
                      </td>
                      <td />
                    </tr>
                  </tfoot>
                </Table>
                <Pager
                  page={data.page}
                  pageSize={data.pageSize}
                  total={data.total}
                  onPage={setPage}
                />
              </div>
            )
          }
        </Loaded>
      </Card>
    </POSPage>
  );
}

const subscribe = () => () => {};

export function ReturnDetailView({ returnId }: { returnId: string }) {
  const q = usePOS<ReturnResponse>(`returns/${returnId}`);
  return (
    <POSPage
      resource="pos.sale"
      title={q.data?.return.number ?? "Counter return"}
      bare
    >
      <Loaded query={q} rows={8}>
        {(d) => <ReturnDetail data={d} />}
      </Loaded>
    </POSPage>
  );
}

function ReturnDetail({ data }: { data: ReturnResponse }) {
  const { return: r, lines, can: allowed } = data;
  const { href, perms } = useCompany();
  const { call, refresh } = usePOSCall();
  const [cancelling, setCancelling] = useState(false);
  const [reason, setReason] = useState("");
  const [override, setOverride] = useState(false);
  const mayOverride = canOverrideNegative(perms, r.branchId);
  const inBrowser = useSyncExternalStore(
    subscribe,
    () => true,
    () => false,
  );
  const inter = Number(r.igst) !== 0;
  const cancel = useMutation({
    mutationFn: () =>
      call<void>(`returns/${r.id}/cancel`, "POST", {
        reason,
        overrideNegativeStock: override,
      }),
    onSuccess: () => {
      toast.success(`Return ${r.number} cancelled.`);
      setCancelling(false);
      setOverride(false);
      refresh();
    },
    onError: (e) => {
      if (isShortStock(e) && mayOverride && !override) setOverride(true);
    },
  });
  const cancelErrors = fieldErrors(cancel.error);

  return (
    <>
      <PageHeader
        title={r.number}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <Badge tone={TONE[r.status]}>{RETURN_STATUS_LABEL[r.status]}</Badge>
            <span>
              {r.branch} · {formatDateTime(r.createdAt)} · {r.createdBy}
            </span>
          </span>
        }
        crumbs={[
          { label: "Point of sale" },
          { label: "Counter returns", href: href("pos/returns") },
          { label: r.number },
        ]}
        actions={
          <>
            {allowed.cancel && (
              <Button variant="outline" onClick={() => setCancelling(true)}>
                <Ban />
                Cancel return
              </Button>
            )}
            {allowed.print && (
              <Button onClick={() => window.print()}>
                <Printer />
                Print credit note
              </Button>
            )}
          </>
        }
      />
      {r.status === "cancelled" && (
        <Alert
          tone="error"
          title={`Cancelled ${r.cancelledAt ? formatDateTime(r.cancelledAt) : ""}${r.cancelledBy ? ` by ${r.cancelledBy}` : ""}`}
          className="mb-6"
        >
          {r.cancelReason} The goods went out of stock again and the accounting
          entry was reversed.
        </Alert>
      )}
      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Card className="overflow-hidden">
          <dl className="grid gap-x-6 gap-y-3 border-b p-5 text-sm sm:grid-cols-2 lg:grid-cols-4">
            <Info
              label="Against bill"
              value={
                <Link
                  href={href(`pos/sales/${r.saleId}`)}
                  className="text-primary hover:underline"
                >
                  {r.saleNo}
                </Link>
              }
            />
            <Info label="Bill date" value={formatDate(r.saleDate)} />
            <Info label="Customer" value={r.customerName || "Walk-in"} />
            <Info label="Buyer's GSTIN" value={r.customerGstin || "—"} />
            <Info
              label="Session"
              value={
                <Link
                  href={href(`pos/sessions/${r.sessionId}`)}
                  className="text-primary hover:underline"
                >
                  {r.sessionNo}
                </Link>
              }
            />
            <Info
              label="Place of supply"
              value={stateName(r.placeOfSupply) || r.placeOfSupply}
            />
            <div className="sm:col-span-2">
              <Info label="Reason" value={r.reason} />
            </div>
          </dl>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[40rem] text-sm">
              <thead className="bg-muted/60 text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-4 py-2.5 font-medium">Item</th>
                  <th className="px-2 py-2.5 text-right font-medium">Qty</th>
                  <th className="px-2 py-2.5 text-right font-medium">Price</th>
                  <th className="px-2 py-2.5 text-right font-medium">
                    Taxable
                  </th>
                  <th className="px-2 py-2.5 text-right font-medium">
                    {taxRateHeading(r.date)}
                  </th>
                  <th className="px-4 py-2.5 text-right font-medium">Amount</th>
                </tr>
              </thead>
              <tbody>
                {lines.map((l) => (
                  <tr key={l.lineNo} className="border-t align-top">
                    <td className="px-4 py-3">
                      {l.name}
                      <div className="text-[0.75rem] text-muted-foreground">
                        <code>{l.code}</code> · HSN {l.hsn || "—"}
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums">
                      {l.qty}{" "}
                      <span className="text-muted-foreground">{l.unit}</span>
                    </td>
                    <td className="px-2 py-3 text-right tabular-nums">
                      {formatAmount(l.price)}
                      {l.discountPct !== "0" && (
                        <div className="text-[0.75rem] text-muted-foreground">
                          less {l.discountPct}%
                        </div>
                      )}
                    </td>
                    <td className="px-2 py-3 text-right tabular-nums">
                      {formatAmount(l.taxable)}
                    </td>
                    <td className="whitespace-nowrap px-2 py-3 text-right tabular-nums">
                      {formatAmount(
                        formatFixed(sumMoney([l.cgst, l.sgst, l.igst]), 2),
                      )}
                      <div className="text-[0.75rem] text-muted-foreground">
                        {trimZeros(l.gstRate)}%
                      </div>
                    </td>
                    <td className="px-4 py-3 text-right tabular-nums">
                      {formatAmount(l.total)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
        <Card className="h-fit">
          <CardHeader title="Refund" />
          <CardBody>
            <dl className="space-y-1.5 text-sm text-muted-foreground">
              <Row label="Taxable value" value={r.subtotal} />
              {inter ? (
                <Row label={taxLabel(r.date, false)} value={r.igst} />
              ) : usesGST(r.date) ? (
                <>
                  <Row label="CGST" value={r.cgst} />
                  <Row label="SGST" value={r.sgst} />
                </>
              ) : (
                <Row label="VAT" value={r.cgst} />
              )}
              {Number(r.roundOff) !== 0 && (
                <Row label="Round off" value={r.roundOff} />
              )}
              <div className="flex justify-between border-t pt-2 text-base font-semibold text-foreground">
                <dt>Paid back</dt>
                <dd className="tabular-nums">₹{formatAmount(r.total)}</dd>
              </div>
              <p className="pt-2 text-[0.8125rem]">
                By {payments(r, formatAmount)}
              </p>
              {r.paymentRef && (
                <p className="text-[0.8125rem]">Reference {r.paymentRef}</p>
              )}
            </dl>
            {data.entryId && can(perms, "finance.journal", "VIEW", null) && (
              <Link
                href={href(`finance/journals/${data.entryId}`)}
                className={buttonClass("outline", "sm", "mt-4")}
              >
                <BookOpen />
                Journal entry
              </Link>
            )}
          </CardBody>
        </Card>
      </div>
      {inBrowser &&
        createPortal(
          <div data-print-root>
            <style>
              {"@media print { @page { size: 80mm auto; margin: 2mm; } }"}
            </style>
            <CreditNotePaper d={data} />
          </div>,
          document.body,
        )}
      <FormDialog
        open={cancelling}
        onOpenChange={(v) => {
          if (!v) {
            setCancelling(false);
            setOverride(false);
            cancel.reset();
          }
        }}
        title={
          override ? `Cancel ${r.number} below zero?` : `Cancel ${r.number}?`
        }
        description="The goods go out of stock again and the accounting entry is reversed. Take the money back from the customer first. The return number stays used."
        className="max-w-md"
        footer={
          <>
            <Button variant="ghost" onClick={() => setCancelling(false)}>
              Keep it
            </Button>
            <Button
              variant="destructive"
              form="pos-return-cancel"
              type="submit"
              loading={cancel.isPending}
            >
              {override ? "Override and cancel" : "Cancel return"}
            </Button>
          </>
        }
      >
        <form
          id="pos-return-cancel"
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            cancel.mutate();
          }}
        >
          {override && (
            <Alert tone="error">
              {cancel.error instanceof ApiError
                ? cancel.error.message
                : "There is not enough stock."}{" "}
              You can cancel anyway. The override is recorded.
            </Alert>
          )}
          {cancel.error && !cancelErrors.reason && !override && (
            <Alert tone="error">{errorMessage(cancel.error)}</Alert>
          )}
          <Field
            label="Reason"
            htmlFor="pos-return-cancel-reason"
            error={cancelErrors.reason}
            hint="Kept in the audit log."
          >
            <Textarea
              id="pos-return-cancel-reason"
              autoFocus
              required
              minLength={3}
              maxLength={200}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </Field>
        </form>
      </FormDialog>
    </>
  );
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex justify-between">
      <dt>{label}</dt>
      <dd className="tabular-nums">{formatAmount(value)}</dd>
    </div>
  );
}

/** The credit note on an 80 mm receipt, as it prints. */
function CreditNotePaper({ d }: { d: ReturnResponse }) {
  const r = d.return;
  const inter = Number(r.igst) !== 0;
  const dash = "my-1.5 border-t border-dashed border-neutral-500";
  return (
    <article className="w-[72mm] bg-white p-[3mm] font-mono text-[8pt] leading-tight text-neutral-900">
      <header className="text-center">
        <h1 className="text-[10.5pt] font-bold">{d.company.name}</h1>
        <p>{r.branch}</p>
        {d.company.address && <p>{d.company.address}</p>}
        {d.company.gstin && <p>GSTIN {d.company.gstin}</p>}
        <p className="mt-1 font-bold">
          {r.status === "cancelled" ? "CANCELLED" : "CREDIT NOTE"}
        </p>
      </header>
      <div className={dash} />
      <p>No. {r.number}</p>
      <p>{formatDateTime(r.createdAt)}</p>
      <p>
        Against bill {r.saleNo} of {formatDate(r.saleDate)}
      </p>
      {r.customerName && <p>{r.customerName}</p>}
      {r.customerGstin && <p>GSTIN {r.customerGstin}</p>}
      <div className={dash} />
      <table className="w-full">
        <tbody>
          {d.lines.map((l) => (
            <tr key={l.lineNo} className="align-top">
              <td className="pr-1">{l.name}</td>
              <td className="whitespace-nowrap text-right">
                {trimZeros(l.qty)}
              </td>
              <td className="whitespace-nowrap pl-1 text-right">
                {formatAmount(l.total)}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className={dash} />
      <div className="flex justify-between">
        <span>Taxable</span>
        <span>{formatAmount(r.subtotal)}</span>
      </div>
      {inter ? (
        <div className="flex justify-between">
          <span>{taxLabel(r.date, false)}</span>
          <span>{formatAmount(r.igst)}</span>
        </div>
      ) : usesGST(r.date) ? (
        <>
          <div className="flex justify-between">
            <span>CGST</span>
            <span>{formatAmount(r.cgst)}</span>
          </div>
          <div className="flex justify-between">
            <span>SGST</span>
            <span>{formatAmount(r.sgst)}</span>
          </div>
        </>
      ) : (
        <div className="flex justify-between">
          <span>VAT</span>
          <span>{formatAmount(r.cgst)}</span>
        </div>
      )}
      <div className="flex justify-between text-[10pt] font-bold">
        <span>REFUND</span>
        <span>₹{formatAmount(r.total)}</span>
      </div>
      <p>By {payments(r, formatAmount)}</p>
      <p className="mt-1">Reason: {r.reason}</p>
      <p>Place of supply: {stateName(r.placeOfSupply) || r.placeOfSupply}</p>
    </article>
  );
}

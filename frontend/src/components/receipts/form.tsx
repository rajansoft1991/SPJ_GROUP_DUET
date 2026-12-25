"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useMemo, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { FileSearch, RotateCw } from "lucide-react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/lib/api";
import { can } from "@/lib/permissions";
import {
  computeLine,
  formatAmount,
  formatFixed,
  parseFixed,
  RECEIPT_RESOURCE,
  receiptHref,
  trimZeros,
  useReceipts,
  useReceiptsCall,
  type OrderOption,
  type OrderSource,
  type Receipt,
} from "@/lib/receipts";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { useTrackedChanges } from "@/lib/unsaved";
import { useBranchGuard, useKeepOpen } from "@/lib/form-context";
import { formYearDates } from "@/lib/fiscal-year";
import { PageHeader } from "@/components/shell/page-header";
import { KeepOpen } from "@/components/documents/shared";
import { RequestIdentityAlert } from "@/components/documents/request-identity-alert";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { addressText, fieldErrors, formatDate, formError, Loaded, Lookup, ReceiptPage } from "./shared";

/** New goods receipt, or a draft to edit. A new one starts from ?order= or a pick of the purchase order. */
export function ReceiptFormView({ receiptId }: { receiptId?: string }) {
  const { perms, href } = useCompany();
  // The receipt keeps its order's branch, so nothing here follows the working branch: changing it
  // in the top bar never reloads, unmounts or replaces an open entry (docs/OPERATIONAL_VIEWS.md).
  const receipt = useReceipts<Receipt>(receiptId ?? "", { enabled: !!receiptId, anyBranch: true });
  const canStart = useKeepOpen(receiptId ? true : can(perms, RECEIPT_RESOURCE, "CREATE"));
  const title = receiptId ? "Edit draft goods receipt" : "New goods receipt";

  return (
    <ReceiptPage title={title} bare entry>
      <PageHeader
        title={title}
        crumbs={[
          { label: "Purchase" },
          { label: "Goods receipts", href: href(receiptHref()) },
          ...(receiptId ? [{ label: "Draft", href: href(receiptHref(receiptId)) }, { label: "Edit" }] : [{ label: "New" }]),
        ]}
      />
      {!canStart ? (
        <Alert tone="error" title="You cannot create goods receipts here">
          Your roles do not include creating goods receipts at any branch of this company.
        </Alert>
      ) : receiptId ? (
        <Loaded query={receipt} rows={8}>
          {(g) => (
            <KeepOpen
              open={g.can.edit}
              closed={
                <Alert tone="error" title="This goods receipt cannot be edited">
                  {g.status === "draft" ? `Your roles do not include editing goods receipts at ${g.branch.name}.` : "Only drafts can be edited."}{" "}
                  <Link href={href(receiptHref(g.id))} className="text-primary hover:underline">
                    Open it
                  </Link>
                </Alert>
              }
            >
              <SourceLoader orderId={g.order.id} receipt={g} onReload={() => receipt.refetch()} />
            </KeepOpen>
          )}
        </Loaded>
      ) : (
        <NewReceipt />
      )}
    </ReceiptPage>
  );
}

function NewReceipt() {
  const params = useSearchParams();
  const [orderId, setOrderId] = useState(params.get("order") ?? "");
  if (orderId) return <SourceLoader key={orderId} orderId={orderId} onChangeOrder={() => setOrderId("")} />;
  return (
    <Card className="max-w-2xl">
      <CardHeader
        title="Which purchase order?"
        description="Goods are always received against one approved purchase order. The supplier, items and rates come from there."
      />
      <CardBody>
        <Field label="Purchase order" htmlFor="grn-order">
          <Lookup<OrderOption>
            module="purchase"
            id="grn-order"
            autoFocus
            placeholder="Search by order number or supplier name…"
            path={(q) => `receipts/orders?q=${encodeURIComponent(q)}`}
            onPick={(o) => setOrderId(o.id)}
            render={(o) => (
              <>
                <div className="font-medium">
                  {o.number} · {o.supplier}
                </div>
                <div className="text-[0.75rem] text-muted-foreground">
                  {formatDate(o.date)} · {o.branch} · ₹{formatAmount(o.total)}
                </div>
              </>
            )}
            empty={
              <span className="flex items-center gap-2">
                <FileSearch className="size-4" />
                No approved purchase order with goods still to come matches.
              </span>
            }
          />
        </Field>
      </CardBody>
    </Card>
  );
}

function SourceLoader({ orderId, receipt, onReload, onChangeOrder }: { orderId: string; receipt?: Receipt; onReload?: () => void; onChangeOrder?: () => void }) {
  const source = useReceipts<OrderSource>(`orders/${orderId}${receipt ? `?receipt=${receipt.id}` : ""}`, { anyBranch: true });
  return (
    <>
      {source.isError && onChangeOrder && (
        <Button variant="outline" size="sm" className="mb-3" onClick={onChangeOrder}>
          Choose another order
        </Button>
      )}
      <Loaded query={source} rows={8}>
        {(s) => <ReceiptForm key={receipt?.version ?? orderId} source={s} receipt={receipt} onReload={onReload} onChangeOrder={onChangeOrder} />}
      </Loaded>
    </>
  );
}

const FORM_FIELDS = ["orderId", "receiptDate", "challanNo", "challanDate", "vehicleNo", "notes", "lines"];
const ZERO = BigInt(0);

function ReceiptForm({
  source,
  receipt,
  onReload,
  onChangeOrder,
}: {
  source: OrderSource;
  receipt?: Receipt;
  onReload?: () => void;
  onChangeOrder?: () => void;
}) {
  const { perms, href, company, companyId } = useCompany();
  const router = useRouter();
  const { call, refresh } = useReceiptsCall({ anyBranch: true });
  // The receipt's branch is its order's (a draft keeps its own): rights are checked there.
  const branchId = receipt?.branch.id ?? source.branchId ?? "";
  const branchGuard = useBranchGuard(RECEIPT_RESOURCE, branchId, !!receipt, [{ id: branchId, name: receipt?.branch.name ?? source.branch }]);
  const yearDates = formYearDates(companyId, source.today, company.fiscalYearStart);
  const [receiptDate, setReceiptDate] = useState(receipt?.receiptDate ?? yearDates.max);
  const [challanNo, setChallanNo] = useState(receipt?.challanNo ?? "");
  const [challanDate, setChallanDate] = useState(receipt?.challanDate ?? "");
  const [vehicleNo, setVehicleNo] = useState(receipt?.vehicleNo ?? "");
  const [notes, setNotes] = useState(receipt?.notes ?? "");
  // Received quantity per order line; empty means the line did not come in this time.
  const [qty, setQty] = useState<Record<number, string>>(() =>
    Object.fromEntries(
      source.lines.map((l) => {
        const mine = receipt?.lines.find((x) => x.orderLineNo === l.lineNo);
        return [l.lineNo, mine ? trimZeros(mine.quantity) : ""];
      }),
    ),
  );
  const identity = useRequestIdentity();

  const values = useMemo(
    () =>
      new Map(
        source.lines.map((l) => {
          const q = parseFixed(qty[l.lineNo] ?? "", 3);
          const rate = parseFixed(l.rate, 2);
          return [l.lineNo, q !== null && rate !== null && q > ZERO ? computeLine(q, rate, ZERO, ZERO, true).taxable : null];
        }),
      ),
    [qty, source.lines],
  );
  const picked = source.lines.filter((l) => (qty[l.lineNo] ?? "").trim() !== "");
  const total = picked.reduce((t, l) => t + (values.get(l.lineNo) ?? ZERO), ZERO);
  const canApprove = !!branchId && can(perms, RECEIPT_RESOURCE, "APPROVE", branchId);
  const allLeft = () => setQty(Object.fromEntries(source.lines.map((l) => [l.lineNo, parseFixed(l.left, 3) === ZERO ? "" : trimZeros(l.left)])));

  // What would be saved: sent on save, and compared to find unsaved work.
  const body = {
    orderId: source.id,
    receiptDate,
    challanNo,
    challanDate,
    vehicleNo,
    notes,
    version: receipt?.version ?? 0,
    lines: picked.map((l) => ({ orderLineNo: l.lineNo, quantity: qty[l.lineNo].trim() })),
  };

  const save = useMutation({
    mutationFn: async (approve: boolean) => {
      assertRequestIdentity(!receipt, identity.key);
      const { id } = receipt
        ? await call<{ id: string }>(receipt.id, "PUT", body)
        : await call<{ id: string }>("", "POST", body, { "Idempotency-Key": identity.key });
      if (!approve) return { id, number: null, approveError: null };
      try {
        const { number } = await call<{ number: string }>(`${id}/approve`, "POST");
        return { id, number, approveError: null };
      } catch (e) {
        return { id, number: null, approveError: e };
      }
    },
    onSuccess: ({ id, number, approveError }) => {
      refresh();
      if (approveError) toast.error(`Saved as a draft, but not approved: ${errorMessage(approveError)}`);
      else toast.success(number ? `Goods receipt ${number} approved.` : "Draft saved.");
      router.push(href(receiptHref(id)));
    },
  });

  const errors = fieldErrors(save.error);
  const general = formError(save.error, [...FORM_FIELDS, ...Object.keys(errors).filter((e) => e.startsWith("lines."))]);
  const stale = save.error instanceof ApiError && save.error.code === "stale";
  // Line errors come back by position among the lines sent.
  const lineError = (lineNo: number, f: string) => {
    const i = picked.findIndex((l) => l.lineNo === lineNo);
    return i < 0 ? undefined : errors[`lines.${i}.${f}`];
  };
  const s = source.supplier;

  // Unsaved work is kept when the working context changes, and asked about before leaving.
  const guard = useTrackedChanges(body, save.isSuccess);
  // Nothing is sent where the user may no longer make or edit this receipt.
  const submit = (approve: boolean) => {
    if (!receipt && !identity.ready) return;
    if (!branchGuard.blocked && !save.isPending) save.mutate(approve);
  };

  return (
    <form
      {...guard.formProps}
      className="space-y-6 pb-4"
      onSubmit={(e) => {
        e.preventDefault();
        submit(false);
      }}
      onKeyDown={(e) => {
        if (e.key === "Enter" && (e.target as HTMLElement).tagName === "INPUT") e.preventDefault();
      }}
    >
      {!receipt && <RequestIdentityAlert error={identity.error} onRetry={identity.retry} />}
      {stale ? (
        <Alert tone="error" title="Someone else saved this goods receipt after you opened it">
          <p>Reload it to see their changes; what you typed here will be lost.</p>
          <Button type="button" variant="outline" size="sm" className="mt-2" onClick={onReload}>
            <RotateCw />
            Reload
          </Button>
        </Alert>
      ) : (
        general && <Alert tone="error">{general}</Alert>
      )}
      {branchGuard.revokedText && (
        <Alert tone="error" title="This entry cannot be saved here now">
          {branchGuard.revokedText}
        </Alert>
      )}
      {errors.orderId && <Alert tone="error">{errors.orderId}</Alert>}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)]">
        <Card>
          <CardHeader
            title={`Against order ${source.number}`}
            action={
              onChangeOrder && (
                <Button type="button" variant="ghost" size="sm" onClick={onChangeOrder}>
                  Change
                </Button>
              )
            }
          />
          <CardBody className="space-y-1 text-sm">
            <div className="font-medium">{s.name}</div>
            {addressText(s.address) && <div className="text-[0.8125rem] text-muted-foreground">{addressText(s.address)}</div>}
            <div className="flex flex-wrap items-center gap-2 pt-1 text-[0.8125rem]">
              {s.gstin ? <code>{s.gstin}</code> : <Badge tone="neutral">Unregistered</Badge>}
              <span className="text-muted-foreground">
                Ordered {formatDate(source.date)} · {source.branch}
              </span>
            </div>
            <p className="pt-2 text-[0.8125rem] text-muted-foreground">
              Goods go into stock at {source.branch} at the order rate when the receipt is approved. The bill is made from the receipt later.
            </p>
          </CardBody>
        </Card>

        <Card>
          <CardHeader title="Goods receipt" description={receipt?.number ?? "The number is given when the receipt is approved."} />
          <CardBody className="grid gap-4 sm:grid-cols-2">
            <Field label="Date received" htmlFor="grn-date" error={errors.receiptDate}>
              <Input
                id="grn-date"
                type="date"
                required
                min={source.date > yearDates.min ? source.date : yearDates.min}
                max={yearDates.max}
                value={receiptDate}
                aria-invalid={!!errors.receiptDate}
                onChange={(e) => setReceiptDate(e.target.value)}
              />
            </Field>
            <Field label="Vehicle number" htmlFor="grn-vehicle" error={errors.vehicleNo} hint="Optional">
              <Input
                id="grn-vehicle"
                maxLength={15}
                placeholder="MH12AB1234"
                value={vehicleNo}
                aria-invalid={!!errors.vehicleNo}
                onChange={(e) => setVehicleNo(e.target.value.toUpperCase())}
              />
            </Field>
            <Field label="Supplier challan number" htmlFor="grn-challan" error={errors.challanNo} hint="Optional">
              <Input
                id="grn-challan"
                maxLength={30}
                value={challanNo}
                aria-invalid={!!errors.challanNo}
                onChange={(e) => setChallanNo(e.target.value.toUpperCase())}
              />
            </Field>
            <Field label="Challan date" htmlFor="grn-challan-date" error={errors.challanDate} hint="Optional">
              <Input
                id="grn-challan-date"
                type="date"
                max={receiptDate || source.today}
                value={challanDate}
                aria-invalid={!!errors.challanDate}
                onChange={(e) => setChallanDate(e.target.value)}
              />
            </Field>
          </CardBody>
        </Card>
      </div>

      <Card className="overflow-visible">
        <CardHeader
          title="Goods received"
          description="Enter what came in on each line; leave a line empty if it did not come this time. Rates are the order rates after discount."
          action={
            <Button type="button" variant="outline" size="sm" onClick={allLeft}>
              Fill all that is left
            </Button>
          }
        />
        {errors.lines && <p className="px-5 pt-2 text-[0.8125rem] text-destructive">{errors.lines}</p>}
        <div className="overflow-x-auto px-2 pb-2 pt-3">
          <table className="w-full min-w-[48rem] text-sm">
            <thead className="text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="px-2 py-2 font-medium">Item</th>
                <th className="w-24 px-2 py-2 text-right font-medium">Ordered</th>
                <th className="w-24 px-2 py-2 text-right font-medium">Received</th>
                <th className="w-24 px-2 py-2 text-right font-medium">Left</th>
                <th className="w-32 px-2 py-2 text-right font-medium">Now</th>
                <th className="w-28 px-2 py-2 text-right font-medium">Rate</th>
                <th className="w-28 px-2 py-2 text-right font-medium">Value</th>
              </tr>
            </thead>
            <tbody>
              {source.lines.map((l) => {
                const v = qty[l.lineNo] ?? "";
                const done = parseFixed(l.left, 3) === ZERO;
                const bad = v.trim() !== "" && (parseFixed(v, 3) === null || parseFixed(v, 3)! <= ZERO);
                const value = values.get(l.lineNo);
                return (
                  <tr key={l.lineNo} className={cn("border-t align-top", v.trim() === "" && "text-muted-foreground")}>
                    <td className="px-2 py-2.5">
                      <div className={cn(v.trim() !== "" && "text-foreground")}>{l.description}</div>
                      <div className="text-[0.75rem] text-muted-foreground">
                        HSN {l.hsn} · line {l.lineNo} of the order
                      </div>
                      <CellError text={lineError(l.lineNo, "orderLineNo")} />
                    </td>
                    <td className="whitespace-nowrap px-2 py-2.5 text-right tabular-nums">
                      {trimZeros(l.ordered)} {l.unit}
                    </td>
                    <td className="whitespace-nowrap px-2 py-2.5 text-right tabular-nums">{trimZeros(l.received)}</td>
                    <td className="whitespace-nowrap px-2 py-2.5 text-right tabular-nums">{trimZeros(l.left)}</td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Quantity received now of ${l.description}`}
                        className="h-9 px-2 text-right text-[0.8125rem] tabular-nums"
                        inputMode="decimal"
                        placeholder={done ? "All in" : "0"}
                        disabled={done && v === ""}
                        value={v}
                        aria-invalid={!!lineError(l.lineNo, "quantity") || bad}
                        onChange={(e) => setQty((q) => ({ ...q, [l.lineNo]: e.target.value }))}
                      />
                      <CellError text={lineError(l.lineNo, "quantity")} />
                    </td>
                    <td className="px-2 py-2.5 text-right tabular-nums">{formatAmount(l.rate)}</td>
                    <td className="px-2 py-2.5 text-right font-medium tabular-nums">{value != null ? formatAmount(value) : "—"}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </Card>

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_24rem]">
        <Card>
          <CardHeader title="Notes" description="Printed on the receipt: short supply, damage, or who checked the goods." />
          <CardBody>
            <Textarea aria-label="Notes" rows={4} maxLength={1000} value={notes} aria-invalid={!!errors.notes} onChange={(e) => setNotes(e.target.value)} />
            {errors.notes && <p className="mt-1 text-[0.8125rem] text-destructive">{errors.notes}</p>}
          </CardBody>
        </Card>
        <Card>
          <CardBody className="space-y-2 text-sm">
            <div className="flex justify-between text-muted-foreground">
              <span>Lines received</span>
              <span className="tabular-nums">{picked.length}</span>
            </div>
            <div className="flex items-baseline justify-between border-t pt-3">
              <span className="font-semibold">Value at order rates</span>
              <span className="text-xl font-semibold tabular-nums">₹{formatAmount(formatFixed(total, 2))}</span>
            </div>
            <p className="text-[0.75rem] text-muted-foreground">Before GST. GST is booked on the supplier&apos;s bill.</p>
          </CardBody>
        </Card>
      </div>

      <div className="sticky bottom-4 z-20">
        <Card className="flex flex-wrap items-center justify-end gap-2 px-4 py-3 shadow-lg">
          <span className="mr-auto text-[0.8125rem] text-muted-foreground">
            {receipt ? `Draft · saved by ${receipt.updatedBy ?? receipt.createdBy}` : picked.length === 0 ? "Enter at least one quantity" : "Not saved yet"}
          </span>
          <Link href={href(receiptHref(receipt?.id ?? ""))} className={buttonClass("ghost")}>
            Cancel
          </Link>
          <Button type="submit" variant={canApprove ? "outline" : "primary"} disabled={picked.length === 0 || branchGuard.blocked || (!receipt && !identity.ready)} loading={save.isPending && save.variables === false}>
            Save draft
          </Button>
          {canApprove && (
            <Button type="button" loading={save.isPending && save.variables === true} disabled={save.isPending || picked.length === 0 || branchGuard.blocked || (!receipt && !identity.ready)} onClick={() => submit(true)}>
              Save and approve
            </Button>
          )}
        </Card>
      </div>
    </form>
  );
}

function CellError({ text }: { text?: string }) {
  return text ? <p className="mt-1 text-[0.75rem] leading-tight text-destructive">{text}</p> : null;
}

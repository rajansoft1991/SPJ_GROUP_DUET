"use client";

import { defaultGST, slabsOn } from "@/lib/tax-rules";
import { labelOf, liveFields, shows } from "@/lib/fields";
import { OrderedFields } from "@/components/documents/ordered-fields";
import { TaxHint } from "@/components/documents/tax-hint";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Boxes, Building2, Plus, RotateCw, Trash2, Truck } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, errorMessage } from "@/lib/api";
import { MakerSelect, StockPicker, type Picked } from "@/components/stockpick/stock-picker";
import { can } from "@/lib/permissions";
import {
  amountInWords,
  computeLineOn,
  computeTotals,
  taxLabel,
  taxRateHeading,
  usesGST,
  withTaxHeading,
  formatAmount,
  formatFixed,
  parseFixed,
  trimZeros,
  usePurchase,
  usePurchaseCall,
  type Bill,
  type BillOptions,
  type ItemOption,
  type LineAmounts,
  type Supplier,
} from "@/lib/purchase";
import { cn } from "@/lib/utils";
import { Button, buttonClass } from "@/components/ui/button";
import { Select, Switch, Textarea } from "@/components/ui/controls";
import { Alert, Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { Field, Input } from "@/components/ui/form";
import { useCompany } from "@/components/shell/context";
import { ENTRY_TEXT, useEntryContext, useKeepOpen } from "@/lib/form-context";
import { formYearDates } from "@/lib/fiscal-year";
import { useTrackedChanges } from "@/lib/unsaved";
import { PageHeader } from "@/components/shell/page-header";
import { SupplierDialog, type PickedSupplier } from "./suppliers";
import { KeepOpen } from "@/components/documents/shared";
import { RequestIdentityAlert } from "@/components/documents/request-identity-alert";
import { assertRequestIdentity, useRequestIdentity } from "@/lib/request-identity";
import { addDays, fieldErrors, formError, Loaded, Lookup, PurchasePage, supplierStateLabel } from "./shared";

/** New bill, or a draft to edit. */
export function BillFormView({ billId }: { billId?: string }) {
  const { perms, href } = useCompany();
  // The form keeps its own branch, so nothing here follows the working branch: changing it in the
  // top bar never reloads, unmounts or replaces an open entry (docs/OPERATIONAL_VIEWS.md).
  const bill = usePurchase<Bill>(`bills/${billId}`, { enabled: !!billId, anyBranch: true });
  const canStart = useKeepOpen(billId ? true : can(perms, "purchase.bill", "CREATE"));
  const options = usePurchase<BillOptions>("bills/options", { enabled: canStart, anyBranch: true });
  const title = billId ? "Edit draft bill" : "New purchase bill";

  return (
    <PurchasePage resource="purchase.bill" title={title} bare entry>
      <PageHeader
        title={title}
        crumbs={[
          { label: "Purchase" },
          { label: "Purchase bills", href: href("purchase/bills") },
          ...(billId ? [{ label: "Draft", href: href(`purchase/bills/${billId}`) }, { label: "Edit" }] : [{ label: "New" }]),
        ]}
      />
      {!canStart ? (
        <Alert tone="error" title="You cannot book bills here">
          Your roles do not include creating purchase bills at any branch of this company.
        </Alert>
      ) : billId ? (
        <Loaded query={bill} rows={8}>
          {(b) => (
            <KeepOpen
              open={b.can.edit}
              closed={
                <Alert tone="error" title="This bill cannot be edited">
                  {b.status === "draft" ? "Your roles do not include editing bills at " + b.branch.name + "." : "Only drafts can be edited."}{" "}
                  <Link href={href(`purchase/bills/${b.id}`)} className="text-primary hover:underline">
                    Open the bill
                  </Link>
                </Alert>
              }
            >
              <Loaded query={options} rows={8}>
                {(o) => <BillForm key={b.version} options={o} bill={b} onReload={() => bill.refetch()} />}
              </Loaded>
            </KeepOpen>
          )}
        </Loaded>
      ) : (
        <Loaded query={options} rows={8}>
          {(o) => <BillForm options={o} />}
        </Loaded>
      )}
    </PurchasePage>
  );
}

type LineDraft = {
  key: string;
  itemId: string | null;
  description: string;
  hsn: string;
  quantity: string;
  unit: string;
  rate: string;
  discountPct: string;
  gstRate: string;
  /** Kept from a bill made from a goods receipt: the receipt line this line bills. */
  receiptLineNo?: number;
  manufacturerId?: string | null;
  packId?: string | null;
};

let lineSeq = 0;
const newKey = () => `l${++lineSeq}`;
const blankLine = (): LineDraft => ({
  key: newKey(), itemId: null, description: "", hsn: "", quantity: "1", unit: "NOS", rate: "", discountPct: "0", gstRate: "18.00",
});

const FORM_FIELDS = [
  "branchId", "businessTypeId", "supplierId", "supplierInvoiceNo", "supplierInvoiceDate", "billDate", "dueDate", "placeOfSupply",
  "reference", "notes", "supplierIrn", "supplierIrnDate", "supplierEwbNo", "supplierEwbDate", "lines",
];
const ZERO = "0.00";

function BillForm({ options, bill, onReload }: { options: BillOptions; bill?: Bill; onReload?: () => void }) {
  const { perms, href, company, companyId } = useCompany();
  const router = useRouter();
  const { call, refresh } = usePurchaseCall({ anyBranch: true });
  const entry = useEntryContext(options, bill ? { ...bill, linked: bill.linked } : undefined, "purchase.bill");
  const { branches, branchId, setBranchId, typeId, setTypeId } = entry;
  const [supplier, setSupplier] = useState<PickedSupplier | null>(bill ? { ...bill.supplier, id: bill.supplierId, creditDays: 0 } : null);
  const [invoiceNo, setInvoiceNo] = useState(bill?.supplierInvoiceNo ?? "");
  const [invoiceDate, setInvoiceDate] = useState(bill?.supplierInvoiceDate ?? "");
  const yearDates = formYearDates(companyId, options.today, company.fiscalYearStart);
  const [billDate, setBillDate] = useState(bill?.billDate ?? yearDates.max);
  const [dueDate, setDueDate] = useState(bill?.dueDate ?? options.today);
  const [dueTouched, setDueTouched] = useState(!!bill);
  const [pos, setPos] = useState(bill?.placeOfSupply ?? "");
  const [reverseCharge, setReverseCharge] = useState(bill?.reverseCharge ?? false);
  const [reference, setReference] = useState(bill?.reference ?? "");
  const [notes, setNotes] = useState(bill?.notes ?? "");
  const [supplierIrn, setSupplierIrn] = useState(bill?.supplierIrn ?? "");
  const [supplierIrnDate, setSupplierIrnDate] = useState(bill?.supplierIrnDate ?? "");
  const [supplierEwbNo, setSupplierEwbNo] = useState(bill?.supplierEwbNo ?? "");
  const [supplierEwbDate, setSupplierEwbDate] = useState(bill?.supplierEwbDate ?? "");
  const [lines, setLines] = useState<LineDraft[]>(() =>
    bill
      ? bill.lines.map((l) => ({
          key: newKey(), itemId: l.itemId, description: l.description, hsn: l.hsn, quantity: trimZeros(l.quantity), unit: l.unit,
          rate: l.rate, discountPct: trimZeros(l.discountPct), gstRate: l.gstRate, receiptLineNo: l.receiptLineNo,
          manufacturerId: l.manufacturerId ?? null, packId: l.packId ?? null,
        }))
      : [blankLine()],
  );
  const identity = useRequestIdentity();
  const [newSupplier, setNewSupplier] = useState(false);
  // Duet D2.4: inward takes any item of the branch, zero stock included, with its approved
  // manufacturer and pack and the exact quantity in the item's unit.
  const [picking, setPicking] = useState(false);
  const addPicked = async (p: Picked) => {
    try {
      const found = await api<{ items: ItemOption[] }>(`/c/${companyId}/purchase/bills/items?q=${encodeURIComponent(p.row.itemCode)}`);
      const it = found.items.find((x) => x.id === p.row.itemId);
      if (!it) throw new Error("This item cannot be billed here.");
      const line: LineDraft = { ...blankLine(), itemId: it.id, description: p.note ? `${it.name} (${p.note})` : it.name, hsn: it.hsn, unit: it.unit,
        rate: it.rate, gstRate: defaultGST(options.taxRules, it.hsn, invoiceDate || billDate, it.gstRate), quantity: p.quantity, manufacturerId: p.manufacturerId, packId: p.packId };
      setLines((ls) => [...ls.filter((l) => l.itemId || l.description), line]);
      setPicking(false);
    } catch (e) {
      toast.error(e instanceof Error && !(e instanceof ApiError) ? e.message : errorMessage(e));
    }
  };

  const branch = options.branches.find((b) => b.id === branchId);
  const place = pos || branch?.stateCode || "";
  const intra = !!supplier && supplier.stateCode === place;
  const abroad = supplier?.stateCode === "96";
  // Only a registered Indian supplier charges GST; otherwise it is nil unless we pay it under reverse charge.
  const noGst = !!supplier && !supplier.gstin && !reverseCharge;
  const rateOf = (l: LineDraft) => (noGst ? ZERO : l.gstRate);
  const amounts = useMemo(
    () =>
      lines.map((l): LineAmounts | null => {
        const qty = parseFixed(l.quantity, 3), rate = parseFixed(l.rate, 2), disc = parseFixed(l.discountPct || "0", 2);
        const gst = parseFixed(noGst ? ZERO : l.gstRate, 2);
        if (qty === null || rate === null || disc === null || gst === null || disc > BigInt(10000)) return null;
        return computeLineOn(invoiceDate || billDate, qty, rate, disc, gst, intra);
      }),
    [lines, intra, noGst, invoiceDate, billDate],
  );
  const totals = computeTotals(amounts.filter((a): a is LineAmounts => a !== null), reverseCharge);
  const gst = totals.cgst + totals.sgst + totals.igst;
  const canApprove = !!branchId && can(perms, "purchase.bill", "APPROVE", branchId);
  const canAddSupplier = can(perms, "purchase.supplier", "CREATE");

  const dueFrom = (base: string, s: PickedSupplier | null) => {
    if (!dueTouched && s && base) setDueDate(addDays(base, s.creditDays));
  };
  const pickSupplier = (s: PickedSupplier) => {
    setSupplier(s);
    dueFrom(invoiceDate || billDate, s);
  };
  const setLine = (key: string, patch: Partial<LineDraft>) => setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)));

  // What would be saved: sent on save, and compared to find unsaved work.
  const body = {
    branchId: branchId || null,
    businessTypeId: typeId || null,
    supplierId: supplier?.id ?? null,
    supplierInvoiceNo: invoiceNo,
    supplierInvoiceDate: invoiceDate,
    billDate,
    dueDate,
    placeOfSupply: place,
    reverseCharge,
    reference,
    notes,
    supplierIrn,
    supplierIrnDate,
    supplierEwbNo,
    supplierEwbDate,
    version: bill?.version ?? 0,
    lines: lines.map((l) => ({
      itemId: l.itemId, description: l.description, hsn: l.hsn, quantity: l.quantity, unit: l.unit, rate: l.rate,
      discountPct: l.discountPct, gstRate: rateOf(l), receiptLineNo: l.receiptLineNo,
      manufacturerId: l.manufacturerId ?? null, packId: l.packId ?? null,
    })),
  };

  const save = useMutation({
    mutationFn: async (approve: boolean) => {
      assertRequestIdentity(!bill, identity.key);
      const { id } = bill
        ? await call<{ id: string }>(`bills/${bill.id}`, "PUT", body)
        : await call<{ id: string }>("bills", "POST", body, { "Idempotency-Key": identity.key });
      if (!approve) return { id, number: null, approveError: null };
      try {
        const { number } = await call<{ number: string }>(`bills/${id}/approve`, "POST");
        return { id, number, approveError: null };
      } catch (e) {
        return { id, number: null, approveError: e };
      }
    },
    onSuccess: ({ id, number, approveError }) => {
      refresh();
      if (approveError) toast.error(`Saved as a draft, but not approved: ${errorMessage(approveError)}`);
      else toast.success(number ? `Bill ${number} approved.` : "Draft saved.");
      router.push(href(`purchase/bills/${id}`));
    },
  });

  const tracked = useTrackedChanges(body, save.isSuccess);
  // Nothing is sent while the branch or type still has to be chosen, or may no longer be used.
  const submit = (approve: boolean) => {
    if (!bill && !identity.ready) return;
    if (!entry.blocked && !save.isPending) save.mutate(approve);
  };
  const errors = fieldErrors(save.error);
  const general = formError(save.error, [...FORM_FIELDS, ...Object.keys(errors).filter((k) => k.startsWith("lines."))]);
  const stale = save.error instanceof ApiError && save.error.code === "stale";
  const lineError = (i: number, f: string) => errors[`lines.${i}.${f}`];

  return (
    <form
      {...tracked.formProps}
      className="space-y-6 pb-4"
      onSubmit={(e) => {
        e.preventDefault();
        submit(false);
      }}
      onKeyDown={(e) => {
        // Enter in a field must not save the whole bill by accident.
        if (e.key === "Enter" && (e.target as HTMLElement).tagName === "INPUT") e.preventDefault();
      }}
    >
      {bill?.receipt && (
        <Alert title={`Made from goods receipt ${bill.receipt.number ?? ""}`}>
          Set the prices as on the supplier&apos;s invoice. Received lines keep their item and cannot bill more than came in; the supplier and branch stay as on the receipt.
          A different price adjusts the stock value of those goods.
        </Alert>
      )}
      {!bill && <RequestIdentityAlert error={identity.error} onRetry={identity.retry} />}
      {stale ? (
        <Alert tone="error" title="Someone else saved this bill after you opened it">
          <p>Reload it to see their changes; what you typed here will be lost.</p>
          <Button type="button" variant="outline" size="sm" className="mt-2" onClick={onReload}>
            <RotateCw />
            Reload
          </Button>
        </Alert>
      ) : (
        general && <Alert tone="error">{general}</Alert>
      )}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)]">
        <Card>
          <CardHeader title="Supplier's invoice" description="As printed on the invoice you received." />
          <CardBody className="space-y-4">
            <OrderedFields
              defs={liveFields("purchase-bills")}
              only={["supplier", "supplierInvoiceNo", "supplierInvoiceDate", "supplierIrn", "supplierIrnDate", "supplierEwb", "supplierEwbDate"]}
              wrapGroup={(group, children) => (group === "supplier" || group === "supplierTax" ? <div className="grid gap-4 sm:grid-cols-2">{children}</div> : <>{children}</>)}
              render={{
                supplier: () =>
                  supplier ? (
                    <div className="flex items-start justify-between gap-3 rounded-lg border bg-muted/30 p-3 sm:col-span-2">
                      <div className="min-w-0 space-y-1 text-sm">
                        <div className="font-medium">{supplier.name}</div>
                        <div className="text-[0.8125rem] text-muted-foreground">
                          {[supplier.address.line1, supplier.address.line2, supplier.address.city, supplier.address.postalCode].filter(Boolean).join(", ")}
                        </div>
                        <div className="flex flex-wrap items-center gap-2 pt-1 text-[0.8125rem]">
                          {supplier.gstin ? <code>{supplier.gstin}</code> : <Badge tone="neutral">{abroad ? "Foreign supplier" : "Unregistered"}</Badge>}
                          <span className="text-muted-foreground">{supplierStateLabel(supplier.stateCode, supplier.state)}</span>
                        </div>
                      </div>
                      <Button type="button" variant="ghost" size="sm" onClick={() => setSupplier(null)}>
                        Change
                      </Button>
                    </div>
                  ) : (
                    <div className="sm:col-span-2">
                      <Field label={labelOf(liveFields("purchase-bills"), "supplier")} htmlFor="pb-supplier" error={errors.supplierId}>
                        <Lookup<Supplier>
                          module="purchase"
                          id="pb-supplier"
                          autoFocus
                          placeholder="Search by name, code or GSTIN…"
                          path={(q) => `bills/suppliers?q=${encodeURIComponent(q)}`}
                          invalid={!!errors.supplierId}
                          onPick={pickSupplier}
                          render={(s) => (
                            <>
                              <div className="font-medium">{s.name}</div>
                              <div className="text-[0.75rem] text-muted-foreground">
                                {s.code} · {s.gstin || (s.stateCode === "96" ? "Foreign" : "Unregistered")} · {s.address.city ? `${s.address.city}, ` : ""}
                                {s.state}
                              </div>
                            </>
                          )}
                          footer={
                            canAddSupplier
                              ? (close) => (
                                  <button
                                    type="button"
                                    className="flex w-full items-center gap-2 border-t px-3 py-2 text-left text-sm text-primary hover:bg-hover"
                                    onMouseDown={(e) => e.preventDefault()}
                                    onClick={() => {
                                      close();
                                      setNewSupplier(true);
                                    }}
                                  >
                                    <Plus className="size-4" />
                                    Add a new supplier
                                  </button>
                                )
                              : undefined
                          }
                          empty={
                            <span className="flex items-center gap-2">
                              <Truck className="size-4" />
                              No active supplier matches.
                            </span>
                          }
                        />
                      </Field>
                    </div>
                  ),
                supplierInvoiceNo: () => (
                  <Field label={labelOf(liveFields("purchase-bills"), "supplierInvoiceNo")} htmlFor="pb-invno" error={errors.supplierInvoiceNo} hint="Each one can be booked once.">
                    <Input id="pb-invno" required maxLength={20} className="font-mono uppercase" placeholder="GC/2627/0457" value={invoiceNo} aria-invalid={!!errors.supplierInvoiceNo} onChange={(e) => setInvoiceNo(e.target.value.toUpperCase())} />
                  </Field>
                ),
                supplierInvoiceDate: () => (
                  <Field label={labelOf(liveFields("purchase-bills"), "supplierInvoiceDate")} htmlFor="pb-invdate" error={errors.supplierInvoiceDate}>
                    <Input
                      id="pb-invdate"
                      type="date"
                      required
                      max={options.today}
                      value={invoiceDate}
                      aria-invalid={!!errors.supplierInvoiceDate}
                      onChange={(e) => {
                        setInvoiceDate(e.target.value);
                        dueFrom(e.target.value, supplier);
                      }}
                    />
                  </Field>
                ),
                supplierIrn: () => (
                  <Field label={labelOf(liveFields("purchase-bills"), "supplierIrn")} htmlFor="pb-irn" error={errors.supplierIrn} hint="64 characters from the supplier's e-invoice. Leave blank if there is none.">
                    <Input
                      id="pb-irn"
                      maxLength={64}
                      className="font-mono uppercase"
                      value={supplierIrn}
                      aria-invalid={!!errors.supplierIrn}
                      onChange={(e) => {
                        const next = e.target.value.toUpperCase();
                        setSupplierIrn(next);
                        if (!next.trim()) setSupplierIrnDate("");
                      }}
                    />
                  </Field>
                ),
                supplierIrnDate: () => (
                  <Field label={labelOf(liveFields("purchase-bills"), "supplierIrnDate")} htmlFor="pb-irn-date" error={errors.supplierIrnDate}>
                    <Input id="pb-irn-date" type="date" max={options.today} value={supplierIrnDate} aria-invalid={!!errors.supplierIrnDate} onChange={(e) => setSupplierIrnDate(e.target.value)} />
                  </Field>
                ),
                supplierEwb: () => (
                  <Field label={labelOf(liveFields("purchase-bills"), "supplierEwb")} htmlFor="pb-ewb" error={errors.supplierEwbNo} hint="12-digit number. Leave blank if there is none.">
                    <Input
                      id="pb-ewb"
                      maxLength={12}
                      className="font-mono"
                      value={supplierEwbNo}
                      aria-invalid={!!errors.supplierEwbNo}
                      onChange={(e) => {
                        const next = e.target.value.replace(/\D/g, "");
                        setSupplierEwbNo(next);
                        if (!next) setSupplierEwbDate("");
                      }}
                    />
                  </Field>
                ),
                supplierEwbDate: () => (
                  <Field label={labelOf(liveFields("purchase-bills"), "supplierEwbDate")} htmlFor="pb-ewb-date" error={errors.supplierEwbDate}>
                    <Input id="pb-ewb-date" type="date" max={options.today} value={supplierEwbDate} aria-invalid={!!errors.supplierEwbDate} onChange={(e) => setSupplierEwbDate(e.target.value)} />
                  </Field>
                ),
              }}
            />
            <div className="flex items-start justify-between gap-4 rounded-lg border p-3">
              <div>
                <label htmlFor="pb-rcm" className="text-sm font-medium">
                  Reverse charge
                </label>
                <p className="text-[0.8125rem] text-muted-foreground">
                  We pay the GST to the government instead of the supplier: goods transport, legal services, imported services, or
                  supplies from unregistered dealers where the law says so.
                </p>
              </div>
              <Switch id="pb-rcm" checked={reverseCharge} onCheckedChange={setReverseCharge} />
            </div>
            {noGst && (
              <Alert title={abroad ? "A foreign supplier does not charge GST" : "An unregistered supplier cannot charge GST"}>
                Lines are taken at 0%. Turn on reverse charge if GST is payable by you on this purchase.
              </Alert>
            )}
          </CardBody>
        </Card>

        <Card>
          <CardHeader title="Bill" description={bill?.number ?? "Our bill number is given when the bill is approved."} />
          <CardBody className="grid gap-4 sm:grid-cols-2">
            <OrderedFields
              defs={liveFields("purchase-bills")}
              only={["branch", "businessType"]}
              render={{
                branch: () => (
                  <Field label={labelOf(liveFields("purchase-bills"), "branch")} htmlFor="pb-branch" error={errors.branchId} hint={entry.branchLocked ? ENTRY_TEXT.locked : undefined}>
                    <Select id="pb-branch" value={branchId} disabled={entry.branchLocked} aria-invalid={!!errors.branchId} onChange={(e) => setBranchId(e.target.value)}>
                      {branches.length === 0 && <option value="">No branch available</option>}
                      {branches.length > 0 && !branchId && <option value="">Choose a branch</option>}
                      {branches.map((b) => (
                        <option key={b.id} value={b.id}>
                          {b.name}
                        </option>
                      ))}
                    </Select>
                  </Field>
                ),
                businessType: () =>
                  entry.showType ? (
                    <Field label={labelOf(liveFields("purchase-bills"), "businessType")} htmlFor="pb-type" error={errors.businessTypeId} hint={entry.typeLocked ? ENTRY_TEXT.locked : undefined}>
                      <Select id="pb-type" value={typeId} disabled={entry.typeLocked} aria-invalid={!!errors.businessTypeId} onChange={(e) => setTypeId(e.target.value)}>
                        {!entry.typeChoices.some((t) => t.id === typeId) && <option value="">{entry.typeLocked ? "" : "Choose a line of business"}</option>}
                        {entry.typeChoices.map((t) => (
                          <option key={t.id} value={t.id}>
                            {t.label}
                          </option>
                        ))}
                      </Select>
                    </Field>
                  ) : (
                    <div className="hidden sm:block" />
                  ),
              }}
            />
            {(entry.notReady || entry.noBranch) && (
              <Alert tone="error" className="sm:col-span-2" title={entry.noBranch ? "No branch available" : "This branch is not set up yet"}>
                {entry.noBranch ? ENTRY_TEXT.noBranch : ENTRY_TEXT.notReady}
              </Alert>
            )}
            {(entry.refused || entry.pendingText) && (
              <Alert tone="error" className="sm:col-span-2" title="Choose the branch for this entry">
                {entry.refused ?? entry.pendingText}
              </Alert>
            )}
            {entry.typeText && (
              <Alert tone="error" className="sm:col-span-2" title="Choose the line of business for this entry">
                {entry.typeText}
              </Alert>
            )}
            {entry.revokedText && (
              <Alert tone="error" className="sm:col-span-2" title="This entry cannot be saved here now">
                {entry.revokedText}
              </Alert>
            )}
            {entry.compatText && (
              <Alert tone="info" className="sm:col-span-2" title="Compatibility mode">
                {entry.compatText}
              </Alert>
            )}
            {entry.differsText && (
              <Alert tone="info" className="sm:col-span-2">
                {entry.differsText}
              </Alert>
            )}
            <OrderedFields
              defs={liveFields("purchase-bills")}
              only={["billDate", "dueDate", "placeOfSupply", "reference"]}
              render={{
                billDate: () => (
                  <Field label={labelOf(liveFields("purchase-bills"), "billDate")} htmlFor="pb-date" error={errors.billDate} hint="The day it is booked in our books.">
                    <Input
                      id="pb-date"
                      type="date"
                      required
                      min={invoiceDate && invoiceDate > yearDates.min ? invoiceDate : yearDates.min}
                      max={yearDates.max}
                      value={billDate}
                      aria-invalid={!!errors.billDate}
                      onChange={(e) => {
                        setBillDate(e.target.value);
                        if (!invoiceDate) dueFrom(e.target.value, supplier);
                      }}
                    />
                  </Field>
                ),
                dueDate: () => (
                  <Field
                    label={labelOf(liveFields("purchase-bills"), "dueDate")}
                    htmlFor="pb-due"
                    error={errors.dueDate}
                    hint={!dueTouched && supplier?.creditDays ? `${supplier.creditDays} days of credit from the invoice date.` : undefined}
                  >
                    <Input
                      id="pb-due"
                      type="date"
                      required
                      min={invoiceDate || undefined}
                      value={dueDate}
                      aria-invalid={!!errors.dueDate}
                      onChange={(e) => {
                        setDueDate(e.target.value);
                        setDueTouched(true);
                      }}
                    />
                  </Field>
                ),
                placeOfSupply: () => (
                  <Field label={labelOf(liveFields("purchase-bills"), "placeOfSupply")} htmlFor="pb-pos" error={errors.placeOfSupply} hint="Where the goods or service are received.">
                    <Select id="pb-pos" value={place} aria-invalid={!!errors.placeOfSupply} onChange={(e) => setPos(e.target.value)}>
                      <option value="">—</option>
                      {options.states
                        .filter((s) => s.code !== "96")
                        .map((s) => (
                          <option key={s.code} value={s.code}>
                            {s.code} · {s.name}
                          </option>
                        ))}
                    </Select>
                  </Field>
                ),
                reference: () => (
                  <Field label={labelOf(liveFields("purchase-bills"), "reference")} htmlFor="pb-ref" error={errors.reference} hint="Our purchase order or goods receipt.">
                    <Input id="pb-ref" maxLength={40} value={reference} aria-invalid={!!errors.reference} onChange={(e) => setReference(e.target.value)} />
                  </Field>
                ),
              }}
            />
            <div className="sm:col-span-2">
              {!branch?.stateCode ? (
                <Alert tone="error" title="GST cannot be worked out yet">
                  Set the state of {branch?.name ?? "the branch"} in Administration › Branches.
                </Alert>
              ) : (
                <div className="flex flex-wrap items-center gap-2 text-[0.8125rem] text-muted-foreground">
                  <Building2 className="size-4" />
                  Received in {options.states.find((s) => s.code === place)?.name ?? "—"}
                  {supplier && (
                    <Badge tone={intra ? "primary" : "neutral"}>
                      {abroad ? "Import · IGST" : intra ? `Within the state · ${taxLabel(invoiceDate || billDate, true)}` : `From another state · ${taxLabel(invoiceDate || billDate, false)}`}
                    </Badge>
                  )}
                  {reverseCharge && <Badge tone="warning">Reverse charge</Badge>}
                </div>
              )}
            </div>
          </CardBody>
        </Card>
      </div>

      <Card className="overflow-visible">
        <CardHeader
          title="Lines"
          description="Pick an item or type a description. Rates are before tax, as on the supplier's invoice."
          action={
            <div className="flex gap-2">
              <Button type="button" variant="outline" size="sm" onClick={() => setPicking(true)} disabled={!branchId || lines.length >= 200}>
                <Boxes />
                Pick item
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => setLines((ls) => [...ls, blankLine()])} disabled={lines.length >= 200}>
                <Plus />
                Add line
              </Button>
            </div>
          }
        />
        {errors.lines && <p className="px-5 pt-2 text-[0.8125rem] text-destructive">{errors.lines}</p>}
        {picking && branchId && <StockPicker branchId={branchId} purpose="inward" onPick={addPicked} onClose={() => setPicking(false)} />}
        <div className="overflow-x-auto px-2 pb-2 pt-3">
          <table className="w-full min-w-[60rem] text-sm">
            <thead className="text-left text-[0.75rem] uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="w-8 px-2 py-2 font-medium">#</th>
                <th className="px-2 py-2 font-medium">Item Or Description</th>
                <th className="w-24 px-2 py-2 font-medium">HSN/SAC</th>
                <th className="w-24 px-2 py-2 text-right font-medium">Qty</th>
                <th className="w-20 px-2 py-2 font-medium">Unit</th>
                <th className="w-28 px-2 py-2 text-right font-medium">Rate</th>
                <th className="w-20 px-2 py-2 text-right font-medium">Disc %</th>
                <th className="w-24 px-2 py-2 font-medium">{taxRateHeading(invoiceDate || billDate)}</th>
                <th className="w-28 px-2 py-2 text-right font-medium">Taxable</th>
                <th className="w-28 px-2 py-2 text-right font-medium">{withTaxHeading(invoiceDate || billDate)}</th>
                <th className="w-10 px-1 py-2">
                  <span className="sr-only">Remove</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {lines.map((l, i) => {
                const a = amounts[i];
                const cell = "h-9 px-2 text-[0.8125rem]";
                return (
                  <tr key={l.key} className="border-t align-top">
                    <td className="px-2 py-2.5 text-muted-foreground tabular-nums">{i + 1}</td>
                    <td className="px-2 py-1.5">
                      <Lookup<ItemOption>
                        module="purchase"
                        id={`line-${l.key}-desc`}
                        ariaLabel={`Line ${i + 1} description`}
                        className={cell}
                        placeholder="Search items or type a description"
                        value={l.description}
                        onValueChange={(v) => setLine(l.key, { description: v })}
                        path={(q) => `bills/items?q=${encodeURIComponent(q)}`}
                        invalid={!!lineError(i, "description")}
                        onPick={(it) =>
                          setLine(l.key, {
                            itemId: it.id, description: it.name, hsn: it.hsn, unit: it.unit, rate: it.rate === ZERO ? l.rate : it.rate, gstRate: defaultGST(options.taxRules, it.hsn, invoiceDate || billDate, it.gstRate),
                            manufacturerId: null, packId: null,
                          })
                        }
                        render={(it) => (
                          <>
                            <div className="font-medium">{it.name}</div>
                            <div className="text-[0.75rem] text-muted-foreground">
                              {it.code} · HSN {it.hsn} · {it.rate === ZERO ? "no purchase price" : `bought at ₹${formatAmount(it.rate)} per ${it.unit}`} · GST{" "}
                              {trimZeros(it.gstRate)}%
                            </div>
                          </>
                        )}
                      />
                      {l.receiptLineNo != null && (
                        <p className="mt-1 text-[0.75rem] text-muted-foreground">Line {l.receiptLineNo} of the goods receipt</p>
                      )}
                      <CellError text={lineError(i, "description")} />
                      {l.itemId && (
                        <MakerSelect itemId={l.itemId} maker={l.manufacturerId ?? null} pack={l.packId ?? null} locked={false} label={`Line ${i + 1}`}
                          onChange={(maker, pack) => setLine(l.key, { manufacturerId: maker, packId: pack })} />
                      )}
                      <CellError text={lineError(i, "manufacturerId")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} HSN or SAC code`}
                        className={cn(cell, "font-mono")}
                        inputMode="numeric"
                        maxLength={8}
                        value={l.hsn}
                        aria-invalid={!!lineError(i, "hsn")}
                        onChange={(e) => setLine(l.key, { hsn: e.target.value.replace(/\D/g, "") })}
                      />
                      <CellError text={lineError(i, "hsn")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} quantity`}
                        className={cn(cell, "text-right tabular-nums")}
                        inputMode="decimal"
                        value={l.quantity}
                        aria-invalid={!!lineError(i, "quantity") || parseFixed(l.quantity, 3) === null}
                        onChange={(e) => setLine(l.key, { quantity: e.target.value })}
                      />
                      <CellError text={lineError(i, "quantity")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} unit`}
                        className={cn(cell, "uppercase")}
                        maxLength={8}
                        value={l.unit}
                        aria-invalid={!!lineError(i, "unit")}
                        onChange={(e) => setLine(l.key, { unit: e.target.value.toUpperCase() })}
                      />
                      <CellError text={lineError(i, "unit")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} rate`}
                        className={cn(cell, "text-right tabular-nums")}
                        inputMode="decimal"
                        placeholder="0.00"
                        value={l.rate}
                        aria-invalid={!!lineError(i, "rate") || (l.rate !== "" && parseFixed(l.rate, 2) === null)}
                        onChange={(e) => setLine(l.key, { rate: e.target.value })}
                        onBlur={() => {
                          const v = parseFixed(l.rate, 2);
                          if (v !== null) setLine(l.key, { rate: formatFixed(v, 2) });
                        }}
                      />
                      <CellError text={lineError(i, "rate")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Input
                        aria-label={`Line ${i + 1} discount percent`}
                        className={cn(cell, "text-right tabular-nums")}
                        inputMode="decimal"
                        value={l.discountPct}
                        aria-invalid={!!lineError(i, "discountPct")}
                        onChange={(e) => setLine(l.key, { discountPct: e.target.value })}
                      />
                      <CellError text={lineError(i, "discountPct")} />
                    </td>
                    <td className="px-2 py-1.5">
                      <Select
                        aria-label={`Line ${i + 1} ${taxRateHeading(invoiceDate || billDate)} rate`}
                        className="[&_select]:h-9 [&_select]:text-[0.8125rem]"
                        value={rateOf(l)}
                        disabled={noGst}
                        aria-invalid={!!lineError(i, "gstRate")}
                        onChange={(e) => setLine(l.key, { gstRate: e.target.value })}
                      >
                        {slabsOn(options.gstRates, options.taxRules, invoiceDate || billDate, l.gstRate).map((r) => (
                          <option key={r} value={r}>
                            {trimZeros(r)}%
                          </option>
                        ))}
                      </Select>
                      <CellError text={lineError(i, "gstRate")} />
                      {!noGst && <TaxHint rules={options.taxRules} hsn={l.hsn} date={invoiceDate || billDate} rate={l.gstRate} onUse={(r) => setLine(l.key, { gstRate: r })} />}
                    </td>
                    <td className="px-2 py-2.5 text-right tabular-nums">{a ? formatAmount(a.taxable) : "—"}</td>
                    <td className="px-2 py-2.5 text-right font-medium tabular-nums">{a ? formatAmount(a.total) : "—"}</td>
                    <td className="px-1 py-1.5">
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={`Remove line ${i + 1}`}
                        disabled={lines.length === 1}
                        onClick={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}
                      >
                        <Trash2 className="text-muted-foreground" />
                      </Button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </Card>

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_24rem]">
        {shows(liveFields("purchase-bills"), "notes", "form") && (
        <Card>
          <CardHeader title={labelOf(liveFields("purchase-bills"), "notes")} description="For your team: delivery, quality checks, short supply. Printed on the purchase voucher." />
          <CardBody>
            <Textarea aria-label={labelOf(liveFields("purchase-bills"), "notes")} rows={5} maxLength={1000} value={notes} aria-invalid={!!errors.notes} onChange={(e) => setNotes(e.target.value)} />
            {errors.notes && <p className="mt-1 text-[0.8125rem] text-destructive">{errors.notes}</p>}
          </CardBody>
        </Card>
        )}
        <Card>
          <CardBody className="space-y-2 text-sm">
            <TotalRow label="Taxable value" value={totals.subtotal} />
            {usesGST(invoiceDate || billDate) && intra ? (
              <>
                <TotalRow label="CGST" value={totals.cgst} />
                <TotalRow label="SGST" value={totals.sgst} />
              </>
            ) : (
              <TotalRow label={taxLabel(invoiceDate || billDate, intra)} value={intra ? totals.cgst : totals.igst} />
            )}
            {reverseCharge && gst > BigInt(0) && (
              <TotalRow label="Less GST under reverse charge" value={-gst} muted />
            )}
            <TotalRow label="Round off" value={totals.roundOff} muted />
            <div className="flex items-baseline justify-between border-t pt-3">
              <span className="font-semibold">Payable to supplier</span>
              <span className="text-xl font-semibold tabular-nums">₹{formatAmount(totals.total)}</span>
            </div>
            <p className="text-[0.75rem] text-muted-foreground">{amountInWords(formatFixed(totals.total, 2))}</p>
            {reverseCharge && gst > BigInt(0) && (
              <p className="text-[0.75rem] text-muted-foreground">
                ₹{formatAmount(gst)} of GST is paid by you to the government and can be claimed as input credit.
              </p>
            )}
            {amounts.some((a) => a === null) && (
              <p className="text-[0.75rem] text-destructive">Lines with a missing or invalid quantity, rate or discount are left out until fixed.</p>
            )}
          </CardBody>
        </Card>
      </div>

      <div className="sticky bottom-4 z-20">
        <Card className="flex flex-wrap items-center justify-end gap-2 px-4 py-3 shadow-lg">
          <span className="mr-auto text-[0.8125rem] text-muted-foreground">
            {bill ? `Draft · saved ${bill.updatedBy ? `by ${bill.updatedBy}` : `by ${bill.createdBy}`}` : "Not saved yet"}
          </span>
          <Link href={href(bill ? `purchase/bills/${bill.id}` : "purchase/bills")} className={buttonClass("ghost")}>
            Cancel
          </Link>
          <Button type="submit" variant={canApprove ? "outline" : "primary"} disabled={entry.blocked || (!bill && !identity.ready)} loading={save.isPending && save.variables === false}>
            Save draft
          </Button>
          {canApprove && (
            <Button type="button" loading={save.isPending && save.variables === true} disabled={save.isPending || entry.blocked || (!bill && !identity.ready)} onClick={() => submit(true)}>
              Save and approve
            </Button>
          )}
        </Card>
      </div>

      {newSupplier && <SupplierDialog supplier={null} onClose={() => setNewSupplier(false)} onSaved={pickSupplier} />}
    </form>
  );
}

function TotalRow({ label, value, muted }: { label: string; value: bigint; muted?: boolean }) {
  return (
    <div className={cn("flex justify-between", muted && "text-muted-foreground")}>
      <span>{label}</span>
      <span className="tabular-nums">{formatAmount(value)}</span>
    </div>
  );
}

function CellError({ text }: { text?: string }) {
  return text ? <p className="mt-1 text-[0.75rem] leading-tight text-destructive">{text}</p> : null;
}
